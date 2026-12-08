package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"smartlock/server-go/internal/store"

	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

// Test cần PostgreSQL: đặt TEST_DATABASE_URL (dạng URL, ví dụ
// postgres://user:pass@localhost:5432/smartlock_test?sslmode=disable). Mỗi test
// chạy trong một schema riêng, xoá sau khi xong. Không đặt thì các test DB bị bỏ qua.

func init() { bcryptCost = bcrypt.MinCost }

type published struct{ topic, payload string }

type fakePub struct {
	mu   sync.Mutex
	msgs []published
}

func (p *fakePub) Publish(topic, payload string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.msgs = append(p.msgs, published{topic, payload})
}

func (p *fakePub) all() []published {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]published(nil), p.msgs...)
}

type sentMail struct{ to, subject, text string }

type fakeMailer struct {
	mu   sync.Mutex
	sent []sentMail
	err  error
}

func (m *fakeMailer) Send(to, subject, text string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, sentMail{to, subject, text})
	return m.err
}

func (m *fakeMailer) all() []sentMail {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]sentMail(nil), m.sent...)
}

// testSchema tạo schema rỗng, trả URL đã trỏ search_path vào đó. setup (nếu có) chạy
// trong schema trước khi store mở (để giả lập DB cũ).
func testSchema(t *testing.T, setup string) string {
	t.Helper()
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	schema := "t_" + hex.EncodeToString(b)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c, err := pgx.Connect(context.Background(), base)
		if err == nil {
			_, _ = c.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
			_ = c.Close(context.Background())
		}
	})
	if setup != "" {
		if _, err := conn.Exec(ctx, "SET search_path TO "+schema+"; "+setup); err != nil {
			t.Fatal(err)
		}
	}
	sep := "?"
	if strings.Contains(base, "?") {
		sep = "&"
	}
	return base + sep + "search_path=" + schema
}

func openTestStore(t *testing.T, setup string) *store.Store {
	t.Helper()
	db, err := store.Open(context.Background(), testSchema(t, setup))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db
}

type harness struct {
	app       *App
	db        *store.Store
	srv       *httptest.Server
	pub       *fakePub
	mail      *fakeMailer
	dir       string
	forwarded chan string
	closers   []*websocket.Conn
	client    *http.Client // có cookie jar: giữ phiên đăng nhập
}

const (
	testOrigin   = "http://localhost:3000"
	testMaster   = "135790"
	adminEmail   = "admin@example.test"
	adminPass    = "admin-password"
	userPassword = "user-password"
)

func newHarness(t *testing.T) *harness { return newHarnessDB(t, openTestStore(t, "")) }

// newHarnessNoDB: cho các test không đụng tới DB (camera).
func newHarnessNoDB(t *testing.T) *harness { return newHarnessDB(t, nil) }

func newHarnessDB(t *testing.T, db *store.Store) *harness {
	t.Helper()
	dir := t.TempDir()
	forwarded := make(chan string, 64)
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		forwarded <- r.URL.Path + " " + r.Header.Get("Content-Type") + " " + string(b)
	}))
	t.Cleanup(media.Close)

	cfg := loadConfig()
	cfg.CameraMaxUploadBytes = 16
	cfg.WebRTCFrameURL = media.URL + "/frame"
	cfg.WebRTCStateURL = media.URL + "/state"
	cfg.EmailTo = "master@example.test"
	cfg.EmailSubject = "Your Smart Lock OTP"
	cfg.ClientOrigin = testOrigin
	cfg.MasterPassword = testMaster
	cfg.SessionTTL = time.Hour
	cfg.ElevationTTL = 10 * time.Minute

	pub := &fakePub{}
	mail := &fakeMailer{}
	app := newApp(cfg, db, pub, mail)
	app.captureDir = filepath.Join(dir, "data", "captures")
	srv := httptest.NewServer(app)
	t.Cleanup(srv.Close)
	jar, _ := cookiejar.New(nil)
	h := &harness{app: app, db: db, srv: srv, pub: pub, mail: mail, dir: dir, forwarded: forwarded,
		client: &http.Client{Jar: jar}}
	t.Cleanup(func() {
		for _, c := range h.closers {
			_ = c.Close()
		}
	})
	if db != nil {
		hash, _ := hashPassword(adminPass)
		if _, err := db.EnsureAdmin(context.Background(), "Admin", adminEmail, hash); err != nil {
			t.Fatal(err)
		}
	}
	return h
}

func (h *harness) do(t *testing.T, method, path, contentType, body string, headers ...string) (int, http.Header, string) {
	t.Helper()
	req, err := http.NewRequest(method, h.srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := h.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header, string(b)
}

// api gửi JSON và trả status + body.
func (h *harness) api(t *testing.T, method, path, body string) (int, string) {
	t.Helper()
	ct := ""
	if body != "" {
		ct = "application/json"
	}
	st, _, b := h.do(t, method, path, ct, body)
	return st, b
}

func (h *harness) login(t *testing.T, email, password string) {
	t.Helper()
	st, body := h.api(t, "POST", "/api/auth/login", `{"email":"`+email+`","password":"`+password+`"}`)
	if st != 200 {
		t.Fatalf("login %s: %d %s", email, st, body)
	}
}

func (h *harness) logout() {
	jar, _ := cookiejar.New(nil)
	h.client.Jar = jar
}

// elevate: bước mật khẩu master + OTP email.
func (h *harness) elevate(t *testing.T) {
	t.Helper()
	before := len(h.mail.all())
	st, body := h.api(t, "POST", "/api/auth/elevate", `{"masterPassword":"`+testMaster+`"}`)
	if st != 200 {
		t.Fatalf("elevate: %d %s", st, body)
	}
	mails := h.mail.all()
	if len(mails) != before+1 {
		t.Fatalf("mails %v", mails)
	}
	code := otpFromText(mails[len(mails)-1].text)
	st, body = h.api(t, "POST", "/api/auth/elevate/verify", `{"code":"`+code+`"}`)
	if st != 200 {
		t.Fatalf("elevate verify: %d %s", st, body)
	}
}

func otpFromText(text string) string {
	for _, f := range strings.FieldsFunc(text, func(r rune) bool { return r < '0' || r > '9' }) {
		if len(f) == 6 {
			return f
		}
	}
	return ""
}

func (h *harness) dialWS(path string, hdr http.Header) (*websocket.Conn, error) {
	conn, res, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(h.srv.URL, "http")+path, hdr)
	if res != nil {
		_ = res.Body.Close()
	}
	if err != nil {
		return nil, err
	}
	h.closers = append(h.closers, conn)
	return conn, nil
}

func expect(t *testing.T, gotStatus int, gotBody string, wantStatus int, wantBody string) {
	t.Helper()
	if gotStatus != wantStatus || gotBody != wantBody {
		t.Fatalf("got %d %s, want %d %s", gotStatus, gotBody, wantStatus, wantBody)
	}
}

func expectStatus(t *testing.T, gotStatus int, gotBody string, wantStatus int) {
	t.Helper()
	if gotStatus != wantStatus {
		t.Fatalf("got %d %s, want %d", gotStatus, gotBody, wantStatus)
	}
}

func decode[T any](t *testing.T, body string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	return v
}

func TestCORSAndNotFound(t *testing.T) {
	h := newHarnessNoDB(t)
	st, hdr, body := h.do(t, "OPTIONS", "/anything", "", "", "Origin", testOrigin)
	expect(t, st, body, 204, "")
	if hdr.Get("Access-Control-Allow-Origin") != testOrigin || hdr.Get("Access-Control-Allow-Credentials") != "true" ||
		hdr.Get("Access-Control-Allow-Methods") != corsMethods {
		t.Fatalf("cors headers: %v", hdr)
	}
	// Origin lạ: không có header CORS, request ghi bị chặn.
	_, hdr, _ = h.do(t, "OPTIONS", "/anything", "", "", "Origin", "http://evil.test")
	if hdr.Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("cors for foreign origin: %v", hdr)
	}
	st, _, body = h.do(t, "POST", "/api/auth/login", "application/json", "{}", "Origin", "http://evil.test")
	expect(t, st, body, 403, `{"error":"origin not allowed"}`)

	st, hdr, body = h.do(t, "GET", "/nope", "", "")
	expect(t, st, body, 404, `{"error":"not found"}`)
	if hdr.Get("Content-Type") != "application/json" {
		t.Fatalf("headers: %v", hdr)
	}
}

func TestAuthRequired(t *testing.T) {
	h := newHarness(t)
	for _, path := range []string{"/api/auth/me", "/api/users", "/api/cards", "/api/events", "/api/devices"} {
		st, body := h.api(t, "GET", path, "")
		expect(t, st, body, 401, `{"error":"login required"}`)
	}
	st, body := h.api(t, "POST", "/api/otp", `{"deviceId":"d1","email":"a@b.c"}`)
	expect(t, st, body, 401, `{"error":"login required"}`)
}

func TestLoginLogout(t *testing.T) {
	h := newHarness(t)
	st, body := h.api(t, "POST", "/api/auth/login", `{"email":"admin@example.test","password":"wrong-password"}`)
	expect(t, st, body, 401, `{"error":"invalid email or password"}`)
	st, body = h.api(t, "POST", "/api/auth/login", `{"email":"nobody@example.test","password":"whatever1"}`)
	expect(t, st, body, 401, `{"error":"invalid email or password"}`)
	st, body = h.api(t, "POST", "/api/auth/login", `{"email":""}`)
	expect(t, st, body, 400, `{"error":"email and password are required"}`)

	// Email không phân biệt hoa thường.
	st, hdr, body := h.do(t, "POST", "/api/auth/login", "application/json", `{"email":"ADMIN@example.test","password":"`+adminPass+`"}`)
	expectStatus(t, st, body, 200)
	cookie := hdr.Get("Set-Cookie")
	if !strings.Contains(cookie, sessionCookie+"=") || !strings.Contains(cookie, "HttpOnly") || !strings.Contains(cookie, "SameSite=Lax") {
		t.Fatalf("cookie %q", cookie)
	}
	me := decode[struct {
		User          store.User `json:"user"`
		ElevatedUntil *time.Time `json:"elevatedUntil"`
	}](t, func() string { _, b := h.api(t, "GET", "/api/auth/me", ""); return b }())
	if me.User.Email != adminEmail || me.User.Role != "admin" || me.ElevatedUntil != nil || !me.User.HasPassword {
		t.Fatalf("me %+v", me)
	}
	if strings.Contains(body, "password_hash") || strings.Contains(body, "$2a$") {
		t.Fatalf("password hash leaked: %s", body)
	}

	st, body = h.api(t, "POST", "/api/auth/logout", "")
	expectStatus(t, st, body, 204)
	st, body = h.api(t, "GET", "/api/auth/me", "")
	expectStatus(t, st, body, 401)
}

func TestLoginRateLimit(t *testing.T) {
	h := newHarness(t)
	for range 5 {
		st, body := h.api(t, "POST", "/api/auth/login", `{"email":"admin@example.test","password":"wrong-password"}`)
		expectStatus(t, st, body, 401)
	}
	st, hdr, body := h.do(t, "POST", "/api/auth/login", "application/json", `{"email":"admin@example.test","password":"`+adminPass+`"}`)
	expectStatus(t, st, body, 429)
	if hdr.Get("Retry-After") == "" {
		t.Fatal("missing Retry-After")
	}
}

func TestUsersCRUDAndRoles(t *testing.T) {
	h := newHarness(t)
	h.login(t, adminEmail, adminPass)

	for _, tc := range []struct{ body, want string }{
		{`{"email":"a@b.c"}`, `{"error":"fullName is required"}`},
		{`{"fullName":"A","email":"not-an-email"}`, `{"error":"invalid email"}`},
		{`{"fullName":"A","email":"a@b.c","role":"root"}`, `{"error":"invalid role"}`},
		{`{"fullName":"A","email":"a@b.c","password":"short"}`, `{"error":"password must be 8-72 characters"}`},
	} {
		st, body := h.api(t, "POST", "/api/users", tc.body)
		expect(t, st, body, 400, tc.want)
	}
	st, body := h.api(t, "POST", "/api/users", `{"fullName":" Nguyễn Văn A ","email":"a@example.test","phone":"0900","password":"`+userPassword+`"}`)
	expectStatus(t, st, body, 201)
	userA := decode[userResponse](t, body).User
	if userA.FullName != "Nguyễn Văn A" || userA.Role != "user" || !userA.Active || !userA.HasPassword {
		t.Fatalf("created %+v", userA)
	}
	st, body = h.api(t, "POST", "/api/users", `{"fullName":"Dup","email":"A@example.test"}`)
	expect(t, st, body, 409, `{"error":"email already in use"}`)

	st, body = h.api(t, "GET", "/api/users", "")
	expectStatus(t, st, body, 200)
	if n := len(decode[struct{ Users []store.User }](t, body).Users); n != 2 {
		t.Fatalf("users %d", n)
	}
	st, body = h.api(t, "GET", "/api/users/not-a-uuid", "")
	expect(t, st, body, 404, `{"error":"user not found"}`)

	st, body = h.api(t, "PATCH", "/api/users/"+userA.ID, `{"phone":"0911","fullName":"Văn A"}`)
	expectStatus(t, st, body, 200)
	if u := decode[userResponse](t, body).User; u.Phone != "0911" || u.FullName != "Văn A" || u.Email != "a@example.test" {
		t.Fatalf("patched %+v", u)
	}

	// User thường: không vào được API admin.
	h.logout()
	h.login(t, "a@example.test", userPassword)
	st, body = h.api(t, "GET", "/api/users", "")
	expect(t, st, body, 403, `{"error":"admin only"}`)
	st, body = h.api(t, "GET", "/api/cards", "")
	expect(t, st, body, 403, `{"error":"admin only"}`)

	// Đổi mật khẩu của mình.
	st, body = h.api(t, "PUT", "/api/auth/password", `{"currentPassword":"wrong-pass","newPassword":"new-password"}`)
	expectStatus(t, st, body, 401)
	st, body = h.api(t, "PUT", "/api/auth/password", `{"currentPassword":"`+userPassword+`","newPassword":"new-password"}`)
	expectStatus(t, st, body, 204)
	st, body = h.api(t, "GET", "/api/auth/me", "") // phiên hiện tại vẫn giữ
	expectStatus(t, st, body, 200)

	// Admin khoá tài khoản -> user bị đăng xuất.
	userClient := h.client
	h.client = &http.Client{}
	h.logout()
	h.login(t, adminEmail, adminPass)
	st, body = h.api(t, "PATCH", "/api/users/"+userA.ID, `{"active":false}`)
	expectStatus(t, st, body, 200)
	adminClient := h.client
	h.client = userClient
	st, body = h.api(t, "GET", "/api/auth/me", "")
	expectStatus(t, st, body, 401)
	st, body = h.api(t, "POST", "/api/auth/login", `{"email":"a@example.test","password":"new-password"}`)
	expect(t, st, body, 403, `{"error":"account disabled"}`)
	h.client = adminClient

	// Không được bỏ admin cuối cùng.
	me := decode[userResponse](t, func() string { _, b := h.api(t, "GET", "/api/auth/me", ""); return b }()).User
	st, body = h.api(t, "PATCH", "/api/users/"+me.ID, `{"role":"user"}`)
	expect(t, st, body, 409, `{"error":"cannot remove the last active admin"}`)
	st, body = h.api(t, "DELETE", "/api/users/"+me.ID, "")
	expect(t, st, body, 409, `{"error":"cannot remove the last active admin"}`)

	st, body = h.api(t, "DELETE", "/api/users/"+userA.ID, "")
	expectStatus(t, st, body, 204)
	st, body = h.api(t, "DELETE", "/api/users/"+userA.ID, "")
	expectStatus(t, st, body, 404)
}

func TestElevation(t *testing.T) {
	h := newHarness(t)
	h.login(t, adminEmail, adminPass)
	h.app.handleMQTTMessage("smartlock/device/d1/card/enroll", "C1")
	_, body := h.api(t, "POST", "/api/users", `{"fullName":"B","email":"b@example.test"}`)
	userB := decode[userResponse](t, body).User

	// Chưa nâng quyền: không gắn thẻ được.
	st, body := h.api(t, "POST", "/api/cards/C1/assign", `{"userId":"`+userB.ID+`"}`)
	expect(t, st, body, 403, `{"error":"master verification required"}`)

	st, body = h.api(t, "POST", "/api/auth/elevate", `{"masterPassword":"000000"}`)
	expect(t, st, body, 401, `{"error":"wrong master password"}`)
	if len(h.mail.all()) != 0 {
		t.Fatal("OTP sent for wrong master password")
	}
	st, body = h.api(t, "POST", "/api/auth/elevate", `{"masterPassword":"`+testMaster+`"}`)
	expectStatus(t, st, body, 200)
	mails := h.mail.all()
	if len(mails) != 1 || mails[0].to != adminEmail || otpFromText(mails[0].text) == "" {
		t.Fatalf("mail %v", mails)
	}
	if len(h.pub.all()) != 1 { // chỉ có enroll result, OTP web không gửi xuống board
		t.Fatalf("published %v", h.pub.all())
	}
	st, body = h.api(t, "POST", "/api/auth/elevate/verify", `{"code":"999999x"}`)
	expect(t, st, body, 401, `{"error":"invalid or expired OTP"}`)
	st, body = h.api(t, "POST", "/api/auth/elevate/verify", `{"code":"`+otpFromText(mails[0].text)+`"}`)
	expectStatus(t, st, body, 200)

	_, body = h.api(t, "GET", "/api/auth/me", "")
	if decode[struct {
		ElevatedUntil *time.Time `json:"elevatedUntil"`
	}](t, body).ElevatedUntil == nil {
		t.Fatalf("not elevated: %s", body)
	}
	st, body = h.api(t, "POST", "/api/cards/C1/assign", `{"userId":"`+userB.ID+`"}`)
	expectStatus(t, st, body, 200)

	// User thường không được nâng quyền.
	h.api(t, "PUT", "/api/users/"+userB.ID+"/password", `{"password":"`+userPassword+`"}`)
	h.logout()
	h.login(t, "b@example.test", userPassword)
	st, body = h.api(t, "POST", "/api/auth/elevate", `{"masterPassword":"`+testMaster+`"}`)
	expect(t, st, body, 403, `{"error":"admin only"}`)
}

func TestCardsFlow(t *testing.T) {
	h := newHarness(t)
	h.login(t, adminEmail, adminPass)
	h.elevate(t)

	// Board quét thẻ trong chế độ đăng ký -> thẻ pending.
	h.app.handleMQTTMessage("smartlock/device/d1/card/enroll", " AB12 ")
	h.app.handleMQTTMessage("smartlock/device/d1/card/enroll", "AB12")
	st, body := h.api(t, "GET", "/api/cards?status=pending", "")
	expectStatus(t, st, body, 200)
	cards := decode[cardsResponse](t, body).Cards
	if len(cards) != 1 || cards[0].UID != "AB12" || cards[0].Status != "pending" || cards[0].DeviceID != "d1" || cards[0].User != nil {
		t.Fatalf("cards %+v", cards)
	}
	st, body = h.api(t, "GET", "/api/cards?status=weird", "")
	expectStatus(t, st, body, 400)

	// Thẻ pending chưa mở được cửa.
	h.app.handleMQTTMessage("smartlock/device/d1/card/verify", "AB12")

	_, body = h.api(t, "POST", "/api/users", `{"fullName":"Owner","email":"owner@example.test"}`)
	owner := decode[userResponse](t, body).User

	st, body = h.api(t, "PATCH", "/api/cards/AB12", `{"status":"active"}`)
	expect(t, st, body, 409, `{"error":"card has no user"}`)
	st, body = h.api(t, "POST", "/api/cards/AB12/assign", `{"userId":"00000000-0000-0000-0000-000000000000"}`)
	expect(t, st, body, 404, `{"error":"user not found"}`)
	st, body = h.api(t, "POST", "/api/cards/NOPE/assign", `{"userId":"`+owner.ID+`"}`)
	expect(t, st, body, 404, `{"error":"card not found"}`)
	st, body = h.api(t, "POST", "/api/cards/AB12/assign", `{"userId":"`+owner.ID+`"}`)
	expectStatus(t, st, body, 200)
	if c := decode[cardResponse](t, body).Card; c.Status != "active" || c.User == nil || c.User.Email != "owner@example.test" || c.AssignedAt == nil {
		t.Fatalf("assigned %+v", c)
	}

	h.app.handleMQTTMessage("smartlock/device/d2/card/verify", "AB12")
	got := h.pub.all()
	want := []published{
		{"smartlock/device/d1/card/enroll/result", "ok"},
		{"smartlock/device/d1/card/enroll/result", "duplicate"},
		{"smartlock/device/d1/card/sync", `{"cards":[]}`},
		{"smartlock/device/d1/card/verify/result", "invalid"},
		{"smartlock/device/d1/card/sync", `{"cards":[{"uid":"AB12","userId":"` + owner.ID + `"}]}`},
		{"smartlock/device/d2/card/verify/result", "valid"},
	}
	if len(got) != 7 || got[6].topic != "smartlock/device/d2/otp" {
		t.Fatalf("published %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("published %v, want %v", got, want)
		}
	}
	if m := h.mail.all(); m[len(m)-1].to != "owner@example.test" || !h.app.otp.Verify("d2", got[6].payload) {
		t.Fatalf("access OTP mail %v", m)
	}

	// Khoá thẻ -> invalid; mở lại -> valid.
	st, body = h.api(t, "PATCH", "/api/cards/AB12", `{"status":"disabled"}`)
	expectStatus(t, st, body, 200)
	h.app.handleMQTTMessage("smartlock/device/d2/card/verify", "AB12")
	if messages := h.pub.all(); messages[len(messages)-1] != (published{"smartlock/device/d2/card/verify/result", "invalid"}) {
		t.Fatalf("disabled card: %v", messages[len(messages)-1])
	}

	// Xoá user -> thẻ quay về pending.
	h.api(t, "PATCH", "/api/cards/AB12", `{"status":"active"}`)
	st, body = h.api(t, "DELETE", "/api/users/"+owner.ID, "")
	expectStatus(t, st, body, 204)
	_, body = h.api(t, "GET", "/api/cards", "")
	if c := decode[cardsResponse](t, body).Cards; len(c) != 1 || c[0].Status != "pending" || c[0].User != nil {
		t.Fatalf("after delete user %+v", c)
	}

	st, body = h.api(t, "DELETE", "/api/cards/AB12", "")
	expectStatus(t, st, body, 204)
	st, body = h.api(t, "DELETE", "/api/cards/AB12", "")
	expect(t, st, body, 404, `{"error":"card not found"}`)
}

// sseReader đọc từng sự kiện SSE ("event: x\ndata: y").
type sseReader struct {
	t  *testing.T
	rd *bufio.Reader
}

func (h *harness) openEvents(t *testing.T) (*sseReader, func()) {
	t.Helper()
	req, _ := http.NewRequest("GET", h.srv.URL+"/api/events", nil)
	res, err := h.client.Do(req) //nolint:bodyclose // đóng bằng hàm trả về
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("events: %d %v", res.StatusCode, res.Header)
	}
	r := &sseReader{t: t, rd: bufio.NewReader(res.Body)}
	if ev := r.raw(); ev != ": connected\n" {
		t.Fatalf("first event %q", ev)
	}
	return r, func() { _ = res.Body.Close() }
}

func (r *sseReader) raw() string {
	r.t.Helper()
	var sb strings.Builder
	for {
		line, err := r.rd.ReadString('\n')
		if err != nil {
			r.t.Fatal(err)
		}
		if line == "\n" {
			return sb.String()
		}
		sb.WriteString(line)
	}
}

// next trả (type, data) của sự kiện kế tiếp.
func (r *sseReader) next() (string, string) {
	r.t.Helper()
	ev := r.raw()
	typ, data, ok := strings.Cut(ev, "\n")
	if !ok || !strings.HasPrefix(typ, "event: ") || !strings.HasPrefix(data, "data: ") {
		r.t.Fatalf("bad event %q", ev)
	}
	return strings.TrimPrefix(typ, "event: "), strings.TrimSuffix(strings.TrimPrefix(data, "data: "), "\n")
}

func (r *sseReader) expect(wantType, wantDataPrefix string) string {
	r.t.Helper()
	typ, data := r.next()
	if typ != wantType || !strings.HasPrefix(data, wantDataPrefix) {
		r.t.Fatalf("got %s %s, want %s %s...", typ, data, wantType, wantDataPrefix)
	}
	return data
}

func TestEnrollFlowEvents(t *testing.T) {
	h := newHarness(t)
	h.login(t, adminEmail, adminPass)
	ev, closeEv := h.openEvents(t)
	defer closeEv()
	ev.expect("cards", `{"cards":[]}`)

	// Chưa biết mạch nào: phải chỉ định deviceId. Chưa nâng quyền: bị chặn.
	st, body := h.api(t, "POST", "/api/enroll/start", `{}`)
	expect(t, st, body, 403, `{"error":"master verification required"}`)
	h.elevate(t)
	st, body = h.api(t, "POST", "/api/enroll/start", `{}`)
	expect(t, st, body, 400, `{"error":"deviceId is required"}`)
	st, body = h.api(t, "POST", "/api/enroll/start", `{"deviceId":"a/#"}`)
	expect(t, st, body, 400, `{"error":"invalid deviceId"}`)

	// Mạch d1 đã gửi MQTT -> là mạch duy nhất, không cần chỉ định.
	h.app.handleMQTTMessage("smartlock/device/d1/otp/request", "")
	_, body = h.api(t, "GET", "/api/devices", "")
	if !strings.Contains(body, `"id":"d1"`) {
		t.Fatalf("devices %s", body)
	}
	st, body = h.api(t, "POST", "/api/enroll/start", `{}`)
	expectStatus(t, st, body, 200)
	started := decode[enrollStatus](t, body)
	if started.State != "started" || started.DeviceID != "d1" || started.StartedBy != adminEmail || started.ExpiresAt <= time.Now().UnixMilli() {
		t.Fatalf("started %+v", started)
	}
	if last := h.pub.all()[len(h.pub.all())-1]; last != (published{"smartlock/device/d1/card/enroll/start", "1"}) {
		t.Fatalf("published %v", last)
	}
	ev.expect("enroll", `{"state":"started","deviceId":"d1","startedBy":"admin@example.test"`)

	h.app.handleMQTTMessage("smartlock/device/d1/card/enroll/state", "ready")
	ev.expect("enroll", `{"state":"ready","deviceId":"d1","startedBy":"admin@example.test","expiresAt":`)
	h.app.handleMQTTMessage("smartlock/device/d1/card/enroll/state", "bogus") // bỏ qua

	// Web mở lại trang: vẫn thấy phiên đang chạy.
	_, body = h.api(t, "GET", "/api/enroll", "")
	if !strings.HasPrefix(body, `{"enroll":{"state":"ready","deviceId":"d1"`) {
		t.Fatalf("enroll %s", body)
	}

	h.app.handleMQTTMessage("smartlock/device/d1/card/enroll", "CA:FE")
	ev.expect("card.scanned", `{"card":{"uid":"CA:FE","status":"pending","deviceId":"d1"`)
	ev.expect("enroll", `{"state":"scanned","deviceId":"d1","uid":"CA:FE"`)
	ev.expect("cards", `{"cards":[{"uid":"CA:FE","status":"pending"`)

	// Quét lại thẻ đã có: added=false.
	h.app.handleMQTTMessage("smartlock/device/d1/card/enroll", "CA:FE")
	if data := ev.expect("card.scanned", `{"card":{"uid":"CA:FE"`); !strings.HasSuffix(data, `"added":false}`) {
		t.Fatalf("rescan %s", data)
	}
	ev.expect("enroll", `{"state":"scanned"`)
	ev.expect("cards", `{"cards":[`)

	st, body = h.api(t, "POST", "/api/enroll/cancel", `{"deviceId":"d1"}`)
	expectStatus(t, st, body, 204)
	if last := h.pub.all()[len(h.pub.all())-1]; last != (published{"smartlock/device/d1/card/enroll/cancel", "1"}) {
		t.Fatalf("published %v", last)
	}
	ev.expect("enroll", `{"state":"cancelled","deviceId":"d1"`)
}

func TestEventsForUsers(t *testing.T) {
	h := newHarness(t)
	h.login(t, adminEmail, adminPass)
	h.api(t, "POST", "/api/users", `{"fullName":"U","email":"u@example.test","password":"`+userPassword+`"}`)
	h.logout()
	h.login(t, "u@example.test", userPassword)
	ev, closeEv := h.openEvents(t)
	defer closeEv()

	// User thường: không nhận sự kiện của admin, chỉ sự kiện công khai hoặc của chính mình.
	h.app.handleMQTTMessage("smartlock/device/d1/card/enroll", "AA")
	_, me := h.api(t, "GET", "/api/auth/me", "")
	myID := decode[userResponse](t, me).User.ID
	h.app.events.Publish(Event{Type: "test.other", Data: 1, UserID: "someone-else"})
	h.app.events.Publish(Event{Type: "test.mine", Data: 2, UserID: myID})
	h.app.events.Publish(Event{Type: "test.public", Data: 3})
	ev.expect("test.mine", "2")
	ev.expect("test.public", "3")

	st, body := h.api(t, "GET", "/api/devices", "")
	expect(t, st, body, 403, `{"error":"admin only"}`)
}

func TestEventHubSlowClient(t *testing.T) {
	hub := newEventHub()
	sub, unsubscribe := hub.subscribe(store.User{Role: store.RoleAdmin})
	for i := range eventBuffer + 1 {
		hub.Publish(Event{Type: "x", Data: i})
	}
	n := 0
	for range sub.ch {
		n++
	}
	if n != eventBuffer {
		t.Fatalf("received %d", n)
	}
	unsubscribe() // gọi sau khi đã bị ngắt: không panic
}

func accessMsg(uid, method, result, reason string, ageMs int64) string {
	b, _ := json.Marshal(map[string]any{"uid": uid, "method": method, "result": result, "reason": reason, "ageMs": ageMs})
	return string(b)
}

func TestAccessLogs(t *testing.T) {
	h := newHarness(t)
	h.login(t, adminEmail, adminPass)
	h.elevate(t)
	h.app.handleMQTTMessage("smartlock/device/d1/card/enroll", "AA")
	_, body := h.api(t, "POST", "/api/users", `{"fullName":"An","email":"an@example.test","password":"`+userPassword+`"}`)
	an := decode[userResponse](t, body).User
	h.api(t, "POST", "/api/cards/AA/assign", `{"userId":"`+an.ID+`"}`)

	ev, closeEv := h.openEvents(t)
	defer closeEv()
	ev.expect("cards", `{"cards":[`)
	ev.expect("enroll", `{"state":"scanned"`)

	h.app.handleMQTTMessage("smartlock/device/d1/access/log", accessMsg("AA", "otp", "granted", "card+face+otp", 0))
	data := ev.expect("access", `{"id":`)
	if !strings.Contains(data, `"cardUid":"AA","method":"otp","result":"granted"`) || !strings.Contains(data, `"email":"an@example.test"`) {
		t.Fatalf("access event %s", data)
	}
	// Thẻ lạ bị từ chối; log gửi lại sau 2 giờ mất mạng.
	h.app.handleMQTTMessage("smartlock/device/d1/access/log", accessMsg("ZZ", "card", "denied", "No info", 0))
	h.app.handleMQTTMessage("smartlock/device/d1/access/log", accessMsg("AA", "offline", "granted", "card+face", 2*3600*1000))
	// Payload sai: bỏ qua.
	h.app.handleMQTTMessage("smartlock/device/d1/access/log", "not json")
	h.app.handleMQTTMessage("smartlock/device/d1/access/log", accessMsg("AA", "magic", "granted", "", 0))
	ev.expect("access", `{"id":`)
	ev.expect("access", `{"id":`)

	st, body := h.api(t, "GET", "/api/access-logs", "")
	expectStatus(t, st, body, 200)
	logs := decode[accessLogsResponse](t, body)
	if len(logs.Logs) != 3 || logs.NextBefore != nil {
		t.Fatalf("logs %+v", logs)
	}
	if l := logs.Logs[0]; l.CardUID != "AA" || l.Method != "offline" || time.Since(l.CreatedAt) < 119*time.Minute {
		t.Fatalf("offline log %+v", l)
	}
	if l := logs.Logs[1]; l.CardUID != "ZZ" || l.User != nil || l.Result != "denied" {
		t.Fatalf("denied log %+v", l)
	}

	// Lọc và phân trang.
	_, body = h.api(t, "GET", "/api/access-logs?result=denied", "")
	if n := len(decode[accessLogsResponse](t, body).Logs); n != 1 {
		t.Fatalf("denied filter %d", n)
	}
	_, body = h.api(t, "GET", "/api/access-logs?userId="+an.ID+"&limit=1", "")
	page := decode[accessLogsResponse](t, body)
	if len(page.Logs) != 1 || page.NextBefore == nil {
		t.Fatalf("page %+v", page)
	}
	_, body = h.api(t, "GET", "/api/access-logs?userId="+an.ID+"&limit=1&before="+strconv.FormatInt(*page.NextBefore, 10), "")
	if p2 := decode[accessLogsResponse](t, body); len(p2.Logs) != 1 || p2.Logs[0].ID >= page.Logs[0].ID {
		t.Fatalf("page 2 %+v", p2)
	}
	from := url.QueryEscape(time.Now().Add(-time.Hour).Format(time.RFC3339))
	_, body = h.api(t, "GET", "/api/access-logs?from="+from, "")
	if n := len(decode[accessLogsResponse](t, body).Logs); n != 2 {
		t.Fatalf("from filter %d", n)
	}
	for _, q := range []string{"method=x", "result=x", "from=yesterday", "limit=0", "limit=500", "before=-1"} {
		st, body = h.api(t, "GET", "/api/access-logs?"+q, "")
		expectStatus(t, st, body, 400)
	}

	// User chỉ thấy lượt của mình, không vào được API admin.
	h.logout()
	h.login(t, "an@example.test", userPassword)
	st, body = h.api(t, "GET", "/api/access-logs", "")
	expectStatus(t, st, body, 403)
	_, body = h.api(t, "GET", "/api/me/access-logs?userId=someone-else", "")
	if mine := decode[accessLogsResponse](t, body).Logs; len(mine) != 2 || mine[0].User.ID != an.ID || mine[1].User.ID != an.ID {
		t.Fatalf("my logs %+v", mine)
	}
}

func TestStatsOverview(t *testing.T) {
	h := newHarness(t)
	h.login(t, adminEmail, adminPass)
	h.elevate(t)
	h.app.handleMQTTMessage("smartlock/device/d1/card/enroll", "AA")
	h.app.handleMQTTMessage("smartlock/device/d1/card/enroll", "PENDING")
	_, body := h.api(t, "POST", "/api/users", `{"fullName":"An","email":"an@example.test","password":"`+userPassword+`"}`)
	an := decode[userResponse](t, body).User
	h.api(t, "POST", "/api/cards/AA/assign", `{"userId":"`+an.ID+`"}`)

	h.app.handleMQTTMessage("smartlock/device/d1/access/log", accessMsg("AA", "otp", "granted", "", 0))
	h.app.handleMQTTMessage("smartlock/device/d1/access/log", accessMsg("AA", "otp", "granted", "", 26*3600*1000))
	for range 3 {
		h.app.handleMQTTMessage("smartlock/device/d1/access/log", accessMsg("BAD", "card", "denied", "No info", 0))
	}
	h.app.handleMQTTMessage("smartlock/device/d1/status", "online")

	st, body := h.api(t, "GET", "/api/stats/overview", "")
	expectStatus(t, st, body, 200)
	var o struct {
		store.Overview
		TimeZone string       `json:"timeZone"`
		Devices  []deviceInfo `json:"devices"`
	}
	if err := json.Unmarshal([]byte(body), &o); err != nil {
		t.Fatal(err)
	}
	if o.Today.Granted < 1 || o.Today.Denied != 3 || len(o.Week) != 7 || o.ByMethod["card"] != 3 || o.ByMethod["otp"] != 2 {
		t.Fatalf("overview %s", body)
	}
	total := 0
	for _, d := range o.Week {
		total += d.Granted
	}
	if total != 2 || o.LastAccess == nil || len(o.Recent) != 5 {
		t.Fatalf("week/recent %s", body)
	}
	if o.Users == nil || o.Users.Total != 2 || o.Users.WithoutFace != 2 || o.Users.WithoutCard != 1 {
		t.Fatalf("users %+v", o.Users)
	}
	if o.Cards == nil || o.Cards.Active != 1 || o.Cards.Pending != 1 {
		t.Fatalf("cards %+v", o.Cards)
	}
	if len(o.DeniedBursts) != 1 || o.DeniedBursts[0].CardUID != "BAD" || o.DeniedBursts[0].Count != 3 {
		t.Fatalf("bursts %+v", o.DeniedBursts)
	}
	if o.TimeZone != "Asia/Ho_Chi_Minh" || len(o.Devices) != 1 || o.Devices[0].Online == nil || !*o.Devices[0].Online {
		t.Fatalf("tz/devices %s", body)
	}

	// User: chỉ số liệu của mình, không có phần admin.
	h.logout()
	h.login(t, "an@example.test", userPassword)
	_, body = h.api(t, "GET", "/api/stats/overview", "")
	if strings.Contains(body, `"users":`) || strings.Contains(body, `"deniedBursts"`) || strings.Contains(body, "BAD") {
		t.Fatalf("user overview leaks admin data: %s", body)
	}
	var mine store.Overview
	_ = json.Unmarshal([]byte(body), &mine)
	if mine.Today.Denied != 0 || len(mine.Recent) != 2 {
		t.Fatalf("user overview %s", body)
	}
}

func TestFaceFlow(t *testing.T) {
	h := newHarness(t)
	h.login(t, adminEmail, adminPass)
	h.app.handleMQTTMessage("smartlock/device/d1/card/enroll", "AA")

	st, body := h.api(t, "POST", "/api/face/enroll", `{"uid":"AA"}`)
	expect(t, st, body, 403, `{"error":"master verification required"}`)
	h.elevate(t)
	st, body = h.api(t, "POST", "/api/face/enroll", `{"uid":"NOPE"}`)
	expect(t, st, body, 404, `{"error":"card not found"}`)
	st, body = h.api(t, "POST", "/api/face/enroll", `{"uid":"AA"}`)
	expectStatus(t, st, body, 202)
	if last := h.pub.all()[len(h.pub.all())-1]; last != (published{"smartlock/device/d1/face/enroll/start", "AA"}) {
		t.Fatalf("published %v", last)
	}
	st, body = h.api(t, "POST", "/api/face/capture", `{"deviceId":"d1"}`)
	expectStatus(t, st, body, 202)
	if last := h.pub.all()[len(h.pub.all())-1]; last != (published{"smartlock/device/d1/face/capture", "1"}) {
		t.Fatalf("published %v", last)
	}
	st, body = h.api(t, "POST", "/api/face/cancel", `{}`)
	expectStatus(t, st, body, 202)
	if last := h.pub.all()[len(h.pub.all())-1]; last != (published{"smartlock/device/d1/face/cancel", "1"}) {
		t.Fatalf("published %v", last)
	}

	ev, closeEv := h.openEvents(t)
	defer closeEv()
	ev.expect("cards", `{"cards":[`)
	ev.expect("enroll", `{"state":"scanned","deviceId":"d1","uid":"AA"`) // phiên quét thẻ vẫn còn hạn
	h.app.handleMQTTMessage("smartlock/device/d1/face/status", `{"phase":"enroll","state":"prompt","uid":"AA","sample":0,"total":3,"message":"Look straight"}`)
	ev.expect("face", `{"phase":"enroll","state":"prompt","uid":"AA","sample":0,"total":3,"message":"Look straight","deviceId":"d1"}`)
	h.app.handleMQTTMessage("smartlock/device/d1/face/status", `{"phase":"enroll","state":"done","uid":"AA","sample":3,"total":3,"message":"Face enrolled"}`)
	ev.expect("cards", `{"cards":[{"uid":"AA","status":"pending"`)
	ev.expect("face", `{"phase":"enroll","state":"done"`)
	h.app.handleMQTTMessage("smartlock/device/d1/face/status", `{"phase":"bogus"}`)

	_, body = h.api(t, "GET", "/api/cards", "")
	if c := decode[cardsResponse](t, body).Cards; c[0].FaceSamples != 3 {
		t.Fatalf("face samples %+v", c)
	}
	_, body = h.api(t, "POST", "/api/users", `{"fullName":"An","email":"an@example.test"}`)
	an := decode[userResponse](t, body).User
	if an.FaceEnrolled {
		t.Fatal("new user has a face")
	}
	h.api(t, "POST", "/api/cards/AA/assign", `{"userId":"`+an.ID+`"}`)
	_, body = h.api(t, "GET", "/api/users/"+an.ID, "")
	if u := decode[userResponse](t, body).User; !u.FaceEnrolled || u.FaceSamples != 3 {
		t.Fatalf("user face %+v", u)
	}

	// Trạng thái mạch: online -> offline (LWT).
	ev.expect("cards", `{"cards":[`) // từ lượt gắn thẻ
	h.app.handleMQTTMessage("smartlock/device/d1/status", "offline")
	ev.expect("device", `{"id":"d1","online":false`)
}

func TestMQTTMisc(t *testing.T) {
	h := newHarness(t)
	h.app.handleMQTTMessage("smartlock/device/d3/otp/request", "")
	got := h.pub.all()
	if len(got) != 1 || got[0].topic != "smartlock/device/d3/otp" || h.mail.all()[0].to != "master@example.test" {
		t.Fatalf("published %v mail %v", got, h.mail.all())
	}
	// deviceId rỗng / topic ngắn / uid rỗng: bỏ qua.
	h.app.handleMQTTMessage("smartlock/device//card/verify", "AB12")
	h.app.handleMQTTMessage("x/y", "AB12")
	h.app.handleMQTTMessage("smartlock/device/d1/card/enroll", "  ")
	if len(h.pub.all()) != 1 {
		t.Fatalf("expected no publish: %v", h.pub.all())
	}
}

func TestOTPHTTP(t *testing.T) {
	h := newHarness(t)
	h.login(t, adminEmail, adminPass)
	for _, tc := range []struct {
		path, body, want string
	}{
		{"/api/otp", "{", `{"error":"invalid JSON body"}`},
		{"/api/otp", "", `{"error":"deviceId is required"}`},
		{"/api/otp", `{"deviceId":"d1","email":"ab"}`, `{"error":"email is required"}`},
		{"/api/otp/verify", `{"deviceId":"d1"}`, `{"error":"deviceId and code are required"}`},
	} {
		st, _, body := h.do(t, "POST", tc.path, "application/json", tc.body)
		expect(t, st, body, 400, tc.want)
	}
	st, _, body := h.do(t, "POST", "/api/otp", "application/json", `{"deviceId":"d1","email":"user@example.test"}`)
	expectStatus(t, st, body, 200)
	code := h.pub.all()[0].payload
	st, _, body = h.do(t, "POST", "/api/otp/verify", "application/json", `{"deviceId":"d1","code":"`+code+`"}`)
	expect(t, st, body, 200, `{"valid":true}`)
}

func TestLegacyMigration(t *testing.T) {
	db := openTestStore(t, `CREATE TABLE users (
		uid TEXT PRIMARY KEY, email TEXT NOT NULL DEFAULT '', face_object_key TEXT NOT NULL DEFAULT '',
		position BIGINT NOT NULL DEFAULT 0, created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW());
		INSERT INTO users (uid, email) VALUES ('U1', 'Old@Example.test'), ('U2', ''), ('U3', 'old@example.test');`)
	ctx := context.Background()
	users, err := db.ListUsers(ctx)
	if err != nil || len(users) != 1 || !strings.EqualFold(users[0].Email, "old@example.test") || users[0].HasPassword || users[0].Role != "user" {
		t.Fatalf("users %+v %v", users, err)
	}
	cards, err := db.ListCards(ctx, "")
	if err != nil || len(cards) != 3 {
		t.Fatalf("cards %+v %v", cards, err)
	}
	status := map[string]string{}
	for _, c := range cards {
		status[c.UID] = c.Status
	}
	if status["U1"] != "active" || status["U2"] != "pending" || status["U3"] != "active" {
		t.Fatalf("status %v", status)
	}
	// Mở lại: migration không chạy lần hai.
	if _, err := db.ListCards(ctx, "active"); err != nil {
		t.Fatal(err)
	}
}

func TestAttemptLimiter(t *testing.T) {
	l := newAttemptLimiter(3, time.Minute)
	now := time.Unix(0, 0)
	l.now = func() time.Time { return now }
	for range 2 {
		l.Fail("k")
	}
	if l.Blocked("k") != 0 {
		t.Fatal("blocked too early")
	}
	l.Fail("k")
	if l.Blocked("k") != time.Minute {
		t.Fatalf("blocked %v", l.Blocked("k"))
	}
	now = now.Add(time.Minute)
	if l.Blocked("k") != 0 {
		t.Fatal("still blocked")
	}
	l.Fail("k")
	l.Reset("k")
	if l.Blocked("k") != 0 {
		t.Fatal("reset failed")
	}
}

func TestCamera(t *testing.T) {
	h := newHarnessNoDB(t)
	st, _, body := h.do(t, "GET", "/api/camera/state", "", "")
	expect(t, st, body, 200, `{"state":"IDLE"}`)
	st, _, body = h.do(t, "GET", "/api/camera/frame", "", "")
	expect(t, st, body, 404, `{"error":"no camera frame"}`)

	st, _, body = h.do(t, "POST", "/api/camera/frame", "image/png", "x")
	expect(t, st, body, 415, `{"error":"Content-Type must be image/jpeg"}`)
	st, _, body = h.do(t, "POST", "/api/camera/frame", "image/jpeg", "")
	expect(t, st, body, 400, `{"error":"empty camera frame"}`)
	st, _, body = h.do(t, "POST", "/api/camera/frame", "image/jpeg", strings.Repeat("x", 17))
	expect(t, st, body, 413, `{"error":"camera frame too large"}`)

	// WebSocket: nhận state rồi frame mới nhất (chưa có), rồi frame/state mới.
	ws, err := h.dialWS("/api/camera/stream?x=1", http.Header{"Origin": {"http://localhost:3000"}})
	if err != nil {
		t.Fatal(err)
	}
	readWS := func(wantKind int, want string) {
		t.Helper()
		_ = ws.SetReadDeadline(time.Now().Add(3 * time.Second))
		kind, data, err := ws.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		if kind != wantKind || string(data) != want {
			t.Fatalf("ws got %d %q, want %d %q", kind, data, wantKind, want)
		}
	}
	readWS(websocket.TextMessage, `{"type":"state","state":"IDLE"}`)

	st, _, body = h.do(t, "POST", "/api/camera/frame", "image/jpeg", "JPEG1")
	expect(t, st, body, 200, `{"success":true,"size":5}`)
	readWS(websocket.BinaryMessage, "JPEG1")
	if f := <-h.forwarded; f != "/frame image/jpeg JPEG1" {
		t.Fatalf("forwarded %q", f)
	}
	st, hdr, body := h.do(t, "GET", "/api/camera/frame", "", "")
	expect(t, st, body, 200, "JPEG1")
	if hdr.Get("Content-Type") != "image/jpeg" || hdr.Get("Cache-Control") != "no-store" || hdr.Get("Content-Length") != "5" {
		t.Fatalf("headers: %v", hdr)
	}

	for _, tc := range []struct{ body, want string }{
		{"{", `{"error":"invalid camera state payload"}`},
		{"null", `{"error":"invalid camera state payload"}`},
		{"", `{"error":"invalid camera state"}`},
		{`{"state":"IDLE"}`, `{"error":"invalid camera state"}`},
		{`{"state":1}`, `{"error":"invalid camera state"}`},
	} {
		st, _, body = h.do(t, "POST", "/api/camera/state", "application/json", tc.body)
		expect(t, st, body, 400, tc.want)
	}
	st, _, body = h.do(t, "POST", "/api/camera/state", "application/json", `{"state":"STREAMING"}`)
	expect(t, st, body, 200, `{"success":true,"state":"STREAMING"}`)
	readWS(websocket.TextMessage, `{"type":"state","state":"STREAMING"}`)
	if f := <-h.forwarded; f != `/state application/json {"state":"STREAMING"}` {
		t.Fatalf("forwarded %q", f)
	}
	st, _, body = h.do(t, "GET", "/api/camera/state", "", "")
	expect(t, st, body, 200, `{"state":"STREAMING"}`)

	st, _, body = h.do(t, "POST", "/api/camera/frame", "image/jpeg", "FINAL", "X-Camera-Capture", "final")
	expect(t, st, body, 200, `{"success":true,"size":5}`)
	readWS(websocket.BinaryMessage, "FINAL")
	readWS(websocket.TextMessage, `{"type":"state","state":"STOPPED"}`)
	saved, err := os.ReadFile(filepath.Join(h.app.captureDir, "latest.jpg"))
	if err != nil || string(saved) != "FINAL" {
		t.Fatalf("saved %q %v", saved, err)
	}

	// Client mới nhận state hiện tại rồi frame mới nhất.
	ws, err = h.dialWS("/api/camera/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	readWS(websocket.TextMessage, `{"type":"state","state":"STOPPED"}`)
	readWS(websocket.BinaryMessage, "FINAL")

	// Upgrade ở path khác: đóng socket.
	if _, err := h.dialWS("/api/other", nil); err == nil {
		t.Fatal("expected upgrade on other path to fail")
	}
}

func TestOTPService(t *testing.T) {
	s := newOTPService(6, 5*time.Minute)
	now := time.Unix(1000, 0)
	s.now = func() time.Time { return now }
	rec, err := s.Issue("d", "e@x")
	if err != nil || len(rec.Code) != 6 || rec.ExpiresAt != now.UnixMilli()+300000 {
		t.Fatalf("%+v %v", rec, err)
	}
	now = now.Add(5 * time.Minute) // expiresAt <= now -> hết hạn
	if s.Verify("d", rec.Code) {
		t.Fatal("expired OTP accepted")
	}
	for range 200 {
		c, _ := generateOTP(6)
		if len(c) != 6 || strings.Trim(c, "0123456789") != "" {
			t.Fatalf("bad code %q", c)
		}
	}
}

func TestDotEnvLine(t *testing.T) {
	for _, tc := range []struct{ line, key, value string }{
		{"A=1", "A", "1"},
		{"export B = two ", "B", "two"},
		{`C="x\ny" # c`, "C", "x\ny"},
		{"D='a # b'", "D", "a # b"},
		{"E=v # comment", "E", "v"},
		{"F=", "F", ""},
		{"MQTT_BROKER_URL=mqtt://1.2.3.4:1883", "MQTT_BROKER_URL", "mqtt://1.2.3.4:1883"},
	} {
		k, v, ok := parseDotEnvLine(tc.line)
		if !ok || k != tc.key || v != tc.value {
			t.Fatalf("%q -> %q %q %v", tc.line, k, v, ok)
		}
	}
	for _, line := range []string{"", "# x", "=x", "noequals"} {
		if _, _, ok := parseDotEnvLine(line); ok {
			t.Fatalf("%q should be skipped", line)
		}
	}
}

// /api/otp (OTP của board) không được dùng để vượt qua bước mật khẩu master.
func TestOTPEndpointCannotElevate(t *testing.T) {
	h := newHarness(t)
	h.login(t, adminEmail, adminPass)
	u, _ := url.Parse(h.srv.URL)
	var tok string
	for _, c := range h.client.Jar.Cookies(u) {
		if c.Name == sessionCookie {
			tok = c.Value
		}
	}
	key := "web:" + hashToken(tok)
	st, body := h.api(t, "POST", "/api/otp", `{"deviceId":"`+key+`","email":"attacker@example.test"}`)
	expectStatus(t, st, body, 200)
	code := otpFromText(h.mail.all()[len(h.mail.all())-1].text)
	st, body = h.api(t, "POST", "/api/auth/elevate/verify", `{"code":"`+code+`"}`)
	expect(t, st, body, 401, `{"error":"invalid or expired OTP"}`)
}

func TestAssignDisabledCard(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	if _, err := h.db.EnrollCard(ctx, "DD:01", "d1"); err != nil {
		t.Fatal(err)
	}
	u, err := h.db.CreateUser(ctx, store.NewUser{FullName: "A", Email: "a@example.test"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.AssignCard(ctx, "DD:01", u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.SetCardStatus(ctx, "DD:01", "disabled"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.AssignCard(ctx, "DD:01", u.ID); !errors.Is(err, store.ErrCardDisabled) {
		t.Fatalf("assign disabled: %v", err)
	}
}

func TestImportCardFile(t *testing.T) {
	db := openTestStore(t, "")
	path := filepath.Join(t.TempDir(), "cards.json")
	data := `["AA:01", {"uid":"BB:02","email":"Owner@Example.test"}, {"uid":"AA:01"}, {"email":"x"}]`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := importCardFile(ctx, db, path); err != nil {
		t.Fatal(err)
	}
	cards, err := db.ListCards(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, c := range cards {
		owner := ""
		if c.User != nil {
			owner = c.User.Email
		}
		got[c.UID] = c.Status + " " + owner
	}
	if len(got) != 2 || got["AA:01"] != "pending " || got["BB:02"] != "active Owner@Example.test" {
		t.Fatalf("cards %v", got)
	}
	if _, err := os.Stat(path + ".imported"); err != nil {
		t.Fatalf("file not renamed: %v", err)
	}
	// Lần khởi động sau: không còn file, không import lại.
	if err := importCardFile(ctx, db, path); err != nil {
		t.Fatal(err)
	}
}

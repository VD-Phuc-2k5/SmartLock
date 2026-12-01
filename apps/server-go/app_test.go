package main

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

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

type harness struct {
	app       *App
	srv       *httptest.Server
	pub       *fakePub
	mail      *fakeMailer
	dir       string
	forwarded chan string
	closers   []*websocket.Conn
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	dir := t.TempDir()
	forwarded := make(chan string, 64)
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		forwarded <- r.URL.Path + " " + r.Header.Get("Content-Type") + " " + string(b)
	}))
	t.Cleanup(media.Close)

	cfg := loadConfig()
	cfg.CardFile = filepath.Join(dir, "data", "cards.json")
	cfg.CameraMaxUploadBytes = 16
	cfg.WebRTCFrameURL = media.URL + "/frame"
	cfg.WebRTCStateURL = media.URL + "/state"
	cfg.EmailTo = "admin@example.test"
	cfg.EmailSubject = "Your Smart Lock OTP"

	pub := &fakePub{}
	mail := &fakeMailer{}
	app := newApp(cfg, pub, mail)
	app.captureDir = filepath.Join(dir, "data", "captures")
	srv := httptest.NewServer(app)
	t.Cleanup(srv.Close)
	h := &harness{app: app, srv: srv, pub: pub, mail: mail, dir: dir, forwarded: forwarded}
	t.Cleanup(func() {
		for _, c := range h.closers {
			_ = c.Close()
		}
	})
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
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header, string(b)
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

func TestCORSAndNotFound(t *testing.T) {
	h := newHarness(t)
	st, hdr, body := h.do(t, "OPTIONS", "/anything", "", "")
	expect(t, st, body, 204, "")
	if hdr.Get("Access-Control-Allow-Origin") != "*" || hdr.Get("Access-Control-Allow-Methods") != "GET, POST, PUT, OPTIONS" || hdr.Get("Access-Control-Allow-Headers") != "Content-Type" {
		t.Fatalf("cors headers: %v", hdr)
	}
	st, hdr, body = h.do(t, "GET", "/nope", "", "")
	expect(t, st, body, 404, `{"error":"not found"}`)
	if hdr.Get("Content-Type") != "application/json" || hdr.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("headers: %v", hdr)
	}
	// Giống Node: so khớp cả query string.
	st, _, body = h.do(t, "GET", "/api/cards?x=1", "", "")
	expect(t, st, body, 404, `{"error":"not found"}`)
	st, _, body = h.do(t, "DELETE", "/api/cards", "", "")
	expect(t, st, body, 404, `{"error":"not found"}`)
}

func TestCards(t *testing.T) {
	h := newHarness(t)
	st, _, body := h.do(t, "GET", "/api/cards", "", "")
	expect(t, st, body, 200, `{"cards":[]}`)

	// Định dạng cũ / phần tử lạ được chuẩn hoá giống normalizeCard.
	if err := os.MkdirAll(filepath.Dir(h.app.cfg.CardFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(h.app.cfg.CardFile, []byte(`["F0",{"uid":"10","email":"a@b.c","x":1},5,null,{"uid":3}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	st, _, body = h.do(t, "GET", "/api/cards", "", "")
	expect(t, st, body, 200, `{"cards":[{"uid":"F0","email":""},{"uid":"10","email":"a@b.c"},{"uid":"","email":""},{"uid":"","email":""},{"uid":"","email":""}]}`)

	_ = os.WriteFile(h.app.cfg.CardFile, []byte(`{"uid":"x"}`), 0o644)
	st, _, body = h.do(t, "GET", "/api/cards", "", "")
	expect(t, st, body, 200, `{"cards":[]}`)

	for _, tc := range []struct{ body, want string }{
		{"", `{"error":"invalid cards"}`},
		{`{}`, `{"error":"invalid cards"}`},
		{`[]`, `{"error":"invalid cards"}`},
		{`{"cards":{}}`, `{"error":"invalid cards"}`},
		{`{"cards":[{"uid":""}]}`, `{"error":"invalid cards"}`},
		{`{"cards":[{"uid":"A","email":null}]}`, `{"error":"invalid cards"}`},
		{`{"cards":[null]}`, `{"error":"invalid cards"}`},
		{`{"cards":["A"]}`, `{"error":"invalid cards"}`},
	} {
		st, _, body = h.do(t, "PUT", "/api/cards", "application/json", tc.body)
		expect(t, st, body, 400, tc.want)
	}
	for _, bad := range []string{"{", "null"} {
		st, _, body = h.do(t, "PUT", "/api/cards", "application/json", bad)
		expect(t, st, body, 500, `{"error":"failed to update cards"}`)
	}

	st, _, body = h.do(t, "PUT", "/api/cards", "application/json", `{"cards":[{"uid":"A1","email":"x<y>&z@e.f","extra":true},{"uid":"B2"}]}`)
	want := `{"cards":[{"uid":"A1","email":"x<y>&z@e.f"},{"uid":"B2","email":""}]}`
	expect(t, st, body, 200, want)
	raw, _ := os.ReadFile(h.app.cfg.CardFile)
	wantFile := "[\n  {\n    \"uid\": \"A1\",\n    \"email\": \"x<y>&z@e.f\"\n  },\n  {\n    \"uid\": \"B2\",\n    \"email\": \"\"\n  }\n]"
	if string(raw) != wantFile {
		t.Fatalf("file = %q, want %q", raw, wantFile)
	}
	st, _, body = h.do(t, "GET", "/api/cards", "", "")
	expect(t, st, body, 200, want)
}

func TestCardEventsSSE(t *testing.T) {
	h := newHarness(t)
	res, err := http.Get(h.srv.URL + "/api/cards/events")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.Header.Get("Content-Type") != "text/event-stream" || res.Header.Get("Cache-Control") != "no-cache" || res.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("headers: %v", res.Header)
	}
	rd := bufio.NewReader(res.Body)
	readEvent := func() string {
		t.Helper()
		var sb strings.Builder
		for {
			line, err := rd.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			if line == "\n" {
				return sb.String()
			}
			sb.WriteString(line)
		}
	}
	if ev := readEvent(); ev != ": connected\n" {
		t.Fatalf("first event %q", ev)
	}
	if ev := readEvent(); ev != "data: {\"cards\":[]}\n" {
		t.Fatalf("initial event %q", ev)
	}
	h.do(t, "PUT", "/api/cards", "application/json", `{"cards":[{"uid":"A"}]}`)
	if ev := readEvent(); ev != "data: {\"cards\":[{\"uid\":\"A\",\"email\":\"\"}]}\n" {
		t.Fatalf("update event %q", ev)
	}
	h.app.handleMQTTMessage("smartlock/device/d1/card/enroll", "B")
	if ev := readEvent(); ev != "data: {\"cards\":[{\"uid\":\"A\",\"email\":\"\"},{\"uid\":\"B\",\"email\":\"\"}]}\n" {
		t.Fatalf("enroll event %q", ev)
	}
}

func TestCamera(t *testing.T) {
	h := newHarness(t)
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

func TestOTPHTTP(t *testing.T) {
	h := newHarness(t)
	for _, tc := range []struct {
		path, body, want string
	}{
		{"/api/otp", "{", `{"error":"invalid JSON body"}`},
		{"/api/otp", "null", `{"error":"invalid JSON body"}`},
		{"/api/otp", "", `{"error":"deviceId is required"}`},
		{"/api/otp", `{"deviceId":"","email":"a@b"}`, `{"error":"deviceId is required"}`},
		{"/api/otp", `{"deviceId":"d1","email":"ab"}`, `{"error":"email is required"}`},
		{"/api/otp/verify", "{", `{"error":"invalid JSON body"}`},
		{"/api/otp/verify", `{"deviceId":"d1"}`, `{"error":"deviceId and code are required"}`},
		{"/api/otp/verify", `{"deviceId":"d1","code":123456}`, `{"error":"deviceId and code are required"}`},
	} {
		st, _, body := h.do(t, "POST", tc.path, "application/json", tc.body)
		expect(t, st, body, 400, tc.want)
	}

	before := time.Now().UnixMilli()
	st, _, body := h.do(t, "POST", "/api/otp", "application/json", `{"deviceId":"d1","email":"user@example.test"}`)
	if st != 200 {
		t.Fatalf("status %d %s", st, body)
	}
	var res struct {
		DeviceID  string `json:"deviceId"`
		ExpiresAt int64  `json:"expiresAt"`
	}
	if err := json.Unmarshal([]byte(body), &res); err != nil || res.DeviceID != "d1" || res.ExpiresAt < before+300000 || res.ExpiresAt > time.Now().UnixMilli()+300000 {
		t.Fatalf("body %s", body)
	}
	if !strings.HasPrefix(body, `{"deviceId":"d1","expiresAt":`) {
		t.Fatalf("key order: %s", body)
	}
	msgs := h.pub.all()
	if len(msgs) != 1 || msgs[0].topic != "smartlock/device/d1/otp" || len(msgs[0].payload) != 6 {
		t.Fatalf("published %v", msgs)
	}
	code := msgs[0].payload
	if len(h.mail.sent) != 1 || h.mail.sent[0] != (sentMail{"user@example.test", "Your Smart Lock OTP", "Your Smart Lock OTP is " + code + ". It expires in 5 minutes."}) {
		t.Fatalf("mail %v", h.mail.sent)
	}

	st, _, body = h.do(t, "POST", "/api/otp/verify", "application/json", `{"deviceId":"d1","code":"wrong!"}`)
	expect(t, st, body, 200, `{"valid":false}`)
	st, _, body = h.do(t, "POST", "/api/otp/verify", "application/json", `{"deviceId":"d1","code":"`+code+`"}`)
	expect(t, st, body, 200, `{"valid":true}`)
	st, _, body = h.do(t, "POST", "/api/otp/verify", "application/json", `{"deviceId":"d1","code":"`+code+`"}`)
	expect(t, st, body, 200, `{"valid":false}`)
}

func TestMQTTHandlers(t *testing.T) {
	h := newHarness(t)

	h.app.handleMQTTMessage("smartlock/device/d1/card/enroll", "AB12")
	h.app.handleMQTTMessage("smartlock/device/d1/card/enroll", "AB12")
	h.app.handleMQTTMessage("smartlock/device/d1/card/verify", "ZZ")
	h.app.handleMQTTMessage("smartlock/device/d1/card/verify", "AB12") // không có email -> không gửi OTP
	want := []published{
		{"smartlock/device/d1/card/enroll/result", "ok"},
		{"smartlock/device/d1/card/enroll/result", "duplicate"},
		{"smartlock/device/d1/card/verify/result", "invalid"},
		{"smartlock/device/d1/card/verify/result", "valid"},
	}
	if got := h.pub.all(); len(got) != len(want) {
		t.Fatalf("published %v", got)
	} else {
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("published %v, want %v", got, want)
			}
		}
	}

	h.do(t, "PUT", "/api/cards", "application/json", `{"cards":[{"uid":"AB12","email":"owner@example.test"}]}`)
	h.app.handleMQTTMessage("smartlock/device/d2/card/verify", "AB12")
	got := h.pub.all()[4:]
	if len(got) != 2 || got[0] != (published{"smartlock/device/d2/card/verify/result", "valid"}) || got[1].topic != "smartlock/device/d2/otp" {
		t.Fatalf("published %v", got)
	}
	if len(h.mail.sent) != 1 || h.mail.sent[0].to != "owner@example.test" {
		t.Fatalf("mail %v", h.mail.sent)
	}
	if !h.app.otp.Verify("d2", got[1].payload) {
		t.Fatal("access OTP not valid")
	}

	h.app.handleMQTTMessage("smartlock/device/d3/otp/request", "")
	got = h.pub.all()[6:]
	if len(got) != 1 || got[0].topic != "smartlock/device/d3/otp" || h.mail.sent[1].to != "admin@example.test" {
		t.Fatalf("published %v mail %v", got, h.mail.sent)
	}

	// deviceId rỗng / topic ngắn: bỏ qua.
	n := len(h.pub.all())
	h.app.handleMQTTMessage("smartlock/device//card/verify", "AB12")
	h.app.handleMQTTMessage("x/y", "AB12")
	if len(h.pub.all()) != n {
		t.Fatal("expected no publish")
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

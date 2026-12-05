package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"smartlock/server-go/internal/store"

	"golang.org/x/crypto/bcrypt"
)

const sessionCookie = "smartlock_session"

// bcryptCost: test hạ xuống bcrypt.MinCost cho nhanh.
var bcryptCost = bcrypt.DefaultCost

// dummyHash dùng khi email không tồn tại, để thời gian phản hồi giống khi sai mật khẩu.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("smartlock-dummy-password"), bcrypt.DefaultCost)

func hashPassword(pw string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(pw), bcryptCost)
	return string(b), err
}

func validPassword(pw string) bool {
	return len(pw) >= 8 && len(pw) <= 72 // bcrypt chỉ dùng 72 byte đầu
}

func hashToken(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])
}

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// ---------- Middleware ----------

type authInfo struct {
	user      store.User
	session   store.Session
	tokenHash string
}

type authKey struct{}

func authFrom(r *http.Request) *authInfo {
	info, _ := r.Context().Value(authKey{}).(*authInfo)
	return info
}

func (a *App) authenticate(r *http.Request) (*authInfo, error) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return nil, store.ErrNotFound
	}
	h := hashToken(c.Value)
	sess, user, err := a.db.SessionUser(r.Context(), h)
	if err != nil {
		return nil, err
	}
	if !user.Active {
		return nil, store.ErrNotFound
	}
	return &authInfo{user: user, session: sess, tokenHash: h}, nil
}

func (a *App) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		info, err := a.authenticate(r)
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) {
				log.Printf("[AUTH] session lookup: %v", err)
				writeError(w, http.StatusInternalServerError, "internal error")
				return
			}
			writeError(w, http.StatusUnauthorized, "login required")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), authKey{}, info)))
	}
}

func (a *App) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return a.requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if authFrom(r).user.Role != store.RoleAdmin {
			writeError(w, http.StatusForbidden, "admin only")
			return
		}
		next(w, r)
	})
}

// requireElevated: admin đã qua bước mật khẩu master + OTP trong ElevationTTL gần đây.
func (a *App) requireElevated(next http.HandlerFunc) http.HandlerFunc {
	return a.requireAdmin(func(w http.ResponseWriter, r *http.Request) {
		until := authFrom(r).session.ElevatedUntil
		if until == nil || !until.After(time.Now()) {
			writeError(w, http.StatusForbidden, "master verification required")
			return
		}
		next(w, r)
	})
}

// ---------- Handler ----------

type userResponse struct {
	User store.User `json:"user"`
}

func (a *App) setSessionCookie(w http.ResponseWriter, token string, expires time.Time) {
	maxAge := int(time.Until(expires).Seconds())
	if token == "" {
		maxAge = -1
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   a.cfg.CookieSecure,
		SameSite: a.cfg.CookieSameSite,
	})
}

// clientIP: địa chỉ của kết nối (không tin X-Forwarded-For vì client tự đặt được).
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (a *App) tooManyAttempts(w http.ResponseWriter, key string) bool {
	if wait := a.limiter.Blocked(key); wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		writeError(w, http.StatusTooManyRequests, "too many attempts, try again later")
		return true
	}
	return false
}

// POST /api/auth/login {email, password}
func (a *App) login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "email and password are required")
		return
	}
	// Theo email + IP: người khác nhập sai từ máy khác không khoá được tài khoản này.
	key := "login:" + email + "|" + clientIP(r)
	if a.tooManyAttempts(w, key) {
		return
	}

	user, hash, err := a.db.UserByEmail(r.Context(), email)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		storeError(w, err, "user")
		return
	}
	if hash == "" {
		_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(req.Password))
		a.limiter.Fail(key)
		writeError(w, http.StatusUnauthorized, "invalid email or password")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(req.Password)) != nil {
		a.limiter.Fail(key)
		writeError(w, http.StatusUnauthorized, "invalid email or password")
		return
	}
	if !user.Active {
		writeError(w, http.StatusForbidden, "account disabled")
		return
	}
	a.limiter.Reset(key)

	token, err := newToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	expires := time.Now().Add(a.cfg.SessionTTL)
	if err := a.db.CreateSession(r.Context(), hashToken(token), user.ID, expires); err != nil {
		storeError(w, err, "session")
		return
	}
	a.setSessionCookie(w, token, expires)
	log.Printf("[AUTH] login %s (%s)", user.Email, user.Role)
	writeJSON(w, http.StatusOK, userResponse{user})
}

// POST /api/auth/logout
func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	if err := a.db.DeleteSession(r.Context(), authFrom(r).tokenHash); err != nil {
		storeError(w, err, "session")
		return
	}
	a.setSessionCookie(w, "", time.Unix(0, 0))
	w.WriteHeader(http.StatusNoContent)
}

// GET /api/auth/me
func (a *App) me(w http.ResponseWriter, r *http.Request) {
	info := authFrom(r)
	var elevated *time.Time
	if until := info.session.ElevatedUntil; until != nil && until.After(time.Now()) {
		elevated = until
	}
	writeJSON(w, http.StatusOK, struct {
		User          store.User `json:"user"`
		ElevatedUntil *time.Time `json:"elevatedUntil"`
	}{info.user, elevated})
}

// PUT /api/auth/password {currentPassword, newPassword}: đăng xuất các thiết bị khác.
func (a *App) changeOwnPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Current string `json:"currentPassword"`
		New     string `json:"newPassword"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	info := authFrom(r)
	if !validPassword(req.New) {
		writeError(w, http.StatusBadRequest, "password must be 8-72 characters")
		return
	}
	key := "password:" + info.user.ID
	if a.tooManyAttempts(w, key) {
		return
	}
	hash, err := a.db.PasswordHash(r.Context(), info.user.ID)
	if err != nil {
		storeError(w, err, "user")
		return
	}
	if hash != "" && bcrypt.CompareHashAndPassword([]byte(hash), []byte(req.Current)) != nil {
		a.limiter.Fail(key)
		writeError(w, http.StatusUnauthorized, "current password is wrong")
		return
	}
	a.limiter.Reset(key)
	newHash, err := hashPassword(req.New)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if err := a.db.SetPassword(r.Context(), info.user.ID, newHash); err != nil {
		storeError(w, err, "user")
		return
	}
	if err := a.db.DeleteUserSessions(r.Context(), info.user.ID, info.tokenHash); err != nil {
		storeError(w, err, "session")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func elevationOTPKey(info *authInfo) string { return "web:" + info.tokenHash }

// POST /api/auth/elevate {masterPassword}: bước 1, đúng mật khẩu master thì gửi OTP về email admin.
func (a *App) elevate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MasterPassword string `json:"masterPassword"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if a.cfg.MasterPassword == "" {
		writeError(w, http.StatusServiceUnavailable, "master password is not configured")
		return
	}
	info := authFrom(r)
	key := "elevate:" + info.user.ID
	if a.tooManyAttempts(w, key) {
		return
	}
	if subtle.ConstantTimeCompare([]byte(req.MasterPassword), []byte(a.cfg.MasterPassword)) != 1 {
		a.limiter.Fail(key)
		writeError(w, http.StatusUnauthorized, "wrong master password")
		return
	}
	a.limiter.Reset(key)

	rec, err := a.elevOTP.Issue(elevationOTPKey(info), info.user.Email)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to issue OTP")
		return
	}
	text := "Mã xác thực quản trị SmartLock của bạn là " + rec.Code + ". Mã hết hạn sau 5 phút.\n" +
		"Nếu bạn không yêu cầu mã này, hãy đổi mật khẩu master ngay."
	if err := a.mailer.Send(info.user.Email, "SmartLock: mã xác thực quản trị", text); err != nil {
		log.Printf("[AUTH] elevation OTP email to %s: %v", info.user.Email, err)
		writeError(w, http.StatusBadGateway, "failed to send OTP email")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		ExpiresAt int64 `json:"expiresAt"`
	}{rec.ExpiresAt})
}

// POST /api/auth/elevate/verify {code}: bước 2, OTP đúng thì phiên được nâng quyền ElevationTTL.
func (a *App) elevateVerify(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	info := authFrom(r)
	key := "elevate-otp:" + info.user.ID
	if a.tooManyAttempts(w, key) {
		return
	}
	if !a.elevOTP.Verify(elevationOTPKey(info), strings.TrimSpace(req.Code)) {
		a.limiter.Fail(key)
		writeError(w, http.StatusUnauthorized, "invalid or expired OTP")
		return
	}
	a.limiter.Reset(key)
	until := time.Now().Add(a.cfg.ElevationTTL)
	if err := a.db.SetElevated(r.Context(), info.tokenHash, until); err != nil {
		storeError(w, err, "session")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		ElevatedUntil time.Time `json:"elevatedUntil"`
	}{until})
}

// ---------- Giới hạn số lần thử ----------

// attemptLimiter khoá một key (email, user) trong window sau max lần sai liên tiếp.
type attemptLimiter struct {
	mu      sync.Mutex
	max     int
	window  time.Duration
	now     func() time.Time
	entries map[string]*attempt
}

type attempt struct {
	fails       int
	first       time.Time
	lockedUntil time.Time
}

func newAttemptLimiter(max int, window time.Duration) *attemptLimiter {
	return &attemptLimiter{max: max, window: window, now: time.Now, entries: map[string]*attempt{}}
}

// Blocked trả thời gian còn bị khoá (0 = được thử).
func (l *attemptLimiter) Blocked(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if e, ok := l.entries[key]; ok {
		if wait := e.lockedUntil.Sub(l.now()); wait > 0 {
			return wait
		}
	}
	return 0
}

func (l *attemptLimiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.entries) > 10000 {
		for k, e := range l.entries {
			if now.Sub(e.first) > l.window && now.After(e.lockedUntil) {
				delete(l.entries, k)
			}
		}
	}
	e, ok := l.entries[key]
	if !ok || now.Sub(e.first) > l.window {
		e = &attempt{first: now}
		l.entries[key] = e
	}
	e.fails++
	if e.fails >= l.max {
		e.lockedUntil = now.Add(l.window)
		e.fails = 0
		e.first = now
	}
}

func (l *attemptLimiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

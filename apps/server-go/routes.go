package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"smartlock/server-go/internal/store"
)

// Mailer: gửi email text (SMTPMailer, hoặc bản giả khi test).
type Mailer interface {
	Send(to, subject, text string) error
}

// App giữ trạng thái dùng chung giữa các handler.
type App struct {
	cfg        Config
	db         *store.Store
	pub        Publisher
	mqttOpen   func() bool // cho /health
	otp        *OTPService // OTP của board (MQTT) và /api/otp
	elevOTP    *OTPService // OTP nâng quyền web: tách riêng để /api/otp không ghi đè được
	events     *EventHub
	cardSyncMu sync.Mutex
	publishMu  sync.Mutex // giữ thứ tự các snapshot thẻ gửi qua SSE
	enroll     *enrollTracker
	devices    *deviceRegistry
	limiter    *attemptLimiter
	mailer     Mailer
	camera     *CameraHub
	captureDir string // nơi lưu ảnh chụp cuối (data/captures)
	mux        *http.ServeMux

	forwardClient *http.Client
	forwardFailed atomic.Bool // chỉ log lỗi forward frame một lần, tránh spam log
}

func newApp(cfg Config, db *store.Store, pub Publisher, mailer Mailer) *App {
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}
	a := &App{
		cfg:        cfg,
		db:         db,
		pub:        pub,
		mqttOpen:   func() bool { return false },
		otp:        newOTPService(cfg.OTPLength, time.Duration(cfg.OTPTTLMs)*time.Millisecond),
		elevOTP:    newOTPService(cfg.OTPLength, time.Duration(cfg.OTPTTLMs)*time.Millisecond),
		events:     newEventHub(),
		enroll:     newEnrollTracker(time.Now),
		devices:    newDeviceRegistry(cfg.DeviceID),
		limiter:    newAttemptLimiter(5, 15*time.Minute),
		mailer:     mailer,
		camera:     newCameraHub(),
		captureDir: filepath.Join(cwd, "data", "captures"),
		forwardClient: &http.Client{
			Timeout: 10 * time.Second,
			// Board gửi nhiều frame/giây: giữ sẵn kết nối tới webrtc-camera.py thay vì
			// mặc định 2 kết nối rảnh (mở/đóng TCP liên tục).
			Transport: &http.Transport{
				MaxIdleConns:        32,
				MaxIdleConnsPerHost: 16,
				IdleConnTimeout:     90 * time.Second,
			},
		},
	}
	a.mux = a.routes()
	return a
}

// notify gửi OTP về board qua MQTT và tới email (giống CompositeNotifier).
func (a *App) notify(rec OTPRecord) error {
	a.pub.Publish(topicOTP(rec.DeviceID), rec.Code)
	text := "Your Smart Lock OTP is " + rec.Code + ". It expires in 5 minutes."
	if err := a.mailer.Send(rec.Email, a.cfg.EmailSubject, text); err != nil {
		return fmt.Errorf("send OTP email to %s: %w", rec.Email, err)
	}
	return nil
}

func (a *App) routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", a.health)

	// Đăng nhập / phiên làm việc.
	mux.HandleFunc("POST /api/auth/login", a.login)
	mux.HandleFunc("POST /api/auth/logout", a.requireAuth(a.logout))
	mux.HandleFunc("GET /api/auth/me", a.requireAuth(a.me))
	mux.HandleFunc("PUT /api/auth/password", a.requireAuth(a.changeOwnPassword))
	mux.HandleFunc("POST /api/auth/elevate", a.requireAdmin(a.elevate))
	mux.HandleFunc("POST /api/auth/elevate/verify", a.requireAdmin(a.elevateVerify))

	// Người dùng (admin).
	mux.HandleFunc("GET /api/users", a.requireAdmin(a.listUsers))
	mux.HandleFunc("POST /api/users", a.requireAdmin(a.createUser))
	mux.HandleFunc("GET /api/users/{id}", a.requireAdmin(a.getUser))
	mux.HandleFunc("PATCH /api/users/{id}", a.requireAdmin(a.updateUser))
	mux.HandleFunc("DELETE /api/users/{id}", a.requireAdmin(a.deleteUser))
	mux.HandleFunc("PUT /api/users/{id}/password", a.requireAdmin(a.setUserPassword))

	// Thẻ RFID (admin). Gắn thẻ cần đã qua bước mật khẩu master + OTP.
	mux.HandleFunc("GET /api/cards", a.requireAdmin(a.listCards))
	mux.HandleFunc("POST /api/cards/{uid}/assign", a.requireElevated(a.assignCard))
	mux.HandleFunc("POST /api/cards/{uid}/unassign", a.requireAdmin(a.unassignCard))
	mux.HandleFunc("PATCH /api/cards/{uid}", a.requireAdmin(a.updateCardStatus))
	mux.HandleFunc("DELETE /api/cards/{uid}", a.requireAdmin(a.deleteCard))

	// Sự kiện realtime (SSE). Admin nhận mọi sự kiện, user chỉ sự kiện của mình.
	mux.HandleFunc("GET /api/events", a.requireAuth(a.eventsStream))

	// Đăng ký thẻ từ web: bắt đầu cần đã qua bước mật khẩu master + OTP.
	mux.HandleFunc("GET /api/devices", a.requireAdmin(a.listDevices))
	mux.HandleFunc("GET /api/enroll", a.requireAdmin(a.getEnroll))
	mux.HandleFunc("POST /api/enroll/start", a.requireElevated(a.startEnroll))
	mux.HandleFunc("POST /api/enroll/cancel", a.requireAdmin(a.cancelEnroll))

	// Lịch sử ra vào và tổng quan.
	mux.HandleFunc("GET /api/access-logs", a.requireAdmin(a.listAccessLogs))
	mux.HandleFunc("GET /api/me/access-logs", a.requireAuth(a.listMyAccessLogs))
	mux.HandleFunc("GET /api/stats/overview", a.requireAuth(a.statsOverview))

	// Khuôn mặt (dữ liệu khuôn mặt nằm trên mạch, server chỉ ra lệnh và chuyển tiếp tiến trình).
	mux.HandleFunc("POST /api/face/enroll", a.requireElevated(a.startFaceEnroll))
	mux.HandleFunc("POST /api/face/cancel", a.requireAdmin(a.cancelFace))
	mux.HandleFunc("POST /api/face/capture", a.requireAdmin(a.captureFace))
	mux.HandleFunc("POST /api/camera/start", a.requireAdmin(a.startCamera))
	mux.HandleFunc("POST /api/camera/stop", a.requireAdmin(a.stopCamera))
	mux.HandleFunc("POST /api/camera/capture", a.requireAdmin(a.captureCamera))

	// Camera: board gửi frame/state không có cookie nên để mở.
	mux.HandleFunc("POST /api/camera/frame", a.postCameraFrame)
	mux.HandleFunc("GET /api/camera/state", a.getCameraState)
	mux.HandleFunc("POST /api/camera/state", a.postCameraState)
	mux.HandleFunc("GET /api/camera/frame", a.getCameraFrame)

	// OTP thủ công (công cụ debug cũ): chỉ admin.
	mux.HandleFunc("POST /api/otp", a.requireAdmin(a.postOTP))
	mux.HandleFunc("POST /api/otp/verify", a.requireAdmin(a.postOTPVerify))

	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { writeError(w, http.StatusNotFound, "not found") })
	return mux
}

const corsMethods = "GET, POST, PUT, PATCH, DELETE, OPTIONS"

func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if isUpgradeRequest(r) {
		a.handleUpgrade(w, r)
		return
	}

	origin := r.Header.Get("Origin")
	h := w.Header()
	h.Add("Vary", "Origin")
	if origin != "" && a.listedOrigin(origin) {
		h.Set("Access-Control-Allow-Origin", origin)
		h.Set("Access-Control-Allow-Credentials", "true")
		h.Set("Access-Control-Allow-Methods", corsMethods)
		h.Set("Access-Control-Allow-Headers", "Content-Type")
	}

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	// Chống CSRF: request ghi dữ liệu từ trình duyệt phải đến từ web của mình.
	// Board không gửi header Origin nên không bị ảnh hưởng.
	if origin != "" && !a.originAllowed(r, origin) && r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, http.StatusForbidden, "origin not allowed")
		return
	}
	a.mux.ServeHTTP(w, r)
}

// listedOrigin: origin nằm trong CLIENT_ORIGIN (có thể nhiều, cách nhau dấu phẩy).
func (a *App) listedOrigin(origin string) bool {
	for _, o := range strings.Split(a.cfg.ClientOrigin, ",") {
		if strings.TrimSpace(o) == origin {
			return true
		}
	}
	return false
}

// originAllowed: origin đã khai báo, hoặc cùng host với request. Web chạy qua proxy
// của Next (cùng cổng với trang) nên host thật nằm ở X-Forwarded-Host; trang lạ không
// tự đặt được header này (trình duyệt bắt preflight, CORS không cho).
func (a *App) originAllowed(r *http.Request, origin string) bool {
	if a.listedOrigin(origin) {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	host := r.Host
	if fwd := r.Header.Get("X-Forwarded-Host"); fwd != "" {
		host = strings.TrimSpace(strings.Split(fwd, ",")[0])
	}
	return strings.EqualFold(u.Host, host)
}

func (a *App) health(w http.ResponseWriter, r *http.Request) {
	dbOK := false
	if a.db != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		dbOK = a.db.Ping(ctx) == nil
		cancel()
	}
	writeJSON(w, http.StatusOK, struct {
		OK   bool `json:"ok"`
		MQTT bool `json:"mqtt"`
		DB   bool `json:"db"`
	}{true, a.mqttOpen(), dbOK})
}

// ---------- Camera (board POST ảnh JPEG qua Wi-Fi) ----------

func (a *App) postCameraFrame(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Content-Type") != "image/jpeg" {
		writeError(w, http.StatusUnsupportedMediaType, "Content-Type must be image/jpeg")
		return
	}
	frame, err := io.ReadAll(http.MaxBytesReader(w, r.Body, a.cfg.CameraMaxUploadBytes))
	if err != nil {
		log.Printf("[CAMERA] Upload error: %v", err)
		writeError(w, http.StatusRequestEntityTooLarge, "camera frame too large")
		return
	}
	if len(frame) == 0 {
		writeError(w, http.StatusBadRequest, "empty camera frame")
		return
	}

	a.camera.SetFrame(frame)

	// Chuyển tiếp ảnh sang webrtc-camera.py, không chờ kết quả.
	go a.forwardFrame(frame)

	if r.Header.Get("X-Camera-Capture") == "final" {
		file := filepath.Join(a.captureDir, "latest.jpg")
		if err := saveCapture(a.captureDir, file, frame); err != nil {
			log.Printf("[CAMERA] Upload error: %v", err)
			writeError(w, http.StatusRequestEntityTooLarge, "camera frame too large")
			return
		}
		a.camera.SetState(cameraStopped)
		log.Printf("[CAMERA] Final image saved to %s", file)
	}

	log.Printf("[CAMERA] Frame received: %d bytes", len(frame))
	writeJSON(w, http.StatusOK, struct {
		Success bool `json:"success"`
		Size    int  `json:"size"`
	}{true, len(frame)})
}

func saveCapture(dir, file string, frame []byte) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(file, frame, 0o644)
}

func (a *App) forwardFrame(frame []byte) {
	if err := a.forward(a.cfg.WebRTCFrameURL, "image/jpeg", frame); err != nil {
		if !a.forwardFailed.Swap(true) {
			log.Printf("[CAMERA] WebRTC frame forwarding failed: %v", err)
		}
		return
	}
	a.forwardFailed.Store(false)
}

// forward POST dữ liệu sang webrtc-camera.py. Chỉ lỗi kết nối mới tính là lỗi
// (giống fetch: HTTP status nào cũng là thành công).
func (a *App) forward(url, contentType string, data []byte) error {
	resp, err := a.forwardClient.Post(url, contentType, bytes.NewReader(data))
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	return resp.Body.Close()
}

func (a *App) getCameraState(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, struct {
		State string `json:"state"`
	}{a.camera.State()})
}

func (a *App) postCameraState(w http.ResponseWriter, r *http.Request) {
	body, err := readBody(w, r)
	if err != nil {
		log.Printf("[CAMERA] State update error: %v", err)
		writeError(w, http.StatusBadRequest, "invalid camera state payload")
		return
	}
	parsed, err := parseJSONObject(body)
	if err != nil {
		log.Printf("[CAMERA] State update error: %v", err)
		writeError(w, http.StatusBadRequest, "invalid camera state payload")
		return
	}
	state, _ := parsed["state"].(string)
	switch state {
	case cameraStreaming, cameraCapturing, cameraStopped, cameraError:
	default:
		writeError(w, http.StatusBadRequest, "invalid camera state")
		return
	}

	a.camera.SetState(state)

	payload, _ := marshalJSON(struct {
		State string `json:"state"`
	}{state}, "")
	go func() { _ = a.forward(a.cfg.WebRTCStateURL, "application/json", payload) }()

	writeJSON(w, http.StatusOK, struct {
		Success bool   `json:"success"`
		State   string `json:"state"`
	}{true, state})
}

func (a *App) getCameraFrame(w http.ResponseWriter, _ *http.Request) {
	frame := a.camera.LatestFrame()
	if frame == nil {
		writeError(w, http.StatusNotFound, "no camera frame")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/jpeg")
	h.Set("Content-Length", fmt.Sprint(len(frame)))
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(frame)
}

// ---------- OTP ----------

// POST /api/otp: body {deviceId, email} -> tạo và gửi OTP.
func (a *App) postOTP(w http.ResponseWriter, r *http.Request) {
	parsed, ok := readJSONObject(w, r)
	if !ok {
		return
	}
	deviceID, ok := parsed["deviceId"].(string)
	if !ok || deviceID == "" {
		writeError(w, http.StatusBadRequest, "deviceId is required")
		return
	}
	email, ok := parsed["email"].(string)
	if !ok || !strings.Contains(email, "@") {
		writeError(w, http.StatusBadRequest, "email is required")
		return
	}

	rec, err := a.otp.Issue(deviceID, email)
	if err != nil {
		log.Printf("[OTP] issue error: %v", err)
		writeError(w, http.StatusInternalServerError, "failed to issue OTP")
		return
	}
	if err := a.notify(rec); err != nil {
		log.Printf("[OTP] notify error: %v", err)
		writeError(w, http.StatusInternalServerError, "failed to send OTP")
		return
	}

	log.Printf("[OTP] device=%s email=%s code=%s expiresAt=%s", deviceID, email, rec.Code,
		time.UnixMilli(rec.ExpiresAt).UTC().Format("2006-01-02T15:04:05.000Z"))

	writeJSON(w, http.StatusOK, struct {
		DeviceID  string `json:"deviceId"`
		ExpiresAt int64  `json:"expiresAt"`
	}{deviceID, rec.ExpiresAt})
}

// POST /api/otp/verify: body {deviceId, code} -> {valid: bool}.
func (a *App) postOTPVerify(w http.ResponseWriter, r *http.Request) {
	parsed, ok := readJSONObject(w, r)
	if !ok {
		return
	}
	deviceID, ok1 := parsed["deviceId"].(string)
	code, ok2 := parsed["code"].(string)
	if !ok1 || !ok2 {
		writeError(w, http.StatusBadRequest, "deviceId and code are required")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Valid bool `json:"valid"`
	}{a.otp.Verify(deviceID, code)})
}

// ---------- helper ----------

// maxJSONBody: giới hạn body JSON (Node không giới hạn; đặt rộng rãi để chống request khổng lồ).
const maxJSONBody = 10 << 20

func readBody(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	return io.ReadAll(http.MaxBytesReader(w, r.Body, maxJSONBody))
}

func isTooLarge(err error) bool {
	var mbe *http.MaxBytesError
	return errors.As(err, &mbe)
}

var errNullJSON = errors.New("JSON body is null")

// parseJSONObject giống parseJson bên Node: body rỗng -> {}; JSON hỏng hoặc
// null -> lỗi; JSON hợp lệ nhưng không phải object (mảng, số, chuỗi...) -> {}
// (vì trong JS đọc thuộc tính của chúng chỉ ra undefined).
func parseJSONObject(body []byte) (map[string]any, error) {
	if len(body) == 0 {
		return map[string]any{}, nil
	}
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return nil, err
	}
	if v == nil {
		return nil, errNullJSON
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return map[string]any{}, nil
	}
	return obj, nil
}

// readJSONObject đọc body cho các route OTP; lỗi thì trả 400 "invalid JSON body".
func readJSONObject(w http.ResponseWriter, r *http.Request) (map[string]any, bool) {
	body, err := readBody(w, r)
	if err != nil {
		if isTooLarge(err) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
		} else {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
		}
		return nil, false
	}
	parsed, err := parseJSONObject(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return nil, false
	}
	return parsed, true
}

// decodeJSON đọc body JSON vào dst; lỗi thì trả 400/413 và false.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	body, err := readBody(w, r)
	if err != nil {
		if isTooLarge(err) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
		} else {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
		}
		return false
	}
	if err := json.Unmarshal(body, dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return false
	}
	return true
}

// storeError trả mã HTTP phù hợp cho lỗi từ store; lỗi lạ thì log và trả 500.
func storeError(w http.ResponseWriter, err error, what string) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, what+" not found")
	case errors.Is(err, store.ErrUserNotFound):
		writeError(w, http.StatusNotFound, "user not found")
	case errors.Is(err, store.ErrEmailTaken):
		writeError(w, http.StatusConflict, "email already in use")
	case errors.Is(err, store.ErrLastAdmin):
		writeError(w, http.StatusConflict, "cannot remove the last active admin")
	case errors.Is(err, store.ErrCardUnassigned):
		writeError(w, http.StatusConflict, "card has no user")
	case errors.Is(err, store.ErrCardDisabled):
		writeError(w, http.StatusConflict, "card is disabled")
	case errors.Is(err, context.Canceled):
		// client đã ngắt kết nối
	default:
		log.Printf("[DB] %s: %v", what, err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	data, err := marshalJSON(v, "")
	if err != nil {
		log.Printf("[HTTP] encode response: %v", err)
		status, data = http.StatusInternalServerError, []byte(`{"error":"internal error"}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, struct {
		Error string `json:"error"`
	}{msg})
}

// isUpgradeRequest: có header Upgrade và Connection chứa token "upgrade"
// (giống điều kiện Node phát sự kiện 'upgrade').
func isUpgradeRequest(r *http.Request) bool {
	if r.Method == http.MethodConnect || r.Header.Get("Upgrade") == "" {
		return false
	}
	for _, v := range r.Header.Values("Connection") {
		for tok := range strings.SplitSeq(v, ",") {
			if strings.EqualFold(strings.TrimSpace(tok), "upgrade") {
				return true
			}
		}
	}
	return false
}

// marshalJSON giống JSON.stringify: không escape <, >, & và không có newline cuối.
func marshalJSON(v any, indent string) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if indent != "" {
		enc.SetIndent("", indent)
	}
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

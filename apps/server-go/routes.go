package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

// Mailer: gửi email text (SMTPMailer, hoặc bản giả khi test).
type Mailer interface {
	Send(to, subject, text string) error
}

// App giữ trạng thái dùng chung giữa các handler.
type App struct {
	cfg        Config
	pub        Publisher
	mqttOpen   func() bool // cho /health
	otp        *OTPService
	cards      *CardStore
	cardEvents *CardEventBus
	mailer     Mailer
	camera     *CameraHub
	captureDir string // nơi lưu ảnh chụp cuối (data/captures)

	forwardClient *http.Client
	forwardFailed atomic.Bool // chỉ log lỗi forward frame một lần, tránh spam log
}

func newApp(cfg Config, pub Publisher, mailer Mailer) *App {
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}
	cards := newCardStore(cfg.CardFile)
	cardEvents := newCardEventBus()
	cards.onChange = cardEvents.Publish
	return &App{
		cfg:        cfg,
		pub:        pub,
		mqttOpen:   func() bool { return false },
		otp:        newOTPService(cfg.OTPLength, time.Duration(cfg.OTPTTLMs)*time.Millisecond),
		cards:      cards,
		cardEvents: cardEvents,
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

// ServeHTTP: router giống apps/server/src/main.ts — so khớp chính xác method
// và URL gốc của request (kể cả query string), còn lại trả 404.
func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if isUpgradeRequest(r) {
		a.handleUpgrade(w, r)
		return
	}

	h := w.Header()
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, OPTIONS")
	h.Set("Access-Control-Allow-Headers", "Content-Type")

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	switch r.Method + " " + r.RequestURI {
	case "GET /health":
		a.health(w, r)
	case "GET /api/cards":
		a.getCards(w, r)
	case "PUT /api/cards":
		a.putCards(w, r)
	case "GET /api/cards/events":
		a.cardEventsStream(w, r)
	case "POST /api/camera/frame":
		a.postCameraFrame(w, r)
	case "GET /api/camera/state":
		a.getCameraState(w, r)
	case "POST /api/camera/state":
		a.postCameraState(w, r)
	case "GET /api/camera/frame":
		a.getCameraFrame(w, r)
	case "POST /api/otp":
		a.postOTP(w, r)
	case "POST /api/otp/verify":
		a.postOTPVerify(w, r)
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

func (a *App) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, struct {
		OK   bool `json:"ok"`
		MQTT bool `json:"mqtt"`
	}{true, a.mqttOpen()})
}

type cardsResponse struct {
	Cards []Card `json:"cards"`
}

// ---------- Thẻ RFID ----------

func (a *App) getCards(w http.ResponseWriter, _ *http.Request) {
	cards, err := a.cards.List()
	if err != nil {
		log.Printf("[CARD] list error: %v", err)
		writeError(w, http.StatusInternalServerError, "failed to list cards")
		return
	}
	writeJSON(w, http.StatusOK, cardsResponse{cards})
}

// PUT /api/cards: client gửi toàn bộ danh sách {cards:[{uid,email}]} để cập nhật email.
func (a *App) putCards(w http.ResponseWriter, r *http.Request) {
	fail := func(err error) {
		log.Printf("[CARD] update error: %v", err)
		writeError(w, http.StatusInternalServerError, "failed to update cards")
	}

	body, err := readBody(w, r)
	if err != nil {
		if isTooLarge(err) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
			return
		}
		fail(err)
		return
	}
	parsed, err := parseJSONObject(body)
	if err != nil {
		fail(err)
		return
	}
	cards, ok := parseCards(parsed["cards"])
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid cards")
		return
	}
	if err := a.cards.ReplaceAll(cards); err != nil { // tự phát sự kiện SSE
		fail(err)
		return
	}
	writeJSON(w, http.StatusOK, cardsResponse{cards})
}

// parseCards: phải là mảng; mỗi phần tử là object có uid là chuỗi khác rỗng,
// email (nếu có) phải là chuỗi.
func parseCards(v any) ([]Card, bool) {
	items, ok := v.([]any)
	if !ok {
		return nil, false
	}
	cards := make([]Card, 0, len(items))
	for _, item := range items {
		obj, ok := item.(map[string]any)
		if !ok {
			return nil, false
		}
		uid, ok := obj["uid"].(string)
		if !ok || uid == "" {
			return nil, false
		}
		email := ""
		if raw, present := obj["email"]; present {
			if email, ok = raw.(string); !ok {
				return nil, false
			}
		}
		cards = append(cards, Card{UID: uid, Email: email})
	}
	return cards, true
}

// GET /api/cards/events: Server-Sent Events, gửi danh sách thẻ mỗi khi thay đổi.
func (a *App) cardEventsStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	// Mỗi sự kiện là toàn bộ danh sách, nên chỉ cần giữ bản mới nhất chưa gửi.
	latest := make(chan []Card, 1)
	unsubscribe := a.cardEvents.Subscribe(func(cards []Card) {
		select {
		case <-latest:
		default:
		}
		latest <- cards
	})
	defer unsubscribe()

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	if _, err := io.WriteString(w, ": connected\n\n"); err != nil {
		return
	}
	flusher.Flush()

	send := func(cards []Card) error {
		data, err := marshalJSON(cardsResponse{cards}, "")
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
			return err
		}
		flusher.Flush()
		return nil
	}

	cards, err := a.cards.List()
	if err != nil {
		log.Printf("[CARD] list error: %v", err)
		return
	}
	if err := send(cards); err != nil {
		return
	}

	for {
		select {
		case <-r.Context().Done():
			return
		case cards := <-latest:
			if err := send(cards); err != nil {
				return
			}
		}
	}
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

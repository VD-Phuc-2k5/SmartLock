package main

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"sync"
	"sync/atomic"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

// App giữ trạng thái dùng chung giữa các handler.
type App struct {
	cfg  Config
	mqtt mqtt.Client

	mu          sync.Mutex
	latestFrame []byte // ảnh JPEG mới nhất từ camera
	cameraState string // IDLE | STREAMING | CAPTURING | STOPPED | ERROR
}

// routes: danh sách API, giống apps/server/src/main.ts.
// Cú pháp "GET /path" cần Go >= 1.22.
func (a *App) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /health", a.health)

	// Thẻ RFID
	mux.HandleFunc("GET /api/cards", a.todo)        // TODO: trả {cards: [...]} từ CardFile
	mux.HandleFunc("PUT /api/cards", a.todo)        // TODO: nhận {cards: [...]} và lưu lại
	mux.HandleFunc("GET /api/cards/events", a.todo) // TODO: Server-Sent Events khi danh sách thẻ đổi

	// OTP
	mux.HandleFunc("POST /api/otp", a.todo)        // TODO: body {deviceId, email} -> tạo và gửi OTP
	mux.HandleFunc("POST /api/otp/verify", a.todo) // TODO: body {deviceId, code} -> {valid: bool}

	// Camera (board POST ảnh JPEG qua Wi-Fi)
	mux.HandleFunc("POST /api/camera/frame", a.postCameraFrame)
	mux.HandleFunc("GET /api/camera/frame", a.getCameraFrame)
	mux.HandleFunc("GET /api/camera/state", a.getCameraState)
	mux.HandleFunc("POST /api/camera/state", a.postCameraState)
	// TODO: WebSocket /api/camera/stream (vd. dùng github.com/coder/websocket)
}

func (a *App) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":   true,
		"mqtt": a.mqtt.IsConnectionOpen(),
	})
}

// todo: route chưa làm.
func (a *App) todo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusNotImplemented, map[string]string{
		"error": "chưa làm: " + r.Method + " " + r.URL.Path,
	})
}

func (a *App) postCameraFrame(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Content-Type") != "image/jpeg" {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "Content-Type must be image/jpeg"})
		return
	}
	frame, err := io.ReadAll(http.MaxBytesReader(w, r.Body, a.cfg.CameraMaxUploadBytes))
	if err != nil {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "camera frame too large"})
		return
	}
	if len(frame) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "empty camera frame"})
		return
	}

	a.mu.Lock()
	a.latestFrame = frame
	a.mu.Unlock()

	// Chuyển tiếp ảnh sang webrtc-camera.py, không chờ kết quả.
	go forward(a.cfg.WebRTCFrameURL, "image/jpeg", frame)

	// TODO: nếu header X-Camera-Capture = "final" thì lưu ra data/captures/latest.jpg
	//       và đổi state thành STOPPED.

	writeJSON(w, http.StatusOK, map[string]any{"success": true, "size": len(frame)})
}

func (a *App) getCameraFrame(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	frame := a.latestFrame
	a.mu.Unlock()

	if frame == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no camera frame"})
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(frame)
}

func (a *App) getCameraState(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	state := a.cameraState
	a.mu.Unlock()
	if state == "" {
		state = "IDLE"
	}
	writeJSON(w, http.StatusOK, map[string]string{"state": state})
}

func (a *App) postCameraState(w http.ResponseWriter, r *http.Request) {
	var body struct {
		State string `json:"state"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid camera state payload"})
		return
	}
	switch body.State {
	case "STREAMING", "CAPTURING", "STOPPED", "ERROR":
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid camera state"})
		return
	}

	a.mu.Lock()
	a.cameraState = body.State
	a.mu.Unlock()

	payload, _ := json.Marshal(body)
	go forward(a.cfg.WebRTCStateURL, "application/json", payload)

	writeJSON(w, http.StatusOK, map[string]any{"success": true, "state": body.State})
}

// ---------- helper ----------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// withCORS cho phép client Next.js (khác cổng) gọi API.
func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// forwardFailed: chỉ log lỗi forward một lần, tránh spam log mỗi frame.
var forwardFailed atomic.Bool

// forward gửi dữ liệu sang service khác (webrtc-camera.py), lỗi thì chỉ log.
func forward(url, contentType string, data []byte) {
	resp, err := http.Post(url, contentType, bytes.NewReader(data))
	if err != nil {
		if !forwardFailed.Swap(true) {
			log.Printf("[CAMERA] forward %s lỗi (webrtc-camera.py chưa chạy?): %v", url, err)
		}
		return
	}
	_ = resp.Body.Close()
	forwardFailed.Store(false)
}

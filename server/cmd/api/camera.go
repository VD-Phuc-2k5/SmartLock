package main

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"smartlockadmin/server/internal/config"
)

type cameraMessage struct {
	kind int
	data []byte
}

type cameraRelay struct {
	cfg        config.Config
	mu         sync.Mutex
	state      string
	frame      []byte
	clients    map[chan cameraMessage]struct{}
	httpClient *http.Client
}

func newCameraRelay(cfg config.Config) *cameraRelay {
	return &cameraRelay{cfg: cfg, state: "IDLE", clients: make(map[chan cameraMessage]struct{}), httpClient: &http.Client{Timeout: 3 * time.Second}}
}

func cameraJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// Called with mu held. Slow viewers receive the latest messages without blocking uploads.
func (c *cameraRelay) broadcast(message cameraMessage) {
	for ch := range c.clients {
		select {
		case ch <- message:
		default:
			select {
			case <-ch:
			default:
			}
			ch <- message
		}
	}
}

func cameraStateMessage(state string) cameraMessage {
	data, _ := json.Marshal(map[string]string{"type": "state", "state": state})
	return cameraMessage{websocket.TextMessage, data}
}

func (c *cameraRelay) forward(url, contentType string, data []byte) {
	go func() {
		response, err := c.httpClient.Post(url, contentType, bytes.NewReader(data))
		if err != nil {
			log.Printf("[CAMERA] WebRTC forwarding: %v", err)
			return
		}
		defer response.Body.Close()
		_, _ = io.Copy(io.Discard, response.Body)
		if response.StatusCode >= 300 {
			log.Printf("[CAMERA] WebRTC returned %s", response.Status)
		}
	}()
}

func (c *cameraRelay) uploadFrame(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Content-Type") != "image/jpeg" {
		cameraJSON(w, 415, map[string]string{"error": "Content-Type must be image/jpeg"})
		return
	}
	frame, err := io.ReadAll(http.MaxBytesReader(w, r.Body, c.cfg.CameraMaxUploadBytes))
	if err != nil {
		cameraJSON(w, 413, map[string]string{"error": "camera frame too large"})
		return
	}
	if len(frame) == 0 {
		cameraJSON(w, 400, map[string]string{"error": "empty camera frame"})
		return
	}
	final := r.Header.Get("X-Camera-Capture") == "final"
	if final {
		if err := os.MkdirAll(c.cfg.CaptureDirectory, 0750); err != nil {
			cameraJSON(w, 500, map[string]string{"error": "failed to save camera capture"})
			return
		}
		if err := os.WriteFile(filepath.Join(c.cfg.CaptureDirectory, "latest.jpg"), frame, 0640); err != nil {
			cameraJSON(w, 500, map[string]string{"error": "failed to save camera capture"})
			return
		}
	}
	c.mu.Lock()
	c.frame = frame
	c.broadcast(cameraMessage{websocket.BinaryMessage, frame})
	if final {
		c.state = "STOPPED"
		c.broadcast(cameraStateMessage(c.state))
	}
	c.mu.Unlock()
	c.forward(c.cfg.WebRTCFrameURL, "image/jpeg", frame)
	cameraJSON(w, 200, map[string]any{"success": true, "size": len(frame)})
}

func (c *cameraRelay) getFrame(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	frame := c.frame
	c.mu.Unlock()
	if len(frame) == 0 {
		cameraJSON(w, 404, map[string]string{"error": "no camera frame"})
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(frame)
}

func (c *cameraRelay) getState(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	state := c.state
	c.mu.Unlock()
	cameraJSON(w, 200, map[string]string{"state": state})
}

func (c *cameraRelay) setState(w http.ResponseWriter, r *http.Request) {
	var body struct {
		State string `json:"state"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	if err := decoder.Decode(&body); err != nil {
		cameraJSON(w, 400, map[string]string{"error": "invalid camera state payload"})
		return
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		cameraJSON(w, 400, map[string]string{"error": "invalid camera state payload"})
		return
	}
	switch body.State {
	case "STREAMING", "CAPTURING", "STOPPED", "ERROR":
	default:
		cameraJSON(w, 400, map[string]string{"error": "invalid camera state"})
		return
	}
	c.mu.Lock()
	c.state = body.State
	c.broadcast(cameraStateMessage(c.state))
	c.mu.Unlock()
	data, _ := json.Marshal(body)
	c.forward(c.cfg.WebRTCStateURL, "application/json", data)
	cameraJSON(w, 200, map[string]any{"success": true, "state": body.State})
}

func (c *cameraRelay) stream(w http.ResponseWriter, r *http.Request) {
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool {
		return r.Header.Get("Origin") == "" || r.Header.Get("Origin") == c.cfg.ClientOrigin
	}}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	ch := make(chan cameraMessage, 8)
	c.mu.Lock()
	ch <- cameraStateMessage(c.state)
	if len(c.frame) > 0 {
		ch <- cameraMessage{websocket.BinaryMessage, c.frame}
	}
	c.clients[ch] = struct{}{}
	c.mu.Unlock()
	defer func() { c.mu.Lock(); delete(c.clients, ch); c.mu.Unlock() }()
	done := make(chan struct{})
	conn.SetReadLimit(4096)
	go func() {
		defer close(done)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()
	for {
		select {
		case <-done:
			return
		case <-r.Context().Done():
			return
		case message := <-ch:
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteMessage(message.kind, message.data); err != nil {
				return
			}
		}
	}
}

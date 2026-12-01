package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"smartlockadmin/server/internal/config"
	"smartlockadmin/server/internal/store"
)

func TestCameraCompatibility(t *testing.T) {
	forwarded := make(chan []byte, 8)
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		forwarded <- body
		w.WriteHeader(200)
	}))
	defer media.Close()
	cfg := config.Config{ClientOrigin: "http://localhost:3000", CameraMaxUploadBytes: 16, CaptureDirectory: t.TempDir(), WebRTCFrameURL: media.URL + "/frame", WebRTCStateURL: media.URL + "/state"}
	a := &app{cfg: cfg, camera: newCameraRelay(cfg), cards: &store.Cards{}}
	server := httptest.NewServer(a.routes())
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/api/camera/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	read := func(kind int, expected string) {
		t.Helper()
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		gotKind, body, err := conn.ReadMessage()
		if err != nil || gotKind != kind || string(body) != expected {
			t.Fatalf("message kind=%d body=%s err=%v", gotKind, body, err)
		}
	}
	read(websocket.TextMessage, `{"state":"IDLE","type":"state"}`)
	request := func(method, path, body, contentType string, final bool) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		if final {
			req.Header.Set("X-Camera-Capture", "final")
		}
		rec := httptest.NewRecorder()
		a.routes().ServeHTTP(rec, req)
		return rec
	}
	if rec := request("GET", "/api/camera/frame", "", "", false); rec.Code != 404 {
		t.Fatal(rec.Code)
	}
	if rec := request("GET", "/api/cards", "", "", false); rec.Body.String() != "{\"cards\":[]}\n" {
		t.Fatal(rec.Body.String())
	}
	for _, body := range []string{`{"cards":null}`, `{}`} {
		if rec := request("PUT", "/api/cards", body, "application/json", false); rec.Code != 400 {
			t.Fatalf("invalid cards accepted: %s", body)
		}
	}
	if rec := request("POST", "/api/camera/state", `{"state":"STREAMING"}`, "application/json", false); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	read(websocket.TextMessage, `{"state":"STREAMING","type":"state"}`)
	select {
	case <-forwarded:
	case <-time.After(3 * time.Second):
		t.Fatal("state not forwarded")
	}
	frame := "\xff\xd8jpeg\xff\xd9"
	if rec := request("POST", "/api/camera/frame", frame, "image/jpeg", true); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	read(websocket.BinaryMessage, frame)
	read(websocket.TextMessage, `{"state":"STOPPED","type":"state"}`)
	select {
	case body := <-forwarded:
		if !bytes.Equal(body, []byte(frame)) {
			t.Fatalf("forwarded %q", body)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("frame not forwarded")
	}
	saved, err := os.ReadFile(filepath.Join(cfg.CaptureDirectory, "latest.jpg"))
	if err != nil || string(saved) != frame {
		t.Fatalf("capture %q %v", saved, err)
	}
	if rec := request("GET", "/api/camera/frame", "", "", false); rec.Code != 200 || rec.Body.String() != frame {
		t.Fatal("latest frame mismatch")
	}
	rec := request("GET", "/api/camera/state", "", "", false)
	var state map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &state)
	if state["state"] != "STOPPED" {
		t.Fatal(state)
	}
	for _, tc := range []struct {
		body, contentType string
		status            int
	}{{"", "image/jpeg", 400}, {"jpeg", "text/plain", 415}, {strings.Repeat("x", 17), "image/jpeg", 413}} {
		if rec := request("POST", "/api/camera/frame", tc.body, tc.contentType, false); rec.Code != tc.status {
			t.Fatalf("got %d want %d", rec.Code, tc.status)
		}
	}
	for _, body := range []string{`{"state":"IDLE"}`, `{"state":"BOGUS"}`, `{"state":"STOPPED"} {}`, `{`} {
		if rec := request("POST", "/api/camera/state", body, "application/json", false); rec.Code != 400 {
			t.Fatalf("accepted %s", body)
		}
	}
	// A newly connected viewer gets both the current state and latest frame.
	late, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/api/camera/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer late.Close()
	_ = late.SetReadDeadline(time.Now().Add(3 * time.Second))
	if kind, body, err := late.ReadMessage(); err != nil || kind != websocket.TextMessage || string(body) != `{"state":"STOPPED","type":"state"}` {
		t.Fatalf("late state %s %v", body, err)
	}
	if kind, body, err := late.ReadMessage(); err != nil || kind != websocket.BinaryMessage || string(body) != frame {
		t.Fatalf("late frame %q %v", body, err)
	}
}

func TestCORS(t *testing.T) {
	a := &app{cfg: config.Config{ClientOrigin: "http://localhost:3000"}}
	req := httptest.NewRequest("OPTIONS", "/api/camera/frame", nil)
	rec := httptest.NewRecorder()
	a.routes().ServeHTTP(rec, req)
	if rec.Code != 204 || !strings.Contains(rec.Header().Get("Access-Control-Allow-Headers"), "X-Camera-Capture") {
		t.Fatal(rec.Result())
	}
	req = httptest.NewRequest("GET", "/api/cards", nil)
	req.Header.Set("Origin", "http://unexpected.example")
	rec = httptest.NewRecorder()
	a.routes().ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Fatal(rec.Code)
	}
}

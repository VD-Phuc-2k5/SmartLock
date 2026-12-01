package main

import (
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// Camera state giống apps/server/src/main.ts.
const (
	cameraIdle      = "IDLE"
	cameraStreaming = "STREAMING"
	cameraCapturing = "CAPTURING"
	cameraStopped   = "STOPPED"
	cameraError     = "ERROR"
)

// CameraHub giữ frame JPEG mới nhất, state camera và các client WebSocket
// /api/camera/stream.
type CameraHub struct {
	mu      sync.Mutex
	state   string
	latest  []byte
	clients map[*wsClient]struct{}
}

func newCameraHub() *CameraHub {
	return &CameraHub{state: cameraIdle, clients: map[*wsClient]struct{}{}}
}

func (h *CameraHub) State() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.state
}

func (h *CameraHub) LatestFrame() []byte {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.latest
}

// SetFrame lưu frame và gửi (binary) cho mọi client.
func (h *CameraHub) SetFrame(frame []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.latest = frame
	for c := range h.clients {
		c.enqueue(wsMessage{kind: websocket.BinaryMessage, data: frame})
	}
}

// SetState đổi state và gửi {"type":"state","state":...} (text) cho mọi client.
func (h *CameraHub) SetState(state string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.state = state
	msg := stateMessage(state)
	for c := range h.clients {
		c.enqueue(msg)
	}
}

func stateMessage(state string) wsMessage {
	data, _ := marshalJSON(struct {
		Type  string `json:"type"`
		State string `json:"state"`
	}{"state", state}, "")
	return wsMessage{kind: websocket.TextMessage, data: data}
}

// add đăng ký client mới: gửi state hiện tại, rồi frame mới nhất (nếu có).
func (h *CameraHub) add(c *wsClient) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.clients[c] = struct{}{}
	c.enqueue(stateMessage(h.state))
	if h.latest != nil {
		c.enqueue(wsMessage{kind: websocket.BinaryMessage, data: h.latest})
	}
}

func (h *CameraHub) remove(c *wsClient) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.clients, c)
}

// CloseAll đóng mọi client (khi tắt server).
func (h *CameraHub) CloseAll() {
	h.mu.Lock()
	clients := make([]*wsClient, 0, len(h.clients))
	for c := range h.clients {
		clients = append(clients, c)
	}
	h.mu.Unlock()
	for _, c := range clients {
		c.close()
	}
}

type wsMessage struct {
	kind int
	data []byte
}

const (
	wsWriteTimeout = 10 * time.Second
	wsMaxQueue     = 256
)

// wsClient: mỗi client có hàng đợi riêng và một goroutine ghi duy nhất
// (gorilla/websocket chỉ cho một writer). Frame liên tiếp chưa kịp gửi được
// gộp lại (chỉ giữ frame mới nhất) nên client chậm không làm đầy bộ nhớ.
type wsClient struct {
	conn   *websocket.Conn
	mu     sync.Mutex
	queue  []wsMessage
	closed bool
	wake   chan struct{}
	done   chan struct{}
}

func newWSClient(conn *websocket.Conn) *wsClient {
	return &wsClient{conn: conn, wake: make(chan struct{}, 1), done: make(chan struct{})}
}

func (c *wsClient) enqueue(m wsMessage) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	if n := len(c.queue); m.kind == websocket.BinaryMessage && n > 0 && c.queue[n-1].kind == websocket.BinaryMessage {
		c.queue[n-1] = m
	} else {
		c.queue = append(c.queue, m)
	}
	overflow := len(c.queue) > wsMaxQueue
	c.mu.Unlock()

	if overflow {
		log.Printf("[CAMERA] WebSocket client too slow, closing")
		c.close()
		return
	}
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *wsClient) close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	c.queue = nil
	c.mu.Unlock()
	close(c.done)
	_ = c.conn.Close()
}

func (c *wsClient) writeLoop() {
	for {
		select {
		case <-c.done:
			return
		case <-c.wake:
		}
		c.mu.Lock()
		batch := c.queue
		c.queue = nil
		c.mu.Unlock()
		for _, m := range batch {
			_ = c.conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
			if err := c.conn.WriteMessage(m.kind, m.data); err != nil {
				c.close()
				return
			}
		}
	}
}

// readLoop đọc (và bỏ qua) tin nhắn từ client để xử lý ping/close và
// phát hiện client ngắt kết nối.
func (c *wsClient) readLoop(h *CameraHub) {
	defer func() {
		h.remove(c)
		c.close()
	}()
	for {
		if _, _, err := c.conn.NextReader(); err != nil {
			return
		}
	}
}

var wsUpgrader = websocket.Upgrader{
	// Client Next.js chạy khác cổng (khác origin), giống ws bên Node: không chặn origin.
	CheckOrigin: func(*http.Request) bool { return true },
}

// handleUpgrade xử lý mọi request có header Upgrade (giống server.on('upgrade')):
// chỉ /api/camera/stream được nâng cấp lên WebSocket, path khác thì đóng socket.
func (a *App) handleUpgrade(w http.ResponseWriter, r *http.Request) {
	if r.URL.EscapedPath() != "/api/camera/stream" {
		destroyConn(w)
		return
	}
	conn, err := wsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return // Upgrade đã trả lỗi HTTP cho client
	}
	c := newWSClient(conn)
	a.camera.add(c)
	go c.writeLoop()
	go c.readLoop(a.camera)
}

// destroyConn đóng TCP connection mà không trả response (giống socket.destroy()).
func destroyConn(w http.ResponseWriter) {
	hj, ok := w.(http.Hijacker)
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	conn, _, err := hj.Hijack()
	if err != nil {
		return
	}
	_ = conn.Close()
}

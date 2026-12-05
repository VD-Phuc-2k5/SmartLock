package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"sync"
	"time"

	"smartlock/server-go/internal/store"
)

// Event là một sự kiện realtime gửi tới web qua SSE (GET /api/events).
// Trên dây: "event: <Type>\ndata: <JSON của Data>\n\n".
type Event struct {
	Type string
	Data any
	// Ai được nhận: AdminOnly -> chỉ admin; UserID khác rỗng -> admin và đúng user đó;
	// còn lại -> mọi người đã đăng nhập.
	AdminOnly bool
	UserID    string
}

const (
	eventCards       = "cards"        // snapshot danh sách thẻ {cards:[...]}
	eventCardScanned = "card.scanned" // board vừa quét thẻ ở chế độ đăng ký
	eventEnroll      = "enroll"       // trạng thái phiên đăng ký thẻ
)

// eventBuffer: client chậm hơn số này sự kiện thì bị ngắt; EventSource tự kết nối lại
// và nhận snapshot mới.
const eventBuffer = 64

type eventSub struct {
	ch     chan Event
	userID string
	admin  bool
	closed bool
}

func (s *eventSub) wants(e Event) bool {
	switch {
	case s.admin:
		return true
	case e.AdminOnly:
		return false
	case e.UserID != "":
		return e.UserID == s.userID
	default:
		return true
	}
}

// EventHub phát sự kiện tới các client SSE.
type EventHub struct {
	mu   sync.Mutex
	subs map[*eventSub]struct{}
}

func newEventHub() *EventHub { return &EventHub{subs: map[*eventSub]struct{}{}} }

func (h *EventHub) subscribe(user store.User) (*eventSub, func()) {
	s := &eventSub{ch: make(chan Event, eventBuffer), userID: user.ID, admin: user.Role == store.RoleAdmin}
	h.mu.Lock()
	h.subs[s] = struct{}{}
	h.mu.Unlock()
	return s, func() { h.drop(s) }
}

func (h *EventHub) drop(s *eventSub) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.subs[s]; ok {
		delete(h.subs, s)
		if !s.closed {
			s.closed = true
			close(s.ch)
		}
	}
}

func (h *EventHub) Publish(e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		if !s.wants(e) {
			continue
		}
		select {
		case s.ch <- e:
		default:
			log.Printf("[EVENTS] client too slow, disconnecting")
			delete(h.subs, s)
			s.closed = true
			close(s.ch)
		}
	}
}

// sseHeartbeat giữ kết nối qua proxy/NAT khi không có sự kiện.
var sseHeartbeat = 25 * time.Second

// GET /api/events: SSE cho web. Admin nhận ngay snapshot thẻ khi kết nối.
func (a *App) eventsStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	info := authFrom(r)
	user := info.user

	// Đăng ký và lấy snapshot trong publishMu: mọi snapshot "cards" xếp sau trong hàng
	// đợi đều mới hơn snapshot đầu, nên web không bị danh sách cũ ghi đè.
	a.publishMu.Lock()
	sub, unsubscribe := a.events.subscribe(user)
	defer unsubscribe()
	var initial []Event
	if user.Role == store.RoleAdmin {
		cards, err := a.db.ListCards(r.Context(), "")
		if err != nil {
			a.publishMu.Unlock()
			storeError(w, err, "cards")
			return
		}
		initial = append(initial, Event{Type: eventCards, Data: cardsResponse{cards}})
		if st := a.enroll.snapshot(); st != nil {
			initial = append(initial, Event{Type: eventEnroll, Data: st})
		}
	}
	a.publishMu.Unlock()

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	if _, err := io.WriteString(w, ": connected\n\n"); err != nil {
		return
	}
	flusher.Flush()

	send := func(e Event) error {
		data, err := marshalJSON(e.Data, "")
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e.Type, data); err != nil {
			return err
		}
		flusher.Flush()
		return nil
	}
	for _, e := range initial {
		if err := send(e); err != nil {
			return
		}
	}

	ticker := time.NewTicker(sseHeartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case e, ok := <-sub.ch:
			if !ok {
				return
			}
			if err := send(e); err != nil {
				return
			}
		case <-ticker.C:
			// Phiên bị đăng xuất, khoá hoặc đổi quyền: đóng stream (web sẽ đăng nhập lại).
			if !a.sessionStillValid(r.Context(), info) {
				return
			}
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// sessionStillValid: phiên còn hạn, user còn hoạt động và chưa đổi quyền.
func (a *App) sessionStillValid(ctx context.Context, info *authInfo) bool {
	_, u, err := a.db.SessionUser(ctx, info.tokenHash)
	return err == nil && u.Active && u.Role == info.user.Role
}

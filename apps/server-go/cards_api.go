package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"sync"

	"smartlock/server-go/internal/store"
)

type cardsResponse struct {
	Cards []store.Card `json:"cards"`
}

type cardResponse struct {
	Card store.Card `json:"card"`
}

// GET /api/cards?status=pending|active|disabled
func (a *App) listCards(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	switch status {
	case "", store.CardPending, store.CardActive, store.CardDisabled:
	default:
		writeError(w, http.StatusBadRequest, "invalid status")
		return
	}
	cards, err := a.db.ListCards(r.Context(), status)
	if err != nil {
		storeError(w, err, "cards")
		return
	}
	writeJSON(w, http.StatusOK, cardsResponse{cards})
}

// POST /api/cards/{uid}/assign {userId}
func (a *App) assignCard(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UserID string `json:"userId"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.UserID == "" {
		writeError(w, http.StatusBadRequest, "userId is required")
		return
	}
	a.cardChange(w, r, func(ctx context.Context, uid string) (store.Card, error) {
		return a.db.AssignCard(ctx, uid, req.UserID)
	})
}

// POST /api/cards/{uid}/unassign
func (a *App) unassignCard(w http.ResponseWriter, r *http.Request) {
	a.cardChange(w, r, a.db.UnassignCard)
}

// PATCH /api/cards/{uid} {status: active|disabled}
func (a *App) updateCardStatus(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Status string `json:"status"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Status != store.CardActive && req.Status != store.CardDisabled {
		writeError(w, http.StatusBadRequest, "status must be active or disabled")
		return
	}
	a.cardChange(w, r, func(ctx context.Context, uid string) (store.Card, error) {
		return a.db.SetCardStatus(ctx, uid, req.Status)
	})
}

func (a *App) cardChange(w http.ResponseWriter, r *http.Request, fn func(context.Context, string) (store.Card, error)) {
	card, err := fn(r.Context(), r.PathValue("uid"))
	if err != nil {
		storeError(w, err, "card")
		return
	}
	a.publishCards(r.Context())
	writeJSON(w, http.StatusOK, cardResponse{card})
}

// DELETE /api/cards/{uid}
func (a *App) deleteCard(w http.ResponseWriter, r *http.Request) {
	if err := a.db.DeleteCard(r.Context(), r.PathValue("uid")); err != nil {
		storeError(w, err, "card")
		return
	}
	a.publishCards(r.Context())
	w.WriteHeader(http.StatusNoContent)
}

// publishCards gửi snapshot thẻ mới nhất cho các client SSE.
func (a *App) publishCards(ctx context.Context) {
	a.publishMu.Lock()
	defer a.publishMu.Unlock()
	cards, err := a.db.ListCards(context.WithoutCancel(ctx), "")
	if err != nil {
		log.Printf("[CARD] list for SSE: %v", err)
		return
	}
	a.cardEvents.Publish(cards)
}

// GET /api/cards/events: Server-Sent Events, gửi danh sách thẻ mỗi khi thay đổi.
func (a *App) cardEventsStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	// Mỗi sự kiện là toàn bộ danh sách, nên chỉ cần giữ bản mới nhất chưa gửi.
	latest := make(chan []store.Card, 1)
	unsubscribe := a.cardEvents.Subscribe(func(cards []store.Card) {
		select {
		case <-latest:
		default:
		}
		latest <- cards
	})
	defer unsubscribe()

	cards, err := a.db.ListCards(r.Context(), "")
	if err != nil {
		storeError(w, err, "cards")
		return
	}

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	if _, err := io.WriteString(w, ": connected\n\n"); err != nil {
		return
	}
	flusher.Flush()

	send := func(cards []store.Card) error {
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

// CardEventBus: phát danh sách thẻ mới cho các client SSE.
type CardEventBus struct {
	mu        sync.Mutex
	nextID    int
	listeners map[int]func([]store.Card)
}

func newCardEventBus() *CardEventBus {
	return &CardEventBus{listeners: map[int]func([]store.Card){}}
}

// Subscribe trả hàm huỷ đăng ký. listener phải không block.
func (b *CardEventBus) Subscribe(listener func([]store.Card)) func() {
	b.mu.Lock()
	defer b.mu.Unlock()
	id := b.nextID
	b.nextID++
	b.listeners[id] = listener
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		delete(b.listeners, id)
	}
}

func (b *CardEventBus) Publish(cards []store.Card) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, l := range b.listeners {
		l(cards)
	}
}

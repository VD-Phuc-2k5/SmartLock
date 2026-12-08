package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"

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

// publishCards gửi snapshot thẻ mới nhất cho các admin đang mở web.
func (a *App) publishCards(ctx context.Context) {
	a.publishMu.Lock()
	defer a.publishMu.Unlock()
	cards, err := a.db.ListCards(context.WithoutCancel(ctx), "")
	if err != nil {
		log.Printf("[CARD] list for SSE: %v", err)
		return
	}
	a.events.Publish(Event{Type: eventCards, Data: cardsResponse{cards}, AdminOnly: true})
	for _, device := range a.devices.list() {
		if err := a.syncDeviceCards(context.WithoutCancel(ctx), device.ID); err != nil {
			log.Printf("[CARD] sync %s: %v", device.ID, err)
		}
	}
}

// syncDeviceCards replaces the complete local grant list, including revocations.
func (a *App) syncDeviceCards(ctx context.Context, deviceID string) error {
	a.cardSyncMu.Lock()
	defer a.cardSyncMu.Unlock()
	cards, err := a.db.OfflineCards(ctx)
	if err != nil {
		return err
	}
	body, err := json.Marshal(struct {
		Cards []store.OfflineCard `json:"cards"`
	}{cards})
	if err != nil {
		return err
	}
	if len(body) > 3900 {
		a.pub.Publish("smartlock/device/"+deviceID+"/card/sync", `{"cards":[]}`)
		return fmt.Errorf("offline card list exceeds 3900 bytes")
	}
	a.pub.Publish("smartlock/device/"+deviceID+"/card/sync", string(body))
	return nil
}

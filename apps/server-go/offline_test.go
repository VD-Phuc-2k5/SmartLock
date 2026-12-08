package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"smartlock/server-go/internal/store"
)

func TestOfflineGrantsFollowAssignmentAndRevocation(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	user, err := h.db.CreateUser(ctx, store.NewUser{FullName: "Offline owner", Email: "offline@example.test", Role: store.RoleUser})
	if err != nil {
		t.Fatal(err)
	}
	h.app.handleMQTTMessage("smartlock/device/d1/card/enroll", "AA:01")
	assertGrants := func(want int) {
		t.Helper()
		h.app.handleMQTTMessage("smartlock/device/d1/card/sync/request", "1")
		messages := h.pub.all()
		last := messages[len(messages)-1]
		var data struct {
			Cards []store.OfflineCard `json:"cards"`
		}
		if last.topic != "smartlock/device/d1/card/sync" {
			t.Fatal(last)
		}
		if err := json.Unmarshal([]byte(last.payload), &data); err != nil {
			t.Fatal(err)
		}
		if len(data.Cards) != want {
			t.Fatalf("grants: %s", last.payload)
		}
		if want > 0 && (data.Cards[0].UID != "AA:01" || data.Cards[0].UserID != user.ID) {
			t.Fatal(data)
		}
	}
	assertGrants(0) // Enrollment alone must never authorize offline access.
	if _, err := h.db.AssignCard(ctx, "AA:01", user.ID); err != nil {
		t.Fatal(err)
	}
	h.app.publishCards(ctx) // No online scan is needed to create the grant.
	assertGrants(1)
	active := false
	if _, err := h.db.UpdateUser(ctx, user.ID, store.UserPatch{Active: &active}); err != nil {
		t.Fatal(err)
	}
	assertGrants(0)
	active = true
	if _, err := h.db.UpdateUser(ctx, user.ID, store.UserPatch{Active: &active}); err != nil {
		t.Fatal(err)
	}
	assertGrants(1)
	if _, err := h.db.SetCardStatus(ctx, "AA:01", store.CardDisabled); err != nil {
		t.Fatal(err)
	}
	assertGrants(0)
	if _, err := h.db.SetCardStatus(ctx, "AA:01", store.CardActive); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.UnassignCard(ctx, "AA:01"); err != nil {
		t.Fatal(err)
	}
	assertGrants(0)
	if err := h.db.DeleteCard(ctx, "AA:01"); err != nil {
		t.Fatal(err)
	}
	assertGrants(0)
}

func TestDurableAccessReplayPreservesTimeAndOwner(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	old, err := h.db.CreateUser(ctx, store.NewUser{FullName: "Old", Email: "old@example.test", Role: store.RoleUser})
	if err != nil {
		t.Fatal(err)
	}
	current, err := h.db.CreateUser(ctx, store.NewUser{FullName: "Current", Email: "current@example.test", Role: store.RoleUser})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.EnrollCard(ctx, "AA", "d1"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.AssignCard(ctx, "AA", current.ID); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	payload, _ := json.Marshal(map[string]any{"eventId": "boot-event-1", "uid": "AA", "userId": old.ID, "method": "offline", "result": "granted", "reason": "card+face", "occurredAt": at.Unix()})
	for i := 0; i < 3; i++ {
		if err := h.app.mqttAccessLog(ctx, "d1", string(payload)); err != nil {
			t.Fatal(err)
		}
	}
	logs, err := h.db.ListAccessLogs(ctx, store.AccessFilter{Limit: 50})
	if err != nil || len(logs) != 1 {
		t.Fatalf("logs=%v err=%v", logs, err)
	}
	if !logs[0].CreatedAt.Equal(at) || logs[0].User == nil || logs[0].User.ID != old.ID {
		t.Fatal(logs[0])
	}
	acks := 0
	for _, msg := range h.pub.all() {
		if msg.topic == "smartlock/device/d1/access/log/ack" && msg.payload == "boot-event-1" {
			acks++
		}
	}
	if acks != 3 {
		t.Fatalf("ACKs = %d", acks)
	}
	// An event from another device has a separate identity.
	if err := h.app.mqttAccessLog(ctx, "d2", string(payload)); err != nil {
		t.Fatal(err)
	}
	logs, err = h.db.ListAccessLogs(ctx, store.AccessFilter{Limit: 50})
	if err != nil || len(logs) != 2 {
		t.Fatalf("logs=%v err=%v", logs, err)
	}
	// Old firmware has no event ID: preserve distinct events.
	for i := 0; i < 2; i++ {
		if err := h.app.mqttAccessLog(ctx, "d1", accessMsg("AA", "card", "denied", "No info", 0)); err != nil {
			t.Fatal(err)
		}
	}
	logs, err = h.db.ListAccessLogs(ctx, store.AccessFilter{Limit: 50})
	if err != nil || len(logs) != 4 {
		t.Fatalf("logs=%v err=%v", logs, err)
	}
	if err := h.app.mqttAccessLog(ctx, "d1", `{"eventId":"unknown","uid":"AA","userId":"","method":"offline","result":"denied","timeUnknown":true,"ageMs":9223372036854775807}`); err != nil {
		t.Fatal(err)
	}
	logs, err = h.db.ListAccessLogs(ctx, store.AccessFilter{Limit: 50})
	if err != nil || !strings.Contains(logs[0].Reason, "time unknown") || logs[0].User != nil {
		t.Fatalf("logs=%v err=%v", logs, err)
	}
}

func TestFaceEnrollmentReplayAcknowledgedAfterPersistence(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	if _, err := h.db.EnrollCard(ctx, "AA", "d1"); err != nil {
		t.Fatal(err)
	}
	payload := `{"eventId":"face-1","phase":"enroll","state":"done","uid":"AA","sample":3,"total":3}`
	for i := 0; i < 2; i++ {
		if err := h.app.mqttFaceStatus(ctx, "d1", payload); err != nil {
			t.Fatal(err)
		}
	}
	card, err := h.db.GetCard(ctx, "AA")
	if err != nil || card.FaceSamples != 3 {
		t.Fatalf("card=%v err=%v", card, err)
	}
	messages := h.pub.all()
	last := messages[len(messages)-1]
	if last != (published{"smartlock/device/d1/access/log/ack", "face-1"}) {
		t.Fatal(last)
	}
	// A missing card is a terminal enrollment result, not an outbox blocker.
	if err := h.db.DeleteCard(ctx, "AA"); err != nil {
		t.Fatal(err)
	}
	if err := h.app.mqttFaceStatus(ctx, "d1", payload); err != nil {
		t.Fatal(err)
	}
	messages = h.pub.all()
	if messages[len(messages)-1] != (published{"smartlock/device/d1/access/log/ack", "face-1"}) {
		t.Fatal(messages)
	}
}

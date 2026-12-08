package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"smartlock/server-go/internal/store"
)

const (
	eventAccess = "access" // một lượt ra/vào mới (admin + chủ thẻ)
	eventFace   = "face"   // tiến trình đăng ký / nhận diện khuôn mặt (admin + chủ thẻ)
	eventDevice = "device" // mạch online / offline (mọi người)
)

// maxLogAge: mạch gửi lại log bị kẹt khi mất mạng; log cũ hơn thì ghi ở mốc này.
const maxLogAge = 7 * 24 * time.Hour

type accessLogsResponse struct {
	Logs []store.AccessLog `json:"logs"`
	// Truyền vào ?before= để lấy trang kế tiếp; null = hết.
	NextBefore *int64 `json:"nextBefore"`
}

// parseAccessFilter đọc ?cardUid=&method=&result=&from=&to=&before=&limit= (from/to: RFC3339).
func parseAccessFilter(w http.ResponseWriter, r *http.Request) (store.AccessFilter, bool) {
	q := r.URL.Query()
	f := store.AccessFilter{CardUID: q.Get("cardUid"), Method: q.Get("method"), Result: q.Get("result"), Limit: 50}
	if f.Method != "" && !store.AccessMethods[f.Method] {
		writeError(w, http.StatusBadRequest, "invalid method")
		return f, false
	}
	if f.Result != "" && f.Result != store.ResultGranted && f.Result != store.ResultDenied {
		writeError(w, http.StatusBadRequest, "invalid result")
		return f, false
	}
	for key, dst := range map[string]**time.Time{"from": &f.From, "to": &f.To} {
		if v := q.Get(key); v != "" {
			t, err := time.Parse(time.RFC3339, v)
			if err != nil {
				writeError(w, http.StatusBadRequest, "invalid "+key+" (RFC3339)")
				return f, false
			}
			*dst = &t
		}
	}
	if v := q.Get("before"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			writeError(w, http.StatusBadRequest, "invalid before")
			return f, false
		}
		f.Before = n
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 200 {
			writeError(w, http.StatusBadRequest, "limit must be 1-200")
			return f, false
		}
		f.Limit = n
	}
	return f, true
}

func (a *App) writeAccessLogs(w http.ResponseWriter, r *http.Request, f store.AccessFilter) {
	logs, err := a.db.ListAccessLogs(r.Context(), f)
	if err != nil {
		storeError(w, err, "access logs")
		return
	}
	resp := accessLogsResponse{Logs: logs}
	if len(logs) == f.Limit {
		next := logs[len(logs)-1].ID
		resp.NextBefore = &next
	}
	writeJSON(w, http.StatusOK, resp)
}

// GET /api/access-logs (admin): toàn bộ, lọc thêm được theo ?userId=.
func (a *App) listAccessLogs(w http.ResponseWriter, r *http.Request) {
	f, ok := parseAccessFilter(w, r)
	if !ok {
		return
	}
	f.UserID = r.URL.Query().Get("userId")
	a.writeAccessLogs(w, r, f)
}

// GET /api/me/access-logs: chỉ lượt của người đang đăng nhập.
func (a *App) listMyAccessLogs(w http.ResponseWriter, r *http.Request) {
	f, ok := parseAccessFilter(w, r)
	if !ok {
		return
	}
	f.UserID = authFrom(r).user.ID
	a.writeAccessLogs(w, r, f)
}

// GET /api/stats/overview: admin nhận số liệu toàn hệ thống, user chỉ của mình.
func (a *App) statsOverview(w http.ResponseWriter, r *http.Request) {
	user := authFrom(r).user
	scope := user.ID
	if user.Role == store.RoleAdmin {
		scope = ""
	}
	o, err := a.db.Overview(r.Context(), a.cfg.TimeZone, scope)
	if err != nil {
		storeError(w, err, "overview")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		store.Overview
		TimeZone string       `json:"timeZone"`
		Devices  []deviceInfo `json:"devices"`
	}{o, a.cfg.TimeZone, a.devices.list()})
}

// ---------- MQTT từ mạch ----------

type accessLogMessage struct {
	UserID      *string `json:"userId"`
	EventID     string  `json:"eventId"`
	OccurredAt  int64   `json:"occurredAt"`
	TimeUnknown bool    `json:"timeUnknown"`
	UID         string  `json:"uid"`
	Method      string  `json:"method"`
	Result      string  `json:"result"`
	Reason      string  `json:"reason"`
	AgeMs       int64   `json:"ageMs"` // bao lâu trước khi gửi (log gửi lại sau khi mất mạng)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// access/log: {"uid","method","result","reason","ageMs"}.
func (a *App) mqttAccessLog(ctx context.Context, deviceID, payload string) error {
	var m accessLogMessage
	if err := json.Unmarshal([]byte(payload), &m); err != nil {
		log.Printf("[ACCESS] bad payload from %s: %q", deviceID, payload)
		return nil
	}
	if !store.AccessMethods[m.Method] || (m.Result != store.ResultGranted && m.Result != store.ResultDenied) {
		log.Printf("[ACCESS] bad method/result from %s: %q", deviceID, payload)
		return nil
	}
	age := time.Duration(min(max(m.AgeMs, 0), maxLogAge.Milliseconds())) * time.Millisecond
	at := time.Now().Add(-age)
	if m.OccurredAt >= 1700000000 && m.OccurredAt <= time.Now().Unix() {
		at = time.Unix(m.OccurredAt, 0)
	}
	if m.TimeUnknown {
		m.Reason += " (time unknown after reboot)"
	}
	entry, err := a.db.InsertAccessLog(ctx, store.NewAccessLog{
		EventID:  truncate(m.EventID, 64),
		UserID:   m.UserID,
		DeviceID: deviceID,
		CardUID:  truncate(strings.TrimSpace(m.UID), 64),
		Method:   m.Method,
		Result:   m.Result,
		Reason:   truncate(strings.TrimSpace(m.Reason), 120),
		At:       at,
	})
	if err != nil {
		return err
	}
	if m.EventID != "" {
		a.pub.Publish("smartlock/device/"+deviceID+"/access/log/ack", m.EventID)
	}
	if !entry.Inserted {
		return nil
	}
	log.Printf("[ACCESS] %s card=%s %s via %s (%s)", deviceID, entry.CardUID, entry.Result, entry.Method, entry.Reason)
	ev := Event{Type: eventAccess, Data: entry, AdminOnly: true}
	if entry.User != nil {
		ev.AdminOnly, ev.UserID = false, entry.User.ID
	}
	a.events.Publish(ev)
	return nil
}

type faceStatusMessage struct {
	EventID string `json:"eventId,omitempty"`
	Phase   string `json:"phase"` // enroll | verify
	State   string `json:"state"` // started | prompt | capturing | sample | matched | mismatch | done | failed | busy
	UID     string `json:"uid"`
	Sample  int    `json:"sample"`
	Total   int    `json:"total"`
	Message string `json:"message"`
}

// face/status: chuyển tiếp lên web; kết thúc đăng ký thì ghi số mẫu cho thẻ.
func (a *App) mqttFaceStatus(ctx context.Context, deviceID, payload string) error {
	var m faceStatusMessage
	if err := json.Unmarshal([]byte(payload), &m); err != nil || (m.Phase != "enroll" && m.Phase != "verify") {
		log.Printf("[FACE] bad status from %s: %q", deviceID, payload)
		return nil
	}
	owner, err := a.db.CardOwner(ctx, m.UID)
	if err != nil {
		return err
	}
	// Chỉ "done" mới chắc số mẫu trên mạch (đăng ký hỏng giữa chừng có thể còn mẫu cũ).
	if m.Phase == "enroll" && m.State == "done" && m.Sample > 0 {
		if owner, err = a.db.SetCardFaceSamples(ctx, m.UID, m.Sample); err != nil && err != store.ErrNotFound {
			return err
		}
		log.Printf("[FACE] %s card=%s enrolled %d/%d samples (%s)", deviceID, m.UID, m.Sample, m.Total, m.State)
		a.publishCards(ctx)
	}
	ev := Event{Type: eventFace, AdminOnly: true, Data: struct {
		faceStatusMessage
		DeviceID string `json:"deviceId"`
	}{m, deviceID}}
	if owner != "" {
		ev.AdminOnly, ev.UserID = false, owner
	}
	a.events.Publish(ev)
	if m.EventID != "" {
		a.pub.Publish("smartlock/device/"+deviceID+"/access/log/ack", m.EventID)
	}
	return nil
}

// status: "online" (retain) khi kết nối, "offline" là LWT của broker.
func (a *App) mqttDeviceStatus(deviceID, payload string) {
	online := strings.TrimSpace(payload) == "online"
	if d, ok := a.devices.setOnline(deviceID, online, time.Now()); ok {
		a.events.Publish(Event{Type: eventDevice, Data: d})
	}
}

// ---------- Khuôn mặt từ web ----------

// POST /api/face/enroll {uid, deviceId?}: mạch vào bước đăng ký khuôn mặt cho thẻ uid.
func (a *App) startFaceEnroll(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UID      string `json:"uid"`
		DeviceID string `json:"deviceId"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	uid := strings.TrimSpace(req.UID)
	if uid == "" || len(uid) > 31 {
		writeError(w, http.StatusBadRequest, "uid is required")
		return
	}
	if _, err := a.db.GetCard(r.Context(), uid); err != nil {
		storeError(w, err, "card")
		return
	}
	id, ok := a.resolveDevice(w, req.DeviceID)
	if !ok {
		return
	}
	a.pub.Publish(topicFaceEnrollStart(id), uid)
	w.WriteHeader(http.StatusAccepted)
}

// POST /api/face/capture {deviceId?}: tương đương bấm # trong bước khuôn mặt.
func (a *App) captureFace(w http.ResponseWriter, r *http.Request) {
	id, ok := a.enrollDevice(w, r)
	if !ok {
		return
	}
	a.pub.Publish(topicFaceCapture(id), "1")
	w.WriteHeader(http.StatusAccepted)
}

func (a *App) cameraCommand(w http.ResponseWriter, r *http.Request, topic func(string) string) {
	var req enrollRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	id, ok := a.resolveDevice(w, req.DeviceID)
	if !ok {
		return
	}
	a.pub.Publish(topic(id), "1")
	w.WriteHeader(http.StatusAccepted)
}
func (a *App) startCamera(w http.ResponseWriter, r *http.Request) {
	a.cameraCommand(w, r, topicCameraStart)
}
func (a *App) stopCamera(w http.ResponseWriter, r *http.Request) {
	a.cameraCommand(w, r, topicCameraStop)
}
func (a *App) captureCamera(w http.ResponseWriter, r *http.Request) {
	a.cameraCommand(w, r, topicCameraCapture)
}

// POST /api/face/cancel {deviceId?}
func (a *App) cancelFace(w http.ResponseWriter, r *http.Request) {
	var req enrollRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	id, ok := a.resolveDevice(w, req.DeviceID)
	if !ok {
		return
	}
	a.pub.Publish(topicFaceCancel(id), "1")
	w.WriteHeader(http.StatusAccepted)
}

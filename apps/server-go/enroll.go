package main

import (
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// Trạng thái phiên đăng ký thẻ từ web, gửi qua sự kiện "enroll".
const (
	enrollStarted   = "started"   // server đã gửi lệnh, chờ mạch xác nhận
	enrollReady     = "ready"     // mạch đang hiện "Scan card"
	enrollScanned   = "scanned"   // mạch đã gửi UID thẻ
	enrollCancelled = "cancelled" // huỷ từ web hoặc phím # trên mạch
	enrollTimeout   = "timeout"   // mạch hết thời gian chờ thẻ
	enrollBusy      = "busy"      // mạch đang ở bước khác, không vào được chế độ đăng ký
)

// enrollWindow: mạch chờ thẻ tối đa bấy lâu (phải khớp AppConfig::Enroll::WAIT_MS).
const enrollWindow = 60 * time.Second

type enrollStatus struct {
	State     string `json:"state"`
	DeviceID  string `json:"deviceId"`
	UID       string `json:"uid,omitempty"`
	StartedBy string `json:"startedBy,omitempty"`
	ExpiresAt int64  `json:"expiresAt"` // ms, Unix epoch
}

// enrollTracker nhớ phiên đăng ký gần nhất (để web mở lại trang vẫn thấy trạng thái).
type enrollTracker struct {
	mu   sync.Mutex
	now  func() time.Time
	last *enrollStatus
}

func (t *enrollTracker) set(s enrollStatus) enrollStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	if s.ExpiresAt == 0 && t.last != nil && t.last.DeviceID == s.DeviceID {
		s.ExpiresAt = t.last.ExpiresAt
		if s.StartedBy == "" {
			s.StartedBy = t.last.StartedBy
		}
	}
	t.last = &s
	return s
}

// snapshot: phiên còn hạn (nil nếu không có).
func (t *enrollTracker) snapshot() *enrollStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.last == nil || t.now().UnixMilli() > t.last.ExpiresAt {
		return nil
	}
	s := *t.last
	return &s
}

func (a *App) setEnroll(s enrollStatus) {
	s = a.enroll.set(s)
	a.events.Publish(Event{Type: eventEnroll, Data: s, AdminOnly: true})
}

// deviceRegistry: các mạch đã từng gửi MQTT (và DEVICE_ID trong cấu hình).
type deviceRegistry struct {
	mu      sync.Mutex
	devices map[string]*deviceState
}

type deviceState struct {
	lastSeen time.Time
	online   *bool // nil = chưa nhận topic status
}

type deviceInfo struct {
	ID       string     `json:"id"`
	Online   *bool      `json:"online"` // null = chưa rõ (firmware cũ hoặc chưa kết nối)
	LastSeen *time.Time `json:"lastSeen"`
}

func newDeviceRegistry(ids ...string) *deviceRegistry {
	r := &deviceRegistry{devices: map[string]*deviceState{}}
	for _, id := range ids {
		if id != "" {
			r.devices[id] = &deviceState{}
		}
	}
	return r
}

func (r *deviceRegistry) get(id string) *deviceState {
	d, ok := r.devices[id]
	if !ok {
		d = &deviceState{}
		r.devices[id] = d
	}
	return d
}

func (r *deviceRegistry) seen(id string, at time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.get(id).lastSeen = at
}

func (r *deviceRegistry) setOnline(id string, online bool, at time.Time) deviceInfo {
	r.mu.Lock()
	defer r.mu.Unlock()
	d := r.get(id)
	d.online = &online
	d.lastSeen = at
	return d.info(id)
}

func (d *deviceState) info(id string) deviceInfo {
	out := deviceInfo{ID: id, Online: d.online}
	if !d.lastSeen.IsZero() {
		t := d.lastSeen
		out.LastSeen = &t
	}
	return out
}

func (r *deviceRegistry) list() []deviceInfo {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]deviceInfo, 0, len(r.devices))
	for id, d := range r.devices {
		out = append(out, d.info(id))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// resolve: id được chỉ định, hoặc mạch duy nhất đang biết.
func (r *deviceRegistry) resolve(id string) (string, bool) {
	if id != "" {
		return id, true
	}
	list := r.list()
	if len(list) == 1 {
		return list[0].ID, true
	}
	return "", false
}

// GET /api/devices
func (a *App) listDevices(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, struct {
		Devices []deviceInfo `json:"devices"`
	}{a.devices.list()})
}

type enrollRequest struct {
	DeviceID string `json:"deviceId"`
}

func (a *App) enrollDevice(w http.ResponseWriter, r *http.Request) (string, bool) {
	var req enrollRequest
	if !decodeJSON(w, r, &req) {
		return "", false
	}
	return a.resolveDevice(w, req.DeviceID)
}

// resolveDevice: deviceId được chỉ định, hoặc mạch duy nhất đang biết; sai thì trả 400.
func (a *App) resolveDevice(w http.ResponseWriter, deviceID string) (string, bool) {
	id, ok := a.devices.resolve(strings.TrimSpace(deviceID))
	if !ok {
		writeError(w, http.StatusBadRequest, "deviceId is required")
		return "", false
	}
	if strings.ContainsAny(id, "/+#") {
		writeError(w, http.StatusBadRequest, "invalid deviceId")
		return "", false
	}
	return id, true
}

// POST /api/enroll/start {deviceId?}: bảo mạch vào chế độ chờ quét thẻ.
// Cần đã qua bước mật khẩu master + OTP (thay cho nhập mật khẩu master trên keypad).
func (a *App) startEnroll(w http.ResponseWriter, r *http.Request) {
	id, ok := a.enrollDevice(w, r)
	if !ok {
		return
	}
	a.pub.Publish(topicCardEnrollStart(id), "1")
	s := enrollStatus{
		State:     enrollStarted,
		DeviceID:  id,
		StartedBy: authFrom(r).user.Email,
		ExpiresAt: a.enroll.now().Add(enrollWindow).UnixMilli(),
	}
	a.setEnroll(s)
	writeJSON(w, http.StatusOK, s)
}

// POST /api/enroll/cancel {deviceId?}
func (a *App) cancelEnroll(w http.ResponseWriter, r *http.Request) {
	id, ok := a.enrollDevice(w, r)
	if !ok {
		return
	}
	a.pub.Publish(topicCardEnrollCancel(id), "1")
	a.setEnroll(enrollStatus{State: enrollCancelled, DeviceID: id})
	w.WriteHeader(http.StatusNoContent)
}

// GET /api/enroll: phiên đăng ký còn hạn, hoặc {"enroll":null}.
func (a *App) getEnroll(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, struct {
		Enroll *enrollStatus `json:"enroll"`
	}{a.enroll.snapshot()})
}

// card/enroll/state từ mạch: ready | cancelled | timeout | busy.
func (a *App) mqttEnrollState(deviceID, state string) {
	switch state {
	case enrollReady, enrollCancelled, enrollTimeout, enrollBusy:
		a.setEnroll(enrollStatus{State: state, DeviceID: deviceID})
	}
}

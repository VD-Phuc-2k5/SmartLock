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

// enrollTracker nhớ phiên đăng ký của từng mạch (để web mở lại trang vẫn thấy trạng thái).
type enrollTracker struct {
	mu       sync.Mutex
	now      func() time.Time
	byDevice map[string]*trackedEnroll
}

type trackedEnroll struct {
	status  enrollStatus
	updated time.Time
}

func newEnrollTracker(now func() time.Time) *enrollTracker {
	return &enrollTracker{now: now, byDevice: map[string]*trackedEnroll{}}
}

func (t *enrollTracker) set(s enrollStatus) enrollStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	prev := t.byDevice[s.DeviceID]
	active := prev != nil && prev.status.ExpiresAt > now.UnixMilli()
	if active && s.StartedBy == "" {
		s.StartedBy = prev.status.StartedBy
	}
	switch s.State {
	case enrollReady, enrollScanned:
		// Mạch đếm lại 60 giây mỗi khi sẵn sàng hoặc vừa quét xong một thẻ.
		s.ExpiresAt = now.Add(enrollWindow).UnixMilli()
	case enrollStarted:
		// startEnroll đặt sẵn ExpiresAt
	default:
		s.ExpiresAt = 0 // cancelled / timeout / busy: phiên kết thúc
	}
	t.byDevice[s.DeviceID] = &trackedEnroll{status: s, updated: now}
	return s
}

// snapshot: phiên còn hạn được cập nhật gần nhất (nil nếu không có).
func (t *enrollTracker) snapshot() *enrollStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	var best *trackedEnroll
	for _, e := range t.byDevice {
		if e.status.ExpiresAt > t.now().UnixMilli() && (best == nil || e.updated.After(best.updated)) {
			best = e
		}
	}
	if best == nil {
		return nil
	}
	s := best.status
	return &s
}

func (a *App) setEnroll(s enrollStatus) {
	s = a.enroll.set(s)
	a.events.Publish(Event{Type: eventEnroll, Data: s, AdminOnly: true})
}

// deviceRegistry: các mạch đã gửi MQTT. DEVICE_ID trong cấu hình chỉ dùng khi
// chưa thấy mạch nào (ID cấu hình sai không được làm thành "hai mạch").
type deviceRegistry struct {
	mu       sync.Mutex
	fallback string
	devices  map[string]*deviceState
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

func newDeviceRegistry(fallback string) *deviceRegistry {
	return &deviceRegistry{fallback: fallback, devices: map[string]*deviceState{}}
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

// setOnline ghi trạng thái từ topic status. "offline" (last will, broker giữ lại) của
// mạch server chưa từng thấy thì bỏ qua: mạch đã gỡ/đổi tên không quay lại danh sách
// sau mỗi lần khởi động server. lastSeen chỉ đổi khi mạch thực sự online.
func (r *deviceRegistry) setOnline(id string, online bool, at time.Time) (deviceInfo, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	d, known := r.devices[id]
	if !known && !online {
		return deviceInfo{}, false
	}
	if !known {
		d = r.get(id)
	}
	d.online = &online
	if online {
		d.lastSeen = at
	}
	return d.info(id), true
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
	if len(r.devices) == 0 && r.fallback != "" {
		return []deviceInfo{{ID: r.fallback}}
	}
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

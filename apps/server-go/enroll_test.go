package main

import (
	"testing"
	"time"
)

func TestEnrollTrackerPerDevice(t *testing.T) {
	now := time.Unix(1000, 0)
	tr := newEnrollTracker(func() time.Time { return now })
	tr.set(enrollStatus{State: enrollStarted, DeviceID: "d1", StartedBy: "a@x", ExpiresAt: now.Add(enrollWindow).UnixMilli()})

	// Mạch khác báo bận: không được xoá phiên của d1.
	tr.set(enrollStatus{State: enrollBusy, DeviceID: "d2"})
	if s := tr.snapshot(); s == nil || s.DeviceID != "d1" {
		t.Fatalf("snapshot after other device: %+v", s)
	}

	// Quét thẻ ở giây 50: mạch đếm lại 60 giây nên phiên còn tới giây 110.
	now = now.Add(50 * time.Second)
	tr.set(enrollStatus{State: enrollScanned, DeviceID: "d1", UID: "AA"})
	now = now.Add(30 * time.Second)
	s := tr.snapshot()
	if s == nil || s.State != enrollScanned || s.StartedBy != "a@x" {
		t.Fatalf("snapshot after rescan window: %+v", s)
	}

	tr.set(enrollStatus{State: enrollCancelled, DeviceID: "d1"})
	if s := tr.snapshot(); s != nil {
		t.Fatalf("cancelled still active: %+v", s)
	}
}

func TestDeviceRegistryFallback(t *testing.T) {
	r := newDeviceRegistry("esp32-01")
	if id, ok := r.resolve(""); !ok || id != "esp32-01" {
		t.Fatalf("fallback: %q %v", id, ok)
	}
	// Mạch thật có ID khác cấu hình: chỉ còn mạch thật.
	r.seen("lock-a", time.Now())
	if id, ok := r.resolve(""); !ok || id != "lock-a" {
		t.Fatalf("seen device: %q %v", id, ok)
	}
}

func TestDeviceRegistryRetainedOffline(t *testing.T) {
	r := newDeviceRegistry("")
	// LWT "offline" broker giữ lại của mạch đã gỡ: không thêm vào danh sách.
	if _, ok := r.setOnline("old-board", false, time.Now()); ok || len(r.list()) != 0 {
		t.Fatalf("unknown offline device registered: %v", r.list())
	}
	at := time.Unix(100, 0)
	r.setOnline("lock-a", true, at)
	d, ok := r.setOnline("lock-a", false, at.Add(time.Hour))
	if !ok || d.LastSeen == nil || !d.LastSeen.Equal(at) {
		t.Fatalf("offline changed lastSeen: %+v", d)
	}
}

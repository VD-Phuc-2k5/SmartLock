package main

import (
	"net/http/httptest"
	"testing"
)

func TestOriginAllowed(t *testing.T) {
	a := &App{cfg: Config{ClientOrigin: "http://localhost:3000, https://lock.example"}}
	for _, tc := range []struct {
		origin, host, fwd string
		want              bool
	}{
		{"http://localhost:3000", "api:3001", "", true},
		{"https://lock.example", "api:3001", "", true},
		// Qua proxy của Next: cùng host với trang, cổng nào cũng được.
		{"http://192.168.1.20:4123", "127.0.0.1:3001", "192.168.1.20:4123", true},
		{"http://192.168.1.20:4123", "192.168.1.20:4123", "", true},
		{"http://evil.example", "127.0.0.1:3001", "192.168.1.20:4123", false},
		{"null", "127.0.0.1:3001", "", false},
	} {
		r := httptest.NewRequest("POST", "/api/auth/logout", nil)
		r.Host = tc.host
		if tc.fwd != "" {
			r.Header.Set("X-Forwarded-Host", tc.fwd)
		}
		if got := a.originAllowed(r, tc.origin); got != tc.want {
			t.Errorf("origin %s host %s fwd %s: got %v", tc.origin, tc.host, tc.fwd, got)
		}
	}
}

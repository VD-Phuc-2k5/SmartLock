package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCaptureFaceCommand(t *testing.T) {
	for _, tc := range []struct {
		name, device, body, topic string
		status                    int
	}{
		{"default device", "d1", `{}`, "smartlock/device/d1/face/capture", 202},
		{"selected device", "d1", `{"deviceId":"d2"}`, "smartlock/device/d2/face/capture", 202},
		{"missing device", "", `{}`, "", 400},
		{"wildcard device", "d1", `{"deviceId":"a/#"}`, "", 400},
		{"invalid body", "d1", `{`, "", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pub := &fakePub{}
			a := &App{pub: pub, devices: newDeviceRegistry(tc.device)}
			w := httptest.NewRecorder()
			a.captureFace(w, httptest.NewRequest(http.MethodPost, "/api/face/capture", strings.NewReader(tc.body)))
			if w.Code != tc.status {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
			msgs := pub.all()
			if tc.topic == "" {
				if len(msgs) != 0 {
					t.Fatalf("invalid request published %v", msgs)
				}
			} else if len(msgs) != 1 || msgs[0] != (published{tc.topic, "1"}) {
				t.Fatalf("published %v", msgs)
			}
		})
	}
}

func TestCaptureFaceRequiresLogin(t *testing.T) {
	h := newHarnessNoDB(t)
	st, body := h.api(t, "POST", "/api/face/capture", `{}`)
	expectStatus(t, st, body, http.StatusUnauthorized)
	if len(h.pub.all()) != 0 {
		t.Fatal("unauthenticated capture published an MQTT command")
	}
}

func TestCameraCommands(t *testing.T) {
	for _, action := range []string{"start", "stop", "capture"} {
		for _, tc := range []struct {
			name, body, device string
			status             int
		}{
			{"default", `{}`, "d1", 202},
			{"selected", `{"deviceId":"d2"}`, "d2", 202},
			{"invalid", `{"deviceId":"a/#"}`, "", 400},
			{"invalid body", `{`, "", 400},
		} {
			t.Run(action+"/"+tc.name, func(t *testing.T) {
				pub := &fakePub{}
				a := &App{pub: pub, devices: newDeviceRegistry("d1")}
				handler := map[string]http.HandlerFunc{"start": a.startCamera, "stop": a.stopCamera, "capture": a.captureCamera}[action]
				w := httptest.NewRecorder()
				handler(w, httptest.NewRequest("POST", "/api/camera/"+action, strings.NewReader(tc.body)))
				if w.Code != tc.status {
					t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
				}
				msgs := pub.all()
				if tc.status == 202 {
					want := published{"smartlock/device/" + tc.device + "/camera/" + action, "1"}
					if len(msgs) != 1 || msgs[0] != want {
						t.Fatalf("published %v want %v", msgs, want)
					}
				} else if len(msgs) != 0 {
					t.Fatalf("invalid request published %v", msgs)
				}
			})
		}
	}
}

func TestCameraCommandsRequireLogin(t *testing.T) {
	h := newHarnessNoDB(t)
	for _, action := range []string{"start", "stop", "capture"} {
		st, body := h.api(t, "POST", "/api/camera/"+action, `{}`)
		expectStatus(t, st, body, http.StatusUnauthorized)
	}
	if len(h.pub.all()) != 0 {
		t.Fatal("unauthenticated camera command published")
	}
}

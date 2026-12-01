package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"smartlockadmin/server/internal/config"
	mqttclient "smartlockadmin/server/internal/mqtt"
	"smartlockadmin/server/internal/otp"
	"smartlockadmin/server/internal/store"
)

// The exact same observable contracts run against the unmodified legacy Node
// server and the Go handlers with real PostgreSQL. See scripts/test-node-compat.sh.
func TestNodeParity(t *testing.T) {
	reference := requireNodeReference(t)
	databaseURL := temporaryPostgres(t)
	for _, implementation := range []string{"node", "go"} {
		t.Run(implementation, func(t *testing.T) {
			broker := newTestBroker(t)
			smtp := newTestSMTP(t)
			forwarded := make(chan []byte, 32)
			media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				data, _ := io.ReadAll(r.Body)
				forwarded <- data
				w.WriteHeader(200)
			}))
			t.Cleanup(media.Close)
			work := t.TempDir()
			legacy := filepath.Join(work, "cards.json")
			if err := os.WriteFile(legacy, []byte(`["F0",{"uid":"10","email":"owner@example.test"}]`), 0600); err != nil {
				t.Fatal(err)
			}
			_, smtpPort, _ := net.SplitHostPort(smtp.address)
			port, _ := strconv.Atoi(smtpPort)
			cfg := config.Config{DatabaseURL: databaseURL, CardFile: legacy, ClientOrigin: "http://localhost:3000", CameraMaxUploadBytes: 16, CaptureDirectory: filepath.Join(work, "data", "captures"), WebRTCFrameURL: media.URL + "/frame", WebRTCStateURL: media.URL + "/state", SMTPHost: "127.0.0.1", SMTPPort: port, SMTPUser: "admin@example.test", SMTPPass: "local-test-password", SMTPFrom: "lock@example.test", EmailSubject: "Compatibility OTP"}
			var baseURL string
			var cards *store.Cards
			if implementation == "node" {
				baseURL = startNodeReference(t, reference, work, legacy, broker.url, cfg)
			} else {
				var err error
				cards, err = store.OpenCards(databaseURL, legacy)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = cards.Close() })
				a := &app{cfg: cfg, cards: cards, otp: otp.New(), events: newWebHub(), camera: newCameraRelay(cfg)}
				a.mqtt, err = mqttclient.Connect(broker.url, "compat-go", a.handleMQTT)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { a.mqtt.Disconnect(0) })
				server := httptest.NewServer(a.routes())
				t.Cleanup(server.Close)
				baseURL = server.URL
			}
			broker.waitSubscriptions(t)
			device, messages := observeMQTT(t, broker)
			client := &http.Client{Timeout: 5 * time.Second}
			request := func(t *testing.T, method, path, body string, status int, want string) {
				t.Helper()
				req, err := http.NewRequest(method, baseURL+path, strings.NewReader(body))
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Content-Type", "application/json")
				response, err := client.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer response.Body.Close()
				data, err := io.ReadAll(response.Body)
				if err != nil {
					t.Fatal(err)
				}
				if response.StatusCode != status {
					t.Errorf("%s %s: status=%d want=%d body=%s", method, path, response.StatusCode, status, data)
				}
				if response.Header.Get("Content-Type") != "application/json" {
					t.Errorf("unexpected Content-Type: %s", response.Header.Get("Content-Type"))
				}
				assertJSON(t, data, []byte(want))
			}
			t.Run("legacy_import_preserves_order", func(t *testing.T) {
				request(t, "GET", "/api/cards", "", 200, `{"cards":[{"uid":"F0","email":""},{"uid":"10","email":"owner@example.test"}]}`)
			})
			cases := []struct {
				name, method, path, body string
				status                   int
				want                     string
			}{
				{"cards_missing", "PUT", "/api/cards", `{}`, 400, `{"error":"invalid cards"}`},
				{"cards_null", "PUT", "/api/cards", `{"cards":null}`, 400, `{"error":"invalid cards"}`},
				{"cards_object", "PUT", "/api/cards", `{"cards":{}}`, 400, `{"error":"invalid cards"}`},
				{"card_string", "PUT", "/api/cards", `{"cards":["uid"]}`, 400, `{"error":"invalid cards"}`},
				{"card_null", "PUT", "/api/cards", `{"cards":[null]}`, 400, `{"error":"invalid cards"}`},
				{"uid_missing", "PUT", "/api/cards", `{"cards":[{}]}`, 400, `{"error":"invalid cards"}`},
				{"uid_empty", "PUT", "/api/cards", `{"cards":[{"uid":""}]}`, 400, `{"error":"invalid cards"}`},
				{"uid_number", "PUT", "/api/cards", `{"cards":[{"uid":123}]}`, 400, `{"error":"invalid cards"}`},
				{"email_null", "PUT", "/api/cards", `{"cards":[{"uid":"X","email":null}]}`, 400, `{"error":"invalid cards"}`},
				{"email_number", "PUT", "/api/cards", `{"cards":[{"uid":"X","email":123}]}`, 400, `{"error":"invalid cards"}`},
				{"issue_malformed_json", "POST", "/api/otp", `{`, 400, `{"error":"invalid JSON body"}`},
				{"issue_device_missing", "POST", "/api/otp", `{"email":"a@b"}`, 400, `{"error":"deviceId is required"}`},
				{"issue_device_empty", "POST", "/api/otp", `{"deviceId":"","email":"a@b"}`, 400, `{"error":"deviceId is required"}`},
				{"issue_device_number", "POST", "/api/otp", `{"deviceId":12,"email":"a@b"}`, 400, `{"error":"deviceId is required"}`},
				{"issue_email_missing", "POST", "/api/otp", `{"deviceId":"lock"}`, 400, `{"error":"email is required"}`},
				{"issue_email_invalid", "POST", "/api/otp", `{"deviceId":"lock","email":"bad"}`, 400, `{"error":"email is required"}`},
				{"issue_email_null", "POST", "/api/otp", `{"deviceId":"lock","email":null}`, 400, `{"error":"email is required"}`},
				{"verify_malformed_json", "POST", "/api/otp/verify", `{`, 400, `{"error":"invalid JSON body"}`},
				{"verify_missing", "POST", "/api/otp/verify", `{}`, 400, `{"error":"deviceId and code are required"}`},
				{"verify_null", "POST", "/api/otp/verify", `{"deviceId":null,"code":null}`, 400, `{"error":"deviceId and code are required"}`},
				{"verify_number", "POST", "/api/otp/verify", `{"deviceId":"lock","code":123456}`, 400, `{"error":"deviceId and code are required"}`},
				{"verify_empty_strings", "POST", "/api/otp/verify", `{"deviceId":"","code":""}`, 200, `{"valid":false}`},
				{"verify_unknown", "POST", "/api/otp/verify", `{"deviceId":"absent","code":"123456","extra":true}`, 200, `{"valid":false}`},
				{"camera_initial_state", "GET", "/api/camera/state", "", 200, `{"state":"IDLE"}`},
				{"camera_no_frame", "GET", "/api/camera/frame", "", 404, `{"error":"no camera frame"}`},
				{"camera_invalid_state", "POST", "/api/camera/state", `{"state":"IDLE"}`, 400, `{"error":"invalid camera state"}`},
				{"camera_missing_state", "POST", "/api/camera/state", `{}`, 400, `{"error":"invalid camera state"}`},
				{"camera_bad_json", "POST", "/api/camera/state", `{`, 400, `{"error":"invalid camera state payload"}`},
				{"unknown_path", "GET", "/api/unknown", "", 404, `{"error":"not found"}`},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) { request(t, tc.method, tc.path, tc.body, tc.status, tc.want) })
			}
			t.Run("cards_optional_email_and_ignored_fields", func(t *testing.T) {
				request(t, "PUT", "/api/cards", `{"ignored":true,"cards":[{"uid":"F0","ignored":1},{"uid":"10","email":"owner@example.test"}]}`, 200, `{"cards":[{"uid":"F0","email":""},{"uid":"10","email":"owner@example.test"}]}`)
			})
			t.Run("cards_sse_enroll_duplicate_verify", func(t *testing.T) {
				ctx, cancel := contextWithTestTimeout(t)
				defer cancel()
				req, _ := http.NewRequestWithContext(ctx, "GET", baseURL+"/api/cards/events", nil)
				response, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer response.Body.Close()
				if response.StatusCode != 200 || response.Header.Get("Content-Type") != "text/event-stream" {
					t.Fatal(response.Status, response.Header)
				}
				reader := bufio.NewReader(response.Body)
				initial := nextSSE(t, reader)
				assertJSON(t, initial, []byte(`{"cards":[{"uid":"F0","email":""},{"uid":"10","email":"owner@example.test"}]}`))
				waitToken(t, device.Publish("smartlock/device/lock/card/enroll", 0, false, "ABCD"))
				if got := awaitMQTT(t, messages, "smartlock/device/lock/card/enroll/result"); got != "ok" {
					t.Fatal(got)
				}
				assertJSON(t, nextSSE(t, reader), []byte(`{"cards":[{"uid":"F0","email":""},{"uid":"10","email":"owner@example.test"},{"uid":"ABCD","email":""}]}`))
				waitToken(t, device.Publish("smartlock/device/lock/card/enroll", 0, false, "ABCD"))
				if got := awaitMQTT(t, messages, "smartlock/device/lock/card/enroll/result"); got != "duplicate" {
					t.Fatal(got)
				}
				waitToken(t, device.Publish("smartlock/device/lock/card/verify", 0, false, "missing"))
				if got := awaitMQTT(t, messages, "smartlock/device/lock/card/verify/result"); got != "invalid" {
					t.Fatal(got)
				}
				waitToken(t, device.Publish("smartlock/device/lock/card/verify", 0, false, "ABCD"))
				if got := awaitMQTT(t, messages, "smartlock/device/lock/card/verify/result"); got != "valid" {
					t.Fatal(got)
				}
				request(t, "PUT", "/api/cards", `{"cards":[{"uid":"10","email":"owner@example.test"},{"uid":"ABCD","email":""}]}`, 200, `{"cards":[{"uid":"10","email":"owner@example.test"},{"uid":"ABCD","email":""}]}`)
				assertJSON(t, nextSSE(t, reader), []byte(`{"cards":[{"uid":"10","email":"owner@example.test"},{"uid":"ABCD","email":""}]}`))
			})
			t.Run("card_verify_issues_otp_to_owner", func(t *testing.T) {
				waitToken(t, device.Publish("smartlock/device/lock/card/verify", 0, false, "10"))
				if got := awaitMQTT(t, messages, "smartlock/device/lock/card/verify/result"); got != "valid" {
					t.Fatal(got)
				}
				code := awaitMQTT(t, messages, "smartlock/device/lock/otp")
				assertOTPCode(t, code)
				awaitEmail(t, smtp, "owner@example.test", code)
				request(t, "POST", "/api/otp/verify", fmt.Sprintf(`{"deviceId":"lock","code":%q}`, code), 200, `{"valid":true}`)
				request(t, "POST", "/api/otp/verify", fmt.Sprintf(`{"deviceId":"lock","code":%q}`, code), 200, `{"valid":false}`)
			})
			t.Run("mqtt_otp_request_uses_default_email", func(t *testing.T) {
				waitToken(t, device.Publish("smartlock/device/second/otp/request", 0, false, "1"))
				code := awaitMQTT(t, messages, "smartlock/device/second/otp")
				assertOTPCode(t, code)
				awaitEmail(t, smtp, "admin@example.test", code)
			})
			t.Run("http_otp_ttl_delivery_and_one_time_use", func(t *testing.T) {
				before := time.Now().UnixMilli()
				res, err := client.Post(baseURL+"/api/otp", "application/json", strings.NewReader(`{"deviceId":"http-lock","email":"http@example.test","ignored":true}`))
				if err != nil {
					t.Fatal(err)
				}
				defer res.Body.Close()
				var body struct {
					DeviceID  string `json:"deviceId"`
					ExpiresAt int64  `json:"expiresAt"`
				}
				if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if res.StatusCode != 200 || body.DeviceID != "http-lock" || body.ExpiresAt < before+300000 || body.ExpiresAt > time.Now().UnixMilli()+300000 {
					t.Fatalf("invalid issue response: %d %+v", res.StatusCode, body)
				}
				code := awaitMQTT(t, messages, "smartlock/device/http-lock/otp")
				assertOTPCode(t, code)
				awaitEmail(t, smtp, "http@example.test", code)
				request(t, "POST", "/api/otp/verify", `{"deviceId":"http-lock","code":"wrong"}`, 200, `{"valid":false}`)
				request(t, "POST", "/api/otp/verify", fmt.Sprintf(`{"deviceId":"other-lock","code":%q}`, code), 200, `{"valid":false}`)
				request(t, "POST", "/api/otp/verify", fmt.Sprintf(`{"deviceId":"http-lock","code":%q}`, code), 200, `{"valid":true}`)
				request(t, "POST", "/api/otp/verify", fmt.Sprintf(`{"deviceId":"http-lock","code":%q}`, code), 200, `{"valid":false}`)
			})
			t.Run("camera_websocket_forwarding_and_final_capture", func(t *testing.T) { runCameraParity(t, baseURL, cfg.CaptureDirectory, forwarded, request) })
			t.Run("empty_cards_stay_array", func(t *testing.T) {
				request(t, "PUT", "/api/cards", `{"cards":[]}`, 200, `{"cards":[]}`)
				request(t, "GET", "/api/cards", "", 200, `{"cards":[]}`)
			})
			if cards != nil {
				t.Run("card_order_survives_restart", func(t *testing.T) {
					want := `{"cards":[{"uid":"Z","email":"z@b"},{"uid":"A","email":"a@b"}]}`
					request(t, "PUT", "/api/cards", want, 200, want)
					restored, err := store.OpenCards(databaseURL, legacy)
					if err != nil {
						t.Fatal(err)
					}
					defer restored.Close()
					body, _ := json.Marshal(map[string]any{"cards": restored.List()})
					assertJSON(t, body, []byte(want))
				})
			}
		})
	}
}

func startNodeReference(t *testing.T, reference, work, legacy, broker string, cfg config.Config) string {
	t.Helper()
	listener := testListen(t)
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	command := exec.Command("node", "--import", filepath.Join(reference, "node_modules/tsx/dist/loader.mjs"), filepath.Join(reference, "src/main.ts"))
	command.Dir = work
	command.Env = []string{"PATH=" + os.Getenv("PATH"), "HTTP_PORT=" + strconv.Itoa(port), "MQTT_BROKER_URL=" + broker, "CARD_FILE=" + legacy, "SMTP_HOST=" + cfg.SMTPHost, "SMTP_PORT=" + strconv.Itoa(cfg.SMTPPort), "SMTP_SECURE=false", "SMTP_USER=" + cfg.SMTPUser, "SMTP_PASS=" + cfg.SMTPPass, "SMTP_FROM=" + cfg.SMTPFrom, "EMAIL_SUBJECT=" + cfg.EmailSubject, "WEBRTC_FRAME_URL=" + cfg.WebRTCFrameURL, "WEBRTC_STATE_URL=" + cfg.WebRTCStateURL, "CAMERA_MAX_UPLOAD_BYTES=16"}
	logFile, err := os.Create(filepath.Join(work, "node.log"))
	if err != nil {
		t.Fatal(err)
	}
	command.Stdout = logFile
	command.Stderr = logFile
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = command.Process.Kill()
		_ = command.Wait()
		_ = logFile.Close()
		if t.Failed() {
			data, _ := os.ReadFile(logFile.Name())
			t.Logf("Node reference log:\n%s", data)
		}
	})
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	client := &http.Client{Timeout: 200 * time.Millisecond}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if response, err := client.Get(baseURL + "/api/cards"); err == nil {
			_ = response.Body.Close()
			return baseURL
		}
		time.Sleep(20 * time.Millisecond)
	}
	data, _ := os.ReadFile(logFile.Name())
	t.Fatalf("Node reference did not start: %s", data)
	return ""
}
func assertJSON(t *testing.T, got, want []byte) {
	t.Helper()
	var a, b any
	if err := json.Unmarshal(got, &a); err != nil {
		t.Errorf("invalid response JSON %q: %v", got, err)
		return
	}
	if err := json.Unmarshal(want, &b); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Errorf("got %s; want %s", got, want)
	}
}
func assertOTPCode(t *testing.T, code string) {
	t.Helper()
	if !regexp.MustCompile(`^[0-9]{6}$`).MatchString(code) {
		t.Fatalf("OTP must be 6 decimal digits: %q", code)
	}
}
func nextSSE(t *testing.T, reader *bufio.Reader) []byte {
	t.Helper()
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(line, "data: ") {
			return []byte(strings.TrimSpace(strings.TrimPrefix(line, "data: ")))
		}
	}
}

func runCameraParity(t *testing.T, baseURL, directory string, forwarded <-chan []byte, request func(*testing.T, string, string, string, int, string)) {
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(baseURL, "http")+"/api/camera/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	read := func(kind int, want string) {
		t.Helper()
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		actual, body, err := conn.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		if actual != kind {
			t.Fatalf("frame kind %d want %d", actual, kind)
		}
		if kind == websocket.TextMessage {
			assertJSON(t, body, []byte(want))
		} else if string(body) != want {
			t.Fatalf("frame bytes differ: %q", body)
		}
	}
	read(websocket.TextMessage, `{"type":"state","state":"IDLE"}`)
	for _, state := range []string{"STREAMING", "CAPTURING", "STOPPED", "ERROR"} {
		body := fmt.Sprintf(`{"state":%q}`, state)
		request(t, "POST", "/api/camera/state", body, 200, fmt.Sprintf(`{"success":true,"state":%q}`, state))
		read(websocket.TextMessage, fmt.Sprintf(`{"type":"state","state":%q}`, state))
		select {
		case data := <-forwarded:
			assertJSON(t, data, []byte(body))
		case <-time.After(3 * time.Second):
			t.Fatal("state not forwarded")
		}
	}
	frame := "\xff\xd8camera\xff\xd9"
	upload := func(data, contentType string, status int, final bool) {
		t.Helper()
		req, _ := http.NewRequest("POST", baseURL+"/api/camera/frame", strings.NewReader(data))
		req.Header.Set("Content-Type", contentType)
		if final {
			req.Header.Set("X-Camera-Capture", "final")
		}
		response, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, _ := io.ReadAll(response.Body)
		if response.StatusCode != status {
			t.Fatalf("upload status %d want %d: %s", response.StatusCode, status, body)
		}
		if status == 200 {
			assertJSON(t, body, []byte(fmt.Sprintf(`{"success":true,"size":%d}`, len(data))))
		}
	}
	upload("frame", "text/plain", 415, false)
	upload("", "image/jpeg", 400, false)
	upload(frame, "image/jpeg", 200, true)
	read(websocket.BinaryMessage, frame)
	read(websocket.TextMessage, `{"type":"state","state":"STOPPED"}`)
	select {
	case data := <-forwarded:
		if !bytes.Equal(data, []byte(frame)) {
			t.Fatal("forwarded frame differs")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("frame not forwarded")
	}
	saved, err := os.ReadFile(filepath.Join(directory, "latest.jpg"))
	if err != nil || string(saved) != frame {
		t.Fatalf("final capture differs: %q %v", saved, err)
	}
	response, err := http.Get(baseURL + "/api/camera/frame")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode != 200 || response.Header.Get("Content-Type") != "image/jpeg" || response.Header.Get("Cache-Control") != "no-store" || string(body) != frame {
		t.Fatal("latest JPEG response differs")
	}
	request(t, "GET", "/api/camera/state", "", 200, `{"state":"STOPPED"}`)
	late, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(baseURL, "http")+"/api/camera/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer late.Close()
	_ = late.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, state, err := late.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	assertJSON(t, state, []byte(`{"type":"state","state":"STOPPED"}`))
	kind, image, err := late.ReadMessage()
	if err != nil || kind != websocket.BinaryMessage || string(image) != frame {
		t.Fatalf("late viewer frame differs: %q %v", image, err)
	}
}

func contextWithTestTimeout(t *testing.T) (context.Context, context.CancelFunc) {
	t.Helper()
	return context.WithTimeout(context.Background(), 10*time.Second)
}

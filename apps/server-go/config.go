package main

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"strconv"
)

// Config gom toàn bộ cấu hình, đọc từ biến môi trường (giống apps/server/src/config.ts).
// File .env trong thư mục chạy được nạp trước (xem dotenv.go).
type Config struct {
	HTTPPort string

	MQTTBrokerURL       string // ví dụ mqtt://<IP VPS>:1883 hoặc tcp://<IP VPS>:1883
	MQTTUsername        string
	MQTTPassword        string
	MQTTClientID        string
	MQTTProtocolVersion uint // 3 = MQTT 3.1 (MQIsdp), 4 = MQTT 3.1.1

	WebRTCFrameURL string // webrtc-camera.py
	WebRTCStateURL string

	CameraMaxUploadBytes int64

	OTPLength int
	OTPTTLMs  int64

	SMTPHost   string
	SMTPPort   int
	SMTPSecure bool // true = TLS ngay từ đầu (465), false = STARTTLS nếu server hỗ trợ
	SMTPUser   string
	SMTPPass   string
	SMTPFrom   string

	EmailTo      string // nơi nhận OTP khi board gửi otp/request (= SMTP_USER)
	EmailSubject string

	CardFile string
}

func loadConfig() Config {
	return Config{
		HTTPPort: env("HTTP_PORT", "3001"),

		MQTTBrokerURL:       env("MQTT_BROKER_URL", "mqtt://localhost:1883"),
		MQTTUsername:        env("MQTT_USERNAME", ""),
		MQTTPassword:        env("MQTT_PASSWORD", ""),
		MQTTClientID:        env("MQTT_CLIENT_ID", randomClientID()),
		MQTTProtocolVersion: uint(envInt("MQTT_PROTOCOL_VERSION", 4)),

		WebRTCFrameURL: env("WEBRTC_FRAME_URL", "http://127.0.0.1:8081/frame"),
		WebRTCStateURL: env("WEBRTC_STATE_URL", "http://127.0.0.1:8081/state"),

		CameraMaxUploadBytes: int64(envInt("CAMERA_MAX_UPLOAD_BYTES", 1024*1024)),

		OTPLength: 6,
		OTPTTLMs:  5 * 60 * 1000,

		SMTPHost:   env("SMTP_HOST", "smtp.gmail.com"),
		SMTPPort:   envInt("SMTP_PORT", 465),
		SMTPSecure: env("SMTP_SECURE", "true") == "true",
		SMTPUser:   env("SMTP_USER", ""),
		SMTPPass:   env("SMTP_PASS", ""),
		SMTPFrom:   env("SMTP_FROM", ""),

		EmailTo:      env("SMTP_USER", ""),
		EmailSubject: env("EMAIL_SUBJECT", "Your Smart Lock OTP"),

		CardFile: env("CARD_FILE", "./data/cards.json"),
	}
}

// randomClientID giống mqtt.js ("mqttjs_" + hex ngẫu nhiên): mỗi tiến trình một ID,
// tránh hai server cùng ID đá nhau khỏi broker. MQTT 3.1 giới hạn 23 ký tự.
func randomClientID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return "smartlock-go-" + hex.EncodeToString(b)
}

func env(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	n, err := strconv.Atoi(os.Getenv(key))
	if err != nil {
		return fallback
	}
	return n
}

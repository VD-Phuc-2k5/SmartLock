package main

import (
	"os"
	"strconv"
)

// Config gom toàn bộ cấu hình, đọc từ biến môi trường (giống apps/server/.env).
type Config struct {
	HTTPPort string

	MQTTBrokerURL string // ví dụ tcp://<IP VPS>:1883
	MQTTUsername  string
	MQTTPassword  string
	MQTTClientID  string

	WebRTCFrameURL string // webrtc-camera.py
	WebRTCStateURL string

	CameraMaxUploadBytes int64

	SMTPHost string
	SMTPPort int
	SMTPUser string
	SMTPPass string
	SMTPFrom string

	CardFile string
}

func loadConfig() Config {
	return Config{
		HTTPPort: env("HTTP_PORT", "3001"),

		MQTTBrokerURL: env("MQTT_BROKER_URL", "tcp://localhost:1883"),
		MQTTUsername:  env("MQTT_USERNAME", ""),
		MQTTPassword:  env("MQTT_PASSWORD", ""),
		MQTTClientID:  env("MQTT_CLIENT_ID", "smartlock-server-go"),

		WebRTCFrameURL: env("WEBRTC_FRAME_URL", "http://127.0.0.1:8081/frame"),
		WebRTCStateURL: env("WEBRTC_STATE_URL", "http://127.0.0.1:8081/state"),

		CameraMaxUploadBytes: int64(envInt("CAMERA_MAX_UPLOAD_BYTES", 1024*1024)),

		SMTPHost: env("SMTP_HOST", "smtp.gmail.com"),
		SMTPPort: envInt("SMTP_PORT", 465),
		SMTPUser: env("SMTP_USER", ""),
		SMTPPass: env("SMTP_PASS", ""),
		SMTPFrom: env("SMTP_FROM", ""),

		CardFile: env("CARD_FILE", "./data/cards.json"),
	}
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

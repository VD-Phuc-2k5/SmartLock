package main

import (
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/url"
	"os"
	"strconv"
	"time"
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

	DatabaseURL string

	ClientOrigin string // origin của web Next.js, được phép gửi cookie (CORS)
	CookieSecure bool   // true khi chạy sau HTTPS

	SessionTTL   time.Duration
	ElevationTTL time.Duration // thời gian hiệu lực sau bước mật khẩu master + OTP

	// DEVICE_ID: mạch mặc định cho đăng ký thẻ khi chưa thấy mạch nào gửi MQTT
	// (khớp CONFIG_SMARTLOCK_DEVICE_ID của firmware).
	DeviceID string

	// Múi giờ IANA cho thống kê theo ngày/giờ.
	TimeZone string

	MasterPassword string // mật khẩu master cho bước xác thực quản trị trên web

	// Admin đầu tiên, chỉ tạo khi DB chưa có admin nào.
	AdminName     string
	AdminEmail    string
	AdminPassword string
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

		DatabaseURL: databaseURL(),

		ClientOrigin: env("CLIENT_ORIGIN", "http://localhost:3000"),
		CookieSecure: env("COOKIE_SECURE", "false") == "true",

		SessionTTL:   time.Duration(envInt("SESSION_TTL_HOURS", 24*7)) * time.Hour,
		ElevationTTL: time.Duration(envInt("ELEVATION_TTL_MINUTES", 10)) * time.Minute,

		DeviceID: env("DEVICE_ID", ""),

		TimeZone: env("TIME_ZONE", "Asia/Ho_Chi_Minh"),

		MasterPassword: env("MASTER_PASSWORD", ""),

		AdminName:     env("ADMIN_NAME", "Quản trị viên"),
		AdminEmail:    env("ADMIN_EMAIL", ""),
		AdminPassword: env("ADMIN_PASSWORD", ""),
	}
}

// databaseURL: DATABASE_URL, hoặc ghép từ POSTGRES_* (giống server/).
func databaseURL() string {
	if v := env("DATABASE_URL", ""); v != "" {
		return v
	}
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(env("POSTGRES_USER", "smartlock"), env("POSTGRES_PASSWORD", "smartlock")),
		Host:     net.JoinHostPort(env("POSTGRES_HOST", "localhost"), env("POSTGRES_PORT", "5432")),
		Path:     "/" + env("POSTGRES_DB", "smartlock"),
		RawQuery: "sslmode=" + env("POSTGRES_SSLMODE", "disable"),
	}
	return u.String()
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

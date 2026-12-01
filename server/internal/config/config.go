package config

import (
	"net"
	"net/url"
	"os"
	"strconv"
)

type Config struct {
	WebRTCFrameURL, WebRTCStateURL, CaptureDirectory                      string
	Port, ClientOrigin, MQTTURL, MQTTClientID, CardFile                   string
	DatabaseURL, S3Endpoint, S3AccessKey, S3SecretKey, S3Bucket, S3Region string
	CameraMaxUploadBytes                                                  int64
	SMTPHost, SMTPUser, SMTPPass, SMTPFrom, EmailSubject                  string
	SMTPPort                                                              int
	SMTPSecure                                                            bool
}

func Load() Config {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		dbURL := url.URL{
			Scheme: "postgres",
			User:   url.UserPassword(env("POSTGRES_USER", "smartlock"), env("POSTGRES_PASSWORD", "smartlock")),
			Host:   net.JoinHostPort(env("POSTGRES_HOST", "localhost"), env("POSTGRES_PORT", "5432")),
			Path:   "/" + env("POSTGRES_DB", "smartlock"),
		}
		query := url.Values{}
		query.Set("sslmode", "disable")
		dbURL.RawQuery = query.Encode()
		databaseURL = dbURL.String()
	}
	return Config{
		WebRTCFrameURL:       env("WEBRTC_FRAME_URL", "http://127.0.0.1:8081/frame"),
		WebRTCStateURL:       env("WEBRTC_STATE_URL", "http://127.0.0.1:8081/state"),
		CaptureDirectory:     env("CAMERA_CAPTURE_DIR", "./data/captures"),
		Port:                 env("HTTP_PORT", "3001"),
		ClientOrigin:         env("CLIENT_ORIGIN", "http://localhost:3000"),
		MQTTURL:              env("MQTT_BROKER_URL", "tcp://localhost:1883"),
		MQTTClientID:         env("MQTT_CLIENT_ID", "smartlock-admin-server"),
		CardFile:             env("CARD_FILE", "./data/cards.json"),
		DatabaseURL:          databaseURL,
		S3Endpoint:           env("S3_ENDPOINT", "localhost:9000"),
		S3AccessKey:          env("S3_ACCESS_KEY", ""),
		S3SecretKey:          env("S3_SECRET_KEY", ""),
		S3Bucket:             env("S3_BUCKET", "smartlock-faces"),
		S3Region:             env("S3_REGION", "us-east-1"),
		CameraMaxUploadBytes: int64(envInt("CAMERA_MAX_UPLOAD_BYTES", 1024*1024)),
		SMTPHost:             env("SMTP_HOST", "smtp.gmail.com"),
		SMTPPort:             envInt("SMTP_PORT", 465),
		SMTPSecure:           env("SMTP_SECURE", "true") == "true",
		SMTPUser:             os.Getenv("SMTP_USER"), SMTPPass: os.Getenv("SMTP_PASS"),
		SMTPFrom: env("SMTP_FROM", os.Getenv("EMAIL_FROM")), EmailSubject: env("EMAIL_SUBJECT", "Your Smart Lock OTP"),
	}
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
func envInt(key string, fallback int) int {
	value, err := strconv.Atoi(os.Getenv(key))
	if err != nil {
		return fallback
	}
	return value
}

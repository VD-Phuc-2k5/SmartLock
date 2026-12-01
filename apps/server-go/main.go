// SmartLock server viết bằng Go — bản port của apps/server (Node/TS).
//
// Chạy:  go run .
// Cấu hình lấy từ biến môi trường hoặc file .env, xem config.go và .env.example.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	if err := loadDotEnv(".env"); err != nil {
		log.Fatalf("[CONFIG] load .env: %v", err)
	}
	cfg := loadConfig()
	if cfg.MQTTProtocolVersion != 3 && cfg.MQTTProtocolVersion != 4 {
		log.Fatalf("[CONFIG] MQTT_PROTOCOL_VERSION=%d not supported (use 3 or 4)", cfg.MQTTProtocolVersion)
	}

	app := newApp(cfg, nil, newSMTPMailer(cfg))

	// 1. Kết nối MQTT (broker Mosquitto trên VPS).
	mq := newMQTT(cfg, app.handleMQTTMessage)
	app.pub = mqttPublisher{mq}
	app.mqttOpen = mq.IsConnectionOpen

	// 2. Chạy HTTP server (API + WebSocket /api/camera/stream).
	srv := &http.Server{
		Addr:              "0.0.0.0:" + cfg.HTTPPort,
		Handler:           app,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute, // keep-alive rảnh quá lâu thì đóng
	}
	errc := make(chan error, 1)
	go func() {
		log.Printf("HTTP server listening on port %s", cfg.HTTPPort)
		errc <- srv.ListenAndServe()
	}()

	// 3. Ctrl+C / SIGTERM: tắt êm.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			mq.Disconnect(250)
			log.Fatalf("[HTTP] %v", err)
		}
	case <-ctx.Done():
	}

	log.Printf("shutting down...")
	app.camera.CloseAll()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx) // SSE còn mở thì hết timeout mới thoát
	mq.Disconnect(250)
}

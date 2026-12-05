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

	"smartlock/server-go/internal/store"
)

func main() {
	if err := loadDotEnv(".env"); err != nil {
		log.Fatalf("[CONFIG] load .env: %v", err)
	}
	cfg := loadConfig()
	if _, err := time.LoadLocation(cfg.TimeZone); err != nil {
		log.Fatalf("[CONFIG] TIME_ZONE=%q: %v", cfg.TimeZone, err)
	}
	if cfg.MQTTProtocolVersion != 3 && cfg.MQTTProtocolVersion != 4 {
		log.Fatalf("[CONFIG] MQTT_PROTOCOL_VERSION=%d not supported (use 3 or 4)", cfg.MQTTProtocolVersion)
	}

	// 0. PostgreSQL: kết nối và chạy migration.
	dbCtx, dbCancel := context.WithTimeout(context.Background(), 30*time.Second)
	db, err := store.Open(dbCtx, cfg.DatabaseURL)
	if err != nil {
		dbCancel()
		log.Fatalf("[DB] %v", err)
	}
	if err := ensureAdmin(dbCtx, db, cfg); err != nil {
		dbCancel()
		db.Close()
		log.Fatalf("[DB] create first admin: %v", err)
	}
	if err := importCardFile(dbCtx, db, cfg.CardFile); err != nil {
		dbCancel()
		db.Close()
		log.Fatalf("[DB] import %s: %v", cfg.CardFile, err)
	}
	dbCancel()
	defer db.Close()

	app := newApp(cfg, db, nil, newSMTPMailer(cfg))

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
	go purgeSessions(ctx, db)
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

// ensureAdmin tạo admin đầu tiên từ ADMIN_EMAIL/ADMIN_PASSWORD nếu DB chưa có admin.
func ensureAdmin(ctx context.Context, db *store.Store, cfg Config) error {
	if cfg.AdminEmail == "" || cfg.AdminPassword == "" {
		log.Printf("[AUTH] ADMIN_EMAIL/ADMIN_PASSWORD not set: skip creating the first admin")
		return nil
	}
	hash, err := hashPassword(cfg.AdminPassword)
	if err != nil {
		return err
	}
	created, err := db.EnsureAdmin(ctx, cfg.AdminName, cfg.AdminEmail, hash)
	if err != nil {
		return err
	}
	if created {
		log.Printf("[AUTH] first admin ready: %s", cfg.AdminEmail)
	}
	return nil
}

// purgeSessions xoá session hết hạn mỗi giờ.
func purgeSessions(ctx context.Context, db *store.Store) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			c, cancel := context.WithTimeout(ctx, 10*time.Second)
			if err := db.PurgeExpiredSessions(c); err != nil {
				log.Printf("[AUTH] purge sessions: %v", err)
			}
			cancel()
		}
	}
}

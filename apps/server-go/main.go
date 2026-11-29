// SmartLock server viết bằng Go (bản khung).
//
// Chạy:  go run .
// Mọi cấu hình lấy từ biến môi trường, xem config.go.
package main

import (
	"log"
	"net/http"
)

func main() {
	cfg := loadConfig()

	// 1. Kết nối MQTT (broker Mosquitto trên VPS, MQTT 3.1).
	mq := newMQTT(cfg)
	defer mq.Disconnect(250)

	// 2. Đăng ký các route HTTP.
	app := &App{cfg: cfg, mqtt: mq}
	mux := http.NewServeMux()
	app.routes(mux)

	// 3. Chạy HTTP server.
	addr := ":" + cfg.HTTPPort
	log.Printf("[HTTP] đang lắng nghe tại %s", addr)
	log.Fatal(http.ListenAndServe(addr, withCORS(mux)))
}

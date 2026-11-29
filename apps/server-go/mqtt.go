package main

import (
	"log"
	"strings"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

// Topic giống apps/server/src/topics.ts. "+" là deviceId.
const (
	topicOTPRequest = "smartlock/device/+/otp/request"
	topicCardEnroll = "smartlock/device/+/card/enroll"
	topicCardVerify = "smartlock/device/+/card/verify"
)

func topicOTP(deviceID string) string { return "smartlock/device/" + deviceID + "/otp" }
func topicCardEnrollResult(deviceID string) string {
	return "smartlock/device/" + deviceID + "/card/enroll/result"
}
func topicCardVerifyResult(deviceID string) string {
	return "smartlock/device/" + deviceID + "/card/verify/result"
}

// deviceIDFromTopic: "smartlock/device/abc/otp/request" -> "abc"
func deviceIDFromTopic(topic string) string {
	parts := strings.Split(topic, "/")
	if len(parts) < 3 {
		return ""
	}
	return parts[2]
}

// newMQTT kết nối tới broker. Mosquitto 0.15 trên VPS chỉ hiểu MQTT 3.1,
// nên bắt buộc ProtocolVersion = 3 (paho tự dùng tên giao thức "MQIsdp").
func newMQTT(cfg Config) mqtt.Client {
	opts := mqtt.NewClientOptions().
		AddBroker(cfg.MQTTBrokerURL).
		SetClientID(cfg.MQTTClientID). // MQTT 3.1: tối đa 23 ký tự
		SetUsername(cfg.MQTTUsername).
		SetPassword(cfg.MQTTPassword).
		SetProtocolVersion(3).
		SetAutoReconnect(true).
		SetConnectRetry(true).
		SetConnectRetryInterval(5 * time.Second)

	// Mỗi lần (re)connect thì subscribe lại.
	opts.SetOnConnectHandler(func(c mqtt.Client) {
		log.Printf("[MQTT] đã kết nối %s", cfg.MQTTBrokerURL)
		for _, t := range []string{topicOTPRequest, topicCardEnroll, topicCardVerify} {
			c.Subscribe(t, 1, handleMQTTMessage)
		}
	})
	opts.SetConnectionLostHandler(func(_ mqtt.Client, err error) {
		log.Printf("[MQTT] mất kết nối: %v", err)
	})

	c := mqtt.NewClient(opts)
	c.Connect() // không chờ: nếu broker chưa lên thì tự thử lại, HTTP vẫn chạy
	return c
}

// handleMQTTMessage xử lý tin nhắn từ board.
func handleMQTTMessage(c mqtt.Client, msg mqtt.Message) {
	topic := msg.Topic()
	payload := string(msg.Payload())
	deviceID := deviceIDFromTopic(topic)
	log.Printf("[MQTT] %s: %s", topic, payload)

	switch {
	case strings.HasSuffix(topic, "/otp/request"):
		// TODO: tạo OTP, lưu lại, publish lên topicOTP(deviceID) và gửi email.
		_ = topicOTP(deviceID)

	case strings.HasSuffix(topic, "/card/enroll"):
		// TODO: thêm thẻ có uid = payload vào CardFile, trả "ok" hoặc lỗi.
		c.Publish(topicCardEnrollResult(deviceID), 1, false, "todo")

	case strings.HasSuffix(topic, "/card/verify"):
		// TODO: kiểm tra uid = payload có trong danh sách thẻ không.
		//       Nếu hợp lệ thì gửi OTP tới email của thẻ.
		c.Publish(topicCardVerifyResult(deviceID), 1, false, "invalid")
	}
}

package main

import (
	"context"
	"log"
	"strings"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"

	"smartlock/server-go/internal/store"
)

// Topic giống apps/server/src/topics.ts. "+" là deviceId.
const (
	topicOTPRequest = "smartlock/device/+/otp/request"
	topicCardEnroll = "smartlock/device/+/card/enroll"
	topicCardVerify = "smartlock/device/+/card/verify"
	// Mạch báo trạng thái chế độ đăng ký thẻ: ready | cancelled | timeout | busy.
	topicCardEnrollState = "smartlock/device/+/card/enroll/state"
	topicAccessLog       = "smartlock/device/+/access/log"
	topicFaceStatus      = "smartlock/device/+/face/status"
	topicCardSyncRequest = "smartlock/device/+/card/sync/request"
	topicDeviceStatus    = "smartlock/device/+/status"
)

func topicFaceEnrollStart(deviceID string) string {
	return "smartlock/device/" + deviceID + "/face/enroll/start"
}
func topicFaceCancel(deviceID string) string { return "smartlock/device/" + deviceID + "/face/cancel" }
func topicFaceCapture(deviceID string) string {
	return "smartlock/device/" + deviceID + "/face/capture"
}
func topicCameraStart(deviceID string) string {
	return "smartlock/device/" + deviceID + "/camera/start"
}
func topicCameraStop(deviceID string) string { return "smartlock/device/" + deviceID + "/camera/stop" }
func topicCameraCapture(deviceID string) string {
	return "smartlock/device/" + deviceID + "/camera/capture"
}

func topicOTP(deviceID string) string { return "smartlock/device/" + deviceID + "/otp" }
func topicCardEnrollResult(deviceID string) string {
	return "smartlock/device/" + deviceID + "/card/enroll/result"
}
func topicCardEnrollStart(deviceID string) string {
	return "smartlock/device/" + deviceID + "/card/enroll/start"
}
func topicCardEnrollCancel(deviceID string) string {
	return "smartlock/device/" + deviceID + "/card/enroll/cancel"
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

// Publisher: phần MQTT mà App cần (để test có thể thay bằng bản giả).
type Publisher interface {
	Publish(topic, payload string)
}

// mqttPublisher publish QoS 0, không retain (giống mặc định của mqtt.js).
type mqttPublisher struct{ c mqtt.Client }

func (p mqttPublisher) Publish(topic, payload string) {
	t := p.c.Publish(topic, 0, false, payload)
	go func() {
		if t.Wait() && t.Error() != nil {
			log.Printf("[MQTT] publish %s failed: %v", topic, t.Error())
		}
	}()
}

// newMQTT kết nối tới broker. Mosquitto trên VPS chỉ hiểu MQTT 3.1, khi đó đặt
// MQTT_PROTOCOL_VERSION=3 (paho tự dùng tên giao thức "MQIsdp").
func newMQTT(cfg Config, handle func(topic, payload string)) mqtt.Client {
	opts := mqtt.NewClientOptions().
		AddBroker(cfg.MQTTBrokerURL).
		SetClientID(cfg.MQTTClientID). // MQTT 3.1: tối đa 23 ký tự
		SetUsername(cfg.MQTTUsername).
		SetPassword(cfg.MQTTPassword).
		SetProtocolVersion(cfg.MQTTProtocolVersion).
		SetAutoReconnect(true).
		SetConnectRetry(true).
		SetConnectRetryInterval(5 * time.Second).
		// Mặc định paho giãn dần tới 10 phút giữa các lần reconnect; mqtt.js thử lại
		// mỗi 1s. Giới hạn 5s để mất mạng xong là khoá có server lại ngay.
		SetMaxReconnectInterval(5 * time.Second).
		// Mỗi message chạy trong goroutine riêng: gửi email chậm không chặn message khác.
		SetOrderMatters(false)

	onMessage := func(_ mqtt.Client, msg mqtt.Message) {
		handle(msg.Topic(), string(msg.Payload()))
	}

	// Mỗi lần (re)connect thì subscribe lại.
	opts.SetOnConnectHandler(func(c mqtt.Client) {
		log.Printf("[MQTT] connected %s", cfg.MQTTBrokerURL)
		for _, topic := range []string{
			topicOTPRequest, topicCardEnroll, topicCardVerify, topicCardEnrollState,
			topicAccessLog, topicFaceStatus, topicDeviceStatus, topicCardSyncRequest,
		} {
			t := c.Subscribe(topic, 1, onMessage)
			go func(topic string) {
				if t.Wait() && t.Error() != nil {
					log.Printf("[MQTT] subscribe %s failed: %v", topic, t.Error())
				}
			}(topic)
		}
	})
	opts.SetConnectionLostHandler(func(_ mqtt.Client, err error) {
		log.Printf("[MQTT] connection lost: %v", err)
	})
	opts.SetReconnectingHandler(func(mqtt.Client, *mqtt.ClientOptions) {
		log.Printf("[MQTT] reconnecting...")
	})

	c := mqtt.NewClient(opts)
	c.Connect() // không chờ: broker chưa lên thì tự thử lại, HTTP vẫn chạy
	return c
}

// handleMQTTMessage xử lý tin nhắn từ board.
func (a *App) handleMQTTMessage(topic, message string) {
	deviceID := deviceIDFromTopic(topic)
	if deviceID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var err error
	switch {
	case topic == "smartlock/device/"+deviceID+"/status":
		// status (online/offline, retained): không tính là "vừa thấy" khi broker gửi LWT.
		a.mqttDeviceStatus(deviceID, message)
		return
	case strings.HasSuffix(topic, "/card/sync/request"):
		err = a.syncDeviceCards(ctx, deviceID)
	case strings.HasSuffix(topic, "/access/log"):
		err = a.mqttAccessLog(ctx, deviceID, message)
	case strings.HasSuffix(topic, "/face/status"):
		err = a.mqttFaceStatus(ctx, deviceID, message)
	case strings.HasSuffix(topic, "/card/enroll/state"):
		a.mqttEnrollState(deviceID, strings.TrimSpace(message))
	case strings.HasSuffix(topic, "/otp/request"):
		err = a.mqttOTPRequest(deviceID)
	case strings.HasSuffix(topic, "/card/enroll"):
		err = a.mqttCardEnroll(ctx, deviceID, strings.TrimSpace(message))
	case strings.HasSuffix(topic, "/card/verify"):
		err = a.mqttCardVerify(ctx, deviceID, strings.TrimSpace(message))
	}
	a.devices.seen(deviceID, time.Now())
	if err != nil {
		log.Printf("[MQTT] handler error: %v", err)
	}
}

// otp/request: tạo OTP, gửi về board (MQTT) và email SMTP_USER.
func (a *App) mqttOTPRequest(deviceID string) error {
	rec, err := a.otp.Issue(deviceID, a.cfg.EmailTo)
	if err != nil {
		return err
	}
	if err := a.notify(rec); err != nil {
		return err
	}
	log.Printf("[OTP] requested by %s, sent to %s", deviceID, a.cfg.EmailTo)
	return nil
}

// card/enroll: payload là UID. Thẻ mới lưu ở trạng thái pending (chờ admin gắn người dùng)
// và trả "ok"; thẻ đã có trả "duplicate".
func (a *App) mqttCardEnroll(ctx context.Context, deviceID, uid string) error {
	if uid == "" {
		return nil
	}
	added, err := a.db.EnrollCard(ctx, uid, deviceID)
	if err != nil {
		return err
	}
	result := "duplicate"
	if added {
		result = "ok"
	}
	a.pub.Publish(topicCardEnrollResult(deviceID), result)
	log.Printf("[CARD] enroll %s uid=%s -> %s", deviceID, uid, result)

	card, err := a.db.GetCard(ctx, uid)
	if err != nil {
		// Thẻ đã lưu: vẫn báo web (bằng dữ liệu đang có) và cập nhật danh sách thẻ.
		log.Printf("[CARD] read %s after enroll: %v", uid, err)
		card = store.Card{UID: uid, Status: store.CardPending, DeviceID: deviceID}
	}
	a.events.Publish(Event{Type: eventCardScanned, AdminOnly: true, Data: struct {
		Card  any  `json:"card"`
		Added bool `json:"added"`
	}{card, added}})
	a.setEnroll(enrollStatus{State: enrollScanned, DeviceID: deviceID, UID: uid})
	a.publishCards(ctx) // thẻ pending quét lại cũng đổi thời điểm quét
	return nil
}

// card/verify: "valid" khi thẻ active và gắn với user đang hoạt động; khi đó gửi OTP
// tới email của user.
func (a *App) mqttCardVerify(ctx context.Context, deviceID, uid string) error {
	user, valid, err := a.db.CardAccess(ctx, uid)
	if err != nil {
		a.pub.Publish(topicCardVerifyResult(deviceID), "invalid")
		return err
	}
	result := "invalid"
	if valid {
		result = "valid"
	}
	a.pub.Publish(topicCardVerifyResult(deviceID), result)
	log.Printf("[CARD] verify %s uid=%s -> %s", deviceID, uid, result)

	if !valid || user.Email == "" {
		return nil
	}
	rec, err := a.otp.Issue(deviceID, user.Email)
	if err != nil {
		return err
	}
	if err := a.notify(rec); err != nil {
		return err
	}
	log.Printf("[OTP] access OTP sent to %s for device=%s", user.Email, deviceID)
	return nil
}

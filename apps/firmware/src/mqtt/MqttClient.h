#pragma once

#include <Arduino.h>

#include "freertos/FreeRTOS.h"
#include "freertos/queue.h"

#include "mqtt_client.h"

#include "IMqttClient.h"
#include "../config/AppConfig.h"
#include "../config/ConfigManager.h"

// MQTT over Wi-Fi with ESP-IDF esp-mqtt.
//
// The broker (Mosquitto on the VPS) only speaks MQTT 3.1 ("MQIsdp"), so the
// client uses protocol 3.1 and a client id of at most 23 characters.
// esp-mqtt runs in its own task; received messages are copied into a queue
// and the handlers run in loop() (same thread as the lock controller).
class MqttClient : public IMqttClient
{
private:
    struct Subscription
    {
        const char *topic;
        MqttMessageHandler handler;
    };

    struct Incoming
    {
        char topic[96];
        char payload[160];
        uint16_t length;
    };

    ConfigManager &configManager;

    Subscription subscriptions[
        AppConfig::Mqtt::MAX_SUBSCRIPTIONS
    ];

    uint8_t subscriptionCount = 0;

    esp_mqtt_client_handle_t client = nullptr;
    QueueHandle_t incoming = nullptr;
    bool started = false;
    volatile bool connected = false;

    String clientId;

    static void onEvent(
        void *handlerArgs,
        esp_event_base_t base,
        int32_t eventId,
        void *eventData);

    void handleEvent(esp_mqtt_event_handle_t event);

    void onMessage(
        const char *topic,
        const char *payload,
        unsigned int length);

public:
    explicit MqttClient(ConfigManager &manager);

    void begin() override;

    void loop() override;

    bool subscribe(
        const char *topic,
        MqttMessageHandler handler) override;

    bool publish(
        const char *topic,
        const char *message) override;

    bool isConnected() const override { return connected; }
};

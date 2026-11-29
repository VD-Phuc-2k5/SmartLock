#include "MqttClient.h"

#include <WiFi.h>
#include <algorithm>
#include <cstring>

namespace
{
    // MQTT 3.1 limits the client id to 23 characters.
    constexpr size_t MAX_CLIENT_ID = 23;
    constexpr int QOS = 1;
}

MqttClient::MqttClient(
    ConfigManager &manager)
    : configManager(manager)
{
}

void MqttClient::begin()
{
    const NetworkConfig &cfg =
        configManager.get();

    if (!cfg.isValid())
    {
        Serial.println(
            "[MQTT] No network config: MQTT disabled (use the setup page)");

        return;
    }

    incoming =
        xQueueCreate(8, sizeof(Incoming));

    clientId =
        String("smartlock-") + CONFIG_SMARTLOCK_DEVICE_ID;

    if (clientId.length() > MAX_CLIENT_ID)
    {
        clientId =
            clientId.substring(0, MAX_CLIENT_ID);
    }

    esp_mqtt_client_config_t mqttCfg = {};

    mqttCfg.broker.address.hostname = cfg.mqttHost.c_str();
    mqttCfg.broker.address.port = cfg.mqttPort;
    mqttCfg.broker.address.transport = MQTT_TRANSPORT_OVER_TCP;

    mqttCfg.session.protocol_ver = MQTT_PROTOCOL_V_3_1;
    mqttCfg.session.keepalive = 30;

    mqttCfg.credentials.client_id = clientId.c_str();

    if (cfg.mqttUser.length() > 0)
    {
        mqttCfg.credentials.username = cfg.mqttUser.c_str();
        mqttCfg.credentials.authentication.password = cfg.mqttPassword.c_str();
    }

    mqttCfg.network.reconnect_timeout_ms = 5000;
    mqttCfg.network.timeout_ms = 5000;

    // esp-mqtt copies the strings, so the config can go out of scope.
    client = esp_mqtt_client_init(&mqttCfg);

    if (client == nullptr)
    {
        Serial.println("[MQTT] esp_mqtt_client_init FAILED");
        return;
    }

    esp_mqtt_client_register_event(
        client,
        static_cast<esp_mqtt_event_id_t>(ESP_EVENT_ANY_ID),
        &MqttClient::onEvent,
        this);

    Serial.printf(
        "[MQTT] Broker %s:%u, MQTT 3.1, client id %s, user %s\n",
        cfg.mqttHost.c_str(),
        static_cast<unsigned>(cfg.mqttPort),
        clientId.c_str(),
        cfg.mqttUser.length() > 0 ? cfg.mqttUser.c_str() : "(none)");

    Serial.println("[MQTT] Waiting for Wi-Fi before connecting");
}

void MqttClient::loop()
{
    if (client == nullptr)
    {
        return;
    }

    // Start once Wi-Fi is up; esp-mqtt reconnects on its own afterwards.
    if (!started && WiFi.status() == WL_CONNECTED)
    {
        started = esp_mqtt_client_start(client) == ESP_OK;

        Serial.println(
            started
                ? "[MQTT] Connecting..."
                : "[MQTT] esp_mqtt_client_start FAILED");
    }

    Incoming msg;

    while (xQueueReceive(incoming, &msg, 0) == pdTRUE)
    {
        onMessage(msg.topic, msg.payload, msg.length);
    }
}

void MqttClient::onEvent(
    void *handlerArgs,
    esp_event_base_t,
    int32_t,
    void *eventData)
{
    static_cast<MqttClient *>(handlerArgs)->handleEvent(
        static_cast<esp_mqtt_event_handle_t>(eventData));
}

// Runs in the esp-mqtt task.
void MqttClient::handleEvent(
    esp_mqtt_event_handle_t event)
{
    switch (event->event_id)
    {
    case MQTT_EVENT_CONNECTED:
        connected = true;
        Serial.println("[MQTT] Connected");

        for (uint8_t i = 0; i < subscriptionCount; i++)
        {
            esp_mqtt_client_subscribe(
                client,
                subscriptions[i].topic,
                QOS);
        }
        break;

    case MQTT_EVENT_DISCONNECTED:
        if (connected)
        {
            Serial.println("[MQTT] Disconnected, retrying...");
        }
        connected = false;
        break;

    case MQTT_EVENT_DATA:
    {
        // Our payloads are small; skip anything split over several events.
        if (event->current_data_offset != 0)
        {
            break;
        }

        Incoming msg = {};

        const int topicLen =
            std::min(event->topic_len, static_cast<int>(sizeof(msg.topic) - 1));

        const int dataLen =
            std::min(event->data_len, static_cast<int>(sizeof(msg.payload) - 1));

        memcpy(msg.topic, event->topic, topicLen);
        memcpy(msg.payload, event->data, dataLen);
        msg.length = static_cast<uint16_t>(dataLen);

        if (xQueueSend(incoming, &msg, 0) != pdTRUE)
        {
            Serial.println("[MQTT] Incoming queue full, message dropped");
        }
        break;
    }

    case MQTT_EVENT_ERROR:
        if (event->error_handle == nullptr)
        {
            break;
        }

        if (event->error_handle->error_type == MQTT_ERROR_TYPE_CONNECTION_REFUSED)
        {
            const int code = event->error_handle->connect_return_code;

            Serial.printf(
                "[MQTT] Broker refused connection, code=%d (%s)\n",
                code,
                code == MQTT_CONNECTION_REFUSE_PROTOCOL       ? "wrong protocol version"
                : code == MQTT_CONNECTION_REFUSE_ID_REJECTED  ? "client id rejected"
                : code == MQTT_CONNECTION_REFUSE_BAD_USERNAME ? "bad username/password"
                : code == MQTT_CONNECTION_REFUSE_NOT_AUTHORIZED ? "not authorized (check user/ACL)"
                                                                : "other");
        }
        else if (event->error_handle->error_type == MQTT_ERROR_TYPE_TCP_TRANSPORT)
        {
            Serial.printf(
                "[MQTT] TCP error (host/port wrong or broker down?), errno=%d\n",
                event->error_handle->esp_transport_sock_errno);
        }
        break;

    default:
        break;
    }
}

bool MqttClient::subscribe(
    const char *topic,
    MqttMessageHandler handler)
{
    if (
        subscriptionCount >=
        AppConfig::Mqtt::MAX_SUBSCRIPTIONS)
    {
        Serial.println(
            "[MQTT] Subscription limit reached");

        return false;
    }

    // Call before begin(): the list is sent to the broker on every connect.
    subscriptions[subscriptionCount] = {
        topic,
        handler
    };

    subscriptionCount++;

    Serial.print("[MQTT] Subscribed: ");
    Serial.println(topic);

    return true;
}

bool MqttClient::publish(
    const char *topic,
    const char *message)
{
    if (client == nullptr || !connected)
    {
        Serial.printf(
            "[MQTT] Not connected, cannot publish %s\n",
            topic);

        return false;
    }

    // enqueue does not block loop(); the esp-mqtt task sends it.
    const int id =
        esp_mqtt_client_enqueue(
            client,
            topic,
            message,
            0,
            QOS,
            0,
            true);

    if (id < 0)
    {
        Serial.printf(
            "[MQTT] Publish FAILED: %s\n",
            topic);

        return false;
    }

    return true;
}

void MqttClient::onMessage(
    const char *topic,
    const char *payload,
    unsigned int length)
{
    for (
        uint8_t i = 0;
        i < subscriptionCount;
        i++)
    {
        if (
            std::strcmp(
                topic,
                subscriptions[i].topic) == 0)
        {
            subscriptions[i].handler(
                payload,
                length);

            return;
        }
    }

    Serial.print("[MQTT] No handler for topic: ");
    Serial.println(topic);
}

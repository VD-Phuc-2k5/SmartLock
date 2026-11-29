#pragma once

#include <Arduino.h>
#include <cstdint>
#include "AppConfig.h"

struct NetworkConfig
{
    String ssid;
    String password;
    String mqttHost;

    // Mosquitto login (allow_anonymous false). Empty = no login.
    String mqttUser;
    String mqttPassword;

    // Optional: base URL of the Node server for camera frames,
    // e.g. http://192.168.1.10:3000. Empty = no camera upload.
    String serverUrl;

    uint16_t mqttPort =
        AppConfig::Mqtt::PORT;

    bool isValid() const
    {
        return ssid.length() > 0 &&
               mqttHost.length() > 0 &&
               mqttPort > 0;
    }
};
#pragma once

#include <Arduino.h>

#include "../mqtt/IMqttClient.h"

// Sends every access decision to the server (topic access/log) for the access
// history page. While MQTT is down the entries wait in a small RAM ring (lost
// on reboot) and go out with their age once the broker is back, so the server
// can store the time they really happened.
class AccessLogger
{
  public:
    explicit AccessLogger(IMqttClient &mqtt) : mqtt(mqtt)
    {
    }

    // method: card | face | otp | offline. reason must be a string literal
    // (only the pointer is kept until the entry is sent).
    void record(const String &uid, const char *method, bool granted, const char *reason);

    // Sends what is waiting; call from loop().
    void flush();

  private:
    struct Entry
    {
        char uid[32];
        const char *method;
        const char *reason;
        bool granted;
        uint32_t at; // millis()
    };

    static constexpr uint8_t CAPACITY = 16;

    IMqttClient &mqtt;
    Entry entries[CAPACITY] = {};
    uint8_t head = 0; // oldest entry
    uint8_t count = 0;
};

#pragma once
#include <Arduino.h>
#include <Preferences.h>
#include "../mqtt/IMqttClient.h"

// Durable outbox. Entries leave flash only after an application ACK from the
// server, never just because esp-mqtt accepted a publish into its RAM outbox.
class AccessLogger
{
  public:
    explicit AccessLogger(IMqttClient &mqtt) : mqtt(mqtt)
    {
    }
    void begin();
    bool record(const String &uid, const char *method, bool granted, const char *reason);
    bool enqueue(const char *json, bool face = false);
    void acknowledge(const char *id);
    void flush();

  private:
    struct Entry
    {
        uint64_t sequence;
        char id[33];
        char json[240];
        int64_t epoch;
        uint64_t uptime;
        bool face;
    };
    static constexpr unsigned CAPACITY = 128;
    IMqttClient &mqtt;
    Preferences prefs;
    Entry entries[CAPACITY] = {};
    bool loaded[CAPACITY] = {};
    bool ready = false;
    uint64_t next = 1;
    uint32_t lastSend = 0;
    bool sent = false;
    int oldest() const;
    static void keyFor(unsigned slot, char *key);
};

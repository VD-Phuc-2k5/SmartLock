#include "AccessLogger.h"

#include <cstdio>

#include "../config/AppConfig.h"

namespace
{
// Card UIDs are hex with ':' separators; drop anything else so the JSON stays valid.
void copyUid(char *dst, size_t size, const String &uid)
{
    size_t n = 0;
    for (size_t i = 0; i < uid.length() && n + 1 < size; i++)
    {
        const char c = uid[i];
        if (isxdigit(static_cast<unsigned char>(c)) || c == ':')
        {
            dst[n++] = c;
        }
    }
    dst[n] = '\0';
}

// Reasons are fixed LCD texts; keep them JSON-safe anyway.
void copySafe(char *dst, size_t size, const char *src)
{
    size_t n = 0;
    for (; src != nullptr && *src != '\0' && n + 1 < size; src++)
    {
        if (*src != '"' && *src != '\\' && static_cast<unsigned char>(*src) >= 0x20)
        {
            dst[n++] = *src;
        }
    }
    dst[n] = '\0';
}
} // namespace

void AccessLogger::record(const String &uid, const char *method, bool granted, const char *reason)
{
    if (count == CAPACITY)
    {
        // Full: drop the oldest entry.
        head = (head + 1) % CAPACITY;
        count--;
    }
    Entry &e = entries[(head + count) % CAPACITY];
    copyUid(e.uid, sizeof(e.uid), uid);
    e.method = method;
    e.reason = reason;
    e.granted = granted;
    e.at = millis();
    count++;

    Serial.printf("[ACCESS] card=%s %s via %s (%s)\n", e.uid, granted ? "granted" : "denied", method,
                  reason != nullptr ? reason : "");
    flush();
}

void AccessLogger::flush()
{
    while (count > 0 && mqtt.isConnected())
    {
        const Entry &e = entries[head];
        char reason[48];
        copySafe(reason, sizeof(reason), e.reason);
        char json[200];
        snprintf(json, sizeof(json),
                 "{\"uid\":\"%s\",\"method\":\"%s\",\"result\":\"%s\",\"reason\":\"%s\",\"ageMs\":%lu}", e.uid,
                 e.method, e.granted ? "granted" : "denied", reason, static_cast<unsigned long>(millis() - e.at));
        if (!mqtt.publish(AppConfig::Topics::ACCESS_LOG, json))
        {
            return; // try again on the next loop
        }
        head = (head + 1) % CAPACITY;
        count--;
    }
}

#include "AccessLogger.h"
#include <cJSON.h>
#include <ctime>
#include <algorithm>
#include <cstring>
#include "esp_random.h"
#include "esp_timer.h"
#include "nvs_flash.h"
#include "../config/AppConfig.h"
#include "../rfid/CardCache.h"

void AccessLogger::keyFor(unsigned slot, char *key)
{
    snprintf(key, 12, "q%03u", slot);
}

void AccessLogger::begin()
{
    if (ready)
        return;
    // Never erase a full or damaged partition automatically: it contains audit data.
    if (nvs_flash_init_partition("access_log") != ESP_OK || !prefs.begin("outbox", false, "access_log"))
    {
        Serial.println("[ACCESS] Cannot open persistent outbox");
        return;
    }
    next = prefs.getULong64("next", 1);
    for (unsigned i = 0; i < CAPACITY; ++i)
    {
        char key[12];
        keyFor(i, key);
        if (prefs.getBytesLength(key) != sizeof(Entry))
            continue;
        if (prefs.getBytes(key, &entries[i], sizeof(Entry)) != sizeof(Entry))
            continue;
        entries[i].json[sizeof(entries[i].json) - 1] = '\0';
        entries[i].id[sizeof(entries[i].id) - 1] = '\0';
        loaded[i] = true;
        next = std::max(next, entries[i].sequence + 1);
    }
    ready = true;
}

int AccessLogger::oldest() const
{
    int found = -1;
    for (unsigned i = 0; i < CAPACITY; ++i)
    {
        if (entries[i].sequence && (found < 0 || entries[i].sequence < entries[found].sequence))
            found = i;
    }
    return found;
}

bool AccessLogger::enqueue(const char *json, bool face)
{
    begin();
    if (!ready || strlen(json) >= sizeof(Entry::json))
        return false;
    unsigned slot = 0;
    while (slot < CAPACITY && entries[slot].sequence)
        ++slot;
    if (slot == CAPACITY)
    {
        Serial.println("[ACCESS] Persistent outbox FULL (128), new event cannot be saved");
        return false;
    }
    Entry e = {};
    e.sequence = next++;
    snprintf(e.id, sizeof(e.id), "%08lx%08lx%08lx%08lx", (unsigned long)esp_random(), (unsigned long)esp_random(),
             (unsigned long)esp_random(), (unsigned long)esp_random());
    strlcpy(e.json, json, sizeof(e.json));
    time_t now = time(nullptr);
    e.epoch = now > 1700000000 ? now : 0;
    e.uptime = esp_timer_get_time() / 1000;
    e.face = face;
    char key[12];
    keyFor(slot, key);
    if (prefs.putBytes(key, &e, sizeof(e)) != sizeof(e))
    {
        Serial.println("[ACCESS] Outbox write FAILED");
        return false;
    }
    prefs.putULong64("next", next);
    entries[slot] = e;
    loaded[slot] = false;
    return true;
}

bool AccessLogger::record(const String &uid, const char *method, bool granted, const char *reason)
{
    cJSON *doc = cJSON_CreateObject();
    cJSON_AddStringToObject(doc, "uid", uid.c_str());
    CardCache cards;
    const String owner = cards.userFor(uid);
    if (owner.length() || strcmp(method, "offline") == 0)
    {
        cJSON_AddStringToObject(doc, "userId", owner.c_str());
    }
    cJSON_AddStringToObject(doc, "method", method);
    cJSON_AddStringToObject(doc, "result", granted ? "granted" : "denied");
    cJSON_AddStringToObject(doc, "reason", reason ? reason : "");
    char *json = cJSON_PrintUnformatted(doc);
    bool saved = false;
    if (json)
    {
        saved = enqueue(json);
        cJSON_free(json);
    }
    cJSON_Delete(doc);
    flush();
    return saved;
}

void AccessLogger::acknowledge(const char *id)
{
    const int i = oldest();
    if (i < 0 || strcmp(entries[i].id, id) != 0)
        return;
    char key[12];
    keyFor(i, key);
    if (!prefs.remove(key))
        return;
    entries[i] = {};
    sent = false;
}

void AccessLogger::flush()
{
    if (!ready || !mqtt.isConnected())
        return;
    static bool clockStarted = false;
    if (!clockStarted)
    {
        configTime(0, 0, "pool.ntp.org", "time.google.com");
        clockStarted = true;
    }
    const int i = oldest();
    if (i < 0 || (sent && millis() - lastSend < 5000))
        return;
    const Entry &e = entries[i];
    cJSON *doc = cJSON_Parse(e.json);
    if (!doc)
        return;
    cJSON_AddStringToObject(doc, "eventId", e.id);
    if (e.epoch)
        cJSON_AddNumberToObject(doc, "occurredAt", static_cast<double>(e.epoch));
    // millis/uptime cannot recover elapsed time across loss of power. Explicitly
    // mark these events, rather than presenting a fabricated historical time.
    cJSON_AddBoolToObject(doc, "timeUnknown", loaded[i] && !e.epoch);
    const uint64_t age = loaded[i] ? 0 : esp_timer_get_time() / 1000 - e.uptime;
    cJSON_AddNumberToObject(doc, "ageMs", static_cast<double>(age));
    char *json = cJSON_PrintUnformatted(doc);
    if (json && mqtt.publish(e.face ? AppConfig::Topics::FACE_STATUS : AppConfig::Topics::ACCESS_LOG, json))
    {
        sent = true;
        lastSend = millis();
    }
    if (json)
        cJSON_free(json);
    cJSON_Delete(doc);
}

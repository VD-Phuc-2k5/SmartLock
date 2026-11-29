#include "CardCache.h"

#include <Preferences.h>

namespace
{
    constexpr char NAMESPACE[] = "cards";
}

String CardCache::keyFor(const String &uid)
{
    // FNV-1a 32-bit -> "c" + 8 hex digits.
    uint32_t hash = 2166136261u;

    for (size_t i = 0; i < uid.length(); i++)
    {
        hash ^= static_cast<uint8_t>(uid[i]);
        hash *= 16777619u;
    }

    char key[10];
    snprintf(key, sizeof(key), "c%08lx", static_cast<unsigned long>(hash));
    return String(key);
}

bool CardCache::contains(const String &uid)
{
    Preferences prefs;

    if (uid.length() == 0 || !prefs.begin(NAMESPACE, true))
    {
        return false;
    }

    // The full UID is stored as the value, so a hash collision cannot match.
    const bool found =
        prefs.getString(keyFor(uid).c_str(), "") == uid;

    prefs.end();
    return found;
}

void CardCache::add(const String &uid)
{
    if (uid.length() == 0 || contains(uid))
    {
        return;
    }

    Preferences prefs;

    if (!prefs.begin(NAMESPACE, false))
    {
        Serial.println("[CARDS] Cannot open NVS");
        return;
    }

    prefs.putString(keyFor(uid).c_str(), uid);
    prefs.end();

    Serial.printf("[CARDS] Saved for offline use: %s\n", uid.c_str());
}

void CardCache::remove(const String &uid)
{
    Preferences prefs;

    if (uid.length() == 0 || !prefs.begin(NAMESPACE, false))
    {
        return;
    }

    const String key = keyFor(uid);

    if (prefs.isKey(key.c_str()))
    {
        prefs.remove(key.c_str());
        Serial.printf("[CARDS] Removed from offline list: %s\n", uid.c_str());
    }

    prefs.end();
}

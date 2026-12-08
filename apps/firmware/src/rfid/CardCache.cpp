#include "CardCache.h"
#include <Preferences.h>
#include <cJSON.h>
#include <cstring>

bool CardCache::contains(const String &uid)
{
    return userFor(uid).length() > 0;
}

String CardCache::userFor(const String &uid)
{
    Preferences prefs;
    if (!uid.length() || !prefs.begin("cards", true))
        return "";
    String snapshot = prefs.getString("snapshot2", "");
    prefs.end();
    cJSON *doc = cJSON_Parse(snapshot.c_str());
    cJSON *cards = cJSON_GetObjectItemCaseSensitive(doc, "cards");
    String user;
    cJSON *card;
    cJSON_ArrayForEach(card, cards)
    {
        cJSON *id = cJSON_GetObjectItemCaseSensitive(card, "uid");
        cJSON *owner = cJSON_GetObjectItemCaseSensitive(card, "userId");
        if (cJSON_IsString(id) && uid == id->valuestring && cJSON_IsString(owner))
        {
            user = owner->valuestring;
            break;
        }
    }
    cJSON_Delete(doc);
    return user;
}

bool CardCache::replace(const char *json)
{
    cJSON *doc = cJSON_Parse(json);
    cJSON *cards = cJSON_GetObjectItemCaseSensitive(doc, "cards");
    if (!cJSON_IsArray(cards))
    {
        cJSON_Delete(doc);
        return false;
    }
    cJSON *card;
    cJSON_ArrayForEach(card, cards)
    {
        cJSON *uid = cJSON_GetObjectItemCaseSensitive(card, "uid");
        cJSON *owner = cJSON_GetObjectItemCaseSensitive(card, "userId");
        if (!cJSON_IsString(uid) || !uid->valuestring[0] || strlen(uid->valuestring) > 31 || !cJSON_IsString(owner) ||
            strlen(owner->valuestring) != 36)
        {
            cJSON_Delete(doc);
            return false;
        }
        for (const char *p = uid->valuestring; *p; ++p)
        {
            if (!isxdigit(static_cast<unsigned char>(*p)) && *p != ':')
            {
                cJSON_Delete(doc);
                return false;
            }
        }
    }
    cJSON_Delete(doc);
    Preferences prefs;
    if (!prefs.begin("cards", false))
        return false;
    // Use one key, so power loss cannot leave a partially replaced list.
    bool ok = prefs.getString("snapshot2", "") == json || prefs.putString("snapshot2", json) > 0;
    prefs.end();
    Serial.println(ok ? "[CARDS] Offline snapshot saved" : "[CARDS] Offline snapshot write FAILED");
    return ok;
}

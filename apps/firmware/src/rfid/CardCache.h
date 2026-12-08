#pragma once
#include <Arduino.h>
// Authoritative server grants in NVS, replaced atomically after each sync.
// Faces remain keyed by UID in face_live; pending cards never receive a grant.
class CardCache
{
  public:
    bool contains(const String &uid);
    bool replace(const char *json);
    String userFor(const String &uid);
};

#pragma once

#include <Arduino.h>

// Cards the server accepted, kept in NVS (namespace "cards") so a known card
// can still open the door, together with its face, while the network is down.
//
// Kept in sync whenever the server answers card/verify: "valid" adds the card,
// "invalid" removes it. Enrolling does not add it: a new card first has to be
// assigned to a user on the web. A card deleted on the server while the lock is
// offline is only removed the next time it is scanned online.
class CardCache
{
  public:
    bool contains(const String &uid);
    void add(const String &uid);
    void remove(const String &uid);

  private:
    // NVS keys are at most 15 characters; a 7-byte UID "AA:BB:..." is 20.
    static String keyFor(const String &uid);
};

#include "DoorLock.h"

#include <Arduino.h>

void DoorLock::begin()
{
    Serial.println("[DOOR] No actuator configured (servo removed); state only");
    lock();
}

void DoorLock::lock()
{
    if (unlocked)
    {
        Serial.println("[DOOR] Locked");
    }
    unlocked = false;
}

void DoorLock::unlock()
{
    unlocked = true;
    Serial.println("[DOOR] Unlocked");
}

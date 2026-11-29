#pragma once

#include "IDoorLock.h"

// The servo was removed from the board, so there is no actuator yet: the lock
// state is tracked and logged, and the LEDs/buzzer (AccessIndicator) show it.
// A relay or electric strike can be added here without touching the states.
class DoorLock : public IDoorLock
{
  public:
    void begin() override;

    void lock() override;
    void unlock() override;

    bool isUnlocked() const
    {
        return unlocked;
    }

  private:
    bool unlocked = false;
};

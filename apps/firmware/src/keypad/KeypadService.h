#pragma once

#include <cstdint>

#include "IKeypad.h"

// 4x4 matrix scanner: rows are inputs with pull-ups, one column at a time is
// driven low. Same wiring and key map that were verified with the hardware probe.
class KeypadService : public IKeypad
{
  public:
    void begin() override;
    char readkey() override;

  private:
    char scan() const;

    char stableKey = NO_KEY;
    uint32_t lastPressedAt = 0;
};

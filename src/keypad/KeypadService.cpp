#include "KeypadService.h"

#include <Arduino.h>

#include "../config/AppConfig.h"
#include "../config/PinConfig.h"

namespace
{
    constexpr char KEYS[AppConfig::Keypad::ROWS][AppConfig::Keypad::COLS] = {
        {'A', 'B', 'C', 'D'},
        {'3', '6', '9', '#'},
        {'2', '5', '8', '0'},
        {'1', '4', '7', '*'}};

    constexpr uint8_t ROW_PINS[AppConfig::Keypad::ROWS] = {
        PinConfig::Keypad::R1,
        PinConfig::Keypad::R2,
        PinConfig::Keypad::R3,
        PinConfig::Keypad::R4,
    };

    constexpr uint8_t COL_PINS[AppConfig::Keypad::COLS] = {
        PinConfig::Keypad::C1,
        PinConfig::Keypad::C2,
        PinConfig::Keypad::C3,
        PinConfig::Keypad::C4,
    };
}

void KeypadService::begin()
{
    for (uint8_t pin : ROW_PINS)
    {
        pinMode(pin, INPUT_PULLUP);
    }
    for (uint8_t pin : COL_PINS)
    {
        pinMode(pin, OUTPUT);
        digitalWrite(pin, HIGH);
    }
}

char KeypadService::scan() const
{
    for (uint8_t c = 0; c < AppConfig::Keypad::COLS; ++c)
    {
        digitalWrite(COL_PINS[c], LOW);
        delayMicroseconds(30);
        for (uint8_t r = 0; r < AppConfig::Keypad::ROWS; ++r)
        {
            if (digitalRead(ROW_PINS[r]) == LOW)
            {
                digitalWrite(COL_PINS[c], HIGH);
                return KEYS[r][c];
            }
        }
        digitalWrite(COL_PINS[c], HIGH);
    }
    return NO_KEY;
}

char KeypadService::readkey()
{
    // A press is reported on the first scan that sees it: the loop can be slow
    // (camera frames, face model), and waiting for a second scan dropped short
    // taps. Bounce is handled on release instead: the key counts as released
    // only after DEBOUNCE_MS without seeing any key.
    const char key = scan();
    const uint32_t now = millis();

    if (key != NO_KEY)
    {
        lastPressedAt = now;
        if (stableKey == NO_KEY)
        {
            stableKey = key;
            return key;
        }
        return NO_KEY; // still held (or a second key while one is held)
    }

    if (stableKey != NO_KEY && now - lastPressedAt >= AppConfig::Keypad::DEBOUNCE_MS)
    {
        stableKey = NO_KEY;
    }
    return NO_KEY;
}

#pragma once

#include <cstdint>

#include "ILcd.h"

// HD44780 16x2 behind a PCF8574 I2C backpack (address 0x27 on the board),
// driven in 4-bit mode: P0=RS P1=RW P2=EN P3=backlight P4..P7=D4..D7.
class LcdService : public ILcd
{
  public:
    void begin() override;
    void clear() override;
    void print(const char *text) override;

  private:
    void command(uint8_t value);
    void write(uint8_t value, uint8_t mode);
    void writeNibble(uint8_t nibble, uint8_t mode);
    void expanderWrite(uint8_t data);
    void resync();

    bool present = false;
    uint32_t i2cErrors = 0;
    uint8_t column = 0;
    uint8_t row = 0;
};

#include "LcdService.h"

#include <Arduino.h>
#include <Wire.h>

#include "../config/AppConfig.h"
#include "../config/PinConfig.h"

namespace
{
    constexpr uint8_t RS = 0x01;
    constexpr uint8_t EN = 0x04;
    constexpr uint8_t BACKLIGHT = 0x08;

    constexpr uint8_t CMD_CLEAR = 0x01;
    constexpr uint8_t CMD_ENTRY_MODE = 0x06;     // increment, no shift
    constexpr uint8_t CMD_DISPLAY_ON = 0x0C;     // display on, cursor off
    constexpr uint8_t CMD_FUNCTION_4BIT = 0x28;  // 4-bit, 2 lines, 5x8
    constexpr uint8_t CMD_SET_DDRAM = 0x80;
    constexpr uint8_t ROW_OFFSETS[] = {0x00, 0x40};
}

void LcdService::expanderWrite(uint8_t data)
{
    Wire.beginTransmission(AppConfig::Lcd::ADDRESS);
    Wire.write(data | BACKLIGHT);
    if (Wire.endTransmission() != 0 && ++i2cErrors <= 3)
    {
        Serial.println("[LCD] I2C write failed (display will resync on next clear)");
    }
}

void LcdService::resync()
{
    // HD44780 reset into 4-bit mode (datasheet figure 24). Works from any state,
    // including when a lost I2C write left the display half a byte out of step,
    // which shows up as random characters.
    writeNibble(0x30, 0);
    delayMicroseconds(4500);
    writeNibble(0x30, 0);
    delayMicroseconds(4500);
    writeNibble(0x30, 0);
    delayMicroseconds(150);
    writeNibble(0x20, 0);

    command(CMD_FUNCTION_4BIT);
    command(CMD_DISPLAY_ON);
    command(CMD_ENTRY_MODE);
}

void LcdService::writeNibble(uint8_t nibble, uint8_t mode)
{
    const uint8_t data = (nibble & 0xF0) | mode;
    expanderWrite(data);
    expanderWrite(data | EN);
    delayMicroseconds(1);
    expanderWrite(data & ~EN);
    delayMicroseconds(50);
}

void LcdService::write(uint8_t value, uint8_t mode)
{
    writeNibble(value & 0xF0, mode);
    writeNibble(static_cast<uint8_t>(value << 4), mode);
}

void LcdService::command(uint8_t value)
{
    write(value, 0);
}

void LcdService::begin()
{
    Wire.begin(PinConfig::Lcd::SDA, PinConfig::Lcd::SCL);
    Wire.beginTransmission(AppConfig::Lcd::ADDRESS);
    present = Wire.endTransmission() == 0;
    if (!present)
    {
        Serial.printf("[LCD] No device at I2C 0x%02X\n", AppConfig::Lcd::ADDRESS);
        return;
    }

    delay(50);
    expanderWrite(0);
    delay(5);
    clear(); // includes the 4-bit reset sequence
}

void LcdService::clear()
{
    if (!present)
    {
        return;
    }
    resync(); // ~12 ms; every screen starts from a known 4-bit state
    command(CMD_CLEAR);
    delayMicroseconds(2000);
    column = 0;
    row = 0;
}

void LcdService::print(const char *text)
{
    if (!present || text == nullptr)
    {
        return;
    }
    for (const char *p = text; *p; ++p)
    {
        if (column >= AppConfig::Lcd::COLUMNS)
        {
            if (row + 1 >= AppConfig::Lcd::ROWS)
            {
                return;
            }
            ++row;
            column = 0;
            command(CMD_SET_DDRAM | ROW_OFFSETS[row]);
        }
        write(static_cast<uint8_t>(*p), RS);
        ++column;
    }
}

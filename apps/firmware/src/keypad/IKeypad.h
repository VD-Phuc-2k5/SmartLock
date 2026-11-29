#pragma once

constexpr char NO_KEY = '\0';

class IKeypad
{
  public:
    virtual ~IKeypad() = default;
    virtual void begin() = 0;
    // Returns a key once when it is pressed, otherwise NO_KEY.
    virtual char readkey() = 0;
};

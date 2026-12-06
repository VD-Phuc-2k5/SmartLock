#pragma once

#include "IRfidService.h"
#include "../config/PinConfig.h"
#include <MFRC522.h>

class RfidService : public IRfidService
{
  private:
    MFRC522 reader;

  public:
    RfidService();

    void begin() override;
    // VersionReg của RC522: 0x00/0xFF nghĩa là không đọc được qua SPI (dây hoặc nguồn).
    uint8_t version();
    bool isCardPresent() override;
    String readUid() override;
};

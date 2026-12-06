#pragma once

#include "IRfidService.h"
#include "../config/PinConfig.h"
#include <MFRC522.h>

class RfidService : public IRfidService
{
  private:
    MFRC522 reader;
    uint32_t lastDiagnosticAt = 0;
    uint32_t polls = 0;
    MFRC522::StatusCode requestStatus = MFRC522::STATUS_TIMEOUT;
    MFRC522::StatusCode selectStatus = MFRC522::STATUS_TIMEOUT;
    bool selectAttempted = false;
    byte requestError = 0;
    byte requestIrq = 0;
    byte requestControl = 0;
    byte requestBytes = 0;

    void logDiagnostics();

  public:
    RfidService();

    void begin() override;
    // VersionReg của RC522: 0x00/0xFF nghĩa là không đọc được qua SPI (dây hoặc nguồn).
    uint8_t version();
    bool isCardPresent() override;
    String readUid() override;
};

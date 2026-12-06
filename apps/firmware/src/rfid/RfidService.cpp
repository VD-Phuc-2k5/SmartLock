#include "RfidService.h"

#include <SPI.h>

RfidService::RfidService() : reader(PinConfig::Rfid::SS, PinConfig::Rfid::RST)
{
}

void RfidService::begin()
{
    SPI.begin(PinConfig::Rfid::SCK, PinConfig::Rfid::MISO, PinConfig::Rfid::MOSI, PinConfig::Rfid::SS);

    reader.PCD_Init();
    // Use the chip's default 33 dB gain. Maximum gain can amplify noise as well
    // as the card response; raise it only after checking the RF link.
    reader.PCD_SetAntennaGain(MFRC522::RxGain_avg);
    Serial.printf("[RFID] SPI SS=%u SCK=%u MISO=%u MOSI=%u RST=%u\n", PinConfig::Rfid::SS, PinConfig::Rfid::SCK,
                  PinConfig::Rfid::MISO, PinConfig::Rfid::MOSI, PinConfig::Rfid::RST);
    logDiagnostics();
}

uint8_t RfidService::version()
{
    return reader.PCD_ReadRegister(MFRC522::VersionReg);
}

bool RfidService::isCardPresent()
{
    // Same setup as PICC_IsNewCardPresent(), but retain the status codes so
    // "no response" can be distinguished from a failed UID selection.
    reader.PCD_WriteRegister(MFRC522::TxModeReg, 0x00);
    reader.PCD_WriteRegister(MFRC522::RxModeReg, 0x00);
    reader.PCD_WriteRegister(MFRC522::ModWidthReg, 0x26);
    byte atqa[2];
    byte size = sizeof(atqa);
    requestStatus = reader.PICC_RequestA(atqa, &size);
    // Capture before SELECT changes the registers. ErrorReg alone does not
    // cover malformed ATQA (wrong length or a partial final byte).
    requestError = reader.PCD_ReadRegister(MFRC522::ErrorReg);
    requestIrq = reader.PCD_ReadRegister(MFRC522::ComIrqReg);
    requestControl = reader.PCD_ReadRegister(MFRC522::ControlReg);
    requestBytes = size;
    ++polls;
    selectAttempted = requestStatus == MFRC522::STATUS_OK || requestStatus == MFRC522::STATUS_COLLISION;
    if (selectAttempted)
    {
        selectStatus = reader.PICC_Select(&reader.uid);
    }

    if (millis() - lastDiagnosticAt >= 10000)
    {
        logDiagnostics();
    }
    return selectAttempted && selectStatus == MFRC522::STATUS_OK;
}

void RfidService::logDiagnostics()
{
    const byte chipVersion = version();
    const byte txControl = reader.PCD_ReadRegister(MFRC522::TxControlReg);
    const byte command = reader.PCD_ReadRegister(MFRC522::CommandReg);
    const byte gain = reader.PCD_GetAntennaGain();
    Serial.printf("[RFID][DIAG] polls=%lu version=0x%02X antenna=%s TxControl=0x%02X Command=0x%02X gain=0x%02X\n",
                  static_cast<unsigned long>(polls), chipVersion, (txControl & 0x03) == 0x03 ? "ON" : "OFF", txControl,
                  command, gain);
    if (polls > 0)
    {
        Serial.print("[RFID][DIAG] REQA=");
        Serial.print(MFRC522::GetStatusCodeName(requestStatus));
        Serial.print(" SELECT=");
        if (selectAttempted)
        {
            Serial.print(MFRC522::GetStatusCodeName(selectStatus));
        }
        else
        {
            Serial.print("not attempted");
        }
        Serial.println(" (REQA timeout also means no new card or a halted card)");
        Serial.printf("[RFID][DIAG] REQA ErrorReg=0x%02X IRQ=0x%02X bytes=%u lastBits=%u "
                      "overflow=%u parity=%u protocol=%u (bytes valid only after successful transceive)\n",
                      requestError, requestIrq, requestBytes, requestControl & 0x07, (requestError >> 4) & 1,
                      (requestError >> 1) & 1, requestError & 1);
    }
    polls = 0;
    lastDiagnosticAt = millis();
}

String RfidService::readUid()
{
    String uid;

    for (byte i = 0; i < reader.uid.size; i++)
    {
        if (reader.uid.uidByte[i] < 0x10)
        {
            uid += "0";
        }

        uid += String(reader.uid.uidByte[i], HEX);

        if (i < reader.uid.size - 1)
        {
            uid += ":";
        }
    }

    uid.toUpperCase();

    reader.PICC_HaltA();
    reader.PCD_StopCrypto1();

    return uid;
}

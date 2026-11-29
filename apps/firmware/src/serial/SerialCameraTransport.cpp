#include "SerialCameraTransport.h"

bool SerialCameraTransport::send(
    const uint8_t *data,
    size_t size,
    bool finalCapture)
{
    if (data == nullptr || size == 0)
    {
        return false;
    }

    // Header in a single write so other tasks' logs cannot split it. The leading
    // CRLF puts the header at the start of a line even right after the previous
    // binary frame, so a line-based reader that lost sync finds it again.
    Serial.printf("\r\n@CAM\t%u%s\r\n", static_cast<unsigned>(size), finalCapture ? "\tFINAL" : "");

    const size_t written =
        Serial.write(data, size);

    Serial.flush();

    return written == size;
}
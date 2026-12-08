#include "LockController.h"

#include <cstdio>

LockController::LockController(ILcd &lcd, IMqttClient &mqtt, IOtpService &otp, AccessIndicator &indicator,
                               DoorLock &doorLock, FaceService &face)
    : lcd(lcd), mqtt(mqtt), otp(otp), indicator(indicator), doorLock(doorLock), face(face), access(mqtt)
{
}

void LockController::setState(IState *state)
{
    current = state;
    if (current)
    {
        current->onEnter(*this);
    }
}

void LockController::tick()
{
    access.flush();
    static bool wasConnected = false;
    static uint32_t lastSync = 0;
    const bool connected = mqtt.isConnected();
    if (connected && (!wasConnected || millis() - lastSync >= 30000))
    {
        mqtt.publish(AppConfig::Topics::CARD_SYNC_REQUEST, "1");
        lastSync = millis();
    }
    wasConnected = connected;
    if (current)
    {
        current->onTick(*this);
    }
}

void LockController::onFaceCapture()
{
    if (current == &faceVerifyState)
    {
        faceVerifyState.requestCapture();
    }
    else if (current == &faceEnrollState)
    {
        faceEnrollState.requestCapture();
    }
    else
    {
        Serial.println("[FACE] Capture request ignored: no face step active");
    }
}

void LockController::onRemoteEnrollStart()
{
    if (current == &enrollState)
    {
        // Already waiting: tell the web again (e.g. the page was reloaded).
        // While a scanned card waits for the server, "scanned" comes next instead.
        if (enrollState.waitingForCard())
        {
            mqtt.publish(AppConfig::Topics::CARD_ENROLL_STATE, "ready");
        }
        return;
    }
    // Someone is using the lock: checking a card, waiting for the access OTP,
    // or typing on the keypad.
    if (!isIdle() || idleState.busy() || verifyingForAccess || inputLength > 0)
    {
        Serial.println("[ENROLL] Web start ignored: lock is busy");
        mqtt.publish(AppConfig::Topics::CARD_ENROLL_STATE, "busy");
        return;
    }
    Serial.println("[ENROLL] Started from the web");
    resetInput();
    setState(&enrollState);
}

void LockController::onRemoteEnrollCancel()
{
    if (current == &enrollState)
    {
        enrollState.cancel(*this);
    }
}

void LockController::onRemoteFaceEnroll(const String &uid)
{
    if (uid.length() == 0 || uid.length() > 31)
    {
        Serial.println("[FACE] Web enroll ignored: bad card UID");
        return;
    }
    if (!isIdle() || idleState.busy() || verifyingForAccess || inputLength > 0)
    {
        // Don't touch pendingCardUid: it belongs to the person using the lock.
        Serial.println("[FACE] Web enroll ignored: lock is busy");
        publishFace("enroll", "busy", 0, nullptr, uid.c_str());
        return;
    }
    Serial.printf("[FACE] Web enroll for card %s\n", uid.c_str());
    resetInput();
    pendingCardUid = uid;
    setState(&faceEnrollState);
}

void LockController::onRemoteFaceCancel()
{
    // Same as '*' on the keypad in a face step.
    if (current == &faceEnrollState || current == &faceVerifyState)
    {
        current->onKey(*this, '*');
    }
}

void LockController::publishFace(const char *phase, const char *state, unsigned sample, const char *message,
                                 const char *cardUid)
{
    const char *src = cardUid != nullptr ? cardUid : pendingCardUid.c_str();
    char uid[32];
    size_t n = 0;
    for (size_t i = 0; src[i] != '\0' && n + 1 < sizeof(uid); i++)
    {
        const char c = src[i];
        if (isxdigit(static_cast<unsigned char>(c)) || c == ':')
        {
            uid[n++] = c;
        }
    }
    uid[n] = '\0';
    char text[40];
    n = 0;
    for (const char *p = message; p != nullptr && *p != '\0' && n + 1 < sizeof(text); p++)
    {
        if (*p != '"' && *p != '\\' && static_cast<unsigned char>(*p) >= 0x20)
        {
            text[n++] = *p;
        }
    }
    text[n] = '\0';
    char json[200];
    snprintf(json, sizeof(json),
             "{\"phase\":\"%s\",\"state\":\"%s\",\"uid\":\"%s\",\"sample\":%u,\"total\":%u,\"message\":\"%s\"}", phase,
             state, uid, sample, AppConfig::Face::SAMPLES, text);
    if (strcmp(phase, "enroll") == 0 && strcmp(state, "done") == 0)
    {
        access.enqueue(json, true);
    }
    else if (mqtt.isConnected())
    {
        mqtt.publish(AppConfig::Topics::FACE_STATUS, json);
    }
}

void LockController::onKey(char key)
{
    if (current)
    {
        current->onKey(*this, key);
    }
}

void LockController::onCard(const String &uid)
{
    if (current)
    {
        current->onCard(*this, uid);
    }
}

void LockController::onVerifyResult(bool valid)
{
    if (current)
    {
        current->onVerifyResult(*this, valid);
    }
}

void LockController::onEnrollResult(bool ok)
{
    if (current)
    {
        current->onEnrollResult(*this, ok);
    }
}

void LockController::onOtpReceived()
{
    if (waitingForNewOtp)
    {
        waitingForNewOtp = false;

        resetInput();

        Serial.println("[OTP] New OTP received");
        Serial.println("[OTP] Attempt counter reset");

        if (current == &otpVerifyState)
        {
            // Keep forAccess as it was: an admin's enroll OTP must not unlock the door.
            lcd.clear();
            lcd.print("Enter new OTP");
        }

        return;
    }

    if (current == &faceVerifyState)
    {
        faceVerifyState.onOtpReceived(*this);
        return;
    }

    if (verifyingForAccess && current == &idleState)
    {
        verifyingForAccess = false;

        resetInput();

        otpVerifyState.setForAccess(true);
        setState(&otpVerifyState);

        Serial.println("[OTP] Access OTP received");
        Serial.println("[OTP] Waiting for user input");

        return;
    }
}

void LockController::requestNewOtp()
{
    Serial.println("[OTP] User selected A");
    Serial.println("[OTP] Requesting new OTP...");

    resetInput();

    waitingForNewOtp = true;

    mqtt.publish(AppConfig::Topics::OTP_REQUEST, "1");

    lcd.clear();
    lcd.print("Requesting OTP");

    Serial.println("[OTP] Waiting for backend OTP...");
}

void LockController::showDenied(const char *message)
{
    lcd.clear();
    lcd.print(message);
    indicator.accessDenied();
    delay(AppConfig::Otp::FAILURE_DELAY_MS);
    setState(&idleState);
}

void LockController::resetInput()
{
    inputLength = 0;
    input[0] = '\0';
}

void LockController::appendKey(char key)
{
    if (inputLength >= AppConfig::Otp::LENGTH)
    {
        return;
    }

    input[inputLength++] = key;
    input[inputLength] = '\0';
}

const char *LockController::getInput() const
{
    return input;
}

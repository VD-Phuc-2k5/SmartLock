#include "LockController.h"

LockController::LockController(ILcd &lcd, IMqttClient &mqtt, IOtpService &otp, AccessIndicator &indicator,
                               DoorLock &doorLock, FaceService &face)
    : lcd(lcd), mqtt(mqtt), otp(otp), indicator(indicator), doorLock(doorLock), face(face)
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
            otpVerifyState.setForAccess(true);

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

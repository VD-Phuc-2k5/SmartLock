#pragma once

#include <Arduino.h>

#include "IState.h"
#include "IdleState.h"
#include "OtpVerifyState.h"
#include "EnrollState.h"
#include "FaceVerifyState.h"
#include "FaceEnrollState.h"

#include "../lcd/ILcd.h"
#include "../mqtt/IMqttClient.h"
#include "../otp/IOtpService.h"
#include "../config/AppConfig.h"
#include "../indicator/AccessIndicator.h"
#include "../door/DoorLock.h"
#include "../face/FaceService.h"
#include "../rfid/CardCache.h"
#include "../log/AccessLogger.h"

class LockController
{
  public:
    LockController(ILcd &lcd, IMqttClient &mqtt, IOtpService &otp, AccessIndicator &indicator, DoorLock &doorLock,
                   FaceService &face);

    void setState(IState *state);
    void onKey(char key);
    void onCard(const String &uid);
    void onVerifyResult(bool valid);
    void onEnrollResult(bool ok);
    void onOtpReceived();
    void tick();
    bool isIdle() const
    {
        return current == &idleState;
    }
    bool canPreviewCamera() const
    {
        return isIdle() && !idleState.busy() && !verifyingForAccess && inputLength == 0;
    }
    // Web asks to enter / leave card enrollment (topics card/enroll/start|cancel).
    void onRemoteEnrollStart();
    void onRemoteEnrollCancel();
    // Web asks to enroll the face of a card / stop the face step
    // (topics face/enroll/start|cancel).
    void onRemoteFaceEnroll(const String &uid);
    void onRemoteFaceCancel();
    // Face step progress for the web (topic face/status). phase: enroll | verify.
    // cardUid: defaults to pendingCardUid.
    void publishFace(const char *phase, const char *state, unsigned sample = 0, const char *message = nullptr,
                     const char *cardUid = nullptr);
    // Web/server capture request (topic face/capture), same as '#' in a face step.
    void onFaceCapture();
    void requestNewOtp();

    void resetInput();
    void appendKey(char key);
    const char *getInput() const;

    ILcd &lcd;
    IMqttClient &mqtt;
    IOtpService &otp;
    AccessIndicator &indicator;
    DoorLock &doorLock;
    FaceService &face;
    AccessLogger access;

    IdleState idleState;
    OtpVerifyState otpVerifyState;
    EnrollState enrollState;
    FaceVerifyState faceVerifyState;
    FaceEnrollState faceEnrollState;
    // UID of the last scanned card, used by the face steps.
    String pendingCardUid;
    bool verifyingForAccess = false;
    // Offline: the card was found in `cards` instead of being checked by the
    // server, so a face match opens the door without the OTP step.
    bool offlineAccess = false;
    CardCache cards;

    // LCD message + deny beep, then back to the idle screen.
    void showDenied(const char *message);

  private:
    IState *current = nullptr;
    char input[AppConfig::Otp::LENGTH + 1] = {};
    uint8_t inputLength = 0;
    bool waitingForNewOtp = false;
};

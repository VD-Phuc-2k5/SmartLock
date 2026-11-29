#pragma once

#include <cstdint>

#include "IState.h"
#include "face_auth.hpp"

// Card accepted by the server -> the card owner's face must match before the
// OTP step. The camera streams a preview; the user captures with '#' on the
// keypad or the web button (topic face/capture). Fails closed: no model, no
// enrolled face, several faces, repeated mismatches or timeout deny access.
class FaceVerifyState : public IState
{
  public:
    void onEnter(LockController &ctx) override;
    void onKey(LockController &ctx, char key) override;
    void onCard(LockController &ctx, const String &uid) override;
    void onVerifyResult(LockController &ctx, bool valid) override;
    void onEnrollResult(LockController &ctx, bool ok) override;
    void onOtpReceived(LockController &ctx) override;
    void onTick(LockController &ctx) override;

    void requestCapture()
    {
        captureRequested = true;
    }

  private:
    void handleResult(LockController &ctx, const face_auth::Result &result);
    void prompt(LockController &ctx, const char *line1);
    void deny(LockController &ctx, const char *message);
    void proceedToOtp(LockController &ctx);

    bool passed = false;
    bool otpReady = false;
    bool captureRequested = false;
    uint8_t mismatches = 0;
    uint32_t autoAfter = 0; // no automatic capture before this time
    uint32_t deadline = 0;
};

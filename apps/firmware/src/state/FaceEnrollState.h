#pragma once

#include <cstdint>

#include "IState.h"
#include "face_auth.hpp"

// Admin flow (master password -> OTP -> scan card): after the server accepted
// or already knew the card, store AppConfig::Face::SAMPLES faces for it. The
// camera streams a preview; each sample is taken when the user presses '#' or
// the web capture button. '*' stops (the card then has no or fewer samples).
class FaceEnrollState : public IState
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
    void prompt(LockController &ctx, const char *hint = nullptr);
    void finish(LockController &ctx, const char *message, bool ok);

    unsigned sample = 0;
    bool captureRequested = false;
    uint32_t deadline = 0;
    uint32_t autoAfter = 0; // no automatic capture before this time (pose change)
};

#pragma once

#include "IState.h"

class EnrollState : public IState
{
  public:
    void onEnter(LockController &ctx) override;
    void onKey(LockController &ctx, char key) override;
    void onCard(LockController &ctx, const String &uid) override;
    void onVerifyResult(LockController &ctx, bool valid) override;
    void onEnrollResult(LockController &ctx, bool ok) override;
    void onOtpReceived(LockController &ctx) override;
    void onTick(LockController &ctx) override;

  private:
    bool enrolling = false; // card/enroll sent, waiting for the answer
    uint32_t enrollingSince = 0;
};

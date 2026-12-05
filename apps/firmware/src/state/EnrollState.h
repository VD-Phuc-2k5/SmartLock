#pragma once

#include "IState.h"

class EnrollState : public IState
{
  public:
    // Showing "Scan card" (not waiting for the server's answer to a scan).
    bool waitingForCard() const
    {
        return !enrolling;
    }

    void onEnter(LockController &ctx) override;
    void onKey(LockController &ctx, char key) override;
    void onCard(LockController &ctx, const String &uid) override;
    void onVerifyResult(LockController &ctx, bool valid) override;
    void onEnrollResult(LockController &ctx, bool ok) override;
    void onOtpReceived(LockController &ctx) override;
    void onTick(LockController &ctx) override;

    // Leave enrollment (web cancel or '#'), telling the server.
    void cancel(LockController &ctx);

  private:
    void publishState(LockController &ctx, const char *state);

    uint32_t waitingSince = 0; // "Scan card" shown, waiting for a card
    bool enrolling = false;    // card/enroll sent, waiting for the answer
    uint32_t enrollingSince = 0;
};

#pragma once

#include "IState.h"

class IdleState : public IState
{
  public:
    void onEnter(LockController &ctx) override;
    void onKey(LockController &ctx, char key) override;
    void onCard(LockController &ctx, const String &uid) override;
    void onVerifyResult(LockController &ctx, bool valid) override;
    void onEnrollResult(LockController &ctx, bool ok) override;
    void onOtpReceived(LockController &ctx) override;
    void onTick(LockController &ctx) override;

    // A card is being checked with the server.
    bool busy() const
    {
        return checking;
    }

  private:
    // No server answer: use the offline card list (card + face, no OTP).
    void checkOffline(LockController &ctx);

    bool checking = false; // card/verify sent, waiting for the answer
    uint32_t checkingSince = 0;
    uint32_t otpWaitSince = 0; // "Waiting OTP..." (face check disabled)
};

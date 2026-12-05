#include "FaceVerifyState.h"

#include <cstdio>

#include "LockController.h"
#include "../config/AppConfig.h"

using face_auth::Status;

void FaceVerifyState::onEnter(LockController &ctx)
{
    passed = false;
    otpReady = false;
    captureRequested = false;
    mismatches = 0;
    deadline = millis() + AppConfig::Face::TIMEOUT_MS;
    autoAfter = millis();

    Serial.printf("[FACE] Verifying card %s: %s\n", ctx.pendingCardUid.c_str(),
                  AppConfig::Face::AUTO_CAPTURE ? "auto capture, # to force" : "press # or web capture");
    if (!ctx.face.ready())
    {
        deny(ctx, "Face unavailable");
        return;
    }
    if (ctx.face.samples(ctx.pendingCardUid) == 0)
    {
        deny(ctx, "No face enrolled");
        return;
    }
    ctx.face.startSession(FaceService::Action::Verify, ctx.pendingCardUid);
    prompt(ctx, "Look at camera");
}

void FaceVerifyState::prompt(LockController &ctx, const char *line1)
{
    char line[17];
    snprintf(line, sizeof(line), "%-16s", line1);
    ctx.lcd.clear();
    ctx.lcd.print(line);
    ctx.lcd.print("#:capture *:quit");
    ctx.publishFace("verify", "prompt", mismatches, line1);
}

void FaceVerifyState::deny(LockController &ctx, const char *message)
{
    Serial.printf("[FACE] Access denied: %s\n", message);
    ctx.publishFace("verify", "failed", mismatches, message);
    // After the face matched, the failure is in the OTP step.
    const char *method = ctx.offlineAccess ? "offline" : (passed ? "otp" : "face");
    ctx.access.record(ctx.pendingCardUid, method, false, message);
    ctx.face.stopSession();
    ctx.otp.clear();
    ctx.lcd.clear();
    ctx.lcd.print(message);
    ctx.indicator.accessDenied();
    delay(AppConfig::Otp::FAILURE_DELAY_MS);
    ctx.setState(&ctx.idleState);
}

void FaceVerifyState::proceedToOtp(LockController &ctx)
{
    ctx.resetInput();
    ctx.otpVerifyState.setForAccess(true);
    ctx.setState(&ctx.otpVerifyState);
}

void FaceVerifyState::onTick(LockController &ctx)
{
    const bool expired = static_cast<int32_t>(millis() - deadline) >= 0;

    if (passed)
    {
        if (otpReady)
        {
            proceedToOtp(ctx);
        }
        else if (expired)
        {
            deny(ctx, "OTP unavailable");
        }
        return;
    }

    if (expired)
    {
        deny(ctx, "Face timeout");
        return;
    }
    if (captureRequested)
    {
        captureRequested = false;
        ctx.face.requestCapture();
    }

    // After a mismatch, wait before the next automatic attempt so three
    // mismatches cannot happen within a second of each other.
    const bool allowAuto = static_cast<int32_t>(millis() - autoAfter) >= 0;
    const FaceService::Poll poll = ctx.face.poll(allowAuto);
    if (poll.done)
    {
        handleResult(ctx, poll.result);
    }
    else if (poll.captureStarted)
    {
        ctx.lcd.clear();
        ctx.lcd.print("Checking face...");
        ctx.publishFace("verify", "capturing", mismatches);
    }
    else if (poll.hintChanged)
    {
        prompt(ctx, FaceService::hint(poll.quality));
    }
}

void FaceVerifyState::handleResult(LockController &ctx, const face_auth::Result &result)
{
    autoAfter = millis() + AppConfig::Face::POSE_CHANGE_MS;

    switch (result.status)
    {
    case Status::Match:
        passed = true;
        ctx.face.stopSession();
        ctx.publishFace("verify", "matched", mismatches, "Face OK");

        if (ctx.offlineAccess)
        {
            // No server: card (offline list) + face is enough.
            Serial.println("[FACE] Face OK, offline access granted");
            ctx.access.record(ctx.pendingCardUid, "offline", true, "card+face");
            ctx.offlineAccess = false;
            ctx.lcd.clear();
            ctx.lcd.print("Access granted");
            ctx.indicator.unlocked();
            ctx.doorLock.unlock();
            delay(AppConfig::Otp::DELAY_MS);
            ctx.setState(&ctx.idleState);
            return;
        }

        deadline = millis() + AppConfig::Otp::WAIT_MS;
        ctx.lcd.clear();
        ctx.lcd.print("Face OK");
        Serial.printf("[FACE] Face OK, otp %s\n", otpReady ? "ready -> OTP step" : "pending");
        if (otpReady)
        {
            proceedToOtp(ctx);
        }
        else
        {
            ctx.lcd.clear();
            ctx.lcd.print("Waiting OTP...");
        }
        return;

    case Status::NoMatch:
        if (++mismatches >= AppConfig::Face::MAX_MISMATCHES)
        {
            deny(ctx, "Face mismatch");
            return;
        }
        ctx.publishFace("verify", "mismatch", mismatches, "Not matched");
        prompt(ctx, "Not matched");
        return;

    case Status::NoFace:
        prompt(ctx, "No face, retry");
        return;

    case Status::MultipleFaces:
        prompt(ctx, "Only 1 face");
        return;

    case Status::NotEnrolled:
        deny(ctx, "No face enrolled");
        return;

    case Status::DecodeError:
    case Status::Error:
        deny(ctx, "Face error");
        return;
    }
}

void FaceVerifyState::onKey(LockController &ctx, char key)
{
    if (key == '#')
    {
        requestCapture();
    }
    else if (key == '*' || key == 'D')
    {
        deny(ctx, "Cancelled");
    }
}

void FaceVerifyState::onCard(LockController &ctx, const String &uid)
{
    (void)ctx;
    (void)uid;
}

void FaceVerifyState::onVerifyResult(LockController &ctx, bool valid)
{
    (void)ctx;
    (void)valid;
}

void FaceVerifyState::onEnrollResult(LockController &ctx, bool ok)
{
    (void)ctx;
    (void)ok;
}

void FaceVerifyState::onOtpReceived(LockController &ctx)
{
    (void)ctx;
    // The server sends the OTP as soon as the card is valid; keep it until the
    // face check has passed.
    otpReady = true;
    Serial.println("[OTP] Access OTP received during face check");
}

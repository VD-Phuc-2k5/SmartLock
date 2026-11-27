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

    Serial.printf("[FACE] Verifying card %s: press # or web capture\n", ctx.pendingCardUid.c_str());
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
    ctx.face.startPreview();
    prompt(ctx, "Look at camera");
}

void FaceVerifyState::prompt(LockController &ctx, const char *line1)
{
    char line[17];
    snprintf(line, sizeof(line), "%-16s", line1);
    ctx.lcd.clear();
    ctx.lcd.print(line);
    ctx.lcd.print("#:capture *:quit");
}

void FaceVerifyState::deny(LockController &ctx, const char *message)
{
    Serial.printf("[FACE] Access denied: %s\n", message);
    ctx.face.stopPreview();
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
        capture(ctx);
        return;
    }
    ctx.face.preview();
}

void FaceVerifyState::capture(LockController &ctx)
{
    ctx.lcd.clear();
    ctx.lcd.print("Checking face...");
    const face_auth::Result result = ctx.face.verify(ctx.pendingCardUid);

    switch (result.status)
    {
    case Status::Match:
        passed = true;
        ctx.face.stopPreview();
        deadline = millis() + AppConfig::Otp::WAIT_MS;
        ctx.lcd.clear();
        ctx.lcd.print("Face OK");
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
        prompt(ctx, "Not matched");
        return;

    case Status::NoFace:
        prompt(ctx, "No face, retry");
        return;

    case Status::MultipleFaces:
        prompt(ctx, "One face only");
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

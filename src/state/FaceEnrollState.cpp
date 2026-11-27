#include "FaceEnrollState.h"

#include <cstdio>

#include "LockController.h"
#include "../config/AppConfig.h"

using face_auth::Status;

namespace
{
    const char *const POSES[] = {"straight", "turn left", "turn right", "up a bit", "down a bit"};
}

void FaceEnrollState::onEnter(LockController &ctx)
{
    sample = 0;
    captureRequested = false;
    Serial.printf("[FACE] Enrolling %u samples for card %s: press # or web capture\n",
                  AppConfig::Face::SAMPLES, ctx.pendingCardUid.c_str());
    if (!ctx.face.ready())
    {
        finish(ctx, "Face unavailable", false);
        return;
    }
    deadline = millis() + AppConfig::Face::TIMEOUT_MS;
    ctx.face.startPreview();
    prompt(ctx);
}

void FaceEnrollState::prompt(LockController &ctx, const char *hint)
{
    char line[17];
    if (hint != nullptr)
    {
        snprintf(line, sizeof(line), "%-16s", hint);
    }
    else
    {
        snprintf(line, sizeof(line), "Face %u/%u %-6s", sample + 1, AppConfig::Face::SAMPLES,
                 sample == 0 ? "look" : (sample == 1 ? "left" : "right"));
    }
    Serial.printf("[FACE] Sample %u: %s\n", sample + 1, POSES[sample]);
    ctx.lcd.clear();
    ctx.lcd.print(line);
    ctx.lcd.print("#:capture *:stop");
}

void FaceEnrollState::finish(LockController &ctx, const char *message, bool ok)
{
    Serial.printf("[FACE] Enrollment %s: %s\n", ok ? "done" : "stopped", message);
    ctx.face.stopPreview();
    ctx.lcd.clear();
    ctx.lcd.print(message);
    if (ok)
    {
        ctx.indicator.unlocked();
        delay(AppConfig::Otp::DELAY_MS);
        ctx.indicator.locked();
    }
    else
    {
        ctx.indicator.accessDenied();
    }
    ctx.setState(&ctx.idleState);
}

void FaceEnrollState::onTick(LockController &ctx)
{
    if (static_cast<int32_t>(millis() - deadline) >= 0)
    {
        finish(ctx, "Face timeout", false);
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

void FaceEnrollState::capture(LockController &ctx)
{
    ctx.lcd.clear();
    ctx.lcd.print("Capturing...");
    const face_auth::Result result = ctx.face.enroll(ctx.pendingCardUid, sample);

    switch (result.status)
    {
    case Status::Match: // sample stored
        ++sample;
        if (sample >= AppConfig::Face::SAMPLES)
        {
            ctx.face.trim(ctx.pendingCardUid, sample);
            finish(ctx, "Face enrolled", true);
            return;
        }
        deadline = millis() + AppConfig::Face::TIMEOUT_MS;
        prompt(ctx);
        return;

    case Status::MultipleFaces:
        prompt(ctx, "One face only");
        return;

    case Status::NoFace:
    case Status::NoMatch:
    case Status::NotEnrolled:
        prompt(ctx, "No face, retry");
        return;

    case Status::DecodeError:
    case Status::Error:
        finish(ctx, "Face error", false);
        return;
    }
}

void FaceEnrollState::onKey(LockController &ctx, char key)
{
    if (key == '#')
    {
        requestCapture();
    }
    else if (key == '*')
    {
        finish(ctx, sample ? "Face partial" : "Face skipped", false);
    }
}

void FaceEnrollState::onCard(LockController &ctx, const String &uid)
{
    (void)ctx;
    (void)uid;
}

void FaceEnrollState::onVerifyResult(LockController &ctx, bool valid)
{
    (void)ctx;
    (void)valid;
}

void FaceEnrollState::onEnrollResult(LockController &ctx, bool ok)
{
    (void)ctx;
    (void)ok;
}

void FaceEnrollState::onOtpReceived(LockController &ctx)
{
    (void)ctx;
}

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
    Serial.printf("[FACE] Enrolling %u samples for card %s: %s\n", AppConfig::Face::SAMPLES, ctx.pendingCardUid.c_str(),
                  AppConfig::Face::AUTO_CAPTURE ? "auto capture, # to force" : "press # or web capture");
    if (!ctx.face.ready())
    {
        finish(ctx, "Face unavailable", false);
        return;
    }
    deadline = millis() + AppConfig::Face::TIMEOUT_MS;
    autoAfter = millis();
    ctx.face.startSession(FaceService::Action::Enroll, ctx.pendingCardUid, 0);
    Serial.printf("[FACE] Sample 1: %s\n", POSES[0]);
    prompt(ctx);
}

// Line 1: sample counter + quality hint, line 2: the pose for this sample.
void FaceEnrollState::prompt(LockController &ctx, const char *hint)
{
    static const char *const POSE_LINES[] = {"Look straight", "Turn left a bit", "Turn right a bit", "Chin up a bit",
                                             "Chin down a bit"};
    char line[17];
    snprintf(line, sizeof(line), "F%u/%u %-11s", sample + 1, AppConfig::Face::SAMPLES,
             hint != nullptr ? hint : "Look here");
    ctx.lcd.clear();
    ctx.lcd.print(line);
    ctx.lcd.print(POSE_LINES[sample]);
    ctx.publishFace("enroll", "prompt", sample, hint != nullptr ? hint : POSE_LINES[sample]);
}

void FaceEnrollState::finish(LockController &ctx, const char *message, bool ok)
{
    Serial.printf("[FACE] Enrollment %s: %s\n", ok ? "done" : "stopped", message);
    ctx.publishFace("enroll", ok ? "done" : "failed", sample, message);
    ctx.face.stopSession();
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
        ctx.face.requestCapture();
    }

    // After each stored sample, give the user time to change pose before the
    // next automatic capture (otherwise all samples would be near-identical).
    const bool allowAuto = static_cast<int32_t>(millis() - autoAfter) >= 0;
    const FaceService::Poll poll = ctx.face.poll(allowAuto);
    if (poll.done)
    {
        handleResult(ctx, poll.result);
    }
    else if (poll.captureStarted)
    {
        ctx.lcd.clear();
        ctx.lcd.print("Capturing...");
        ctx.publishFace("enroll", "capturing", sample);
    }
    else if (poll.hintChanged)
    {
        prompt(ctx, FaceService::hint(poll.quality));
    }
}

void FaceEnrollState::handleResult(LockController &ctx, const face_auth::Result &result)
{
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
        autoAfter = millis() + AppConfig::Face::POSE_CHANGE_MS;
        ctx.face.setSample(sample);
        ctx.publishFace("enroll", "sample", sample);
        ctx.indicator.unlocked(); // short beep: sample stored
        ctx.indicator.locked();
        Serial.printf("[FACE] Sample %u: %s\n", sample + 1, POSES[sample]);
        prompt(ctx, "Saved!");
        return;

    case Status::MultipleFaces:
        prompt(ctx, "Only 1 face");
        return;

    case Status::NoFace:
    case Status::NoMatch:
    case Status::NotEnrolled:
        prompt(ctx, "No face");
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

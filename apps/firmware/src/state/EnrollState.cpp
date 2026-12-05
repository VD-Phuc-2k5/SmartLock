#include "EnrollState.h"
#include "LockController.h"
#include "../config/AppConfig.h"

void EnrollState::onEnter(LockController &ctx)
{
    enrolling = false;
    waitingSince = millis();
    ctx.lcd.clear();
    ctx.lcd.print("Scan card");
    publishState(ctx, "ready");
}

void EnrollState::publishState(LockController &ctx, const char *state)
{
    if (ctx.mqtt.isConnected())
    {
        ctx.mqtt.publish(AppConfig::Topics::CARD_ENROLL_STATE, state);
    }
}

void EnrollState::cancel(LockController &ctx)
{
    Serial.println("[ENROLL] Cancelled");
    enrolling = false;
    publishState(ctx, "cancelled");
    ctx.resetInput();
    ctx.lcd.clear();
    ctx.lcd.print("Cancelled");
    delay(AppConfig::FAILURE_DELAY_MS);
    ctx.setState(&ctx.idleState);
}

void EnrollState::onKey(LockController &ctx, char key)
{
    if (key == '#')
    {
        cancel(ctx);
    }
}

void EnrollState::onCard(LockController &ctx, const String &uid)
{
    if (enrolling)
    {
        return;
    }

    ctx.pendingCardUid = uid;

    if (!ctx.mqtt.isConnected() || !ctx.mqtt.publish(AppConfig::Topics::CARD_ENROLL, uid.c_str()))
    {
        Serial.println("[ENROLL] No network");
        ctx.showDenied("No network");
        return;
    }

    enrolling = true;
    enrollingSince = millis();
    ctx.lcd.clear();
    ctx.lcd.print("Enrolling ...");
}

void EnrollState::onTick(LockController &ctx)
{
    if (enrolling && millis() - enrollingSince >= AppConfig::Mqtt::ANSWER_TIMEOUT_MS)
    {
        enrolling = false;
        Serial.println("[ENROLL] No answer from the server");
        ctx.showDenied("No network");
        return;
    }

    if (!enrolling && millis() - waitingSince >= AppConfig::Enroll::WAIT_MS)
    {
        Serial.println("[ENROLL] No card scanned in time");
        publishState(ctx, "timeout");
        ctx.showDenied("Enroll timeout");
    }
}

void EnrollState::onVerifyResult(LockController &ctx, bool valid)
{
    (void)ctx;
    (void)valid;
}

void EnrollState::onEnrollResult(LockController &ctx, bool ok)
{
    if (!enrolling)
    {
        Serial.println("[ENROLL] Late enroll result ignored");
        return;
    }

    enrolling = false;
    waitingSince = millis(); // without the face step, wait for the next card

    // Not added to the offline list: a new card waits for an admin to assign it
    // to a user. The list is updated when the server answers card/verify.

    ctx.lcd.clear();
    if (ok)
    {
        ctx.lcd.print("Enrolled");
    }
    else
    {
        // The card already exists on the server: (re)enroll its face.
        ctx.lcd.print("Duplicate");
    }

    delay(AppConfig::Otp::FAILURE_DELAY_MS);
    if (AppConfig::Face::REQUIRED && ctx.pendingCardUid.length() > 0)
    {
        ctx.setState(&ctx.faceEnrollState);
        return;
    }
    // No face step: ready for the next card.
    ctx.lcd.clear();
    ctx.lcd.print("Scan card");
    waitingSince = millis();
}

void EnrollState::onOtpReceived(LockController &ctx)
{
    (void)ctx;
}
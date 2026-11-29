#include "EnrollState.h"
#include "LockController.h"
#include "../config/AppConfig.h"

void EnrollState::onEnter(LockController &ctx)
{
    enrolling = false;
    ctx.lcd.clear();
    ctx.lcd.print("Scan card");
}

void EnrollState::onKey(LockController &ctx, char key)
{
    if (key == '#')
    {
        ctx.resetInput();
        ctx.setState(&ctx.idleState);
    }
}

void EnrollState::onCard(LockController &ctx, const String &uid)
{
    if (enrolling)
    {
        return;
    }

    ctx.pendingCardUid = uid;

    if (!ctx.mqtt.isConnected() ||
        !ctx.mqtt.publish(AppConfig::Topics::CARD_ENROLL, uid.c_str()))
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

    // New or already on the server: either way the card is valid.
    ctx.cards.add(ctx.pendingCardUid);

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

    if (AppConfig::Face::REQUIRED && ctx.pendingCardUid.length() > 0)
    {
        delay(AppConfig::Otp::FAILURE_DELAY_MS);
        ctx.setState(&ctx.faceEnrollState);
    }
}

void EnrollState::onOtpReceived(LockController &ctx)
{
    (void)ctx;
}
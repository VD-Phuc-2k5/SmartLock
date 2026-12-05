#include "IdleState.h"
#include "LockController.h"
#include "../config/AppConfig.h"
#include <cstring>

void IdleState::onEnter(LockController &ctx)
{
    ctx.verifyingForAccess = false;
    ctx.offlineAccess = false;
    checking = false;
    ctx.otp.clear();
    ctx.resetInput();
    ctx.doorLock.lock();
    ctx.indicator.locked();
    ctx.lcd.clear();
    ctx.lcd.print("Waiting ...");
    Serial.println("[IDLE] Ready for RFID");
}

void IdleState::onKey(LockController &ctx, char key)
{
    if (key >= '0' && key <= '9')
    {
        ctx.appendKey(key);
        ctx.lcd.clear();
        ctx.lcd.print(ctx.getInput());
        return;
    }

    if (key == '*')
    {
        ctx.resetInput();
        ctx.lcd.clear();
        ctx.lcd.print("Cleared");
        return;
    }

    if (key == '#')
    {
        if (std::strcmp(ctx.getInput(), AppConfig::Password::MASTER) == 0)
        {
            ctx.resetInput();

            // The enrollment menu needs the server (OTP, card enroll).
            if (!ctx.mqtt.isConnected())
            {
                Serial.println("[IDLE] Master password: no network");
                ctx.showDenied("No network");
                return;
            }

            ctx.verifyingForAccess = false;
            ctx.mqtt.publish(AppConfig::Topics::OTP_REQUEST, "1");
            ctx.setState(&ctx.otpVerifyState);
            return;
        }

        ctx.resetInput();

        ctx.lcd.clear();
        ctx.lcd.print("Wrong password");
    }
}

void IdleState::onCard(LockController &ctx, const String &uid)
{
    Serial.print("[RFID] Card detected: ");
    Serial.println(uid);

    if (checking || ctx.verifyingForAccess)
    {
        return; // still busy with the previous card
    }

    ctx.pendingCardUid = uid;
    ctx.offlineAccess = false;

    if (!ctx.mqtt.isConnected() || !ctx.mqtt.publish(AppConfig::Topics::CARD_VERIFY, uid.c_str()))
    {
        checkOffline(ctx);
        return;
    }

    checking = true;
    checkingSince = millis();
    ctx.lcd.clear();
    ctx.lcd.print("Checking ...");
}

void IdleState::checkOffline(LockController &ctx)
{
    checking = false;

    const String &uid = ctx.pendingCardUid;

    if (!ctx.cards.contains(uid))
    {
        Serial.printf("[RFID] No network, card %s not in offline list\n", uid.c_str());
        ctx.access.record(uid, "offline", false, "No network");
        ctx.showDenied("No network");
        return;
    }

    // A known card alone is not enough without the server: the face must match.
    if (!AppConfig::Face::REQUIRED)
    {
        Serial.println("[RFID] No network: offline access needs face verification (disabled)");
        ctx.access.record(uid, "offline", false, "No network");
        ctx.showDenied("No network");
        return;
    }

    Serial.printf("[RFID] No network, card %s known: offline face check\n", uid.c_str());
    ctx.offlineAccess = true;
    ctx.lcd.clear();
    ctx.lcd.print("Offline mode");
    delay(800);
    ctx.setState(&ctx.faceVerifyState);
}

void IdleState::onTick(LockController &ctx)
{
    const uint32_t now = millis();

    if (checking && now - checkingSince >= AppConfig::Mqtt::ANSWER_TIMEOUT_MS)
    {
        Serial.println("[RFID] No answer from the server");
        checkOffline(ctx);
        return;
    }

    if (ctx.verifyingForAccess && now - otpWaitSince >= AppConfig::Otp::WAIT_MS)
    {
        Serial.println("[OTP] No access OTP from the server");
        ctx.access.record(ctx.pendingCardUid, "otp", false, "OTP unavailable");
        ctx.showDenied("OTP unavailable");
    }
}

void IdleState::onVerifyResult(LockController &ctx, bool valid)
{
    if (!checking)
    {
        Serial.println("[RFID] Late verify result ignored");
        return;
    }

    checking = false;

    // Keep the offline list in step with the server.
    if (valid)
    {
        ctx.cards.add(ctx.pendingCardUid);
    }
    else
    {
        ctx.cards.remove(ctx.pendingCardUid);
    }

    ctx.lcd.clear();
    if (valid && AppConfig::Face::REQUIRED)
    {
        Serial.println("[RFID] Card valid, checking face");
        ctx.setState(&ctx.faceVerifyState);
        return;
    }

    if (valid)
    {
        ctx.verifyingForAccess = true;
        otpWaitSince = millis();
        ctx.lcd.print("Waiting OTP...");

        Serial.println("[RFID] Card valid");
        Serial.println("[RFID] Waiting for access OTP");

        return;
    }

    ctx.verifyingForAccess = false;
    ctx.access.record(ctx.pendingCardUid, "card", false, "No info");
    ctx.lcd.print("No info");
    ctx.indicator.accessDenied();

    delay(AppConfig::Otp::FAILURE_DELAY_MS);

    ctx.lcd.clear();
    ctx.lcd.print("Waiting ...");

    Serial.println("[RFID] Card denied");
}

void IdleState::onEnrollResult(LockController &ctx, bool ok)
{
    (void)ctx;
    (void)ok;
}

void IdleState::onOtpReceived(LockController &ctx)
{
    if (!ctx.verifyingForAccess)
    {
        return;
    }

    ctx.verifyingForAccess = false;
    ctx.resetInput();
    ctx.otpVerifyState.setForAccess(true);

    Serial.println("[OTP] Access OTP received");
    Serial.println("[OTP] Waiting for user input");

    ctx.setState(&ctx.otpVerifyState);
}

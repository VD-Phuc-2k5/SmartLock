#pragma once

#include <cstdint>

#include "sdkconfig.h"

// Values that differ per device/deployment come from Kconfig (main/Kconfig.projbuild,
// set with `tools/idf.ps1 menuconfig`); the rest are firmware constants.

#define SMARTLOCK_TOPIC(resource) "smartlock/device/" CONFIG_SMARTLOCK_DEVICE_ID "/" resource

namespace AppConfig
{
constexpr int FAILURE_DELAY_MS = 500;

namespace Uart
{
constexpr uint32_t BAUD = CONFIG_SMARTLOCK_SERIAL_BAUD;
}

namespace Wifi
{
constexpr uint32_t TIMEOUT_MS = 15000;
}

namespace Mqtt
{
constexpr uint16_t PORT = 1883;
// otp, verify/enroll results, face capture, card enroll start/cancel,
// face enroll start/cancel (+2 spare).
constexpr uint8_t MAX_SUBSCRIPTIONS = 10;
// How long to wait for the server's card verify/enroll answer.
constexpr uint32_t ANSWER_TIMEOUT_MS = 5000;
} // namespace Mqtt

namespace Otp
{
constexpr uint8_t LENGTH = 6;
constexpr uint32_t TTL_MS = 300000;
constexpr uint8_t MAX_ATTEMPTS = 3;
constexpr unsigned long DELAY_MS = 3000;
constexpr unsigned long FAILURE_DELAY_MS = 1500;
// How long to wait for the server OTP after the card (and face) passed.
constexpr uint32_t WAIT_MS = 30000;
// No key pressed on "Enter OTP" for this long: back to idle (logged as denied).
constexpr uint32_t INPUT_TIMEOUT_MS = 60000;
} // namespace Otp

namespace Enroll
{
// How long "Scan card" waits for a card (must match enrollWindow on the server).
constexpr uint32_t WAIT_MS = 60000;
} // namespace Enroll

namespace Password
{
constexpr char MASTER[] = CONFIG_SMARTLOCK_MASTER_PASSWORD;
constexpr uint8_t LENGTH = 6;
static_assert(sizeof(MASTER) - 1 == LENGTH, "CONFIG_SMARTLOCK_MASTER_PASSWORD must be 6 digits");
} // namespace Password

namespace Face
{
#ifdef CONFIG_SMARTLOCK_FACE_VERIFY
constexpr bool REQUIRED = true;
#else
constexpr bool REQUIRED = false;
#endif
constexpr float THRESHOLD = CONFIG_SMARTLOCK_FACE_THRESHOLD_PERMILLE / 1000.0f;
constexpr unsigned SAMPLES = CONFIG_SMARTLOCK_FACE_SAMPLES;
constexpr uint32_t TIMEOUT_MS = CONFIG_SMARTLOCK_FACE_TIMEOUT_MS;
// Preview frames uploaded while a face step waits; each one is also
// rated by the detector when auto capture is on.
constexpr uint32_t PREVIEW_INTERVAL_MS = 100; // ~10 fps at 2 Mbps (a QVGA JPEG takes ~20 ms)
#ifdef CONFIG_SMARTLOCK_FACE_AUTO_CAPTURE
constexpr bool AUTO_CAPTURE = true;
#else
constexpr bool AUTO_CAPTURE = false;
#endif
// Consecutive good frames before an automatic capture (avoids motion).
constexpr uint8_t AUTO_STABLE_FRAMES = 2;
// Enrollment: pause after a stored sample so the user can change pose.
constexpr uint32_t POSE_CHANGE_MS = 1500;
// Frame quality limits for 320x240 (see face_auth::QualityLimits).
constexpr int MIN_FACE_PX = 70;
constexpr int MAX_FACE_PX = 200;
constexpr float MIN_BRIGHTNESS = 60.0f;
constexpr float MAX_BRIGHTNESS = 210.0f;
constexpr float MIN_SHARPNESS = CONFIG_SMARTLOCK_FACE_MIN_SHARPNESS;
// "Face seen but not this card's owner" captures before denying.
constexpr uint8_t MAX_MISMATCHES = 3;
constexpr char PARTITION[] = "face_live";
constexpr char NAMESPACE[] = "mfn_s8_uid1";
} // namespace Face

namespace Lcd
{
constexpr uint8_t ADDRESS = 0x27; // detected on the board (PCF8574 backpack)
constexpr uint8_t COLUMNS = 16;
constexpr uint8_t ROWS = 2;
} // namespace Lcd

namespace Keypad
{
constexpr uint8_t ROWS = 4;
constexpr uint8_t COLS = 4;
constexpr uint32_t DEBOUNCE_MS = 30;
} // namespace Keypad

namespace Topics
{
constexpr char OTP[] = SMARTLOCK_TOPIC("otp");
constexpr char OTP_REQUEST[] = SMARTLOCK_TOPIC("otp/request");
constexpr char CARD_ENROLL[] = SMARTLOCK_TOPIC("card/enroll");
constexpr char CARD_VERIFY[] = SMARTLOCK_TOPIC("card/verify");
constexpr char CARD_ENROLL_RESULT[] = SMARTLOCK_TOPIC("card/enroll/result");
constexpr char CARD_VERIFY_RESULT[] = SMARTLOCK_TOPIC("card/verify/result");
// Server/web -> device: enter / leave card enrollment (the web did the master
// password + OTP check instead of the keypad).
constexpr char CARD_ENROLL_START[] = SMARTLOCK_TOPIC("card/enroll/start");
constexpr char CARD_ENROLL_CANCEL[] = SMARTLOCK_TOPIC("card/enroll/cancel");
// Device -> server: enrollment screen state: ready | cancelled | timeout | busy.
constexpr char CARD_ENROLL_STATE[] = SMARTLOCK_TOPIC("card/enroll/state");
// Device -> server: every access decision, JSON {uid, method, result, reason, ageMs}.
constexpr char ACCESS_LOG[] = SMARTLOCK_TOPIC("access/log");
// Device -> server: face step progress, JSON {phase, state, uid, sample, total, message}.
constexpr char FACE_STATUS[] = SMARTLOCK_TOPIC("face/status");
// Server/web -> device: enroll the face of card <payload> / stop the face step.
constexpr char FACE_ENROLL_START[] = SMARTLOCK_TOPIC("face/enroll/start");
constexpr char FACE_CANCEL[] = SMARTLOCK_TOPIC("face/cancel");
// Device -> server: "online" (retained) on connect, "offline" as the last will.
constexpr char STATUS[] = SMARTLOCK_TOPIC("status");
// Server/web -> device: take the face capture now (same as '#' on the keypad).
constexpr char FACE_CAPTURE[] = SMARTLOCK_TOPIC("face/capture");
} // namespace Topics

namespace Indicator
{
constexpr unsigned long BEEP_DURATION = 50;
constexpr unsigned long BEEP_INTERVAL = 50;
constexpr unsigned long LED_ON_DURATION = 500;
constexpr unsigned long LED_OFF_DURATION = 500;
constexpr int LED_BLINK_COUNT = 3;
} // namespace Indicator
} // namespace AppConfig

#include <Arduino.h>
#include <cstring>
#include <WiFi.h>

#include "config/AppConfig.h"
#include "config/ConfigManager.h"

#include "keypad/KeypadService.h"
#include "lcd/LcdService.h"
#include "mqtt/MqttClient.h"
#include "otp/OtpService.h"
#include "rfid/RfidService.h"
#include "indicator/AccessIndicator.h"
#include "state/LockController.h"
#include "door/DoorLock.h"
#include "web/WebConfigService.h"
#include "camera/CameraService.h"
#include "camera/HttpCameraTransport.h"
#include "face/FaceService.h"

// ============================================================
// GLOBAL SERVICES
// ============================================================

ConfigManager config;

KeypadService keypad;
LcdService lcd;

MqttClient mqtt(config);

OtpService otp;
RfidService rfid;
AccessIndicator indicator;
DoorLock doorLock;
CameraService camera;
HttpCameraTransport cameraTransport;
FaceService face(camera, cameraTransport);

static constexpr uint32_t CAMERA_STREAM_INTERVAL_MS = 100;
static uint32_t lastCameraStreamAt = 0;
static bool cameraReady = false;
static bool cameraStreaming = false;

LockController controller(
    lcd,
    mqtt,
    otp,
    indicator,
    doorLock,
    face);

WebConfigService webConfig(config);

// Set by the Wi-Fi task, handled in loop().
enum class WifiResult : uint8_t
{
    Pending,
    Connected,
    Failed,
};

static volatile WifiResult g_wifiResult = WifiResult::Pending;
static bool g_wifiHandled = false;
static uint32_t g_setupApSince = 0;

// Setup AP opened because the saved Wi-Fi failed: reboot to try again after
// this long when nobody is on the setup page (e.g. the router was still
// starting after a power cut).
static constexpr uint32_t SETUP_AP_RETRY_MS = 5UL * 60UL * 1000UL;

// ============================================================
// WIFI
// ============================================================

static volatile uint8_t g_lastDisconnectReason = 0;

static void onWifiEvent(
    WiFiEvent_t event,
    WiFiEventInfo_t info)
{
    switch (event)
    {
    case ARDUINO_EVENT_WIFI_STA_CONNECTED:
        Serial.println(
            "[WIFI][EVT] Associated with AP");
        break;

    case ARDUINO_EVENT_WIFI_STA_DISCONNECTED:
        g_lastDisconnectReason =
            info.wifi_sta_disconnected.reason;

        Serial.printf(
            "[WIFI][EVT] Disconnected, reason=%u\n",
            g_lastDisconnectReason);

        break;

    case ARDUINO_EVENT_WIFI_STA_GOT_IP:
        Serial.println(
            "[WIFI][EVT] Got IP");
        break;

    default:
        break;
    }
}

static const char *authModeName(
    wifi_auth_mode_t m)
{
    switch (m)
    {
    case WIFI_AUTH_OPEN:
        return "OPEN";

    case WIFI_AUTH_WEP:
        return "WEP";

    case WIFI_AUTH_WPA_PSK:
        return "WPA-PSK";

    case WIFI_AUTH_WPA2_PSK:
        return "WPA2-PSK";

    case WIFI_AUTH_WPA_WPA2_PSK:
        return "WPA/WPA2-PSK";

    case WIFI_AUTH_WPA2_ENTERPRISE:
        return "WPA2-ENTERPRISE (802.1X)";

    case WIFI_AUTH_WPA3_PSK:
        return "WPA3-PSK";

    case WIFI_AUTH_WPA2_WPA3_PSK:
        return "WPA2/WPA3-PSK";

    default:
        return "OTHER";
    }
}

static const char *disconnectReasonName(
    uint8_t r)
{
    switch (r)
    {
    case 2:
        return "AUTH_EXPIRE";

    case 8:
        return "ASSOC_LEAVE (tu ngat)";

    case 15:
        return "4WAY_HANDSHAKE_TIMEOUT (sai mat khau)";

    case 201:
        return "NO_AP_FOUND";

    case 202:
        return "AUTH_FAIL (sai mat khau / sai kieu bao mat)";

    case 203:
        return "ASSOC_FAIL";

    case 204:
        return "HANDSHAKE_TIMEOUT (sai mat khau)";

    case 205:
        return "CONNECTION_FAIL";

    default:
        return "OTHER";
    }
}

bool connectWifi()
{
    const NetworkConfig &networkConfig =
        config.get();

    Serial.println(
        "[WIFI] Connecting...");

    Serial.print(
        "[WIFI] SSID: ");

    Serial.println(
        networkConfig.ssid);

    Serial.print(
        "[WIFI] Password length: ");

    Serial.println(
        networkConfig.password.length());

    // Reset sach trang thai WiFi
    // tranh con sot tu che do AP / lan thu truoc

    WiFi.onEvent(onWifiEvent);

    WiFi.persistent(false);

    WiFi.disconnect(
        true,
        true);

    delay(200);

    WiFi.mode(WIFI_OFF);

    delay(200);

    WiFi.mode(WIFI_STA);

    WiFi.setSleep(false);

    WiFi.setAutoReconnect(false);

    delay(100);

    // --------------------------------------------------------
    // SCAN
    // --------------------------------------------------------

    Serial.println(
        "[WIFI] Scanning networks...");

    const int found =
        WiFi.scanNetworks();

    Serial.printf(
        "[WIFI] Found %d networks\n",
        found);

    int bestIdx = -1;
    int bestRssi = -1000;

    for (int i = 0; i < found; i++)
    {
        Serial.printf(
            "[SCAN] %s | RSSI: %d | CH: %d | %s\n",
            WiFi.SSID(i).c_str(),
            static_cast<int>(WiFi.RSSI(i)),
            static_cast<int>(WiFi.channel(i)),
            authModeName(
                WiFi.encryptionType(i)));

        if (
            WiFi.SSID(i) ==
                networkConfig.ssid &&
            WiFi.RSSI(i) > bestRssi)
        {
            bestRssi =
                WiFi.RSSI(i);

            bestIdx = i;
        }
    }

    uint8_t bssid[6] = {
        0
    };

    int32_t channel = 0;

    bool haveTarget = false;

    if (bestIdx >= 0)
    {
        const wifi_auth_mode_t auth =
            WiFi.encryptionType(
                bestIdx);

        memcpy(
            bssid,
            WiFi.BSSID(bestIdx),
            6);

        channel =
            WiFi.channel(bestIdx);

        haveTarget = true;

        Serial.printf(
            "[WIFI] Target AP: "
            "%02X:%02X:%02X:%02X:%02X:%02X "
            "CH %d RSSI %d Auth: %s\n",
            bssid[0],
            bssid[1],
            bssid[2],
            bssid[3],
            bssid[4],
            bssid[5],
            (int)channel,
            bestRssi,
            authModeName(auth));

        if (
            auth ==
            WIFI_AUTH_WPA2_ENTERPRISE)
        {
            Serial.println(
                "[WIFI] ERROR: mang dung 802.1X "
                "(user/pass dang nhap), "
                "WiFi.begin(ssid, pass) KHONG ho tro. "
                "Hay dung WiFi khac "
                "(hotspot dien thoai) "
                "hoac code WPA2-Enterprise.");

            WiFi.scanDelete();

            return false;
        }

        if (
            auth != WIFI_AUTH_OPEN &&
            networkConfig.password.length() == 0)
        {
            Serial.println(
                "[WIFI] ERROR: mang co mat khau "
                "nhung password dang TRONG. "
                "Vao trang cau hinh "
                "(SmartLock-Setup) "
                "nhap lai password.");

            WiFi.scanDelete();

            return false;
        }

        if (
            auth == WIFI_AUTH_OPEN &&
            networkConfig.password.length() > 0)
        {
            Serial.println(
                "[WIFI] WARN: mang OPEN "
                "nhung co password -> "
                "bo qua password");
        }
    }
    else
    {
        Serial.println(
            "[WIFI] WARN: khong thay SSID "
            "trong ket qua scan "
            "(sai ten SSID? "
            "SSID co dau cach/ky tu thua?)");
    }

    WiFi.scanDelete();

    // --------------------------------------------------------
    // CONNECT
    // --------------------------------------------------------

    const char *pass =
        networkConfig.password.length() > 0
            ? networkConfig.password.c_str()
            : nullptr;

    constexpr int MAX_ATTEMPTS = 3;

    constexpr uint32_t
        ATTEMPT_TIMEOUT_MS = AppConfig::Wifi::TIMEOUT_MS;

    WiFi.setAutoReconnect(true);

    for (
        int attempt = 1;
        attempt <= MAX_ATTEMPTS;
        attempt++)
    {
        Serial.printf(
            "[WIFI] Attempt %d/%d\n",
            attempt,
            MAX_ATTEMPTS);

        if (attempt > 1)
        {
            WiFi.disconnect(
                false,
                false);

            delay(500);
        }

        g_lastDisconnectReason = 0;

        if (
            attempt == 1 &&
            haveTarget)
        {
            WiFi.begin(
                networkConfig.ssid.c_str(),
                pass,
                channel,
                bssid,
                true);
        }
        else
        {
            WiFi.begin(
                networkConfig.ssid.c_str(),
                pass);
        }

        const unsigned long start =
            millis();

        while (
            WiFi.status() != WL_CONNECTED &&
            millis() - start <
                ATTEMPT_TIMEOUT_MS)
        {
            delay(250);
        }

        if (
            WiFi.status() ==
            WL_CONNECTED)
        {
            break;
        }

        Serial.printf(
            "[WIFI] Attempt %d timeout, "
            "status=%d, "
            "last reason=%u (%s)\n",
            attempt,
            (int)WiFi.status(),
            g_lastDisconnectReason,
            disconnectReasonName(
                g_lastDisconnectReason));
    }

    if (
        WiFi.status() !=
        WL_CONNECTED)
    {
        Serial.printf(
            "[WIFI] Connection FAILED, "
            "status=%d, "
            "reason=%u (%s)\n",
            (int)WiFi.status(),
            g_lastDisconnectReason,
            disconnectReasonName(
                g_lastDisconnectReason));

        // Give up here: loop() then opens the setup AP so the Wi-Fi
        // settings can be fixed (and reboots later to try again).
        WiFi.setAutoReconnect(false);
        WiFi.disconnect(true);

        return false;
    }

    Serial.println(
        "[WIFI] Connected");

    Serial.print(
        "[WIFI] IP: ");

    Serial.println(
        WiFi.localIP());

    Serial.print(
        "[WIFI] RSSI: ");

    Serial.println(
        WiFi.RSSI());

    return true;
}

// ============================================================
// CAMERA UPLOAD
// ============================================================

bool uploadCameraFrame(
    const uint8_t *data,
    size_t size,
    bool finalCapture = false)
{
    if (
        data == nullptr ||
        size == 0)
    {
        Serial.println(
            "[CAMERA] Invalid frame");

        return false;
    }

    // Uploaded over Wi-Fi in the background (HttpCameraTransport).
    return cameraTransport.send(
        data,
        size,
        finalCapture);
}

// ============================================================
// SETUP
// ============================================================

void setup()
{
    Serial.begin(
        AppConfig::Uart::BAUD);

    // Keep the serial log readable (WiFi info logs are very chatty).
    esp_log_level_set("wifi", ESP_LOG_WARN);

    delay(1000);

    Serial.println();

    Serial.println(
        "================================");

    Serial.println(
        "       SMART LOCK BOOT");

    Serial.println(
        "================================");

    // Why did the previous run end? (panic, watchdog, brownout, power-on...)
    Serial.printf(
        "[SETUP] Reset reason: %d\n",
        static_cast<int>(esp_reset_reason()));

    // --------------------------------------------------------
    // 1. CONFIG
    // --------------------------------------------------------

    Serial.println(
        "[SETUP] 1. ConfigManager");

    const bool hasConfig =
        config.begin();

    if (hasConfig)
    {
        Serial.println(
            "[SETUP] Network configuration loaded");

        Serial.print(
            "[SETUP] SSID: ");

        Serial.println(
            config.get().ssid);

        Serial.print(
            "[SETUP] MQTT Host: ");

        Serial.println(
            config.get().mqttHost);

        Serial.print(
            "[SETUP] MQTT Port: ");

        Serial.println(
            config.get().mqttPort);

        Serial.print(
            "[SETUP] Server URL: ");

        Serial.println(
            config.get().serverUrl);
    }
    else
    {
        Serial.println(
            "[SETUP] No valid network configuration");
    }

    // --------------------------------------------------------
    // 2. KEYPAD
    // --------------------------------------------------------

    Serial.println(
        "[SETUP] 2. Keypad");

    keypad.begin();

    Serial.println(
        "[SETUP] Keypad OK");

    // --------------------------------------------------------
    // 3. LCD
    // --------------------------------------------------------

    Serial.println(
        "[SETUP] 3. LCD");

    lcd.begin();

    Serial.println(
        "[SETUP] LCD OK");

    // --------------------------------------------------------
    // 4. RFID
    // --------------------------------------------------------

    Serial.println(
        "[SETUP] 4. RFID");

    rfid.begin();

    Serial.println(
        "[SETUP] RFID OK");

    // --------------------------------------------------------
    // 5. INDICATOR
    // --------------------------------------------------------

    Serial.println(
        "[SETUP] 5. Indicator");

    indicator.begin();

    Serial.println(
        "[SETUP] Indicator OK");

    // --------------------------------------------------------
    // 6. DOOR LOCK
    // --------------------------------------------------------

    Serial.println(
        "[SETUP] 6. DoorLock");

    doorLock.begin();

    Serial.println(
        "[SETUP] DoorLock OK");

    // --------------------------------------------------------
    // 6b. CAMERA + FACE MODEL
    //
    // The face model runs on this chip (no network needed). Frames for
    // the web page are uploaded to the server over Wi-Fi when a server
    // URL is set.
    // --------------------------------------------------------

    Serial.println(
        "[SETUP] 6b. Camera");

    cameraTransport.begin(
        config.get().serverUrl);

    cameraReady = camera.begin();

    Serial.println(
        cameraReady
            ? "[SETUP] Camera OK"
            : "[SETUP] Camera FAILED");

    face.begin(cameraReady);

    // --------------------------------------------------------
    // 7. LOCK CONTROLLER
    // --------------------------------------------------------

    Serial.println(
        "[SETUP] 7. LockController");

    controller.setState(
        &controller.idleState);

    Serial.println(
        "[SETUP] LockController OK");

    // --------------------------------------------------------
    // 8. MQTT SUBSCRIPTIONS
    // --------------------------------------------------------

    Serial.println(
        "[SETUP] 8. MQTT subscriptions");

    mqtt.subscribe(
        AppConfig::Topics::OTP,
        [](const char *payload,
           unsigned int length)
        {
            otp.setOtp(
                payload,
                length);

            controller.onOtpReceived();
        });

    Serial.println(
        "[SETUP] OTP subscription OK");

    mqtt.subscribe(
        AppConfig::Topics::CARD_VERIFY_RESULT,
        [](const char *payload,
           unsigned int length)
        {
            const bool valid =
                length == 5 &&
                std::strncmp(
                    payload,
                    "valid",
                    5) == 0;

            controller.onVerifyResult(
                valid);
        });

    Serial.println(
        "[SETUP] Card verify subscription OK");

    mqtt.subscribe(
        AppConfig::Topics::CARD_ENROLL_RESULT,
        [](const char *payload,
           unsigned int length)
        {
            const bool ok =
                length == 2 &&
                std::strncmp(
                    payload,
                    "ok",
                    2) == 0;

            controller.onEnrollResult(
                ok);
        });

    Serial.println(
        "[SETUP] Card enroll subscription OK");

    mqtt.subscribe(
        AppConfig::Topics::FACE_CAPTURE,
        [](const char *,
           unsigned int)
        {
            controller.onFaceCapture();
        });

    // --------------------------------------------------------
    // 8b. MQTT over Wi-Fi (connects once Wi-Fi is up)
    // --------------------------------------------------------

    Serial.println(
        "[SETUP] 8b. MQTT begin");

    mqtt.begin();

    // --------------------------------------------------------
    // 9. WEB CONFIGURATION + WIFI (optional)
    //
    // MQTT and camera upload use Wi-Fi. A missing or failing Wi-Fi does
    // not stop the lock from starting: the setup AP opens instead.
    // --------------------------------------------------------

    Serial.println(
        "[SETUP] 9. WebConfigService");

    if (!webConfig.begin())
    {
        Serial.println(
            "[SETUP] WebConfigService FAILED");
    }
    else if (!hasConfig)
    {
        Serial.println(
            "[SETUP] No WiFi config: setup AP SmartLock-Setup, http://192.168.4.1");
    }

    if (hasConfig)
    {
        // Scanning and three 15 s attempts would block setup() (and so the
        // lock) for ~50 s when the saved network is out of range: run them in
        // a background task instead.
        Serial.println(
            "[SETUP] 10. WiFi (background)");

        xTaskCreate(
            [](void *)
            {
                const bool ok = connectWifi();

                Serial.println(
                    ok
                        ? "[SETUP] WiFi OK"
                        : "[SETUP] WiFi FAILED (lock keeps running)");

                g_wifiResult =
                    ok
                        ? WifiResult::Connected
                        : WifiResult::Failed;

                vTaskDelete(nullptr);
            },
            "wifi_connect",
            6144,
            nullptr,
            1,
            nullptr);
    }

    // --------------------------------------------------------
    // DONE
    // --------------------------------------------------------

    Serial.println();

    Serial.println(
        "================================");

    Serial.println(
        "   SMART LOCK READY");

    Serial.println(
        "================================");

    // Watch loop(): a pass stuck for CONFIG_ESP_TASK_WDT_TIMEOUT_S panics with a
    // backtrace and reboots instead of leaving the lock frozen.
    enableLoopWDT();
}

// ============================================================
// LOOP
// ============================================================

static void handleWifiResult()
{
    if (!g_wifiHandled && g_wifiResult != WifiResult::Pending)
    {
        g_wifiHandled = true;

        if (g_wifiResult == WifiResult::Connected)
        {
            // Settings can be changed later at http://<board IP>/
            webConfig.startOnNetwork();
        }
        else
        {
            Serial.println(
                "[SETUP] Opening setup AP SmartLock-Setup (http://192.168.4.1) "
                "to fix the Wi-Fi settings");

            webConfig.startAccessPoint();

            g_setupApSince = millis();
        }
    }

    if (
        g_setupApSince != 0 &&
        millis() - g_setupApSince > SETUP_AP_RETRY_MS &&
        WiFi.softAPgetStationNum() == 0 &&
        controller.isIdle())
    {
        Serial.println("[SETUP] Nobody on the setup AP: rebooting to retry Wi-Fi");
        delay(100);
        ESP.restart();
    }
}

void loop()
{
    handleWifiResult();

    webConfig.handleClient();

    mqtt.loop();

    controller.tick();

    // --------------------------------------------------------
    // CAMERA STREAM (B starts, C stops and captures final image)
    // --------------------------------------------------------

    const uint32_t now = millis();

    // B/C streaming is an idle-screen feature. Face steps stream on their own,
    // and in the OTP step a stray B must not slow the keypad down.
    if (cameraStreaming && !controller.isIdle())
    {
        cameraStreaming = false;
        cameraTransport.sendState("STOPPED");
        Serial.println("[CAMERA] Streaming stopped: lock left the idle screen");
    }

    if (
        cameraStreaming &&
        cameraReady &&
        now - lastCameraStreamAt >= CAMERA_STREAM_INTERVAL_MS)
    {
        lastCameraStreamAt = now;

        CameraFrame frame = camera.capture();

        if (frame.data != nullptr && frame.size > 0)
        {
            uploadCameraFrame(
                frame.data,
                frame.size,
                false);
        }

        camera.release();
    }

    // --------------------------------------------------------
    // RFID
    // --------------------------------------------------------

    if (rfid.isCardPresent())
    {
        String uid =
            rfid.readUid();

        Serial.print(
            "[RFID] UID: ");

        Serial.println(
            uid);

        controller.onCard(
            uid);
    }

    // --------------------------------------------------------
    // KEYPAD
    // --------------------------------------------------------

    const char key =
        keypad.readkey();

    if (key != NO_KEY)
    {
        Serial.print(
            "[KEYPAD] Key: ");

        Serial.println(
            key);

        if (key == 'B' && controller.isIdle())
        {
            if (!cameraReady)
            {
                Serial.println("[CAMERA] Cannot stream: camera not ready");
            }
            else if (!cameraStreaming)
            {
                cameraStreaming = true;
                lastCameraStreamAt = 0;
                cameraTransport.sendState("STREAMING");
                Serial.println("[CAMERA] Streaming started");
            }
        }
        else if (key == 'C' && controller.isIdle())
        {
            if (!cameraReady)
            {
                Serial.println("[CAMERA] Cannot capture: camera not ready");
            }
            else if (cameraStreaming)
            {
                cameraStreaming = false;
                cameraTransport.sendState("CAPTURING");
                Serial.println("[CAMERA] Stream stopped; capturing final image");

                CameraFrame frame = camera.capture();

                if (frame.data != nullptr && frame.size > 0)
                {
                    const bool saved = uploadCameraFrame(
                        frame.data,
                        frame.size,
                        true);

                    if (saved)
                    {
                        Serial.println("[CAMERA] Final image queued for upload");
                    }
                    else
                    {
                        Serial.println("[CAMERA] Final image send FAILED");
                        cameraTransport.sendState("ERROR");
                    }
                }
                else
                {
                    Serial.println("[CAMERA] Final capture FAILED");
                    cameraTransport.sendState("ERROR");
                }

                camera.release();
            }
            else
            {
                Serial.println("[CAMERA] Press B to start streaming first");
            }
        }
        else
        {
            controller.onKey(key);
        }
    }

    delay(2);
}
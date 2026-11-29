#pragma once

#include <Arduino.h>

#include "freertos/FreeRTOS.h"
#include "freertos/semphr.h"
#include "freertos/task.h"

#include "esp_http_client.h"

// Sends camera frames and camera state to the Node server over Wi-Fi:
//   POST <serverUrl>/api/camera/frame   (image/jpeg, X-Camera-Capture: final)
//   POST <serverUrl>/api/camera/state   ({"state":"STREAMING"})
// These are the endpoints serial-mqtt-gateway.py used to call.
//
// Uploads run in a background task so loop() never waits on the network.
// Only the newest frame is kept: a preview frame that arrives while the
// previous one is still uploading replaces the waiting one (a final capture
// is never replaced by a preview).
// An empty server URL disables camera upload; face recognition does not
// need it (it runs on this chip).
class HttpCameraTransport
{
  public:
    void begin(const String &serverUrl);

    bool enabled() const
    {
        return baseUrl.length() > 0;
    }

    // Copies the frame; returns false only when upload is disabled/offline.
    bool send(const uint8_t *data, size_t size, bool finalCapture = false);

    // state: STREAMING, CAPTURING, STOPPED or ERROR.
    void sendState(const char *state);

  private:
    struct Buffer
    {
        uint8_t *data = nullptr;
        size_t size = 0;
        size_t capacity = 0;
    };

    static constexpr size_t MAX_FRAME = 200 * 1024;

    static void taskMain(void *arg);
    void run();
    bool post(const String &url, const char *contentType, const char *body, size_t length, bool finalCapture);
    static bool reserve(Buffer &buffer, size_t size);

    String baseUrl;
    String frameUrl;
    String stateUrl;

    SemaphoreHandle_t lock = nullptr;
    TaskHandle_t task = nullptr;
    esp_http_client_handle_t http = nullptr;

    // Guarded by lock.
    Buffer pending;
    bool pendingFrame = false;
    bool pendingFinal = false;
    const char *pendingState = nullptr;

    // Owned by the upload task.
    Buffer sending;

    uint32_t lastErrorLogAt = 0;
};

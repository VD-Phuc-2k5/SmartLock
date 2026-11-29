#include "HttpCameraTransport.h"

#include <WiFi.h>
#include <utility>

#include "esp_heap_caps.h"

void HttpCameraTransport::begin(const String &serverUrl)
{
    baseUrl = serverUrl;
    baseUrl.trim();

    while (baseUrl.endsWith("/"))
    {
        baseUrl.remove(baseUrl.length() - 1);
    }

    if (baseUrl.length() == 0)
    {
        Serial.println("[CAMERA] No server URL: camera upload disabled");
        return;
    }

    frameUrl = baseUrl + "/api/camera/frame";
    stateUrl = baseUrl + "/api/camera/state";

    lock = xSemaphoreCreateMutex();

    xTaskCreatePinnedToCore(
        &HttpCameraTransport::taskMain,
        "cam_upload",
        6144,
        this,
        1,
        &task,
        0);

    Serial.printf("[CAMERA] Upload to %s\n", frameUrl.c_str());
}

bool HttpCameraTransport::reserve(Buffer &buffer, size_t size)
{
    if (buffer.capacity >= size)
    {
        return true;
    }

    // JPEG frames go to PSRAM.
    uint8_t *grown = static_cast<uint8_t *>(
        heap_caps_realloc(buffer.data, size, MALLOC_CAP_SPIRAM | MALLOC_CAP_8BIT));

    if (grown == nullptr)
    {
        return false;
    }

    buffer.data = grown;
    buffer.capacity = size;
    return true;
}

bool HttpCameraTransport::send(const uint8_t *data, size_t size, bool finalCapture)
{
    if (!enabled() || WiFi.status() != WL_CONNECTED)
    {
        return false;
    }

    if (data == nullptr || size == 0 || size > MAX_FRAME)
    {
        return false;
    }

    xSemaphoreTake(lock, portMAX_DELAY);

    // Keep a waiting final capture; drop the preview instead.
    if (pendingFrame && pendingFinal && !finalCapture)
    {
        xSemaphoreGive(lock);
        return true;
    }

    bool ok = reserve(pending, size);

    if (ok)
    {
        memcpy(pending.data, data, size);
        pending.size = size;
        pendingFrame = true;
        pendingFinal = finalCapture;
    }

    xSemaphoreGive(lock);

    if (ok)
    {
        xTaskNotifyGive(task);
    }

    return ok;
}

void HttpCameraTransport::sendState(const char *state)
{
    Serial.printf("[CAMERA] State %s\n", state);

    if (!enabled())
    {
        return;
    }

    xSemaphoreTake(lock, portMAX_DELAY);
    pendingState = state;
    xSemaphoreGive(lock);

    xTaskNotifyGive(task);
}

void HttpCameraTransport::taskMain(void *arg)
{
    static_cast<HttpCameraTransport *>(arg)->run();
}

void HttpCameraTransport::run()
{
    for (;;)
    {
        ulTaskNotifyTake(pdTRUE, pdMS_TO_TICKS(1000));

        for (;;)
        {
            const char *state = nullptr;
            bool haveFrame = false;
            bool finalCapture = false;

            xSemaphoreTake(lock, portMAX_DELAY);

            state = pendingState;
            pendingState = nullptr;

            if (pendingFrame)
            {
                // Hand the waiting frame to this task by swapping buffers.
                std::swap(pending, sending);
                haveFrame = true;
                finalCapture = pendingFinal;
                pendingFrame = false;
                pendingFinal = false;
            }

            xSemaphoreGive(lock);

            if (state == nullptr && !haveFrame)
            {
                break;
            }

            if (WiFi.status() != WL_CONNECTED)
            {
                break;
            }

            // A state change is sent before the frame that follows it.
            if (state != nullptr)
            {
                char body[40];
                const int len = snprintf(body, sizeof(body), "{\"state\":\"%s\"}", state);
                post(stateUrl, "application/json", body, len, false);
            }

            if (haveFrame)
            {
                const bool ok = post(
                    frameUrl,
                    "image/jpeg",
                    reinterpret_cast<const char *>(sending.data),
                    sending.size,
                    finalCapture);

                if (finalCapture)
                {
                    Serial.println(
                        ok
                            ? "[CAMERA] Final image uploaded"
                            : "[CAMERA] Final image upload FAILED");
                }
            }
        }
    }
}

bool HttpCameraTransport::post(
    const String &url,
    const char *contentType,
    const char *body,
    size_t length,
    bool finalCapture)
{
    if (http == nullptr)
    {
        esp_http_client_config_t cfg = {};
        cfg.url = url.c_str();
        cfg.method = HTTP_METHOD_POST;
        cfg.timeout_ms = 3000;
        cfg.keep_alive_enable = true;

        http = esp_http_client_init(&cfg);

        if (http == nullptr)
        {
            return false;
        }
    }

    esp_http_client_set_url(http, url.c_str());
    esp_http_client_set_method(http, HTTP_METHOD_POST);
    esp_http_client_set_header(http, "Content-Type", contentType);

    if (finalCapture)
    {
        esp_http_client_set_header(http, "X-Camera-Capture", "final");
    }
    else
    {
        esp_http_client_delete_header(http, "X-Camera-Capture");
    }

    esp_http_client_set_post_field(http, body, static_cast<int>(length));

    const esp_err_t err = esp_http_client_perform(http);
    const int status = err == ESP_OK ? esp_http_client_get_status_code(http) : 0;

    if (err != ESP_OK || status < 200 || status >= 300)
    {
        // Start with a fresh connection next time.
        esp_http_client_cleanup(http);
        http = nullptr;

        // One log line every 5 s at most (preview runs at ~10 fps).
        const uint32_t now = millis();

        if (now - lastErrorLogAt > 5000)
        {
            lastErrorLogAt = now;
            Serial.printf(
                "[CAMERA] Upload to %s failed: %s, HTTP %d "
                "(server running? same Wi-Fi? firewall port open?)\n",
                url.c_str(),
                esp_err_to_name(err),
                status);
        }

        return false;
    }

    return true;
}

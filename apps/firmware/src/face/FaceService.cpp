#include "FaceService.h"

#include <cstring>

#include "esp_heap_caps.h"
#include "esp_log.h"
#include "esp_timer.h"

#include "../camera/CameraService.h"
#include "../config/AppConfig.h"
#include "../camera/HttpCameraTransport.h"

using face_auth::Quality;

namespace
{
constexpr size_t JOB_BUFFER_BYTES = 64 * 1024; // QVGA JPEG q12 is ~3-10 KB
constexpr uint32_t WORKER_STACK = 16 * 1024;
constexpr UBaseType_t WORKER_PRIORITY = 2;
constexpr BaseType_t WORKER_CORE = 0;    // loop() runs on core 1
constexpr uint32_t FINAL_HOLD_MS = 1200; // keep the analysed frame on screen
constexpr TickType_t LOCK_WAIT = pdMS_TO_TICKS(3000);
} // namespace

FaceService::FaceService(CameraService &camera, HttpCameraTransport &transport) : camera(camera), transport(transport)
{
    limits.min_face_px = AppConfig::Face::MIN_FACE_PX;
    limits.max_face_px = AppConfig::Face::MAX_FACE_PX;
    limits.min_brightness = AppConfig::Face::MIN_BRIGHTNESS;
    limits.max_brightness = AppConfig::Face::MAX_BRIGHTNESS;
    limits.min_sharpness = AppConfig::Face::MIN_SHARPNESS;
}

bool FaceService::begin(bool cameraReady)
{
    if (!cameraReady)
    {
        Serial.println("[FACE] Camera not ready: face verification unavailable");
        return false;
    }
    // The model runs on core 0 while loop() writes binary frames to the same
    // UART: keep ESP-DL's informational logs out of that stream.
    esp_log_level_set("dl::Model", ESP_LOG_ERROR);

    const esp_err_t err = auth.begin(AppConfig::Face::PARTITION, AppConfig::Face::NAMESPACE);
    jobs = xQueueCreate(1, sizeof(Job));
    results = xQueueCreate(1, sizeof(JobResult));
    authLock = xSemaphoreCreateMutex();
    jobBuffer = static_cast<uint8_t *>(heap_caps_malloc(JOB_BUFFER_BYTES, MALLOC_CAP_SPIRAM));
    const bool started = err == ESP_OK && jobs && results && authLock && jobBuffer &&
                         xTaskCreatePinnedToCore(workerMain, "face_ai", WORKER_STACK, this, WORKER_PRIORITY, nullptr,
                                                 WORKER_CORE) == pdPASS;
    available = started;
    Serial.printf("[FACE] Model %s (%s), threshold %.3f, auto capture %s, AI task on core %d\n",
                  available ? "ready" : "FAILED", esp_err_to_name(err), AppConfig::Face::THRESHOLD,
                  AppConfig::Face::AUTO_CAPTURE ? "on" : "off", static_cast<int>(WORKER_CORE));
    return available;
}

const char *FaceService::hint(Quality quality)
{
    switch (quality)
    {
    case Quality::Ok:
        return "Hold still";
    case Quality::DecodeError:
        return "Cam error";
    case Quality::NoFace:
        return "Look here";
    case Quality::MultipleFaces:
        return "Only 1 face";
    case Quality::TooSmall:
        return "Move closer";
    case Quality::TooLarge:
        return "Move back";
    case Quality::OffCenter:
        return "Center face";
    case Quality::TooDark:
        return "More light";
    case Quality::TooBright:
        return "Too bright";
    case Quality::Blurry:
        return "Hold still";
    }
    return "Look here";
}

// ---------------------------------------------------------------- AI task

void FaceService::workerMain(void *arg)
{
    auto *self = static_cast<FaceService *>(arg);
    Job job;
    JobResult result;
    for (;;)
    {
        if (xQueueReceive(self->jobs, &job, portMAX_DELAY) != pdTRUE)
        {
            continue;
        }
        xSemaphoreTake(self->authLock, portMAX_DELAY);
        self->runJob(job, result);
        xSemaphoreGive(self->authLock);
        xQueueSend(self->results, &result, portMAX_DELAY);
    }
}

// Runs on the AI task only; never prints (loop() owns the UART).
void FaceService::runJob(const Job &job, JobResult &out)
{
    const int64_t started = esp_timer_get_time();
    out.type = job.type;
    out.session = job.session;
    out.inspection = face_auth::Inspection{Quality::DecodeError, 0, {0, 0, 0, 0}, 0.0f, 0.0f, 0, 0};
    out.result = face_auth::Result{face_auth::Status::Error, 0.0f, 0};

    switch (job.type)
    {
    case JobType::Inspect:
        out.inspection = auth.inspect(jobBuffer, job.length, limits);
        break;
    case JobType::CaptureKept:
        out.result = job.action == Action::Verify ? auth.verify_inspected(job.uid, AppConfig::Face::THRESHOLD)
                                                  : auth.enroll_inspected(job.uid, job.sample);
        break;
    case JobType::CaptureFrame:
        out.result = job.action == Action::Verify
                         ? auth.verify(jobBuffer, job.length, job.uid, AppConfig::Face::THRESHOLD)
                         : auth.enroll(jobBuffer, job.length, job.uid, job.sample);
        break;
    }
    out.ms = static_cast<uint32_t>((esp_timer_get_time() - started) / 1000);
}

// ---------------------------------------------------------------- loop side

bool FaceService::copyFrame(const uint8_t *data, size_t size)
{
    if (data == nullptr || size == 0 || size > JOB_BUFFER_BYTES)
    {
        return false;
    }
    memcpy(jobBuffer, data, size);
    jobLength = size;
    return true;
}

bool FaceService::submit(JobType type, size_t length)
{
    Job job{};
    job.type = type;
    job.action = sessionAction;
    job.session = session;
    job.length = length;
    job.sample = sessionSample;
    strncpy(job.uid, sessionUid.c_str(), sizeof(job.uid) - 1);
    if (xQueueSend(jobs, &job, 0) != pdTRUE)
    {
        return false;
    }
    busy = true;
    return true;
}

void FaceService::startSession(Action action, const String &uid, unsigned sample)
{
    ++session; // results of an earlier session are ignored
    active = true;
    sessionAction = action;
    sessionUid = uid;
    sessionSample = sample;
    manualPending = false;
    goodStreak = 0;
    haveQuality = false;
    lastPreviewAt = 0;
    transport.sendState("STREAMING");
}

void FaceService::stopSession()
{
    if (!active)
    {
        return;
    }
    ++session;
    active = false;
    manualPending = false;
    goodStreak = 0;
    transport.sendState("STOPPED");
}

FaceService::Poll FaceService::poll(bool allowAuto)
{
    Poll out;
    if (!active || !available)
    {
        return out;
    }

    // 1. Result from the AI task.
    JobResult done;
    if (xQueueReceive(results, &done, 0) == pdTRUE)
    {
        busy = false;
        if (done.session == session && done.type == JobType::Inspect)
        {
            const face_auth::Inspection &in = done.inspection;
            out.quality = in.quality;
            out.hintChanged = !haveQuality || in.quality != lastQuality;
            if (out.hintChanged)
            {
                Serial.printf("[FACE] hint=%s quality=%s faces=%u width=%d bright=%.0f sharp=%.0f "
                              "decode_ms=%lu detect_ms=%lu\n",
                              hint(in.quality), face_auth::to_string(in.quality), in.faces, in.box[2] - in.box[0],
                              in.brightness, in.sharpness, static_cast<unsigned long>(in.decode_ms),
                              static_cast<unsigned long>(in.detect_ms));
            }
            haveQuality = true;
            lastQuality = in.quality;
            goodStreak = in.quality == Quality::Ok ? goodStreak + 1 : 0;

            if (allowAuto && AppConfig::Face::AUTO_CAPTURE && goodStreak >= AppConfig::Face::AUTO_STABLE_FRAMES)
            {
                // jobBuffer still holds this frame's JPEG; the AI task keeps its
                // decoded image, so only the embedding is left to compute.
                Serial.printf("[FACE] auto capture: width=%d bright=%.0f sharp=%.0f decode_ms=%lu detect_ms=%lu\n",
                              in.box[2] - in.box[0], in.brightness, in.sharpness,
                              static_cast<unsigned long>(in.decode_ms), static_cast<unsigned long>(in.detect_ms));
                transport.sendState("CAPTURING");
                transport.send(jobBuffer, jobLength, true);
                lastPreviewAt = millis() + FINAL_HOLD_MS;
                goodStreak = 0;
                out.captureStarted = submit(JobType::CaptureKept, jobLength);
                out.automatic = true;
            }
        }
        else if (done.session == session)
        {
            out.done = true;
            out.automatic = done.type == JobType::CaptureKept;
            out.result = done.result;
            haveQuality = false; // show the next hint again after a capture
            Serial.printf("[FACE] %s%s uid=%s status=%s faces=%u score=%.3f ai_ms=%lu\n",
                          sessionAction == Action::Verify ? "verify" : "enroll", out.automatic ? "(auto)" : "",
                          sessionUid.c_str(), face_auth::to_string(done.result.status), done.result.faces,
                          done.result.score, static_cast<unsigned long>(done.ms));
        }
        if (out.done || out.captureStarted)
        {
            return out;
        }
    }

    // 2. Manual capture: a fresh frame, taken when the AI task is free.
    if (manualPending && !busy)
    {
        manualPending = false;
        camera.capture(); // drop the frame queued before the request
        camera.release();
        const CameraFrame frame = camera.capture();
        if (copyFrame(frame.data, frame.size))
        {
            transport.sendState("CAPTURING");
            transport.send(frame.data, frame.size, true);
            lastPreviewAt = millis() + FINAL_HOLD_MS;
            goodStreak = 0;
            out.captureStarted = submit(JobType::CaptureFrame, jobLength);
        }
        camera.release();
        return out;
    }

    // 3. Preview frame; also rated when the AI task is idle.
    const uint32_t now = millis();
    if (static_cast<int32_t>(now - lastPreviewAt) < static_cast<int32_t>(AppConfig::Face::PREVIEW_INTERVAL_MS))
    {
        return out;
    }
    lastPreviewAt = now;
    const CameraFrame frame = camera.capture();
    if (frame.data != nullptr)
    {
        transport.send(frame.data, frame.size, false);
        if (!busy && AppConfig::Face::AUTO_CAPTURE && copyFrame(frame.data, frame.size))
        {
            submit(JobType::Inspect, jobLength);
        }
    }
    camera.release();
    return out;
}

unsigned FaceService::samples(const String &uid)
{
    if (!available || xSemaphoreTake(authLock, LOCK_WAIT) != pdTRUE)
    {
        return 0;
    }
    const unsigned count = auth.sample_count(uid.c_str());
    xSemaphoreGive(authLock);
    return count;
}

void FaceService::trim(const String &uid, unsigned keep)
{
    if (!available || keep >= face_auth::FaceAuth::kMaxSamples || xSemaphoreTake(authLock, LOCK_WAIT) != pdTRUE)
    {
        return;
    }
    auth.erase(uid.c_str(), keep);
    xSemaphoreGive(authLock);
}

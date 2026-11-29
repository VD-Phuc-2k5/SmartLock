#pragma once

#include <Arduino.h>

#include "freertos/FreeRTOS.h"
#include "freertos/queue.h"
#include "freertos/semphr.h"

#include "face_auth.hpp"

class CameraService;
class HttpCameraTransport;

// Glue between the lock's camera and the on-device face model (edge-ai
// face_auth component). Faces are stored per card UID: verification is 1:1
// against the card that was just accepted by the server.
//
// The model runs in its own FreeRTOS task on core 0 ("face_ai"); loop() stays
// on core 1 and keeps streaming preview frames and scanning the keypad while a
// frame is analysed. A face step is a session: startSession() begins the
// preview; poll() (every loop) sends preview frames, hands frames to the AI
// task for rating, starts the capture automatically once AUTO_STABLE_FRAMES
// good frames came in a row (or on requestCapture()), and reports the result.
// The analysed frame is uploaded as the final capture for the web page.
class FaceService
{
  public:
    enum class Action : uint8_t
    {
        Verify,
        Enroll,
    };

    struct Poll
    {
        bool hintChanged = false; // the quality hint differs from the last rated frame
        face_auth::Quality quality = face_auth::Quality::NoFace;
        bool captureStarted = false; // a capture was handed to the AI task this call
        bool done = false;           // a capture finished: see result
        bool automatic = false;      // the finished capture was automatic
        face_auth::Result result{face_auth::Status::Error, 0.0f, 0};
    };

    FaceService(CameraService &camera, HttpCameraTransport &transport);

    bool begin(bool cameraReady);
    bool ready() const
    {
        return available;
    }

    void startSession(Action action, const String &uid, unsigned sample = 0);
    void setSample(unsigned sample)
    {
        sessionSample = sample;
    }
    void stopSession();
    // Manual capture ('#' or web): taken on the next poll() when the AI task is free.
    void requestCapture()
    {
        manualPending = true;
    }
    // allowAuto=false keeps previewing and rating without capturing.
    Poll poll(bool allowAuto = true);

    unsigned samples(const String &uid);
    // Removes samples with index >= keep (left over from an earlier, larger enrollment).
    void trim(const String &uid, unsigned keep);

    // Short user hint for a quality result (fits the 16-character LCD with a prefix).
    static const char *hint(face_auth::Quality quality);

  private:
    enum class JobType : uint8_t
    {
        Inspect,      // rate jobBuffer, keep the decoded frame when it is good
        CaptureKept,  // verify/enroll the frame kept by the last Inspect
        CaptureFrame, // full pipeline on jobBuffer (manual capture)
    };

    struct Job
    {
        JobType type;
        Action action;
        uint32_t session;
        size_t length;
        unsigned sample;
        char uid[32];
    };

    struct JobResult
    {
        JobType type;
        uint32_t session;
        face_auth::Inspection inspection;
        face_auth::Result result;
        uint32_t ms;
    };

    static void workerMain(void *arg);
    void runJob(const Job &job, JobResult &out);
    bool submit(JobType type, size_t length);
    bool copyFrame(const uint8_t *data, size_t size);

    CameraService &camera;
    HttpCameraTransport &transport;
    face_auth::FaceAuth auth;
    face_auth::QualityLimits limits;
    bool available = false;

    QueueHandle_t jobs = nullptr;
    QueueHandle_t results = nullptr;
    SemaphoreHandle_t authLock = nullptr;
    uint8_t *jobBuffer = nullptr; // JPEG handed to the AI task (PSRAM)
    size_t jobLength = 0;

    bool active = false;
    Action sessionAction = Action::Verify;
    String sessionUid;
    unsigned sessionSample = 0;
    uint32_t session = 0;
    bool busy = false;
    bool manualPending = false;
    uint32_t lastPreviewAt = 0;
    uint8_t goodStreak = 0;
    bool haveQuality = false;
    face_auth::Quality lastQuality = face_auth::Quality::NoFace;
};

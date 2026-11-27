#include "FaceService.h"

#include "../camera/CameraService.h"
#include "../config/AppConfig.h"
#include "../serial/SerialCameraTransport.h"

namespace
{
    void logResult(const char *action, const String &uid, const face_auth::Result &result, uint32_t ms)
    {
        Serial.printf("[FACE] %s uid=%s status=%s faces=%u score=%.3f time_ms=%lu\n",
                      action, uid.c_str(), face_auth::to_string(result.status), result.faces,
                      result.score, static_cast<unsigned long>(ms));
    }
}

FaceService::FaceService(CameraService &camera, SerialCameraTransport &transport)
    : camera(camera), transport(transport)
{
}

bool FaceService::begin(bool cameraReady)
{
    if (!cameraReady)
    {
        Serial.println("[FACE] Camera not ready: face verification unavailable");
        return false;
    }
    const esp_err_t err = auth.begin(AppConfig::Face::PARTITION, AppConfig::Face::NAMESPACE);
    available = err == ESP_OK;
    Serial.printf("[FACE] Model %s (%s), threshold %.3f\n",
                  available ? "ready" : "FAILED", esp_err_to_name(err), AppConfig::Face::THRESHOLD);
    return available;
}

void FaceService::startPreview()
{
    previewing = true;
    lastPreviewAt = 0;
    Serial.println("@CAMSTATE\tSTREAMING");
}

void FaceService::stopPreview()
{
    if (previewing)
    {
        previewing = false;
        Serial.println("@CAMSTATE\tSTOPPED");
    }
}

void FaceService::preview()
{
    const uint32_t now = millis();
    if (!previewing || now - lastPreviewAt < AppConfig::Face::PREVIEW_INTERVAL_MS)
    {
        return;
    }
    lastPreviewAt = now;
    const CameraFrame frame = camera.capture();
    if (frame.data != nullptr)
    {
        transport.send(frame.data, frame.size, false);
    }
    camera.release();
}

template <typename Analyse>
face_auth::Result FaceService::analyseFresh(const char *action, const String &uid, Analyse analyse)
{
    if (!available)
    {
        return {face_auth::Status::Error, 0.0f, 0};
    }
    // The driver keeps two framebuffers (GRAB_LATEST); drop one so the analysed
    // image is taken after the request rather than before it.
    camera.capture();
    camera.release();

    const uint32_t started = millis();
    const CameraFrame frame = camera.capture();
    face_auth::Result result{face_auth::Status::Error, 0.0f, 0};
    if (frame.data != nullptr)
    {
        result = analyse(frame);
        Serial.println("@CAMSTATE\tCAPTURING");
        transport.send(frame.data, frame.size, true); // the exact frame the model saw
    }
    camera.release();
    logResult(action, uid, result, millis() - started);
    lastPreviewAt = millis(); // keep the analysed frame on screen for one interval
    return result;
}

face_auth::Result FaceService::verify(const String &uid)
{
    return analyseFresh("verify", uid, [&](const CameraFrame &frame)
                        { return auth.verify(frame.data, frame.size, uid.c_str(), AppConfig::Face::THRESHOLD); });
}

face_auth::Result FaceService::enroll(const String &uid, unsigned sample)
{
    return analyseFresh("enroll", uid, [&](const CameraFrame &frame)
                        { return auth.enroll(frame.data, frame.size, uid.c_str(), sample); });
}

unsigned FaceService::samples(const String &uid)
{
    return available ? auth.sample_count(uid.c_str()) : 0;
}

void FaceService::trim(const String &uid, unsigned keep)
{
    if (available && keep < face_auth::FaceAuth::kMaxSamples)
    {
        auth.erase(uid.c_str(), keep);
    }
}

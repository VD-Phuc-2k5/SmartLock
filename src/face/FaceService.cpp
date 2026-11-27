#include "FaceService.h"

#include "../camera/CameraService.h"
#include "../config/AppConfig.h"
#include "../serial/SerialCameraTransport.h"

using face_auth::Quality;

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
    const esp_err_t err = auth.begin(AppConfig::Face::PARTITION, AppConfig::Face::NAMESPACE);
    available = err == ESP_OK;
    Serial.printf("[FACE] Model %s (%s), threshold %.3f, auto capture %s\n",
                  available ? "ready" : "FAILED", esp_err_to_name(err), AppConfig::Face::THRESHOLD,
                  AppConfig::Face::AUTO_CAPTURE ? "on" : "off");
    return available;
}

const char *FaceService::hint(Quality quality)
{
    switch (quality)
    {
    case Quality::Ok: return "Hold still";
    case Quality::DecodeError: return "Cam error";
    case Quality::NoFace: return "Look here";
    case Quality::MultipleFaces: return "Only 1 face";
    case Quality::TooSmall: return "Move closer";
    case Quality::TooLarge: return "Move back";
    case Quality::OffCenter: return "Center face";
    case Quality::TooDark: return "More light";
    case Quality::TooBright: return "Too bright";
    case Quality::Blurry: return "Hold still";
    }
    return "Look here";
}

void FaceService::resetAuto()
{
    goodStreak = 0;
    haveQuality = false;
    auth.drop_inspected();
}

void FaceService::startPreview()
{
    previewing = true;
    lastPreviewAt = 0;
    resetAuto();
    Serial.println("@CAMSTATE\tSTREAMING");
}

void FaceService::stopPreview()
{
    resetAuto();
    if (previewing)
    {
        previewing = false;
        Serial.println("@CAMSTATE\tSTOPPED");
    }
}

FaceService::Poll FaceService::poll(bool allowAuto)
{
    Poll out;
    const uint32_t now = millis();
    if (!previewing || now - lastPreviewAt < AppConfig::Face::PREVIEW_INTERVAL_MS)
    {
        return out;
    }
    lastPreviewAt = now;
    const CameraFrame frame = camera.capture();
    if (frame.data == nullptr)
    {
        camera.release();
        return out;
    }
    out.frame = true;

    if (!AppConfig::Face::AUTO_CAPTURE || !available)
    {
        transport.send(frame.data, frame.size, false);
        camera.release();
        return out;
    }

    const face_auth::Inspection inspection = auth.inspect(frame.data, frame.size, limits);
    out.quality = inspection.quality;
    out.hintChanged = !haveQuality || inspection.quality != lastQuality;
    if (out.hintChanged)
    {
        Serial.printf("[FACE] hint=%s quality=%s faces=%u width=%d bright=%.0f sharp=%.0f\n",
                      hint(inspection.quality), face_auth::to_string(inspection.quality), inspection.faces,
                      inspection.box[2] - inspection.box[0], inspection.brightness, inspection.sharpness);
    }
    haveQuality = true;
    lastQuality = inspection.quality;

    goodStreak = inspection.quality == Quality::Ok ? goodStreak + 1 : 0;
    out.ready = allowAuto && goodStreak >= AppConfig::Face::AUTO_STABLE_FRAMES && auth.has_inspected();
    if (out.ready)
    {
        Serial.printf("[FACE] auto capture: width=%d bright=%.0f sharp=%.0f\n",
                      inspection.box[2] - inspection.box[0], inspection.brightness, inspection.sharpness);
        Serial.println("@CAMSTATE\tCAPTURING");
        transport.send(frame.data, frame.size, true); // the exact frame the model will embed
    }
    else
    {
        transport.send(frame.data, frame.size, false);
        if (!allowAuto)
        {
            auth.drop_inspected();
        }
    }
    camera.release();
    return out;
}

face_auth::Result FaceService::verifyReady(const String &uid)
{
    const uint32_t started = millis();
    const face_auth::Result result = auth.verify_inspected(uid.c_str(), AppConfig::Face::THRESHOLD);
    logResult("verify(auto)", uid, result, millis() - started);
    resetAuto();
    lastPreviewAt = millis(); // keep the analysed frame on screen for one interval
    return result;
}

face_auth::Result FaceService::enrollReady(const String &uid, unsigned sample)
{
    const uint32_t started = millis();
    const face_auth::Result result = auth.enroll_inspected(uid.c_str(), sample);
    logResult("enroll(auto)", uid, result, millis() - started);
    resetAuto();
    lastPreviewAt = millis();
    return result;
}

template <typename Analyse>
face_auth::Result FaceService::analyseFresh(const char *action, const String &uid, Analyse analyse)
{
    resetAuto();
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

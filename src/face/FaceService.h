#pragma once

#include <Arduino.h>

#include "face_auth.hpp"

class CameraService;
class SerialCameraTransport;

// Glue between the lock's camera and the on-device face model (edge-ai
// face_auth component). Faces are stored per card UID: verification is 1:1
// against the card that was just accepted by the server.
//
// While a face step waits, poll() streams preview frames over the @CAM channel
// and (auto capture) rates each one: one face, size, centred, brightness,
// sharpness. After AUTO_STABLE_FRAMES good frames in a row it reports `ready`
// and keeps that frame, which verifyReady()/enrollReady() then embed without
// running the detector again. verify()/enroll() are the manual ('#') path.
// The analysed frame is always sent as a FINAL capture for the web page.
class FaceService
{
public:
    struct Poll
    {
        bool frame = false;        // a preview frame was taken this call
        bool ready = false;        // auto capture: a good frame is held
        bool hintChanged = false;  // the quality hint differs from the last frame
        face_auth::Quality quality = face_auth::Quality::NoFace;
    };

    FaceService(CameraService &camera, SerialCameraTransport &transport);

    bool begin(bool cameraReady);
    bool ready() const { return available; }

    void startPreview();
    // Call every loop. allowAuto=false keeps previewing without capturing
    // (e.g. while the user changes pose between enrollment samples).
    Poll poll(bool allowAuto = true);
    void stopPreview();

    face_auth::Result verifyReady(const String &uid);
    face_auth::Result enrollReady(const String &uid, unsigned sample);
    face_auth::Result verify(const String &uid);
    face_auth::Result enroll(const String &uid, unsigned sample);
    unsigned samples(const String &uid);
    // Removes samples with index >= keep (left over from an earlier, larger enrollment).
    void trim(const String &uid, unsigned keep);

    // Short user hint for a quality result (fits the 16-character LCD with a prefix).
    static const char *hint(face_auth::Quality quality);

private:
    template <typename Analyse>
    face_auth::Result analyseFresh(const char *action, const String &uid, Analyse analyse);
    void resetAuto();

    CameraService &camera;
    SerialCameraTransport &transport;
    face_auth::FaceAuth auth;
    face_auth::QualityLimits limits;
    bool available = false;
    bool previewing = false;
    uint32_t lastPreviewAt = 0;
    uint8_t goodStreak = 0;
    bool haveQuality = false;
    face_auth::Quality lastQuality = face_auth::Quality::NoFace;
};

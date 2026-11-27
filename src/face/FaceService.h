#pragma once

#include <Arduino.h>

#include "face_auth.hpp"

class CameraService;
class SerialCameraTransport;

// Glue between the lock's camera and the on-device face model (edge-ai
// face_auth component). Faces are stored per card UID: verification is 1:1
// against the card that was just accepted by the server.
//
// While a face step waits for the user, preview() streams frames over the same
// @CAM channel as key B; verify()/enroll() analyse one fresh frame and send that
// exact frame as a FINAL capture, so the web page shows what the model saw.
class FaceService
{
public:
    FaceService(CameraService &camera, SerialCameraTransport &transport);

    bool begin(bool cameraReady);
    bool ready() const { return available; }

    void startPreview();
    void preview(); // call every loop; sends a frame every PREVIEW_INTERVAL_MS
    void stopPreview();

    face_auth::Result verify(const String &uid);
    face_auth::Result enroll(const String &uid, unsigned sample);
    unsigned samples(const String &uid);
    // Removes samples with index >= keep (left over from an earlier, larger enrollment).
    void trim(const String &uid, unsigned keep);

private:
    template <typename Analyse>
    face_auth::Result analyseFresh(const char *action, const String &uid, Analyse analyse);

    CameraService &camera;
    SerialCameraTransport &transport;
    face_auth::FaceAuth auth;
    bool available = false;
    bool previewing = false;
    uint32_t lastPreviewAt = 0;
};

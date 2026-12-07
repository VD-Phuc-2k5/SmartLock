"""Run with WEBRTC_PYTHON -m unittest discover -s apps/server -p 'test_*.py'."""

import importlib.util
import unittest
from pathlib import Path
from unittest.mock import patch

spec = importlib.util.spec_from_file_location(
    "webrtc_camera", Path(__file__).with_name("webrtc-camera.py")
)
camera = importlib.util.module_from_spec(spec)
spec.loader.exec_module(camera)


class CameraTimingTest(unittest.IsolatedAsyncioTestCase):
    async def test_jpeg_keeps_its_source_resolution(self):
        encoder = camera.av.CodecContext.create("mjpeg", "w")
        encoder.width = 800
        encoder.height = 600
        encoder.pix_fmt = "yuvj420p"
        source = camera.av.VideoFrame(800, 600, "yuvj420p")
        for plane in source.planes:
            plane.update(bytes([128]) * plane.buffer_size)
        jpeg = b"".join(bytes(packet) for packet in encoder.encode(source) + encoder.encode(None))

        track = camera.CameraVideoTrack()
        try:
            with patch.object(camera, "latest_jpeg", jpeg):
                decoded = await track.recv()
            self.assertEqual((decoded.width, decoded.height), (800, 600))
        finally:
            track.stop()

    async def test_rtp_timestamps_match_ten_fps_and_skip_delayed_frames(self):
        clock = [100.0]

        async def sleep(delay):
            clock[0] += delay

        camera.latest_jpeg = None
        track = camera.CameraVideoTrack()
        try:
            with (
                patch.object(camera.time, "monotonic", side_effect=lambda: clock[0]),
                patch.object(camera.asyncio, "sleep", side_effect=sleep),
            ):
                first = await track.recv()
                second = await track.recv()
                self.assertEqual(first.pts, 0)
                self.assertEqual(second.pts, 9000)
                self.assertAlmostEqual(float(second.time_base), 1 / 90_000)
                self.assertEqual((second.width, second.height), (640, 480))

                # A stalled producer resumes at wall time rather than sending
                # a burst of frames with old timestamps.
                clock[0] += 0.35
                delayed = await track.recv()
                following = await track.recv()
                self.assertEqual(delayed.pts, 40500)
                self.assertEqual(following.pts, 45000)
        finally:
            track.stop()

#!/usr/bin/env sh
# Chạy webrtc-camera.py bằng Python của dev shell (có aiortc).
# Chưa ở trong nix develop/direnv thì tự vào.
cd "$(dirname "$0")" || exit 1
if [ -z "$WEBRTC_PYTHON" ]; then
  exec nix develop ../.. --command sh -c 'exec "$WEBRTC_PYTHON" webrtc-camera.py'
fi
exec "$WEBRTC_PYTHON" webrtc-camera.py

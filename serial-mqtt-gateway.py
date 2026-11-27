import argparse
import os
import sys
import json
import time
import threading
from typing import Optional

import serial
import paho.mqtt.client as mqtt
import urllib.request


# ============================================================
# CONFIG
# ============================================================

# Defaults can be overridden with environment variables or command-line options
# (see parse_args). The baud rate must match CONFIG_SMARTLOCK_SERIAL_BAUD in the
# firmware; the API URL must match HTTP_PORT of server/ (default 3000).

SERIAL_PORT = os.environ.get("SMARTLOCK_SERIAL_PORT")  # None -> auto-detect
SERIAL_BAUDRATE = int(os.environ.get("SMARTLOCK_SERIAL_BAUD", "2000000"))

MQTT_HOST = os.environ.get("SMARTLOCK_MQTT_HOST", "127.0.0.1")
MQTT_PORT = int(os.environ.get("SMARTLOCK_MQTT_PORT", "1883"))
MQTT_TOPIC = "smartlock/#"

API_URL = os.environ.get("SMARTLOCK_API_URL", "http://127.0.0.1:3000").rstrip("/")
CAMERA_URL = f"{API_URL}/api/camera/frame"
CAMERA_STATE_URL = f"{API_URL}/api/camera/state"

# USB-UART bridges seen on ESP32 boards: WCH CH34x, Silicon Labs CP210x, Espressif.
KNOWN_USB_VIDS = {0x1A86, 0x10C4, 0x303A}

SERIAL_TIMEOUT = 1.0

CAMERA_HEADER = b"@CAM\t"


# ============================================================
# GLOBALS
# ============================================================

serial_port: Optional[serial.Serial] = None

serial_write_lock = threading.Lock()

running = True


# ============================================================
# MQTT
# ============================================================

def on_mqtt_connect(
    client,
    userdata,
    flags,
    reason_code,
    properties=None,
):
    print(
        f"[MQTT] Connected: {reason_code}",
        flush=True,
    )

    client.subscribe(
        MQTT_TOPIC
    )

    print(
        f"[MQTT] Subscribed: {MQTT_TOPIC}",
        flush=True,
    )


def on_mqtt_disconnect(
    client,
    userdata,
    disconnect_flags,
    reason_code,
    properties=None,
):
    print(
        f"[MQTT] Disconnected: {reason_code}",
        flush=True,
    )


def on_mqtt_message(
    client,
    userdata,
    message,
):
    topic = message.topic
    payload = message.payload

    try:
        text = payload.decode(
            "utf-8"
        )
    except UnicodeDecodeError:
        print(
            f"[MQTT] Ignoring binary message: {topic}",
            flush=True,
        )
        return

    send_serial_message(
        topic,
        text,
    )


# ============================================================
# SERIAL WRITE
# ============================================================

def send_serial_message(
    topic: str,
    payload: str,
):
    global serial_port

    if serial_port is None:
        return

    line = (
        "@MSG\t"
        + topic
        + "\t"
        + payload
        + "\n"
    ).encode("utf-8")

    try:
        with serial_write_lock:
            serial_port.write(line)
            serial_port.flush()

    except serial.SerialException as exc:
        print(
            f"[SERIAL] Write error: {exc}",
            flush=True,
        )


# ============================================================
# SERIAL READ HELPERS
# ============================================================

def read_exactly(
    ser: serial.Serial,
    size: int,
) -> Optional[bytes]:
    """
    Read exactly `size` bytes from Serial.

    Returns:
        bytes  -> complete frame
        None   -> serial disconnected/error
    """

    if size <= 0:
        return None

    data = bytearray()

    while len(data) < size and running:
        try:
            chunk = ser.read(
                size - len(data)
            )

        except serial.SerialException as exc:
            print(
                f"[SERIAL] Read error: {exc}",
                flush=True,
            )
            return None

        if not chunk:
            continue

        data.extend(chunk)

    if len(data) != size:
        return None

    return bytes(data)


def read_line(
    ser: serial.Serial,
) -> Optional[bytes]:
    try:
        line = ser.readline()

    except serial.SerialException as exc:
        print(
            f"[SERIAL] Read error: {exc}",
            flush=True,
        )
        return None

    if not line:
        return None

    return line.rstrip(
        b"\r\n"
    )


# ============================================================
# CAMERA
# ============================================================

def upload_camera_frame(
    frame: bytes,
    final_capture: bool = False,
) -> bool:
    if not frame:
        print(
            "[CAMERA] Empty frame",
            flush=True,
        )
        return False

    print(
        f"[CAMERA] Uploading "
        f"{len(frame)} bytes to NestJS...",
        flush=True,
    )

    request = urllib.request.Request(
        CAMERA_URL,
        data=frame,
        method="POST",
        headers={
            "Content-Type": "image/jpeg",
            "Content-Length": str(len(frame)),
            "X-Camera-Capture": "final" if final_capture else "preview",
        },
    )

    try:
        with urllib.request.urlopen(
            request,
            timeout=10,
        ) as response:

            status = response.status

            body = response.read().decode(
                "utf-8",
                errors="replace",
            )

            print(
                f"[CAMERA] HTTP status: {status}",
                flush=True,
            )

            if body:
                print(
                    f"[CAMERA] Server response: {body}",
                    flush=True,
                )

            if 200 <= status < 300:
                print(
                    "[CAMERA] Upload OK",
                    flush=True,
                )
                return True

            print(
                "[CAMERA] Upload FAILED",
                flush=True,
            )

            return False

    except Exception as exc:
        print(
            f"[CAMERA] HTTP error: {exc}",
            flush=True,
        )
        return False


def post_camera_state(state: str) -> None:
    payload = json.dumps({"state": state}).encode("utf-8")
    request = urllib.request.Request(
        CAMERA_STATE_URL,
        data=payload,
        method="POST",
        headers={"Content-Type": "application/json"},
    )

    try:
        with urllib.request.urlopen(request, timeout=3) as response:
            print(f"[CAMERA] State {state}: HTTP {response.status}", flush=True)
    except Exception as exc:
        print(f"[CAMERA] State update failed: {exc}", flush=True)


def handle_camera(
    ser: serial.Serial,
    header: bytes,
):
    """
    Protocol:

        @CAM\\t<size>\\n
        <binary JPEG bytes>
    """

    try:
        header_parts = header[
            len(CAMERA_HEADER):
        ].decode("ascii").strip().split("\t")

        size = int(header_parts[0])
        final_capture = len(header_parts) > 1 and header_parts[1] == "FINAL"

    except (
        UnicodeDecodeError,
        ValueError,
    ):
        print(
            f"[CAMERA] Invalid header: "
            f"{header!r}",
            flush=True,
        )
        return

    if size <= 0:
        print(
            f"[CAMERA] Invalid frame size: {size}",
            flush=True,
        )
        return

    # Safety limit.
    # Current OV2640 frame is only a few KB.
    if size > 1024 * 1024:
        print(
            f"[CAMERA] Frame too large: "
            f"{size} bytes",
            flush=True,
        )
        return

    print(
        f"[CAMERA] Receiving {size} bytes...",
        flush=True,
    )

    frame = read_exactly(
        ser,
        size,
    )

    if frame is None:
        print(
            "[CAMERA] Failed to receive complete frame",
            flush=True,
        )
        return

    print(
        f"[CAMERA] Received {len(frame)} bytes",
        flush=True,
    )

    # Basic JPEG validation.
    if not (
        frame.startswith(b"\xff\xd8")
        and frame.endswith(b"\xff\xd9")
    ):
        print(
            "[CAMERA] WARNING: invalid JPEG markers",
            flush=True,
        )

    uploaded = upload_camera_frame(
        frame,
        final_capture=final_capture,
    )

    if final_capture:
        post_camera_state("STOPPED" if uploaded else "ERROR")


# ============================================================
# SERIAL MESSAGE
# ============================================================

def handle_serial_line(
    ser: serial.Serial,
    line: bytes,
    mqtt_client,
):
    """
    Supported serial protocols:

        @PUB\\t<topic>\\t<payload>
        @CAM\\t<size>
    """

    if line.startswith(
        CAMERA_HEADER
    ):
        handle_camera(
            ser,
            line,
        )
        return

    if line.startswith(b"@CAMSTATE\t"):
        try:
            state = line.split(b"\t", 1)[1].decode("ascii").strip()
        except (IndexError, UnicodeDecodeError):
            print(f"[CAMERA] Invalid state message: {line!r}", flush=True)
            return

        if state in {"STREAMING", "CAPTURING", "STOPPED", "ERROR"}:
            post_camera_state(state)
        else:
            print(f"[CAMERA] Unknown state: {state}", flush=True)
        return

    if line.startswith(
        b"@PUB\t"
    ):
        parts = line.split(
            b"\t",
            2,
        )

        if len(parts) != 3:
            print(
                f"[SERIAL] Invalid @PUB: "
                f"{line!r}",
                flush=True,
            )
            return

        try:
            topic = parts[1].decode(
                "utf-8"
            )

            payload = parts[2].decode(
                "utf-8"
            )

        except UnicodeDecodeError:
            print(
                "[SERIAL] Invalid UTF-8 @PUB",
                flush=True,
            )
            return

        print(
            f"[SERIAL] PUB "
            f"{topic} -> {payload}",
            flush=True,
        )

        result = mqtt_client.publish(
            topic,
            payload,
        )

        if result.rc != mqtt.MQTT_ERR_SUCCESS:
            print(
                f"[MQTT] Publish failed: "
                f"{result.rc}",
                flush=True,
            )

        return

    # Normal ESP32 debug output.
    try:
        text = line.decode(
            "utf-8",
            errors="replace",
        )

        if text:
            print(
                text,
                flush=True,
            )

    except Exception:
        pass


# ============================================================
# SERIAL LOOP
# ============================================================

def serial_loop(
    mqtt_client,
):
    global serial_port
    global running

    print(
        "[SERIAL] Waiting for ESP32...",
        flush=True,
    )

    while running:
        try:
            if serial_port is None:
                serial_port = serial.Serial(
                    port=SERIAL_PORT,
                    baudrate=SERIAL_BAUDRATE,
                    timeout=SERIAL_TIMEOUT,
                    write_timeout=5,
                )

                print(
                    f"[SERIAL] Connected: "
                    f"{SERIAL_PORT} @ "
                    f"{SERIAL_BAUDRATE}",
                    flush=True,
                )

                # Allow ESP32 USB serial to settle.
                time.sleep(1)

            line = read_line(
                serial_port
            )

            if line is None:
                continue

            handle_serial_line(
                serial_port,
                line,
                mqtt_client,
            )

        except serial.SerialException as exc:
            print(
                f"[SERIAL] Disconnected: {exc}",
                flush=True,
            )

            try:
                if serial_port is not None:
                    serial_port.close()
            except Exception:
                pass

            serial_port = None

            if running:
                time.sleep(2)

        except Exception as exc:
            print(
                f"[SERIAL] Error: {exc}",
                flush=True,
            )

            time.sleep(1)


# ============================================================
# MAIN
# ============================================================

def detect_serial_port() -> Optional[str]:
    from serial.tools import list_ports

    candidates = [
        port.device
        for port in list_ports.comports()
        if port.vid in KNOWN_USB_VIDS
    ]

    if len(candidates) == 1:
        return candidates[0]

    print(
        "[SERIAL] Cannot pick a port automatically "
        f"(found: {candidates or 'none'}); use --port",
        flush=True,
    )
    return None


def parse_args():
    global SERIAL_PORT, SERIAL_BAUDRATE
    global MQTT_HOST, MQTT_PORT
    global CAMERA_URL, CAMERA_STATE_URL

    parser = argparse.ArgumentParser(
        description="Bridge SmartLock USB serial <-> MQTT and camera API"
    )
    parser.add_argument("--port", default=SERIAL_PORT, help="serial port, e.g. COM5 or /dev/ttyUSB0 (default: auto)")
    parser.add_argument("--baud", type=int, default=SERIAL_BAUDRATE)
    parser.add_argument("--mqtt-host", default=MQTT_HOST)
    parser.add_argument("--mqtt-port", type=int, default=MQTT_PORT)
    parser.add_argument("--api-url", default=API_URL, help="TypeScript server base URL")
    args = parser.parse_args()

    SERIAL_PORT = args.port or detect_serial_port()
    SERIAL_BAUDRATE = args.baud
    MQTT_HOST = args.mqtt_host
    MQTT_PORT = args.mqtt_port
    api_url = args.api_url.rstrip("/")
    CAMERA_URL = f"{api_url}/api/camera/frame"
    CAMERA_STATE_URL = f"{api_url}/api/camera/state"

    return SERIAL_PORT is not None


def main():
    global running

    if not parse_args():
        return 2

    print(
        "[GATEWAY] Starting...",
        flush=True,
    )

    # --------------------------------------------------------
    # MQTT
    # --------------------------------------------------------

    mqtt_client = mqtt.Client(
        mqtt.CallbackAPIVersion.VERSION2
    )

    mqtt_client.on_connect = (
        on_mqtt_connect
    )

    mqtt_client.on_disconnect = (
        on_mqtt_disconnect
    )

    mqtt_client.on_message = (
        on_mqtt_message
    )

    print(
        f"[MQTT] Connecting to "
        f"{MQTT_HOST}:{MQTT_PORT}",
        flush=True,
    )

    try:
        mqtt_client.connect(
            MQTT_HOST,
            MQTT_PORT,
            keepalive=60,
        )

    except Exception as exc:
        print(
            f"[MQTT] Connection failed: {exc}",
            flush=True,
        )
        return 1

    mqtt_client.loop_start()

    # --------------------------------------------------------
    # SERIAL
    # --------------------------------------------------------

    try:
        serial_loop(
            mqtt_client
        )

    except KeyboardInterrupt:
        print(
            "\n[GATEWAY] Stopping...",
            flush=True,
        )

    finally:
        running = False

        mqtt_client.loop_stop()

        try:
            mqtt_client.disconnect()
        except Exception:
            pass

        if serial_port is not None:
            try:
                serial_port.close()
            except Exception:
                pass

    print(
        "[GATEWAY] Stopped",
        flush=True,
    )

    return 0


if __name__ == "__main__":
    sys.exit(
        main()
    )
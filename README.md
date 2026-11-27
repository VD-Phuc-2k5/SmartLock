# SmartLock

SmartLock is a connected door-lock system built from ESP32-S3 firmware, an MQTT/OTP/card service, and a Next.js web client.

## Architecture

```text
ESP32-S3 firmware (lock + on-device face AI)
   <-USB serial-> serial-mqtt-gateway.py <-> MQTT broker <-> TypeScript server <-> Next.js client
```

- `src/`: lock application (Arduino API), built by the ESP-IDF project in `main/`.
- `main/`, `CMakeLists.txt`, `sdkconfig.defaults`, `partitions.csv`: ESP-IDF 5.5.2 project
  with Arduino-ESP32 3.3 as a component.
- `edge-ai/` (submodule): face AI, the ESP-IDF component `edge-ai/face-edge/components/face_auth`
  that the firmware links (earlier PC/QEMU experiments: tag `archive/phase1-experiments`).
- `components/MFRC522`: vendored RFID driver (public domain).
- `server/`: MQTT service, card store, OTP service, and email notifiers.
- `client/`: Next.js card-management interface.
- `serial-mqtt-gateway.py`: bridges the board's USB serial to MQTT and the camera API.
- `diagram.json`, `wokwi.toml`: Wokwi simulation. `diagram.json` still shows the older
  breadboard wiring and a servo; the real board uses the pins below.

![SmartLock system diagram](assets/diagram.png)

## Hardware

Board: ESP32-S3 N16R8 (16 MB quad flash, 8 MB octal PSRAM AP_3v3) with a CH343
USB-UART and an OV3660 camera. The pins below are from `src/config/PinConfig.h`
and were checked on the board with a probe firmware (2026-11-27): LCD answers at
I2C `0x27`, MFRC522 reports version `0x92`, and all 16 keypad keys were read.

| Device | GPIO |
| --- | --- |
| Keypad rows R1-R4 | 41, 42, 45, 0 |
| Keypad columns C1-C4 | 48, 47, 20, 19 |
| LCD I2C SDA/SCL | 3, 14 |
| RFID SS / SCK / MISO / MOSI | 40, 39, 46, 38 (RST not connected) |
| Green/red LEDs | 1, 2 |
| Buzzer | 21 |
| Camera | XCLK 15, SIOD 4, SIOC 5, D0-D7 11, 9, 8, 10, 12, 18, 17, 16, VSYNC 6, HREF 7, PCLK 13 |

Notes:

- The servo was removed from the board. `DoorLock` keeps the lock state and the LEDs and
  buzzer show it; a relay or strike can be added in `src/door/DoorLock.cpp`.
- GPIO 0 (keypad row `1 4 7 *`) and GPIO 45/46 are strapping pins: do not hold a key of
  that row while resetting the board.
- GPIO 35-37 are used by the octal PSRAM and 43/44 by the USB-UART; no GPIO is left free.

### RFID

![RFID wiring](assets/rfid.png)

### LCD and OTP

![LCD displaying OTP](assets/otp-lcd.png)

### LEDs and buzzer

![LEDs and buzzer](assets/led-buzzer.png)

### Test Board
![Test board](assets/testboard.png)

## MQTT topics

The default device ID is `esp32-01`. The topic hierarchy is:

```text
smartlock/device/{deviceId}/{resource}/{operation}
```

In MQTT, publishers send messages to a concrete topic name, while subscribers use a topic filter. This project uses the `+` single-level wildcard on the server so one server can handle requests from multiple device IDs. Wildcards are valid for subscriptions, not for publishing.

| Topic | Direction | Publisher | Subscriber | Payload | Purpose |
| --- | --- | --- | --- | --- | --- |
| `smartlock/device/{id}/otp/request` | Device -> server | ESP32 | Server | `1` | Request a new OTP after the master-password flow |
| `smartlock/device/{id}/otp` | Server -> device | Server | ESP32 | 6-digit OTP string | Deliver an OTP to the requesting device |
| `smartlock/device/{id}/card/enroll` | Device -> server | ESP32 | Server | RFID UID string | Add a card to the server card store |
| `smartlock/device/{id}/card/enroll/result` | Server -> device | Server | ESP32 | `ok` or `duplicate` | Report card-enrollment status |
| `smartlock/device/{id}/card/verify` | Device -> server | ESP32 | Server | RFID UID string | Check whether a card is registered |
| `smartlock/device/{id}/card/verify/result` | Server -> device | Server | ESP32 | `valid` or `invalid` | Report card-verification status |

### Subscription filters

The server subscribes using these filters so it can serve any device ID:

```text
smartlock/device/+/otp/request
smartlock/device/+/card/enroll
smartlock/device/+/card/verify
```

The ESP32 subscribes to concrete device-specific result topics. For example, it listens to `smartlock/device/esp32-01/card/verify/result`, not to a wildcard.

### Topic design notes

- Topic levels are separated with `/` and are case-sensitive.
- Keep the device ID in the topic so routing and access control can be device-specific.
- Use exact topics when publishing; do not publish to `+` or `#` filters.
- Keep request and result topics separate so each message has one clear meaning.
- The server extracts `{deviceId}` from the third topic level before issuing OTPs or publishing results.

The topic hierarchy follows the MQTT topic and wildcard guidance from [HiveMQ MQTT Essentials: Topics, Wildcards, and Best Practices](https://www.hivemq.com/blog/mqtt-essentials-part-5-mqtt-topics-best-practices/).

## Firmware

The firmware is an ESP-IDF 5.5.2 project at the repository root. Arduino-ESP32 3.3, ESP-DL
and the camera driver are fetched by the IDF component manager (versions pinned in
`dependencies.lock`). PlatformIO is no longer used: the face model needs ESP-IDF 5.x.

On Windows use `tools/idf.ps1`. It maps the repository to a short drive (`S:` by default)
because ESP-IDF object paths otherwise exceed 260 characters:

```powershell
$env:IDF_PATH = 'C:\path\to\esp-idf-v5.5.2'; $env:IDF_TOOLS_PATH = 'C:\path\to\.espressif'
./tools/idf.ps1 build
./tools/idf.ps1 -p COM5 flash
./tools/idf.ps1 menuconfig   # SmartLock -> device ID, master password, face settings
```

On Linux/macOS run `idf.py build` / `idf.py -p <port> flash` from the repository root.

Settings in `menuconfig` (`main/Kconfig.projbuild`); `sdkconfig` is not committed:

| Option | Default | Meaning |
| --- | --- | --- |
| `SMARTLOCK_DEVICE_ID` | `esp32-01` | MQTT topic device ID |
| `SMARTLOCK_MASTER_PASSWORD` | `111111` | Keypad password for the enrollment menu; change it |
| `SMARTLOCK_SERIAL_BAUD` | `2000000` | UART speed (CH343); the gateway must use the same `--baud` |
| `SMARTLOCK_FACE_VERIFY` | on | Card -> face -> OTP; off restores card -> OTP |
| `SMARTLOCK_FACE_THRESHOLD_PERMILLE` | `500` | Cosine threshold x 1000, not calibrated yet |
| `SMARTLOCK_FACE_SAMPLES` | `3` | Face samples stored per card |
| `SMARTLOCK_FACE_TIMEOUT_MS` | `30000` | Time to capture a matching face (per sample when enrolling) |
| `SMARTLOCK_FACE_AUTO_CAPTURE` | on | Capture automatically once two preview frames in a row pass the quality checks |
| `SMARTLOCK_FACE_MIN_SHARPNESS` | `20` | Minimum sharpness for auto capture (logged as `sharp=`) |
| `SMARTLOCK_CAMERA_ROTATE_180` | on | The OV3660 on the test board is mounted upside down; the detector needs upright faces |

Faces are stored on the board in the `face_live` NVS partition (namespace `mfn_s8_uid1`),
keyed by card UID. Flashing a new firmware keeps them; `idf.py erase-flash` deletes them.

ESP-DL compiles only the operators that components register. Arduino pulls in ESP-SR, which
registers its own list, so `face_auth` registers `face_models.compile_req.yml` (ops and s8 Conv
kernels of the face models). Without it the detector fails with `Do not support Concat`.

Boot sequence: keypad, LCD, RFID, LEDs/buzzer, door state, camera, face model, lock
controller, MQTT over USB serial, then the optional Wi-Fi setup page. The lock works without
Wi-Fi: MQTT and camera frames go through `serial-mqtt-gateway.py`.

### Wokwi Gateway

This repository includes `wokwigw-linux`, the Wokwi IoT Gateway used to expose the simulated ESP32 to local services. It listens on `localhost:9011` by default, matching the `net.gateway` value in `wokwi.toml`.

```bash
./wokwigw-linux --listenPort 9011
```

`wokwi.toml` points at the ESP-IDF build (`build/flasher_args.json`, `build/smartlock.elf`).
Wokwi does not simulate the OV3660 or the face model; set `SMARTLOCK_FACE_VERIFY` off to
simulate the card/OTP flow.

### Firmware libraries

| Dependency | Role |
| --- | --- |
| `espressif/arduino-esp32` 3.3 (component) | Arduino API used by `src/` (WiFi, WebServer, Preferences, SPI, Wire) |
| `espressif/esp32-camera` 2.1.4 | Camera driver |
| `edge-ai/face-edge/components/face_auth` | Face detection (MSRMNP), MFN int8 embedding, NVS storage |
| `components/MFRC522` (vendored 1.4.12, Unlicense) | RFID UID reading |

The keypad scanner and the HD44780/PCF8574 LCD driver are implemented in `src/keypad` and
`src/lcd`, replacing the Keypad and LiquidCrystal_I2C libraries.

## Server

```bash
cd server
pnpm install
pnpm run dev
```

Build production:

```bash
pnpm run build
pnpm start
```

The server reads configuration from environment variables (`HTTP_PORT`, default `3000`) and uses the MQTT broker at `host.wokwi.internal:1883` in Wokwi.

## Client

```bash
cd client
pnpm install
pnpm dev
```

Other commands:

```bash
pnpm run build
pnpm run start
pnpm run lint
```

## Bench test without the server

`tools/bench_server.py` replaces the gateway and server on the bench: every card is valid,
enrollment answers `ok` and every OTP is `123456`. It also serves a preview page at
http://127.0.0.1:8093 with the camera stream, a **Capture** button and the lock log.

```powershell
python tools/bench_server.py --port COM5 --log bench.log
```

Verified on the board (2026-11-27): enrollment of 3 samples, then card -> face (score 0.81-0.86)
-> OTP -> access granted; a valid card without enrolled face is denied.

## Serial gateway

```bash
python serial-mqtt-gateway.py --port COM5 --baud 2000000 --api-url http://127.0.0.1:3000
```

Every option also has an environment variable (`SMARTLOCK_SERIAL_PORT`, `SMARTLOCK_SERIAL_BAUD`,
`SMARTLOCK_MQTT_HOST`, `SMARTLOCK_MQTT_PORT`, `SMARTLOCK_API_URL`). Without `--port` the
gateway picks the only CH34x/CP210x/Espressif USB serial port it finds.

## Authentication flow

1. The user scans an RFID card; the ESP32 publishes the UID to `card/verify`.
2. The server returns `valid`/`invalid` and, for a valid card, sends an OTP.
3. **Face step** (on the ESP32): the camera streams a preview (`@CAM` frames, shown by the web
   page). Each preview frame is rated: exactly one face, face width 70-200 px, centred and not
   cut by the edge, brightness 60-210, sharp enough. The LCD and web show a hint (`Move closer`,
   `Move back`, `Center face`, `More light`, `Hold still`...) and after two good frames in a row
   the frame is captured automatically. `#` on the keypad or the web button
   (topic `smartlock/device/{id}/face/capture`) still captures manually. The analysed frame is sent back as a `FINAL`
   frame. The face must match one of the samples enrolled for this card within
   `SMARTLOCK_FACE_TIMEOUT_MS`. No enrolled face, several faces, three mismatches, a model error
   or the timeout deny access; `No face` only asks to retry. `*` or `D` cancels.
4. The user enters the OTP on the keypad.
5. Access is granted (green LED and beep; no actuator since the servo was removed), then the
   controller returns to `IdleState`.

Enrollment: type the master password and `#`, enter the OTP, then scan the card. After the server
answers `ok` (new card) or `duplicate` (existing card), the camera streams and the LCD asks for
`Face 1/3`, `2/3`, `3/3`: look straight, then turn slightly left and right, capturing each with
`#` or the web button. `*` stops (the card keeps fewer or no samples). Enrolling a card again
replaces its face samples. Keep the whole head in the frame at about 40-60 cm.

Keys `B`/`C` (stream / stop and save) work only on the idle screen.

The face model runs in its own task (`face_ai`) on core 0; `loop()` on core 1 only copies the
JPEG (a few KB) to it, so preview streaming (~10 fps), keypad and LCD never wait for the model.
Measured on the board: JPEG decode 12 ms, face detection 40-47 ms (124 ms on the first frame),
MobileFaceNet embedding + comparison ~450-480 ms.

`loop()` runs under the task watchdog: a pass stuck for 10 s logs a backtrace and reboots the
board instead of leaving the lock frozen.

## GitNexus

Check the GitNexus index status:

```bash
node .gitnexus/run.cjs status
```

Refresh the index after major changes:

```bash
node .gitnexus/run.cjs analyze --index-only
```

Analyze impact before changing a symbol:

```bash
node .gitnexus/run.cjs impact "SymbolName" --direction upstream --repo .
```

Analyze the current changes before committing:

```bash
node .gitnexus/run.cjs detect-changes --scope all --repo .
```

## External references

- [HiveMQ MQTT Essentials: Topics, Wildcards, and Best Practices](https://www.hivemq.com/blog/mqtt-essentials-part-5-mqtt-topics-best-practices/) — topic hierarchy, topic filters, `+`/`#` wildcards, and naming guidance.
- [Arduino as an ESP-IDF component](https://docs.espressif.com/projects/arduino-esp32/en/latest/esp-idf_component.html) — how `main/idf_component.yml` pulls Arduino-ESP32 into the ESP-IDF build.

## Camera preview over WebRTC

The browser receives camera video over WebRTC. The serial gateway continues posting JPEG frames to the TypeScript API, which forwards each frame to the WebRTC media service.

1. Enter the Nix development shell (`nix develop`) so the Python `aiortc`, `aiohttp`, and PyAV dependencies are available.
2. Start the media service from the repository root: `python server/webrtc-camera.py` (default port `8081`).
3. Start the API in `server/` and the Next.js client in `client/` as described above (both default to port `3000`; set `NEXT_PUBLIC_API_URL` and the gateway `--api-url` if you change `HTTP_PORT`).
4. Start `serial-mqtt-gateway.py` (see above) and flash the firmware. Press **B** to stream; press **C** to stop and save the final image.

The included ICE configuration is intended for a trusted local network without STUN/TURN. Allow UDP traffic for WebRTC between the browser and media service; remote access across NAT/firewalls may require STUN/TURN configuration.

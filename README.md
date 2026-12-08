# SmartLock

Khóa cửa thông minh: ESP32-S3 có camera, RFID MFRC522, LCD 1602, keypad.
Nhận diện khuôn mặt chạy trực tiếp trên mạch (ESP-DL). Mạch giao tiếp với server qua MQTT (Wi-Fi).

## Cấu trúc

Nx monorepo, dùng pnpm.

| Thư mục          | Mô tả                                                                     | Cổng |
| ---------------- | ------------------------------------------------------------------------- | ---- |
| `apps/client`    | Next.js (giao diện web)                                                   | 3000 |
| `apps/server-go` | Server chính (Go): API, MQTT, PostgreSQL, đăng nhập                       | 3001 |
| `apps/server`    | `webrtc-camera.py` (8081), Mosquitto; server Node cũ (thay bởi server-go) | 8081 |
| `apps/firmware`  | ESP-IDF 5.5.2 cho ESP32-S3                                                | –    |

> `server` (Node) và `server-go` cùng dùng cổng 3001, chỉ chạy **một** server mỗi lần.

## Môi trường

```sh
nix develop      # ESP-IDF 5.5.2, Node 22, pnpm, Python ($WEBRTC_PYTHON), go, golangci-lint
pnpm install
```

Chạy toàn bộ hệ thống (broker, PostgreSQL, server-go, camera, web, mạch) và kịch bản demo: [`docs/run.md`](docs/run.md).

Web không cần `.env`: trình duyệt gọi `/api` cùng cổng với web, `apps/client/proxy.ts` chuyển tiếp sang server (`API_URL`, `WEBRTC_URL`, mặc định `localhost:3001` và `:8081`).

`apps/server/.env`:

```
MQTT_BROKER_URL=mqtt://<IP_VPS>:1883
MQTT_USERNAME=smartlock
MQTT_PASSWORD=<hỏi nhóm>
MQTT_PROTOCOL_VERSION=3
HTTP_PORT=3001
WEBRTC_FRAME_URL=http://127.0.0.1:8081/frame
WEBRTC_STATE_URL=http://127.0.0.1:8081/state
```

## Lệnh Nx

```sh
pnpm nx dev client                       # web :3000
pnpm nx dev server                       # server Node :3001
pnpm nx dev server-go                    # server Go :3001 (thay cho server)
pnpm nx webrtc server                    # webrtc-camera.py :8081
pnpm nx run-many -t dev webrtc --parallel  # chạy tất cả cùng lúc
```

`server-go` còn có các target: `lint`, `format`, `format-check`, `test`.

### server-go: PostgreSQL và đăng nhập

- Cần PostgreSQL 13+ (`DATABASE_URL` trong `apps/server-go/.env`, xem `.env.example`). Bảng được tạo tự động khi khởi động.
- DB còn bảng `users` cũ của `server/` (cột `uid`) thì bảng đó được đổi tên thành `legacy_users`;
  thẻ có email thành user mới (chưa có mật khẩu) + thẻ active, thẻ không email thành thẻ chờ gán.
- Admin đầu tiên: đặt `ADMIN_EMAIL`, `ADMIN_PASSWORD`. Gắn thẻ trên web cần thêm `MASTER_PASSWORD` + OTP gửi về email admin.
- Đăng ký thẻ từ web: admin qua bước mật khẩu master + OTP → `POST /api/enroll/start` → mạch hiện "Scan card"
- Quét RFID xong, mạch trở về chờ; admin gắn thẻ cho người dùng là hoàn tất đăng ký thẻ. Đăng ký khuôn mặt là thao tác riêng ở trang `/face`.
- Tại trang `/face`, admin có thể **Bật camera**, **Chụp ảnh**, **Tắt camera** trực tiếp trên web; không cần phím B/C. Các lệnh qua `POST /api/camera/start`, `/api/camera/capture`, `/api/camera/stop` → MQTT `camera/start`, `camera/capture`, `camera/stop`. Chụp ảnh kết thúc lượt xem trước. Cần firmware có đăng ký nhận các topic này.
- Camera dùng VGA 640×480, JPEG quality 10 trên mạch có PSRAM. Video chỉ xem trước; ảnh chụp được lấy khi bấm `#` trên mạch hoặc nút **Chụp ảnh** ở trang đăng ký khuôn mặt (`POST /api/face/capture`, chỉ admin). Mạch không tự chụp.
  (chờ 60 giây) → thẻ quét được lưu ở trạng thái chờ gán và hiện ngay trên web qua `GET /api/events` (SSE).
- Test cần DB: `TEST_DATABASE_URL=postgres://...?...sslmode=disable pnpm nx test server-go` (mỗi test dùng một schema tạm). Không đặt thì các test DB bị bỏ qua.

## Firmware

```sh
cd apps/firmware
idf.py build
idf.py -p /dev/ttyACM0 -b 2000000 flash monitor   # Ctrl+] để thoát monitor
```

## Broker MQTT

Mosquitto trên VPS, **chỉ hỗ trợ MQTT 3.1**. Khi dùng CLI phải thêm `-V mqttv31`, ví dụ:

```sh
mosquitto_sub -V mqttv31 -h <IP_VPS> -p 1883 -u smartlock -P <mật khẩu> -t '#' -v
```

## Topic MQTT

Tiền tố `smartlock/device/<DEVICE_ID>/`.

| Topic                | Chiều         | Nội dung                                                                                                         |
| -------------------- | ------------- | ---------------------------------------------------------------------------------------------------------------- |
| `otp/request`        | mạch → server | Xin OTP (sau mật khẩu master trên keypad)                                                                        |
| `otp`                | server → mạch | Mã OTP 6 số                                                                                                      |
| `card/verify`        | mạch → server | UID thẻ vừa quẹt                                                                                                 |
| `card/verify/result` | server → mạch | `valid` / `invalid`                                                                                              |
| `card/enroll`        | mạch → server | UID thẻ quét ở chế độ đăng ký                                                                                    |
| `card/enroll/result` | server → mạch | `ok` / `duplicate`                                                                                               |
| `card/enroll/start`  | server → mạch | Vào chế độ đăng ký thẻ (web đã xác thực admin)                                                                   |
| `card/enroll/cancel` | server → mạch | Thoát chế độ đăng ký thẻ                                                                                         |
| `card/enroll/state`  | mạch → server | `ready` / `cancelled` / `timeout` / `busy`                                                                       |
| `face/capture`       | server → mạch | Chụp khuôn mặt ngay (giống phím `#`)                                                                             |
| `face/enroll/start`  | server → mạch | Đăng ký khuôn mặt cho thẻ (payload: UID)                                                                         |
| `face/cancel`        | server → mạch | Dừng bước khuôn mặt (giống phím `*`)                                                                             |
| `face/status`        | mạch → server | JSON tiến trình khuôn mặt: `phase`, `state`, `uid`, `sample`, `total`, `message`                                 |
| `card/sync/request`  | mạch → server | Yêu cầu toàn bộ quyền thẻ hiện tại, khi kết nối lại và mỗi 30 giây                                               |
| `card/sync`          | server → mạch | Snapshot `{"cards":[{"uid":"AA","userId":"<UUID>"}]}`; danh sách rỗng thu hồi mọi quyền offline                  |
| `access/log`         | mạch → server | JSON lượt ra/vào: `eventId`, `uid`, `userId`, `method`, `result`, `reason`, `ageMs`, `occurredAt`, `timeUnknown` |
| `access/log/ack`     | server → mạch | `eventId` sau khi đã lưu DB; cũng xác nhận kết quả `face/status` có `eventId`                                    |
| `status`             | mạch → server | `online` (retain) khi kết nối, `offline` là last will                                                            |

## Vận hành mạch

1. **Nguồn**: adapter 5V, tối thiểu 2A. Nguồn yếu sẽ làm mạch reset liên tục.
   Cáp USB chỉ cần khi nạp firmware.
2. **Mở cổng 3001** trong firewall NixOS (`networking.firewall.allowedTCPPorts = [ 3001 ];`).
3. **Lấy IP laptop**: `ip -4 addr`, xem ở interface `wl*`.
4. **Cài đặt lần đầu**:
   - Kết nối Wi-Fi `SmartLock-Setup` (mật khẩu `12345678`), mở http://192.168.4.1
   - Nhập Wi-Fi nhà (cùng mạng với laptop), MQTT host/port/user/pass,
     và Server URL `http://<IP laptop>:3001`.
5. **Sử dụng**:
   - Quẹt thẻ RFID để mở khóa.
   - Phím **B**: bật stream camera. Phím **C**: dừng stream và lưu ảnh chụp.

## Mở khóa khi mất internet

Đăng ký thẻ tạo bản ghi `pending` trên server; thẻ chưa gán người dùng không được
mở khóa offline. Khi admin gán thẻ, thay đổi trạng thái thẻ hoặc vô hiệu hóa/xóa
người dùng, server đẩy lại danh sách quyền cho các mạch đã biết. Mạch cũng chủ động
lấy lại danh sách sau mỗi lần kết nối MQTT và mỗi 30 giây. Snapshot chỉ chứa UID
của thẻ `active` thuộc người dùng `active` và ID người dùng, lưu nguyên khối vào NVS.
Không cần quẹt thẻ online trước để tạo quyền offline. Quy tắc thẻ dùng chung giữa
các mạch giống xác thực online hiện tại; mỗi mạch vẫn cần mẫu mặt cục bộ cho UID đó.
Tên, email và mật khẩu không cần lưu trên mạch.

Mẫu nhận diện khuôn mặt được lưu theo UID trong phân vùng `face_live`; không cần
tải ảnh từ server để nhận diện. Hoàn tất đăng ký khuôn mặt được đưa vào hàng đợi
bền vững để server cập nhật `faceSamples` trên web kể cả mạng rớt ở bước cuối.
Đăng ký mới và gán thẻ từ web vẫn cần kết nối; quyền đã đồng bộ và mẫu mặt đã lưu
được dùng để mở khóa khi mất mạng.

Khi MQTT không kết nối, hoặc server không trả lời xác thực thẻ trong 5 giây:
quẹt thẻ có quyền trong NVS → kiểm tra mặt tại mạch → bấm `#` để chụp → mặt khớp
thì cho phép mở khóa, không chờ MQTT hay OTP. Thẻ lạ, thẻ chưa gán và mặt không
khớp bị từ chối. Nếu cấu hình tắt xác thực mặt, chế độ offline không cho mở khóa.
Nếu MQTT rớt sau khi server chấp nhận thẻ, mặt khớp cũng cho mở khóa offline.

Log và kết quả đăng ký mặt chờ gửi được lưu trong phân vùng NVS `access_log`
(256 KiB, thêm tại `0xd50000`, giữ nguyên vị trí `nvs` và `face_live`). Có tối đa
128 sự kiện đang chờ. Chỉ xóa một sự kiện khỏi flash khi server xác nhận đã ghi
DB; nếu mất ACK thì gửi lại cùng `eventId`, server chống ghi trùng cả DB lẫn sự
kiện lịch sử trên web. Khi đầy hoặc ghi flash lỗi, từ chối mở khóa để tránh mở cửa
mà không lưu được log; log từ chối mới khi hàng đợi đã đầy không thể lưu thêm.
ID chủ thẻ trong log offline lấy từ quyền trên mạch lúc quyết định, tránh gán log
cho chủ mới nếu thẻ đã đổi người dùng trước lúc gửi lại.

Mạch đồng bộ giờ bằng SNTP khi có mạng. Nếu có giờ chuẩn, log giữ thời điểm thực
kể cả sau khởi động lại. Nếu chưa có giờ chuẩn và đã mất nguồn, không thể khôi
phục thời gian chính xác: log vẫn gửi lên web nhưng có ghi chú
`time unknown after reboot`. Không khởi động lại thì có thể tính lại bằng độ tuổi
sự kiện; server giới hạn độ tuổi tương đối ở 7 ngày.

Giới hạn snapshot hiện là 3900 byte (khoảng vài chục thẻ tùy độ dài UID), phù hợp
bộ đệm MQTT/NVS hiện tại. Nếu vượt, server gửi danh sách rỗng và ghi lỗi, tạm từ
chối offline để tránh giữ quyền thu hồi cũ. Thay đổi quyền trên server trong lúc
mạch mất mạng chỉ có hiệu lực trên mạch sau lần đồng bộ tiếp theo.

Khi triển khai cần cập nhật server (migration `0003_access_event_id` tự chạy) và
nạp firmware **kèm partition table mới**; chỉ nạp file app sẽ không tạo phân vùng
log. Không cần xóa toàn bộ flash. Cho mạch online và kiểm tra serial có
`[CARDS] Offline snapshot saved` trước khi thử ngắt mạng. `DoorLock` hiện chỉ theo
dõi trạng thái và báo đèn/còi, chưa có servo/relay điều khiển chốt thật.

Kiểm tra lưu trữ bằng `bash apps/firmware/tests/offline/run.sh` (cần trình biên dịch
C/C++, các managed components hoặc `IDF_PATH`). Các test mô phỏng flash, khởi động
lại, gửi lại khi mất ACK, ghi flash lỗi và hàng đợi đầy. Test server với PostgreSQL:
`cd apps/server-go && TEST_DATABASE_URL='<URL DB test>' go test ./...`.

Kiểm tra thực tế sau nạp: đăng ký thẻ → gán người dùng → đăng ký đủ mẫu mặt → chờ
snapshot lưu thành công → ngắt Wi-Fi/internet → quẹt thẻ và chụp mặt bằng `#` →
khởi động lại mạch khi vẫn offline → thử lại → nối mạng và xem lịch sử trên web.
Thử thêm thẻ pending, mặt sai, thu hồi quyền lúc online và rớt mạng trước khi kết
thúc đăng ký mặt. Các test trên máy không thay cho kiểm tra camera, NVS thật và chốt.

# Chạy demo

## 1. Broker + DB

```sh
nix develop && pnpm install
(cd apps/server && docker compose up -d)
docker run -d --name smartlock-pg -p 5432:5432 -e POSTGRES_USER=smartlock \
  -e POSTGRES_PASSWORD=smartlock -e POSTGRES_DB=smartlock postgres:17
```

## 2. Server

`cp apps/server-go/.env.example apps/server-go/.env`, sửa:

```ini
MQTT_BROKER_URL=mqtt://localhost:1883
MQTT_USERNAME=
MQTT_PROTOCOL_VERSION=4
DATABASE_URL=postgres://smartlock:smartlock@localhost:5432/smartlock?sslmode=disable
SMTP_USER=<gmail>
SMTP_PASS=<gmail app password>
MASTER_PASSWORD=111111
ADMIN_EMAIL=<email admin>
ADMIN_PASSWORD=<mật khẩu admin>
```

## 3. Chạy (mỗi lệnh một terminal)

```sh
pnpm nx dev server-go   # :3001
pnpm nx webrtc server   # camera :8081
pnpm nx dev client      # web http://localhost:3000
```

## 4. Mạch

```sh
cd apps/firmware && idf.py build flash monitor
```

Kết nối Wi-Fi `SmartLock-Setup` (mật khẩu `12345678`) → mở http://192.168.4.1 → điền Wi-Fi, MQTT Broker = IP LAN của laptop
(port 1883), Server URL = `http://<IP laptop>:3001`. Web báo mạch **trực tuyến** là xong.

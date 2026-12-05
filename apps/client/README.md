# SmartLock web (apps/client)

Next.js 16 + Tailwind v4. Giao diện theo skill `.claude/skills/smartlock-ui`.

## Chạy

```bash
pnpm nx dev client      # http://localhost:3000
pnpm nx build client
pnpm nx lint client
```

Cần `apps/server-go` đang chạy (đặt `CLIENT_ORIGIN=http://localhost:3000` ở server để cookie đăng nhập và CORS hoạt động).

| Biến                     | Mặc định                | Ý nghĩa                               |
| ------------------------ | ----------------------- | ------------------------------------- |
| `NEXT_PUBLIC_API_URL`    | `http://localhost:3001` | server-go                             |
| `NEXT_PUBLIC_WEBRTC_URL` | `http://localhost:8081` | webrtc-camera (luồng camera khóa cửa) |

## Trang

| Đường dẫn  | Ai        | Nội dung                                                                        |
| ---------- | --------- | ------------------------------------------------------------------------------- |
| `/login`   | mọi người | Đăng nhập email + mật khẩu                                                      |
| `/`        | mọi người | Tổng quan: số lượt hôm nay, 7 ngày, giờ cao điểm, cảnh báo (admin)              |
| `/history` | mọi người | Admin: toàn bộ lịch sử, lọc theo URL, tải CSV. User: lịch sử của mình theo ngày |
| `/face`    | mọi người | Admin: đăng ký khuôn mặt cho thẻ. User: xem nhận diện trực tiếp                 |
| `/users`   | admin     | Thêm/sửa/khóa/xóa người dùng, đặt mật khẩu, khóa/gỡ thẻ                         |
| `/enroll`  | admin     | Mật khẩu master → OTP email → quét thẻ → gắn người dùng → khuôn mặt             |
| `/profile` | mọi người | Thông tin tài khoản, đổi mật khẩu                                               |

Dữ liệu realtime đi qua một kết nối SSE `/api/events` dùng chung (`lib/events.tsx`).

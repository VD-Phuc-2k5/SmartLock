# SmartLock web (apps/client)

Next.js 16 + Tailwind v4. Giao diện theo skill `.claude/skills/smartlock-ui`.

## Chạy

```bash
pnpm nx dev client      # http://localhost:3000
pnpm nx build client
pnpm nx lint client
```

Trình duyệt chỉ gọi đường dẫn tương đối `/api/*` và `/webrtc/*` trên chính cổng của web;
`proxy.ts` chuyển tiếp sang server-go và webrtc-camera. Địa chỉ đọc **lúc chạy**, nên đổi cổng
hay máy chủ chỉ cần đặt biến môi trường rồi khởi động lại (không build lại), và mở web bằng IP
LAN hay tên miền nào cũng được (không còn phụ thuộc `localhost`, không cần CORS).

```bash
PORT=8080 API_URL=http://10.0.0.5:3001 WEBRTC_URL=http://10.0.0.5:8081 pnpm nx start client
```

| Biến                     | Mặc định                | Ý nghĩa                                                 |
| ------------------------ | ----------------------- | ------------------------------------------------------- |
| `PORT`                   | `3000`                  | Cổng của web                                            |
| `API_URL`                | `http://localhost:3001` | server-go (proxy `/api`)                                |
| `WEBRTC_URL`             | `http://localhost:8081` | webrtc-camera (proxy `/webrtc`)                         |
| `NEXT_PUBLIC_API_URL`    | (rỗng)                  | Chỉ khi muốn trình duyệt gọi thẳng server-go (cần CORS) |
| `NEXT_PUBLIC_WEBRTC_URL` | `/webrtc`               | Tương tự cho camera                                     |

## Trang

| Đường dẫn  | Ai        | Nội dung                                                                        |
| ---------- | --------- | ------------------------------------------------------------------------------- |
| `/login`   | mọi người | Đăng nhập email + mật khẩu                                                      |
| `/`        | mọi người | Tổng quan: số lượt hôm nay, 7 ngày, giờ cao điểm, cảnh báo (admin)              |
| `/history` | mọi người | Admin: toàn bộ lịch sử, lọc theo URL, tải CSV. User: lịch sử của mình theo ngày |
| `/face`    | mọi người | Admin: đăng ký khuôn mặt cho thẻ. User: xem nhận diện trực tiếp                 |
| `/users`   | admin     | Thêm/sửa/khóa/xóa người dùng, đặt mật khẩu, khóa/gỡ thẻ                         |
| `/enroll`  | admin     | Mật khẩu master → OTP email → quét thẻ → gắn người dùng → hoàn tất              |
| `/profile` | mọi người | Thông tin tài khoản, đổi mật khẩu                                               |

Dữ liệu realtime đi qua một kết nối SSE `/api/events` dùng chung (`lib/events.tsx`).

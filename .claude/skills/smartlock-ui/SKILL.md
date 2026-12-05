---
name: smartlock-ui
description: Quy tắc giao diện cho web SmartLock (apps/client) — dashboard admin/user, lịch sử ra vào, đăng ký thẻ, trang khuôn mặt. Dùng TRƯỚC khi viết hoặc sửa bất kỳ component/trang/CSS nào trong apps/client. Ưu tiên thân thiện người dùng, bo góc vừa phải (không "corner-radius slop").
---

# SmartLock UI

Đây là **công cụ vận hành** (quản lý khóa cửa), không phải landing page. Người dùng mở nó để làm việc nhanh:
xem ai ra vào, gắn thẻ, đăng ký khuôn mặt. Thân thiện = dễ hiểu, dễ bấm, trạng thái rõ ràng — không phải trang trí.

Đọc thêm skill `frontend-design` (bản gốc của Anthropic, trong `.claude/skills/frontend-design`) cho
phần typography, chữ viết và danh sách "dấu hiệu AI-generated". Khi hai skill mâu thuẫn, **skill này thắng**:
đây là app dashboard nên ưu tiên sự quen thuộc và nhất quán hơn "aesthetic risk".

## 1. Bo góc — vừa phải, có thứ bậc

Không dùng một radius cho mọi thứ, không bo tròn to để "trông thân thiện". Thang duy nhất được phép:

| Token          | Giá trị | Dùng cho                                         |
| -------------- | ------- | ------------------------------------------------ |
| `--radius-sm`  | 4px     | badge, chip, checkbox, tooltip, ô nhỏ trong bảng |
| `--radius-md`  | 6px     | button, input, select, menu dropdown             |
| `--radius-lg`  | 8px     | panel/vùng nội dung, modal, toast, khung camera  |
| `rounded-full` | —       | **chỉ** avatar, chấm trạng thái, toggle switch   |

Quy tắc:

- **Cấm** `rounded-xl`, `rounded-2xl`, `rounded-3xl` và radius tùy ý (`rounded-[20px]`). Nút dạng pill chỉ cho badge trạng thái.
- Phần tử lồng nhau: radius bên trong ≤ radius bên ngoài (lý tưởng: ngoài − padding). Không bo cả cha lẫn con cùng 8px sát nhau.
- **Không bo**: bảng dữ liệu (chỉ khung ngoài 8px nếu bảng nằm trong panel), sidebar, header, hàng của list, section toàn trang, divider.
- Không chia trang thành lưới card bo góc giống nhau. Nhóm bằng khoảng trắng và tiêu đề trước; chỉ dùng panel có viền khi cần tách một khối thao tác riêng.
- Không card-in-card. Không shadow dưới mọi khối: shadow chỉ cho lớp nổi (dropdown, modal, toast). Panel tĩnh dùng viền 1px.
- Ngoại lệ có chủ đích: **khung oval** ở trang khuôn mặt — đó là hướng dẫn căn mặt, không phải trang trí.

Khai báo trong `app/globals.css` (Tailwind v4):

```css
@theme inline {
  --radius-sm: 4px;
  --radius-md: 6px;
  --radius-lg: 8px;
}
```

## 2. Thân thiện người dùng

**Ngôn ngữ**: toàn bộ UI tiếng Việt, câu ngắn, viết hoa đầu câu. Gọi theo cách người dùng hiểu:
"Thẻ chưa gán người dùng", không phải "pending card". Nút nói đúng việc nó làm: "Gắn thẻ", "Bắt đầu đăng ký khuôn mặt", không phải "Submit".

**Trạng thái luôn rõ** — mọi màn có dữ liệu đều cần 4 trạng thái:

- Đang tải: skeleton đúng hình dạng nội dung (không spinner giữa trang trống).
- Rỗng: một câu nói chuyện gì + một hành động. VD "Chưa có thẻ nào. Bấm _Đăng ký thẻ_ để quét thẻ đầu tiên."
- Lỗi: nói lỗi gì + cách sửa. VD "Không kết nối được khóa cửa. Kiểm tra mạch đã bật và có Wi-Fi." Không xin lỗi, không "Đã có lỗi xảy ra".
- Thành công: toast ngắn dùng cùng động từ với nút ("Đã gắn thẻ").

**Trạng thái không chỉ bằng màu**: granted/denied, online/offline luôn kèm icon + chữ.

- Được vào: xanh lá + ✓ "Được vào" · Bị từ chối: đỏ + ✕ "Bị từ chối" + lý do · Offline: xám.

**Luồng nhiều bước** (đăng ký thẻ: mật khẩu master → OTP → quét thẻ → gắn người dùng; đăng ký khuôn mặt 5 tư thế):

- Có stepper hiển thị đang ở bước nào; đây là trình tự thật nên đánh số là hợp lý.
- Bước chờ thiết bị (chờ quét thẻ, chờ chụp mặt): hiện chỉ dẫn hành động bằng chữ to ("Đưa thẻ lại gần đầu đọc"), có đồng hồ đếm ngược timeout, có nút Hủy.
- OTP: 6 ô số, tự nhảy ô, dán được cả mã, `inputMode="numeric"`, `autocomplete="one-time-code"`, nút "Gửi lại mã" có đếm ngược.

**Thao tác nguy hiểm** (xóa người dùng, khóa thẻ): modal xác nhận nêu rõ hậu quả ("Người này sẽ không mở được cửa nữa"), nút đỏ ghi đúng hành động.

**Dữ liệu thời gian**: hiển thị tương đối ("5 phút trước") kèm tooltip giờ tuyệt đối; múi giờ `Asia/Ho_Chi_Minh`, định dạng `vi-VN` (`dd/MM/yyyy HH:mm`).

**Bảng lịch sử**: bộ lọc nằm trên bảng, giữ trong URL query; hàng mới realtime chèn lên đầu với highlight nhẹ 1 lần; phân trang hoặc "Tải thêm"; trên mobile chuyển thành danh sách dạng timeline.

## 3. Nền tảng thị giác

- Nền trắng/xám rất nhạt, chữ gần đen, **một** màu nhấn chính (gợi ý xanh dương trung tính kiểu `#2563EB` hoặc tông riêng của nhóm) — không gradient trang trí.
- Màu ngữ nghĩa: success / danger / warning / neutral, đạt tương phản WCAG AA cả light và dark.
- Một font sans (Geist đã có sẵn trong layout); số liệu dùng `tabular-nums`. Thang chữ: 12 / 14 (body) / 16 / 20 / 24 / 30.
- Khoảng cách theo bội số 4px. Mật độ vừa phải: hàng bảng ~44px, vùng bấm tối thiểu 40×40px (màn hình cảm ứng cạnh cửa).
- Icon: một bộ duy nhất (lucide-react), cỡ 16/20px, nét đồng nhất.
- Chuyển động: chỉ khi phản hồi thao tác (mở modal, toast, bước hoàn tất). Tôn trọng `prefers-reduced-motion`. Không hiệu ứng fade-in từng section.

## 4. Bố cục

```
┌──────────┬───────────────────────────────────────────┐
│ SmartLock│  Tiêu đề trang              [hành động]   │
│          ├───────────────────────────────────────────┤
│ Tổng quan│                                           │
│ Lịch sử  │  nội dung (max-w ~1200px, căn trái)       │
│ Khuôn mặt│                                           │
│ ─ Admin ─│                                           │
│ Người dùng                                           │
│ Đăng ký thẻ                                          │
│          │                                           │
│ [avatar] │                                           │
└──────────┴───────────────────────────────────────────┘
```

- Sidebar theo role: user không thấy mục admin (ẩn, không chỉ disable).
- Mobile: sidebar thành thanh điều hướng dưới (tối đa 4–5 mục).
- Nội dung căn trái; chỉ căn giữa cho màn đăng nhập và màn khuôn mặt.

**Trang khuôn mặt**: camera chiếm phần chính, khung oval giữa, viền oval đổi màu theo trạng thái
(xám chờ → xanh khi mặt hợp lệ → đỏ khi lỗi), chỉ dẫn một dòng chữ to dưới camera ("Quay mặt sang trái một chút"),
tiến trình 5 tư thế dạng 5 chấm/ô nhỏ có nhãn. Nút "Chụp" lớn, nút "Hủy" phụ.

## 5. Checklist trước khi xong

- [ ] Không có `rounded-xl|2xl|3xl` hay `rounded-[..]`: `rg -n "rounded-(xl|2xl|3xl|\[)" apps/client`
- [ ] Không có shadow trên panel tĩnh; không card lồng card
- [ ] Đủ 4 trạng thái: loading / rỗng / lỗi / thành công
- [ ] Trạng thái có icon + chữ, không chỉ màu
- [ ] Focus bàn phím nhìn thấy được; label cho mọi input
- [ ] Kiểm tra ở 375px và 1280px, light và dark
- [ ] Chữ tiếng Việt đầy đủ dấu, không còn chuỗi tiếng Anh sót lại

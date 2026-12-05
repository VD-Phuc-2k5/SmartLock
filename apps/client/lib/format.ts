import type { AccessMethod, CardStatus } from './types';

export const TIME_ZONE = 'Asia/Ho_Chi_Minh';

const absolute = new Intl.DateTimeFormat('vi-VN', {
  timeZone: TIME_ZONE,
  day: '2-digit',
  month: '2-digit',
  year: 'numeric',
  hour: '2-digit',
  minute: '2-digit',
});

const timeOnly = new Intl.DateTimeFormat('vi-VN', {
  timeZone: TIME_ZONE,
  hour: '2-digit',
  minute: '2-digit',
});

const dayLabel = new Intl.DateTimeFormat('vi-VN', {
  timeZone: 'UTC',
  weekday: 'short',
  day: '2-digit',
  month: '2-digit',
});

/** dd/MM/yyyy HH:mm theo giờ Việt Nam. */
export function formatDateTime(iso: string | number | Date): string {
  return absolute.format(new Date(iso));
}

export function formatTime(iso: string | number | Date): string {
  return timeOnly.format(new Date(iso));
}

/** "T2, 01/12" cho ngày YYYY-MM-DD. */
export function formatDay(day: string): string {
  return dayLabel.format(new Date(day + 'T00:00:00Z'));
}

const rtf = new Intl.RelativeTimeFormat('vi', { numeric: 'auto' });

/** "5 phút trước", "hôm qua"... */
export function formatRelative(
  iso: string | number | Date,
  now = Date.now(),
): string {
  const diff = (new Date(iso).getTime() - now) / 1000;
  const abs = Math.abs(diff);
  if (abs < 45) return 'vừa xong';
  if (abs < 3600) return rtf.format(Math.round(diff / 60), 'minute');
  if (abs < 86400) return rtf.format(Math.round(diff / 3600), 'hour');
  if (abs < 86400 * 7) return rtf.format(Math.round(diff / 86400), 'day');
  return formatDateTime(iso);
}

export const METHOD_LABEL: Record<AccessMethod, string> = {
  card: 'Thẻ',
  face: 'Khuôn mặt',
  otp: 'Thẻ + khuôn mặt + OTP',
  offline: 'Khi mất mạng',
};

export const CARD_STATUS_LABEL: Record<CardStatus, string> = {
  pending: 'Chưa gán người dùng',
  active: 'Đang dùng',
  disabled: 'Đã khóa',
};

// Lý do mạch gửi (chữ trên LCD) -> tiếng Việt.
const REASON_TEXT: Record<string, string> = {
  'card+face+otp': 'Thẻ, khuôn mặt và OTP đều đúng',
  'card+otp': 'Thẻ và OTP đúng',
  'card+face': 'Thẻ và khuôn mặt đúng (khi mất mạng)',
  'No info': 'Thẻ không có trong hệ thống',
  'No network': 'Mất mạng và thẻ chưa từng dùng',
  'OTP unavailable': 'Không nhận được OTP',
  'OTP expired': 'OTP hết hạn',
  'OTP timeout': 'Không nhập OTP kịp',
  'OTP max attempts': 'Nhập sai OTP quá số lần',
  'Face mismatch': 'Khuôn mặt không khớp',
  'Face timeout': 'Hết giờ nhận diện khuôn mặt',
  'Face unavailable': 'Camera nhận diện không hoạt động',
  'No face enrolled': 'Thẻ chưa đăng ký khuôn mặt',
  'Face error': 'Lỗi nhận diện khuôn mặt',
  Cancelled: 'Người dùng hủy',
};

export function reasonText(reason: string): string {
  return REASON_TEXT[reason] ?? reason;
}

// Gợi ý khuôn mặt mạch gửi (face/status message) -> tiếng Việt.
const FACE_TEXT: Record<string, string> = {
  'Look straight': 'Nhìn thẳng vào camera',
  'Turn left a bit': 'Quay mặt sang trái một chút',
  'Turn right a bit': 'Quay mặt sang phải một chút',
  'Chin up a bit': 'Ngẩng cằm lên một chút',
  'Chin down a bit': 'Cúi cằm xuống một chút',
  'Look here': 'Nhìn vào camera',
  'Look at camera': 'Nhìn vào camera',
  'Hold still': 'Giữ yên',
  'Cam error': 'Camera bị lỗi',
  'Only 1 face': 'Chỉ một người trong khung hình',
  'Move closer': 'Lại gần camera hơn',
  'Move back': 'Lùi ra xa một chút',
  'Center face': 'Đưa mặt vào giữa khung',
  'More light': 'Thiếu sáng, bật thêm đèn',
  'Too bright': 'Quá sáng, tránh đèn chiếu thẳng',
  'Saved!': 'Đã lưu mẫu',
  'No face': 'Chưa thấy khuôn mặt',
  'No face, retry': 'Chưa thấy khuôn mặt, thử lại',
  'Not matched': 'Chưa khớp, thử lại',
  'Face OK': 'Khuôn mặt khớp',
  'Face enrolled': 'Đã đăng ký khuôn mặt',
  'Face partial': 'Dừng giữa chừng, đã lưu một phần',
  'Face skipped': 'Đã bỏ qua',
  ...REASON_TEXT,
};

export function faceText(message: string): string {
  return FACE_TEXT[message] ?? message;
}

/** Tư thế khi đăng ký khuôn mặt, theo thứ tự của firmware. */
export const FACE_POSES = [
  'Nhìn thẳng',
  'Quay trái',
  'Quay phải',
  'Ngẩng lên',
  'Cúi xuống',
];

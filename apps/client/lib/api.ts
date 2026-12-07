import type {
  AccessLogPage,
  Card,
  CardStatus,
  Device,
  EnrollStatus,
  Me,
  Overview,
  Role,
  User,
} from './types';

export const API_URL =
  // Mặc định rỗng: gọi /api cùng cổng với web, proxy.ts chuyển tiếp sang server-go.
  (process.env.NEXT_PUBLIC_API_URL ?? '').replace(/\/$/, '');

/** Lỗi từ API: status HTTP + thông báo tiếng Việt cho người dùng. */
export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
  ) {
    super(message);
  }
}

// Thông báo lỗi của server (tiếng Anh) -> câu tiếng Việt nói rõ cách sửa.
const ERROR_TEXT: Record<string, string> = {
  'invalid email or password': 'Email hoặc mật khẩu không đúng.',
  'account disabled': 'Tài khoản đã bị khóa. Liên hệ quản trị viên.',
  'too many attempts, try again later':
    'Thử sai quá nhiều lần. Đợi 15 phút rồi thử lại.',
  'login required': 'Phiên đăng nhập đã hết. Đăng nhập lại để tiếp tục.',
  'admin only': 'Chỉ quản trị viên mới làm được việc này.',
  'wrong master password': 'Mật khẩu master không đúng.',
  'master password is not configured':
    'Server chưa đặt mật khẩu master (MASTER_PASSWORD).',
  'failed to send OTP email':
    'Không gửi được email OTP. Kiểm tra cấu hình SMTP của server.',
  'invalid or expired OTP': 'Mã OTP sai hoặc đã hết hạn.',
  'master verification required': 'Cần xác thực mật khẩu master và OTP trước.',
  'email already in use': 'Email này đã có người dùng khác.',
  'cannot remove the last active admin':
    'Phải còn ít nhất một quản trị viên đang hoạt động.',
  'card is disabled': 'Thẻ đang bị khóa. Mở khóa thẻ trước rồi gắn lại.',
  'origin not allowed':
    'Server từ chối yêu cầu từ địa chỉ web này. Mở web qua đúng địa chỉ hoặc thêm vào CLIENT_ORIGIN.',
  'card has no user': 'Thẻ chưa gắn người dùng nên chưa kích hoạt được.',
  'current password is wrong': 'Mật khẩu hiện tại không đúng.',
  'password must be 8-72 characters': 'Mật khẩu cần từ 8 đến 72 ký tự.',
  'invalid email': 'Email không hợp lệ.',
  'fullName is required': 'Cần nhập họ tên.',
  'deviceId is required':
    'Chưa thấy khóa cửa nào kết nối. Kiểm tra mạch đã bật và có Wi-Fi.',
  'user not found': 'Không tìm thấy người dùng.',
  'card not found': 'Không tìm thấy thẻ.',
};

async function request<T>(
  method: string,
  path: string,
  body?: unknown,
): Promise<T> {
  let res: Response;
  try {
    res = await fetch(API_URL + path, {
      method,
      credentials: 'include',
      headers:
        body === undefined ? undefined : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
      cache: 'no-store',
    });
  } catch {
    throw new ApiError(
      0,
      'network',
      'Không kết nối được server. Kiểm tra server-go đang chạy (biến API_URL của web).',
    );
  }
  if (res.status === 204 || res.status === 202) {
    return undefined as T;
  }
  const data = (await res.json().catch(() => ({}))) as { error?: string };
  if (!res.ok) {
    const code = data.error ?? 'HTTP ' + res.status;
    throw new ApiError(
      res.status,
      code,
      ERROR_TEXT[code] ?? 'Server báo lỗi: ' + code,
    );
  }
  return data as T;
}

const get = <T>(path: string) => request<T>('GET', path);
const send = <T>(method: string, path: string, body: unknown = {}) =>
  request<T>(method, path, body);

export interface AccessQuery {
  userId?: string;
  cardUid?: string;
  method?: string;
  result?: string;
  from?: string;
  to?: string;
  before?: number;
  limit?: number;
}

function query(q: AccessQuery): string {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(q)) {
    if (v !== undefined && v !== '') p.set(k, String(v));
  }
  const s = p.toString();
  return s ? '?' + s : '';
}

export const api = {
  me: () => get<Me>('/api/auth/me'),
  login: (email: string, password: string) =>
    send<{ user: User }>('POST', '/api/auth/login', { email, password }),
  logout: () => send<void>('POST', '/api/auth/logout'),
  changePassword: (currentPassword: string, newPassword: string) =>
    send<void>('PUT', '/api/auth/password', { currentPassword, newPassword }),
  elevate: (masterPassword: string) =>
    send<{ expiresAt: number }>('POST', '/api/auth/elevate', {
      masterPassword,
    }),
  elevateVerify: (code: string) =>
    send<{ elevatedUntil: string }>('POST', '/api/auth/elevate/verify', {
      code,
    }),

  users: () => get<{ users: User[] }>('/api/users').then((r) => r.users),
  createUser: (u: {
    fullName: string;
    email: string;
    phone?: string;
    role?: Role;
    password?: string;
  }) => send<{ user: User }>('POST', '/api/users', u).then((r) => r.user),
  updateUser: (
    id: string,
    patch: Partial<
      Pick<User, 'fullName' | 'email' | 'phone' | 'role' | 'active'>
    >,
  ) =>
    send<{ user: User }>('PATCH', '/api/users/' + id, patch).then(
      (r) => r.user,
    ),
  deleteUser: (id: string) => send<void>('DELETE', '/api/users/' + id),
  setUserPassword: (id: string, password: string) =>
    send<void>('PUT', '/api/users/' + id + '/password', { password }),

  cards: (status?: CardStatus) =>
    get<{ cards: Card[] }>(
      '/api/cards' + (status ? '?status=' + status : ''),
    ).then((r) => r.cards),
  assignCard: (uid: string, userId: string) =>
    send<{ card: Card }>(
      'POST',
      '/api/cards/' + encodeURIComponent(uid) + '/assign',
      { userId },
    ).then((r) => r.card),
  unassignCard: (uid: string) =>
    send<{ card: Card }>(
      'POST',
      '/api/cards/' + encodeURIComponent(uid) + '/unassign',
    ).then((r) => r.card),
  setCardStatus: (uid: string, status: 'active' | 'disabled') =>
    send<{ card: Card }>('PATCH', '/api/cards/' + encodeURIComponent(uid), {
      status,
    }).then((r) => r.card),
  deleteCard: (uid: string) =>
    send<void>('DELETE', '/api/cards/' + encodeURIComponent(uid)),

  devices: () =>
    get<{ devices: Device[] }>('/api/devices').then((r) => r.devices),
  enroll: () =>
    get<{ enroll: EnrollStatus | null }>('/api/enroll').then((r) => r.enroll),
  startEnroll: (deviceId?: string) =>
    send<EnrollStatus>('POST', '/api/enroll/start', { deviceId }),
  cancelEnroll: (deviceId?: string) =>
    send<void>('POST', '/api/enroll/cancel', { deviceId }),

  startFaceEnroll: (uid: string, deviceId?: string) =>
    send<void>('POST', '/api/face/enroll', { uid, deviceId }),
  cancelFace: (deviceId?: string) =>
    send<void>('POST', '/api/face/cancel', { deviceId }),
  captureFace: (deviceId?: string) =>
    send<void>('POST', '/api/face/capture', { deviceId }),
  startCamera: (deviceId?: string) =>
    send<void>('POST', '/api/camera/start', { deviceId }),
  cameraState: () => get<{ state: string }>('/api/camera/state'),
  stopCamera: (deviceId?: string) =>
    send<void>('POST', '/api/camera/stop', { deviceId }),
  captureCamera: (deviceId?: string) =>
    send<void>('POST', '/api/camera/capture', { deviceId }),

  accessLogs: (q: AccessQuery) =>
    get<AccessLogPage>('/api/access-logs' + query(q)),
  myAccessLogs: (q: AccessQuery) =>
    get<AccessLogPage>('/api/me/access-logs' + query(q)),
  overview: () => get<Overview>('/api/stats/overview'),
};

export function errorText(err: unknown): string {
  if (err instanceof ApiError) return err.message;
  return 'Có lỗi không mong đợi. Tải lại trang rồi thử lại.';
}

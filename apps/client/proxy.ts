import { NextResponse, type NextRequest } from 'next/server';

// Trình duyệt chỉ gọi đường dẫn tương đối (/api, /webrtc) trên chính cổng của web;
// Next chuyển tiếp sang server-go và webrtc-camera. Địa chỉ đọc lúc chạy (không phải
// lúc build), nên đổi cổng/máy chủ chỉ cần đặt biến môi trường rồi khởi động lại.
const API_URL = (process.env.API_URL ?? 'http://localhost:3001').replace(
  /\/$/,
  '',
);
const WEBRTC_URL = (process.env.WEBRTC_URL ?? 'http://localhost:8081').replace(
  /\/$/,
  '',
);

export function proxy(request: NextRequest) {
  const { pathname, search } = request.nextUrl;
  const target = pathname.startsWith('/webrtc/')
    ? WEBRTC_URL + pathname.slice('/webrtc'.length)
    : API_URL + pathname;
  return NextResponse.rewrite(new URL(target + search));
}

export const config = {
  matcher: ['/api/:path*', '/webrtc/:path*'],
};

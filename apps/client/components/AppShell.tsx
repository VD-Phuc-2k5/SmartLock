'use client';

import Link from 'next/link';
import { usePathname } from 'next/navigation';
import {
  History,
  KeyRound,
  LayoutDashboard,
  LockKeyhole,
  LogOut,
  ScanFace,
  UserRound,
  Users,
} from 'lucide-react';
import { cx } from '@/components/ui';
import { useAuth } from '@/lib/auth';
import { useEventsConnected } from '@/lib/events';

interface NavItem {
  href: string;
  label: string;
  icon: React.ComponentType<{ className?: string }>;
  admin?: boolean;
  /** nhãn ngắn cho thanh điều hướng dưới (điện thoại) */
  short?: string;
}

const NAV: NavItem[] = [
  { href: '/', label: 'Tổng quan', icon: LayoutDashboard },
  { href: '/history', label: 'Lịch sử', icon: History },
  { href: '/face', label: 'Khuôn mặt', icon: ScanFace },
  { href: '/users', label: 'Người dùng', icon: Users, admin: true },
  {
    href: '/enroll',
    label: 'Đăng ký thẻ',
    short: 'Thẻ',
    icon: KeyRound,
    admin: true,
  },
];

function isActive(pathname: string, href: string) {
  return href === '/' ? pathname === '/' : pathname.startsWith(href);
}

export function AppShell({ children }: { children: React.ReactNode }) {
  const pathname = usePathname();
  const { me, isAdmin, logout } = useAuth();
  const live = useEventsConnected();
  const items = NAV.filter((n) => !n.admin || isAdmin);
  const user = me?.user;

  return (
    <div className="min-h-screen md:grid md:grid-cols-[15rem_1fr]">
      {/* Sidebar (máy tính) */}
      <aside className="hidden border-r border-border bg-surface md:sticky md:top-0 md:flex md:h-screen md:flex-col md:overflow-y-auto">
        <div className="flex h-16 items-center gap-2 px-5 font-semibold">
          <LockKeyhole className="size-5 text-accent" aria-hidden />
          SmartLock
        </div>
        <nav
          className="flex flex-1 flex-col gap-0.5 px-3"
          aria-label="Điều hướng chính"
        >
          {items.map((n, i) => (
            <div key={n.href}>
              {n.admin && !items[i - 1]?.admin && (
                <p className="mt-5 mb-1 px-3 text-xs font-medium text-fg-muted">
                  Quản trị
                </p>
              )}
              <Link
                href={n.href}
                aria-current={isActive(pathname, n.href) ? 'page' : undefined}
                className={cx(
                  'flex h-10 items-center gap-3 rounded-md px-3',
                  isActive(pathname, n.href)
                    ? 'bg-accent-soft font-medium text-accent'
                    : 'text-fg-muted hover:bg-surface-muted hover:text-fg',
                )}
              >
                <n.icon className="size-4" aria-hidden />
                {n.label}
              </Link>
            </div>
          ))}
        </nav>
        {user && (
          <div className="border-t border-border p-3">
            <Link
              href="/profile"
              className="flex items-center gap-3 rounded-md p-2 hover:bg-surface-muted"
            >
              <span className="flex size-8 shrink-0 items-center justify-center rounded-full bg-accent-soft font-semibold text-accent">
                {user.fullName.trim().charAt(0).toUpperCase() || (
                  <UserRound className="size-4" />
                )}
              </span>
              <span className="min-w-0 flex-1">
                <span className="block truncate font-medium">
                  {user.fullName}
                </span>
                <span className="block truncate text-xs text-fg-muted">
                  {isAdmin ? 'Quản trị viên' : 'Người dùng'}
                </span>
              </span>
            </Link>
            <button
              type="button"
              onClick={() => void logout()}
              className="mt-1 flex h-10 w-full items-center gap-3 rounded-md px-3 text-fg-muted hover:bg-surface-muted hover:text-fg"
            >
              <LogOut className="size-4" aria-hidden />
              Đăng xuất
            </button>
            <p className="mt-2 flex items-center gap-2 px-3 text-xs text-fg-muted">
              <span
                className={cx(
                  'size-2 rounded-full',
                  live ? 'bg-success' : 'bg-fg-muted/50',
                )}
                aria-hidden
              />
              {live ? 'Đang cập nhật trực tiếp' : 'Mất kết nối trực tiếp'}
            </p>
          </div>
        )}
      </aside>

      {/* Thanh trên (điện thoại) */}
      <header className="flex h-14 items-center justify-between border-b border-border bg-surface px-4 md:hidden">
        <span className="flex items-center gap-2 font-semibold">
          <LockKeyhole className="size-5 text-accent" aria-hidden />
          SmartLock
        </span>
        <Link
          href="/profile"
          className="flex size-10 items-center justify-center rounded-md text-fg-muted"
          aria-label="Tài khoản"
        >
          <UserRound className="size-5" />
        </Link>
      </header>

      <main className="px-4 pt-6 pb-24 md:px-8 md:pt-8 md:pb-10">
        <div className="mx-auto max-w-6xl">{children}</div>
      </main>

      {/* Điều hướng dưới (điện thoại) */}
      <nav
        className="fixed inset-x-0 bottom-0 z-40 grid border-t border-border bg-surface md:hidden"
        style={{
          gridTemplateColumns: `repeat(${items.length}, minmax(0, 1fr))`,
        }}
        aria-label="Điều hướng chính"
      >
        {items.map((n) => (
          <Link
            key={n.href}
            href={n.href}
            aria-current={isActive(pathname, n.href) ? 'page' : undefined}
            className={cx(
              'flex h-16 flex-col items-center justify-center gap-1 text-xs',
              isActive(pathname, n.href)
                ? 'font-medium text-accent'
                : 'text-fg-muted',
            )}
          >
            <n.icon className="size-5" aria-hidden />
            {n.short ?? n.label}
          </Link>
        ))}
      </nav>
    </div>
  );
}

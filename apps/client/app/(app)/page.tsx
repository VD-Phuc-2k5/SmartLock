'use client';

import { useCallback, useEffect, useRef, useState } from 'react';
import Link from 'next/link';
import {
  CircleAlert,
  KeyRound,
  ScanFace,
  ShieldAlert,
  UserX,
} from 'lucide-react';
import { AccessList } from '@/components/AccessList';
import { HourChart, WeekChart } from '@/components/charts';
import {
  DeviceBadge,
  EmptyState,
  ErrorState,
  PageHeader,
  Panel,
  RelativeTime,
  Section,
  Skeleton,
} from '@/components/ui';
import { api, errorText } from '@/lib/api';
import { useAuth } from '@/lib/auth';
import { useEvent } from '@/lib/events';
import { METHOD_LABEL } from '@/lib/format';
import type { AccessMethod, Device, Overview } from '@/lib/types';

function greeting() {
  const h = Number(
    new Intl.DateTimeFormat('en-GB', {
      timeZone: 'Asia/Ho_Chi_Minh',
      hour: 'numeric',
    }).format(new Date()),
  );
  return h < 11
    ? 'Chào buổi sáng'
    : h < 14
      ? 'Chào buổi trưa'
      : h < 18
        ? 'Chào buổi chiều'
        : 'Chào buổi tối';
}

function Stat({
  label,
  value,
  children,
}: {
  label: string;
  value?: React.ReactNode;
  children?: React.ReactNode;
}) {
  return (
    <div className="flex flex-col gap-1 px-5 py-4">
      <span className="text-fg-muted">{label}</span>
      {value !== undefined && (
        <span className="text-3xl font-semibold tabular-nums">{value}</span>
      )}
      {children}
    </div>
  );
}

export default function OverviewPage() {
  const { me, isAdmin } = useAuth();
  const [data, setData] = useState<Overview | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [fresh, setFresh] = useState<Set<number>>(new Set());
  const timer = useRef<number | undefined>(undefined);

  const load = useCallback(async () => {
    try {
      setData(await api.overview());
      setError(null);
    } catch (err) {
      setError(err);
    }
  }, []);

  useEffect(() => {
    void load();
    return () => window.clearTimeout(timer.current);
  }, [load]);

  // Có lượt mới: tải lại số liệu (gom các sự kiện sát nhau), đánh dấu dòng mới.
  useEvent<{ id: number }>('access', (log) => {
    setFresh((s) => new Set(s).add(log.id));
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => void load(), 400);
  });
  useEvent<Device>('device', (d) =>
    setData((o) =>
      o
        ? {
            ...o,
            devices: o.devices.some((x) => x.id === d.id)
              ? o.devices.map((x) => (x.id === d.id ? d : x))
              : [...o.devices, d],
          }
        : o,
    ),
  );

  const header = (
    <PageHeader
      title="Tổng quan"
      description={`${greeting()}, ${me?.user.fullName}. ${isAdmin ? 'Tình hình khóa cửa trong 7 ngày qua.' : 'Các lượt ra vào của bạn trong 7 ngày qua.'}`}
    />
  );

  if (error && !data) {
    return (
      <>
        {header}
        <ErrorState message={errorText(error)} onRetry={() => void load()} />
      </>
    );
  }
  if (!data) {
    return (
      <>
        {header}
        <div className="space-y-6" aria-busy="true">
          <Skeleton className="h-24 w-full" />
          <div className="grid gap-6 lg:grid-cols-[2fr_1fr]">
            <Skeleton className="h-64" />
            <Skeleton className="h-64" />
          </div>
        </div>
      </>
    );
  }

  const device = data.devices[0];
  const methods = Object.entries(data.byMethod) as [AccessMethod, number][];
  const totalMethods = methods.reduce((s, [, n]) => s + n, 0);
  const alerts = isAdmin ? buildAlerts(data) : [];

  return (
    <>
      {header}

      <Panel className="mb-8 grid grid-cols-2 lg:grid-cols-4 [&>*]:border-border max-lg:[&>*:nth-child(even)]:border-l max-lg:[&>*:nth-child(n+3)]:border-t lg:[&>*+*]:border-l">
        <Stat label="Được vào hôm nay" value={data.today.granted} />
        <Stat label="Bị từ chối hôm nay" value={data.today.denied} />
        <Stat label="Khóa cửa">
          <div className="flex flex-col items-start gap-1">
            <DeviceBadge online={device?.online} />
            {device?.lastSeen && (
              <span className="text-xs text-fg-muted">
                Tín hiệu cuối: <RelativeTime value={device.lastSeen} />
              </span>
            )}
          </div>
        </Stat>
        <Stat
          label={isAdmin ? 'Lượt được vào gần nhất' : 'Lần bạn vào gần nhất'}
        >
          <span className="text-lg font-semibold">
            {data.lastAccess ? (
              <RelativeTime value={data.lastAccess} />
            ) : (
              'Chưa có'
            )}
          </span>
        </Stat>
      </Panel>

      {alerts.length > 0 && (
        <Section title="Cần chú ý" className="mb-8">
          <ul className="divide-y divide-border rounded-lg border border-border bg-surface">
            {alerts.map((a) => (
              <li key={a.key} className="flex items-center gap-3 px-4 py-3">
                <a.icon
                  className={`size-4 shrink-0 ${a.tone === 'danger' ? 'text-danger' : 'text-warning'}`}
                  aria-hidden
                />
                <p className="flex-1">{a.text}</p>
                {a.href && (
                  <Link
                    href={a.href}
                    className="font-medium text-accent hover:underline"
                  >
                    {a.action}
                  </Link>
                )}
              </li>
            ))}
          </ul>
        </Section>
      )}

      <div className="grid gap-10 lg:grid-cols-[3fr_2fr]">
        <div className="space-y-10">
          <Section title="Lượt ra vào 7 ngày qua">
            <WeekChart week={data.week} />
          </Section>
          <Section title="Giờ hay ra vào">
            <HourChart byHour={data.byHour} />
          </Section>
          {totalMethods > 0 && (
            <Section title="Cách mở cửa">
              <ul className="space-y-2">
                {methods
                  .sort((a, b) => b[1] - a[1])
                  .map(([m, n]) => (
                    <li
                      key={m}
                      className="grid grid-cols-[10rem_1fr_3rem] items-center gap-3"
                    >
                      <span className="text-fg-muted">{METHOD_LABEL[m]}</span>
                      <span className="h-2 rounded-sm bg-surface-muted">
                        <span
                          className="block h-2 rounded-sm bg-series-granted"
                          style={{ width: `${(n / totalMethods) * 100}%` }}
                        />
                      </span>
                      <span className="text-right tabular-nums">{n}</span>
                    </li>
                  ))}
              </ul>
            </Section>
          )}
        </div>

        <Section
          title="Hoạt động gần đây"
          actions={
            <Link
              href="/history"
              className="font-medium text-accent hover:underline"
            >
              Xem tất cả
            </Link>
          }
        >
          {data.recent.length === 0 ? (
            <EmptyState
              title={
                isAdmin
                  ? 'Chưa có lượt ra vào nào. Lượt đầu tiên sẽ hiện ở đây ngay khi có người quẹt thẻ.'
                  : 'Bạn chưa có lượt ra vào nào.'
              }
            />
          ) : (
            <AccessList
              logs={data.recent}
              showUser={isAdmin}
              freshIds={fresh}
            />
          )}
        </Section>
      </div>
    </>
  );
}

function buildAlerts(o: Overview) {
  const out: {
    key: string;
    icon: React.ComponentType<{ className?: string }>;
    tone: 'warning' | 'danger';
    text: string;
    href?: string;
    action?: string;
  }[] = [];
  for (const b of o.deniedBursts ?? []) {
    out.push({
      key: 'burst-' + b.cardUid,
      icon: ShieldAlert,
      tone: 'danger',
      text: `Thẻ ${b.cardUid}${b.user ? ` của ${b.user.fullName}` : ''} bị từ chối ${b.count} lần trong 1 giờ qua.`,
      href: '/history?cardUid=' + encodeURIComponent(b.cardUid),
      action: 'Xem lịch sử',
    });
  }
  if (o.devices.some((d) => d.online === false)) {
    out.push({
      key: 'offline',
      icon: CircleAlert,
      tone: 'danger',
      text: 'Khóa cửa đang mất kết nối. Kiểm tra nguồn điện và Wi-Fi của mạch.',
    });
  }
  if (o.cards?.pending) {
    out.push({
      key: 'pending',
      icon: KeyRound,
      tone: 'warning',
      text: `${o.cards.pending} thẻ đã quét nhưng chưa gắn người dùng.`,
      href: '/enroll',
      action: 'Gắn thẻ',
    });
  }
  if (o.users?.withoutCard) {
    out.push({
      key: 'nocard',
      icon: UserX,
      tone: 'warning',
      text: `${o.users.withoutCard} người dùng chưa có thẻ đang hoạt động.`,
      href: '/users',
      action: 'Xem người dùng',
    });
  }
  if (o.users?.withoutFace) {
    out.push({
      key: 'noface',
      icon: ScanFace,
      tone: 'warning',
      text: `${o.users.withoutFace} người dùng chưa đăng ký khuôn mặt nên chưa mở được cửa.`,
      href: '/face',
      action: 'Đăng ký khuôn mặt',
    });
  }
  return out;
}

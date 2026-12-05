'use client';

import { useCallback, useEffect, useState } from 'react';
import Link from 'next/link';
import {
  CircleCheck,
  CreditCard,
  Nfc,
  ScanFace,
  TriangleAlert,
  UserPlus,
} from 'lucide-react';
import { MasterVerify } from '@/components/MasterVerify';
import {
  Button,
  ConfirmModal,
  DeviceBadge,
  EmptyState,
  ErrorState,
  Field,
  Input,
  PageHeader,
  Panel,
  RelativeTime,
  Section,
  Select,
  Skeleton,
  Stepper,
  useCountdown,
} from '@/components/ui';
import { useToast } from '@/components/ui/toast';
import { api, ApiError, errorText } from '@/lib/api';
import { useAuth } from '@/lib/auth';
import { useEvent } from '@/lib/events';
import type { Card, Device, EnrollStatus, User } from '@/lib/types';

const STEPS = [
  'Mật khẩu master',
  'Mã OTP',
  'Quét thẻ',
  'Gắn người dùng',
  'Xong',
];

export default function EnrollPage() {
  const { elevated, refresh } = useAuth();
  const toast = useToast();
  const [verifyStep, setVerifyStep] = useState<0 | 1>(0);
  const [devices, setDevices] = useState<Device[] | null>(null);
  const [deviceId, setDeviceId] = useState('');
  const [session, setSession] = useState<EnrollStatus | null>(null);
  const [scanned, setScanned] = useState<Card | null>(null);
  const [assigned, setAssigned] = useState<Card | null>(null);
  const [cards, setCards] = useState<Card[] | null>(null);
  const [loadError, setLoadError] = useState<unknown>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [starting, setStarting] = useState(false);

  const load = useCallback(async () => {
    setLoadError(null);
    try {
      const [d, e, c] = await Promise.all([
        api.devices(),
        api.enroll(),
        api.cards(),
      ]);
      setDevices(d);
      setDeviceId(
        (cur) => cur || d.find((x) => x.online)?.id || d[0]?.id || '',
      );
      setCards(c);
      // Mở lại trang giữa chừng: tiếp tục phiên còn hạn.
      if (
        e &&
        (e.state === 'started' || e.state === 'ready') &&
        e.expiresAt > Date.now()
      )
        setSession(e);
    } catch (err) {
      setLoadError(err);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  useEvent<{ cards: Card[] }>('cards', (d) => setCards(d.cards));
  useEvent<Device>('device', (d) =>
    setDevices((list) =>
      list?.some((x) => x.id === d.id)
        ? list.map((x) => (x.id === d.id ? d : x))
        : [...(list ?? []), d],
    ),
  );
  useEvent<{ card: Card; added: boolean }>('card.scanned', ({ card }) => {
    // Chỉ nhận thẻ quét ở đúng khóa cửa của phiên này.
    if (!session || (card.deviceId && card.deviceId !== session.deviceId))
      return;
    setSession(null);
    setScanned(card);
    setAssigned(null);
  });
  useEvent<EnrollStatus>('enroll', (s) => {
    if (!session || (s.deviceId && s.deviceId !== session.deviceId)) return;
    if (s.state === 'ready')
      setSession((cur) => (cur ? { ...cur, state: 'ready' } : cur));
    if (s.state === 'timeout') {
      setSession(null);
      setNotice(
        'Hết 60 giây mà chưa thấy thẻ. Bấm Bắt đầu quét thẻ để thử lại.',
      );
    }
    if (s.state === 'busy') {
      setSession(null);
      setNotice(
        'Khóa cửa đang bận (có người đang dùng). Đợi một lát rồi thử lại.',
      );
    }
    if (s.state === 'cancelled') setSession(null);
  });

  const countdown = useCountdown(session?.expiresAt ?? null);
  useEffect(() => {
    if (session && countdown === 0 && session.expiresAt < Date.now()) {
      setSession(null);
      setNotice(
        'Hết 60 giây mà chưa thấy thẻ. Bấm Bắt đầu quét thẻ để thử lại.',
      );
    }
  }, [countdown, session]);

  async function start() {
    setStarting(true);
    setNotice(null);
    try {
      setSession(await api.startEnroll(deviceId || undefined));
    } catch (err) {
      if (err instanceof ApiError && err.status === 403) await refresh();
      toast(errorText(err), 'error');
    } finally {
      setStarting(false);
    }
  }

  async function cancel() {
    const id = session?.deviceId;
    setSession(null);
    try {
      await api.cancelEnroll(id);
    } catch (err) {
      toast(errorText(err), 'error');
    }
  }

  const step = !elevated ? verifyStep : assigned ? 4 : scanned ? 3 : 2;
  const pending = cards?.filter((c) => c.status === 'pending') ?? [];

  return (
    <>
      <PageHeader
        title="Đăng ký thẻ"
        description="Quét thẻ mới ở khóa cửa rồi gắn thẻ cho một người dùng."
      />
      <Stepper steps={STEPS} current={step} />

      <Panel className="mb-10 p-5 sm:p-6">
        {!elevated ? (
          <MasterVerify onStep={setVerifyStep} />
        ) : assigned ? (
          <Done
            card={assigned}
            onAgain={() => {
              setAssigned(null);
              setScanned(null);
            }}
          />
        ) : scanned ? (
          <AssignStep
            card={scanned}
            onCancel={() => setScanned(null)}
            onAssigned={(c) => {
              setAssigned(c);
              toast('Đã gắn thẻ ' + c.uid + ' cho ' + (c.user?.fullName ?? ''));
            }}
          />
        ) : session ? (
          <div className="flex flex-col items-start gap-4" aria-live="polite">
            <div className="flex items-center gap-3">
              <span className="flex size-12 items-center justify-center rounded-lg bg-accent-soft text-accent">
                <Nfc className="size-6" aria-hidden />
              </span>
              <div>
                <p className="text-xl font-semibold">Đưa thẻ lại gần đầu đọc</p>
                <p className="text-fg-muted">
                  {session.state === 'ready'
                    ? 'Khóa cửa đang chờ thẻ.'
                    : 'Đang báo khóa cửa chuyển sang chế độ đăng ký...'}{' '}
                  Còn{' '}
                  <span className="font-medium text-fg tabular-nums">
                    {countdown}
                  </span>{' '}
                  giây.
                </p>
              </div>
            </div>
            <div
              className="h-1 w-full max-w-md overflow-hidden rounded-sm bg-surface-muted"
              aria-hidden
            >
              <div
                className="h-1 bg-accent transition-[width] duration-300"
                style={{ width: (countdown / 60) * 100 + '%' }}
              />
            </div>
            <Button onClick={() => void cancel()}>Hủy</Button>
          </div>
        ) : loadError ? (
          <ErrorState
            message={errorText(loadError)}
            onRetry={() => void load()}
          />
        ) : !devices ? (
          <Skeleton className="h-24 w-full max-w-md" />
        ) : devices.length === 0 ? (
          <ErrorState
            message="Chưa thấy khóa cửa nào kết nối với server. Kiểm tra mạch đã bật, có Wi-Fi và cùng MQTT broker."
            onRetry={() => void load()}
          />
        ) : (
          <div className="flex max-w-md flex-col items-start gap-4">
            {notice && (
              <p className="flex items-start gap-2 text-warning" role="status">
                <TriangleAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
                {notice}
              </p>
            )}
            {devices.length > 1 ? (
              <div className="w-full">
                <Field label="Khóa cửa">
                  {(id) => (
                    <Select
                      id={id}
                      value={deviceId}
                      onChange={(e) => setDeviceId(e.target.value)}
                    >
                      {devices.map((d) => (
                        <option key={d.id} value={d.id}>
                          {d.id} {d.online ? '(đang kết nối)' : '(mất kết nối)'}
                        </option>
                      ))}
                    </Select>
                  )}
                </Field>
              </div>
            ) : (
              <p className="flex items-center gap-2">
                Khóa cửa <span className="font-mono">{devices[0].id}</span>
                <DeviceBadge online={devices[0].online} />
              </p>
            )}
            <p className="text-fg-muted">
              Bấm nút bên dưới, sau đó đưa thẻ mới lại gần đầu đọc trong vòng 60
              giây.
            </p>
            <Button
              variant="primary"
              size="lg"
              loading={starting}
              onClick={() => void start()}
              icon={<CreditCard className="size-5" aria-hidden />}
            >
              Bắt đầu quét thẻ
            </Button>
          </div>
        )}
      </Panel>

      <PendingCards
        cards={cards}
        pending={pending}
        canAssign={elevated && !session && !scanned}
        onAssign={(c) => {
          setAssigned(null);
          setScanned(c);
          window.scrollTo({ top: 0, behavior: 'smooth' });
        }}
      />
    </>
  );
}

function AssignStep({
  card,
  onCancel,
  onAssigned,
}: {
  card: Card;
  onCancel: () => void;
  onAssigned: (c: Card) => void;
}) {
  const { refresh } = useAuth();
  const [users, setUsers] = useState<User[] | null>(null);
  const [userId, setUserId] = useState('');
  const [creating, setCreating] = useState(false);
  const [fullName, setFullName] = useState('');
  const [email, setEmail] = useState('');
  const [phone, setPhone] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    api.users().then(
      (u) => {
        const active = u.filter((x) => x.active);
        setUsers(active);
        if (active.length === 0) setCreating(true);
      },
      (err) => setError(errorText(err)),
    );
  }, []);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      let id = userId;
      if (creating) {
        const u = await api.createUser({
          fullName: fullName.trim(),
          email: email.trim(),
          phone: phone.trim(),
        });
        id = u.id;
        setUsers((list) => [...(list ?? []), u]);
        setCreating(false);
        setUserId(u.id);
      }
      onAssigned(await api.assignCard(card.uid, id));
    } catch (err) {
      setError(errorText(err));
      if (err instanceof ApiError && err.status === 403) await refresh();
    } finally {
      setBusy(false);
    }
  }

  return (
    <form onSubmit={submit} className="flex max-w-md flex-col gap-4">
      <div className="flex items-center gap-3">
        <span className="flex size-10 items-center justify-center rounded-md bg-success-soft text-success">
          <CircleCheck className="size-5" aria-hidden />
        </span>
        <div>
          <p className="text-base font-semibold">
            Đã đọc thẻ <span className="font-mono">{card.uid}</span>
          </p>
          <p className="text-fg-muted">
            {card.user
              ? 'Thẻ này đang thuộc ' +
                card.user.fullName +
                '. Gắn lại sẽ chuyển thẻ sang người mới.'
              : 'Chọn người sẽ dùng thẻ này.'}
          </p>
        </div>
      </div>
      {error && <ErrorState message={error} />}
      {!users ? (
        <Skeleton className="h-16 w-full" />
      ) : creating ? (
        <>
          <Field label="Họ tên">
            {(id) => (
              <Input
                id={id}
                required
                value={fullName}
                onChange={(e) => setFullName(e.target.value)}
                autoFocus
              />
            )}
          </Field>
          <Field
            label="Email"
            hint="Dùng để đăng nhập web xem lịch sử. Đặt mật khẩu sau ở trang Người dùng."
          >
            {(id, d) => (
              <Input
                id={id}
                aria-describedby={d}
                type="email"
                required
                value={email}
                onChange={(e) => setEmail(e.target.value)}
              />
            )}
          </Field>
          <Field label="Số điện thoại (không bắt buộc)">
            {(id) => (
              <Input
                id={id}
                type="tel"
                value={phone}
                onChange={(e) => setPhone(e.target.value)}
              />
            )}
          </Field>
          {users.length > 0 && (
            <button
              type="button"
              onClick={() => setCreating(false)}
              className="self-start font-medium text-accent hover:underline"
            >
              Chọn người dùng có sẵn
            </button>
          )}
        </>
      ) : (
        <>
          <Field label="Người dùng">
            {(id) => (
              <Select
                id={id}
                required
                value={userId}
                onChange={(e) => setUserId(e.target.value)}
              >
                <option value="" disabled>
                  Chọn người dùng
                </option>
                {users.map((u) => (
                  <option key={u.id} value={u.id}>
                    {u.fullName} ({u.email})
                  </option>
                ))}
              </Select>
            )}
          </Field>
          <button
            type="button"
            onClick={() => setCreating(true)}
            className="inline-flex items-center gap-1.5 self-start font-medium text-accent hover:underline"
          >
            <UserPlus className="size-4" aria-hidden />
            Thêm người dùng mới
          </button>
        </>
      )}
      <div className="flex gap-2">
        <Button
          type="submit"
          variant="primary"
          loading={busy}
          disabled={!users || (!creating && !userId)}
        >
          Gắn thẻ
        </Button>
        <Button onClick={onCancel}>Để sau</Button>
      </div>
    </form>
  );
}

function Done({ card, onAgain }: { card: Card; onAgain: () => void }) {
  return (
    <div className="flex max-w-lg flex-col items-start gap-4">
      <div className="flex items-center gap-3">
        <span className="flex size-10 items-center justify-center rounded-md bg-success-soft text-success">
          <CircleCheck className="size-5" aria-hidden />
        </span>
        <div>
          <p className="text-base font-semibold">
            Đã gắn thẻ <span className="font-mono">{card.uid}</span> cho{' '}
            {card.user?.fullName}
          </p>
          <p className="text-fg-muted">
            {card.faceSamples > 0
              ? 'Thẻ đã có mẫu khuôn mặt nên dùng được ngay.'
              : 'Bước cuối: đăng ký khuôn mặt cho thẻ này. Khi quẹt thẻ, khóa cửa sẽ đối chiếu khuôn mặt trước khi mở.'}
          </p>
        </div>
      </div>
      <div className="flex flex-wrap gap-2">
        {card.faceSamples === 0 && (
          <Link
            href={'/face?uid=' + encodeURIComponent(card.uid)}
            className="inline-flex h-10 items-center gap-2 rounded-md bg-accent px-4 font-medium text-accent-fg hover:opacity-90"
          >
            <ScanFace className="size-4" aria-hidden />
            Đăng ký khuôn mặt
          </Link>
        )}
        <Button onClick={onAgain}>Đăng ký thẻ khác</Button>
      </div>
    </div>
  );
}

function PendingCards({
  cards,
  pending,
  canAssign,
  onAssign,
}: {
  cards: Card[] | null;
  pending: Card[];
  canAssign: boolean;
  onAssign: (c: Card) => void;
}) {
  const toast = useToast();
  const [deleting, setDeleting] = useState<Card | null>(null);
  const [busy, setBusy] = useState(false);

  async function remove() {
    if (!deleting) return;
    setBusy(true);
    try {
      await api.deleteCard(deleting.uid);
      toast('Đã xóa thẻ ' + deleting.uid);
      setDeleting(null);
    } catch (err) {
      toast(errorText(err), 'error');
    } finally {
      setBusy(false);
    }
  }

  return (
    <Section title="Thẻ chưa gán người dùng">
      {!cards ? (
        <Skeleton className="h-20 w-full" />
      ) : pending.length === 0 ? (
        <EmptyState title="Không có thẻ nào đang chờ. Thẻ quét xong mà chưa gắn sẽ nằm ở đây." />
      ) : (
        <ul className="divide-y divide-border rounded-lg border border-border bg-surface">
          {pending.map((c) => (
            <li
              key={c.uid}
              className="flex flex-wrap items-center gap-3 px-4 py-3"
            >
              <CreditCard className="size-4 text-fg-muted" aria-hidden />
              <span className="font-mono">{c.uid}</span>
              <span className="text-xs text-fg-muted">
                Quét <RelativeTime value={c.scannedAt} />
                {c.deviceId && <> ở {c.deviceId}</>}
              </span>
              <span className="ml-auto flex gap-1">
                <Button
                  variant="ghost"
                  disabled={!canAssign}
                  title={canAssign ? undefined : 'Xác thực master trước'}
                  onClick={() => onAssign(c)}
                >
                  Gắn người dùng
                </Button>
                <Button
                  variant="ghost"
                  className="text-danger hover:text-danger"
                  onClick={() => setDeleting(c)}
                >
                  Xóa
                </Button>
              </span>
            </li>
          ))}
        </ul>
      )}
      <ConfirmModal
        open={!!deleting}
        busy={busy}
        title={'Xóa thẻ ' + (deleting?.uid ?? '') + '?'}
        consequence="Thẻ bị xóa khỏi hệ thống. Muốn dùng lại phải quét đăng ký lại từ đầu."
        confirmLabel="Xóa thẻ"
        onConfirm={() => void remove()}
        onClose={() => setDeleting(null)}
      />
    </Section>
  );
}

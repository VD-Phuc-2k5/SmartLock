'use client';

import { Suspense, useEffect, useMemo, useState } from 'react';
import { useSearchParams } from 'next/navigation';
import { CircleCheck, CircleX, ScanFace, VideoOff } from 'lucide-react';
import { MasterVerify } from '@/components/MasterVerify';
import {
  Badge,
  Button,
  cx,
  EmptyState,
  ErrorState,
  Field,
  PageHeader,
  Select,
  Skeleton,
} from '@/components/ui';
import { useToast } from '@/components/ui/toast';
import { api, ApiError, errorText } from '@/lib/api';
import { useAuth } from '@/lib/auth';
import { useEvent } from '@/lib/events';
import { FACE_POSES, faceText } from '@/lib/format';
import type { Card, Device, FaceStatus } from '@/lib/types';
import { useCameraStream } from '@/lib/useCameraStream';

type Tone = 'idle' | 'ok' | 'bad';

const FACE_TIMEOUT_MS = 90_000;

function CameraControls({
  disabled,
  deviceId,
}: {
  disabled: boolean;
  deviceId?: string;
}) {
  const toast = useToast();
  const [devices, setDevices] = useState<Device[]>([]);
  const [selected, setSelected] = useState('');
  const [busy, setBusy] = useState(false);
  const [cameraState, setCameraState] = useState('IDLE');
  const [notice, setNotice] = useState('');
  const target =
    deviceId || selected || (devices.length === 1 ? devices[0].id : '');

  useEffect(() => {
    let cancelled = false;
    void api
      .devices()
      .then((d) => {
        if (!cancelled) setDevices(d);
      })
      .catch(() => undefined);
    const update = async () => {
      try {
        const s = await api.cameraState();
        if (!cancelled) setCameraState(s.state);
      } catch {
        /* Connection errors are shown when issuing a command. */
      }
    };
    void update();
    const timer = window.setInterval(() => void update(), 1000);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
    };
  }, []);

  async function command(action: 'start' | 'capture' | 'stop') {
    setBusy(true);
    setNotice('');
    try {
      if (action === 'start') await api.startCamera(target);
      else if (action === 'capture') await api.captureCamera(target);
      else await api.stopCamera(target);
      setNotice(
        action === 'start'
          ? 'Đã gửi lệnh bật camera. Đang chờ hình từ mạch...'
          : action === 'capture'
            ? 'Đã gửi lệnh chụp ảnh.'
            : 'Đã gửi lệnh tắt camera.',
      );
    } catch (err) {
      toast(errorText(err), 'error');
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="mt-4 space-y-3">
      {!deviceId && devices.length > 1 && (
        <Field label="Camera của khóa cửa">
          {(id) => (
            <Select
              id={id}
              value={selected}
              disabled={disabled || busy}
              onChange={(e) => setSelected(e.target.value)}
            >
              <option value="">Chọn khóa cửa</option>
              {devices.map((d) => (
                <option key={d.id} value={d.id}>
                  {d.id}
                </option>
              ))}
            </Select>
          )}
        </Field>
      )}
      <div className="flex flex-wrap justify-center gap-2">
        <Button
          variant="primary"
          disabled={disabled || busy || !target}
          onClick={() => void command('start')}
        >
          Bật camera
        </Button>
        <Button
          disabled={disabled || busy || !target}
          onClick={() => void command('capture')}
        >
          Chụp ảnh
        </Button>
        <Button
          disabled={disabled || busy || !target}
          onClick={() => void command('stop')}
        >
          Tắt camera
        </Button>
      </div>
      <p className="text-center text-sm text-fg-muted" aria-live="polite">
        {disabled
          ? 'Camera đang dùng cho phiên khuôn mặt. Dùng nút chụp của phiên bên dưới.'
          : cameraState === 'STREAMING'
            ? 'Camera đang truyền hình xem trước.'
            : notice || 'Bấm Bật camera để xem hình từ khóa cửa.'}
      </p>
    </div>
  );
}

/** Camera của khóa cửa + khung oval căn mặt; viền oval đổi màu theo trạng thái. */
function CameraOval({
  tone,
  children,
}: {
  tone: Tone;
  children?: React.ReactNode;
}) {
  const { videoRef, state } = useCameraStream();
  const failed =
    state === 'failed' || state === 'disconnected' || state === 'closed';
  return (
    <div className="relative mx-auto aspect-[4/3] w-full max-w-xl overflow-hidden rounded-lg bg-black">
      <video
        ref={videoRef}
        className="size-full object-cover"
        autoPlay
        playsInline
        muted
      />
      {failed && (
        <div className="absolute inset-x-0 bottom-0 z-10 flex items-center justify-center gap-2 bg-black/70 px-4 py-2.5 text-center text-sm text-white">
          <VideoOff className="size-5" aria-hidden />
          Không xem được camera của khóa cửa. Đăng ký vẫn chạy bình thường, hãy
          nhìn vào camera trên mạch.
        </div>
      )}
      {/* Khung oval: hướng dẫn căn mặt (ngoại lệ có chủ đích của thang bo góc). */}
      <div
        aria-hidden
        className={cx(
          'pointer-events-none absolute top-1/2 left-1/2 h-[78%] w-[46%] -translate-x-1/2 -translate-y-1/2 rounded-[50%] border-4 shadow-[0_0_0_9999px_rgba(0,0,0,0.35)] transition-colors',
          tone === 'ok' && 'border-success',
          tone === 'bad' && 'border-danger',
          tone === 'idle' && 'border-white/60',
        )}
      />
      {children}
    </div>
  );
}

function PoseProgress({
  done,
  current,
}: {
  done: number;
  current: number | null;
}) {
  return (
    <ol
      className="mx-auto mt-5 grid max-w-xl grid-cols-5 gap-2"
      aria-label="Tiến trình 5 tư thế"
    >
      {FACE_POSES.map((p, i) => {
        const isDone = i < done;
        const isCurrent = current === i && !isDone;
        return (
          <li
            key={p}
            className="flex flex-col items-center gap-1.5 text-center text-xs"
            aria-current={isCurrent ? 'step' : undefined}
          >
            <span
              className={cx(
                'h-1.5 w-full rounded-sm',
                isDone ? 'bg-success' : isCurrent ? 'bg-accent' : 'bg-border',
              )}
            />
            <span
              className={cx(
                isDone
                  ? 'text-success'
                  : isCurrent
                    ? 'font-medium text-fg'
                    : 'text-fg-muted',
              )}
            >
              {isDone && (
                <CircleCheck
                  className="mr-0.5 inline size-3.5 align-[-2px]"
                  aria-label="Xong"
                />
              )}
              {p}
            </span>
          </li>
        );
      })}
    </ol>
  );
}

function toneOf(s: FaceStatus | null): Tone {
  if (!s) return 'idle';
  if (
    s.state === 'capturing' ||
    s.state === 'sample' ||
    s.state === 'matched' ||
    s.state === 'done'
  )
    return 'ok';
  if (s.state === 'mismatch' || s.state === 'failed' || s.state === 'busy')
    return 'bad';
  return 'idle';
}

// ---------- Admin: đăng ký khuôn mặt cho một thẻ ----------

function AdminFace() {
  const { elevated, refresh } = useAuth();
  const toast = useToast();
  const params = useSearchParams();
  const [cards, setCards] = useState<Card[] | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [uid, setUid] = useState(params.get('uid') ?? '');
  const [running, setRunning] = useState(false);
  const [starting, setStarting] = useState(false);
  const [capturing, setCapturing] = useState(false);
  const [status, setStatus] = useState<FaceStatus | null>(null);
  const [result, setResult] = useState<{
    ok: boolean;
    samples: number;
    message: string;
  } | null>(null);
  const deviceId = cards?.find((c) => c.uid === uid)?.deviceId || undefined;

  useEffect(() => {
    api.cards('active').then(setCards, setError);
  }, []);
  useEvent<{ cards: Card[] }>('cards', (d) =>
    setCards(d.cards.filter((c) => c.status === 'active')),
  );

  useEvent<FaceStatus>('face', (s) => {
    if (!running || s.phase !== 'enroll' || (s.uid && s.uid !== uid)) return;
    if (deviceId && s.deviceId !== deviceId) return;
    setStatus(s);
    if (s.state === 'done' || s.state === 'failed' || s.state === 'busy') {
      setRunning(false);
      const ok = s.state === 'done';
      setResult({
        ok,
        samples: s.sample,
        message:
          s.state === 'busy'
            ? 'Khóa cửa đang bận (có người đang dùng). Đợi một lát rồi thử lại.'
            : faceText(s.message),
      });
      if (ok)
        toast('Đã đăng ký khuôn mặt (' + s.sample + '/' + s.total + ' mẫu)');
    }
  });

  // Mạch không phản hồi: tự dừng để không treo màn hình.
  useEffect(() => {
    if (!running) return;
    const t = window.setTimeout(() => {
      setRunning(false);
      // Bảo mạch thoát chế độ đăng ký, tránh lần sau bị báo bận.
      void api.cancelFace(deviceId).catch(() => undefined);
      setResult({
        ok: false,
        samples: 0,
        message:
          'Khóa cửa không phản hồi. Kiểm tra mạch đã bật và có Wi-Fi rồi thử lại.',
      });
    }, FACE_TIMEOUT_MS);
    return () => window.clearTimeout(t);
  }, [running, status, deviceId]);

  async function start() {
    setStarting(true);
    setResult(null);
    setStatus(null);
    // Bật trước khi gọi API: sự kiện "face" có thể tới trước phản hồi 202.
    setRunning(true);
    try {
      await api.startFaceEnroll(uid, deviceId);
    } catch (err) {
      setRunning(false);
      if (err instanceof ApiError && err.status === 403) await refresh();
      toast(errorText(err), 'error');
    } finally {
      setStarting(false);
    }
  }

  async function cancel() {
    setRunning(false);
    setStatus(null);
    try {
      await api.cancelFace(deviceId);
    } catch (err) {
      toast(errorText(err), 'error');
    }
  }

  const card = cards?.find((c) => c.uid === uid);

  async function capture() {
    setCapturing(true);
    try {
      await api.captureFace(deviceId);
    } catch (err) {
      toast(errorText(err), 'error');
    } finally {
      setCapturing(false);
    }
  }
  const done =
    status?.state === 'sample' ||
    status?.state === 'done' ||
    status?.state === 'failed'
      ? status.sample
      : (status?.sample ?? 0);
  const instruction = running
    ? status
      ? status.state === 'capturing'
        ? 'Giữ yên, đang chụp...'
        : faceText(status.message || 'Look here')
      : 'Đang báo khóa cửa bắt đầu...'
    : null;

  return (
    <>
      <PageHeader
        title="Khuôn mặt"
        description="Đăng ký khuôn mặt cho thẻ. Khi quẹt thẻ, khóa cửa sẽ đối chiếu khuôn mặt trước khi mở."
      />
      {elevated && (
        <div className="mx-auto mb-6 max-w-xl">
          <CameraOval
            tone={result ? (result.ok ? 'ok' : 'bad') : toneOf(status)}
          />
          <CameraControls disabled={running || starting} deviceId={deviceId} />
        </div>
      )}
      {!elevated ? (
        <div className="max-w-xl rounded-lg border border-border bg-surface p-5">
          <p className="mb-4 font-medium">
            Xác thực quản trị trước khi đăng ký khuôn mặt
          </p>
          <MasterVerify />
        </div>
      ) : error ? (
        <ErrorState message={errorText(error)} />
      ) : !cards ? (
        <Skeleton className="h-80 w-full max-w-xl" />
      ) : cards.length === 0 ? (
        <EmptyState title="Chưa có thẻ nào đang dùng. Đăng ký thẻ và gắn cho người dùng trước." />
      ) : (
        <div className="mx-auto max-w-xl">
          <div className="mb-4 flex flex-wrap items-end gap-3">
            <div className="min-w-0 flex-1">
              <Field label="Thẻ cần đăng ký khuôn mặt">
                {(id) => (
                  <Select
                    id={id}
                    value={uid}
                    disabled={running}
                    onChange={(e) => setUid(e.target.value)}
                  >
                    <option value="" disabled>
                      Chọn thẻ
                    </option>
                    {cards.map((c) => (
                      <option key={c.uid} value={c.uid}>
                        {c.user?.fullName ?? 'Không rõ chủ'} · {c.uid}
                        {c.faceSamples > 0
                          ? ' · đã có ' + c.faceSamples + ' mẫu'
                          : ''}
                      </option>
                    ))}
                  </Select>
                )}
              </Field>
            </div>
            {card && card.faceSamples > 0 && !running && (
              <Badge tone="success">
                Đã có khuôn mặt, đăng ký lại sẽ thay mẫu cũ
              </Badge>
            )}
          </div>

          <p
            className="mt-4 min-h-8 text-center text-xl font-semibold"
            aria-live="polite"
          >
            {result ? (
              <span
                className={cx(
                  'inline-flex items-center gap-2',
                  result.ok ? 'text-success' : 'text-danger',
                )}
              >
                {result.ok ? (
                  <CircleCheck className="size-5" aria-hidden />
                ) : (
                  <CircleX className="size-5" aria-hidden />
                )}
                {result.ok ? 'Đã đăng ký khuôn mặt' : result.message}
              </span>
            ) : (
              (instruction ??
              (uid
                ? 'Người dùng đứng trước khóa cửa rồi bấm Bắt đầu.'
                : 'Chọn thẻ để bắt đầu.'))
            )}
          </p>
          {running && (
            <p className="mt-1 text-center text-fg-muted">
              Nhìn vào camera trên khóa cửa rồi bấm Chụp ảnh hoặc phím # trên
              mạch cho từng mẫu.
            </p>
          )}

          <PoseProgress
            done={result?.ok ? 5 : done}
            current={running ? done : null}
          />

          <div className="mt-6 flex justify-center gap-2">
            {running ? (
              <>
                <Button
                  variant="primary"
                  size="lg"
                  loading={capturing}
                  disabled={!status || status.state === 'capturing' || starting}
                  onClick={() => void capture()}
                >
                  Chụp ảnh
                </Button>
                <Button size="lg" onClick={() => void cancel()}>
                  Hủy
                </Button>
              </>
            ) : (
              <Button
                variant="primary"
                size="lg"
                disabled={!uid}
                loading={starting}
                onClick={() => void start()}
                icon={<ScanFace className="size-5" aria-hidden />}
              >
                {result ? 'Đăng ký lại' : 'Bắt đầu đăng ký khuôn mặt'}
              </Button>
            )}
          </div>
        </div>
      )}
    </>
  );
}

// ---------- Người dùng: trạng thái khuôn mặt + nhận diện trực tiếp ----------

function MyFace() {
  const { me } = useAuth();
  const [status, setStatus] = useState<FaceStatus | null>(null);
  const user = me?.user;

  useEvent<FaceStatus>('face', (s) => setStatus(s));
  // Kết quả giữ trên màn hình vài giây rồi về trạng thái chờ.
  useEffect(() => {
    if (!status || !['matched', 'failed', 'done'].includes(status.state))
      return;
    const t = window.setTimeout(() => setStatus(null), 8000);
    return () => window.clearTimeout(t);
  }, [status]);

  const line = useMemo(() => {
    if (!status)
      return 'Quẹt thẻ ở khóa cửa, nhìn vào camera rồi bấm phím # để chụp.';
    if (status.state === 'matched') return 'Khuôn mặt khớp. Cửa đã mở.';
    if (status.state === 'capturing') return 'Giữ yên, đang nhận diện...';
    return faceText(status.message || 'Look here');
  }, [status]);

  return (
    <>
      <PageHeader
        title="Khuôn mặt"
        description="Khóa cửa dùng khuôn mặt của bạn để xác nhận khi quẹt thẻ."
      />
      <div className="mx-auto max-w-xl">
        <div className="mb-4 flex flex-wrap items-center gap-2">
          {user?.faceEnrolled ? (
            <Badge
              tone="success"
              icon={<CircleCheck className="size-3.5" aria-hidden />}
            >
              Đã đăng ký {user.faceSamples}/5 mẫu
            </Badge>
          ) : (
            <Badge
              tone="warning"
              icon={<CircleX className="size-3.5" aria-hidden />}
            >
              Chưa đăng ký khuôn mặt
            </Badge>
          )}
          {!user?.faceEnrolled && (
            <span className="text-fg-muted">
              Nhờ quản trị viên đăng ký giúp bạn ở khóa cửa.
            </span>
          )}
        </div>
        <CameraOval tone={toneOf(status)} />
        <p
          className={cx(
            'mt-4 text-center text-xl font-semibold',
            status?.state === 'matched' && 'text-success',
            toneOf(status) === 'bad' && 'text-danger',
          )}
          aria-live="polite"
        >
          {line}
        </p>
      </div>
    </>
  );
}

function FacePage() {
  const { isAdmin } = useAuth();
  return isAdmin ? <AdminFace /> : <MyFace />;
}

export default function Page() {
  return (
    <Suspense>
      <FacePage />
    </Suspense>
  );
}

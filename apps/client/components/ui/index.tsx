'use client';

import { useEffect, useId, useRef, useState } from 'react';
import {
  Ban,
  CircleAlert,
  CircleCheck,
  CircleX,
  Loader2,
  RefreshCw,
  Wifi,
  WifiOff,
} from 'lucide-react';
import { formatDateTime, formatRelative } from '@/lib/format';

export function cx(...parts: (string | false | null | undefined)[]): string {
  return parts.filter(Boolean).join(' ');
}

// ---------- Button ----------

type ButtonVariant = 'primary' | 'secondary' | 'danger' | 'ghost';

const BUTTON: Record<ButtonVariant, string> = {
  primary: 'bg-accent text-accent-fg hover:opacity-90',
  secondary: 'border border-border bg-surface text-fg hover:bg-surface-muted',
  danger: 'bg-danger text-white hover:opacity-90 dark:text-bg',
  ghost: 'text-fg-muted hover:bg-surface-muted hover:text-fg',
};

export function Button({
  variant = 'secondary',
  size = 'md',
  loading,
  icon,
  className,
  children,
  disabled,
  ...props
}: React.ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: ButtonVariant;
  size?: 'md' | 'lg';
  loading?: boolean;
  icon?: React.ReactNode;
}) {
  return (
    <button
      type="button"
      disabled={disabled || loading}
      className={cx(
        'inline-flex items-center justify-center gap-2 rounded-md font-medium whitespace-nowrap transition-colors disabled:cursor-not-allowed disabled:opacity-50',
        size === 'lg' ? 'h-12 px-5 text-base' : 'h-10 px-4',
        BUTTON[variant],
        className,
      )}
      {...props}
    >
      {loading ? <Loader2 className="size-4 animate-spin" aria-hidden /> : icon}
      {children}
    </button>
  );
}

// ---------- Form ----------

export function Field({
  label,
  hint,
  error,
  children,
}: {
  label: string;
  hint?: string;
  error?: string | null;
  children: (id: string, describedBy?: string) => React.ReactNode;
}) {
  const id = useId();
  const descId = hint || error ? id + '-desc' : undefined;
  return (
    <div className="flex flex-col gap-1.5">
      <label htmlFor={id} className="font-medium">
        {label}
      </label>
      {children(id, descId)}
      {(error || hint) && (
        <p
          id={descId}
          className={cx('text-xs', error ? 'text-danger' : 'text-fg-muted')}
        >
          {error ?? hint}
        </p>
      )}
    </div>
  );
}

export const inputClass =
  'h-10 w-full rounded-md border border-border bg-surface px-3 text-fg placeholder:text-fg-muted/70 aria-invalid:border-danger';

export function Input(props: React.InputHTMLAttributes<HTMLInputElement>) {
  return <input {...props} className={cx(inputClass, props.className)} />;
}

export function Select(props: React.SelectHTMLAttributes<HTMLSelectElement>) {
  return (
    <select {...props} className={cx(inputClass, 'pr-8', props.className)} />
  );
}

// ---------- Status ----------

type Tone = 'success' | 'danger' | 'warning' | 'neutral' | 'accent';

const BADGE: Record<Tone, string> = {
  success: 'bg-success-soft text-success',
  danger: 'bg-danger-soft text-danger',
  warning: 'bg-warning-soft text-warning',
  neutral: 'bg-surface-muted text-fg-muted',
  accent: 'bg-accent-soft text-accent',
};

export function Badge({
  tone = 'neutral',
  icon,
  children,
}: {
  tone?: Tone;
  icon?: React.ReactNode;
  children: React.ReactNode;
}) {
  return (
    <span
      className={cx(
        'inline-flex items-center gap-1 rounded-sm px-1.5 py-0.5 text-xs font-medium',
        BADGE[tone],
      )}
    >
      {icon}
      {children}
    </span>
  );
}

export function ResultBadge({ result }: { result: 'granted' | 'denied' }) {
  return result === 'granted' ? (
    <Badge
      tone="success"
      icon={<CircleCheck className="size-3.5" aria-hidden />}
    >
      Được vào
    </Badge>
  ) : (
    <Badge tone="danger" icon={<CircleX className="size-3.5" aria-hidden />}>
      Bị từ chối
    </Badge>
  );
}

export function DeviceBadge({
  online,
}: {
  online: boolean | null | undefined;
}) {
  if (online) {
    return (
      <Badge tone="success" icon={<Wifi className="size-3.5" aria-hidden />}>
        Đang kết nối
      </Badge>
    );
  }
  return (
    <Badge tone="neutral" icon={<WifiOff className="size-3.5" aria-hidden />}>
      {online === false ? 'Mất kết nối' : 'Chưa rõ'}
    </Badge>
  );
}

export function ActiveBadge({ active }: { active: boolean }) {
  return active ? (
    <Badge
      tone="success"
      icon={<CircleCheck className="size-3.5" aria-hidden />}
    >
      Hoạt động
    </Badge>
  ) : (
    <Badge tone="neutral" icon={<Ban className="size-3.5" aria-hidden />}>
      Đã khóa
    </Badge>
  );
}

// ---------- Time ----------

/** "5 phút trước", hover/focus hiện giờ tuyệt đối. Tự cập nhật mỗi phút. */
export function RelativeTime({ value }: { value: string | number }) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const t = window.setInterval(() => setNow(Date.now()), 60000);
    return () => window.clearInterval(t);
  }, []);
  const abs = formatDateTime(value);
  return (
    <time
      dateTime={new Date(value).toISOString()}
      title={abs}
      className="tabular-nums"
    >
      {formatRelative(value, now)}
    </time>
  );
}

// ---------- States ----------

export function Skeleton({ className }: { className?: string }) {
  return (
    <div
      className={cx('animate-pulse rounded-sm bg-surface-muted', className)}
      aria-hidden
    />
  );
}

export function EmptyState({
  title,
  action,
}: {
  title: string;
  action?: React.ReactNode;
}) {
  return (
    <div className="flex flex-col items-start gap-3 py-10">
      <p className="text-fg-muted">{title}</p>
      {action}
    </div>
  );
}

export function ErrorState({
  message,
  onRetry,
}: {
  message: string;
  onRetry?: () => void;
}) {
  return (
    <div
      role="alert"
      className="flex items-start gap-3 rounded-lg border border-danger/30 bg-danger-soft px-4 py-3 text-danger"
    >
      <CircleAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
      <p className="flex-1">{message}</p>
      {onRetry && (
        <button
          type="button"
          onClick={onRetry}
          className="inline-flex items-center gap-1 font-medium underline underline-offset-2"
        >
          <RefreshCw className="size-3.5" aria-hidden />
          Thử lại
        </button>
      )}
    </div>
  );
}

// ---------- Layout ----------

export function PageHeader({
  title,
  description,
  actions,
}: {
  title: string;
  description?: string;
  actions?: React.ReactNode;
}) {
  return (
    <header className="mb-6 flex flex-wrap items-end justify-between gap-3">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight">{title}</h1>
        {description && <p className="mt-1 text-fg-muted">{description}</p>}
      </div>
      {actions && <div className="flex flex-wrap gap-2">{actions}</div>}
    </header>
  );
}

export function Section({
  title,
  actions,
  children,
  className,
}: {
  title: string;
  actions?: React.ReactNode;
  children: React.ReactNode;
  className?: string;
}) {
  return (
    <section className={className}>
      <div className="mb-3 flex items-center justify-between gap-3">
        <h2 className="text-base font-semibold">{title}</h2>
        {actions}
      </div>
      {children}
    </section>
  );
}

export function Panel({
  children,
  className,
}: {
  children: React.ReactNode;
  className?: string;
}) {
  return (
    <div
      className={cx('rounded-lg border border-border bg-surface', className)}
    >
      {children}
    </div>
  );
}

// ---------- Modal ----------

export function Modal({
  open,
  title,
  onClose,
  children,
  footer,
}: {
  open: boolean;
  title: string;
  onClose: () => void;
  children: React.ReactNode;
  footer?: React.ReactNode;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const d = ref.current;
    if (!d) return;
    if (open && !d.open) d.showModal();
    if (!open && d.open) d.close();
  }, [open]);
  return (
    <dialog
      ref={ref}
      onClose={onClose}
      onCancel={(e) => {
        e.preventDefault();
        onClose();
      }}
      className="m-auto w-[min(32rem,calc(100%-2rem))] rounded-lg border border-border bg-surface p-0 text-fg shadow-xl backdrop:bg-black/40"
    >
      {open && (
        <div className="flex flex-col">
          <h2 className="border-b border-border px-5 py-4 text-base font-semibold">
            {title}
          </h2>
          <div className="px-5 py-4">{children}</div>
          {footer && (
            <div className="flex justify-end gap-2 border-t border-border px-5 py-3">
              {footer}
            </div>
          )}
        </div>
      )}
    </dialog>
  );
}

/** Modal xác nhận thao tác nguy hiểm: nêu hậu quả, nút đỏ ghi đúng hành động. */
export function ConfirmModal({
  open,
  title,
  consequence,
  confirmLabel,
  onConfirm,
  onClose,
  busy,
}: {
  open: boolean;
  title: string;
  consequence: string;
  confirmLabel: string;
  onConfirm: () => void;
  onClose: () => void;
  busy?: boolean;
}) {
  return (
    <Modal
      open={open}
      title={title}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Không, giữ nguyên</Button>
          <Button variant="danger" onClick={onConfirm} loading={busy}>
            {confirmLabel}
          </Button>
        </>
      }
    >
      <p>{consequence}</p>
    </Modal>
  );
}

// ---------- Stepper ----------

export function Stepper({
  steps,
  current,
}: {
  steps: string[];
  current: number;
}) {
  return (
    <ol
      className="mb-6 flex flex-wrap items-center gap-x-2 gap-y-2"
      aria-label="Các bước"
    >
      {steps.map((s, i) => {
        const done = i < current;
        const active = i === current;
        return (
          <li
            key={s}
            className="flex items-center gap-2"
            aria-current={active ? 'step' : undefined}
          >
            <span
              className={cx(
                'flex size-6 items-center justify-center rounded-full text-xs font-semibold tabular-nums',
                done && 'bg-success text-white dark:text-bg',
                active && 'bg-accent text-accent-fg',
                !done && !active && 'bg-surface-muted text-fg-muted',
              )}
            >
              {done ? (
                <CircleCheck className="size-4" aria-label="Xong" />
              ) : (
                i + 1
              )}
            </span>
            <span
              className={cx(active ? 'font-medium text-fg' : 'text-fg-muted')}
            >
              {s}
            </span>
            {i < steps.length - 1 && (
              <span className="mx-1 h-px w-6 bg-border" aria-hidden />
            )}
          </li>
        );
      })}
    </ol>
  );
}

// ---------- Countdown ----------

export function useCountdown(until: number | null): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!until) return;
    // Cập nhật ngay khi bắt đầu đếm, không đợi nhịp đầu tiên.
    const first = window.setTimeout(() => setNow(Date.now()), 0);
    const t = window.setInterval(() => setNow(Date.now()), 250);
    return () => {
      window.clearTimeout(first);
      window.clearInterval(t);
    };
  }, [until]);
  return until ? Math.max(0, Math.ceil((until - now) / 1000)) : 0;
}

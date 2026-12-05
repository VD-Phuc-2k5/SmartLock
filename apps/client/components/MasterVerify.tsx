'use client';

import { useId, useState } from 'react';
import { MailCheck, ShieldCheck } from 'lucide-react';
import {
  Button,
  ErrorState,
  Field,
  Input,
  useCountdown,
} from '@/components/ui';
import { OtpInput } from '@/components/ui/OtpInput';
import { api, errorText } from '@/lib/api';
import { useAuth } from '@/lib/auth';

/**
 * Bước xác thực quản trị: mật khẩu master -> OTP gửi email admin.
 * Gọi onStep(0|1) để trang ngoài cập nhật stepper; xong thì useAuth().elevated = true.
 */
export function MasterVerify({ onStep }: { onStep?: (step: 0 | 1) => void }) {
  const { me, refresh } = useAuth();
  const [stage, setStage] = useState<'password' | 'otp'>('password');
  const [password, setPassword] = useState('');
  const [code, setCode] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [resendAt, setResendAt] = useState<number | null>(null);
  const resendIn = useCountdown(resendAt);
  const otpLabel = useId();

  async function sendCode() {
    setBusy(true);
    setError(null);
    try {
      await api.elevate(password);
      setStage('otp');
      setCode('');
      setResendAt(Date.now() + 60000);
      onStep?.(1);
    } catch (err) {
      setError(errorText(err));
    } finally {
      setBusy(false);
    }
  }

  async function verify(value = code) {
    setBusy(true);
    setError(null);
    try {
      await api.elevateVerify(value);
      await refresh();
    } catch (err) {
      setError(errorText(err));
      setCode('');
    } finally {
      setBusy(false);
    }
  }

  if (stage === 'password') {
    return (
      <form
        className="flex max-w-sm flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault();
          void sendCode();
        }}
      >
        <p className="flex items-start gap-2 text-fg-muted">
          <ShieldCheck
            className="mt-0.5 size-4 shrink-0 text-accent"
            aria-hidden
          />
          Nhập mật khẩu master để xác nhận bạn là quản trị viên. Bước này cần
          làm lại sau mỗi 10 phút.
        </p>
        {error && <ErrorState message={error} />}
        <Field label="Mật khẩu master">
          {(id) => (
            <Input
              id={id}
              type="password"
              inputMode="numeric"
              autoComplete="off"
              autoFocus
              value={password}
              onChange={(e) => setPassword(e.target.value)}
            />
          )}
        </Field>
        <Button
          type="submit"
          variant="primary"
          loading={busy}
          disabled={!password}
          className="self-start"
        >
          Gửi mã OTP
        </Button>
      </form>
    );
  }

  return (
    <form
      className="flex max-w-sm flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        void verify();
      }}
    >
      <p className="flex items-start gap-2 text-fg-muted">
        <MailCheck className="mt-0.5 size-4 shrink-0 text-accent" aria-hidden />
        <span>
          Đã gửi mã 6 số tới{' '}
          <strong className="text-fg">{me?.user.email}</strong>. Mã hết hạn sau
          5 phút.
        </span>
      </p>
      {error && <ErrorState message={error} />}
      <div className="flex flex-col gap-1.5">
        <span id={otpLabel} className="font-medium">
          Mã OTP
        </span>
        <OtpInput
          value={code}
          onChange={setCode}
          onComplete={(v) => void verify(v)}
          disabled={busy}
          invalid={!!error}
          labelledBy={otpLabel}
        />
      </div>
      <div className="flex flex-wrap gap-2">
        <Button
          type="submit"
          variant="primary"
          loading={busy}
          disabled={code.length !== 6}
        >
          Xác nhận
        </Button>
        <Button
          variant="ghost"
          disabled={resendIn > 0 || busy}
          onClick={() => void sendCode()}
        >
          {resendIn > 0 ? `Gửi lại mã sau ${resendIn} giây` : 'Gửi lại mã'}
        </Button>
      </div>
    </form>
  );
}

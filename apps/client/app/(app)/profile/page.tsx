'use client';

import { useState } from 'react';
import { LogOut, ShieldCheck } from 'lucide-react';
import {
  Badge,
  Button,
  ErrorState,
  Field,
  Input,
  PageHeader,
  Section,
} from '@/components/ui';
import { useToast } from '@/components/ui/toast';
import { api, errorText } from '@/lib/api';
import { useAuth } from '@/lib/auth';

export default function ProfilePage() {
  const { me, isAdmin, logout } = useAuth();
  const toast = useToast();
  const [current, setCurrent] = useState('');
  const [next, setNext] = useState('');
  const [confirm, setConfirm] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const user = me?.user;
  const mismatch = confirm.length > 0 && confirm !== next;

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (mismatch) return;
    setBusy(true);
    setError(null);
    try {
      await api.changePassword(current, next);
      setCurrent('');
      setNext('');
      setConfirm('');
      toast('Đã đổi mật khẩu. Các thiết bị khác đã bị đăng xuất.');
    } catch (err) {
      setError(errorText(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <PageHeader
        title="Tài khoản"
        actions={
          <Button
            icon={<LogOut className="size-4" aria-hidden />}
            onClick={() => void logout()}
          >
            Đăng xuất
          </Button>
        }
      />
      <div className="grid max-w-3xl gap-10">
        <Section title="Thông tin">
          <dl className="grid grid-cols-[8rem_1fr] gap-y-2">
            <dt className="text-fg-muted">Họ tên</dt>
            <dd>{user?.fullName}</dd>
            <dt className="text-fg-muted">Email</dt>
            <dd>{user?.email}</dd>
            <dt className="text-fg-muted">Điện thoại</dt>
            <dd>{user?.phone || 'Chưa có'}</dd>
            <dt className="text-fg-muted">Vai trò</dt>
            <dd>
              {isAdmin ? (
                <Badge
                  tone="accent"
                  icon={<ShieldCheck className="size-3.5" aria-hidden />}
                >
                  Quản trị viên
                </Badge>
              ) : (
                'Người dùng'
              )}
            </dd>
          </dl>
          <p className="mt-3 text-xs text-fg-muted">
            Muốn sửa thông tin? Nhờ quản trị viên cập nhật.
          </p>
        </Section>

        <Section title="Đổi mật khẩu">
          <form onSubmit={submit} className="flex max-w-sm flex-col gap-4">
            {error && <ErrorState message={error} />}
            <Field label="Mật khẩu hiện tại">
              {(id) => (
                <Input
                  id={id}
                  type="password"
                  autoComplete="current-password"
                  required
                  value={current}
                  onChange={(e) => setCurrent(e.target.value)}
                />
              )}
            </Field>
            <Field label="Mật khẩu mới" hint="Từ 8 ký tự.">
              {(id, d) => (
                <Input
                  id={id}
                  aria-describedby={d}
                  type="password"
                  autoComplete="new-password"
                  minLength={8}
                  required
                  value={next}
                  onChange={(e) => setNext(e.target.value)}
                />
              )}
            </Field>
            <Field
              label="Nhập lại mật khẩu mới"
              error={mismatch ? 'Hai mật khẩu chưa giống nhau.' : null}
            >
              {(id, d) => (
                <Input
                  id={id}
                  aria-describedby={d}
                  aria-invalid={mismatch || undefined}
                  type="password"
                  autoComplete="new-password"
                  required
                  value={confirm}
                  onChange={(e) => setConfirm(e.target.value)}
                />
              )}
            </Field>
            <Button
              type="submit"
              variant="primary"
              loading={busy}
              disabled={!current || next.length < 8 || mismatch || !confirm}
              className="self-start"
            >
              Đổi mật khẩu
            </Button>
          </form>
        </Section>
      </div>
    </>
  );
}

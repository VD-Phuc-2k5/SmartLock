'use client';

import { useCallback, useEffect, useMemo, useState } from 'react';
import Link from 'next/link';
import {
  KeyRound,
  Pencil,
  Plus,
  ScanFace,
  Search,
  ShieldCheck,
  Trash2,
  UserRound,
} from 'lucide-react';
import {
  ActiveBadge,
  Badge,
  Button,
  ConfirmModal,
  EmptyState,
  ErrorState,
  Field,
  Input,
  Modal,
  PageHeader,
  RelativeTime,
  Select,
  Skeleton,
} from '@/components/ui';
import { useToast } from '@/components/ui/toast';
import { api, errorText } from '@/lib/api';
import { useAuth } from '@/lib/auth';
import { useEvent } from '@/lib/events';
import { CARD_STATUS_LABEL } from '@/lib/format';
import type { Card, Role, User } from '@/lib/types';

type Editing =
  | { mode: 'create' }
  | { mode: 'edit'; user: User }
  | { mode: 'password'; user: User }
  | null;
type Danger =
  | { kind: 'delete'; user: User }
  | { kind: 'disable'; user: User }
  | { kind: 'card-disable'; card: Card }
  | { kind: 'card-unassign'; card: Card }
  | null;

export default function UsersPage() {
  const { me } = useAuth();
  const toast = useToast();
  const [users, setUsers] = useState<User[] | null>(null);
  const [cards, setCards] = useState<Card[]>([]);
  const [error, setError] = useState<unknown>(null);
  const [q, setQ] = useState('');
  const [editing, setEditing] = useState<Editing>(null);
  const [danger, setDanger] = useState<Danger>(null);
  const [busy, setBusy] = useState(false);

  const load = useCallback(async () => {
    setError(null);
    try {
      const [u, c] = await Promise.all([api.users(), api.cards()]);
      setUsers(u);
      setCards(c);
    } catch (err) {
      setError(err);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  useEvent<{ cards: Card[] }>('cards', (d) => setCards(d.cards));

  const cardsByUser = useMemo(() => {
    const m = new Map<string, Card[]>();
    for (const c of cards) {
      if (!c.user) continue;
      m.set(c.user.id, [...(m.get(c.user.id) ?? []), c]);
    }
    return m;
  }, [cards]);

  const shown = useMemo(() => {
    const s = q.trim().toLowerCase();
    if (!users) return null;
    return s
      ? users.filter((u) =>
          (u.fullName + ' ' + u.email + ' ' + u.phone)
            .toLowerCase()
            .includes(s),
        )
      : users;
  }, [users, q]);

  async function runDanger() {
    if (!danger) return;
    setBusy(true);
    try {
      if (danger.kind === 'delete') {
        await api.deleteUser(danger.user.id);
        toast('Đã xóa ' + danger.user.fullName);
      } else if (danger.kind === 'disable') {
        await api.updateUser(danger.user.id, { active: false });
        toast('Đã khóa tài khoản ' + danger.user.fullName);
      } else if (danger.kind === 'card-disable') {
        await api.setCardStatus(danger.card.uid, 'disabled');
        toast('Đã khóa thẻ ' + danger.card.uid);
      } else {
        await api.unassignCard(danger.card.uid);
        toast('Đã gỡ thẻ ' + danger.card.uid);
      }
      setDanger(null);
      await load();
    } catch (err) {
      toast(errorText(err), 'error');
    } finally {
      setBusy(false);
    }
  }

  async function quick(fn: () => Promise<unknown>, done: string) {
    try {
      await fn();
      toast(done);
      await load();
    } catch (err) {
      toast(errorText(err), 'error');
    }
  }

  return (
    <>
      <PageHeader
        title="Người dùng"
        description="Ai được mở cửa, bằng thẻ nào. Khuôn mặt được lưu trên mạch theo từng thẻ."
        actions={
          <Button
            variant="primary"
            icon={<Plus className="size-4" aria-hidden />}
            onClick={() => setEditing({ mode: 'create' })}
          >
            Thêm người dùng
          </Button>
        }
      />

      <div className="mb-4 max-w-sm">
        <label className="relative block">
          <span className="sr-only">Tìm người dùng</span>
          <Search
            className="pointer-events-none absolute top-3 left-3 size-4 text-fg-muted"
            aria-hidden
          />
          <Input
            value={q}
            onChange={(e) => setQ(e.target.value)}
            placeholder="Tìm theo tên, email, số điện thoại"
            className="pl-9"
          />
        </label>
      </div>

      {error ? (
        <ErrorState message={errorText(error)} onRetry={() => void load()} />
      ) : !shown ? (
        <div className="space-y-2" aria-busy="true">
          {Array.from({ length: 5 }, (_, i) => (
            <Skeleton key={i} className="h-16 w-full" />
          ))}
        </div>
      ) : shown.length === 0 ? (
        <EmptyState
          title={
            q
              ? 'Không có ai khớp "' + q + '".'
              : 'Chưa có người dùng nào. Thêm người dùng rồi gắn thẻ cho họ.'
          }
          action={
            !q ? (
              <Button onClick={() => setEditing({ mode: 'create' })}>
                Thêm người dùng
              </Button>
            ) : undefined
          }
        />
      ) : (
        <ul className="divide-y divide-border rounded-lg border border-border bg-surface">
          {shown.map((u) => {
            const userCards = cardsByUser.get(u.id) ?? [];
            const self = u.id === me?.user.id;
            return (
              <li
                key={u.id}
                className="flex flex-col gap-3 px-4 py-4 lg:flex-row lg:items-start"
              >
                <div className="flex min-w-0 flex-1 items-start gap-3">
                  <span className="flex size-9 shrink-0 items-center justify-center rounded-full bg-surface-muted font-semibold text-fg-muted">
                    {u.fullName.trim().charAt(0).toUpperCase() || (
                      <UserRound className="size-4" />
                    )}
                  </span>
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-medium">{u.fullName}</span>
                      {self && (
                        <span className="text-xs text-fg-muted">(bạn)</span>
                      )}
                      {u.role === 'admin' && (
                        <Badge
                          tone="accent"
                          icon={
                            <ShieldCheck className="size-3.5" aria-hidden />
                          }
                        >
                          Quản trị viên
                        </Badge>
                      )}
                      <ActiveBadge active={u.active} />
                      {!u.hasPassword && (
                        <Badge tone="warning">Chưa đặt mật khẩu web</Badge>
                      )}
                    </div>
                    <p className="mt-0.5 truncate text-fg-muted">
                      {u.email}
                      {u.phone && <> · {u.phone}</>}
                    </p>
                    <div className="mt-2 flex flex-wrap gap-2">
                      {userCards.length === 0 ? (
                        <Link
                          href="/enroll"
                          className="inline-flex items-center gap-1 text-xs font-medium text-accent hover:underline"
                        >
                          <KeyRound className="size-3.5" aria-hidden />
                          Chưa có thẻ. Đăng ký thẻ
                        </Link>
                      ) : (
                        userCards.map((c) => (
                          <span
                            key={c.uid}
                            className="inline-flex max-w-full flex-wrap items-center gap-x-2 gap-y-1 rounded-sm border border-border px-2 py-1 text-xs"
                          >
                            <span className="font-mono">{c.uid}</span>
                            <span
                              className={
                                c.status === 'active'
                                  ? 'text-success'
                                  : 'text-fg-muted'
                              }
                            >
                              {CARD_STATUS_LABEL[c.status]}
                            </span>
                            <span
                              className="flex items-center gap-1 text-fg-muted"
                              title="Số mẫu khuôn mặt"
                            >
                              <ScanFace className="size-3.5" aria-hidden />
                              {c.faceSamples > 0
                                ? c.faceSamples + '/5'
                                : 'Chưa có'}
                            </span>
                            <CardMenu
                              card={c}
                              onEnable={() =>
                                void quick(
                                  () => api.setCardStatus(c.uid, 'active'),
                                  'Đã mở khóa thẻ ' + c.uid,
                                )
                              }
                              onDisable={() =>
                                setDanger({ kind: 'card-disable', card: c })
                              }
                              onUnassign={() =>
                                setDanger({ kind: 'card-unassign', card: c })
                              }
                            />
                          </span>
                        ))
                      )}
                    </div>
                  </div>
                </div>
                <div className="-ml-2.5 flex flex-wrap items-center lg:ml-0 lg:justify-end lg:gap-1">
                  <span className="mr-2 hidden text-xs text-fg-muted lg:inline">
                    Tạo <RelativeTime value={u.createdAt} />
                  </span>
                  <Button
                    variant="ghost"
                    className="px-2.5"
                    icon={<Pencil className="size-4" aria-hidden />}
                    onClick={() => setEditing({ mode: 'edit', user: u })}
                  >
                    Sửa
                  </Button>
                  <Button
                    variant="ghost"
                    className="px-2.5"
                    icon={<KeyRound className="size-4" aria-hidden />}
                    onClick={() => setEditing({ mode: 'password', user: u })}
                  >
                    Đặt mật khẩu
                  </Button>
                  {u.active ? (
                    !self && (
                      <Button
                        variant="ghost"
                        className="px-2.5"
                        onClick={() => setDanger({ kind: 'disable', user: u })}
                      >
                        Khóa
                      </Button>
                    )
                  ) : (
                    <Button
                      variant="ghost"
                      className="px-2.5"
                      onClick={() =>
                        void quick(
                          () => api.updateUser(u.id, { active: true }),
                          'Đã mở khóa ' + u.fullName,
                        )
                      }
                    >
                      Mở khóa
                    </Button>
                  )}
                  {!self && (
                    <Button
                      variant="ghost"
                      className="px-2.5 text-danger hover:text-danger"
                      icon={<Trash2 className="size-4" aria-hidden />}
                      onClick={() => setDanger({ kind: 'delete', user: u })}
                    >
                      Xóa
                    </Button>
                  )}
                </div>
              </li>
            );
          })}
        </ul>
      )}

      <UserForm
        editing={editing}
        onClose={() => setEditing(null)}
        onSaved={() => void load()}
      />

      <ConfirmModal
        open={!!danger}
        busy={busy}
        onClose={() => setDanger(null)}
        onConfirm={() => void runDanger()}
        title={
          danger?.kind === 'delete'
            ? 'Xóa ' + danger.user.fullName + '?'
            : danger?.kind === 'disable'
              ? 'Khóa tài khoản ' + danger.user.fullName + '?'
              : danger?.kind === 'card-disable'
                ? 'Khóa thẻ ' + danger.card.uid + '?'
                : danger?.kind === 'card-unassign'
                  ? 'Gỡ thẻ ' + danger.card.uid + '?'
                  : ''
        }
        consequence={
          danger?.kind === 'delete'
            ? 'Người này sẽ không mở được cửa và không đăng nhập web được nữa. Thẻ của họ trở về danh sách thẻ chưa gán. Lịch sử ra vào vẫn được giữ.'
            : danger?.kind === 'disable'
              ? 'Người này sẽ không mở được cửa và không đăng nhập web được cho tới khi bạn mở khóa lại.'
              : danger?.kind === 'card-disable'
                ? 'Quẹt thẻ này sẽ bị từ chối cho tới khi bạn mở khóa lại. Dùng khi thẻ bị mất.'
                : 'Thẻ trở về danh sách chưa gán và không mở được cửa. Mẫu khuôn mặt trên mạch vẫn gắn với thẻ.'
        }
        confirmLabel={
          danger?.kind === 'delete'
            ? 'Xóa người dùng'
            : danger?.kind === 'disable'
              ? 'Khóa tài khoản'
              : danger?.kind === 'card-disable'
                ? 'Khóa thẻ'
                : 'Gỡ thẻ'
        }
      />
    </>
  );
}

function CardMenu({
  card,
  onEnable,
  onDisable,
  onUnassign,
}: {
  card: Card;
  onEnable: () => void;
  onDisable: () => void;
  onUnassign: () => void;
}) {
  return (
    <span className="flex items-center gap-1 border-l border-border pl-2">
      <Link
        href={'/face?uid=' + encodeURIComponent(card.uid)}
        className="rounded-sm px-1 font-medium text-accent hover:underline"
      >
        Khuôn mặt
      </Link>
      {card.status === 'disabled' ? (
        <button
          type="button"
          onClick={onEnable}
          className="rounded-sm px-1 font-medium text-accent hover:underline"
        >
          Mở khóa
        </button>
      ) : (
        <button
          type="button"
          onClick={onDisable}
          className="rounded-sm px-1 font-medium text-danger hover:underline"
        >
          Khóa
        </button>
      )}
      <button
        type="button"
        onClick={onUnassign}
        className="rounded-sm px-1 font-medium text-fg-muted hover:text-fg hover:underline"
      >
        Gỡ
      </button>
    </span>
  );
}

function UserForm({
  editing,
  onClose,
  onSaved,
}: {
  editing: Editing;
  onClose: () => void;
  onSaved: () => void;
}) {
  const toast = useToast();
  const { me, refresh } = useAuth();
  const [fullName, setFullName] = useState('');
  const [email, setEmail] = useState('');
  const [phone, setPhone] = useState('');
  const [role, setRole] = useState<Role>('user');
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    const u = editing && editing.mode !== 'create' ? editing.user : null;
    setFullName(u?.fullName ?? '');
    setEmail(u?.email ?? '');
    setPhone(u?.phone ?? '');
    setRole(u?.role ?? 'user');
    setPassword('');
    setError(null);
  }, [editing]);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (!editing) return;
    setBusy(true);
    setError(null);
    try {
      if (editing.mode === 'create') {
        await api.createUser({
          fullName: fullName.trim(),
          email: email.trim(),
          phone: phone.trim(),
          role,
          password: password || undefined,
        });
        toast('Đã thêm ' + fullName.trim());
      } else if (editing.mode === 'edit') {
        await api.updateUser(editing.user.id, {
          fullName: fullName.trim(),
          email: email.trim(),
          phone: phone.trim(),
          role,
        });
        toast('Đã lưu thay đổi');
      } else {
        await api.setUserPassword(editing.user.id, password);
        toast('Đã đặt mật khẩu cho ' + editing.user.fullName);
      }
      // Sửa chính mình (tên, vai trò): cập nhật thanh bên và quyền ngay.
      if (editing.mode !== 'create' && editing.user.id === me?.user.id) {
        await refresh();
      }
      onSaved();
      onClose();
    } catch (err) {
      setError(errorText(err));
    } finally {
      setBusy(false);
    }
  }

  const title =
    editing?.mode === 'create'
      ? 'Thêm người dùng'
      : editing?.mode === 'edit'
        ? 'Sửa thông tin'
        : 'Đặt mật khẩu web cho ' +
          (editing?.mode === 'password' ? editing.user.fullName : '');
  const formId = 'user-form';

  return (
    <Modal
      open={!!editing}
      title={title}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Hủy</Button>
          <Button type="submit" form={formId} variant="primary" loading={busy}>
            {editing?.mode === 'create'
              ? 'Thêm người dùng'
              : editing?.mode === 'edit'
                ? 'Lưu thay đổi'
                : 'Đặt mật khẩu'}
          </Button>
        </>
      }
    >
      <form id={formId} onSubmit={submit} className="flex flex-col gap-4">
        {error && <ErrorState message={error} />}
        {editing?.mode !== 'password' && (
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
            <Field label="Email" hint="Dùng để đăng nhập web.">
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
            <Field
              label="Vai trò"
              hint="Quản trị viên quản lý người dùng, thẻ và xem toàn bộ lịch sử."
            >
              {(id, d) => (
                <Select
                  id={id}
                  aria-describedby={d}
                  value={role}
                  onChange={(e) => setRole(e.target.value as Role)}
                >
                  <option value="user">Người dùng</option>
                  <option value="admin">Quản trị viên</option>
                </Select>
              )}
            </Field>
          </>
        )}
        {editing?.mode !== 'edit' && (
          <Field
            label={
              editing?.mode === 'create'
                ? 'Mật khẩu web (không bắt buộc)'
                : 'Mật khẩu mới'
            }
            hint={
              editing?.mode === 'create'
                ? 'Để trống nếu người này chỉ cần mở cửa, không cần xem web. Từ 8 ký tự.'
                : 'Từ 8 ký tự. Người này sẽ bị đăng xuất ở mọi thiết bị.'
            }
          >
            {(id, d) => (
              <Input
                id={id}
                aria-describedby={d}
                type="password"
                autoComplete="new-password"
                minLength={8}
                required={editing?.mode === 'password'}
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                autoFocus={editing?.mode === 'password'}
              />
            )}
          </Field>
        )}
      </form>
    </Modal>
  );
}

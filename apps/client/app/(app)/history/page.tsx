'use client';

import {
  Suspense,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import { usePathname, useRouter, useSearchParams } from 'next/navigation';
import { Download, X } from 'lucide-react';
import { AccessList } from '@/components/AccessList';
import {
  Button,
  cx,
  EmptyState,
  ErrorState,
  Field,
  Input,
  PageHeader,
  RelativeTime,
  ResultBadge,
  Select,
  Skeleton,
} from '@/components/ui';
import { useToast } from '@/components/ui/toast';
import { api, errorText, type AccessQuery } from '@/lib/api';
import { useAuth } from '@/lib/auth';
import { useEvent } from '@/lib/events';
import {
  formatDateTime,
  METHOD_LABEL,
  reasonText,
  TIME_ZONE,
} from '@/lib/format';
import type { AccessLog, AccessLogPage, User } from '@/lib/types';

const PAGE = 50;
const BOM = String.fromCharCode(0xfeff); // để Excel đọc đúng tiếng Việt

/** yyyy-mm-dd (giờ VN) -> RFC3339 đầu ngày; end=true -> đầu ngày hôm sau. */
function dayToIso(day: string, end = false): string | undefined {
  if (!day) return undefined;
  const d = new Date(day + 'T00:00:00+07:00');
  if (end) d.setUTCDate(d.getUTCDate() + 1);
  return d.toISOString();
}

interface Filters {
  userId: string;
  cardUid: string;
  result: string;
  method: string;
  from: string;
  to: string;
}

const KEYS: (keyof Filters)[] = [
  'userId',
  'cardUid',
  'result',
  'method',
  'from',
  'to',
];

function matches(log: AccessLog, f: Filters): boolean {
  if (f.result && log.result !== f.result) return false;
  if (f.method && log.method !== f.method) return false;
  if (f.cardUid && log.cardUid !== f.cardUid) return false;
  if (f.userId && log.user?.id !== f.userId) return false;
  if (f.to) return false; // khoảng thời gian đã chốt: không chèn lượt mới
  return true;
}

function useFilters(): [
  Filters,
  (patch: Partial<Filters>) => void,
  () => void,
] {
  const params = useSearchParams();
  const router = useRouter();
  const pathname = usePathname();
  const filters = useMemo(
    () =>
      Object.fromEntries(
        KEYS.map((k) => [k, params.get(k) ?? '']),
      ) as unknown as Filters,
    [params],
  );
  const set = (patch: Partial<Filters>) => {
    const next = new URLSearchParams(params.toString());
    for (const [k, v] of Object.entries(patch)) {
      if (v) next.set(k, v);
      else next.delete(k);
    }
    const s = next.toString();
    router.replace(pathname + (s ? '?' + s : ''), { scroll: false });
  };
  const clear = () => router.replace(pathname, { scroll: false });
  return [filters, set, clear];
}

function useAccessLogs(admin: boolean, f: Filters) {
  const [logs, setLogs] = useState<AccessLog[] | null>(null);
  const [next, setNext] = useState<number | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [loadingMore, setLoadingMore] = useState(false);
  const [fresh, setFresh] = useState<Set<number>>(new Set());

  const q = useMemo<AccessQuery>(
    () => ({
      userId: admin ? f.userId : undefined,
      cardUid: f.cardUid,
      result: f.result,
      method: f.method,
      from: dayToIso(f.from),
      to: dayToIso(f.to, true),
      limit: PAGE,
    }),
    [admin, f],
  );
  const fetchPage = useCallback(
    (before?: number, limit = PAGE) =>
      admin
        ? api.accessLogs({ ...q, before, limit })
        : api.myAccessLogs({ ...q, before, limit }),
    [admin, q],
  );

  // Mỗi lần đổi bộ lọc tăng seq; kết quả của lần tải cũ về muộn thì bỏ.
  const seq = useRef(0);
  const reload = useCallback(async () => {
    const id = ++seq.current;
    setLogs(null);
    setNext(null);
    setError(null);
    try {
      const page = await fetchPage();
      if (id !== seq.current) return;
      setLogs(page.logs);
      setNext(page.nextBefore);
    } catch (err) {
      if (id === seq.current) setError(err);
    }
  }, [fetchPage]);

  useEffect(() => {
    void reload();
  }, [reload]);

  async function loadMore() {
    if (!next) return;
    const id = seq.current;
    setLoadingMore(true);
    try {
      const page = await fetchPage(next);
      if (id !== seq.current) return;
      setLogs((l) => [...(l ?? []), ...page.logs]);
      setNext(page.nextBefore);
    } catch (err) {
      if (id === seq.current) setError(err);
    } finally {
      setLoadingMore(false);
    }
  }

  // Server chỉ gửi cho user các lượt của chính họ, nên lọc phía client là đủ.
  useEvent<AccessLog>('access', (log) => {
    if (!logs || !matches(log, f)) return;
    setLogs((l) => (l && !l.some((x) => x.id === log.id) ? [log, ...l] : l));
    setFresh((s) => new Set(s).add(log.id));
  });

  return { logs, next, error, reload, loadMore, loadingMore, fresh, fetchPage };
}

// Ô bắt đầu bằng = + - @ bị Excel hiểu là công thức: thêm ' ở đầu.
function csvSafe(c: string): string {
  return /^[=+\-@\t\r]/.test(c) ? "'" + c : c;
}

/** Tải hết các trang khớp bộ lọc (không chỉ phần đang hiện). */
async function fetchAll(
  fetchPage: (before?: number, limit?: number) => Promise<AccessLogPage>,
): Promise<AccessLog[]> {
  const all: AccessLog[] = [];
  let before: number | undefined;
  do {
    const page = await fetchPage(before, 200);
    all.push(...page.logs);
    before = page.nextBefore ?? undefined;
  } while (before && all.length < 50000);
  return all;
}

function toCsv(logs: AccessLog[]): string {
  const rows = [
    [
      'Thời gian',
      'Người dùng',
      'Email',
      'Thẻ',
      'Cách mở',
      'Kết quả',
      'Lý do',
      'Khóa cửa',
    ],
  ];
  for (const l of logs) {
    rows.push([
      formatDateTime(l.createdAt),
      l.user?.fullName ?? '',
      l.user?.email ?? '',
      l.cardUid,
      METHOD_LABEL[l.method],
      l.result === 'granted' ? 'Được vào' : 'Bị từ chối',
      reasonText(l.reason),
      l.deviceId,
    ]);
  }
  return (
    BOM +
    rows
      .map((r) =>
        r.map((c) => '"' + csvSafe(c).replace(/"/g, '""') + '"').join(','),
      )
      .join('\r\n')
  );
}

function download(logs: AccessLog[]) {
  const url = URL.createObjectURL(
    new Blob([toCsv(logs)], { type: 'text/csv;charset=utf-8' }),
  );
  const a = document.createElement('a');
  a.href = url;
  a.download =
    'lich-su-ra-vao-' +
    new Intl.DateTimeFormat('sv-SE', { timeZone: TIME_ZONE }).format(
      new Date(),
    ) +
    '.csv';
  a.click();
  URL.revokeObjectURL(url);
}

// ---------- Bộ lọc ----------

function FilterBar({
  admin,
  users,
  f,
  set,
  clear,
}: {
  admin: boolean;
  users: User[];
  f: Filters;
  set: (p: Partial<Filters>) => void;
  clear: () => void;
}) {
  const active = KEYS.some((k) => f[k]);
  return (
    <div className="mb-4 grid grid-cols-2 items-end gap-3 sm:flex sm:flex-wrap">
      {admin && (
        <div className="col-span-2 sm:w-56">
          <Field label="Người dùng">
            {(id) => (
              <Select
                id={id}
                value={f.userId}
                onChange={(e) => set({ userId: e.target.value })}
              >
                <option value="">Tất cả</option>
                {users.map((u) => (
                  <option key={u.id} value={u.id}>
                    {u.fullName}
                  </option>
                ))}
              </Select>
            )}
          </Field>
        </div>
      )}
      <div className="sm:w-40">
        <Field label="Kết quả">
          {(id) => (
            <Select
              id={id}
              value={f.result}
              onChange={(e) => set({ result: e.target.value })}
            >
              <option value="">Tất cả</option>
              <option value="granted">Được vào</option>
              <option value="denied">Bị từ chối</option>
            </Select>
          )}
        </Field>
      </div>
      <div className="sm:w-52">
        <Field label="Cách mở">
          {(id) => (
            <Select
              id={id}
              value={f.method}
              onChange={(e) => set({ method: e.target.value })}
            >
              <option value="">Tất cả</option>
              {Object.entries(METHOD_LABEL).map(([k, v]) => (
                <option key={k} value={k}>
                  {v}
                </option>
              ))}
            </Select>
          )}
        </Field>
      </div>
      <div className="sm:w-40">
        <Field label="Từ ngày">
          {(id) => (
            <Input
              id={id}
              type="date"
              value={f.from}
              max={f.to || undefined}
              onChange={(e) => set({ from: e.target.value })}
            />
          )}
        </Field>
      </div>
      <div className="sm:w-40">
        <Field label="Đến ngày">
          {(id) => (
            <Input
              id={id}
              type="date"
              value={f.to}
              min={f.from || undefined}
              onChange={(e) => set({ to: e.target.value })}
            />
          )}
        </Field>
      </div>
      {f.cardUid && (
        <span className="inline-flex h-10 items-center gap-2 rounded-md border border-border bg-surface px-3">
          Thẻ <span className="font-mono">{f.cardUid}</span>
          <button
            type="button"
            onClick={() => set({ cardUid: '' })}
            aria-label="Bỏ lọc theo thẻ"
            className="text-fg-muted hover:text-fg"
          >
            <X className="size-4" />
          </button>
        </span>
      )}
      {active && (
        <Button variant="ghost" onClick={clear}>
          Xóa bộ lọc
        </Button>
      )}
    </div>
  );
}

// ---------- Admin: bảng toàn bộ ----------

function AdminHistory() {
  const [f, set, clear] = useFilters();
  const [users, setUsers] = useState<User[]>([]);
  const { logs, next, error, reload, loadMore, loadingMore, fresh, fetchPage } =
    useAccessLogs(true, f);
  const filtered = KEYS.some((k) => f[k]);
  const toast = useToast();
  const [exporting, setExporting] = useState(false);

  useEffect(() => {
    api.users().then(setUsers, () => undefined);
  }, []);

  async function exportCsv() {
    setExporting(true);
    try {
      const all = await fetchAll(fetchPage);
      download(all);
      toast('Đã tải ' + all.length + ' lượt ra vào');
    } catch (err) {
      toast(errorText(err), 'error');
    } finally {
      setExporting(false);
    }
  }

  return (
    <>
      <PageHeader
        title="Lịch sử ra vào"
        description="Mọi lượt quẹt thẻ ở khóa cửa, mới nhất ở trên. Lượt mới tự hiện."
        actions={
          <Button
            icon={<Download className="size-4" aria-hidden />}
            disabled={!logs?.length}
            loading={exporting}
            onClick={() => void exportCsv()}
          >
            Tải CSV
          </Button>
        }
      />
      <FilterBar admin users={users} f={f} set={set} clear={clear} />
      {error ? (
        <ErrorState message={errorText(error)} onRetry={() => void reload()} />
      ) : !logs ? (
        <div className="space-y-2" aria-busy="true">
          {Array.from({ length: 8 }, (_, i) => (
            <Skeleton key={i} className="h-11 w-full" />
          ))}
        </div>
      ) : logs.length === 0 ? (
        <EmptyState
          title={
            filtered
              ? 'Không có lượt nào khớp bộ lọc.'
              : 'Chưa có lượt ra vào nào. Lượt đầu tiên sẽ hiện ở đây ngay khi có người quẹt thẻ.'
          }
          action={
            filtered ? <Button onClick={clear}>Xóa bộ lọc</Button> : undefined
          }
        />
      ) : (
        <>
          <div className="hidden overflow-x-auto rounded-lg border border-border bg-surface md:block">
            <table className="w-full text-left">
              <thead className="border-b border-border text-fg-muted">
                <tr>
                  <th className="h-11 px-4 font-medium">Thời gian</th>
                  <th className="px-4 font-medium">Người dùng</th>
                  <th className="px-4 font-medium">Thẻ</th>
                  <th className="px-4 font-medium">Cách mở</th>
                  <th className="px-4 font-medium">Kết quả</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-border">
                {logs.map((l) => (
                  <tr key={l.id} className={cx(fresh.has(l.id) && 'row-new')}>
                    <td className="h-11 px-4 whitespace-nowrap">
                      <span className="tabular-nums">
                        {formatDateTime(l.createdAt)}
                      </span>
                      <span className="ml-2 text-xs text-fg-muted">
                        <RelativeTime value={l.createdAt} />
                      </span>
                    </td>
                    <td className="px-4">
                      {l.user ? (
                        <button
                          type="button"
                          className="text-left hover:underline"
                          onClick={() => set({ userId: l.user?.id })}
                          title="Chỉ xem người này"
                        >
                          {l.user.fullName}
                        </button>
                      ) : (
                        <span className="text-fg-muted">Không rõ chủ</span>
                      )}
                    </td>
                    <td className="px-4">
                      {l.cardUid ? (
                        <button
                          type="button"
                          className="font-mono text-xs hover:underline"
                          onClick={() => set({ cardUid: l.cardUid })}
                          title="Chỉ xem thẻ này"
                        >
                          {l.cardUid}
                        </button>
                      ) : (
                        <span className="text-fg-muted">—</span>
                      )}
                    </td>
                    <td className="px-4 text-fg-muted">
                      {METHOD_LABEL[l.method]}
                    </td>
                    <td className="px-4 py-2">
                      <div className="flex flex-col items-start gap-0.5">
                        <ResultBadge result={l.result} />
                        {l.reason && (
                          <span className="text-xs text-fg-muted">
                            {reasonText(l.reason)}
                          </span>
                        )}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <div className="md:hidden">
            <AccessList logs={logs} showUser freshIds={fresh} />
          </div>
          {next && (
            <Button
              className="mt-4"
              onClick={() => void loadMore()}
              loading={loadingMore}
            >
              Tải thêm
            </Button>
          )}
        </>
      )}
    </>
  );
}

// ---------- Người dùng: dòng thời gian của mình ----------

const dayHeading = new Intl.DateTimeFormat('vi-VN', {
  timeZone: TIME_ZONE,
  weekday: 'long',
  day: '2-digit',
  month: '2-digit',
  year: 'numeric',
});
const dayKey = new Intl.DateTimeFormat('sv-SE', { timeZone: TIME_ZONE });

function MyHistory() {
  const [f, set, clear] = useFilters();
  const { logs, next, error, reload, loadMore, loadingMore, fresh } =
    useAccessLogs(false, f);
  const filtered = KEYS.some((k) => f[k]);

  const groups = useMemo(() => {
    // Gom theo ngày (giờ VN). Lượt mạch gửi bù sau khi mất mạng có thể tới muộn,
    // nên gộp vào nhóm sẵn có thay vì chỉ so với nhóm cuối.
    const byKey = new Map<
      string,
      { key: string; label: string; logs: AccessLog[] }
    >();
    for (const l of logs ?? []) {
      const key = dayKey.format(new Date(l.createdAt));
      const g = byKey.get(key);
      if (g) g.logs.push(l);
      else
        byKey.set(key, {
          key,
          label: dayHeading.format(new Date(l.createdAt)),
          logs: [l],
        });
    }
    return [...byKey.values()].sort((a, b) => (a.key < b.key ? 1 : -1));
  }, [logs]);

  return (
    <>
      <PageHeader
        title="Lịch sử ra vào của tôi"
        description="Các lần bạn quẹt thẻ ở khóa cửa, mới nhất ở trên."
      />
      <FilterBar admin={false} users={[]} f={f} set={set} clear={clear} />
      {error ? (
        <ErrorState message={errorText(error)} onRetry={() => void reload()} />
      ) : !logs ? (
        <div className="space-y-3" aria-busy="true">
          {Array.from({ length: 5 }, (_, i) => (
            <Skeleton key={i} className="h-14 w-full" />
          ))}
        </div>
      ) : logs.length === 0 ? (
        <EmptyState
          title={
            filtered
              ? 'Không có lượt nào khớp bộ lọc.'
              : 'Bạn chưa có lượt ra vào nào. Quẹt thẻ ở khóa cửa để vào.'
          }
          action={
            filtered ? <Button onClick={clear}>Xóa bộ lọc</Button> : undefined
          }
        />
      ) : (
        <div className="max-w-2xl space-y-6">
          {groups.map((g) => (
            <section key={g.key}>
              <h2 className="mb-1 text-sm font-semibold first-letter:uppercase">
                {g.label}
              </h2>
              <AccessList logs={g.logs} freshIds={fresh} />
            </section>
          ))}
          {next && (
            <Button onClick={() => void loadMore()} loading={loadingMore}>
              Tải thêm
            </Button>
          )}
        </div>
      )}
    </>
  );
}

function HistoryPage() {
  const { isAdmin } = useAuth();
  return isAdmin ? <AdminHistory /> : <MyHistory />;
}

export default function Page() {
  return (
    <Suspense>
      <HistoryPage />
    </Suspense>
  );
}

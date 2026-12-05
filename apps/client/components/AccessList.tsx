'use client';

import { cx, RelativeTime, ResultBadge } from '@/components/ui';
import { METHOD_LABEL, reasonText } from '@/lib/format';
import type { AccessLog } from '@/lib/types';

/** Danh sách lượt ra vào gọn (tổng quan, lịch sử của tôi). */
export function AccessList({
  logs,
  showUser,
  freshIds,
}: {
  logs: AccessLog[];
  showUser?: boolean;
  freshIds?: Set<number>;
}) {
  return (
    <ul className="divide-y divide-border">
      {logs.map((l) => (
        <li
          key={l.id}
          className={cx(
            'flex items-start gap-3 py-3',
            freshIds?.has(l.id) && 'row-new',
          )}
        >
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-2">
              <ResultBadge result={l.result} />
              {showUser && (
                <span className="font-medium">
                  {l.user?.fullName ?? (
                    <span className="text-fg-muted">Thẻ không rõ chủ</span>
                  )}
                </span>
              )}
            </div>
            <p className="mt-1 text-fg-muted">
              {METHOD_LABEL[l.method]}
              {l.reason && <> · {reasonText(l.reason)}</>}
            </p>
          </div>
          <span className="shrink-0 text-xs text-fg-muted">
            <RelativeTime value={l.createdAt} />
          </span>
        </li>
      ))}
    </ul>
  );
}

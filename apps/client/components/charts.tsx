'use client';

import { useState } from 'react';
import { cx } from '@/components/ui';
import { formatDay } from '@/lib/format';
import type { DayCount } from '@/lib/types';

/** Lượt ra vào 7 ngày: cột chồng (được vào dưới, bị từ chối trên), tooltip khi trỏ/chạm. */
export function WeekChart({ week }: { week: DayCount[] }) {
  const [hover, setHover] = useState<number | null>(null);
  const max = Math.max(1, ...week.map((d) => d.granted + d.denied));
  const h = 160;

  return (
    <figure>
      <div className="mb-3 flex gap-4 text-xs text-fg-muted" aria-hidden>
        <span className="flex items-center gap-1.5">
          <span className="size-2.5 rounded-sm bg-series-granted" />
          Được vào
        </span>
        <span className="flex items-center gap-1.5">
          <span className="size-2.5 rounded-sm bg-series-denied" />
          Bị từ chối
        </span>
      </div>
      <div
        className="relative flex items-end gap-2 border-b border-border sm:gap-4"
        style={{ height: h }}
        onMouseLeave={() => setHover(null)}
      >
        {week.map((d, i) => {
          const total = d.granted + d.denied;
          const gh = (d.granted / max) * (h - 24);
          const dh = (d.denied / max) * (h - 24);
          return (
            <button
              key={d.day}
              type="button"
              className="group relative flex h-full flex-1 flex-col items-center justify-end"
              onMouseEnter={() => setHover(i)}
              onFocus={() => setHover(i)}
              onBlur={() => setHover(null)}
              aria-label={`${formatDay(d.day)}: ${d.granted} lượt được vào, ${d.denied} lượt bị từ chối`}
            >
              {i === week.length - 1 && total > 0 && (
                <span className="mb-1 text-xs font-medium tabular-nums">
                  {total}
                </span>
              )}
              <span className="flex w-full max-w-10 flex-col items-stretch gap-0.5">
                {d.denied > 0 && (
                  <span
                    className="rounded-t-sm bg-series-denied"
                    style={{ height: dh }}
                  />
                )}
                {d.granted > 0 && (
                  <span
                    className={cx(
                      'bg-series-granted',
                      d.denied === 0 && 'rounded-t-sm',
                    )}
                    style={{ height: gh }}
                  />
                )}
              </span>
              {hover === i && (
                <span className="pointer-events-none absolute bottom-full z-10 mb-1 w-max rounded-md border border-border bg-surface px-2.5 py-1.5 text-left text-xs shadow-md">
                  <span className="block font-medium">{formatDay(d.day)}</span>
                  <span className="block tabular-nums">
                    Được vào: {d.granted}
                  </span>
                  <span className="block tabular-nums">
                    Bị từ chối: {d.denied}
                  </span>
                </span>
              )}
            </button>
          );
        })}
      </div>
      <div
        className="mt-1.5 flex gap-2 text-center text-xs text-fg-muted sm:gap-4"
        aria-hidden
      >
        {week.map((d, i) => (
          <span
            key={d.day}
            className={cx(
              'flex-1',
              i === week.length - 1 && 'font-medium text-fg',
            )}
          >
            {i === week.length - 1 ? 'Hôm nay' : formatDay(d.day).split(',')[0]}
          </span>
        ))}
      </div>
      <details className="mt-3 text-xs text-fg-muted">
        <summary className="cursor-pointer">Xem dạng bảng</summary>
        <table className="mt-2 w-full text-left tabular-nums">
          <thead>
            <tr>
              <th className="py-1 font-medium">Ngày</th>
              <th className="py-1 font-medium">Được vào</th>
              <th className="py-1 font-medium">Bị từ chối</th>
            </tr>
          </thead>
          <tbody>
            {week.map((d) => (
              <tr key={d.day} className="border-t border-border">
                <td className="py-1">{formatDay(d.day)}</td>
                <td className="py-1">{d.granted}</td>
                <td className="py-1">{d.denied}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </details>
    </figure>
  );
}

/** Lượt được vào theo giờ trong ngày (7 ngày qua): một chuỗi, 24 cột mảnh. */
export function HourChart({ byHour }: { byHour: number[] }) {
  const [hover, setHover] = useState<number | null>(null);
  const max = Math.max(1, ...byHour);
  const peak = byHour.indexOf(Math.max(...byHour));
  const h = 96;
  return (
    <figure>
      <div
        className="relative flex items-end gap-px border-b border-border"
        style={{ height: h }}
        onMouseLeave={() => setHover(null)}
      >
        {byHour.map((n, hour) => (
          <button
            key={hour}
            type="button"
            className="relative flex h-full flex-1 items-end justify-center"
            onMouseEnter={() => setHover(hour)}
            onFocus={() => setHover(hour)}
            onBlur={() => setHover(null)}
            aria-label={`${hour} giờ: ${n} lượt được vào`}
          >
            <span
              className={cx(
                'w-full max-w-3 rounded-t-sm bg-series-granted',
                hover !== null && hover !== hour && 'opacity-50',
              )}
              style={{ height: n ? Math.max(2, (n / max) * (h - 8)) : 0 }}
            />
            {hover === hour && (
              <span className="pointer-events-none absolute bottom-full z-10 mb-1 w-max rounded-md border border-border bg-surface px-2.5 py-1.5 text-xs shadow-md">
                {hour}:00–{hour}:59 · {n} lượt
              </span>
            )}
          </button>
        ))}
      </div>
      <div
        className="mt-1.5 flex justify-between text-xs text-fg-muted tabular-nums"
        aria-hidden
      >
        <span>0h</span>
        <span>6h</span>
        <span>12h</span>
        <span>18h</span>
        <span>23h</span>
      </div>
      {byHour[peak] > 0 && (
        <figcaption className="mt-2 text-xs text-fg-muted">
          Đông nhất lúc {peak}:00–{peak}:59 ({byHour[peak]} lượt).
        </figcaption>
      )}
    </figure>
  );
}

'use client';

import { useRef } from 'react';
import { cx, inputClass } from './index';

/** 6 ô số: tự nhảy ô, Backspace lùi ô, dán được cả mã. */
export function OtpInput({
  value,
  onChange,
  onComplete,
  disabled,
  invalid,
  labelledBy,
}: {
  value: string;
  onChange: (v: string) => void;
  onComplete?: (v: string) => void;
  disabled?: boolean;
  invalid?: boolean;
  labelledBy?: string;
}) {
  const refs = useRef<(HTMLInputElement | null)[]>([]);
  const digits = value.padEnd(6, ' ').slice(0, 6).split('');

  function set(next: string) {
    const clean = next.replace(/\D/g, '').slice(0, 6);
    onChange(clean);
    if (clean.length === 6) onComplete?.(clean);
    return clean;
  }

  return (
    <div className="flex gap-2" role="group" aria-labelledby={labelledBy}>
      {digits.map((d, i) => (
        <input
          key={i}
          ref={(el) => {
            refs.current[i] = el;
          }}
          value={d.trim()}
          disabled={disabled}
          aria-invalid={invalid || undefined}
          aria-label={`Số thứ ${i + 1}`}
          inputMode="numeric"
          autoComplete={i === 0 ? 'one-time-code' : 'off'}
          maxLength={i === 0 ? 6 : 1}
          className={cx(
            inputClass,
            'h-12 w-11 px-0 text-center text-lg font-semibold tabular-nums',
          )}
          onChange={(e) => {
            let typed = e.target.value.replace(/\D/g, '');
            // Gõ đè lên ô đã có số (ô đầu nhận được 6 ký tự): lấy số mới gõ,
            // không coi là dán cả mã.
            const old = d.trim();
            if (old && typed.length === 2 && typed.includes(old)) {
              const k = typed.indexOf(old);
              typed = typed.slice(0, k) + typed.slice(k + 1);
            }
            if (typed.length > 1) {
              // dán hoặc tự điền cả mã
              const clean = set(typed);
              refs.current[Math.min(clean.length, 5)]?.focus();
              return;
            }
            const at = Math.min(i, value.length);
            set(value.slice(0, at) + typed + value.slice(at + 1));
            if (typed && i < 5) refs.current[Math.min(at + 1, 5)]?.focus();
          }}
          onKeyDown={(e) => {
            if (e.key === 'Backspace' && !d.trim() && i > 0) {
              refs.current[i - 1]?.focus();
            }
          }}
          onPaste={(e) => {
            e.preventDefault();
            const clean = set(e.clipboardData.getData('text'));
            refs.current[Math.min(clean.length, 5)]?.focus();
          }}
        />
      ))}
    </div>
  );
}

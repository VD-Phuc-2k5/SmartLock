'use client';

import { createContext, useContext, useEffect, useRef, useState } from 'react';
import { API_URL } from './api';

type Listener = (data: unknown) => void;

interface EventsState {
  subscribe: (type: string, fn: Listener) => () => void;
  connected: boolean;
}

const EventsContext = createContext<EventsState | null>(null);

// Tên sự kiện server gửi qua GET /api/events.
const EVENT_TYPES = [
  'cards',
  'card.scanned',
  'enroll',
  'access',
  'face',
  'device',
];

/** Một kết nối SSE dùng chung cho cả app (chỉ mở khi đã đăng nhập). */
export function EventsProvider({
  enabled,
  onClosed,
  children,
}: {
  enabled: boolean;
  /** stream bị đóng hẳn (401, 502...): kiểm tra lại phiên đăng nhập */
  onClosed?: () => void;
  children: React.ReactNode;
}) {
  const onClosedRef = useRef(onClosed);
  useEffect(() => {
    onClosedRef.current = onClosed;
  });
  const listeners = useRef(new Map<string, Set<Listener>>());
  const [connected, setConnected] = useState(false);

  useEffect(() => {
    if (!enabled) return;
    let source: EventSource | null = null;
    let retry: number | undefined;
    let delay = 2000;

    const connect = () => {
      source = new EventSource(API_URL + '/api/events', {
        withCredentials: true,
      });
      source.onopen = () => {
        delay = 2000;
        setConnected(true);
      };
      source.onerror = () => {
        setConnected(false);
        // Lỗi mạng: EventSource tự nối lại. Server trả lỗi HTTP thì nó đóng hẳn:
        // kiểm tra phiên rồi tự mở lại, chờ lâu dần (tối đa 30 giây).
        if (source?.readyState === EventSource.CLOSED) {
          source.close();
          onClosedRef.current?.();
          retry = window.setTimeout(connect, delay);
          delay = Math.min(delay * 2, 30000);
        }
      };
      for (const type of EVENT_TYPES) {
        source.addEventListener(type, (e) => {
          let data: unknown;
          try {
            data = JSON.parse((e as MessageEvent<string>).data);
          } catch {
            return;
          }
          listeners.current.get(type)?.forEach((fn) => fn(data));
        });
      }
    };
    connect();

    return () => {
      window.clearTimeout(retry);
      source?.close();
      setConnected(false);
    };
  }, [enabled]);

  const value = useRef<EventsState>({
    subscribe: (type, fn) => {
      const set = listeners.current.get(type) ?? new Set();
      set.add(fn);
      listeners.current.set(type, set);
      return () => set.delete(fn);
    },
    connected: false,
  });
  value.current = { ...value.current, connected };

  return (
    <EventsContext.Provider value={value.current}>
      {children}
    </EventsContext.Provider>
  );
}

/** Gọi handler mỗi khi có sự kiện type; handler luôn là bản mới nhất. */
export function useEvent<T>(type: string, handler: (data: T) => void) {
  const ctx = useContext(EventsContext);
  const ref = useRef(handler);
  useEffect(() => {
    ref.current = handler;
  });
  useEffect(() => {
    if (!ctx) return;
    return ctx.subscribe(type, (d) => ref.current(d as T));
  }, [ctx, type]);
}

export function useEventsConnected(): boolean {
  return useContext(EventsContext)?.connected ?? false;
}

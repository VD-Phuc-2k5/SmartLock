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
  children,
}: {
  enabled: boolean;
  children: React.ReactNode;
}) {
  const listeners = useRef(new Map<string, Set<Listener>>());
  const [connected, setConnected] = useState(false);

  useEffect(() => {
    if (!enabled) return;
    const source = new EventSource(API_URL + '/api/events', {
      withCredentials: true,
    });
    source.onopen = () => setConnected(true);
    source.onerror = () => setConnected(false); // EventSource tự kết nối lại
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
    return () => {
      source.close();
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

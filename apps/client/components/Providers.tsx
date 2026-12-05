'use client';

import { ToastProvider } from '@/components/ui/toast';
import { AuthProvider, useAuth } from '@/lib/auth';
import { EventsProvider } from '@/lib/events';

function WithEvents({ children }: { children: React.ReactNode }) {
  const { me, refresh } = useAuth();
  return (
    <EventsProvider enabled={!!me} onClosed={() => void refresh()}>
      {children}
    </EventsProvider>
  );
}

export function Providers({ children }: { children: React.ReactNode }) {
  return (
    <ToastProvider>
      <AuthProvider>
        <WithEvents>{children}</WithEvents>
      </AuthProvider>
    </ToastProvider>
  );
}

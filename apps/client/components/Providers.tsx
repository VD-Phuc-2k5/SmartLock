'use client';

import { ToastProvider } from '@/components/ui/toast';
import { AuthProvider, useAuth } from '@/lib/auth';
import { EventsProvider } from '@/lib/events';

function WithEvents({ children }: { children: React.ReactNode }) {
  const { me } = useAuth();
  return <EventsProvider enabled={!!me}>{children}</EventsProvider>;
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

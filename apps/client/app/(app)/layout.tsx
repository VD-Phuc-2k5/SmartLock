'use client';

import { useEffect } from 'react';
import { usePathname, useRouter } from 'next/navigation';
import { AppShell } from '@/components/AppShell';
import { ErrorState, Skeleton } from '@/components/ui';
import { errorText } from '@/lib/api';
import { useAuth } from '@/lib/auth';

const ADMIN_ONLY = ['/users', '/enroll'];

export default function AppLayout({ children }: { children: React.ReactNode }) {
  const { me, loading, error, refresh, isAdmin } = useAuth();
  const router = useRouter();
  const pathname = usePathname();

  useEffect(() => {
    if (!loading && !me && !error)
      router.replace('/login?next=' + encodeURIComponent(pathname));
  }, [loading, me, error, router, pathname]);

  useEffect(() => {
    if (me && !isAdmin && ADMIN_ONLY.some((p) => pathname.startsWith(p)))
      router.replace('/');
  }, [me, isAdmin, pathname, router]);

  if (error) {
    return (
      <div className="mx-auto max-w-lg p-6">
        <ErrorState message={errorText(error)} onRetry={() => void refresh()} />
      </div>
    );
  }
  if (!me) {
    return (
      <div className="mx-auto max-w-6xl space-y-4 p-8" aria-busy="true">
        <Skeleton className="h-8 w-48" />
        <Skeleton className="h-24 w-full" />
        <Skeleton className="h-64 w-full" />
      </div>
    );
  }
  return <AppShell>{children}</AppShell>;
}

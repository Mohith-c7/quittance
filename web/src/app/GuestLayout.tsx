import { useQueryClient } from "@tanstack/react-query";
import { useEffect, type ReactNode } from "react";

import { removeSessionData } from "../session/session";
import { PageHeader } from "../ui/PageHeader";

interface GuestLayoutProps {
  title: string;
  description?: ReactNode;
  children: ReactNode;
}

/** The frame of the pages before the application itself: setup, sign-in and the forced password change. */
export function GuestLayout({ title, description, children }: GuestLayoutProps) {
  const client = useQueryClient();
  useEffect(() => {
    removeSessionData(client);
  }, [client]);
  return (
    <div className="min-h-dvh bg-slate-100 px-4 py-8 sm:py-16">
      <main className="mx-auto max-w-md rounded-md border border-slate-300 bg-white p-6">
        <p className="mb-4 text-sm font-semibold text-accent-700">Quittance</p>
        <PageHeader title={title} description={description} />
        {children}
      </main>
    </div>
  );
}

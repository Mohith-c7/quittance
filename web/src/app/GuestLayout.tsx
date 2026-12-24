import { useQueryClient } from "@tanstack/react-query";
import { useEffect, type ReactNode } from "react";

import { removeSessionData } from "../session/session";
import { Logo } from "../ui/Logo";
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
    <main className="mx-auto w-full max-w-guest-page px-gutter py-10 md:py-16">
      <p className="mb-6">
        <Logo />
      </p>
      <PageHeader title={title} description={description} />
      {children}
    </main>
  );
}

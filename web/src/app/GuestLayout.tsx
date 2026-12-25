import { useQueryClient } from "@tanstack/react-query";
import { useEffect, type ReactNode } from "react";

import { removeSessionData } from "../session/session";
import { Logo } from "../ui/Logo";
import { PageHeader } from "../ui/PageHeader";

interface GuestFrameProps {
  /** The name of the product is the heading of a page that has no other. */
  brandIsHeading?: boolean;
  children: ReactNode;
}

/** The brand above one card, for everything that is shown before the application itself. */
export function GuestFrame({ brandIsHeading = false, children }: GuestFrameProps) {
  const Brand = brandIsHeading ? "h1" : "p";
  return (
    <main className="q-guest">
      <Brand>
        <Logo />
      </Brand>
      <div className="q-card q-guest__card">
        <div className="q-card__body">{children}</div>
      </div>
      <p className="q-text-s q-subtlest">All times are UTC</p>
    </main>
  );
}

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
    <GuestFrame>
      <PageHeader title={title} description={description} />
      {children}
    </GuestFrame>
  );
}

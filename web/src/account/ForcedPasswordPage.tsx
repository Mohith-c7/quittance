import { describeError } from "../api/errors";
import { GuestLayout } from "../app/GuestLayout";
import { useSession } from "../session/session";
import { useSignOut } from "../session/useSignOut";
import { Button } from "../ui/Button";
import { Notice } from "../ui/Notice";
import { PasswordForm } from "./PasswordForm";

/** Shown to someone with a temporary password. The server refuses them everything else. */
export default function ForcedPasswordPage() {
  const { user } = useSession();
  const signOut = useSignOut();
  return (
    <GuestLayout
      title="Choose a new password"
      description={`You are signed in as ${user.email} with a temporary password. Replace it to continue.`}
    >
      <PasswordForm currentLabel="Temporary password" />
      <div className="mt-6 grid gap-3 border-t border-line pt-4">
        {signOut.error !== null && <Notice tone="error">{describeError(signOut.error)}</Notice>}
        <Button
          className="justify-self-start"
          pending={signOut.isPending}
          pendingLabel="Signing out…"
          onClick={() => {
            signOut.mutate();
          }}
        >
          Sign out
        </Button>
      </div>
    </GuestLayout>
  );
}

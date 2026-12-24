import type { ReactNode } from "react";

import { describeError } from "../api/errors";
import { Button } from "./Button";
import { CancelButton, Dialog } from "./Dialog";
import { Actions } from "./Form";
import { Notice } from "./Notice";

interface ConfirmDialogProps {
  title: string;
  /** What will happen. A destructive act has no red button: this sentence names the consequence. */
  description: ReactNode;
  /** Says what the button does, such as "Revoke the key". */
  action: string;
  pendingAction: string;
  pending: boolean;
  /** The failure of the last attempt, or a sentence about it where the server's does not say enough. */
  error: Error | string | null;
  onConfirm: () => void;
  onClose: () => void;
}

export function ConfirmDialog(props: ConfirmDialogProps) {
  const { title, description, action, pendingAction, pending, error, onConfirm, onClose } = props;
  return (
    // Whoever closed it while the request runs would not learn that it has failed.
    <Dialog title={title} description={description} persistent={pending} onClose={onClose}>
      {error !== null && (
        <div className="mb-3">
          <Notice tone="error">{typeof error === "string" ? error : describeError(error)}</Notice>
        </div>
      )}
      <Actions>
        <Button variant="primary" pending={pending} pendingLabel={pendingAction} onClick={onConfirm}>
          {action}
        </Button>
        <CancelButton unavailable={pending ? "Wait for the answer." : undefined} />
      </Actions>
    </Dialog>
  );
}

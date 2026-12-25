import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "react-router";

import { addDomain } from "../api/assets";
import { isOutcomeUnknown } from "../api/errors";
import { useSession } from "../session/session";
import { SeeEntry } from "../ledger/EntryLink";
import { Button } from "../ui/Button";
import { CancelButton, Dialog } from "../ui/Dialog";
import { Fact, Facts } from "../ui/Facts";
import { Actions, Form, TextField } from "../ui/Form";
import { useMessages } from "../ui/Messages";
import { useDomainsKey, useStoreDomain } from "./data";

/** Begins the proof of a domain. The page of the domain then shows the record to create. */
export function AddDomainDialog({ onClose }: { onClose: () => void }) {
  const client = useQueryClient();
  const domainsKey = useDomainsKey();
  const store = useStoreDomain();
  const navigate = useNavigate();
  const messages = useMessages();
  const { user } = useSession();
  const add = useMutation({
    mutationFn: addDomain,
    onSuccess: async (detail) => {
      store(detail);
      messages.success({
        title: `${detail.domain.name} added as entry #${String(detail.issuedEntry)}`,
        detail: "Nothing under it is checked before the proof holds.",
        action: <SeeEntry entry={detail.issuedEntry} />,
      });
      onClose();
      await navigate(`/domains/${detail.domain.id}`);
    },
    onError: (error) => {
      if (isOutcomeUnknown(error)) void client.invalidateQueries({ queryKey: domainsKey });
    },
  });
  return (
    <Dialog title="Add a domain" persistent={add.isPending} onClose={onClose}>
      <Form
        fields={["name"]}
        error={add.error}
        unknownOutcome={["It is not known whether the domain was added.", "Look for it in the list before you add it again."]}
        errorFields={{ domain_exists: { field: "name", message: "This domain is in the list already." } }}
        onSubmit={({ name }) => {
          add.mutate(name);
        }}
      >
        <TextField
          name="name"
          label="Domain"
          hint="One whose DNS you can change, such as example.org. The proof covers every host name under it."
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          maxLength={1000}
          required
        />
        <section className="border-t border-border pt-3">
          <h3 className="q-h4 mb-1.5">What will be recorded</h3>
          <Facts>
            <Fact label="By">{user.displayName}</Fact>
            <Fact label="Data">The domain, and the digest of a random value that is made for it</Fact>
            <Fact label="Next">You create a DNS record with that value. Nothing is checked before it is seen.</Fact>
          </Facts>
        </section>
        <Actions>
          <Button type="submit" variant="primary" pending={add.isPending} pendingLabel="Adding…">
            Add the domain
          </Button>
          <CancelButton unavailable={add.isPending ? "Wait for the answer." : undefined} />
        </Actions>
      </Form>
    </Dialog>
  );
}

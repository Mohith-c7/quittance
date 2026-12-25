import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useId, useState, type ReactNode } from "react";
import { useNavigate } from "react-router";

import type { OrganizationPolicy } from "../api/client";
import { describeError, hasCode, isOutcomeUnknown } from "../api/errors";
import { changePolicy } from "../api/ledger";
import { SeeEntry } from "../ledger/EntryLink";
import { useOrganizationKey, useSession } from "../session/session";
import { Breadcrumb } from "../ui/Breadcrumb";
import { Button, ButtonLink } from "../ui/Button";
import { CancelButton, Dialog } from "../ui/Dialog";
import { Fact, Facts } from "../ui/Facts";
import { Actions, Checkbox, controlStyle, FieldError, Form, useFieldState } from "../ui/Form";
import { useMessages } from "../ui/Messages";
import { Notice } from "../ui/Notice";
import { PageHeader } from "../ui/PageHeader";
import { ErrorState, Loading } from "../ui/States";
import {
  changesBetween,
  draftOf,
  fourEyesName,
  fourEyesWords,
  groups,
  problemsIn,
  settings,
  settingsIn,
  show,
  unitField,
  unitNames,
  withEdit,
  type Change,
  type Draft,
  type Settings,
} from "./fields";
import { noProposals } from "./words";
import { usePolicy } from "./PolicyPage";

/** The policy as a form, with what is in force beside every field. */
export function ChangePolicyPage() {
  const query = usePolicy();
  return (
    <>
      <Breadcrumb to="/policy" label="Policy" />
      <PageHeader title="Change the policy" description="Nothing is recorded before you have seen old and new side by side." />
      {query.data !== undefined ? (
        <PolicyForm current={query.data} />
      ) : query.isError ? (
        <ErrorState title="The policy could not be loaded" error={query.error} retrying={query.isFetching} onRetry={() => void query.refetch()} />
      ) : (
        <Loading label="Loading the policy…" rows={8} />
      )}
    </>
  );
}

const names = [...settings.map(({ name }) => name), fourEyesName];
const row = "grid gap-x-6 gap-y-1.5 md:grid-cols-[minmax(0,1fr)_9rem_14rem] md:items-start";

/** Whether they are two policies. A change of the quotas alone makes no entry, and so no version. */
const differ = (a: OrganizationPolicy, b: OrganizationPolicy) => a.version !== b.version || changesBetween(a, b).length > 0;

function PolicyForm({ current }: { current: OrganizationPolicy }) {
  const inForce = draftOf(current);
  const [edits, setEdits] = useState<Draft>({});
  const draft: Draft = { ...inForce, ...edits };
  const [openedWith] = useState(current);
  // Old and new as they were reviewed. The policy is read again meanwhile, and a request with the version of a change that
  // nobody has seen here would undo that change without a conflict.
  const [reviewed, setReviewed] = useState<{ base: OrganizationPolicy; next: Settings }>();
  const [nothing, setNothing] = useState(false);
  const [recorded, setRecorded] = useState(false);
  // An attempt was refused because somebody else was faster, or got no clear answer, so that it can have been recorded.
  const [late, setLate] = useState(false);
  const [unsure, setUnsure] = useState(false);
  const outdated = !recorded && (late || differ(openedWith, current));
  const [refused, setRefused] = useState<Error | null>(null);
  const change = (name: string, value: string) => {
    setEdits(withEdit(edits, inForce, name, value));
    setNothing(false);
  };
  const field = (name: string) => ({
    value: draft[name] ?? "",
    onChange: (event: { currentTarget: { value: string } }) => {
      change(name, event.currentTarget.value);
    },
  });
  return (
    <>
      {outdated && (
        <div className="mb-4 max-w-[56rem]">
          <Notice tone="error">
            {unsure ? (
              <>
                <b>The policy has changed meanwhile.</b> That can be your own change, because the server did not say what became of it.
              </>
            ) : (
              <>
                <b>Somebody else has changed the policy meanwhile.</b> Nothing of yours was recorded.
              </>
            )}{" "}
            The column Now shows the policy as it is. What you wrote is still in the fields, and the others follow the policy. Look at them and
            go on.
          </Notice>
        </div>
      )}
      <Form
        label="Policy"
        className="grid max-w-[56rem] gap-7"
        fields={names}
        error={refused}
        validate={() => problemsIn(draft, current)}
        onSubmit={() => {
          const next = settingsIn(draft, current);
          setRefused(null);
          if (changesBetween(current, next).length === 0) setNothing(true);
          else setReviewed({ base: current, next });
        }}
      >
        {groups.map(({ title, about, settings: inGroup }) => (
          <fieldset key={title} className="min-w-0">
            <legend className="text-section font-bold">{title}</legend>
            <p className="max-w-prose text-ink-2">{about}</p>
            <div aria-hidden="true" className={`${row} mt-2 border-b border-line pb-1 text-small font-medium text-ink-2 max-md:hidden`}>
              <span />
              <span>Now</span>
              <span>New</span>
            </div>
            {inGroup.map((setting) => (
              <SettingRow key={setting.name} name={setting.name} label={setting.label} hint={setting.hint} now={show(setting, current)}>
                {(control) => (
                  <div className="flex gap-2">
                    <input
                      type="text"
                      inputMode="numeric"
                      autoComplete="off"
                      maxLength={11}
                      {...control}
                      {...field(setting.name)}
                    />
                    {setting.unit !== undefined && (
                      <select
                        name={unitField(setting.name)}
                        aria-label={`Unit of: ${setting.label}`}
                        className={`${controlStyle} w-auto!`}
                        {...field(unitField(setting.name))}
                      >
                        {Object.entries(unitNames).map(([value, label]) => (
                          <option key={value} value={value}>
                            {label}
                          </option>
                        ))}
                      </select>
                    )}
                  </div>
                )}
              </SettingRow>
            ))}
          </fieldset>
        ))}
        <fieldset className="min-w-0">
          <legend className="text-section font-bold">Approvals</legend>
          <SettingRow name={fourEyesName} label="Who approves a proposal" hint={`With another person, nobody approves a proposal of their own. ${noProposals}`} now={fourEyesWords(current.policy.fourEyes)}>
            {(control) => (
              <select {...control} {...field(fourEyesName)}>
                <option value="true">{fourEyesWords(true)}</option>
                <option value="false">{fourEyesWords(false)}</option>
              </select>
            )}
          </SettingRow>
        </fieldset>
        <div>
          {nothing && (
            <div className="mb-3">
              <Notice tone="info">Nothing is different from the policy in force, so there is nothing to record.</Notice>
            </div>
          )}
          <Actions>
            <Button type="submit" variant="primary">
              Review the change
            </Button>
            <ButtonLink to="/policy">Cancel</ButtonLink>
          </Actions>
        </div>
      </Form>
      {reviewed !== undefined && (
        <ReviewDialog
          {...reviewed}
          outdated={!recorded && differ(reviewed.base, current)}
          onLate={() => {
            setReviewed(undefined);
            setLate(true);
            window.scrollTo(0, 0);
          }}
          onUnknown={() => {
            setUnsure(true);
          }}
          onRecorded={() => {
            setRecorded(true);
          }}
          onRefused={(error) => {
            setReviewed(undefined);
            setRefused(error);
          }}
          onClose={() => {
            setReviewed(undefined);
          }}
        />
      )}
    </>
  );
}

interface SettingRowProps {
  name: string;
  label: string;
  hint: string;
  now: string;
  children: (control: { id: string; name: string; className: string; "aria-invalid": boolean; "aria-describedby": string }) => ReactNode;
}

/** A setting with what is in force and the field for the new value, on one line where there is room. */
function SettingRow({ name, label, hint, now, children }: SettingRowProps) {
  const { id, message, "aria-invalid": invalid, "aria-describedby": described } = useFieldState(name, hint !== "");
  const inForce = useId();
  return (
    <div className={`${row} border-b border-line py-2.5`}>
      <div className="min-w-0">
        <label htmlFor={id} className="font-medium">
          {label}
        </label>
        {hint !== "" && (
          <p id={`${id}-hint`} className="text-small text-ink-2">
            {hint}
          </p>
        )}
      </div>
      <p id={inForce} className="text-ink-2 md:pt-1.5">
        <span className="md:sr-only">Now: </span>
        {now}
      </p>
      <div className="min-w-0">
        {children({
          id,
          name,
          className: controlStyle,
          "aria-invalid": invalid,
          "aria-describedby": [inForce, described].filter((part) => part !== undefined).join(" "),
        })}
        {message !== undefined && <FieldError field={id}>{message}</FieldError>}
      </div>
    </div>
  );
}

interface ReviewDialogProps {
  /** The policy with which the new one was compared. Its version is sent, so that the server can refuse. */
  base: OrganizationPolicy;
  next: Settings;
  /** The policy in force is another one by now. */
  outdated: boolean;
  /** The server has refused, because somebody else was faster. */
  onLate: () => void;
  onUnknown: () => void;
  onRecorded: () => void;
  onRefused: (error: Error) => void;
  onClose: () => void;
}

/** Old and new side by side, what the change does not apply to, and what will be recorded. Only its button writes. */
function ReviewDialog({ base, next, outdated, onLate, onUnknown, onRecorded, onRefused, onClose }: ReviewDialogProps) {
  const client = useQueryClient();
  const key = useOrganizationKey("policy");
  const vantagesKey = useOrganizationKey("vantages");
  const navigate = useNavigate();
  const messages = useMessages();
  const { user, activeOrganization } = useSession();
  const [understood, setUnderstood] = useState(false);
  const changes = changesBetween(base, next);
  const rules = changes.some(({ name }) => !name.startsWith("quotas."));
  const quotas = changes.some(({ name }) => name.startsWith("quotas."));
  const alone = next.policy.quorumN === 1 && base.policy.quorumN !== 1;
  const save = useMutation({
    mutationFn: () => changePolicy({ version: base.version, ...next }),
    onSuccess: async (answer) => {
      onRecorded();
      client.setQueryData(key, answer);
      void client.invalidateQueries({ queryKey: vantagesKey });
      const recorded = answer.version !== base.version;
      messages.success({
        title: recorded ? `Policy changed as entry #${String(answer.version)}` : "The policy was changed",
        ...(recorded && { action: <SeeEntry entry={answer.version} /> }),
      });
      onClose();
      await navigate("/policy");
    },
    onError: (error) => {
      if (hasCode(error, "policy_changed")) {
        void client.invalidateQueries({ queryKey: key });
        onLate();
      } else if (isOutcomeUnknown(error)) {
        void client.invalidateQueries({ queryKey: key });
        onUnknown();
      } else if (hasCode(error, "validation_failed")) {
        // The messages belong to the fields of the form behind this dialog.
        onRefused(error);
      }
    },
  });
  return (
    <Dialog title={`Change the policy of ${activeOrganization?.name ?? "this organisation"}?`} persistent={save.isPending} onClose={onClose}>
      <ChangeTable changes={changes} />
      {alone && (
        <div className="mt-4 grid gap-1 rounded-control bg-ground px-3 py-2">
          <p>
            <b>Every result will be marked Single vantage point.</b> One vantage point then decides alone, and nothing confirms or contradicts
            what it sees. The mark stands beside every verdict and closure, also in evidence packs, and cannot be hidden.
          </p>
          <Checkbox
            checked={understood}
            onChange={(event) => {
              setUnderstood(event.currentTarget.checked);
            }}
          >
            I want one vantage point to decide alone
          </Checkbox>
        </div>
      )}
      <section className="mt-4 border-t border-line pt-3">
        <h3 className="mb-1.5">What the change applies to</h3>
        <ul className="list-disc pl-4.5 *:py-0.5">
          {base.runningWork.map((sentence) => (
            <li key={sentence}>{sentence}</li>
          ))}
        </ul>
      </section>
      <section className="mt-4 border-t border-line pt-3">
        <h3 className="mb-1.5">What will be recorded</h3>
        <Facts>
          <Fact label="By">{user.displayName}</Fact>
          {rules && <Fact label="Ledger">An entry with the whole new policy, not only what is different</Fact>}
          {quotas && <Fact label="Quotas">In the audit log. They are no part of the evidence.</Fact>}
        </Facts>
      </section>
      <div className="mt-4">
        {save.isError && (
          <div className="mb-3">
            <Notice tone="error">
              <b>{isOutcomeUnknown(save.error) ? "It is not known whether the policy was changed." : "The policy was not changed."}</b>{" "}
              {describeError(save.error)}
            </Notice>
          </div>
        )}
        <Actions>
          <Button
            variant="primary"
            pending={save.isPending}
            pendingLabel="Changing…"
            unavailable={
              outdated && !save.isPending
                ? "The policy in force has changed meanwhile, so this comparison is out of date. Go back to the form and review the change again."
                : alone && !understood
                  ? "Confirm above that one vantage point shall decide alone."
                  : undefined
            }
            onClick={() => {
              save.mutate();
            }}
          >
            Change the policy
          </Button>
          <CancelButton unavailable={save.isPending ? "Wait for the answer. It says whether the policy was changed." : undefined}>Back to the form</CancelButton>
        </Actions>
      </div>
    </Dialog>
  );
}

function ChangeTable({ changes }: { changes: readonly Change[] }) {
  return (
    <table className="w-full border-collapse text-left">
      <caption className="sr-only">Old and new values</caption>
      <thead>
        <tr className="text-small text-ink-2">
          {["Setting", "Now", "New"].map((name) => (
            <th key={name} scope="col" className="pr-3 pb-1 font-medium">
              {name}
            </th>
          ))}
        </tr>
      </thead>
      <tbody>
        {changes.map(({ name, label, before, after }) => (
          <tr key={name} className="border-t border-line align-top">
            <th scope="row" className="py-1.5 pr-3 font-normal wrap-anywhere">
              {label}
            </th>
            <td className="py-1.5 pr-3 text-ink-2 wrap-anywhere">{before}</td>
            <td className="py-1.5 font-medium wrap-anywhere">{after}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}


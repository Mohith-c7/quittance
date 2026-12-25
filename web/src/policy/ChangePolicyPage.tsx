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
import { Actions, Checkbox, FieldError, Form, useFieldState } from "../ui/Form";
import { WarningIcon } from "../ui/icons";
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
    <div className="q-page">
      <Breadcrumb to="/policy" label="Policy" here="Change the policy" />
      <PageHeader title="Change the policy" description="Nothing is recorded before you have seen old and new side by side." />
      {query.data !== undefined ? (
        <PolicyForm current={query.data} />
      ) : (
        <div className="q-card w-full max-w-190">
          {query.isError ? (
            <ErrorState title="The policy could not be loaded" error={query.error} retrying={query.isFetching} onRetry={() => void query.refetch()} />
          ) : (
            <Loading label="Loading the policy…" rows={8} />
          )}
        </div>
      )}
    </div>
  );
}

const names = [...settings.map(({ name }) => name), fourEyesName];
/** Two fields beside each other where there is room for a value, its unit and what is in force. */
const fieldGrid = "mt-3 grid gap-4 grid-cols-[repeat(auto-fit,minmax(min(18.75rem,100%),1fr))]";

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
        <div className="w-full max-w-190">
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
            Beside each field, Now shows the policy as it is. What you wrote is still in the fields, and the others follow the policy. Look at them and
            go on.
          </Notice>
        </div>
      )}
      <Form
        label="Policy"
        className="q-card w-full max-w-190"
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
        <div className="q-card__body gap-8 p-6">
          {groups.map(({ title, about, settings: inGroup }) => (
            <fieldset key={title} className="min-w-0">
              <legend className="q-h3">{title}</legend>
              <p className="q-subtle mt-1">{about}</p>
              <div className={fieldGrid}>
                {inGroup.map((setting) => (
                  <SettingRow key={setting.name} name={setting.name} label={setting.label} hint={setting.hint} now={show(setting, current)} changed={setting.name in edits}>
                    {(control) => (
                      <>
                        <input
                          type="text"
                          inputMode="numeric"
                          autoComplete="off"
                          maxLength={11}
                          {...control}
                          className="q-input q-grow min-w-20"
                          {...field(setting.name)}
                        />
                        {setting.unit !== undefined && (
                          <select
                            name={unitField(setting.name)}
                            aria-label={`Unit of: ${setting.label}`}
                            className="q-select w-auto shrink-0"
                            {...field(unitField(setting.name))}
                          >
                            {Object.entries(unitNames).map(([value, label]) => (
                              <option key={value} value={value}>
                                {label}
                              </option>
                            ))}
                          </select>
                        )}
                      </>
                    )}
                  </SettingRow>
                ))}
              </div>
              {title === "Agreement" && <PairsNote />}
            </fieldset>
          ))}
          <fieldset className="min-w-0">
            <legend className="q-h3">Approvals</legend>
            <div className={fieldGrid}>
              <SettingRow name={fourEyesName} label="Who approves a proposal" hint={`With another person, nobody approves a proposal of their own. ${noProposals}`} now={fourEyesWords(current.policy.fourEyes)} changed={fourEyesName in edits}>
                {(control) => (
                  <select {...control} className="q-select q-grow min-w-[min(10rem,100%)]" {...field(fourEyesName)}>
                    <option value="true">{fourEyesWords(true)}</option>
                    <option value="false">{fourEyesWords(false)}</option>
                  </select>
                )}
              </SettingRow>
            </div>
          </fieldset>
          <div className="q-stack gap-3">
            {nothing && <Notice tone="info">Nothing is different from the policy in force, so there is nothing to record.</Notice>}
            <Actions>
              <Button type="submit" variant="primary">
                Review the change
              </Button>
              <ButtonLink to="/policy">Cancel</ButtonLink>
            </Actions>
          </div>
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
  /** What is written is not what is in force. */
  changed: boolean;
  children: (control: { id: string; name: string; "aria-invalid": boolean; "aria-describedby": string }) => ReactNode;
}

/** The field for the new value, with what is in force beside it. */
function SettingRow({ name, label, hint, now, changed, children }: SettingRowProps) {
  const { id, message, "aria-invalid": invalid, "aria-describedby": described } = useFieldState(name, hint !== "");
  const inForce = useId();
  return (
    <div className="q-field">
      <div className="q-row min-h-5 justify-between">
        <label htmlFor={id} className="q-label">
          {label}
        </label>
        {changed && (
          <span id={`${id}-changed`} className="q-lozenge q-tone-brand">
            Changed
          </span>
        )}
      </div>
      <div className="q-row flex-wrap">
        {children({
          id,
          name,
          "aria-invalid": invalid,
          "aria-describedby": [inForce, changed ? `${id}-changed` : undefined, described].filter((part) => part !== undefined).join(" "),
        })}
        <span id={inForce} className="q-text-s q-subtle shrink-0">
          Now <span>{now}</span>
        </span>
      </div>
      {hint !== "" && (
        <p id={`${id}-hint`} className="q-hint">
          {hint}
        </p>
      )}
      {message !== undefined && <FieldError field={id}>{message}</FieldError>}
    </div>
  );
}

/** Said before anybody writes such a pair. The field says it again about the numbers that are in it. */
function PairsNote() {
  return (
    <div className="q-message q-tone-warning mt-4">
      <WarningIcon />
      <div className="q-message__body">
        <h2 className="q-message__title">Some pairs cannot be recorded</h2>
        <p>With 1 of 3, one vantage point could see the exposure while another does not, and both would be right. Write at least 2.</p>
        <p>With 4 of 3, only 3 take part in a run, so 4 can never agree.</p>
        <p>
          With 1 of 1, a single vantage point decides alone. That is allowed, but every result will be marked Single vantage point, also in
          evidence packs.
        </p>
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
      <div className="q-stack gap-5">
        <ChangeTable changes={changes} />
        {alone && (
          <div className="q-message q-tone-warning">
            <div className="q-message__body">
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
          </div>
        )}
        <section className="q-stack">
          <h3 className="q-h4">What the change applies to</h3>
          <ul className="q-stack gap-1 list-disc pl-4.5">
            {base.runningWork.map((sentence) => (
              <li key={sentence}>{sentence}</li>
            ))}
          </ul>
        </section>
        <section className="q-stack">
          <h3 className="q-h4">What will be recorded</h3>
          <Facts>
            <Fact label="By">{user.displayName}</Fact>
            {rules && <Fact label="Ledger">An entry with the whole new policy, not only what is different</Fact>}
            {quotas && <Fact label="Quotas">In the audit log. They are no part of the evidence.</Fact>}
          </Facts>
        </section>
        <div className="q-stack gap-3">
          {save.isError && (
            <Notice tone="error">
              <b>{isOutcomeUnknown(save.error) ? "It is not known whether the policy was changed." : "The policy was not changed."}</b>{" "}
              {describeError(save.error)}
            </Notice>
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
      </div>
    </Dialog>
  );
}

function ChangeTable({ changes }: { changes: readonly Change[] }) {
  return (
    <div className="q-tablewrap">
      <table className="q-table">
        <caption className="sr-only">Old and new values</caption>
        <thead>
          <tr>
            {["Setting", "Now", "New"].map((name) => (
              <th key={name} scope="col">
                {name}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {changes.map(({ name, label, before, after }) => (
            <tr key={name}>
              <th scope="row">{label}</th>
              <td>
                <span className="q-subtle">{before}</span>
              </td>
              <td>
                <span className="q-strong">{after}</span>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

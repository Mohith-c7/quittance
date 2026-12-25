import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState, type ReactNode } from "react";
import { Link, useNavigate } from "react-router";

import { createFinding, previewFinding, type CaseState, type CreateFindingRequest, type FindingPreview } from "../api/cases";
import { ApiError } from "../api/client";
import { describeError, isOutcomeUnknown } from "../api/errors";
import { useCasesKey } from "../cases/data";
import { causes, methodOf, recipeOf, rejections, targetOf, titleOf } from "../cases/words";
import { SeeEntry } from "../ledger/EntryLink";
import { useOrganizationKey, usePermission } from "../session/session";
import { Breadcrumb } from "../ui/Breadcrumb";
import { Button, ButtonLink } from "../ui/Button";
import { CaseStateMark } from "../ui/CaseState";
import { Card } from "../ui/Card";
import { Fact, Facts } from "../ui/Facts";
import { Actions, ChoiceField, Form, SelectField, TextField } from "../ui/Form";
import { useMessages } from "../ui/Messages";
import { Note } from "../ui/Notice";
import { PageHeader } from "../ui/PageHeader";
import { severities } from "../ui/Severity";
import { emptyDraft, fieldsOf, findingOf, fromTarget, matchers, problemsOf, requestOf, type Draft } from "./draft";

const kinds = [
  { value: "port", label: "A port is open", description: "Each vantage point tries to connect and sends nothing." },
  { value: "path_with_matcher", label: "A known file or page is readable", description: "Quittance has a rule for its content, for example for a Git configuration." },
  { value: "path_with_text", label: "A page with a certain text is readable", description: "You name the path and the text to look for." },
  { value: "alias", label: "The host name is an alias that leads nowhere", description: "Each vantage point follows the alias in the DNS." },
  { value: "none", label: "None of these", description: "No recipe can check it. The case will be Unverifiable." },
];

const names = Object.keys(emptyDraft) as (keyof Draft)[];

/** Records what a person has found. Quittance treats it as a claim until its own checks have seen it. */
export function AddFindingPage() {
  const client = useQueryClient();
  const casesKey = useCasesKey();
  const navigate = useNavigate();
  const messages = useMessages();
  const [draft, setDraft] = useState(emptyDraft);
  // Fields that the person has written. The others follow the target and the choice.
  const [written, setWritten] = useState<ReadonlySet<string>>(new Set());

  const create = useMutation({
    mutationFn: createFinding,
    onSuccess: async ({ case: c, finding, joined }) => {
      messages.success({
        title: `Finding recorded as entry #${String(finding.entry)}`,
        detail: joined ? `It joined the case “${titleOf(c)}”, which reports the same.` : "It opened this case.",
        action: <SeeEntry entry={finding.entry} />,
      });
      void client.invalidateQueries({ queryKey: casesKey });
      await navigate(`/cases/${c.id}`);
    },
    onError: (error) => {
      if (isOutcomeUnknown(error)) void client.invalidateQueries({ queryKey: casesKey });
    },
  });

  const change = (name: keyof Draft, value: string) => {
    const now = new Set(written).add(name);
    const next: Draft = { ...draft, [name]: value };
    const follow = (values: Partial<Draft>) => {
      for (const [field, text] of Object.entries(values)) if (!now.has(field)) next[field as keyof Draft] = text;
    };
    if (name === "target" || name === "check.matcher" || name === "kind") {
      follow({ "check.port": "", "check.path": next.kind === "path_with_matcher" ? matchers[next["check.matcher"] as keyof typeof matchers].path : "" });
      follow(fromTarget(next.target));
    }
    setWritten(now);
    setDraft(next);
  };
  const field = (name: keyof Draft) => ({
    name,
    value: draft[name],
    onChange: (event: { currentTarget: { value: string } }) => {
      change(name, event.currentTarget.value);
    },
  });
  const uses = (name: keyof Draft) => fieldsOf[draft.kind]?.includes(name) === true;

  return (
    <div className="q-page">
      <Breadcrumb to="/cases" label="Cases" here="Add a finding" />
      <PageHeader title="Add a finding" description="A finding is a claim. It counts as an exposure once the vantage points have seen it." />
      <div className="q-cols">
        <div className="q-cols__main">
          <Card title="Finding" label="Finding to add" flush>
            <Form
              className=""
              label="Finding"
              fields={names}
              error={create.error}
              unknownOutcome={["It is not known whether the finding was recorded.", "Look for it in the cases before you send it again, because it would be recorded twice."]}
              errorFields={{
                hostname_quota_exceeded: { field: "target", message: "The quota of host names is used up. Use one that is in the list already, or ask an admin to raise the quota in the policy." },
              }}
              validate={() => problemsOf(draft)}
              onSubmit={() => {
                const request = findingOf(draft);
                if (request !== undefined) create.mutate(request);
              }}
            >
              <div className="q-card__body gap-5">
                <TextField
                  {...field("target")}
                  label="Target"
                  hint="A host name, a host name with a port, or an address that begins with http:// or https://."
                  autoComplete="off"
                  autoCapitalize="none"
                  spellCheck={false}
                  maxLength={4096}
                  required
                />
                <TextField
                  {...field("title")}
                  label="What was found"
                  hint="A few words. Every member can read them, so name no password and no key."
                  autoComplete="off"
                  maxLength={200}
                  required
                />
                <div className="md:max-w-64">
                  <SelectField
                    {...field("severity")}
                    label="Severity"
                    hint="It sets the due date once the case is confirmed. It has no effect on the checks."
                    options={[{ value: "", label: "Choose one" }, ...Object.entries(severities).map(([value, { label }]) => ({ value, label }))]}
                    required
                  />
                </div>
                <div
                  onChange={({ target }) => {
                    if (target instanceof HTMLInputElement) change("kind", target.value);
                  }}
                >
                  <ChoiceField name="kind" label="How to check it" options={kinds} defaultValue={draft.kind} />
                </div>
                {uses("check.matcher") && (
                  <SelectField
                    {...field("check.matcher")}
                    label="What it is"
                    options={Object.entries(matchers).map(([value, { label }]) => ({ value, label }))}
                  />
                )}
                {uses("check.contains") && (
                  <TextField
                    {...field("check.contains")}
                    label="Text on the page"
                    hint="At most 256 bytes. It goes on the ledger for good, so it must not be a secret."
                    autoComplete="off"
                    spellCheck={false}
                    maxLength={256}
                    required
                  />
                )}
                {(uses("check.path") || uses("check.port")) && (
                  <div className={uses("check.path") ? "grid gap-5 md:grid-cols-[7rem_minmax(0,1fr)_9rem] md:gap-4" : "md:max-w-40"}>
                    {uses("check.scheme") && (
                      <SelectField
                        {...field("check.scheme")}
                        label="Scheme"
                        options={[
                          { value: "https", label: "https" },
                          { value: "http", label: "http" },
                        ]}
                      />
                    )}
                    {uses("check.path") && (
                      <TextField {...field("check.path")} label="Path" placeholder="/" autoComplete="off" autoCapitalize="none" spellCheck={false} maxLength={512} required />
                    )}
                    <TextField
                      {...field("check.port")}
                      label="Port"
                      optional={uses("check.path")}
                      inputMode="numeric"
                      autoComplete="off"
                      maxLength={5}
                      required={!uses("check.path")}
                    />
                  </div>
                )}
              </div>
              <div className="q-card__foot">
                <Actions>
                  <Button type="submit" variant="primary" pending={create.isPending} pendingLabel="Adding…">
                    Add the finding
                  </Button>
                  <ButtonLink variant="quiet" to="/cases">
                    Cancel
                  </ButtonLink>
                </Actions>
              </div>
            </Form>
          </Card>
        </div>
        <aside aria-label="What will happen" className="q-cols__side lg:sticky lg:top-[calc(var(--spacing-topbar)+1.5rem)]">
          <Card title="What will happen" label="Preview" foot={<span>Nothing is recorded until you add the finding.</span>}>
            <Preview request={requestOf(draft)} />
          </Card>
        </aside>
      </div>
    </div>
  );
}

/** A value once it has been the same for a moment. */
function useSettled<T>(value: T, ms: number): T {
  const [settled, setSettled] = useState(value);
  useEffect(() => {
    const timer = setTimeout(() => {
      setSettled(value);
    }, ms);
    return () => {
      clearTimeout(timer);
    };
  }, [value, ms]);
  return settled;
}

/** What the server would do with the finding. It stores nothing for that. */
function Preview({ request }: { request: CreateFindingRequest | undefined }) {
  const text = useSettled(request === undefined ? "" : JSON.stringify(request), 300);
  const query = useQuery({
    queryKey: useOrganizationKey("finding-preview", text),
    queryFn: ({ signal }) => previewFinding(JSON.parse(text) as CreateFindingRequest, signal),
    enabled: text !== "",
    placeholderData: keepPreviousData,
    gcTime: 0,
    refetchOnWindowFocus: false,
  });
  return (
    <div role="status">
      {request === undefined || text === "" ? (
        <p className="q-subtle">Fill in the target and how to check it. This shows the check and the case before anything is recorded.</p>
      ) : query.isError ? (
        <Note>
          <b>{query.error instanceof ApiError && query.error.status === 422 ? "The recipe does not accept this." : "There is no preview now."}</b>{" "}
          {query.error instanceof ApiError && Object.keys(query.error.fields).length > 0
            ? Object.entries(query.error.fields)
                .map(([name, message]) => `${name.replace("check.", "")}: ${message}`)
                .join(". ")
            : describeError(query.error)}
        </Note>
      ) : query.data === undefined ? (
        <p className="q-subtle">Asking the server…</p>
      ) : (
        <PreviewAnswer answer={query.data} />
      )}
    </div>
  );
}

/** What another finding changes in a case that is not open (finding-mapping.md, section 5). */
const joining: Partial<Record<CaseState, string>> = {
  not_reproduced: "That case becomes New and is checked again.",
  closed_verified: "That closed case is checked at once. Only what the vantage points see can open it again.",
};

function PreviewAnswer({ answer }: { answer: FindingPreview }): ReactNode {
  const canReadDomains = usePermission("domain.read");
  if (!answer.acceptable) {
    return (
      <Note>
        <b>This target will be refused.</b> {rejections[answer.reason]}.
        {answer.reason === "outside_organisation_domains" && (
          <>
            {" "}
            Its domain has to be added to the organisation first.{" "}
            {canReadDomains && (
              <Link to="/domains" className="q-link">
                Go to the domains
              </Link>
            )}
          </>
        )}
      </Note>
    );
  }
  const { mapping, ownership, existingCase, hostname, newHostname } = answer;
  return (
    <div className="q-stack gap-4">
      <Facts>
        <Fact label="Case">
          {existingCase === undefined ? (
            "Opens a new case"
          ) : (
            <>
              Joins{" "}
              <Link to={`/cases/${existingCase.id}`} className="q-link">
                {titleOf(existingCase)}
              </Link>
              , which reports the same.
              <span className="mt-1 block">
                <CaseStateMark state={existingCase.state} />
              </span>
            </>
          )}
        </Fact>
        <Fact label="Host name">
          <span className="q-mono">{hostname}</span>
          {newHostname && <span className="q-text-s q-subtle block">New. It is added to {ownership.domain}.</span>}
        </Fact>
        {mapping.verifiable && (
          <>
            <Fact label="Recipe">
              <span className="q-mono">{recipeOf(mapping.check)}</span>
            </Fact>
            <Fact label="Checks">
              <span className="q-mono">{targetOf(mapping.check)}</span>
            </Fact>
          </>
        )}
      </Facts>
      {mapping.verifiable ? (
        <>
          <p className="wrap-anywhere">{methodOf(mapping.check)}</p>
          {ownership.checksAllowed ? (
            <p className="q-text-s q-subtle">
              {existingCase === undefined
                ? "The check starts by itself once the finding is recorded."
                : (joining[existingCase.state] ?? "The checks of that case go on as they are.")}
            </p>
          ) : (
            <Note tone="unsure">
              <b>{ownership.domain} is not proven.</b>{" "}
              {existingCase === undefined
                ? "The case waits as New, and is checked by itself once the proof holds."
                : "The checks of that case are stopped until the proof holds."}{" "}
              {canReadDomains && ownership.domainId !== undefined && (
                <Link to={`/domains/${ownership.domainId}`} className="q-link">
                  Go to the proof
                </Link>
              )}
            </Note>
          )}
        </>
      ) : (
        <Note>
          <b>No recipe can check this, so the case will be Unverifiable.</b> {causes[mapping.cause]}
        </Note>
      )}
    </div>
  );
}

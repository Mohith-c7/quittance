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
import { Button, ButtonLink } from "../ui/Button";
import { CaseStateMark } from "../ui/CaseState";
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
    <>
      <nav aria-label="Breadcrumb" className="mb-1 text-small">
        <Link to="/cases" className="link max-md:inline-flex max-md:min-h-11 max-md:items-center">
          Cases
        </Link>
      </nav>
      <PageHeader title="Add a finding" />
      <div className="grid gap-x-12 gap-y-8 lg:grid-cols-[minmax(0,40rem)_minmax(0,24rem)]">
        <Form
          label="Finding"
          fields={names}
          error={create.error}
          unknownOutcome={["It is not known whether the finding was recorded.", "Look for it in the cases before you send it again, because it would be recorded twice."]}
          errorFields={{
            open_case_quota_exceeded: { message: "The quota of open cases is used up. Close some first, or ask an admin to raise it in the policy." },
            hostname_quota_exceeded: { field: "target", message: "The quota of host names is used up, so no new one can be added." },
          }}
          validate={() => problemsOf(draft)}
          onSubmit={() => {
            const request = findingOf(draft);
            if (request !== undefined) create.mutate(request);
          }}
        >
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
          <SelectField
            {...field("severity")}
            label="Severity"
            hint="It sets the due date once the case is confirmed. It has no effect on the checks."
            options={[{ value: "", label: "Choose one" }, ...Object.entries(severities).map(([value, { label }]) => ({ value, label }))]}
            required
          />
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
            <div className={uses("check.path") ? "grid gap-4 md:grid-cols-[7rem_minmax(0,1fr)_9rem]" : "md:max-w-40"}>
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
          <Actions>
            <Button type="submit" variant="primary" pending={create.isPending} pendingLabel="Adding…">
              Add the finding
            </Button>
            <ButtonLink to="/cases">Cancel</ButtonLink>
          </Actions>
        </Form>
        <aside aria-label="What will happen" className="min-w-0 lg:border-l lg:border-line lg:pl-6">
          <div className="lg:sticky lg:top-[calc(var(--spacing-bar)+1rem)]">
            <h2 className="mb-2">What will happen</h2>
            <Preview request={requestOf(draft)} />
          </div>
        </aside>
      </div>
    </>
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
        <p className="text-ink-2">Fill in the target and how to check it. This shows the check and the case before anything is recorded.</p>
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
        <p className="text-ink-2">Asking the server…</p>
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
              <Link to="/domains" className="link">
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
    <div className="grid gap-3">
      <Facts>
        <Fact label="Case">
          {existingCase === undefined ? (
            "Opens a new case"
          ) : (
            <>
              Joins{" "}
              <Link to={`/cases/${existingCase.id}`} className="link">
                {titleOf(existingCase)}
              </Link>
              , which reports the same.
              <span className="mt-0.5 block">
                <CaseStateMark state={existingCase.state} />
              </span>
            </>
          )}
        </Fact>
        <Fact label="Host name">
          <span className="data">{hostname}</span>
          {newHostname && <span className="block text-small text-ink-2">New. It is added to {ownership.domain}.</span>}
        </Fact>
        {mapping.verifiable && (
          <>
            <Fact label="Recipe">
              <span className="data">{recipeOf(mapping.check)}</span>
            </Fact>
            <Fact label="Checks">
              <span className="data">{targetOf(mapping.check)}</span>
            </Fact>
          </>
        )}
      </Facts>
      {mapping.verifiable ? (
        <>
          <p className="border-t border-line pt-3">{methodOf(mapping.check)}</p>
          {ownership.checksAllowed ? (
            <p className="text-small text-ink-2">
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
                <Link to={`/domains/${ownership.domainId}`} className="link">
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

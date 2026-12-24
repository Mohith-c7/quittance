import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useId, useRef, useState, type DragEvent } from "react";
import { Link } from "react-router";

import { uploadNuclei, type NucleiUpload, type RejectionReason } from "../api/cases";
import { describeError, hasCode, isOutcomeUnknown } from "../api/errors";
import { useCasesKey } from "../cases/data";
import { rejections } from "../cases/words";
import { usePermission } from "../session/session";
import { isolated } from "../ui/bidi";
import { Button, ButtonLink } from "../ui/Button";
import { formatCount } from "../ui/clock";
import { Digest } from "../ui/Copy";
import { formatBytes, saveFile } from "../ui/download";
import { Fact, Facts, Section } from "../ui/Facts";
import { FieldError } from "../ui/Form";
import { RecordIcon } from "../ui/icons";
import { Notice } from "../ui/Notice";
import { PageHeader } from "../ui/PageHeader";
import { Table } from "../ui/Table";

/** The limits of the server (docs/architecture/finding-mapping.md, section 3), which refuses a larger file as a whole. */
const largestFile = 10 * 1024 * 1024;

/** The browser cannot read the chosen file any more, so nothing was sent. */
class UnreadableFileError extends Error {}

/** Brings in the results of a nuclei scan and says what became of every line. */
export function ImportPage() {
  const client = useQueryClient();
  const casesKey = useCasesKey();
  const canReadDomains = usePermission("domain.read");
  const upload = useMutation({
    mutationFn: async (chosen: File) => {
      let bytes: ArrayBuffer;
      try {
        bytes = await chosen.arrayBuffer();
      } catch {
        // For example because nuclei has written the file again since it was chosen.
        throw new UnreadableFileError();
      }
      return uploadNuclei(bytes);
    },
    onSettled: () => void client.invalidateQueries({ queryKey: casesKey }),
  });
  const [file, setFile] = useState<File>();
  if (upload.data !== undefined && file !== undefined) {
    return (
      <Frame>
        <Outcome
          file={file.name}
          answer={upload.data}
          onAnother={() => {
            setFile(undefined);
            upload.reset();
          }}
        />
      </Frame>
    );
  }
  return (
    <Frame>
      <div className="max-w-form">
        <p>
          Upload the results of a nuclei scan as a JSONL file. Each line is accepted or rejected on its own. Every accepted line opens a case or
          joins one that reports the same.
        </p>
        <FileField
          file={file}
          onChoose={(chosen) => {
            setFile(chosen);
            upload.reset();
          }}
          busy={upload.isPending}
        />
        <ul className="mt-4 list-disc pl-4.5 text-small text-ink-2 *:py-0.5">
          <li>Requests, responses and extracted results are dropped and never stored.</li>
          <li>
            At most 10 MiB and 20,000 lines, 64 KiB in each. Run nuclei with <code>-omit-raw</code> to keep the lines short.
          </li>
          <li>
            <p>
              Only targets under{" "}
              {canReadDomains ? (
                <Link to="/domains" className="link">
                  the domains of this organisation
                </Link>
              ) : (
                "the domains of this organisation"
              )}{" "}
              are accepted, and none that are IP addresses.
            </p>
          </li>
        </ul>
        {upload.isError && (
          <div className="mt-4">
            <Notice tone="error">
              {upload.error instanceof UnreadableFileError ? (
                <>
                  <b>The file could not be read.</b> Choose it again. Nothing was sent.
                </>
              ) : (
                <>
                  <b>{isOutcomeUnknown(upload.error) ? "It is not known whether the file was stored." : "Nothing of the file was stored."}</b>{" "}
                  {explain(upload.error)}
                </>
              )}
            </Notice>
          </div>
        )}
        <div className="mt-5 flex flex-wrap gap-2">
          <Button
            variant="primary"
            unavailable={file === undefined ? "Choose a file first." : file.size > largestFile ? "Choose a smaller file." : undefined}
            pending={upload.isPending}
            pendingLabel="Uploading…"
            onClick={() => {
              if (file !== undefined) upload.mutate(file);
            }}
          >
            Upload the file
          </Button>
          <ButtonLink to="/cases">Back to the cases</ButtonLink>
        </div>
        <p role="status" className="mt-2 text-small text-ink-2">
          {upload.isPending && "Reading a large file can take about 10 seconds."}
        </p>
      </div>
    </Frame>
  );
}

function Frame({ children }: { children: React.ReactNode }) {
  return (
    <>
      <nav aria-label="Breadcrumb" className="mb-1 text-small">
        <Link to="/cases" className="link max-md:inline-flex max-md:min-h-11 max-md:items-center">
          Cases
        </Link>
      </nav>
      <PageHeader title="Import findings" />
      {children}
    </>
  );
}

function explain(error: Error): string {
  if (hasCode(error, "open_case_quota_exceeded")) {
    return "Its cases would exceed the quota of open cases. Close some first, or ask an admin to raise the quota in the policy.";
  }
  if (hasCode(error, "too_many_lines")) return "The file has more than 20,000 lines. Split it and upload the parts.";
  if (hasCode(error, "body_too_large")) return "The file is larger than 10 MiB. Split it and upload the parts.";
  if (isOutcomeUnknown(error)) return `${describeError(error)} Look at the cases before you upload it again.`;
  return describeError(error);
}

interface FileFieldProps {
  file: File | undefined;
  onChoose: (file: File) => void;
  busy: boolean;
}

/** The file field of the browser with a larger area around it, where a file can be dropped. */
function FileField({ file, onChoose, busy }: FileFieldProps) {
  const id = useId();
  const input = useRef<HTMLInputElement>(null);
  const [over, setOver] = useState(false);
  const tooLarge = file !== undefined && file.size > largestFile;
  const choose = (files: FileList | null) => {
    const first = files?.[0];
    if (first !== undefined && !busy) onChoose(first);
  };
  const drag = (inside: boolean) => (event: DragEvent) => {
    // Without this the browser opens the file in place of the application.
    event.preventDefault();
    setOver(inside);
  };
  return (
    <div className="mt-4">
      <div
        onDragOver={drag(true)}
        onDragLeave={drag(false)}
        onDrop={(event) => {
          drag(false)(event);
          choose(event.dataTransfer.files);
        }}
        className={`flex flex-wrap items-center gap-x-4 gap-y-3 rounded-frame border border-dashed px-4 py-5 has-focus-visible:outline-2 has-focus-visible:outline-offset-2 has-focus-visible:outline-accent ${
          over ? "border-accent bg-accent-soft" : tooLarge ? "border-exposed" : "border-line-strong"
        }`}
      >
        <RecordIcon className="size-6 text-ink-2" />
        <div className="min-w-0 flex-1 basis-60">
          <label htmlFor={id} className="block font-medium">
            Results of nuclei
          </label>
          <p id={`${id}-file`} className="text-small text-ink-2 wrap-anywhere">
            {file === undefined ? "Choose a JSONL file, or drop it here." : `${isolated(file.name)}, ${formatBytes(file.size)}`}
          </p>
        </div>
        <input
          ref={input}
          id={id}
          type="file"
          accept=".jsonl,.ndjson,.json,.txt,application/x-ndjson"
          aria-invalid={tooLarge}
          aria-describedby={`${id}-file${tooLarge ? ` ${id}-error` : ""}`}
          onChange={(event) => {
            choose(event.currentTarget.files);
            // Choosing the same file again, after it was changed, is a choice too.
            event.currentTarget.value = "";
          }}
          className="sr-only"
        />
        {/* The field above has the name and the focus. This is what people see of it. */}
        <span aria-hidden="true">
          <Button
            tabIndex={-1}
            aria-disabled={busy}
            onClick={() => {
              input.current?.click();
            }}
          >
            {file === undefined ? "Choose a file" : "Choose another file"}
          </Button>
        </span>
      </div>
      {tooLarge && (
        <FieldError field={id}>The file has {formatBytes(file.size)}, and at most 10 MiB are accepted. Split it and upload the parts.</FieldError>
      )}
    </div>
  );
}

type Rejection = NucleiUpload["rejections"][number];

const step = 100;

function Outcome({ file, answer, onAnother }: { file: string; answer: NucleiUpload; onAnother: () => void }) {
  const { accepted, openedCases, joined, rejected } = answer;
  const [shown, setShown] = useState(step);
  const lines = accepted + rejected;
  const byReason = new Map<RejectionReason, number>();
  for (const { reason } of answer.rejections) byReason.set(reason, (byReason.get(reason) ?? 0) + 1);
  return (
    <div className="grid max-w-form gap-7">
      <section aria-label="Result">
        <h2 role="status" className="mb-2">
          {accepted === 0
            ? "No line was accepted"
            : `${formatCount(accepted)} of ${formatCount(lines)} ${lines === 1 ? "line was" : "lines were"} accepted`}
        </h2>
        <div className="border-t border-line pt-3">
          <Facts>
            <Fact label="New cases">{none(openedCases)}</Fact>
            <Fact label="Joined to cases">{joined === 0 ? "None" : `${formatCount(joined)}, because a case reports the same already`}</Fact>
            <Fact label="Rejected">{none(rejected)}</Fact>
            <Fact label="File">
              {file}
              <span className="block text-small text-ink-2">
                Digest <Digest label="digest of the file" value={answer.sha256} />
                {accepted > 0 && ", recorded with every finding"}
              </span>
            </Fact>
          </Facts>
        </div>
        {openedCases > 0 && (
          <p className="mt-3 text-ink-2">New cases are checked by themselves, as soon as their domain is proven and the quota of runs allows it.</p>
        )}
        <div className="mt-4 flex flex-wrap gap-2">
          {accepted > 0 && (
            <ButtonLink variant="primary" to="/cases">
              Show the open cases
            </ButtonLink>
          )}
          <Button variant={accepted === 0 ? "primary" : "secondary"} onClick={onAnother}>
            Import another file
          </Button>
        </div>
      </section>
      {rejected > 0 && (
        <Section
          title="Rejected lines"
          note="Nothing of a line is shown or kept."
          actions={
            <Button
              onClick={() => {
                saveFile("rejected-lines.csv", new Blob([asCsv(answer.rejections)], { type: "text/csv" }));
              }}
            >
              Download the list
            </Button>
          }
        >
          {byReason.size > 1 && rejected > step && (
            <ul className="mb-3 text-small text-ink-2">
              {[...byReason].map(([reason, count]) => (
                <li key={reason}>
                  {formatCount(count)} {count === 1 ? "line" : "lines"}: {rejections[reason]}
                </li>
              ))}
            </ul>
          )}
          <Table<Rejection>
            label="Rejected lines"
            rows={answer.rejections.slice(0, shown)}
            rowKey={({ line }) => String(line)}
            columns={[
              { header: "Line", record: "title", cell: ({ line }) => <span className="data">{line}</span> },
              { header: "Reason", record: "line", wide: true, cell: ({ reason }) => rejections[reason] },
            ]}
          />
          {answer.rejections.length > shown && (
            <div className="mt-3 flex flex-wrap items-center gap-x-4 gap-y-2 text-small text-ink-2">
              <Button
                onClick={() => {
                  setShown(shown + step);
                }}
              >
                Show {Math.min(step, answer.rejections.length - shown)} more
              </Button>
              The first {formatCount(shown)} of {formatCount(answer.rejections.length)} lines.
            </div>
          )}
        </Section>
      )}
    </div>
  );
}

const none = (count: number) => (count === 0 ? "None" : formatCount(count));

/** Line and reason. The words have no quotes and no line breaks, and none begins like a formula. */
const asCsv = (lines: readonly Rejection[]) =>
  ["line,reason,meaning", ...lines.map(({ line, reason }) => `${String(line)},${reason},"${rejections[reason]}"`)].join("\r\n") + "\r\n";

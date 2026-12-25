import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useId, useRef, useState, type DragEvent, type ReactNode } from "react";
import { Link } from "react-router";

import { uploadNuclei, type NucleiUpload, type RejectionReason } from "../api/cases";
import { describeError, hasCode, isOutcomeUnknown } from "../api/errors";
import { ImportIcon } from "../app/navigationIcons";
import { useCasesKey } from "../cases/data";
import { rejections } from "../cases/words";
import { usePermission } from "../session/session";
import { isolated } from "../ui/bidi";
import { Breadcrumb } from "../ui/Breadcrumb";
import { Button, ButtonLink } from "../ui/Button";
import { Card } from "../ui/Card";
import { formatCount } from "../ui/clock";
import { Digest } from "../ui/Copy";
import { formatBytes, saveFile } from "../ui/download";
import { FieldError } from "../ui/Form";
import { Note, Notice } from "../ui/Notice";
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
      <Note>
        <p>
          <b>Requests, responses and extracted results are dropped and never stored.</b>
        </p>
        <p>
          Only targets under{" "}
          {canReadDomains ? (
            <Link to="/domains" className="q-link">
              the domains of this organisation
            </Link>
          ) : (
            "the domains of this organisation"
          )}{" "}
          are accepted, and none that are IP addresses.
        </p>
      </Note>
      <FileField
        file={file}
        onChoose={(chosen) => {
          setFile(chosen);
          upload.reset();
        }}
        busy={upload.isPending}
      />
      {upload.isError && (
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
      )}
      <div className="q-stack">
        <div className="flex flex-wrap gap-2">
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
          <ButtonLink variant="quiet" to="/cases">
            Back to the cases
          </ButtonLink>
        </div>
        <p role="status" className="q-text-s q-subtle">
          {upload.isPending && "A large file can take 15 seconds, and longer while others work. Stay on this page until the answer is here."}
        </p>
      </div>
    </Frame>
  );
}

function Frame({ children }: { children: ReactNode }) {
  return (
    <div className="q-page">
      <Breadcrumb to="/cases" label="Cases" here="Import findings" />
      <PageHeader
        title="Import findings"
        description="Upload the results of a nuclei scan as a JSONL file. Each line is accepted or rejected on its own. Every accepted line opens a case or joins one that reports the same."
      />
      {children}
    </div>
  );
}

function explain(error: Error): string {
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
    <div>
      <div
        onDragOver={drag(true)}
        onDragLeave={drag(false)}
        onDrop={(event) => {
          drag(false)(event);
          choose(event.dataTransfer.files);
        }}
        className={`q-dropzone relative has-focus-visible:outline-2 has-focus-visible:outline-offset-2 has-focus-visible:outline-border-focus ${
          over ? "border-brand bg-surface-selected" : tooLarge ? "border-danger-bold" : ""
        }`}
      >
        <span className="q-empty__icon">
          <ImportIcon />
        </span>
        <label htmlFor={id} className="q-h3">
          Results of nuclei
        </label>
        <p id={`${id}-file`} className="q-subtle max-w-full wrap-anywhere">
          {file === undefined ? "Choose a JSONL file, or drop it here." : `${isolated(file.name)}, ${formatBytes(file.size)}`}
        </p>
        <input
          ref={input}
          id={id}
          type="file"
          accept=".jsonl,.ndjson,.json,.txt,application/x-ndjson"
          aria-invalid={tooLarge}
          aria-describedby={`${id}-file ${id}-limits${tooLarge ? ` ${id}-error` : ""}`}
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
        <p id={`${id}-limits`} className="q-hint">
          At most 10 MiB and 20,000 lines, 64 KiB in each. Run nuclei with <code>-omit-raw</code> to keep the lines short.
        </p>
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
    <>
      <section aria-label="Result" className="q-stack gap-4">
        <div className="flex flex-wrap items-end justify-between gap-x-4 gap-y-3">
          <div className="q-stack gap-1">
            <h2 role="status" className="q-h2">
              {accepted === 0
                ? "No line was accepted"
                : `${formatCount(accepted)} of ${formatCount(lines)} ${lines === 1 ? "line was" : "lines were"} accepted`}
            </h2>
            <p className="q-subtle wrap-anywhere">
              <span className="q-mono">{isolated(file)}</span>, digest <Digest label="digest of the file" value={answer.sha256} />
              {accepted > 0 && ", recorded with every finding"}
            </p>
          </div>
          <div className="flex flex-wrap gap-2">
            <Button variant={accepted === 0 ? "primary" : "secondary"} onClick={onAnother}>
              Import another file
            </Button>
            {accepted > 0 && (
              <ButtonLink variant="primary" to="/cases">
                Show the open cases
              </ButtonLink>
            )}
          </div>
        </div>
        <dl className="q-tiles">
          <Tile label="New cases" value={openedCases} tone="q-tone-brand">
            Checked by themselves, as soon as their domain is proven and the quota of runs allows it
          </Tile>
          <Tile label="Joined to cases" value={joined}>
            A case reports the same already
          </Tile>
          <Tile label="Rejected" value={rejected} tone="q-tone-warning">
            Nothing of these lines was stored
          </Tile>
        </dl>
      </section>
      {rejected > 0 && (
        <Card
          title="Rejected lines"
          note="Nothing of a line is shown or kept. The number is the line in your file."
          flush
          actions={
            <Button
              onClick={() => {
                saveFile("rejected-lines.csv", new Blob([asCsv(answer.rejections)], { type: "text/csv" }));
              }}
            >
              Download the list
            </Button>
          }
          {...(answer.rejections.length > shown && {
            foot: (
              <>
                The first {formatCount(shown)} of {formatCount(answer.rejections.length)} lines.
                <div className="q-push">
                  <Button
                    onClick={() => {
                      setShown(shown + step);
                    }}
                  >
                    Show {Math.min(step, answer.rejections.length - shown)} more
                  </Button>
                </div>
              </>
            ),
          })}
        >
          {byReason.size > 1 && rejected > step && (
            <ul className="q-text-s q-subtle border-b border-border px-4 py-3">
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
              { header: "Line", record: "title", cell: ({ line }) => <span className="q-mono">{line}</span> },
              { header: "Reason", record: "line", wide: true, cell: ({ reason }) => rejections[reason] },
            ]}
          />
        </Card>
      )}
    </>
  );
}

/** One number of the result. It has a colour only if it is about something. */
function Tile({ label, value, tone = "", children }: { label: string; value: number; tone?: string; children: string }) {
  return (
    <div className={`q-card q-stat ${value > 0 ? tone : ""}`}>
      <dt className="q-stat__label">{label}</dt>
      <dd className="q-stat__value">{formatCount(value)}</dd>
      <dd className="q-stat__meta">{children}</dd>
    </div>
  );
}

/** Line and reason. The words have no quotes and no line breaks, and none begins like a formula. */
const asCsv = (lines: readonly Rejection[]) =>
  ["line,reason,meaning", ...lines.map(({ line, reason }) => `${String(line)},${reason},"${rejections[reason]}"`)].join("\r\n") + "\r\n";

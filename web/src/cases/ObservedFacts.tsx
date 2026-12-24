import type { ReactNode } from "react";

import type { Check, Observation, ObservationFacts, OutcomeReason } from "../api/cases";
import { answerText, proofReason } from "../domains/words";
import { isolated } from "../ui/bidi";
import { formatCount } from "../ui/clock";
import { Digest } from "../ui/Copy";
import { outcomes, reasonText } from "../ui/Outcome";
import { Time } from "../ui/Time";
import { defectNames } from "./words";

/** What some outcomes say and what they do not. DESIGN.md, 6.6, wants the first two in every evidence. */
const remarks: Partial<Record<OutcomeReason, string>> = {
  access_denied: "The path may still be public elsewhere.",
  filtered: "The port may still be reachable from elsewhere.",
  no_alias: "A DNS provider that hides the alias gives the same answer.",
  alias_target_exists: "That does not say who created it.",
  service_name_in_use: "That does not say who created it.",
};

type AddressResult = NonNullable<ObservationFacts["perAddress"]>[number];

interface ObservedFactsProps {
  reason: OutcomeReason;
  observation: Observation;
  check: Check | undefined;
}

/** The recorded facts of one vantage point in words. Nothing here was more than what it signed. */
export function ObservedFacts({ reason, observation, check }: ObservedFactsProps) {
  const { facts, control } = observation;
  const { perAddress = [], deniedAddresses = [], uncheckedAddresses, aliases, missingName, missingDomain, service } = facts;
  const { nameServers } = facts;
  if (nameServers !== undefined) {
    return (
      <div className="grid gap-1 wrap-anywhere">
        <p>{proofReason({ outcomeReason: reason, nameServers })}.</p>
        {nameServers.map((server) => (
          <p key={`${server.name} ${server.address}`} className="text-ink-2">
            <span className="data">
              {server.name}, {server.address}
            </span>
            : {answerText(server)}
          </p>
        ))}
        {facts.zone !== undefined && (
          <p className="text-ink-2">
            Zone <span className="data">{facts.zone}</span>
          </p>
        )}
      </div>
    );
  }
  const remark = remarks[reason];
  const several = perAddress.length > 1;
  return (
    <div className="grid gap-1 wrap-anywhere">
      {perAddress.map((result) => (
        <div key={result.address}>
          {several && (
            <span className="text-ink-2">
              <span className="data">{result.address}</span>: {outcomes[result.outcome].label}.{" "}
            </span>
          )}
          <Answer result={result} facts={facts} endpoint={control.endpointReachable} />
        </div>
      ))}
      {aliases !== undefined && (
        <p>
          Alias of <span className="data">{aliases.join(" → ")}</span>.
        </p>
      )}
      {missingName !== undefined && missingDomain === undefined && aliases?.at(-1) !== missingName && (
        <p>
          <span className="data">{missingName}</span> does not exist.
        </p>
      )}
      {missingName !== undefined && missingDomain === undefined && aliases?.at(-1) === missingName && <p>That name does not exist.</p>}
      {missingDomain !== undefined && (
        <p>
          The domain <span className="data">{missingDomain}</span> is not in the DNS.
        </p>
      )}
      {facts.otherAliases !== undefined && (
        <p>
          Another answer of the resolver had <span className="data">{facts.otherAliases.join(" → ")}</span>.
        </p>
      )}
      {service !== undefined && <p>Hosting service: {service}.</p>}
      {perAddress.length === 0 && aliases === undefined && <p>{reasonText(reason)}.</p>}
      {!control.resolved && <p className="text-ink-2">No resolver answered, so this says nothing about the exposure.</p>}
      {deniedAddresses.length > 0 && (
        <p className="text-ink-2">
          Not contacted, because not public: <span className="data">{deniedAddresses.join(", ")}</span>
        </p>
      )}
      {uncheckedAddresses !== undefined && (
        <p className="text-ink-2">
          {formatCount(uncheckedAddresses)} more {uncheckedAddresses === 1 ? "address was" : "addresses were"} not checked.
        </p>
      )}
      {check !== undefined && remark !== undefined && <p className="text-ink-2">{remark}</p>}
    </div>
  );
}

function Answer({ result, facts, endpoint }: { result: AddressResult; facts: ObservationFacts; endpoint: boolean | undefined }): ReactNode {
  const { reason, http, certificate, address } = result;
  if (certificate !== undefined) {
    const { defects, uncertainDefects, notBefore, notAfter, leafSha256, selfSigned } = certificate;
    return (
      <>
        Valid from <Time value={notBefore} /> to <Time value={notAfter} />
        {defects.length > 0 && `, ${defects.map((defect) => defectNames[defect]).join(", ")}`}
        {uncertainDefects.length > 0 && `, perhaps ${uncertainDefects.map((defect) => defectNames[defect]).join(", ")}`}
        {selfSigned && ", self-signed"}.
        <span className="block text-ink-2">
          Certificate <Digest label="certificate digest" value={leafSha256} />
        </span>
      </>
    );
  }
  if (http !== undefined) {
    const { status, body, locationHost, locationScheme, contentLength } = http;
    return (
      <>
        Status {status}
        {body !== undefined
          ? `, ${formatCount(body.length)} bytes${body.truncated ? " read of a longer answer" : ""}. Rule ${body.matcherId} ${body.matched ? "matched" : "not matched"}.`
          : contentLength !== undefined && contentLength !== "0"
            ? `. The body was not read.`
            : "."}
        {locationHost !== undefined && (
          <>
            {" "}
            Redirects to <span className="data">{`${locationScheme ?? "https"}://${isolated(locationHost)}`}</span>, which was not followed.
          </>
        )}
        {body !== undefined && (
          <span className="block text-ink-2">
            Body digest <Digest label="body digest" value={body.sha256} />
          </span>
        )}
      </>
    );
  }
  if (reason === "filtered" || reason === "host_unreachable") {
    const answered = (facts.controlPorts ?? []).filter((port) => port.address === address && port.result !== "no_answer");
    if (reason === "filtered") {
      return answered.length > 0
        ? `No answer, although port ${answered.map(({ port }) => port).join(" and ")} of the same address answers.`
        : "No answer, although the control endpoint of the vantage point answers.";
    }
    return `No connection. ${endpoint === false || (facts.controlPorts ?? []).length > 0 ? "The control check failed too, so" : "So"} this says nothing about the exposure.`;
  }
  return (
    <>
      {reasonText(reason)} at <span className="data">{address}</span>.
    </>
  );
}

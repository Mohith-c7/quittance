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
};

const Name = ({ children }: { children: string | undefined }) => <span className="q-mono">{children}</span>;

const notYours = "Quittance cannot see who created it: you, or a stranger who has taken over this name. Check now that it is yours.";
const removeAlias = "To have the fix verified, remove the alias at your own DNS or change it to address records, then check again.";

/** What an answer about an alias means: docs/architecture/recipes.md, section 7, word for word. */
function aliasSentence(reason: OutcomeReason, { aliases = [], missingName, missingDomain }: ObservationFacts): ReactNode {
  switch (reason) {
    case "no_alias":
      return "The name is no longer an alias, or never was.";
    case "alias_target_exists":
      return (
        <>
          The alias leads to <Name>{aliases[0]}</Name>, which exists. {notYours} {removeAlias}
          {missingName !== undefined && (
            <>
              {" "}
              From there the alias leads on to <Name>{missingName}</Name>, which does not exist.
            </>
          )}
        </>
      );
    case "alias_within_domain":
      return (
        <>
          The alias is broken: <Name>{missingName}</Name> does not exist. It is in the same registrable domain as this name, so only the operator of that
          domain can create it. If the operator gives names there to customers, one of them could.
        </>
      );
    case "service_name_in_use":
      return `The hosting service has a site under this name. ${notYours} ${removeAlias}`;
    case "alias_domain_not_found":
      return (
        <>
          The alias leads into <Name>{missingDomain}</Name>, a domain that is not in the DNS. If it is unregistered, anyone who registers it controls this
          name. Check with a registrar now.
        </>
      );
    case "service_name_not_found":
      return (
        <>
          The alias leads to <Name>{missingName}</Name>, which no longer exists at the hosting service. The provider says other customers can take such
          names.
        </>
      );
    case "service_says_unclaimed":
      return "The hosting service says that it has no site for this name. The provider says any of its customers can create one.";
    case "alias_target_not_found":
      return (
        <>
          The alias leads to <Name>{missingName}</Name>, which does not exist. Whether a stranger could create it is not known.
        </>
      );
    case "service_answer_unclear":
      return "The hosting service answered, but not in a way that shows whether the site exists.";
    case "service_unreachable":
      return "The hosting service gave no usable answer, so it is not known whether the site exists.";
    default:
      return undefined;
  }
}

type Certificate = NonNullable<AddressResult["certificate"]>;

/** The same for a certificate. */
function certificateSentence(reason: OutcomeReason, { notBefore, notAfter, selfSigned, defects, uncertainDefects }: Certificate): ReactNode {
  switch (reason) {
    case "certificate_expired":
      return (
        <>
          The certificate expired on <Time value={notAfter} />.
        </>
      );
    case "certificate_name_mismatch":
      return "The certificate was not issued for this host name.";
    case "certificate_not_yet_valid":
      return (
        <>
          The certificate is not valid before <Time value={notBefore} />.
        </>
      );
    case "certificate_untrusted":
      return selfSigned
        ? "The certificate is self-signed."
        : "The certificate does not lead to a certificate authority that this vantage point trusts.";
    case "certificate_valid":
      return "The certificate is in date, matches the host name and is trusted by this vantage point.";
    case "watched_defect_absent":
      return `The problem this case is about is gone, but the certificate has another one: ${[...defects, ...uncertainDefects].map((defect) => defectNames[defect]).join(", ")}.`;
    case "validity_boundary":
      return "The certificate starts or stops being valid within minutes of this check. The clock is not exact enough to decide.";
    default:
      return undefined;
  }
}

type AddressResult = NonNullable<ObservationFacts["perAddress"]>[number];

interface ObservedFactsProps {
  reason: OutcomeReason;
  observation: Observation;
  check: Check | undefined;
}

/** The recorded facts of one vantage point in words. Nothing here was more than what it signed. */
export function ObservedFacts({ reason, observation, check }: ObservedFactsProps) {
  const { facts, control } = observation;
  const { perAddress = [], deniedAddresses = [], uncheckedAddresses, aliases, service } = facts;
  const { nameServers } = facts;
  if (nameServers !== undefined) {
    return (
      <div className="grid gap-1 wrap-anywhere">
        <p>{proofReason({ outcomeReason: reason, nameServers })}.</p>
        {nameServers.map((server) => (
          <p key={`${server.name} ${server.address}`} className="text-text-subtle">
            <span className="q-mono">
              {server.name}, {server.address}
            </span>
            : {answerText(server)}
          </p>
        ))}
        {facts.zone !== undefined && (
          <p className="text-text-subtle">
            Zone <span className="q-mono">{facts.zone}</span>
          </p>
        )}
      </div>
    );
  }
  const remark = remarks[reason];
  const meaning = aliasSentence(reason, facts);
  const several = perAddress.length > 1;
  return (
    <div className="grid gap-1 wrap-anywhere">
      {meaning !== undefined && <p>{meaning}</p>}
      {perAddress.map((result) => (
        <div key={result.address}>
          {several && (
            <span className="text-text-subtle">
              <span className="q-mono">{result.address}</span>: {outcomes[result.outcome].label}.{" "}
            </span>
          )}
          <Answer result={result} facts={facts} endpoint={control.endpointReachable} />
        </div>
      ))}
      {aliases !== undefined && (
        <p>
          Alias of <span className="q-mono">{aliases.join(" → ")}</span>.
        </p>
      )}
      {facts.otherAliases !== undefined && (
        <p>
          Another answer of the resolver had <span className="q-mono">{facts.otherAliases.join(" → ")}</span>.
        </p>
      )}
      {service !== undefined && <p>Hosting service: {service}.</p>}
      {meaning === undefined && perAddress.length === 0 && aliases === undefined && <p>{reasonText(reason)}.</p>}
      {!control.resolved && <p className="text-text-subtle">No resolver answered, so this says nothing about the exposure.</p>}
      {deniedAddresses.length > 0 && (
        <p className="text-text-subtle">
          Not contacted, because not public: <span className="q-mono">{deniedAddresses.join(", ")}</span>
        </p>
      )}
      {uncheckedAddresses !== undefined && (
        <p className="text-text-subtle">
          {formatCount(uncheckedAddresses)} more {uncheckedAddresses === 1 ? "address was" : "addresses were"} not checked.
        </p>
      )}
      {check !== undefined && remark !== undefined && <p className="text-text-subtle">{remark}</p>}
    </div>
  );
}

function Answer({ result, facts, endpoint }: { result: AddressResult; facts: ObservationFacts; endpoint: boolean | undefined }): ReactNode {
  const { reason, http, certificate, address } = result;
  if (certificate !== undefined) {
    const { defects, uncertainDefects, notBefore, notAfter, leafSha256, selfSigned } = certificate;
    return (
      <>
        {certificateSentence(reason, certificate)} Valid from <Time value={notBefore} /> to <Time value={notAfter} />
        {defects.length > 0 && `, ${defects.map((defect) => defectNames[defect]).join(", ")}`}
        {uncertainDefects.length > 0 && `, perhaps ${uncertainDefects.map((defect) => defectNames[defect]).join(", ")}`}
        {selfSigned && ", self-signed"}.
        <span className="block text-text-subtle">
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
            Redirects to <span className="q-mono">{`${locationScheme ?? "https"}://${isolated(locationHost)}`}</span>, which was not followed.
          </>
        )}
        {body !== undefined && (
          <span className="block text-text-subtle">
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
      {reasonText(reason)} at <span className="q-mono">{address}</span>.
    </>
  );
}

# Security policy

## Reporting a vulnerability

This repository is private. Report suspected vulnerabilities to the repository owner through a private
GitHub security advisory on this repository. Do not open a public issue.

Please include the affected version or commit, reproduction steps, and the impact you observed.

## Security posture

Quittance makes outbound network connections to customer-specified hosts and can execute approved
remediation actions, so it is security-sensitive by design. The controls that matter most:

- Active checks run only against hostnames under a domain with a valid ownership proof.
- All outbound connections from checks and connectors pass through one guarded dialer that refuses
  private, loopback, link-local and cloud-metadata addresses.
- Checks are observational only; they never exploit or modify a target.
- Every action requires approval by an authorised user and is recorded on a signed, append-only ledger.
- Tenant data is isolated in the application and by PostgreSQL row-level security.
- Secrets are encrypted at rest and never logged or returned by the API.

The threat model, audit reports and known limitations are kept in `docs/security/`.

No claim is made that the software is free of vulnerabilities.

# Quittance

Evidence-first exposure closure.

Quittance takes exposure findings from any source, proves the asset is yours, reproduces the finding from
independent vantage points, drives it to an owner and an approved action, verifies from outside that it is
gone and stays gone, and records every step as signed evidence that can be verified offline by anyone who
holds the organisation's key fingerprint.

> **Status:** under construction. See `PROJECT_STATUS.md` for what works today. Nothing described here
> should be assumed to exist until that file says so.

## Why

Security teams already know about most of the exposures that later hurt them. What fails is the path from
"found" to "provably gone". The reasoning and the evidence behind this product are in
`docs/decisions/0001-product-idea.md`.

## Documents

| Document | What it is |
|---|---|
| `PROJECT_STATUS.md` | Current state, test results, known defects, next steps |
| `docs/requirements/PRODUCT_REQUIREMENTS.md` | What the product must do, with acceptance criteria |
| `ARCHITECTURE.md` | How it is built |
| `IMPLEMENTATION_PLAN.md` | Phases and gates |
| `AGENTS.md` | Rules for everyone working in this repository |
| `docs/research/` | Market and prior-art research behind the product decision |

## Licence

Not yet decided by the owner. This repository is private and all rights are reserved until a licence is
chosen. The intended open-source parts are the evidence specification and the offline verifier.

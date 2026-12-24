export const meta = {
  name: 'phase-runner',
  description: 'Run one Quittance build phase: sequential Opus implementation steps, three independent reviews, a fix pass, and independent verification of the fixes',
  phases: [
    { title: 'Implement', detail: 'sequential implementation steps on Opus', model: 'opus' },
    { title: 'Review', detail: 'independent code review, QA and security review' },
    { title: 'Fix', detail: 'fix every reproducible finding', model: 'opus' },
    { title: 'Verify', detail: 'independent check that each fix holds' },
  ],
}

const P = args
const REPO = 'D:\\exposure-platform'

const IMPL_SCHEMA = {
  type: 'object',
  properties: {
    summary: { type: 'string' },
    files_changed: { type: 'array', items: { type: 'string' } },
    commands_run: {
      type: 'array',
      items: {
        type: 'object',
        properties: { command: { type: 'string' }, passed: { type: 'boolean' }, output_tail: { type: 'string' } },
        required: ['command', 'passed'],
      },
    },
    acceptance: {
      type: 'array',
      items: {
        type: 'object',
        properties: {
          criterion: { type: 'string' },
          status: { type: 'string', enum: ['pass', 'fail', 'not_done'] },
          evidence: { type: 'string' },
        },
        required: ['criterion', 'status', 'evidence'],
      },
    },
    deviations_from_architecture: { type: 'array', items: { type: 'string' } },
    open_issues: { type: 'array', items: { type: 'string' } },
  },
  required: ['summary', 'files_changed', 'commands_run', 'acceptance', 'open_issues'],
}

const REVIEW_SCHEMA = {
  type: 'object',
  properties: {
    verdict: { type: 'string', enum: ['approve', 'changes_required'] },
    findings: {
      type: 'array',
      items: {
        type: 'object',
        properties: {
          severity: { type: 'string', enum: ['P0', 'P1', 'P2', 'P3'] },
          file: { type: 'string' },
          line: { type: 'integer' },
          problem: { type: 'string' },
          reproduction: { type: 'string' },
          suggested_fix: { type: 'string' },
          confidence: { type: 'string', enum: ['reproduced', 'verified_by_reading', 'suspected'] },
        },
        required: ['severity', 'file', 'problem', 'reproduction', 'suggested_fix', 'confidence'],
      },
    },
    tests_added: { type: 'array', items: { type: 'string' } },
    commands_run: {
      type: 'array',
      items: {
        type: 'object',
        properties: { command: { type: 'string' }, passed: { type: 'boolean' }, output_tail: { type: 'string' } },
        required: ['command', 'passed'],
      },
    },
    not_covered: { type: 'array', items: { type: 'string' } },
  },
  required: ['verdict', 'findings', 'not_covered'],
}

const FIX_SCHEMA = {
  type: 'object',
  properties: {
    results: {
      type: 'array',
      items: {
        type: 'object',
        properties: {
          finding_id: { type: 'string' },
          action: { type: 'string', enum: ['fixed', 'not_a_defect', 'could_not_fix'] },
          explanation: { type: 'string' },
          test_that_proves_it: { type: 'string' },
        },
        required: ['finding_id', 'action', 'explanation'],
      },
    },
    commands_run: {
      type: 'array',
      items: {
        type: 'object',
        properties: { command: { type: 'string' }, passed: { type: 'boolean' }, output_tail: { type: 'string' } },
        required: ['command', 'passed'],
      },
    },
    files_changed: { type: 'array', items: { type: 'string' } },
  },
  required: ['results', 'commands_run'],
}

const VERIFY_SCHEMA = {
  type: 'object',
  properties: {
    verdicts: {
      type: 'array',
      items: {
        type: 'object',
        properties: {
          finding_id: { type: 'string' },
          holds: { type: 'boolean' },
          evidence: { type: 'string' },
        },
        required: ['finding_id', 'holds', 'evidence'],
      },
    },
    full_gate_passed: { type: 'boolean' },
    gate_output_tail: { type: 'string' },
    new_problems: { type: 'array', items: { type: 'string' } },
  },
  required: ['verdicts', 'full_gate_passed', 'gate_output_tail'],
}

const RULES = `Repository: ${REPO} (Windows 11, Git Bash). The branch "${P.branch}" is already checked out. Stay on it.
Before anything else read, in full: AGENTS.md, ARCHITECTURE.md, the section for ${P.phase} in IMPLEMENTATION_PLAN.md, and the parts of docs/requirements/PRODUCT_REQUIREMENTS.md it names.
Operating rules (binding):
- Do NOT run git commit, git push, git checkout, git reset, git stash or anything that changes history or branches. Leave all changes uncommitted in the working tree; the orchestrator commits.
- Every shell command that uses Go, pnpm or Playwright must start with ". scripts/env.sh && " because shell state does not persist between commands and the caches must stay on the D: drive.
- This is a 16 GB laptop. Run heavy commands one at a time, never in the background, always with a timeout. Do not start servers and leave them running; stop anything you start. Integration tests use "-p 1".
- Do not invent facts. Before using a library API, version or licence, check it (go doc, go list -m -versions, the module source in the module cache, gh api). Only report a command as passed if you ran it and saw it pass; include the tail of its output.
- No fake functionality, no stubs presented as features, no TODOs in shipped paths, no skipped or weakened tests, no disabled checks.
- Stay within the scope given. Do not add features, dependencies or abstractions the scope does not need. Record every runtime dependency with its exact version and licence in docs/architecture/dependencies.md.
- If the architecture seems wrong or impossible, do the closest correct thing, and report it under deviations_from_architecture instead of silently diverging.`

phase('Implement')
const impl = []
for (const step of P.steps) {
  const prior = impl.length
    ? `\n\nEarlier steps of this phase already ran in this working tree. Their reports:\n${JSON.stringify(impl.map(i => ({ step: i.label, summary: i.result.summary, open_issues: i.result.open_issues })), null, 1)}\nBuild on that work; do not redo it.`
    : ''
  const r = await agent(`You are the ${step.role} for the Quittance project, working on ${P.phase}.\n\n${RULES}\n\nYour task:\n${step.task}${prior}\n\nWhen finished, run the checks relevant to your work and report honestly, criterion by criterion. A criterion you did not demonstrate is "not_done", not "pass".`,
    { label: `implement:${step.label}`, phase: 'Implement', model: 'opus', schema: IMPL_SCHEMA })
  if (!r) { log(`implementation step "${step.label}" returned nothing; stopping the phase`); return { failed_at: step.label, impl } }
  impl.push({ label: step.label, result: r })
}

const implDigest = JSON.stringify(impl.map(i => ({ step: i.label, summary: i.result.summary, files: i.result.files_changed, acceptance: i.result.acceptance, deviations: i.result.deviations_from_architecture, open_issues: i.result.open_issues })), null, 1)

const REVIEW_COMMON = `You are an INDEPENDENT reviewer on the Quittance project for ${P.phase}. You did not write this code and you do not approve by default.\n\n${RULES}\n\nAll of this phase's work is UNCOMMITTED in the working tree. See it with "git status --short" and "git diff main" and by reading new (untracked) files directly. The implementers reported:\n${implDigest}\n\nTreat those reports as claims to check, not facts. Report only real defects, each with a concrete reproduction (a command, a test, or the exact lines and the input that breaks them). Severity: P0 = security hole, data loss or evidence-integrity flaw; P1 = feature broken or acceptance criterion not met; P2 = important defect with a workaround; P3 = minor. Mark confidence honestly: "reproduced" only if you ran something that showed the defect. List under not_covered everything you did not examine.\n\nPhase-specific context: ${P.reviewContext}`

phase('Review')
const reviews = await parallel([
  () => agent(`${REVIEW_COMMON}\n\nYour role: CODE REVIEWER. Read every changed file. Look for logic errors, incorrect error handling, swallowed errors, race conditions, resource leaks, violations of ARCHITECTURE.md (module boundaries, import direction, conventions), duplicated or dead code, unexplained constants, incomplete implementations, and claims in the implementer reports that the code does not support. Do NOT edit files. Do NOT run the full test suite (QA does that; running it concurrently would exhaust memory); you may run "go vet" or a single focused test.`,
    { label: 'review:code', phase: 'Review', model: 'opus', schema: REVIEW_SCHEMA }),
  () => agent(`${REVIEW_COMMON}\n\nYour role: QA AND AUTOMATION ENGINEER. First run the full local gate: ". scripts/env.sh && bash scripts/check.sh" (with a generous timeout) and record the result. Then check each acceptance criterion of the phase yourself, by running the software, not by reading the implementer's claim. Then write ADDITIONAL tests that the implementers missed: failure paths, invalid input, boundary values, concurrency where relevant. You may add or extend test files only (and testdata); do not change product code. A test you add that fails because of a real defect stays in the tree, failing, and is reported as a finding. Run test packages one at a time.`,
    { label: 'review:qa', phase: 'Review', model: 'opus', schema: REVIEW_SCHEMA }),
  () => agent(`${REVIEW_COMMON}\n\nYour role: APPLICATION SECURITY AUDITOR. Review the changes against docs/security/threat-model.md if it exists, the security rules in AGENTS.md, ARCHITECTURE.md sections 4, 6 and 7, and the OWASP Top 10. Examine authentication and authorisation, tenant isolation at the database layer, input validation, injection, secrets in code, logs, errors and configuration, unsafe defaults, dependency choices and their licences, and anything that makes an outbound network connection. You may add a test file that proves a finding; do not change product code. Do NOT run the full test suite; run only focused commands. Never state that the code is secure; state what you examined and what you found.`,
    { label: 'review:security', phase: 'Review', schema: REVIEW_SCHEMA }),
])

const roles = ['code', 'qa', 'security']
const findings = []
reviews.forEach((r, i) => {
  if (!r) { log(`reviewer "${roles[i]}" returned nothing; that review is NOT covered`); return }
  r.findings.forEach((f, j) => findings.push({ id: `${roles[i]}-${j + 1}`, reviewer: roles[i], ...f }))
})
log(`${findings.length} findings: ` + ['P0', 'P1', 'P2', 'P3'].map(s => `${s}=${findings.filter(f => f.severity === s).length}`).join(' '))

let fix = null
let verify = null
if (findings.length) {
  phase('Fix')
  fix = await agent(`You are the engineer fixing review findings on the Quittance project for ${P.phase}.\n\n${RULES}\n\nIndependent reviewers produced the findings below. For EACH finding: reproduce it, find the root cause, fix it in product code (or, if it is genuinely not a defect, say why with evidence), make sure a test covers it, and run that test. QA may have left failing tests in the tree that demonstrate defects; make them pass by fixing the product, never by changing the assertion. Fix P0 and P1 first; then P2; then P3 where the fix is small and safe. After all fixes run the full gate ". scripts/env.sh && bash scripts/check.sh" and report its result truthfully. Report one result per finding id.\n\nFindings:\n${JSON.stringify(findings, null, 1)}`,
    { label: 'fix', phase: 'Fix', model: 'opus', schema: FIX_SCHEMA })

  phase('Verify')
  verify = await agent(`You are an INDEPENDENT verifier on the Quittance project for ${P.phase}. You did not write the code or the fixes.\n\n${RULES}\n\nDo not edit product code. Reviewers reported these findings:\n${JSON.stringify(findings, null, 1)}\n\nThe fixing engineer reported:\n${JSON.stringify(fix, null, 1)}\n\nFor each finding, check for yourself whether the defect is really gone (re-run the reproduction, read the fix, check a test covers it). A finding marked not_a_defect or could_not_fix must be judged on its merits: say whether you agree. Then run the full gate ". scripts/env.sh && bash scripts/check.sh" yourself and report whether it passed with the tail of its output. List any new problem the fixes introduced.`,
    { label: 'verify', phase: 'Verify', schema: VERIFY_SCHEMA })
}

return {
  phase: P.phase,
  implementation: impl.map(i => ({ step: i.label, summary: i.result.summary, acceptance: i.result.acceptance, deviations: i.result.deviations_from_architecture, open_issues: i.result.open_issues })),
  reviews: reviews.map((r, i) => r ? { reviewer: roles[i], verdict: r.verdict, findings: r.findings.length, not_covered: r.not_covered, tests_added: r.tests_added } : { reviewer: roles[i], missing: true }),
  findings,
  fix,
  verify,
}

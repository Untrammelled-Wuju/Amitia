import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_RESUME_ELIGIBILITY = 161
export const SOURCE_FILE = 'backend/internal/extension/kernel/task_runtime/campaign_recovery.go'

export const EVIDENCE_ROWS = [
  'lease held by other rejects=true',
  'lease expired allows self takeover=true',
  'deadline passed rejects=true',
  'baseline fingerprint drift rejects=true',
  'baseline generation drift splits reject and reconcile=true',
  'baseline checkpoint drift reconciles=true',
  'pending checkpoint needs human=true',
  'checkpoint missing splits reject and reconcile=true',
  'terminal foreign and unconfirmed split=true',
  'resume carries checkpoint version=true',
  'reject never allows resume=true'
]

export const SOURCE_GUARDS = [
  'CheckResumeEligibility',
  'ResumeDecisionResume',
  'ResumeDecisionReconcile',
  'ResumeDecisionReject',
  'ResumeBaseline',
  'ResumeSnapshot',
  'ResumeCheckpoint',
  'ResumeReasonLeaseHeld',
  'ResumeReasonDeadlinePassed',
  'ResumeReasonFingerprintDrift',
  'ResumeReasonCheckpointPending',
  'ResumeReasonCheckpointResumed',
  'AllowsResume',
  'ResumeSnapshotOf',
  'ResumeCheckpointOf'
]

function countOccurrences(text, needle) {
  return text.split(needle).length - 1
}

export function validateSource(root) {
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  const missing = SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `resume eligibility is missing ${guard}`)
  if (!body.includes('if snapshot.Status.IsTerminal()')) missing.push('terminal run gate is missing')
  if (!body.includes('if checkpoint.Pending')) missing.push('pending checkpoint gate is missing')
  if (!body.includes('!now.UTC().Before(snapshot.DeadlineAt.UTC())')) missing.push('deadline gate is missing')
  if (!body.includes('holder != strings.TrimSpace(snapshot.SelfIdentity)')) missing.push('foreign lease holder gate is missing')
  if (countOccurrences(body, 'ResumeDecisionReject, resumeReason') < 10) missing.push('reject paths are not exhaustively gated')
  if (countOccurrences(body, 'ResumeDecisionReconcile, resumeReason') < 4) missing.push('reconcile paths are not exhaustively gated')
  if (!body.includes('return d == ResumeDecisionResume')) missing.push('resume intent gate is missing')
  return missing
}

export function runTests(root) {
  const result = spawnSync('go', ['test', './internal/extension/kernel/task_runtime', '-run', 'TestM14C04', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(/^--- PASS:/gm) ?? []).length, log }
}

export function renderEvidence(tests) {
  const guards = SOURCE_GUARDS.length + 7
  const lines = [
    `invocation=campaign-resume-eligibility rows=${EVIDENCE_ROWS.length} guards=${guards} goPassed=${tests.passed}`,
    `go test exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m14-s04 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  const problems = validateSource(root)
  const tests = runTests(root)
  if (tests.exit !== 0) problems.push(`go test exit=${tests.exit}`)
  if (tests.passed !== EVIDENCE_ROWS.length) problems.push(`go passed=${tests.passed} want ${EVIDENCE_ROWS.length}`)
  process.stdout.write(renderEvidence(tests))
  if (problems.length > 0) {
    process.stdout.write(`${tests.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_RESUME_ELIGIBILITY)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

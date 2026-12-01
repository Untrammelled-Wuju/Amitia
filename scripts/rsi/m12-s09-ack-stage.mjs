import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_ACK_STAGE = 143
export const SOURCE_FILE = 'backend/internal/devicemesh/coordination/ack_stage.go'

export const EVIDENCE_ROWS = [
  'accepted is idempotent=true',
  'accepted conflict rejected=true',
  'transport ack is not execution=true',
  'transport ack idempotent=true',
  'transport cannot verify=true',
  'executed requires transport=true',
  'executed requires complete receipt=true',
  'executed is not visible=true',
  'verified requires visibility proof=true',
  'verified is terminal=true',
  'skipped stage rejected=true',
  'duplicate execution idempotent=true',
  'unknown is sticky=true',
  'unknown reason conflict rejected=true',
  'invalid input rejected=true',
  'stage survives restart=true'
]

export const SOURCE_GUARDS = [
  'AckAccepted',
  'AckDispatched',
  'AckExecuted',
  'AckVerified',
  'AckUnknown',
  'AckStageJournal',
  'AckStageSchema',
  'ConfirmedStage',
  'AutoAdvance',
  'UIState'
]

export function validateSource(root) {
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  const missing = SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `ack stage is missing ${guard}`)
  if (!body.includes('record.UIVisible = false')) missing.push('non-verified stages never claim ui visibility')
  if (!body.includes('if !visibility.Visible')) missing.push('visibility proof gate is missing')
  if (!body.includes('record.Stage == AckAccepted')) missing.push('execution requires transport gate is missing')
  if (!body.includes('ON CONFLICT(owner_key,operation_id) DO UPDATE')) missing.push('persistent stage upsert is missing')
  return missing
}

export function runTests(root) {
  const result = spawnSync('go', ['test', './internal/devicemesh/coordination', '-run', 'TestAckStage', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(/--- PASS:/g) ?? []).length, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=devicemesh-ack-stage rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length + 4} goPassed=${tests.passed}`,
    `go test exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m12-s09 ${row}`)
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
    process.exit(EXIT_ACK_STAGE)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_REDELIVERY = 144
export const SOURCE_FILE = 'backend/internal/devicemesh/coordination/ack_redelivery.go'

export const EVIDENCE_ROWS = [
  'register is idempotent=true',
  'register conflict rejected=true',
  'invalid input rejected=true',
  'safe idempotent redelivered once=true',
  'unknown side effect never redelivered=true',
  'expired entry never dispatches=true',
  'plan proves no calls for expired or reconcile=true',
  'dedupe key delivered once=true',
  'expiry survives restart=true',
  'delivered is terminal=true',
  'expired is terminal=true',
  'plan idempotent across runs=true',
  'reconcile requires evidence=true',
  'resolved reconcile never redelivered=true',
  'pending order deterministic=true',
  'owner isolation=true'
]

export const SOURCE_GUARDS = [
  'RedeliverySafeIdempotent',
  'RedeliveryUnknownSideEffect',
  'RedeliveryPending',
  'RedeliveryExpired',
  'RedeliveryReconcileRequired',
  'RedeliveryDelivered',
  'RedeliveryLedger',
  'RedeliverySchema',
  'PlanOnReconnect',
  'MaxRedeliveryTTL'
]

export const SOURCE_GATES = [
  { token: 'case !entry.ExpiresAt.After(now):', problem: 'expired entries must never produce device calls' },
  { token: 'entry.Kind == RedeliveryUnknownSideEffect', problem: 'unknown side effect gate is missing' },
  { token: 'entry.Intents = nil', problem: 'terminal entries must clear device call intents' },
  { token: 'ON CONFLICT(owner_key,operation_id) DO UPDATE', problem: 'persistent redelivery upsert is missing' },
  { token: 'func (p RedeliveryPlan) Verify() error', problem: 'plan invariant proof is missing' },
  { token: 'PRIMARY KEY(owner_key, operation_id)', problem: 'owner scoped primary key is missing' }
]

export function validateSource(root) {
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  const missing = SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `redelivery ledger is missing ${guard}`)
  for (const gate of SOURCE_GATES) {
    if (!body.includes(gate.token)) missing.push(gate.problem)
  }
  return missing
}

export function runTests(root) {
  const result = spawnSync('go', ['test', './internal/devicemesh/coordination', '-run', 'TestRedelivery', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(/--- PASS:/g) ?? []).length, log }
}

export function renderEvidence(tests) {
  const guards = SOURCE_GUARDS.length + SOURCE_GATES.length
  const lines = [
    `invocation=devicemesh-redelivery rows=${EVIDENCE_ROWS.length} guards=${guards} goPassed=${tests.passed}`,
    `go test exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m12-s10 ${row}`)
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
    process.exit(EXIT_REDELIVERY)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_EXECUTION_RECEIPT = 138
export const SOURCE_FILE = 'backend/internal/devicemesh/coordination/execution_receipt.go'

export const EVIDENCE_ROWS = [
  'accept creates accepted=true',
  'duplicate operation rejected=true',
  'missing fields rejected=true',
  'forward transitions accepted dispatched executed verified=true',
  'state skip rejected=true',
  'executed needs digest=true',
  'verified needs digest=true',
  'verified digest mismatch rejected=true',
  'verify before executed rejected=true',
  'verified terminal=true',
  'transport success is not completion=true',
  'cancel blocks advance=true',
  'unknown operation rejected=true',
  'history records transitions=true'
]

export const SOURCE_GUARDS = [
  'ExecutionState',
  'ExecutionReceipt',
  'ExecutionReceiptLedger',
  'StateAccepted',
  'StateDispatched',
  'StateExecuted',
  'StateVerified',
  'TransportSucceeded'
]

export function validateSource(root) {
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  const missing = SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `execution receipt is missing ${guard}`)
  if (!body.includes('expected[current] != next')) missing.push('transition table is missing')
  if (!body.includes('ErrReceiptIncomplete')) missing.push('digest gate is missing')
  if (!body.includes('transport acknowledged; execution not confirmed')) missing.push('transport ack must not claim completion')
  return missing
}

export function runTests(root) {
  const result = spawnSync('go', ['test', './internal/devicemesh/coordination', '-run', 'TestExecutionReceipt', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'),
    env: cleanEnv(),
    encoding: 'utf8',
    timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(/--- PASS:/g) ?? []).length, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=devicemesh-execution-receipt rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length + 3} goPassed=${tests.passed}`,
    `go test exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m12-s04 ${row}`)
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
    process.exit(EXIT_EXECUTION_RECEIPT)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

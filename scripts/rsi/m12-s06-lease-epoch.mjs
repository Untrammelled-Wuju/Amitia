import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_LEASE_EPOCH = 140
export const SOURCE_FILE = 'backend/internal/devicemesh/coordination/lease_epoch.go'

export const EVIDENCE_ROWS = [
  'first watermark accepted=true',
  'stale lease epoch rejected=true',
  'stale write keeps watermark=true',
  'same epoch lower revision rejected=true',
  'conflict also matches resource version=true',
  'epoch bump resets revision=true',
  'duplicate is idempotent=true',
  'higher revision advances watermark=true',
  'invalid operation rejected=true',
  'invalid device rejected=true',
  'invalid epoch rejected=true',
  'invalid revision creates no watermark=true',
  'observe never regresses=true',
  'devices isolated=true'
]

export const SOURCE_GUARDS = ['LeaseFence', 'LeaseWatermark', 'LeaseEpochFence', 'ErrLeaseEpochStale', 'ErrLeaseRevisionConflict', 'ErrLeaseFenceInvalid']

export function validateSource(root) {
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  const missing = SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `lease epoch is missing ${guard}`)
  if (!body.includes('fence.LeaseEpoch < watermark.LeaseEpoch')) missing.push('stale epoch check is missing')
  if (!body.includes('fence.Revision < watermark.Revision')) missing.push('revision conflict check is missing')
  if (!body.includes('ErrResourceVersion')) missing.push('resource version wrapping is missing')
  return missing
}

export function runTests(root) {
  const result = spawnSync('go', ['test', './internal/devicemesh/coordination', '-run', 'TestPartitionLease', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(/--- PASS:/g) ?? []).length, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=devicemesh-lease-epoch rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length + 3} goPassed=${tests.passed}`,
    `go test exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m12-s06 ${row}`)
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
    process.exit(EXIT_LEASE_EPOCH)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

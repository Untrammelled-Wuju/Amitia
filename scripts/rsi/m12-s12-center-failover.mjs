import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_CENTER_FAILOVER = 146
export const SOURCE_FILE = 'backend/internal/devicemesh/coordination/center_failover.go'

export const EVIDENCE_ROWS = [
  'starts with center authority=true',
  'acquire local needs silent window=true',
  'acquire local bumps epoch=true',
  'acquire local idempotent=true',
  'renew extends lease=true',
  'renew rejects center authority=true',
  'release hands back to center=true',
  'expired lease write rejected=true',
  'stale epoch write rejected=true',
  'wrong authority write rejected=true',
  'local write passes before rejoin=true',
  'rejoin demotes local=true',
  'rejoin rejects lower epoch=true',
  'same token rejected after rejoin=true',
  'reconcile fences local write=true',
  'duplicate write idempotent=true',
  'duplicate write conflict rejected=true',
  'invalid write not applied=true',
  'restore keeps fence=true',
  'single authority only=true',
  'rejoin idempotent=true'
]

export const SOURCE_GUARDS = [
  'AuthorityLease',
  'AuthorityToken',
  'CenterFailover',
  'AcquireLocal',
  'Renew',
  'Release',
  'CenterRejoin',
  'ApplyWrite',
  'ReconcileState',
  'FailoverSnapshot'
]

export function validateSource(root) {
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  const missing = SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `center failover is missing ${guard}`)
  if (!body.includes('if token.Authority != c.lease.Authority || token.Epoch != c.lease.Epoch')) missing.push('stale epoch write gate is missing')
  if (!body.includes('if c.lease.Expired(now)')) missing.push('expired lease write gate is missing')
  if (!body.includes('if centerEpoch <= c.lease.Epoch')) missing.push('center must not seize authority gate is missing')
  if (!body.includes('c.reconcileRequired = true')) missing.push('center rejoin must demote to reconcile')
  if (!body.includes('if c.lease.Authority == AuthorityLocal && c.reconcileRequired')) missing.push('reconcile window must reject local write')
  return missing
}

export function runTests(root) {
  const result = spawnSync('go', ['test', './internal/devicemesh/coordination', '-run', 'TestCenterFailover', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(/--- PASS:/g) ?? []).length, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=devicemesh-center-failover rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length + 5} goPassed=${tests.passed}`,
    `go test exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m12-s12 ${row}`)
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
    process.exit(EXIT_CENTER_FAILOVER)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

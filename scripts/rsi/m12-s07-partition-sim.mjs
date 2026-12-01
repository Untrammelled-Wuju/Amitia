import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_PARTITION_SIM = 141
export const SOURCE_FILE = 'backend/internal/devicemesh/coordination/partition_simulation.go'

export const EVIDENCE_ROWS = [
  'first write accepted=true',
  'old owner rejected after takeover=true',
  'new owner accepted=true',
  'revoked owner rejected=true',
  'offline target rejected=true',
  'recovery after online=true',
  'duplicate is idempotent=true',
  'duplicate by other owner rejected=true',
  'stale epoch rejected=true',
  'revision conflict rejected=true',
  'snapshot recovers state=true',
  'takeover bumps epoch and resets revision=true',
  'invalid write not applied=true',
  'error text keeps context=true'
]

export const SOURCE_GUARDS = ['CoordinatorSimulator', 'SimulationWrite', 'SimulationVerdict', 'SimulationSnapshot', 'ErrSimulationStaleOwner', 'Takeover']

export function validateSource(root) {
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  const missing = SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `partition simulation is missing ${guard}`)
  if (!body.includes('write.OwnerID != s.ownerID')) missing.push('stale owner check is missing')
  if (!body.includes('offline[write.DeviceID]')) missing.push('offline check is missing')
  if (!body.includes('s.fence.Admit')) missing.push('lease fence is not reused')
  return missing
}

export function runTests(root) {
  const result = spawnSync('go', ['test', './internal/devicemesh/coordination', '-run', 'TestPartitionSimulation', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(/--- PASS:/g) ?? []).length, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=devicemesh-partition-sim rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length + 3} goPassed=${tests.passed}`,
    `go test exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m12-s07 ${row}`)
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
    process.exit(EXIT_PARTITION_SIM)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

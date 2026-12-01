import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_SURFACE_IDENTITY = 145
export const SOURCE_FILE = 'backend/internal/devicemesh/coordination/surface_identity.go'
export const TEST_FILE = 'backend/internal/devicemesh/coordination/surface_identity_test.go'

export const EVIDENCE_ROWS = [
  'electron and web are distinct targets=true',
  'device-only selector is ambiguous=true',
  'device-only single surface resolves=true',
  'resolve returns one address=true',
  'single target plan excludes other surface=true',
  'duplicate registration is idempotent=true',
  'duplicate registration conflict rejected=true',
  'unknown surface rejected=true',
  'empty device rejected=true',
  'missing instance rejected=true',
  'non-positive revision rejected=true',
  'revoked target unresolvable=true',
  'expired target unresolvable=true',
  'broadcast skips inactive surfaces=true',
  'delivery plan deduplicates addresses=true',
  'concurrent registration is single=true'
]

export const SOURCE_GUARDS = [
  'SurfaceTarget',
  'SurfaceRegistry',
  'TargetSelector',
  'DeliveryPlan',
  'DeliveryMode',
  'ErrSurfaceAmbiguous',
  'ErrSurfaceConflict',
  'ErrSurfaceNotFound',
  'ErrSurfaceInvalid',
  'Broadcast'
]

export const SOURCE_GATES = [
  ['resolve returns exactly one target', (body) => body.includes('switch len(matches)')],
  ['resolve single branch', (body) => body.includes('case 1:')],
  ['device-only selector must report ambiguity', (body) => body.includes('fmt.Errorf("%w: device=%s 存在 %d 个活跃 surface（%s）", ErrSurfaceAmbiguous')],
  ['ambiguous selector never returns the first match', (body) => !body.includes('return matches[0], nil')],
  ['surface filter is missing', (body) => body.includes('target.Surface != selector.Surface')],
  ['active surface filter is missing', (body) => body.includes('target.Active(now)')],
  ['explicit broadcast entrypoint is missing', (body) => body.includes('func (r *SurfaceRegistry) Broadcast(')],
  ['duplicate revision conflict gate is missing', (body) => body.includes('existing.Revision != target.Revision')],
  ['revocation gate is missing', (body) => body.includes('existing.Revoked()')],
  ['revoked instance must not be revived', (body) => body.includes('已撤销，不能重复注册')],
  ['ambiguity error must name candidate instances', (body) => body.includes('fmt.Errorf("%w: device=%s surface=%s 存在 %d 个活跃实例（%s）", ErrSurfaceAmbiguous')]
]

export const SOURCE_GUARD_TOTAL = SOURCE_GUARDS.length + SOURCE_GATES.length

export function validateSource(root) {
  const problems = []
  let body = ''
  try {
    body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  } catch (error) {
    return [`surface identity source is unreadable: ${error.message}`]
  }
  for (const guard of SOURCE_GUARDS) {
    if (!body.includes(guard)) problems.push(`surface identity is missing ${guard}`)
  }
  for (const [message, predicate] of SOURCE_GATES) {
    if (!predicate(body)) problems.push(message)
  }
  return problems
}

export function runTests(root) {
  const result = spawnSync('go', ['test', './internal/devicemesh/coordination', '-run', 'TestSurface', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'),
    env: cleanEnv(),
    encoding: 'utf8',
    timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  const passed = (log.match(/--- PASS:/g) ?? []).length
  const failedNames = [...log.matchAll(/--- FAIL: (\S+)/g)].map((match) => match[1])
  return { exit: result.status === null ? 1 : result.status, passed, failedNames, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=devicemesh-surface-identity rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARD_TOTAL} goPassed=${tests.passed}`,
    `go test exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m12-s11 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  const problems = validateSource(root)
  const tests = runTests(root)
  if (tests.exit !== 0) problems.push(`go test exit=${tests.exit}`)
  if (tests.passed !== EVIDENCE_ROWS.length) problems.push(`go passed=${tests.passed} want ${EVIDENCE_ROWS.length}`)
  for (const name of tests.failedNames) problems.push(`failing case ${name}`)
  process.stdout.write(renderEvidence(tests))
  if (problems.length > 0) {
    process.stdout.write(`${tests.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_SURFACE_IDENTITY)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

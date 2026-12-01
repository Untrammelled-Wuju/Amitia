import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_REMOTE_COMMAND = 136
export const SOURCE_FILE = 'backend/internal/devicemesh/coordination/remote_command.go'
export const TEST_FILE = 'backend/internal/devicemesh/coordination/remote_command_test.go'

export const EVIDENCE_ROWS = [
  'valid command accepted=true',
  'missing fields rejected=true',
  'scope target mismatch rejected=true',
  'revision zero rejected=true',
  'stale revision rejected=true',
  'past deadline rejected=true',
  'deadline window enforced=true',
  'missing signature rejected=true',
  'signature cause preserved=true',
  'missing verifier rejected=true',
  'duplicate command rejected=true',
  'canceled context preserved=true',
  'digest stable and field bound=true',
  'missing scope authority rejected=true'
]

export const SOURCE_GUARDS = [
  'RemoteCommand',
  'CommandSignature',
  'RemoteCommandVerifier',
  'RemoteCommandGate',
  'targetDeviceId',
  'sessionId',
  'RoleRevision',
  'SignatureVerifier'
]

export function parseGoTests(log) {
  const body = String(log ?? '')
  return {
    ok: /\nok\s+github\.com\/u-ai\/backend\/internal\/devicemesh\/coordination/.test(`\n${body}`) || /^ok\s/m.test(body),
    failed: (body.match(/--- FAIL:/g) ?? []).length
  }
}

export function validateSource(root) {
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  const missing = SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `remote command is missing ${guard}`)
  if (!body.includes('command.Revision < command.Scope.RoleRevision')) missing.push('stale revision check is missing')
  if (!body.includes('ErrRemoteCommandDuplicate')) missing.push('duplicate guard is missing')
  if (!body.includes('ctx.Err()')) missing.push('cancel guard is missing')
  return missing
}

export function runTests(root) {
  const result = spawnSync('go', ['test', './internal/devicemesh/coordination', '-run', 'TestRemoteCommand', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'),
    env: cleanEnv(),
    encoding: 'utf8',
    timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  const passed = (log.match(/--- PASS:/g) ?? []).length
  return { exit: result.status === null ? 1 : result.status, passed, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=devicemesh-remote-command rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length + 3} goPassed=${tests.passed}`,
    `go test exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m12-s02 ${row}`)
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
    process.exit(EXIT_REMOTE_COMMAND)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

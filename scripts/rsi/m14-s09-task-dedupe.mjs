import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_TASK_DEDUPE = 166
export const SOURCE_FILE = 'backend/internal/extension/kernel/task_runtime/campaign_stage_dedupe.go'
export const TEST_FILE = 'backend/internal/extension/kernel/task_runtime/m14_c_group_test.go'

export const EVIDENCE_ROWS = [
  'same stage triple reuses one run=true',
  'same id with new operation conflicts=true',
  'same id with new fingerprint conflicts=true',
  'concurrent submissions create once=true',
  'replay returns existing status without queueing=true'
]

export const SOURCE_GUARDS = [
  'DecideStageTaskSubmission',
  'StageSubmissionCreate',
  'StageSubmissionReuse',
  'StageSubmissionConflict',
  'StageSubmissionReasonAbsent',
  'StageSubmissionReasonIdentical',
  'StageSubmissionReasonOperationChanged',
  'StageSubmissionReasonFingerprintChanged',
  'StageSubmissionResult',
  'Conflicts'
]

export function validateSource(root) {
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  const tests = readFileSync(resolve(root, TEST_FILE), 'utf8')
  const missing = SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `stage dedupe is missing ${guard}`)
  if (!body.includes('if existing.OperationID != expected.OperationID')) missing.push('operation id conflict gate is missing')
  if (!body.includes('if existing.DefinitionFingerprint != expected.DefinitionFingerprint')) missing.push('fingerprint conflict gate is missing')
  if (!body.includes('if existing.TaskRunID != expected.TaskRunID')) missing.push('identity conflict gate is missing')
  if (!body.includes('Queued:    existing.Status == RunStatusQueued')) missing.push('replay queue flag is missing')
  if (!tests.includes('const workers = 32')) missing.push('32 way concurrent submission case is missing')
  if (!tests.includes('creates != 1 || enqueues != 1 || runs != 1')) missing.push('single create assertion is missing')
  return missing
}

export function runTests(root) {
  const result = spawnSync('go', ['test', './internal/extension/kernel/task_runtime', '-run', 'TestM14C09', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(/^--- PASS:/gm) ?? []).length, log }
}

export function renderEvidence(tests) {
  const guards = SOURCE_GUARDS.length + 6
  const lines = [
    `invocation=campaign-stage-dedupe rows=${EVIDENCE_ROWS.length} guards=${guards} goPassed=${tests.passed}`,
    `go test exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m14-s09 ${row}`)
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
    process.exit(EXIT_TASK_DEDUPE)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

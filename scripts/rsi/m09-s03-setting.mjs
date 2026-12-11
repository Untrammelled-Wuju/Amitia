import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const PACKAGE_PATH = './internal/system'
export const RUN_PATTERN = 'TestSettingPlan'
export const BUILD_TAG = 'rsi_settingsplan'
export const EXIT_SETTING = 102
export const EXPECTED_PASSED = 13
export const GO_TEST_FLAGS = ['-tags', BUILD_TAG, '-race', '-count=1', '-timeout', '600s', '-run', RUN_PATTERN, '-v']
export const PLAN_FILE = 'setting_plan.go'
export const PLAN_TEST_FILE = 'setting_plan_test.go'

export const EVIDENCE_ROWS = [
  'write readback=false revision=5',
  'stale expected=1 actual=3 sets=0',
  'noop changed=false sets=0',
  'readback_mismatch rejected=true',
  'revision_mismatch rejected=true',
  'invalid rejected=4',
  'canceled gets=0 sets=0',
  'read_error preserved=true',
  'write_error preserved=true',
  'create revision=1 duplicate_noop=true',
  'conflict_numbers expected=2 actual=7',
  'verified target=false'
]

export const CASES = [
  'TestSettingPlanWritesAndVerifies',
  'TestSettingPlanRejectsStaleRevision',
  'TestSettingPlanNoOpWhenAlreadyAtTarget',
  'TestSettingPlanDetectsReadbackMismatch',
  'TestSettingPlanDetectsRevisionMismatch',
  'TestSettingPlanRejectsInvalidInput',
  'TestSettingPlanCanceledDoesNothing',
  'TestSettingPlanPreservesReadError',
  'TestSettingPlanPreservesWriteError',
  'TestSettingPlanCreatesMissingKey',
  'TestSettingPlanConflictCarriesNumbers',
  'TestSettingPlanVerifyValueIsTarget',
  'TestSettingPlanReportsUncertainWriteAndReadback'
]

export const SOURCE_GUARDS = [
  'if plan.ExpectedRevision != currentRevision',
  '&RevisionConflictError{Key: plan.Key',
  'if currentValue == plan.TargetValue',
  'if readback != plan.TargetValue',
  'if readbackRevision != newRevision',
  'if err := ctx.Err(); err != nil',
  'store.SetWithCAS(plan.Key, plan.TargetValue, currentRevision)',
  'if plan.ExpectedRevision < 0'
]

export function parseRows(log) {
  const body = typeof log === 'string' ? log : ''
  const rows = []
  for (const line of body.split('\n')) {
    const index = line.indexOf('m09-s03 ')
    if (index < 0) continue
    rows.push(line.slice(index + 'm09-s03 '.length).trim())
  }
  return rows
}

export function parseGoTestOutput(log) {
  const body = typeof log === 'string' ? log : ''
  return {
    passed: (body.match(/--- PASS: /g) ?? []).length,
    failed: (body.match(/--- FAIL: /g) ?? []).length
  }
}

export function parseGoListFiles(output) {
  const body = String(output ?? '').trim()
  if (!body.startsWith('[') || !body.endsWith(']')) return []
  const inner = body.slice(1, -1).trim()
  if (inner === '') return []
  return inner.split(/\s+/).sort()
}

export function validateIsolation(evidence) {
  const problems = []
  const defaultFiles = Array.isArray(evidence?.defaultFiles) ? evidence.defaultFiles : []
  const taggedFiles = Array.isArray(evidence?.taggedFiles) ? evidence.taggedFiles : []
  const defaultTests = Array.isArray(evidence?.defaultTests) ? evidence.defaultTests : []
  const taggedTests = Array.isArray(evidence?.taggedTests) ? evidence.taggedTests : []
  if (!defaultFiles.includes(PLAN_FILE)) problems.push(`default build missing ${PLAN_FILE}`)
  if (!taggedFiles.includes(PLAN_FILE)) problems.push(`tagged build missing ${PLAN_FILE}`)
  if (!defaultTests.includes(PLAN_TEST_FILE)) problems.push(`default tests missing ${PLAN_TEST_FILE}`)
  if (!taggedTests.includes(PLAN_TEST_FILE)) problems.push(`tagged tests missing ${PLAN_TEST_FILE}`)
  if (taggedFiles.length !== defaultFiles.length) problems.push(`tagged files=${taggedFiles.length} want default=${defaultFiles.length}`)
  return problems
}

export function validateSource(root) {
  const path = resolve(root, 'backend', 'internal', 'system', PLAN_FILE)
  const body = readFileSync(path, 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `setting plan is missing ${guard}`)
}

export function validateSettingDefaults(root) {
  const path = resolve(root, 'backend', 'internal', 'system', PLAN_FILE)
  const body = readFileSync(path, 'utf8')
  const problems = []
  if (!body.includes('ErrSettingRevisionConflict')) problems.push('setting plan must expose a typed revision conflict')
  if (!body.includes('ErrSettingVerifyFailed')) problems.push('setting plan must verify the readback')
  if (!body.includes('SettingCASStore')) problems.push('setting plan must depend on the CAS store interface')
  if (body.includes('os/exec')) problems.push('setting plan must not spawn processes')
  return problems
}

export function validateCaseNames(text) {
  const body = String(text ?? '')
  return CASES.filter((name) => !body.includes(`func ${name}(t *testing.T) {`)).map((name) => `setting test is missing ${name}`)
}

export function validateEvidence(evidence) {
  const problems = []
  const rows = Array.isArray(evidence?.rows) ? evidence.rows : []
  if (rows.length !== EVIDENCE_ROWS.length) problems.push(`evidence rows=${rows.length} want ${EVIDENCE_ROWS.length}`)
  for (const expected of EVIDENCE_ROWS) {
    const count = rows.filter((row) => row === expected).length
    if (count !== 1) problems.push(`evidence row must print exactly once (${count}): ${expected}`)
  }
  if (evidence?.passed !== EXPECTED_PASSED) problems.push(`passed=${evidence?.passed} want ${EXPECTED_PASSED}`)
  if (evidence?.failed !== 0) problems.push(`failed=${evidence?.failed} want 0`)
  if (evidence?.exitCode !== 0) problems.push(`go test exit=${evidence?.exitCode} want 0`)
  if (evidence?.race !== true) problems.push('go test must run with -race')
  return problems
}

export function renderEvidence(evidence) {
  const guards = CASES.length + SOURCE_GUARDS.length + 2
  const lines = [
    `invocation=setting package=${PACKAGE_PATH} run=${RUN_PATTERN} rows=${EVIDENCE_ROWS.length} guards=${guards} tags="${BUILD_TAG}"`,
    `isolation: default_files=${evidence?.defaultFiles?.length ?? 0} tagged_files=${evidence?.taggedFiles?.length ?? 0} default_tests=${evidence?.defaultTests?.length ?? 0} tagged_tests=${evidence?.taggedTests?.length ?? 0}`
  ]
  for (const row of evidence?.rows ?? []) lines.push(`m09-s03 ${row}`)
  lines.push(`passed=${evidence?.passed ?? 0} failed=${evidence?.failed ?? 0} exit=${evidence?.exitCode ?? 1} race=${evidence?.race === true}`)
  return lines.join('\n') + '\n'
}

function goList(root, extraArgs) {
  const result = spawnSync('go', ['list', '-f', '{{.GoFiles}}|{{.TestGoFiles}}|{{.XTestGoFiles}}', ...extraArgs, PACKAGE_PATH], {
    cwd: resolve(root, 'backend'),
    env: cleanEnv(),
    encoding: 'utf8',
    timeout: 120000
  })
  const line = `${result.stdout ?? ''}`.trim()
  const [files = '', tests = '', external = ''] = line.split('|')
  return {
    files: parseGoListFiles(files),
    tests: [...parseGoListFiles(tests), ...parseGoListFiles(external)].sort()
  }
}

export function runSettingEvidence(root) {
  const defaultList = goList(root, [])
  const taggedList = goList(root, ['-tags', BUILD_TAG])
  const testSource = readFileSync(resolve(root, 'backend', 'internal', 'system', PLAN_TEST_FILE), 'utf8')
  const result = spawnSync('go', ['test', ...GO_TEST_FLAGS, PACKAGE_PATH], {
    cwd: resolve(root, 'backend'),
    env: cleanEnv(),
    encoding: 'utf8',
    timeout: 1200000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  const counts = parseGoTestOutput(log)
  return {
    testSource,
    rows: parseRows(log),
    passed: counts.passed,
    failed: counts.failed,
    exitCode: result.status === null ? 1 : result.status,
    race: GO_TEST_FLAGS.includes('-race'),
    defaultFiles: defaultList.files,
    taggedFiles: taggedList.files,
    defaultTests: defaultList.tests,
    taggedTests: taggedList.tests,
    log
  }
}

export function main(root = repoRoot) {
  const evidence = runSettingEvidence(root)
  const problems = [
    ...validateIsolation(evidence),
    ...validateEvidence(evidence),
    ...validateSource(root),
    ...validateSettingDefaults(root),
    ...validateCaseNames(evidence.testSource)
  ]
  process.stdout.write(renderEvidence(evidence))
  for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
  if (problems.length > 0) {
    process.exit(EXIT_SETTING)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

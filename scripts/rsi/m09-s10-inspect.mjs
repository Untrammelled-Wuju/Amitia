import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const PACKAGE_PATH = './internal/system'
export const RUN_PATTERN = 'TestRevisionedSetting'
export const BUILD_TAG = 'rsi_inspectcas'
export const EXIT_INSPECT = 109
export const EXPECTED_PASSED = 15
export const GO_TEST_FLAGS = ['-tags', BUILD_TAG, '-race', '-count=1', '-timeout', '600s', '-run', RUN_PATTERN, '-v']
export const INSPECT_FILE = 'inspect_cas.go'
export const INSPECT_TEST_FILE = 'inspect_cas_test.go'

export const EVIDENCE_ROWS = [
  'inspect exists=true revision=4',
  'inspect missing exists=false revision=0',
  'missing_expected rejected=true sets=0',
  'stale expected=1 actual=3 sets=0',
  'missing_with_revision conflict=true',
  'create revision=1',
  'update revision=2 value=false',
  'noop sets=0 revision=2',
  'concurrent successes=1 conflicts=1',
  'readback_mismatch rejected=true',
  'empty_key rejected=true',
  'store_error preserved=true',
  'snapshot_conflict rejected=true',
  'canceled sets=0',
  'inspect_empty_key rejected=true'
]

export const CASES = [
  'TestRevisionedSettingInspectReturnsValue',
  'TestRevisionedSettingInspectMissingKey',
  'TestRevisionedSettingUpdateRequiresRevision',
  'TestRevisionedSettingUpdateStaleConflicts',
  'TestRevisionedSettingUpdateMissingConflicts',
  'TestRevisionedSettingUpdateCreates',
  'TestRevisionedSettingUpdateBumpsRevision',
  'TestRevisionedSettingUpdateNoOp',
  'TestRevisionedSettingUpdateConcurrent',
  'TestRevisionedSettingUpdateReadbackMismatch',
  'TestRevisionedSettingUpdateEmptyKey',
  'TestRevisionedSettingUpdateStoreError',
  'TestRevisionedSettingUpdateSnapshotConflict',
  'TestRevisionedSettingUpdateCanceled',
  'TestRevisionedSettingInspectEmptyKey'
]

export const SOURCE_GUARDS = [
  'if expectedRevision == nil',
  '&SettingRevisionConflict{Key: key',
  'if snapshot.Exists && snapshot.Value == value',
  'store.SetWithCAS(key, value, snapshot.Revision)',
  'if readbackValue != value || readbackRevision != newRevision',
  'if snapshot.Revision != *expectedRevision',
  'if store == nil || strings.TrimSpace(key) == ""',
  'ErrRevisionRequired'
]

export function parseRows(log) {
  const body = typeof log === 'string' ? log : ''
  const rows = []
  for (const line of body.split('\n')) {
    const index = line.indexOf('m09-s10 ')
    if (index < 0) continue
    rows.push(line.slice(index + 'm09-s10 '.length).trim())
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
  if (defaultFiles.includes(INSPECT_FILE)) problems.push(`default build leaked ${INSPECT_FILE}`)
  if (!taggedFiles.includes(INSPECT_FILE)) problems.push(`tagged build missing ${INSPECT_FILE}`)
  if (defaultTests.includes(INSPECT_TEST_FILE)) problems.push(`default tests leaked ${INSPECT_TEST_FILE}`)
  if (!taggedTests.includes(INSPECT_TEST_FILE)) problems.push(`tagged tests missing ${INSPECT_TEST_FILE}`)
  if (taggedFiles.length !== defaultFiles.length + 1) problems.push(`tagged files=${taggedFiles.length} want default+1=${defaultFiles.length + 1}`)
  return problems
}

export function validateSource(root) {
  const path = resolve(root, 'backend', 'internal', 'system', INSPECT_FILE)
  const body = readFileSync(path, 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `inspect CAS is missing ${guard}`)
}

export function validateInspectDefaults(root) {
  const path = resolve(root, 'backend', 'internal', 'system', INSPECT_FILE)
  const body = readFileSync(path, 'utf8')
  const problems = []
  if (!body.includes('ErrRevisionRequired')) problems.push('inspect CAS must require an expected revision')
  if (!body.includes('SettingRevisionConflict')) problems.push('inspect CAS must expose a typed conflict')
  if (!body.includes('ErrSettingVerify')) problems.push('inspect CAS must verify the readback')
  if (body.includes('os/exec')) problems.push('inspect CAS must not spawn processes')
  return problems
}

export function validateCaseNames(text) {
  const body = String(text ?? '')
  return CASES.filter((name) => !body.includes(`func ${name}(t *testing.T) {`)).map((name) => `inspect test is missing ${name}`)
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
    `invocation=inspect package=${PACKAGE_PATH} run=${RUN_PATTERN} rows=${EVIDENCE_ROWS.length} guards=${guards} tags="${BUILD_TAG}"`,
    `isolation: default_files=${evidence?.defaultFiles?.length ?? 0} tagged_files=${evidence?.taggedFiles?.length ?? 0} default_tests=${evidence?.defaultTests?.length ?? 0} tagged_tests=${evidence?.taggedTests?.length ?? 0}`
  ]
  for (const row of evidence?.rows ?? []) lines.push(`m09-s10 ${row}`)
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

export function runInspectEvidence(root) {
  const defaultList = goList(root, [])
  const taggedList = goList(root, ['-tags', BUILD_TAG])
  const testSource = readFileSync(resolve(root, 'backend', 'internal', 'system', INSPECT_TEST_FILE), 'utf8')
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
  const evidence = runInspectEvidence(root)
  const problems = [
    ...validateIsolation(evidence),
    ...validateEvidence(evidence),
    ...validateSource(root),
    ...validateInspectDefaults(root),
    ...validateCaseNames(evidence.testSource)
  ]
  process.stdout.write(renderEvidence(evidence))
  for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
  if (problems.length > 0) {
    process.exit(EXIT_INSPECT)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

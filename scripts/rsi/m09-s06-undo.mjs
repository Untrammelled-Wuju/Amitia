import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const PACKAGE_PATH = './internal/workspace'
export const RUN_PATTERN = 'TestUndo'
export const BUILD_TAG = 'rsi_undo'
export const EXIT_UNDO = 105
export const EXPECTED_PASSED = 17
export const GO_TEST_FLAGS = ['-tags', BUILD_TAG, '-race', '-count=1', '-timeout', '600s', '-run', RUN_PATTERN, '-v']
export const UNDO_FILE = 'undo_snapshot.go'
export const UNDO_TEST_FILE = 'undo_snapshot_test.go'

export const EVIDENCE_ROWS = [
  'record hashes=2 consumed=false',
  'undo restored=true',
  'one_shot consumed=true',
  'owner_mismatch rejected=true',
  'scope_mismatch rejected=true',
  'session_mismatch rejected=true',
  'expired rejected=true',
  'tamper rejected=true',
  'irreversible rejected=true',
  'empty_target rejected=true',
  'duplicate rejected=true',
  'incomplete rejected=3',
  'unknown rejected=true',
  'multiple effects=2'
]

export const CASES = [
  'TestUndoRecordComputesHashes',
  'TestUndoRestoresBeforeValues',
  'TestUndoIsOneShot',
  'TestUndoRejectsOtherOwner',
  'TestUndoRejectsOtherScope',
  'TestUndoRejectsOtherSession',
  'TestUndoRejectsExpiredSnapshot',
  'TestUndoDetectsTampering',
  'TestUndoRejectsIrreversibleEffect',
  'TestUndoRejectsEmptyTarget',
  'TestUndoRejectsDuplicateSnapshot',
  'TestUndoRejectsIncompleteOwner',
  'TestUndoUnknownSnapshot',
  'TestUndoMultipleEffects',
  'TestUndoOutcomeAndIsolation',
  'TestUndoDoesNotConsumeRejectedRestore',
  'TestUndoConcurrentRunsOnlyOnce'
]

export const SOURCE_GUARDS = [
  'if !effect.Reversible',
  'if snapshot.Consumed',
  'if strings.TrimSpace(actorID) != snapshot.OwnerID',
  'if strings.TrimSpace(scope) != snapshot.Scope',
  'if strings.TrimSpace(sessionID) != snapshot.SessionID',
  'if r.now().UTC().After(snapshot.ExpiresAt)',
  'if hashUndoEffects(snapshot.Effects, true) != snapshot.BeforeHash',
  'if _, exists := r.snapshots[snapshot.ID]; exists'
]

export function parseRows(log) {
  const body = typeof log === 'string' ? log : ''
  const rows = []
  for (const line of body.split('\n')) {
    const index = line.indexOf('m09-s06 ')
    if (index < 0) continue
    rows.push(line.slice(index + 'm09-s06 '.length).trim())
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
  if (!defaultFiles.includes(UNDO_FILE)) problems.push(`default build missing ${UNDO_FILE}`)
  if (!taggedFiles.includes(UNDO_FILE)) problems.push(`tagged build missing ${UNDO_FILE}`)
  if (!defaultTests.includes(UNDO_TEST_FILE)) problems.push(`default tests missing ${UNDO_TEST_FILE}`)
  if (!taggedTests.includes(UNDO_TEST_FILE)) problems.push(`tagged tests missing ${UNDO_TEST_FILE}`)
  if (taggedFiles.length !== defaultFiles.length) problems.push(`tagged files=${taggedFiles.length} want default=${defaultFiles.length}`)
  return problems
}

export function validateSource(root) {
  const path = resolve(root, 'backend', 'internal', 'workspace', UNDO_FILE)
  const body = readFileSync(path, 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `undo snapshot is missing ${guard}`)
}

export function validateUndoDefaults(root) {
  const path = resolve(root, 'backend', 'internal', 'workspace', UNDO_FILE)
  const body = readFileSync(path, 'utf8')
  const problems = []
  if (!body.includes('ErrUndoIrreversible')) problems.push('undo must reject irreversible effects')
  if (!body.includes('ErrUndoIntegrity')) problems.push('undo must verify snapshot hashes')
  if (!body.includes('SessionID')) problems.push('undo must bind the snapshot to a session')
  if (body.includes('os/exec')) problems.push('undo must not spawn processes')
  return problems
}

export function validateCaseNames(text) {
  const body = String(text ?? '')
  return CASES.filter((name) => !body.includes(`func ${name}(t *testing.T) {`)).map((name) => `undo test is missing ${name}`)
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
    `invocation=undo package=${PACKAGE_PATH} run=${RUN_PATTERN} rows=${EVIDENCE_ROWS.length} guards=${guards} tags="${BUILD_TAG}"`,
    `isolation: default_files=${evidence?.defaultFiles?.length ?? 0} tagged_files=${evidence?.taggedFiles?.length ?? 0} default_tests=${evidence?.defaultTests?.length ?? 0} tagged_tests=${evidence?.taggedTests?.length ?? 0}`
  ]
  for (const row of evidence?.rows ?? []) lines.push(`m09-s06 ${row}`)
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

export function runUndoEvidence(root) {
  const defaultList = goList(root, [])
  const taggedList = goList(root, ['-tags', BUILD_TAG])
  const testSource = readFileSync(resolve(root, 'backend', 'internal', 'workspace', UNDO_TEST_FILE), 'utf8')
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
  const evidence = runUndoEvidence(root)
  const problems = [
    ...validateIsolation(evidence),
    ...validateEvidence(evidence),
    ...validateSource(root),
    ...validateUndoDefaults(root),
    ...validateCaseNames(evidence.testSource)
  ]
  process.stdout.write(renderEvidence(evidence))
  for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
  if (problems.length > 0) {
    process.exit(EXIT_UNDO)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

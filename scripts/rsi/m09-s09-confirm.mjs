import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const PACKAGE_PATH = './internal/chat'
export const RUN_PATTERN = 'TestUtterance'
export const BUILD_TAG = 'rsi_confirm'
export const EXIT_CONFIRM = 108
export const EXPECTED_PASSED = 14
export const GO_TEST_FLAGS = ['-tags', BUILD_TAG, '-race', '-count=1', '-timeout', '600s', '-run', RUN_PATTERN, '-v']
export const CONFIRM_FILE = 'confirmation_semantics.go'
export const CONFIRM_TEST_FILE = 'confirmation_semantics_test.go'

export const EVIDENCE_ROWS = [
  'install requires_confirmation=true executable=false',
  'can_you_install question=true executable=false',
  'can_disable question=true',
  'open_settings executable=true',
  'quote kind=quote executable=false',
  'tool_output kind=untrusted',
  'how_to question=true',
  'question_mark question=true',
  'confirmed install passes=true',
  'unconfirmed install rejected=true',
  'question confirm rejected=true',
  'empty_text rejected=true',
  'unknown_source rejected=true',
  'canceled rejected=true'
]

export const CASES = [
  'TestUtteranceInstallRequiresConfirmation',
  'TestUtteranceCanYouInstallIsQuestion',
  'TestUtteranceCanDisableIsQuestion',
  'TestUtteranceOpenSettingsIsExecutable',
  'TestUtteranceQuoteIsData',
  'TestUtteranceToolOutputIsUntrusted',
  'TestUtteranceHowToIsQuestion',
  'TestUtteranceQuestionMarkIsQuestion',
  'TestUtteranceConfirmedInstallPasses',
  'TestUtteranceUnconfirmedInstallFails',
  'TestUtteranceQuestionCannotExecute',
  'TestUtteranceRejectsEmptyText',
  'TestUtteranceRejectsUnknownSource',
  'TestUtteranceCanceled'
]

export const SOURCE_GUARDS = [
  'if source != "direct_user"',
  'if containsMarker(trimmed, confirmQuestionMarkers)',
  'destructive := containsMarker(trimmed, confirmDestructiveVerbs)',
  'if destructive {',
  'if !command {',
  'if decision.RequiresConfirmation {',
  'if !confirmed {',
  'if !decision.Executable {'
]

export function parseRows(log) {
  const body = typeof log === 'string' ? log : ''
  const rows = []
  for (const line of body.split('\n')) {
    const index = line.indexOf('m09-s09 ')
    if (index < 0) continue
    rows.push(line.slice(index + 'm09-s09 '.length).trim())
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
  if (defaultFiles.includes(CONFIRM_FILE)) problems.push(`default build leaked ${CONFIRM_FILE}`)
  if (!taggedFiles.includes(CONFIRM_FILE)) problems.push(`tagged build missing ${CONFIRM_FILE}`)
  if (defaultTests.includes(CONFIRM_TEST_FILE)) problems.push(`default tests leaked ${CONFIRM_TEST_FILE}`)
  if (!taggedTests.includes(CONFIRM_TEST_FILE)) problems.push(`tagged tests missing ${CONFIRM_TEST_FILE}`)
  if (taggedFiles.length !== defaultFiles.length + 1) problems.push(`tagged files=${taggedFiles.length} want default+1=${defaultFiles.length + 1}`)
  return problems
}

export function validateSource(root) {
  const path = resolve(root, 'backend', 'internal', 'chat', CONFIRM_FILE)
  const body = readFileSync(path, 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `confirmation semantics is missing ${guard}`)
}

export function validateConfirmDefaults(root) {
  const path = resolve(root, 'backend', 'internal', 'chat', CONFIRM_FILE)
  const body = readFileSync(path, 'utf8')
  const problems = []
  if (!body.includes('ErrConfirmationRequired')) problems.push('confirmation semantics must require confirmation for destructive commands')
  if (!body.includes('UtteranceQuestion')) problems.push('confirmation semantics must treat questions as non-executable')
  if (!body.includes('confirmQuestionMarkers')) problems.push('confirmation semantics must detect question forms')
  if (body.includes('os/exec')) problems.push('confirmation semantics must not spawn processes')
  return problems
}

export function validateCaseNames(text) {
  const body = String(text ?? '')
  return CASES.filter((name) => !body.includes(`func ${name}(t *testing.T) {`)).map((name) => `confirmation test is missing ${name}`)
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
    `invocation=confirm package=${PACKAGE_PATH} run=${RUN_PATTERN} rows=${EVIDENCE_ROWS.length} guards=${guards} tags="${BUILD_TAG}"`,
    `isolation: default_files=${evidence?.defaultFiles?.length ?? 0} tagged_files=${evidence?.taggedFiles?.length ?? 0} default_tests=${evidence?.defaultTests?.length ?? 0} tagged_tests=${evidence?.taggedTests?.length ?? 0}`
  ]
  for (const row of evidence?.rows ?? []) lines.push(`m09-s09 ${row}`)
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

export function runConfirmEvidence(root) {
  const defaultList = goList(root, [])
  const taggedList = goList(root, ['-tags', BUILD_TAG])
  const testSource = readFileSync(resolve(root, 'backend', 'internal', 'chat', CONFIRM_TEST_FILE), 'utf8')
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
  const evidence = runConfirmEvidence(root)
  const problems = [
    ...validateIsolation(evidence),
    ...validateEvidence(evidence),
    ...validateSource(root),
    ...validateConfirmDefaults(root),
    ...validateCaseNames(evidence.testSource)
  ]
  process.stdout.write(renderEvidence(evidence))
  for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
  if (problems.length > 0) {
    process.exit(EXIT_CONFIRM)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const PACKAGE_PATH = './internal/extension/kernel/capability/acquisition'
export const RUN_PATTERN = 'TestContractHarness'
export const BUILD_TAG = 'rsi_harness'
export const EXIT_HARNESS = 92
export const EXPECTED_PASSED = 14
export const GO_TEST_FLAGS = ['-tags', BUILD_TAG, '-race', '-count=1', '-timeout', '600s', '-run', RUN_PATTERN, '-v']
export const HARNESS_FILE = 'contract_harness.go'
export const HARNESS_TEST_FILE = 'contract_harness_test.go'

export const EVIDENCE_ROWS = [
  'functional passed=true calls=1',
  'output_mismatch failed=true calls=1',
  'unauthorized failed=true calls=0',
  'negative passed=true calls=0',
  'negative_granted failed=true',
  'timeout bounded=true passed=1',
  'cancel passed=true calls=1',
  'cancel_success failed=true',
  'input_budget failed=true calls=0',
  'output_budget failed=true',
  'panic failed=true stack=true',
  'promotion functional_only=false failing_negative=false all_pass=true',
  'invalid failed=3',
  'call_budget failed=true calls=1'
]

export const CASES = [
  'TestContractHarnessRunsFunctionalCase',
  'TestContractHarnessDetectsOutputMismatch',
  'TestContractHarnessRejectsUnauthorizedCall',
  'TestContractHarnessNegativePermissionPassesWithoutCall',
  'TestContractHarnessNegativePermissionGrantedFails',
  'TestContractHarnessTimeoutIsBounded',
  'TestContractHarnessCancelRequiresCanceledContext',
  'TestContractHarnessCancelIgnoresSuccess',
  'TestContractHarnessRejectsInputOverBudget',
  'TestContractHarnessRejectsOutputOverBudget',
  'TestContractHarnessRecoversPanic',
  'TestContractHarnessPromotionNeedsNegativePass',
  'TestContractHarnessRejectsDuplicateAndInvalid',
  'TestContractHarnessCallBudgetStopsExtraCalls'
]

export const SOURCE_GUARDS = [
  'if len(testCase.Input) > policy.MaxInputBytes',
  'if *calls >= policy.MaxCalls',
  'if testCase.Kind == HarnessNegativePermission',
  'if granted {',
  'if !errors.Is(err, context.Canceled)',
  'case <-runCtx.Done():',
  'if len(out) > maxOutput',
  'return r.Verdict == HarnessPass && r.NegativeCases > 0 && r.NegativePassed == r.NegativeCases',
  'recovered := recover()'
]

export function parseRows(log) {
  const body = typeof log === 'string' ? log : ''
  const rows = []
  for (const line of body.split('\n')) {
    const index = line.indexOf('m08-s05 ')
    if (index < 0) continue
    rows.push(line.slice(index + 'm08-s05 '.length).trim())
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
  if (defaultFiles.includes(HARNESS_FILE)) problems.push(`default build leaked ${HARNESS_FILE}`)
  if (!taggedFiles.includes(HARNESS_FILE)) problems.push(`tagged build missing ${HARNESS_FILE}`)
  if (defaultTests.includes(HARNESS_TEST_FILE)) problems.push(`default tests leaked ${HARNESS_TEST_FILE}`)
  if (!taggedTests.includes(HARNESS_TEST_FILE)) problems.push(`tagged tests missing ${HARNESS_TEST_FILE}`)
  if (taggedFiles.length !== defaultFiles.length + 1) problems.push(`tagged files=${taggedFiles.length} want default+1=${defaultFiles.length + 1}`)
  return problems
}

export function validateSource(root) {
  const path = resolve(root, 'backend', 'internal', 'extension', 'kernel', 'capability', 'acquisition', HARNESS_FILE)
  const body = readFileSync(path, 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `contract harness is missing ${guard}`)
}

export function validateHarnessDefaults(root) {
  const path = resolve(root, 'backend', 'internal', 'extension', 'kernel', 'capability', 'acquisition', HARNESS_FILE)
  const body = readFileSync(path, 'utf8')
  const problems = []
  if (!body.includes('context.WithTimeout')) problems.push('contract harness must bound every call with a timeout')
  if (!body.includes('make(chan outcome, 1)')) problems.push('contract harness must use a buffered outcome channel')
  if (body.includes('os.WriteFile')) problems.push('contract harness must not write files')
  if (body.includes('os/exec')) problems.push('contract harness must not spawn processes')
  return problems
}

export function validateCaseNames(text) {
  const body = String(text ?? '')
  return CASES.filter((name) => !body.includes(`func ${name}(t *testing.T) {`)).map((name) => `contract harness test is missing ${name}`)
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
    `invocation=harness package=${PACKAGE_PATH} run=${RUN_PATTERN} rows=${EVIDENCE_ROWS.length} guards=${guards}`,
    `isolation: default_files=${evidence?.defaultFiles?.length ?? 0} tagged_files=${evidence?.taggedFiles?.length ?? 0} default_tests=${evidence?.defaultTests?.length ?? 0} tagged_tests=${evidence?.taggedTests?.length ?? 0}`
  ]
  for (const row of evidence?.rows ?? []) lines.push(`m08-s05 ${row}`)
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

export function runHarnessEvidence(root) {
  const defaultList = goList(root, [])
  const taggedList = goList(root, ['-tags', BUILD_TAG])
  const testSource = readFileSync(resolve(root, 'backend', 'internal', 'extension', 'kernel', 'capability', 'acquisition', HARNESS_TEST_FILE), 'utf8')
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
  const evidence = runHarnessEvidence(root)
  const problems = [
    ...validateIsolation(evidence),
    ...validateEvidence(evidence),
    ...validateSource(root),
    ...validateHarnessDefaults(root),
    ...validateCaseNames(evidence.testSource)
  ]
  process.stdout.write(renderEvidence(evidence))
  for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
  if (problems.length > 0) {
    process.exit(EXIT_HARNESS)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

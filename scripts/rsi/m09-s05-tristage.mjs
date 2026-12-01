import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const PACKAGE_PATH = './internal/execution'
export const RUN_PATTERN = 'TestStage'
export const BUILD_TAG = 'rsi_tristage'
export const EXIT_TRISTAGE = 104
export const EXPECTED_PASSED = 13
export const GO_TEST_FLAGS = ['-tags', BUILD_TAG, '-race', '-count=1', '-timeout', '600s', '-run', RUN_PATTERN, '-v']
export const STAGE_FILE = 'stage_contract.go'
export const STAGE_TEST_FILE = 'stage_contract_test.go'

export const EVIDENCE_ROWS = [
  'chain invoked→receipted→verified=true',
  'verify_before_receipt rejected=true',
  'unknown_invocation rejected=true',
  'duplicate_receipt rejected=true',
  'mismatch verified=false',
  'failed_receipt verified=false match=true',
  'double_verify rejected=true',
  'invalid_invocation rejected=true',
  'invalid_receipt rejected=true',
  'duplicate_invocation rejected=true',
  'concurrent_receipts successes=1',
  'unknown_lookup found=false',
  'invocations sorted=a,b,c'
]

export const CASES = [
  'TestStageFullChain',
  'TestStageVerifyBeforeReceipt',
  'TestStageReceiptForUnknownInvocation',
  'TestStageDuplicateReceipt',
  'TestStageHashMismatch',
  'TestStageFailedReceiptIsNotVerified',
  'TestStageDoubleVerifyRejected',
  'TestStageRejectsInvalidInvocation',
  'TestStageRejectsInvalidReceipt',
  'TestStageDuplicateInvocation',
  'TestStageConcurrentReceiptsOnlyOneWins',
  'TestStageUnknownLookup',
  'TestStageInvocationsSorted'
]

export const SOURCE_GUARDS = [
  'if record.State != "invoked"',
  'if record.State == "invoked"',
  'if record.State == "verified"',
  'if !verdict.Match',
  'if record.Receipt.Status != ReceiptSucceeded',
  'if _, exists := l.records[invocation.ID]; exists',
  'if !validReceiptStatus(receipt.Status)',
  'if receipt.SideEffectCount < 0'
]

export function parseRows(log) {
  const body = typeof log === 'string' ? log : ''
  const rows = []
  for (const line of body.split('\n')) {
    const index = line.indexOf('m09-s05 ')
    if (index < 0) continue
    rows.push(line.slice(index + 'm09-s05 '.length).trim())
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
  if (defaultFiles.includes(STAGE_FILE)) problems.push(`default build leaked ${STAGE_FILE}`)
  if (!taggedFiles.includes(STAGE_FILE)) problems.push(`tagged build missing ${STAGE_FILE}`)
  if (defaultTests.includes(STAGE_TEST_FILE)) problems.push(`default tests leaked ${STAGE_TEST_FILE}`)
  if (!taggedTests.includes(STAGE_TEST_FILE)) problems.push(`tagged tests missing ${STAGE_TEST_FILE}`)
  if (taggedFiles.length !== defaultFiles.length + 1) problems.push(`tagged files=${taggedFiles.length} want default+1=${defaultFiles.length + 1}`)
  return problems
}

export function validateSource(root) {
  const path = resolve(root, 'backend', 'internal', 'execution', STAGE_FILE)
  const body = readFileSync(path, 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `stage contract is missing ${guard}`)
}

export function validateStageDefaults(root) {
  const path = resolve(root, 'backend', 'internal', 'execution', STAGE_FILE)
  const body = readFileSync(path, 'utf8')
  const problems = []
  if (!body.includes('ReceiptHash')) problems.push('stage contract must bind receipts to a hash')
  if (!body.includes('ErrStageVerifyMismatch')) problems.push('stage contract must reject output mismatches')
  if (!body.includes('ErrStageAlreadyVerified')) problems.push('stage contract must keep verify single-shot')
  if (body.includes('os/exec')) problems.push('stage contract must not spawn processes')
  return problems
}

export function validateCaseNames(text) {
  const body = String(text ?? '')
  return CASES.filter((name) => !body.includes(`func ${name}(t *testing.T) {`)).map((name) => `stage test is missing ${name}`)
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
    `invocation=tristage package=${PACKAGE_PATH} run=${RUN_PATTERN} rows=${EVIDENCE_ROWS.length} guards=${guards} tags="${BUILD_TAG}"`,
    `isolation: default_files=${evidence?.defaultFiles?.length ?? 0} tagged_files=${evidence?.taggedFiles?.length ?? 0} default_tests=${evidence?.defaultTests?.length ?? 0} tagged_tests=${evidence?.taggedTests?.length ?? 0}`
  ]
  for (const row of evidence?.rows ?? []) lines.push(`m09-s05 ${row}`)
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

export function runStageEvidence(root) {
  const defaultList = goList(root, [])
  const taggedList = goList(root, ['-tags', BUILD_TAG])
  const testSource = readFileSync(resolve(root, 'backend', 'internal', 'execution', STAGE_TEST_FILE), 'utf8')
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
  const evidence = runStageEvidence(root)
  const problems = [
    ...validateIsolation(evidence),
    ...validateEvidence(evidence),
    ...validateSource(root),
    ...validateStageDefaults(root),
    ...validateCaseNames(evidence.testSource)
  ]
  process.stdout.write(renderEvidence(evidence))
  for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
  if (problems.length > 0) {
    process.exit(EXIT_TRISTAGE)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

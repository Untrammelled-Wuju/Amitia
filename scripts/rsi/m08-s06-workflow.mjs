import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const PACKAGE_PATH = './internal/extension/kernel/capability/acquisition'
export const RUN_PATTERN = 'TestCompositeWorkflow'
export const BUILD_TAG = 'rsi_workflow'
export const EXIT_WORKFLOW = 93
export const EXPECTED_PASSED = 14
export const GO_TEST_FLAGS = ['-tags', BUILD_TAG, '-race', '-count=1', '-timeout', '600s', '-run', RUN_PATTERN, '-v']
export const WORKFLOW_FILE = 'composite_workflow.go'
export const WORKFLOW_TEST_FILE = 'composite_workflow_test.go'

export const EVIDENCE_ROWS = [
  'chain steps=3 layers=0,1,2',
  'diamond steps=4 order=a,b,c,d',
  'cycle rejected=true',
  'self_dependency rejected=true',
  'invalid rejected=7',
  'run calls=a,b,c attempts=1,1,1',
  'failure calls=a,b blocked=c',
  'resume calls=b,c attempts_a=0',
  'failed_checkpoint calls=2 blocked=c',
  'cancel_before calls=0 blocked=3',
  'cancel_mid calls=a blocked=b,c',
  'receipt missing=true failed=b',
  'unknown_checkpoint rejected=2',
  'deterministic=true steps=3'
]

export const CASES = [
  'TestCompositeWorkflowCompilesChain',
  'TestCompositeWorkflowCompilesDiamond',
  'TestCompositeWorkflowRejectsCycle',
  'TestCompositeWorkflowRejectsSelfDependency',
  'TestCompositeWorkflowRejectsInvalidSpecs',
  'TestCompositeWorkflowRunsInOrder',
  'TestCompositeWorkflowBlocksAfterFailure',
  'TestCompositeWorkflowResumeSkipsIrreversible',
  'TestCompositeWorkflowDoesNotRetryFailedNode',
  'TestCompositeWorkflowCancelBeforeStart',
  'TestCompositeWorkflowCancelMidRun',
  'TestCompositeWorkflowRequiresReceipt',
  'TestCompositeWorkflowRejectsUnknownCheckpoint',
  'TestCompositeWorkflowCompileIsDeterministic'
]

export const SOURCE_GUARDS = [
  'if len(spec.Nodes) < 2 || len(spec.Nodes) > 4',
  'depends on itself',
  'unresolved=%s',
  'if reason, failed := checkpoint.Failed[step.Node.ID]; failed',
  'if _, done := result.Completed[step.Node.ID]; done',
  'if strings.TrimSpace(receipt) == ""',
  'if len(missing) > 0',
  'ErrWorkflowCanceled, err'
]

export function parseRows(log) {
  const body = typeof log === 'string' ? log : ''
  const rows = []
  for (const line of body.split('\n')) {
    const index = line.indexOf('m08-s06 ')
    if (index < 0) continue
    rows.push(line.slice(index + 'm08-s06 '.length).trim())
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
  if (defaultFiles.includes(WORKFLOW_FILE)) problems.push(`default build leaked ${WORKFLOW_FILE}`)
  if (!taggedFiles.includes(WORKFLOW_FILE)) problems.push(`tagged build missing ${WORKFLOW_FILE}`)
  if (defaultTests.includes(WORKFLOW_TEST_FILE)) problems.push(`default tests leaked ${WORKFLOW_TEST_FILE}`)
  if (!taggedTests.includes(WORKFLOW_TEST_FILE)) problems.push(`tagged tests missing ${WORKFLOW_TEST_FILE}`)
  if (taggedFiles.length !== defaultFiles.length + 1) problems.push(`tagged files=${taggedFiles.length} want default+1=${defaultFiles.length + 1}`)
  return problems
}

export function validateSource(root) {
  const path = resolve(root, 'backend', 'internal', 'extension', 'kernel', 'capability', 'acquisition', WORKFLOW_FILE)
  const body = readFileSync(path, 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `composite workflow is missing ${guard}`)
}

export function validateWorkflowDefaults(root) {
  const path = resolve(root, 'backend', 'internal', 'extension', 'kernel', 'capability', 'acquisition', WORKFLOW_FILE)
  const body = readFileSync(path, 'utf8')
  const problems = []
  if (!body.includes('context.Context')) problems.push('composite workflow must accept a context')
  if (body.includes('os.WriteFile')) problems.push('composite workflow must not write files')
  if (body.includes('os/exec')) problems.push('composite workflow must not spawn processes')
  if (!body.includes('ErrWorkflowCycle')) problems.push('composite workflow must reject cycles explicitly')
  return problems
}

export function validateCaseNames(text) {
  const body = String(text ?? '')
  return CASES.filter((name) => !body.includes(`func ${name}(t *testing.T) {`)).map((name) => `composite workflow test is missing ${name}`)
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
    `invocation=workflow package=${PACKAGE_PATH} run=${RUN_PATTERN} rows=${EVIDENCE_ROWS.length} guards=${guards}`,
    `isolation: default_files=${evidence?.defaultFiles?.length ?? 0} tagged_files=${evidence?.taggedFiles?.length ?? 0} default_tests=${evidence?.defaultTests?.length ?? 0} tagged_tests=${evidence?.taggedTests?.length ?? 0}`
  ]
  for (const row of evidence?.rows ?? []) lines.push(`m08-s06 ${row}`)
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

export function runWorkflowEvidence(root) {
  const defaultList = goList(root, [])
  const taggedList = goList(root, ['-tags', BUILD_TAG])
  const testSource = readFileSync(resolve(root, 'backend', 'internal', 'extension', 'kernel', 'capability', 'acquisition', WORKFLOW_TEST_FILE), 'utf8')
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
  const evidence = runWorkflowEvidence(root)
  const problems = [
    ...validateIsolation(evidence),
    ...validateEvidence(evidence),
    ...validateSource(root),
    ...validateWorkflowDefaults(root),
    ...validateCaseNames(evidence.testSource)
  ]
  process.stdout.write(renderEvidence(evidence))
  for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
  if (problems.length > 0) {
    process.exit(EXIT_WORKFLOW)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const PACKAGE_PATH = './internal/extension/kernel/capability/acquisition'
export const RUN_PATTERN = 'TestBuild'
export const BUILD_TAGS = 'rsi_artifact rsi_build'
export const EXIT_BUILD = 89
export const EXPECTED_PASSED = 12
export const GO_TEST_FLAGS = ['-tags', BUILD_TAGS, '-race', '-count=1', '-timeout', '600s', '-run', RUN_PATTERN, '-v']
export const BUILD_FILE = 'build_sandbox.go'
export const BUILD_TEST_FILE = 'build_sandbox_test.go'

export const EVIDENCE_ROWS = [
  'plan steps=2 output_limit=16MiB',
  'network denied=true',
  'secret_env denied=true',
  'unknown_env denied=true',
  'unknown_dependency denied=true',
  'scoped allowed=true',
  'traversal_dependency rejected=true',
  'postinstall denied=true',
  'empty_scripts rejected=true',
  'output_limit rejected=true',
  'dedupe deps=1 steps=2',
  'outside_source denied=true'
]

export const CASES = [
  'TestBuildPlanValid',
  'TestBuildDeniesNetwork',
  'TestBuildDeniesSecretEnv',
  'TestBuildDeniesUnknownEnv',
  'TestBuildDeniesUnknownDependency',
  'TestBuildAllowsScopedDependency',
  'TestBuildRejectsTraversalDependency',
  'TestBuildDeniesUnknownScript',
  'TestBuildRequiresScript',
  'TestBuildOutputLimitBounds',
  'TestBuildDeduplicates',
  'TestBuildRejectsOutsideSource'
]

export const SOURCE_GUARDS = [
  'if request.Network {',
  'if strings.Contains(upper, "SECRET") || strings.Contains(upper, "TOKEN") || strings.Contains(upper, "PASSWORD") || strings.Contains(upper, "KEY") {',
  'if !allowedBuildEnv[upper] {',
  'if !allowlist[name] {',
  'if !allowedBuildScripts[script] {',
  'if len(request.Scripts) == 0 {',
  'if limit < 0 || limit > 256<<20 {',
  'Args: []string{"ci", "--ignore-scripts", "--offline"}'
]

export function parseRows(log) {
  const body = typeof log === 'string' ? log : ''
  const rows = []
  for (const line of body.split('\n')) {
    const index = line.indexOf('m08-s03 ')
    if (index < 0) continue
    rows.push(line.slice(index + 'm08-s03 '.length).trim())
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
  if (defaultFiles.includes(BUILD_FILE)) problems.push(`default build leaked ${BUILD_FILE}`)
  if (!taggedFiles.includes(BUILD_FILE)) problems.push(`tagged build missing ${BUILD_FILE}`)
  if (defaultTests.includes(BUILD_TEST_FILE)) problems.push(`default tests leaked ${BUILD_TEST_FILE}`)
  if (!taggedTests.includes(BUILD_TEST_FILE)) problems.push(`tagged tests missing ${BUILD_TEST_FILE}`)
  if (taggedFiles.length !== defaultFiles.length + 2) problems.push(`tagged files=${taggedFiles.length} want default+2=${defaultFiles.length + 2}`)
  return problems
}

export function validateSource(root) {
  const path = resolve(root, 'backend', 'internal', 'extension', 'kernel', 'capability', 'acquisition', BUILD_FILE)
  const body = readFileSync(path, 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `build sandbox is missing ${guard}`)
}

export function validateOfflineInstall(root) {
  const path = resolve(root, 'backend', 'internal', 'extension', 'kernel', 'capability', 'acquisition', BUILD_FILE)
  const body = readFileSync(path, 'utf8')
  const problems = []
  if (!body.includes('"--offline"')) problems.push('install step must run offline')
  if (!body.includes('"--ignore-scripts"')) problems.push('install step must ignore lifecycle scripts')
  if (body.includes('sh -c') || body.includes('bash -c')) problems.push('build plan must not use shell interpolation')
  return problems
}

export function validateCaseNames(text) {
  const body = String(text ?? '')
  return CASES.filter((name) => !body.includes(`func ${name}(t *testing.T) {`)).map((name) => `build test is missing ${name}`)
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
    `invocation=build package=${PACKAGE_PATH} run=${RUN_PATTERN} rows=${EVIDENCE_ROWS.length} guards=${guards}`,
    `isolation: default_files=${evidence?.defaultFiles?.length ?? 0} tagged_files=${evidence?.taggedFiles?.length ?? 0} default_tests=${evidence?.defaultTests?.length ?? 0} tagged_tests=${evidence?.taggedTests?.length ?? 0}`
  ]
  for (const row of evidence?.rows ?? []) lines.push(`m08-s03 ${row}`)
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

export function runBuildEvidence(root) {
  const defaultList = goList(root, [])
  const taggedList = goList(root, ['-tags', BUILD_TAGS])
  const testSource = readFileSync(resolve(root, 'backend', 'internal', 'extension', 'kernel', 'capability', 'acquisition', BUILD_TEST_FILE), 'utf8')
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
  const evidence = runBuildEvidence(root)
  const problems = [
    ...validateIsolation(evidence),
    ...validateEvidence(evidence),
    ...validateSource(root),
    ...validateOfflineInstall(root),
    ...validateCaseNames(evidence.testSource)
  ]
  process.stdout.write(renderEvidence(evidence))
  for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
  if (problems.length > 0) {
    process.exit(EXIT_BUILD)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const PACKAGE_PATH = './internal/extension/kernel/capability/acquisition'
export const RUN_PATTERN = 'TestGeneration'
export const BUILD_TAGS = 'rsi_genwhitelist rsi_workspace'
export const EXIT_GENERATION = 97
export const EXPECTED_PASSED = 13
export const GO_TEST_FLAGS = ['-tags', BUILD_TAGS, '-race', '-count=1', '-timeout', '600s', '-run', RUN_PATTERN, '-v']
export const GENERATION_FILE = 'generation_whitelist.go'
export const GENERATION_TEST_FILE = 'generation_whitelist_test.go'
export const WORKSPACE_FILE = 'workspace_guard.go'
export const WORKSPACE_TEST_FILE = 'workspace_guard_test.go'

export const EVIDENCE_ROWS = [
  'write target=plugins-code/demo/index.js',
  'absolute rejected=true',
  'traversal rejected=true',
  'backslash rejected=true',
  'invalid_plugin rejected=4',
  'unknown_subdir rejected=true',
  'outside_root rejected=3',
  'core_paths checked=8',
  'existing rejected=true overwrite=allowed',
  'oversize rejected=true',
  'canceled writes=0',
  'nil_fs rejected=true',
  'nested target=plugins-code/demo/sub/dir/index.js'
]

export const CASES = [
  'TestGenerationWritesIntoPluginCode',
  'TestGenerationRejectsAbsolutePath',
  'TestGenerationRejectsTraversal',
  'TestGenerationRejectsBackslash',
  'TestGenerationRejectsInvalidPlugin',
  'TestGenerationRejectsUnknownSubdir',
  'TestGenerationRejectsRootOutsideWorkspace',
  'TestGenerationCorePathIsProtected',
  'TestGenerationRefusesExistingTarget',
  'TestGenerationRejectsOversizeContent',
  'TestGenerationCanceledWritesNothing',
  'TestGenerationRejectsNilFS',
  'TestGenerationTargetStaysUnderPluginDir'
]

export const SOURCE_GUARDS = [
  'WorkspacePolicy{Root: p.Root}).validate()',
  'filepath.IsAbs(trimmed) || strings.Contains(trimmed, `\\`)',
  'if cleaned == "." || strings.HasPrefix(cleaned, "../")',
  'if IsTrustedCorePath(relative)',
  'if exists && !policy.AllowOverwrite',
  'if len(content) > policy.MaxBytes',
  'if err := ctx.Err(); err != nil',
  'if !generationPluginPattern.MatchString(plugin)'
]

export function parseRows(log) {
  const body = typeof log === 'string' ? log : ''
  const rows = []
  for (const line of body.split('\n')) {
    const index = line.indexOf('m08-s09 ')
    if (index < 0) continue
    rows.push(line.slice(index + 'm08-s09 '.length).trim())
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
  for (const file of [GENERATION_FILE, WORKSPACE_FILE]) {
    if (defaultFiles.includes(file)) problems.push(`default build leaked ${file}`)
    if (!taggedFiles.includes(file)) problems.push(`tagged build missing ${file}`)
  }
  for (const file of [GENERATION_TEST_FILE, WORKSPACE_TEST_FILE]) {
    if (defaultTests.includes(file)) problems.push(`default tests leaked ${file}`)
    if (!taggedTests.includes(file)) problems.push(`tagged tests missing ${file}`)
  }
  if (taggedFiles.length !== defaultFiles.length + 2) problems.push(`tagged files=${taggedFiles.length} want default+2=${defaultFiles.length + 2}`)
  if (taggedTests.length !== defaultTests.length + 2) problems.push(`tagged tests=${taggedTests.length} want default+2=${defaultTests.length + 2}`)
  return problems
}

export function validateSource(root) {
  const path = resolve(root, 'backend', 'internal', 'extension', 'kernel', 'capability', 'acquisition', GENERATION_FILE)
  const body = readFileSync(path, 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `generation whitelist is missing ${guard}`)
}

export function validateGenerationDefaults(root) {
  const path = resolve(root, 'backend', 'internal', 'extension', 'kernel', 'capability', 'acquisition', GENERATION_FILE)
  const body = readFileSync(path, 'utf8')
  const problems = []
  if (!body.includes('"plugins-code"')) problems.push('generation whitelist must default to plugins-code')
  if (!body.includes('IsTrustedCorePath')) problems.push('generation whitelist must protect trusted core paths')
  if (body.includes('os.WriteFile')) problems.push('generation whitelist must write through the injectable filesystem')
  if (!body.includes('ErrGenerationExists')) problems.push('generation whitelist must refuse overwriting existing targets')
  return problems
}

export function validateCaseNames(text) {
  const body = String(text ?? '')
  return CASES.filter((name) => !body.includes(`func ${name}(t *testing.T) {`)).map((name) => `generation test is missing ${name}`)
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
    `invocation=generation package=${PACKAGE_PATH} run=${RUN_PATTERN} rows=${EVIDENCE_ROWS.length} guards=${guards} tags="${BUILD_TAGS}"`,
    `isolation: default_files=${evidence?.defaultFiles?.length ?? 0} tagged_files=${evidence?.taggedFiles?.length ?? 0} default_tests=${evidence?.defaultTests?.length ?? 0} tagged_tests=${evidence?.taggedTests?.length ?? 0}`
  ]
  for (const row of evidence?.rows ?? []) lines.push(`m08-s09 ${row}`)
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

export function runGenerationEvidence(root) {
  const defaultList = goList(root, [])
  const taggedList = goList(root, ['-tags', BUILD_TAGS])
  const testSource = readFileSync(resolve(root, 'backend', 'internal', 'extension', 'kernel', 'capability', 'acquisition', GENERATION_TEST_FILE), 'utf8')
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
  const evidence = runGenerationEvidence(root)
  const problems = [
    ...validateIsolation(evidence),
    ...validateEvidence(evidence),
    ...validateSource(root),
    ...validateGenerationDefaults(root),
    ...validateCaseNames(evidence.testSource)
  ]
  process.stdout.write(renderEvidence(evidence))
  for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
  if (problems.length > 0) {
    process.exit(EXIT_GENERATION)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

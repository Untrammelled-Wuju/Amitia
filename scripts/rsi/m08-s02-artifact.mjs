import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const PACKAGE_PATH = './internal/extension/kernel/capability/acquisition'
export const RUN_PATTERN = 'TestArtifact'
export const BUILD_TAG = 'rsi_artifact'
export const EXIT_ARTIFACT = 88
export const EXPECTED_PASSED = 14
export const GO_TEST_FLAGS = ['-tags', BUILD_TAG, '-race', '-count=1', '-timeout', '600s', '-run', RUN_PATTERN, '-v']
export const ARTIFACT_FILE = 'artifact_identity.go'
export const ARTIFACT_TEST_FILE = 'artifact_identity_test.go'

export const EVIDENCE_ROWS = [
  'valid hash_len=64',
  'deterministic equal=true',
  'different=true',
  'namespace rejected=true',
  'name rejected=true',
  'version rejected=true',
  'parent_order rejected=true',
  'parent_invalid rejected=true',
  'outside denied=true',
  'traversal denied=true',
  'absolute denied=true',
  'hash_mismatch rejected=true',
  'lineage ok=true',
  'lineage ns_mismatch=true'
]

export const CASES = [
  'TestArtifactAssignValid',
  'TestArtifactHashDeterministic',
  'TestArtifactHashChangesWithContent',
  'TestArtifactRejectsNamespace',
  'TestArtifactRejectsName',
  'TestArtifactRejectsVersion',
  'TestArtifactRejectsParentOrder',
  'TestArtifactRejectsParentInvalid',
  'TestArtifactRejectsOutsideSource',
  'TestArtifactRejectsTraversal',
  'TestArtifactRejectsAbsolute',
  'TestArtifactRejectsHashMismatch',
  'TestArtifactLineageValid',
  'TestArtifactLineageRejectsNamespaceMismatch'
]

export const SOURCE_GUARDS = [
  'if !artifactNamePattern.MatchString(spec.Namespace) {',
  'if !artifactVersionPattern.MatchString(version) {',
  'if filepath.IsAbs(trimmed) || strings.Contains(trimmed,',
  'if part == ".." {',
  'if !strings.HasPrefix(cleaned, "plugins-code/") {',
  'if spec.ExpectedHash != "" && !strings.EqualFold(spec.ExpectedHash, hash) {',
  'if child.Parent != parent.Version {',
  'if order <= 0 {'
]

export function parseRows(log) {
  const body = typeof log === 'string' ? log : ''
  const rows = []
  for (const line of body.split('\n')) {
    const index = line.indexOf('m08-s02 ')
    if (index < 0) continue
    rows.push(line.slice(index + 'm08-s02 '.length).trim())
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
  if (defaultFiles.includes(ARTIFACT_FILE)) problems.push(`default build leaked ${ARTIFACT_FILE}`)
  if (!taggedFiles.includes(ARTIFACT_FILE)) problems.push(`tagged build missing ${ARTIFACT_FILE}`)
  if (defaultTests.includes(ARTIFACT_TEST_FILE)) problems.push(`default tests leaked ${ARTIFACT_TEST_FILE}`)
  if (!taggedTests.includes(ARTIFACT_TEST_FILE)) problems.push(`tagged tests missing ${ARTIFACT_TEST_FILE}`)
  if (taggedFiles.length !== defaultFiles.length + 1) problems.push(`tagged files=${taggedFiles.length} want default+1=${defaultFiles.length + 1}`)
  return problems
}

export function validateSource(root) {
  const path = resolve(root, 'backend', 'internal', 'extension', 'kernel', 'capability', 'acquisition', ARTIFACT_FILE)
  const body = readFileSync(path, 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `artifact identity is missing ${guard}`)
}

export function validateNamingReuse(root) {
  const path = resolve(root, 'backend', 'internal', 'extension', 'kernel', 'capability', 'acquisition', ARTIFACT_FILE)
  const body = readFileSync(path, 'utf8')
  const problems = []
  if (!body.includes('sha256.Sum256(content)')) problems.push('artifact hash must use sha256 over content')
  if (!body.includes('"plugins-code/"')) problems.push('source root must be plugins-code')
  if (body.includes('os.WriteFile')) problems.push('artifact identity must not write files')
  return problems
}

export function validateCaseNames(text) {
  const body = String(text ?? '')
  return CASES.filter((name) => !body.includes(`func ${name}(t *testing.T) {`)).map((name) => `artifact test is missing ${name}`)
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
    `invocation=artifact package=${PACKAGE_PATH} run=${RUN_PATTERN} rows=${EVIDENCE_ROWS.length} guards=${guards}`,
    `isolation: default_files=${evidence?.defaultFiles?.length ?? 0} tagged_files=${evidence?.taggedFiles?.length ?? 0} default_tests=${evidence?.defaultTests?.length ?? 0} tagged_tests=${evidence?.taggedTests?.length ?? 0}`
  ]
  for (const row of evidence?.rows ?? []) lines.push(`m08-s02 ${row}`)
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

export function runArtifactEvidence(root) {
  const defaultList = goList(root, [])
  const taggedList = goList(root, ['-tags', BUILD_TAG])
  const testSource = readFileSync(resolve(root, 'backend', 'internal', 'extension', 'kernel', 'capability', 'acquisition', ARTIFACT_TEST_FILE), 'utf8')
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
  const evidence = runArtifactEvidence(root)
  const problems = [
    ...validateIsolation(evidence),
    ...validateEvidence(evidence),
    ...validateSource(root),
    ...validateNamingReuse(root),
    ...validateCaseNames(evidence.testSource)
  ]
  process.stdout.write(renderEvidence(evidence))
  for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
  if (problems.length > 0) {
    process.exit(EXIT_ARTIFACT)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

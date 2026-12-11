import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const PACKAGE_PATH = './internal/extension/kernel/capability/acquisition'
export const RUN_PATTERN = 'TestCandidate'
export const BUILD_TAGS = 'rsi_candidate rsi_workspace'
export const EXIT_CANDIDATE = 95
export const EXPECTED_PASSED = 19
export const GO_TEST_FLAGS = ['-tags', BUILD_TAGS, '-race', '-count=1', '-timeout', '600s', '-run', RUN_PATTERN, '-v']
export const CANDIDATE_FILE = 'candidate_catalog.go'
export const CANDIDATE_TEST_FILE = 'candidate_catalog_test.go'
export const PACKAGE_TEST_FILE = 'package_transaction_test.go'
export const WORKSPACE_FILE = 'workspace_guard.go'
export const WORKSPACE_TEST_FILE = 'workspace_guard_test.go'

export const EVIDENCE_ROWS = [
  'generate readOnly=true permissions=fs.read',
  'discover key=sample.readonly@0.1.0 count=1',
  'production registered=false',
  'invoke receipt=1',
  'invoke receipts=2',
  'unknown capability rejected=true',
  'write_spec rejected=true',
  'hidden_answer refused=true receipts=0',
  'write_input refused=true',
  'publish denied=true',
  'duplicate rejected=true',
  'invalid rejected=3',
  'isolation catalogs=2 production=false'
]

export const CASES = [
  'TestCandidateGeneratesIsolatedReadOnlyManifest',
  'TestCandidateRegistersInCandidateRegistry',
  'TestCandidateStaysOutOfProduction',
  'TestCandidateInvokeReturnsReceipt',
  'TestCandidateInvokeIsCountedPerCall',
  'TestCandidateUnknownCapabilityFails',
  'TestCandidateWriteSpecRejected',
  'TestCandidateRefusesHiddenAnswer',
  'TestCandidateRefusesWriteInput',
  'TestCandidateCannotPublish',
  'TestCandidateDuplicateRejected',
  'TestCandidateRejectsInvalidSpecs',
  'TestCandidateCatalogsAreIsolated',
  'TestCandidateCatalogScopeIsolation',
  'TestCandidateCatalogConcurrentRegistrationIsolation',
  'TestCandidatePackageDigestCoversManifestEntryAndDependencies',
  'TestCandidatePackageValidationChainRejectsBrokenPackages',
  'TestCandidatePackageFrontmatterVersionMismatchInvalidatesPackage',
  'TestCandidatePackageSignatureBindsWholePackageDigest'
]

export const SOURCE_GUARDS = [
  'if spec.Write {',
  'ErrCandidateHiddenAnswer',
  'if strings.Contains(lowered, "write:")',
  'return fmt.Errorf("%w: key=%s", ErrCandidatePublishDenied, key)',
  'production := capability.NewProviderRegistry()',
  'SealGeneratedArtifact(WorkspacePolicy{Root: root}',
  'if sealed.Signed || sealed.Registered || sealed.Published {',
  'capability.RoutingModeProviderPreferred'
]

export function parseRows(log) {
  const body = typeof log === 'string' ? log : ''
  const rows = []
  for (const line of body.split('\n')) {
    const index = line.indexOf('m08-s07s ')
    if (index < 0) continue
    rows.push(line.slice(index + 'm08-s07s '.length).trim())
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
  for (const file of [CANDIDATE_FILE, WORKSPACE_FILE]) {
    if (!defaultFiles.includes(file)) problems.push(`default build missing ${file}`)
    if (!taggedFiles.includes(file)) problems.push(`tagged build missing ${file}`)
  }
  for (const file of [CANDIDATE_TEST_FILE, PACKAGE_TEST_FILE, WORKSPACE_TEST_FILE]) {
    if (!defaultTests.includes(file)) problems.push(`default tests missing ${file}`)
    if (!taggedTests.includes(file)) problems.push(`tagged tests missing ${file}`)
  }
  if (taggedFiles.length !== defaultFiles.length) problems.push(`tagged files=${taggedFiles.length} want default=${defaultFiles.length}`)
  if (taggedTests.length !== defaultTests.length) problems.push(`tagged tests=${taggedTests.length} want default=${defaultTests.length}`)
  return problems
}

export function validateSource(root) {
  const path = resolve(root, 'backend', 'internal', 'extension', 'kernel', 'capability', 'acquisition', CANDIDATE_FILE)
  const body = readFileSync(path, 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `candidate catalog is missing ${guard}`)
}

export function validateCandidateDefaults(root) {
  const path = resolve(root, 'backend', 'internal', 'extension', 'kernel', 'capability', 'acquisition', CANDIDATE_FILE)
  const body = readFileSync(path, 'utf8')
  const problems = []
  if (!body.includes('capability.NewProviderRegistry')) problems.push('candidate catalog must use an isolated provider registry')
  if (!body.includes('ResolveGeneratedPath')) problems.push('candidate catalog must resolve paths through the workspace guard')
  if (body.includes('os.Remove')) problems.push('candidate catalog must not delete generated files')
  if (!body.includes('ErrCandidatePublishDenied')) problems.push('candidate catalog must refuse publication')
  return problems
}

export function validateCaseNames(text) {
  const body = String(text ?? '')
  return CASES.filter((name) => !body.includes(`func ${name}(t *testing.T) {`)).map((name) => `candidate test is missing ${name}`)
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
    `invocation=candidate package=${PACKAGE_PATH} run=${RUN_PATTERN} rows=${EVIDENCE_ROWS.length} guards=${guards} tags="${BUILD_TAGS}"`,
    `isolation: default_files=${evidence?.defaultFiles?.length ?? 0} tagged_files=${evidence?.taggedFiles?.length ?? 0} default_tests=${evidence?.defaultTests?.length ?? 0} tagged_tests=${evidence?.taggedTests?.length ?? 0}`
  ]
  for (const row of evidence?.rows ?? []) lines.push(`m08-s07s ${row}`)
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

export function runCandidateEvidence(root) {
  const defaultList = goList(root, [])
  const taggedList = goList(root, ['-tags', BUILD_TAGS])
  const testSource = [
    readFileSync(resolve(root, 'backend', 'internal', 'extension', 'kernel', 'capability', 'acquisition', CANDIDATE_TEST_FILE), 'utf8'),
    readFileSync(resolve(root, 'backend', 'internal', 'extension', 'kernel', 'capability', 'acquisition', PACKAGE_TEST_FILE), 'utf8')
  ].join('\n')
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
  const evidence = runCandidateEvidence(root)
  const problems = [
    ...validateIsolation(evidence),
    ...validateEvidence(evidence),
    ...validateSource(root),
    ...validateCandidateDefaults(root),
    ...validateCaseNames(evidence.testSource)
  ]
  process.stdout.write(renderEvidence(evidence))
  for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
  if (problems.length > 0) {
    process.exit(EXIT_CANDIDATE)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

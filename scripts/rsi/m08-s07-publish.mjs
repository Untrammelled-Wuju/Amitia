import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const PACKAGE_PATH = './internal/extension/kernel/capability/acquisition'
export const RUN_PATTERN = 'TestRelease'
export const BUILD_TAGS = 'rsi_publish rsi_artifact'
export const EXIT_PUBLISH = 94
export const EXPECTED_PASSED = 16
export const GO_TEST_FLAGS = ['-tags', BUILD_TAGS, '-race', '-count=1', '-timeout', '600s', '-run', RUN_PATTERN, '-v']
export const PUBLISH_FILE = 'artifact_publication.go'
export const PUBLISH_TEST_FILE = 'artifact_publication_test.go'
export const COMPANION_FILE = 'artifact_identity.go'
export const COMPANION_TEST_FILE = 'artifact_identity_test.go'

export const EVIDENCE_ROWS = [
  'sign_register passed=true key=amitia-release-1',
  'tampered rejected=true',
  'untrusted_key rejected=true',
  'forged rejected=true',
  'unsigned rejected=true',
  'unregistered_publish rejected=true',
  'revoked_publish rejected=true',
  'revoke_reason rejected=true',
  'immutable rejected=true',
  'idempotent passed=true',
  'registry_keys rejected=3',
  'digest_bound rejected=true',
  'lookup revoked=true reason=advisory',
  'versions sorted=1.0.0,1.1.0,1.2.0'
]

export const CASES = [
  'TestReleaseSignAndRegister',
  'TestReleaseRejectsTamperedContent',
  'TestReleaseRejectsUntrustedKey',
  'TestReleaseRejectsForgedSignature',
  'TestReleaseRejectsUnsigned',
  'TestReleasePublishRequiresRegistration',
  'TestReleasePublishAfterRevokeFails',
  'TestReleaseRevokeRequiresReason',
  'TestReleaseVersionIsImmutable',
  'TestReleaseRegisterIsIdempotent',
  'TestReleaseRejectsDuplicateKeyID',
  'TestReleaseSignatureIsBoundToDigest',
  'TestReleaseLookupReportsRevocation',
  'TestReleaseVersionsSorted',
  'TestReleaseRegistrySignWithTrustedKeyMaterial',
  'TestReleaseRegistrySignFailsClosedWithoutPrivateMaterial'
]

export const SOURCE_GUARDS = [
  'if len(signature.Signature) != ed25519.SignatureSize',
  'if signature.Digest != expected {',
  'ErrReleaseConflict',
  'if record.Revoked {',
  'if strings.TrimSpace(reason) == "" {',
  'if existing.Identity.ArtifactHash == identity.ArtifactHash {',
  'ed25519.Verify(public, []byte(record.Signature.Digest)',
  'append(ed25519.PublicKey(nil), key.Public...)'
]

export function parseRows(log) {
  const body = typeof log === 'string' ? log : ''
  const rows = []
  for (const line of body.split('\n')) {
    const index = line.indexOf('m08-s07 ')
    if (index < 0) continue
    rows.push(line.slice(index + 'm08-s07 '.length).trim())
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
  for (const file of [PUBLISH_FILE, COMPANION_FILE]) {
    if (!defaultFiles.includes(file)) problems.push(`default build missing ${file}`)
    if (!taggedFiles.includes(file)) problems.push(`tagged build missing ${file}`)
  }
  for (const file of [PUBLISH_TEST_FILE, COMPANION_TEST_FILE]) {
    if (!defaultTests.includes(file)) problems.push(`default tests missing ${file}`)
    if (!taggedTests.includes(file)) problems.push(`tagged tests missing ${file}`)
  }
  if (taggedFiles.length !== defaultFiles.length) problems.push(`tagged files=${taggedFiles.length} want default=${defaultFiles.length}`)
  if (taggedTests.length !== defaultTests.length) problems.push(`tagged tests=${taggedTests.length} want default=${defaultTests.length}`)
  return problems
}

export function validateSource(root) {
  const path = resolve(root, 'backend', 'internal', 'extension', 'kernel', 'capability', 'acquisition', PUBLISH_FILE)
  const body = readFileSync(path, 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `release publication is missing ${guard}`)
}

export function validatePublishDefaults(root) {
  const path = resolve(root, 'backend', 'internal', 'extension', 'kernel', 'capability', 'acquisition', PUBLISH_FILE)
  const body = readFileSync(path, 'utf8')
  const problems = []
  if (!body.includes('crypto/ed25519')) problems.push('release publication must use ed25519')
  if (body.includes('os.WriteFile')) problems.push('release publication must not write files')
  if (body.includes('os/exec')) problems.push('release publication must not spawn processes')
  if (!body.includes('ErrReleaseRevoked')) problems.push('release publication must reject revoked artifacts explicitly')
  return problems
}

export function validateCaseNames(text) {
  const body = String(text ?? '')
  return CASES.filter((name) => !body.includes(`func ${name}(t *testing.T) {`)).map((name) => `release publication test is missing ${name}`)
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
    `invocation=release package=${PACKAGE_PATH} run=${RUN_PATTERN} rows=${EVIDENCE_ROWS.length} guards=${guards} tags="${BUILD_TAGS}"`,
    `isolation: default_files=${evidence?.defaultFiles?.length ?? 0} tagged_files=${evidence?.taggedFiles?.length ?? 0} default_tests=${evidence?.defaultTests?.length ?? 0} tagged_tests=${evidence?.taggedTests?.length ?? 0}`
  ]
  for (const row of evidence?.rows ?? []) lines.push(`m08-s07 ${row}`)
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

export function runPublishEvidence(root) {
  const defaultList = goList(root, [])
  const taggedList = goList(root, ['-tags', BUILD_TAGS])
  const testSource = readFileSync(resolve(root, 'backend', 'internal', 'extension', 'kernel', 'capability', 'acquisition', PUBLISH_TEST_FILE), 'utf8')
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
  const evidence = runPublishEvidence(root)
  const problems = [
    ...validateIsolation(evidence),
    ...validateEvidence(evidence),
    ...validateSource(root),
    ...validatePublishDefaults(root),
    ...validateCaseNames(evidence.testSource)
  ]
  process.stdout.write(renderEvidence(evidence))
  for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
  if (problems.length > 0) {
    process.exit(EXIT_PUBLISH)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

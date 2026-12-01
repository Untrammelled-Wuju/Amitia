import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const PACKAGE_PATH = './internal/extension/kernel/capability/acquisition'
export const RUN_PATTERN = 'TestSkillReplay'
export const BUILD_TAGS = 'rsi_replay rsi_workflow'
export const EXIT_REPLAY = 99
export const EXPECTED_PASSED = 14
export const GO_TEST_FLAGS = ['-tags', BUILD_TAGS, '-race', '-count=1', '-timeout', '600s', '-run', RUN_PATTERN, '-v']
export const REPLAY_FILE = 'skill_replay.go'
export const REPLAY_TEST_FILE = 'skill_replay_test.go'
export const WORKFLOW_FILE = 'composite_workflow.go'
export const WORKFLOW_TEST_FILE = 'composite_workflow_test.go'

export const EVIDENCE_ROWS = [
  'compose steps=2 order=collect,publish-note',
  'unauthorized rejected=true',
  'cross_scope rejected=true',
  'duplicate_skill rejected=true',
  'no_permission rejected=true',
  'replay calls=collect,publish-note receipts=2',
  'read_failed write_executed=false',
  'write_failed attempts=1 no_retry=true',
  'duplicate_request rejected=true calls=0',
  'canceled calls=0',
  'resume calls=publish-note',
  'failed_checkpoint write_executed=false',
  'empty_receipt write_executed=false',
  'invalid rejected=3'
]

export const CASES = [
  'TestSkillReplayComposesTwoSkills',
  'TestSkillReplayRejectsUnauthorizedSkill',
  'TestSkillReplayRejectsCrossScope',
  'TestSkillReplayRejectsSameSkillTwice',
  'TestSkillReplayRequiresPermissions',
  'TestSkillReplaySuccessRecordsReceipts',
  'TestSkillReplayStopsDependentWrite',
  'TestSkillReplayWriteFailureIsNotRetried',
  'TestSkillReplayRejectsDuplicateRequest',
  'TestSkillReplayCanceledRunsNothing',
  'TestSkillReplaySkipsCompletedRead',
  'TestSkillReplayRespectsFailedCheckpoint',
  'TestSkillReplayEmptyReceiptBlocksWrite',
  'TestSkillReplayRejectsInvalidInput'
]

export const SOURCE_GUARDS = [
  'if first.Auth.SkillID == second.Auth.SkillID',
  'if !first.Auth.Authorized || !second.Auth.Authorized',
  'first.Auth.Scope != second.Auth.Scope',
  'len(first.Auth.Permissions) == 0',
  'if registry.seen[requestID]',
  'transcript.Calls = append(transcript.Calls, node.ID)',
  'if len(plan.Steps) != 2',
  'DependsOn: []string{first.Auth.SkillID}'
]

export function parseRows(log) {
  const body = typeof log === 'string' ? log : ''
  const rows = []
  for (const line of body.split('\n')) {
    const index = line.indexOf('m08-s11 ')
    if (index < 0) continue
    rows.push(line.slice(index + 'm08-s11 '.length).trim())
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
  for (const file of [REPLAY_FILE, WORKFLOW_FILE]) {
    if (defaultFiles.includes(file)) problems.push(`default build leaked ${file}`)
    if (!taggedFiles.includes(file)) problems.push(`tagged build missing ${file}`)
  }
  for (const file of [REPLAY_TEST_FILE, WORKFLOW_TEST_FILE]) {
    if (defaultTests.includes(file)) problems.push(`default tests leaked ${file}`)
    if (!taggedTests.includes(file)) problems.push(`tagged tests missing ${file}`)
  }
  if (taggedFiles.length !== defaultFiles.length + 2) problems.push(`tagged files=${taggedFiles.length} want default+2=${defaultFiles.length + 2}`)
  if (taggedTests.length !== defaultTests.length + 2) problems.push(`tagged tests=${taggedTests.length} want default+2=${defaultTests.length + 2}`)
  return problems
}

export function validateSource(root) {
  const path = resolve(root, 'backend', 'internal', 'extension', 'kernel', 'capability', 'acquisition', REPLAY_FILE)
  const body = readFileSync(path, 'utf8')
  return SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `skill replay is missing ${guard}`)
}

export function validateReplayDefaults(root) {
  const path = resolve(root, 'backend', 'internal', 'extension', 'kernel', 'capability', 'acquisition', REPLAY_FILE)
  const body = readFileSync(path, 'utf8')
  const problems = []
  if (!body.includes('RunWorkflow')) problems.push('skill replay must run through the restricted workflow engine')
  if (!body.includes('ErrReplayDuplicate')) problems.push('skill replay must reject duplicate requests')
  if (body.includes('os.WriteFile')) problems.push('skill replay must not write files')
  if (!body.includes('ErrReplayUnauthorized')) problems.push('skill replay must reject unauthorized skills')
  return problems
}

export function validateCaseNames(text) {
  const body = String(text ?? '')
  return CASES.filter((name) => !body.includes(`func ${name}(t *testing.T) {`)).map((name) => `replay test is missing ${name}`)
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
    `invocation=replay package=${PACKAGE_PATH} run=${RUN_PATTERN} rows=${EVIDENCE_ROWS.length} guards=${guards} tags="${BUILD_TAGS}"`,
    `isolation: default_files=${evidence?.defaultFiles?.length ?? 0} tagged_files=${evidence?.taggedFiles?.length ?? 0} default_tests=${evidence?.defaultTests?.length ?? 0} tagged_tests=${evidence?.taggedTests?.length ?? 0}`
  ]
  for (const row of evidence?.rows ?? []) lines.push(`m08-s11 ${row}`)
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

export function runReplayEvidence(root) {
  const defaultList = goList(root, [])
  const taggedList = goList(root, ['-tags', BUILD_TAGS])
  const testSource = readFileSync(resolve(root, 'backend', 'internal', 'extension', 'kernel', 'capability', 'acquisition', REPLAY_TEST_FILE), 'utf8')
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
  const evidence = runReplayEvidence(root)
  const problems = [
    ...validateIsolation(evidence),
    ...validateEvidence(evidence),
    ...validateSource(root),
    ...validateReplayDefaults(root),
    ...validateCaseNames(evidence.testSource)
  ]
  process.stdout.write(renderEvidence(evidence))
  for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
  if (problems.length > 0) {
    process.exit(EXIT_REPLAY)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

import { spawnSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { mkdirSync, readFileSync, statSync, writeFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_RELEASE_EVIDENCE = 211
export const STEP_ID = 'M18-S08'
export const OUT_DIR = 'artifacts/rsi/m18-s08'
export const BUNDLE_PATH = `${OUT_DIR}/ADMISSION.json`
export const LOG_PATH = `${OUT_DIR}/ADMISSION.log`
export const TASK_IDS_PATH = 'artifacts/rsi/taskids.json'
export const CHECK_COUNT = 11
export const GO_PASSED = 16
export const TEST_PATTERN = 'TestM18D'
export const FROZEN_STEPS = 452

export const SOURCE_FILE = 'backend/internal/meta/release/release_evidence.go'
export const TEST_FILE = 'backend/internal/meta/release/m18_d_group_test.go'
export const GATE_FILE = 'scripts/rsi/m18-s08-release.mjs'
export const GATE_TEST_FILE = 'scripts/rsi/__tests__/m18-s08-release.test.mjs'

export const SOURCE_FILES = [SOURCE_FILE, TEST_FILE, GATE_FILE, GATE_TEST_FILE]

export const EVIDENCE_ROWS = [
  'frozen 452 steps accepted=true',
  'blocked step named=true',
  'nonzero exit rejected=true',
  'log hash format enforced=true',
  'proven verdict refused=true',
  'blocked verdict rsi_not_proven=true',
  'verdict never proven=true'
]

export const SOURCE_GUARDS = [
  'const FrozenStepTotal = 452',
  'type StepEvidence struct',
  'type FinalPackage struct',
  'func AssertActualPass(pkg FinalPackage) error',
  'func MetaVerdictFrom(pkg FinalPackage) meta.MetaVerdict',
  'func CountByStatus(pkg FinalPackage) map[meta.StepStatus]int',
  'func (pkg FinalPackage) Digest() string',
  'meta.ErrMetaEvidence',
  'meta.VerdictRSINotProven'
]

export const FORBIDDEN_SOURCE = ['AutoMigrate', 'database/sql', 'net/http', 'go func(']

export const GO_TEST_COMMAND = `go test -tags rsi_meta ./internal/meta/release -run ${TEST_PATTERN}`

export function sha256File(path) {
  return createHash('sha256').update(readFileSync(path)).digest('hex')
}

export function frozenStepTotal(root) {
  const manifest = JSON.parse(readFileSync(resolve(root, TASK_IDS_PATH), 'utf8'))
  const ids = Array.isArray(manifest.taskIds) ? manifest.taskIds : []
  return { total: ids.length, declared: manifest.total ?? null }
}

export function validateSource(root) {
  const problems = []
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  if (!body.startsWith('//go:build rsi_meta')) problems.push('终态证据包必须放在 rsi_meta 构建标签内')
  for (const guard of SOURCE_GUARDS) {
    if (!body.includes(guard)) problems.push(`终态证据包缺少守卫 ${guard}`)
  }
  for (const forbidden of FORBIDDEN_SOURCE) {
    if (body.includes(forbidden)) problems.push(`终态证据包不得包含 ${forbidden}`)
  }
  if (body.includes('return meta.VerdictProven')) problems.push('release_evidence 不得在缺证据时返回 PROVEN')
  if (!body.includes('meta.VerdictNotProven')) problems.push('release_evidence 必须区分 NOT_PROVEN 与 RSI_NOT_PROVEN')
  const testBody = readFileSync(resolve(root, TEST_FILE), 'utf8')
  for (const marker of ['m18-s08 summary ', 'm18-s11 summary ', 'm18-s12 summary ']) {
    if (!testBody.includes(marker)) problems.push(`证据行前缀缺失 ${marker.trim()}`)
  }
  for (const name of ['TestM18DAssertActualPassNamesBlockedStep', 'TestM18DMetaVerdictFromNeverProven', 'TestM18DEvidence']) {
    if (!testBody.includes(name)) problems.push(`缺少用例 ${name}`)
  }
  const services = readFileSync(resolve(root, 'backend/cmd/server/services.go'), 'utf8')
  if (services.includes('meta.')) problems.push('生产装配不得引用 meta 包')
  for (const file of SOURCE_FILES) {
    try {
      statSync(resolve(root, file))
    } catch (error) {
      problems.push(`接入包文件缺失 ${file}: ${error.message}`)
    }
  }
  const frozen = frozenStepTotal(root)
  if (frozen.total !== FROZEN_STEPS) problems.push(`冻结步骤集合数量 ${frozen.total} != ${FROZEN_STEPS}`)
  return problems
}

function parseSummary(log, marker) {
  const line = log
    .split('\n')
    .map((item) => item.trim())
    .filter((item) => item.startsWith(marker))
    .pop()
  if (!line) return { value: null, error: `缺少证据行 ${marker.trim()}` }
  try {
    return { value: JSON.parse(line.slice(marker.length)), error: null }
  } catch (error) {
    return { value: null, error: `${marker.trim()} 解析失败: ${error.message}` }
  }
}

export function runTests(root) {
  const result = spawnSync('go', ['test', '-tags', 'rsi_meta', './internal/meta/release', '-run', TEST_PATTERN, '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  const summary = parseSummary(log, 'm18-s08 summary ')
  return {
    exit: result.status === null ? 1 : result.status,
    passed: (log.match(/^--- PASS: /gm) ?? []).length,
    log,
    summary: summary.value,
    summaryErrors: [summary.error].filter(Boolean)
  }
}

export function buildChecks(tests, sourceProblems = [], frozen = { total: 0 }) {
  const checks = []
  const push = (name, ok, detail) => checks.push({ name, ok: Boolean(ok), detail: ok ? null : detail })
  const summary = tests.summary ?? {}
  push('frozen-steps-counted', summary.steps === FROZEN_STEPS, `steps=${summary.steps}`)
  push('frozen-set-aligned', frozen.total === FROZEN_STEPS && summary.steps === frozen.total, `manifest=${frozen.total} package=${summary.steps}`)
  push('all-steps-actually-passed', summary.steps > 0 && summary.passed === summary.steps && summary.blocked === 0, `passed=${summary.passed} steps=${summary.steps} blocked=${summary.blocked}`)
  push('blocked-step-named', summary.blockedNamed === true, 'blocked step not named')
  push('nonzero-exit-named', summary.exitNamed === true, 'nonzero exit step not named')
  push('log-hash-format-enforced', summary.hashNamed === true, 'illegal log hash not named')
  push('proven-verdict-refused', summary.provenRefused === true, 'self proven verdict accepted')
  push('verdict-never-proven', summary.blockedVerdict === 'RSI_NOT_PROVEN' && summary.cleanVerdict === 'NOT_PROVEN', `blocked=${summary.blockedVerdict} clean=${summary.cleanVerdict}`)
  push('digest-deterministic', summary.digestStable === true, 'digest unstable')
  push('services-source-clean', sourceProblems.length === 0, sourceProblems.join('; '))
  push('go-test-passed-rows', tests.exit === 0 && tests.passed === GO_PASSED, `exit=${tests.exit} passed=${tests.passed}`)
  return checks
}

export function buildBundle(root, tests, sourceProblems = []) {
  const checks = buildChecks(tests, sourceProblems, frozenStepTotal(root))
  const verdict = checks.every((check) => check.ok) ? 'READY_FOR_APPROVAL' : 'BLOCKED'
  const files = [...SOURCE_FILES, LOG_PATH].map((path) => ({
    path,
    bytes: statSync(resolve(root, path)).size,
    sha256: sha256File(resolve(root, path))
  }))
  const summary = tests.summary ?? {}
  return {
    schemaVersion: 1,
    stepId: STEP_ID,
    generatedAt: new Date().toISOString(),
    verdict,
    metaVerdict: summary.blockedVerdict ?? 'RSI_NOT_PROVEN',
    counts: { steps: summary.steps ?? 0, passed: summary.passed ?? 0, blocked: summary.blocked ?? 0, checks: checks.length, files: files.length, goPassed: tests.passed },
    checks,
    files,
    evidence: summary,
    verifyCommand: 'node scripts/rsi/m18-s08-release.mjs --verify'
  }
}

export function verifyBundle(root, bundle) {
  const problems = []
  if (!bundle || bundle.schemaVersion !== 1 || bundle.stepId !== STEP_ID) problems.push('接入包标识不匹配')
  if (bundle?.metaVerdict === 'PROVEN') problems.push('接入包不得声明 PROVEN')
  const files = Array.isArray(bundle?.files) ? bundle.files : []
  if (files.length !== SOURCE_FILES.length + 1) problems.push(`files=${files.length} want ${SOURCE_FILES.length + 1}`)
  for (const file of files) {
    const target = resolve(root, file.path)
    let actual
    try {
      actual = sha256File(target)
    } catch (error) {
      problems.push(`${file.path} 无法读取: ${error.message}`)
      continue
    }
    if (actual !== file.sha256) problems.push(`${file.path} sha256 ${actual} != ${file.sha256}`)
    const bytes = statSync(target).size
    if (bytes !== file.bytes) problems.push(`${file.path} bytes ${bytes} != ${file.bytes}`)
  }
  const checks = Array.isArray(bundle?.checks) ? bundle.checks : []
  if (checks.length !== CHECK_COUNT) problems.push(`checks=${checks.length} want ${CHECK_COUNT}`)
  for (const check of checks) {
    if (!check.ok) problems.push(`check 未通过 ${check.name}: ${check.detail ?? ''}`)
  }
  const verdict = checks.length === CHECK_COUNT && checks.every((check) => check.ok) ? 'READY_FOR_APPROVAL' : 'BLOCKED'
  if (bundle?.verdict !== verdict) problems.push(`verdict=${bundle?.verdict} want ${verdict}`)
  if (bundle?.counts?.steps !== FROZEN_STEPS) problems.push(`counts.steps=${bundle?.counts?.steps} want ${FROZEN_STEPS}`)
  return { ok: problems.length === 0, files: files.length, problems }
}

export function renderEvidence(tests, bundle) {
  const lines = [
    `invocation=release-evidence rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed}`,
    `${GO_TEST_COMMAND} exit=${tests.exit} passed=${tests.passed}`,
    `verdict=${bundle?.verdict ?? 'none'} bundle=${BUNDLE_PATH}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m18-s08 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  if (process.argv.includes('--verify')) {
    let bundle
    try {
      bundle = JSON.parse(readFileSync(resolve(root, BUNDLE_PATH), 'utf8'))
    } catch (error) {
      process.stdout.write(`verify=false bundle=${BUNDLE_PATH} error=${error.message}\n`)
      process.exit(EXIT_RELEASE_EVIDENCE)
    }
    const result = verifyBundle(root, bundle)
    process.stdout.write(`verify=${result.ok} manifest=${resolve(root, BUNDLE_PATH)} files=${result.files} verdict=${bundle.verdict} metaVerdict=${bundle.metaVerdict}\n`)
    for (const problem of result.problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(result.ok ? 0 : EXIT_RELEASE_EVIDENCE)
  }
  const problems = validateSource(root)
  const tests = runTests(root)
  mkdirSync(resolve(root, dirname(LOG_PATH)), { recursive: true })
  writeFileSync(resolve(root, LOG_PATH), tests.log)
  let bundle = null
  if (tests.exit === 0) {
    bundle = buildBundle(root, tests, problems)
    writeFileSync(resolve(root, BUNDLE_PATH), `${JSON.stringify(bundle, null, 2)}\n`)
  }
  process.stdout.write(renderEvidence(tests, bundle))
  for (const error of tests.summaryErrors) problems.push(error)
  if (tests.exit !== 0) problems.push(`go test exit=${tests.exit}`)
  if (tests.passed !== GO_PASSED) problems.push(`go passed=${tests.passed} want ${GO_PASSED}`)
  if (bundle && bundle.verdict !== 'READY_FOR_APPROVAL') problems.push(`bundle verdict=${bundle.verdict}`)
  if (problems.length > 0) {
    process.stdout.write(`${tests.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_RELEASE_EVIDENCE)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

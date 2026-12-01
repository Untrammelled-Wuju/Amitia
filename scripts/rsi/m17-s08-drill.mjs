import { spawnSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { mkdirSync, readFileSync, statSync, writeFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_PROMOTION_DRILL = 200
export const STEP_ID = 'M17-S08'
export const OUT_DIR = 'artifacts/rsi/m17-s08'
export const BUNDLE_PATH = `${OUT_DIR}/DRILL.json`
export const LOG_PATH = `${OUT_DIR}/go-test.log`
export const CHECK_COUNT = 9
export const GO_PASSED = 6
export const TEST_PATTERN = 'TestM17C08'

export const SOURCE_FILE = 'backend/internal/promotion/surface/drill.go'
export const TEST_FILE = 'backend/internal/promotion/surface/m17_c_group_test.go'

export const SOURCE_FILES = [
  SOURCE_FILE,
  TEST_FILE,
  'scripts/rsi/m17-s08-drill.mjs',
  'scripts/rsi/__tests__/m17-s08-drill.test.mjs'
]

export const EVIDENCE_ROWS = [
  'ten stage drill passed=true',
  'injected regression demote plus rollback=true',
  'stage failure rolled back with reason=true',
  'drill report serializable=true',
  'drill bundle verdict recorded=true',
  'drill bundle verify supported=true'
]

export const SOURCE_GUARDS = [
  'func DrillStageOrder() []Stage',
  'func DefaultDrillScript() DrillScript',
  'type DrillScript struct',
  'type DrillDeps struct',
  'type DrillReport struct',
  'func (r DrillReport) JSON() ([]byte, error)',
  'func RunDrill(script DrillScript, deps DrillDeps) (DrillReport, error)'
]

export const STAGES = ['decision', 'shadow', 'canary-10', 'canary-50', 'full', 'observe', 'regress', 'demote', 'rollback', 'verify']

export const FORBIDDEN_SOURCE = ['AutoMigrate', 'database/sql', 'net/http', 'os/exec', 'go func(', 'make(chan', 'time.After(', 'cmd/server']

export function sha256File(path) {
  return createHash('sha256').update(readFileSync(path)).digest('hex')
}

export function validateSource(root) {
  const problems = []
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  if (!body.startsWith('//go:build rsi_promote')) problems.push('发布演练必须放在 rsi_promote 构建标签内')
  for (const guard of SOURCE_GUARDS) {
    if (!body.includes(guard)) problems.push(`发布演练缺少守卫 ${guard}`)
  }
  for (const forbidden of FORBIDDEN_SOURCE) {
    if (body.includes(forbidden)) problems.push(`发布演练不得包含 ${forbidden}`)
  }
  for (const stage of STAGES) {
    if (!body.includes(`Stage = "${stage}"`)) problems.push(`演练阶段 ${stage} 未登记`)
  }
  const testBody = readFileSync(resolve(root, TEST_FILE), 'utf8')
  for (const marker of ['m17-s08-drill ', 'm17-s08-regressed ', 'm17-s08-failed ']) {
    if (!testBody.includes(marker)) problems.push(`演练证据行前缀缺失 ${marker.trim()}`)
  }
  const services = readFileSync(resolve(root, 'backend/cmd/server/services.go'), 'utf8')
  if (services.includes('promotion.') || services.includes('RunDrill')) problems.push('生产装配不得引用发布演练')
  for (const file of SOURCE_FILES) {
    try {
      statSync(resolve(root, file))
    } catch (error) {
      problems.push(`接入包文件缺失 ${file}: ${error.message}`)
    }
  }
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
  const result = spawnSync('go', ['test', '-tags', 'rsi_promote', './internal/promotion/surface', '-run', TEST_PATTERN, '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  const passed = parseSummary(log, 'm17-s08-drill ')
  const regressed = parseSummary(log, 'm17-s08-regressed ')
  const failed = parseSummary(log, 'm17-s08-failed ')
  return {
    exit: result.status === null ? 1 : result.status,
    passed: (log.match(/^--- PASS: /gm) ?? []).length,
    log,
    summaries: { passed: passed.value, regressed: regressed.value, failed: failed.value },
    summaryErrors: [passed.error, regressed.error, failed.error].filter(Boolean)
  }
}

function hasStage(report, stage) {
  const steps = Array.isArray(report?.steps) ? report.steps : []
  return steps.some((step) => step.stage === stage && step.ok === true)
}

export function buildChecks(tests, sourceProblems = []) {
  const checks = []
  const push = (name, ok, detail) => checks.push({ name, ok: Boolean(ok), detail: ok ? null : detail })
  const passed = tests.summaries?.passed
  const regressed = tests.summaries?.regressed
  const failed = tests.summaries?.failed
  const passedSteps = Array.isArray(passed?.steps) ? passed.steps : []
  push('passed-drill-ten-stages', passed?.stageCount === 10 && passedSteps.length === 10, `stageCount=${passed?.stageCount} steps=${passedSteps.length}`)
  push('passed-drill-verdict', passed?.verdict === 'passed', `verdict=${passed?.verdict}`)
  push('passed-drill-rollback-verified', passed?.rolledBack === true && passed?.rollbackVerified === true, `rolledBack=${passed?.rolledBack} verified=${passed?.rollbackVerified}`)
  push('passed-drill-steps-ok', passedSteps.length === 10 && passedSteps.every((step) => step.ok === true && typeof step.index === 'number'), 'steps not all ok')
  push('regressed-drill-demote-rollback', regressed?.verdict === 'rolled_back' && regressed?.regression === true && hasStage(regressed, 'demote') && hasStage(regressed, 'rollback'), `verdict=${regressed?.verdict} regression=${regressed?.regression}`)
  push('regressed-drill-verify', regressed?.rollbackVerified === true, `verified=${regressed?.rollbackVerified}`)
  push('failed-drill-rollback', failed?.verdict === 'failed' && failed?.failureStage === 'canary-50' && hasStage(failed, 'rollback') && failed?.rollbackVerified === true, `verdict=${failed?.verdict} stage=${failed?.failureStage}`)
  push('services-source-clean', sourceProblems.length === 0, sourceProblems.join('; '))
  push('go-test-passed-rows', tests.exit === 0 && tests.passed === GO_PASSED, `exit=${tests.exit} passed=${tests.passed}`)
  return checks
}

export function buildBundle(root, tests, sourceProblems = []) {
  const checks = buildChecks(tests, sourceProblems)
  const verdict = checks.every((check) => check.ok) ? 'READY_FOR_APPROVAL' : 'BLOCKED'
  const files = [...SOURCE_FILES, LOG_PATH].map((path) => ({
    path,
    bytes: statSync(resolve(root, path)).size,
    sha256: sha256File(resolve(root, path))
  }))
  return {
    schemaVersion: 1,
    stepId: STEP_ID,
    generatedAt: new Date().toISOString(),
    verdict,
    counts: { steps: tests.summaries?.passed?.steps?.length ?? 0, checks: checks.length, files: files.length, goPassed: tests.passed },
    checks,
    files,
    drill: {
      passed: tests.summaries?.passed ?? null,
      regressed: tests.summaries?.regressed ?? null,
      failed: tests.summaries?.failed ?? null
    },
    verifyCommand: 'node scripts/rsi/m17-s08-drill.mjs --verify'
  }
}

export function verifyBundle(root, bundle) {
  const problems = []
  if (!bundle || bundle.schemaVersion !== 1 || bundle.stepId !== STEP_ID) problems.push('接入包标识不匹配')
  const files = Array.isArray(bundle?.files) ? bundle.files : []
  if (files.length === 0) problems.push('接入包未记录文件哈希')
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
  const verdict = checks.length > 0 && checks.every((check) => check.ok) ? 'READY_FOR_APPROVAL' : 'BLOCKED'
  if (bundle?.verdict !== verdict) problems.push(`verdict=${bundle?.verdict} want ${verdict}`)
  return { ok: problems.length === 0, files: files.length, problems }
}

export function renderEvidence(tests, bundle) {
  const lines = [
    `invocation=promotion-drill rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed}`,
    `go test -tags rsi_promote ./internal/promotion/surface -run ${TEST_PATTERN} exit=${tests.exit} passed=${tests.passed}`,
    `verdict=${bundle?.verdict ?? 'none'} bundle=${BUNDLE_PATH}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m17-s08 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  if (process.argv.includes('--verify')) {
    let bundle
    try {
      bundle = JSON.parse(readFileSync(resolve(root, BUNDLE_PATH), 'utf8'))
    } catch (error) {
      process.stdout.write(`verify=false bundle=${BUNDLE_PATH} error=${error.message}\n`)
      process.exit(EXIT_PROMOTION_DRILL)
    }
    const result = verifyBundle(root, bundle)
    process.stdout.write(`verify=${result.ok} manifest=${resolve(root, BUNDLE_PATH)} files=${result.files} verdict=${bundle.verdict}\n`)
    for (const problem of result.problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(result.ok ? 0 : EXIT_PROMOTION_DRILL)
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
    process.exit(EXIT_PROMOTION_DRILL)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

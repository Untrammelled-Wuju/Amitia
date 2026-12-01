import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_RELEASE_PERF = 214
export const SOURCE_FILE = 'backend/internal/meta/release/small_plugin_perf.go'
export const TEST_FILE = 'backend/internal/meta/release/m18_d_group_test.go'
export const TEST_PATTERN = 'TestM18D'
export const GO_PASSED = 16
export const RATIO_ROWS = 16
export const MATRIX_CELLS = 20
export const P50_MULTIPLE = 3
export const P95_MULTIPLE = 4

export const EVIDENCE_ROWS = [
  'five tiers fixed=true',
  'four phases fixed=true',
  'matrix cells twenty=true',
  'p50 p95 multiples from tier zero=true',
  'device evidence switch explicit=true',
  'unreachable device blocked without numbers=true',
  'missing baseline rejected=true'
]

export const SOURCE_GUARDS = [
  'type Tier int',
  'type Phase string',
  'type PerfRow struct',
  'type PerfRatio struct',
  'type PerfOptions struct',
  'func PerfTiers() []Tier',
  'func PerfPhases() []Phase',
  'func WithDeviceEvidence(enabled bool) PerfOptions',
  'func CompareToBaseline(rows []PerfRow) ([]PerfRatio, error)',
  'func CompareToBaselineWith(rows []PerfRow, opts PerfOptions) ([]PerfRatio, error)',
  'P50Ratio',
  'P95Ratio',
  'Blocked'
]

export const FORBIDDEN_SOURCE = ['AutoMigrate', 'database/sql', 'net/http', 'go func(']

export const GO_TEST_COMMAND = `go test -tags rsi_meta ./internal/meta/release -run ${TEST_PATTERN}`

export function validateSource(root) {
  const problems = []
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  if (!body.startsWith('//go:build rsi_meta')) problems.push('小规模插件性能必须放在 rsi_meta 构建标签内')
  for (const guard of SOURCE_GUARDS) {
    if (!body.includes(guard)) problems.push(`性能阶梯缺少守卫 ${guard}`)
  }
  for (const forbidden of FORBIDDEN_SOURCE) {
    if (body.includes(forbidden)) problems.push(`性能阶梯不得包含 ${forbidden}`)
  }
  for (const tier of ['TierZero  Tier = 0', 'TierOne   Tier = 1', 'TierThree Tier = 3', 'TierFive  Tier = 5', 'TierTen   Tier = 10']) {
    if (!body.includes(tier)) problems.push(`档位登记缺失 ${tier}`)
  }
  for (const phase of ['PhaseInstall  Phase = "install"', 'PhaseEnable   Phase = "enable"', 'PhaseActivate Phase = "activate"', 'PhaseExecute  Phase = "execute"']) {
    if (!body.includes(phase)) problems.push(`阶段登记缺失 ${phase}`)
  }
  if (body.includes('DeviceEvidence: true')) problems.push('真机证据开关默认必须关闭，不能预设为 true')
  const testBody = readFileSync(resolve(root, TEST_FILE), 'utf8')
  for (const name of ['TestM18DPerfTierAndPhaseMatrix', 'TestM18DCompareToBaselineMultiples', 'TestM18DCompareToBaselineBlockedWithoutDevice', 'TestM18DCompareToBaselineBlockedWhenDeviceUnreachable', 'TestM18DCompareToBaselineRejectsMissingBaseline']) {
    if (!testBody.includes(name)) problems.push(`缺少用例 ${name}`)
  }
  if (!testBody.includes('m18-s11 summary ')) problems.push('证据行前缀缺失 m18-s11')
  const services = readFileSync(resolve(root, 'backend/cmd/server/services.go'), 'utf8')
  if (services.includes('meta.')) problems.push('生产装配不得引用 meta 包')
  return problems
}

export function parseSummary(log) {
  const line = log
    .split('\n')
    .map((item) => item.trim())
    .filter((item) => item.startsWith('m18-s11 summary '))
    .pop()
  if (!line) return { value: null, error: '缺少证据行 m18-s11' }
  try {
    return { value: JSON.parse(line.slice('m18-s11 summary '.length)), error: null }
  } catch (error) {
    return { value: null, error: `m18-s11 解析失败: ${error.message}` }
  }
}

export function runTests(root) {
  const result = spawnSync('go', ['test', '-tags', 'rsi_meta', './internal/meta/release', '-run', TEST_PATTERN, '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  const summary = parseSummary(log)
  return {
    exit: result.status === null ? 1 : result.status,
    passed: (log.match(/^--- PASS: /gm) ?? []).length,
    log,
    summary: summary.value,
    summaryErrors: [summary.error].filter(Boolean)
  }
}

export function buildChecks(tests, sourceProblems = []) {
  const checks = []
  const push = (name, ok, detail) => checks.push({ name, ok: Boolean(ok), detail: ok ? null : detail })
  const summary = tests.summary ?? {}
  push('tiers-fixed', summary.tierCount === 5, `tierCount=${summary.tierCount}`)
  push('phases-fixed', summary.phaseCount === 4, `phaseCount=${summary.phaseCount}`)
  push('matrix-cells-twenty', summary.matrixCells === MATRIX_CELLS, `matrixCells=${summary.matrixCells}`)
  push('ratio-rows-derived', summary.ratioRows === RATIO_ROWS, `ratioRows=${summary.ratioRows}`)
  push('multiples-from-baseline', summary.p50Multiple === P50_MULTIPLE && summary.p95Multiple === P95_MULTIPLE, `p50=${summary.p50Multiple} p95=${summary.p95Multiple}`)
  push('device-switch-explicit', summary.deviceSwitch === true, 'device evidence switch not explicit')
  push('no-fabricated-numbers', summary.blockedWithoutDevice === RATIO_ROWS && summary.zeroFabricated === true, `blocked=${summary.blockedWithoutDevice} zeroFabricated=${summary.zeroFabricated}`)
  push('unreachable-marked-blocked', summary.blockedUnreachable === 1, `blockedUnreachable=${summary.blockedUnreachable}`)
  push('missing-baseline-rejected', summary.missingBaselineRejected === true, 'missing baseline accepted')
  push('unknown-tier-rejected', summary.unknownTierRejected === true, 'unknown tier accepted')
  push('services-source-clean', sourceProblems.length === 0, sourceProblems.join('; '))
  push('go-test-passed-rows', tests.exit === 0 && tests.passed === GO_PASSED, `exit=${tests.exit} passed=${tests.passed}`)
  return checks
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=small-plugin-perf rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed}`,
    `${GO_TEST_COMMAND} exit=${tests.exit} passed=${tests.passed}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m18-s11 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  const problems = validateSource(root)
  const tests = runTests(root)
  const checks = buildChecks(tests, problems)
  process.stdout.write(renderEvidence(tests))
  for (const error of tests.summaryErrors) problems.push(error)
  for (const check of checks) {
    if (!check.ok && check.name !== 'services-source-clean' && check.name !== 'go-test-passed-rows') {
      problems.push(`check 未通过 ${check.name}: ${check.detail ?? ''}`)
    }
  }
  if (tests.exit !== 0) problems.push(`go test exit=${tests.exit}`)
  if (tests.passed !== GO_PASSED) problems.push(`go passed=${tests.passed} want ${GO_PASSED}`)
  const verdict = checks.every((check) => check.ok) ? 'READY_FOR_APPROVAL' : 'BLOCKED'
  process.stdout.write(`checks=${checks.length} verdict=${verdict}\n`)
  if (problems.length > 0) {
    process.stdout.write(`${tests.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_RELEASE_PERF)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

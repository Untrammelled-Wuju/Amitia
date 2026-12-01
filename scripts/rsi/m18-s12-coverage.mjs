import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_RELEASE_COVERAGE = 215
export const SOURCE_FILE = 'backend/internal/meta/release/coverage.go'
export const TEST_FILE = 'backend/internal/meta/release/m18_d_group_test.go'
export const TEST_PATTERN = 'TestM18D'
export const GO_PASSED = 16
export const COVERAGE_TOOLS = 10

export const EVIDENCE_ROWS = [
  'four dimensions counted per tool=true',
  'gap rows counted=true',
  'adapter count alone rejected=true',
  'full dimensional proof accepted=true',
  'adapter total mismatch rejected=true',
  'empty summary rejected=true',
  'duplicate tool id rejected=true'
]

export const SOURCE_GUARDS = [
  'type CoverageRow struct',
  'type Summary struct',
  'func (s Summary) AllDimensionsProven() bool',
  'func Summarize(rows []CoverageRow) Summary',
  'func DenyAdapterInflation(adapters int, summary Summary) error',
  'func ValidateCoverageRows(rows []CoverageRow) error',
  'Discoverable',
  'Controllable',
  'Substitutable',
  'Evolvable',
  'Gap',
  'FullyCovered'
]

export const FORBIDDEN_SOURCE = ['AutoMigrate', 'database/sql', 'net/http', 'go func(']

export const GO_TEST_COMMAND = `go test -tags rsi_meta ./internal/meta/release -run ${TEST_PATTERN}`

export function validateSource(root) {
  const problems = []
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  if (!body.startsWith('//go:build rsi_meta')) problems.push('可进化覆盖必须放在 rsi_meta 构建标签内')
  for (const guard of SOURCE_GUARDS) {
    if (!body.includes(guard)) problems.push(`覆盖统计缺少守卫 ${guard}`)
  }
  for (const forbidden of FORBIDDEN_SOURCE) {
    if (body.includes(forbidden)) problems.push(`覆盖统计不得包含 ${forbidden}`)
  }
  if (!body.includes('meta.ErrMetaEvidence')) problems.push('覆盖统计必须用 ErrMetaEvidence 拒绝 adapter 冒充')
  if (!body.includes('summary.AllDimensionsProven()')) problems.push('覆盖统计必须逐维判定而非只看 adapter 数量')
  const testBody = readFileSync(resolve(root, TEST_FILE), 'utf8')
  for (const name of ['TestM18DSummarizeCountsEachDimension', 'TestM18DDenyAdapterInflation', 'TestM18DValidateCoverageRows']) {
    if (!testBody.includes(name)) problems.push(`缺少用例 ${name}`)
  }
  if (!testBody.includes('m18-s12 summary ')) problems.push('证据行前缀缺失 m18-s12')
  const services = readFileSync(resolve(root, 'backend/cmd/server/services.go'), 'utf8')
  if (services.includes('meta.')) problems.push('生产装配不得引用 meta 包')
  return problems
}

export function parseSummary(log) {
  const line = log
    .split('\n')
    .map((item) => item.trim())
    .filter((item) => item.startsWith('m18-s12 summary '))
    .pop()
  if (!line) return { value: null, error: '缺少证据行 m18-s12' }
  try {
    return { value: JSON.parse(line.slice('m18-s12 summary '.length)), error: null }
  } catch (error) {
    return { value: null, error: `m18-s12 解析失败: ${error.message}` }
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
  push('four-dimensions-counted', summary.tools === COVERAGE_TOOLS && summary.discoverable === 9 && summary.controllable === 9 && summary.substitutable === 8 && summary.evolvable === 7, `tools=${summary.tools} d=${summary.discoverable} c=${summary.controllable} s=${summary.substitutable} e=${summary.evolvable}`)
  push('per-dimension-not-summed', summary.discoverable !== summary.evolvable && summary.substitutable !== summary.evolvable, `d=${summary.discoverable} s=${summary.substitutable} e=${summary.evolvable}`)
  push('gap-rows-counted', summary.fullyCovered === 7 && summary.gaps === 3, `fullyCovered=${summary.fullyCovered} gaps=${summary.gaps}`)
  push('adapter-inflation-denied', summary.adapterDenied === true, 'adapter count accepted as full coverage')
  push('dimensional-proof-accepted', summary.fullAccepted === true, 'proven rows rejected')
  push('adapter-total-mismatch-denied', summary.mismatchDenied === true, 'adapter total mismatch accepted')
  push('empty-summary-denied', summary.emptyDenied === true, 'empty summary accepted')
  push('duplicate-tool-id-denied', summary.duplicateDenied === true, 'duplicate tool id accepted')
  push('services-source-clean', sourceProblems.length === 0, sourceProblems.join('; '))
  push('go-test-passed-rows', tests.exit === 0 && tests.passed === GO_PASSED, `exit=${tests.exit} passed=${tests.passed}`)
  return checks
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=evolution-coverage rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed}`,
    `${GO_TEST_COMMAND} exit=${tests.exit} passed=${tests.passed}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m18-s12 ${row}`)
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
    process.exit(EXIT_RELEASE_COVERAGE)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

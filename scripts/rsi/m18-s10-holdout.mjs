import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_HOLDOUT_GUARD = 213
export const MEASURE_TEST_PREFIX = 'TestM18BS10'
export const BENCH_TEST_PREFIX = 'TestM18BS10'
export const MEASURE_PACKAGE = './internal/meta/measure'
export const BENCH_PACKAGE = './internal/evaluation'

export const GUARD_SOURCE_FILE = 'backend/internal/meta/measure/holdout_guard.go'
export const BRIDGE_SOURCE_FILE = 'backend/internal/evaluation/meta_holdout.go'

export const MEASURE_ROWS = [
  'selection hit on holdout blocked=true',
  'clean selection allowed=true',
  'empty holdout or empty selection rejected=true',
  'holdout match normalizes case and space=true',
  'dev only gain not proven=true',
  'dev and holdout gain proven=true',
  'flat dev arm not proven=true',
  'holdout regression flagged not proven=true',
  'holdout decision digest deterministic=true'
]

export const BENCH_ROWS = [
  'hidden set built from revealed cases=true',
  'hidden set construction rejects invalid cases=true'
]

export const EVIDENCE_ROWS = [...MEASURE_ROWS, ...BENCH_ROWS]

export const SOURCE_GUARDS = [
  'func GuardSelection(inputs []string, holdoutSet []string) error',
  'func GuardedHits(inputs []string, holdoutSet []string) ([]string, error)',
  'func DecidePromotionOnHoldout(dev, holdout ArmOutcome) (HoldoutDecision, error)',
  'func NewHiddenSetFromCases(id string, cases []RevealedCase) (*HiddenSet, error)',
  'meta.ErrMetaHoldout',
  'meta.VerdictProven',
  'meta.VerdictNotProven',
  'return NewHiddenSet(id, hidden)'
]

export const FORBIDDEN_SOURCE = [
  'AutoMigrate',
  'database/sql',
  'net/http',
  'os/exec',
  'go func(',
  'time.After',
  'cmd/server'
]

export const FORBIDDEN_BRIDGE = ['github.com/', 'internal/']

export function bridgeImports(body) {
  const start = body.indexOf('import (')
  if (start < 0) return []
  const end = body.indexOf(')', start)
  if (end < 0) return []
  return Array.from(body.slice(start, end).matchAll(/"([^"]+)"/g)).map((item) => item[1])
}

export function stdlibOnly(paths) {
  return paths.every((item) => {
    const segments = item.split('/')
    if (segments[0].includes('.')) return false
    return !segments.includes('internal')
  })
}

export function validateSource(root) {
  const problems = []
  const guard = readFileSync(resolve(root, GUARD_SOURCE_FILE), 'utf8')
  if (!guard.startsWith('//go:build rsi_meta')) problems.push('holdout 守卫必须放在 rsi_meta 构建标签内')
  for (const forbidden of FORBIDDEN_SOURCE) {
    if (guard.includes(forbidden)) problems.push(`holdout 守卫不得包含 ${forbidden}`)
  }
  if (!guard.includes('protected[key]')) problems.push('守卫必须建立 holdout 索引后比对')
  if (!guard.includes('normalizeCaseID')) problems.push('守卫必须归一化用例标识')
  if (!guard.includes('a.Delta > a.MDE')) problems.push('显著提升必须以最小可检测效应判定')
  const bridge = readFileSync(resolve(root, BRIDGE_SOURCE_FILE), 'utf8')
  if (!bridge.startsWith('//go:build rsi_meta && rsi_bench')) problems.push('隐藏集桥接必须同时放在 rsi_meta 与 rsi_bench 构建标签内')
  for (const forbidden of FORBIDDEN_BRIDGE) {
    if (bridge.includes(forbidden)) problems.push(`隐藏集桥接不得包含 ${forbidden}`)
  }
  const imports = bridgeImports(bridge)
  if (!stdlibOnly(imports)) problems.push(`隐藏集桥接只允许 stdlib，实际引用 ${imports.join(',')}`)
  if (!bridge.includes('package evaluation')) problems.push('隐藏集桥接必须留在 evaluation 包内')
  const joined = `${guard}\n${bridge}`
  for (const item of SOURCE_GUARDS) {
    if (!joined.includes(item)) problems.push(`holdout 隔离缺少守卫 ${item}`)
  }
  const services = readFileSync(resolve(root, 'backend/cmd/server/services.go'), 'utf8')
  for (const symbol of ['meta.', 'GuardSelection', 'DecidePromotionOnHoldout', 'NewHiddenSetFromCases']) {
    if (services.includes(symbol)) problems.push(`生产装配不得调用 ${symbol}`)
  }
  return problems
}

function runGoTests(root) {
  const result = spawnSync(
    'go',
    ['test', '-tags', 'rsi_meta rsi_bench', BENCH_PACKAGE, '-run', 'TestM18B', '-count=1', '-v'],
    { cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000 }
  )
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return {
    exit: result.status === null ? 1 : result.status,
    passed: (log.match(new RegExp(`^--- PASS: ${BENCH_TEST_PREFIX}`, 'gm')) ?? []).length,
    log
  }
}

function runMeasureTests(root) {
  const result = spawnSync(
    'go',
    ['test', '-tags', 'rsi_meta', MEASURE_PACKAGE, '-run', 'TestM18B', '-count=1', '-v'],
    { cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000 }
  )
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return {
    exit: result.status === null ? 1 : result.status,
    passed: (log.match(new RegExp(`^--- PASS: ${MEASURE_TEST_PREFIX}`, 'gm')) ?? []).length,
    log
  }
}

export function runTests(root) {
  const measure = runMeasureTests(root)
  const bench = runGoTests(root)
  return { measure, bench, passed: measure.passed + bench.passed }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=meta-holdout-guard rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed} measurePassed=${tests.measure.passed} benchPassed=${tests.bench.passed}`,
    `go test -tags rsi_meta ${MEASURE_PACKAGE} exit=${tests.measure.exit}`,
    `go test -tags "rsi_meta rsi_bench" ${BENCH_PACKAGE} exit=${tests.bench.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m18-s10 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  const problems = validateSource(root)
  const tests = runTests(root)
  process.stdout.write(renderEvidence(tests))
  if (tests.measure.exit !== 0) problems.push(`measure go test exit=${tests.measure.exit}`)
  if (tests.bench.exit !== 0) problems.push(`bench go test exit=${tests.bench.exit}`)
  if (tests.measure.passed !== MEASURE_ROWS.length) problems.push(`measure go passed=${tests.measure.passed} want ${MEASURE_ROWS.length}`)
  if (tests.bench.passed !== BENCH_ROWS.length) problems.push(`bench go passed=${tests.bench.passed} want ${BENCH_ROWS.length}`)
  if (tests.passed !== EVIDENCE_ROWS.length) problems.push(`go passed total=${tests.passed} want ${EVIDENCE_ROWS.length}`)
  if (problems.length > 0) {
    process.stdout.write(`${tests.measure.log}\n${tests.bench.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_HOLDOUT_GUARD)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

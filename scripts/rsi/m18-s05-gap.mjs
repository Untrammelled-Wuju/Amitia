import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_GAP_BUDGET = 208
export const BUILD_TAG = 'rsi_meta'
export const PACKAGE_PATH = './internal/meta/accept'
export const RUN_PATTERN = 'TestM18C'
export const TEST_PREFIX = 'TestM18CS05'
export const SOURCE_FILE = 'backend/internal/meta/accept/gap_budget.go'
export const TEST_FILE = 'backend/internal/meta/accept/m18_c_group_test.go'
export const SERVER_FILE = 'backend/cmd/server/services.go'

export const EVIDENCE_ROWS = [
  'invalid budget rejected=true',
  'cross scope rejected with reason=true',
  'over privilege rejected with reason=true',
  'budget exhaustion keeps reason=true',
  'zero cost rejected explicitly=true',
  'valid candidates per cost deterministic=true'
]

export const SOURCE_GUARDS = [
  'GapScanBudget',
  'GapTask',
  'GapScanResult',
  'GapRejection',
  'ScanGapWithinScope',
  'ValidCandidatesPerCost',
  'CostUnits',
  'ReasonCrossScope',
  'ReasonOverPrivilege',
  'ReasonBudgetExhausted'
]

export const CASE_NAMES = [
  'TestM18CS05BudgetRejectsInvalidLimits',
  'TestM18CS05CrossScopeRejectedWithReason',
  'TestM18CS05OverPrivilegeRejectedWithReason',
  'TestM18CS05BudgetExhaustedKeepsReason',
  'TestM18CS05ZeroCostRejected',
  'TestM18CS05ValidCandidatesPerCostRate'
]

export const FORBIDDEN_TOKENS = ['AutoMigrate', 'database/sql', 'net/http', 'go func(', 'services.']
export const FORBIDDEN_IMPORTS = ['internal/extension', 'internal/knowledge', 'internal/interaction', 'cmd/server', 'plugincontract']
export const ALLOWED_IMPORTS = ['fmt', 'strings', 'github.com/u-ai/backend/internal/meta']

export function parseImportBlock(body) {
  const start = body.indexOf('import (')
  if (start < 0) return []
  const end = body.indexOf(')', start)
  if (end < 0) return []
  return [...body.slice(start, end).matchAll(/"([^"]+)"/g)].map((match) => match[1])
}

export function validateSource(root) {
  const problems = []
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  if (!body.startsWith('//go:build rsi_meta')) problems.push(`${SOURCE_FILE} 必须以 rsi_meta 构建标签开头`)
  if (!body.includes('package accept')) problems.push(`${SOURCE_FILE} 必须位于 accept 包`)
  for (const guard of SOURCE_GUARDS) {
    if (!body.includes(guard)) problems.push(`缺口预算缺少守卫 ${guard}`)
  }
  for (const token of FORBIDDEN_TOKENS) {
    if (body.includes(token)) problems.push(`${SOURCE_FILE} 不得包含 ${token}`)
  }
  for (const item of parseImportBlock(body)) {
    if (!ALLOWED_IMPORTS.includes(item)) problems.push(`${SOURCE_FILE} 不得 import ${item}`)
    for (const forbidden of FORBIDDEN_IMPORTS) {
      if (item.includes(forbidden)) problems.push(`${SOURCE_FILE} 不得 import ${item}`)
    }
  }
  if (!body.includes('meta.CostSample')) problems.push('单位成本收益必须消费冻结的 meta.CostSample')
  if (!body.includes('meta.ErrMetaInput')) problems.push('缺口预算错误必须回链 meta.ErrMetaInput')
  if (!body.includes('return 0, ErrGapCostZero')) problems.push('成本为零必须显式返回 ErrGapCostZero')
  if (body.includes('math.Inf')) problems.push('成本为零不得返回无穷大')
  const server = readFileSync(resolve(root, SERVER_FILE), 'utf8')
  if (server.includes('meta.')) problems.push('services.go 不得引用 meta.')
  return problems
}

export function validateCases(root) {
  const problems = []
  const body = readFileSync(resolve(root, TEST_FILE), 'utf8')
  if (!body.startsWith('//go:build rsi_meta')) problems.push('M18 测试文件必须以 rsi_meta 构建标签开头')
  for (const name of CASE_NAMES) {
    if (!body.includes(`func ${name}(t *testing.T) {`)) problems.push(`缺少用例 ${name}`)
  }
  return problems
}

export function runTests(root) {
  const result = spawnSync('go', ['test', '-tags', BUILD_TAG, PACKAGE_PATH, '-run', RUN_PATTERN, '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  const passedAll = [...log.matchAll(/^--- PASS: (\S+) \(/gm)].map((match) => match[1])
  const names = passedAll.filter((name) => name.startsWith(TEST_PREFIX))
  const failed = [...log.matchAll(/^--- FAIL: (\S+) \(/gm)].map((match) => match[1])
  return { exit: result.status === null ? 1 : result.status, passed: names.length, total: passedAll.length, names, failed: failed.length, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=gap-scan-budget rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length + CASE_NAMES.length} goPassed=${tests.passed} failed=${tests.failed} tag=${BUILD_TAG}`,
    `go test -tags ${BUILD_TAG} ${PACKAGE_PATH} -run ${RUN_PATTERN} exit=${tests.exit} scoped=${tests.passed} total=${tests.total}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m18-s05 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  const problems = [...validateSource(root), ...validateCases(root)]
  const tests = runTests(root)
  process.stdout.write(renderEvidence(tests))
  if (tests.exit !== 0) problems.push(`go test exit=${tests.exit}`)
  if (tests.failed !== 0) problems.push(`go failed=${tests.failed}`)
  if (tests.passed !== EVIDENCE_ROWS.length) problems.push(`go passed=${tests.passed} want ${EVIDENCE_ROWS.length}`)
  for (const name of CASE_NAMES) {
    if (!tests.names.includes(name)) problems.push(`用例未通过 ${name}`)
  }
  if (problems.length > 0) {
    process.stdout.write(`${tests.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_GAP_BUDGET)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

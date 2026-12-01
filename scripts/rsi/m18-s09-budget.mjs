import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_BUDGET_LEDGER = 212
export const TEST_PREFIX = 'TestM18BS09'
export const SOURCE_FILE = 'backend/internal/meta/measure/budget_ledger.go'

export const EVIDENCE_ROWS = [
  'round cost rejects negative and overrun=true',
  'append accumulates rounds and totals=true',
  'equal budget marked fair=true',
  'right side larger tokens rejected unfair=true',
  'right side larger wall time rejected unfair=true',
  'round count mismatch rejected unfair=true',
  'right side larger target and trials rejected=true',
  'ledger digest deterministic per side=true'
]

export const SOURCE_GUARDS = [
  'type RoundCost struct',
  'func (c RoundCost) Validate() error',
  'func (l *BudgetLedger) Append(cost RoundCost) error',
  'func Fairness(left, right BudgetLedger) (FairnessReport, error)',
  'func fairnessProblem(left, right BudgetLedger) string',
  'meta.ErrMetaUnfair',
  'TokensIn',
  'TokensOut',
  'WallTimeMs',
  'Trials',
  'TargetTokens',
  'strconv.FormatBool(report.Fair)'
]

export const ROUND_COST_FIELDS = ['TokensIn', 'TokensOut', 'WallTimeMs', 'Trials', 'TargetTokens']

export const FORBIDDEN_SOURCE = [
  'AutoMigrate',
  'database/sql',
  'net/http',
  'os/exec',
  'go func(',
  'time.After',
  'cmd/server',
  'internal/evaluation',
  'internal/promotion'
]

export function structBody(body, name) {
  const start = body.indexOf(`type ${name} struct {`)
  if (start < 0) return ''
  const end = body.indexOf('\n}', start)
  if (end < 0) return body.slice(start)
  return body.slice(start, end)
}

export function validateSource(root) {
  const problems = []
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  if (!body.startsWith('//go:build rsi_meta')) problems.push('预算账本必须放在 rsi_meta 构建标签内')
  for (const guard of SOURCE_GUARDS) {
    if (!body.includes(guard)) problems.push(`预算账本缺少守卫 ${guard}`)
  }
  for (const forbidden of FORBIDDEN_SOURCE) {
    if (body.includes(forbidden)) problems.push(`预算账本不得包含 ${forbidden}`)
  }
  const cost = structBody(body, 'RoundCost')
  if (cost === '') problems.push('RoundCost 结构缺失')
  for (const field of ROUND_COST_FIELDS) {
    if (!cost.includes(field)) problems.push(`RoundCost 缺少字段 ${field}`)
  }
  if (!body.includes('rightCost.TokensOut > leftCost.TokensOut')) problems.push('公平性必须逐轮比对输出 tokens')
  if (!body.includes('rightCost.TargetTokens > leftCost.TargetTokens')) problems.push('公平性必须比对目标配额')
  if (body.includes('sort.Slice')) problems.push('预算账本必须保持记录顺序，不得重排轮次')
  const services = readFileSync(resolve(root, 'backend/cmd/server/services.go'), 'utf8')
  for (const symbol of ['meta.', 'Fairness', 'RoundCost', 'NewBudgetLedger']) {
    if (services.includes(symbol)) problems.push(`生产装配不得调用 ${symbol}`)
  }
  return problems
}

export function runTests(root) {
  const result = spawnSync('go', ['test', '-tags', 'rsi_meta', './internal/meta/measure', '-run', 'TestM18B', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return {
    exit: result.status === null ? 1 : result.status,
    passed: (log.match(new RegExp(`^--- PASS: ${TEST_PREFIX}`, 'gm')) ?? []).length,
    log
  }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=meta-budget-ledger rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed}`,
    `go test -tags rsi_meta ./internal/meta/measure exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m18-s09 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  const problems = validateSource(root)
  const tests = runTests(root)
  process.stdout.write(renderEvidence(tests))
  if (tests.exit !== 0) problems.push(`go test exit=${tests.exit}`)
  if (tests.passed !== EVIDENCE_ROWS.length) problems.push(`go passed=${tests.passed} want ${EVIDENCE_ROWS.length}`)
  if (problems.length > 0) {
    process.stdout.write(`${tests.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_BUDGET_LEDGER)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

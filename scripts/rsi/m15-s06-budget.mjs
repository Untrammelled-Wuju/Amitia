import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_EVOLUTION_BUDGET = 174
export const SOURCE_FILE = 'backend/internal/interaction/evolution_budget.go'
export const SERVICE_FILE = 'backend/cmd/server/services.go'

export const EVIDENCE_ROWS = [
  'consume tracks remaining and attempts=true',
  'consume rejects overdraft=true',
  'invalid budget params rejected=true',
  'exhausted budget stops with deadline=true',
  'consecutive failures stop not retryable=true',
  'effect uncertain never retried=true',
  'attempt cap stops evolution=true',
  'stop decision rejects missing deadline=true'
]

export const SOURCE_GUARDS = [
  'EvolutionBudget',
  'MaxAttempts',
  'MaxConsecutiveFailures',
  'AutoAbandonAfter',
  'Consume',
  'ConsecutiveFailures',
  'DecideEvolutionBudgetStop',
  'StopDecision',
  'ErrEvolutionEffectUncertain'
]

export const FORBIDDEN_SOURCE = ['AutoMigrate', 'go func(', 'database/sql', 'services.']

export function validateSource(root) {
  const problems = []
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  if (!body.startsWith('//go:build rsi_evolve')) problems.push('进化预算必须放在 rsi_evolve 构建标签内')
  for (const guard of SOURCE_GUARDS) {
    if (!body.includes(guard)) problems.push(`进化预算缺少守卫 ${guard}`)
  }
  for (const forbidden of FORBIDDEN_SOURCE) {
    if (body.includes(forbidden)) problems.push(`进化预算不得包含 ${forbidden}`)
  }
  if (!body.includes('Deadline <= 0')) problems.push('停止决策必须拒绝无期限')
  if (!body.includes('Retryable: false')) problems.push('停止必须显式不可重试')
  const services = readFileSync(resolve(root, SERVICE_FILE), 'utf8')
  for (const symbol of ['DecideEvolutionBudgetStop', 'EvolutionBudget']) {
    if (services.includes(symbol)) problems.push(`生产装配不得调用 ${symbol}`)
  }
  return problems
}

export function runTests(root) {
  const result = spawnSync('go', ['test', '-tags', 'rsi_evolve', './internal/interaction', '-run', 'TestM15C06', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(/^--- PASS: /gm) ?? []).length, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=evolution-budget rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed}`,
    `go test -tags rsi_evolve ./internal/interaction exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m15-s06 ${row}`)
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
    process.exit(EXIT_EVOLUTION_BUDGET)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

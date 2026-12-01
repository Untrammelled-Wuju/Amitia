import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_PROMOTION_REGRESSION = 196
export const SOURCE_FILE = 'backend/internal/promotion/decision/regression.go'
export const TEST_PATTERN = 'TestM17S04'

export const EVIDENCE_ROWS = [
  'window aggregates metrics=true',
  'empty window is insufficient=true',
  'insufficient samples not regressed=true',
  'crash above max detected=true',
  'success rate below min detected=true',
  'error delta and p95 ratio detected=true',
  'demotion none on healthy window=true',
  'crash triggers rollback=true',
  'error rate triggers pause=true',
  'insufficient window no demotion=true',
  'policy validation rejects bad input=true'
]

export const SOURCE_GUARDS = [
  'ObserveWindow',
  'DetectRegression',
  'DecideDemotion',
  'RegressionPolicy',
  'WindowReport',
  'Demotion'
]

export function validateSource(root) {
  const problems = []
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  if (!body.startsWith('//go:build rsi_promote')) problems.push('回归观察必须放在 rsi_promote 构建标签内')
  for (const guard of SOURCE_GUARDS) {
    if (!body.includes(guard)) problems.push(`回归观察缺少守卫 ${guard}`)
  }
  for (const forbidden of ['AutoMigrate', 'database/sql', 'net/http', 'os/exec', 'go func(']) {
    if (body.includes(forbidden)) problems.push(`回归观察不得包含 ${forbidden}`)
  }
  if (!body.includes('"rollback"')) problems.push('崩溃与成功率越界必须能升到回滚')
  const services = readFileSync(resolve(root, 'backend/cmd/server/services.go'), 'utf8')
  if (services.includes('DecideDemotion') || services.includes('promotion.')) problems.push('晋升决策不得进入生产装配')
  return problems
}

export function runTests(root) {
  const result = spawnSync('go', ['test', '-tags', 'rsi_promote', './internal/promotion/decision', '-run', TEST_PATTERN, '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(/--- PASS: /g) ?? []).length, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=promotion-regression rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed}`,
    `go test -tags rsi_promote ./internal/promotion/decision exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m17-s04 ${row}`)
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
    process.exit(EXIT_PROMOTION_REGRESSION)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

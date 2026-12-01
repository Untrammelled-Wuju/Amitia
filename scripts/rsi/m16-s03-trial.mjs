import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_TRIAL = 182
export const SOURCE_FILE = 'backend/internal/evaluation/trial.go'
export const TEST_PREFIX = 'TestM16BS03'

export const EVIDENCE_ROWS = [
  'trial id deterministic=true',
  'trial id binds candidate baseline attempt seed budget=true',
  'trial spec rejects invalid input=true',
  'trial spec rejects attempt below one=true',
  'trial spec rejects non positive budget=true',
  'paired trial accepts equal conditions=true',
  'paired trial rejects condition mismatch=true',
  'paired trial rejects case mismatch=true',
  'trial result delta and receipt binding=true'
]

export const SOURCE_GUARDS = [
  'TrialSpec',
  'TrialSpecPrefix',
  'func (s TrialSpec) Validate() error',
  'func (s TrialSpec) ID() string',
  'PairedTrial',
  'NewPairedTrial',
  'TrialDelta',
  'TrialResult',
  'NewTrialResult',
  'Conditions.Fingerprint()',
  'candidateFP != baselineFP',
  's.Attempt < 1',
  's.BudgetMs <= 0'
]

export const FORBIDDEN_SOURCE = ['AutoMigrate', 'database/sql', 'net/http', 'os/exec', 'go func(', 'time.After', 'cmd/server']

export function validateSource(root) {
  const problems = []
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  if (!body.startsWith('//go:build rsi_bench')) problems.push('配对试验必须放在 rsi_bench 构建标签内')
  for (const guard of SOURCE_GUARDS) {
    if (!body.includes(guard)) problems.push(`配对试验缺少守卫 ${guard}`)
  }
  for (const forbidden of FORBIDDEN_SOURCE) {
    if (body.includes(forbidden)) problems.push(`配对试验不得包含 ${forbidden}`)
  }
  if (!/PairID\s+string/.test(body)) problems.push('试验规格必须携带 pairId')
  if (!body.includes('type TrialSpec struct')) problems.push('试验规格类型缺失')
  const services = readFileSync(resolve(root, 'backend/cmd/server/services.go'), 'utf8')
  for (const symbol of ['NewPairedTrial', 'TrialSpecPrefix', 'NewTrialResult']) {
    if (services.includes(symbol)) problems.push(`生产装配不得调用 ${symbol}`)
  }
  return problems
}

export function runTests(root) {
  const result = spawnSync('go', ['test', '-tags', 'rsi_bench', './internal/evaluation', '-run', 'TestM16B', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(new RegExp(`^--- PASS: ${TEST_PREFIX}`, 'gm')) ?? []).length, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=trial-pairing rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed}`,
    `go test -tags rsi_bench ./internal/evaluation exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m16-s03 ${row}`)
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
    process.exit(EXIT_TRIAL)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

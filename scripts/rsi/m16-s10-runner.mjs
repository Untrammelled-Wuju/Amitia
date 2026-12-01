import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_RUNNER = 189
export const SOURCE_FILE = 'backend/internal/evaluation/runner.go'
export const TEST_PREFIX = 'TestM16BS10'

export const EVIDENCE_ROWS = [
  'runner executes cases serially=true',
  'runner result bound to suite=true',
  'runner case error isolated=true',
  'runner budget exhaustion reported=true',
  'runner context timeout reported=true',
  'runner rejects condition mismatch=true',
  'runner rejects invalid input=true'
]

export const SOURCE_GUARDS = [
  'type IsolatedRunner struct',
  'func (r IsolatedRunner) Run(ctx context.Context, spec TrialSpec) (TrialResult, error)',
  'context.WithTimeout',
  'ErrRunnerBudget',
  'ErrRunnerTimeout',
  'ErrIsolatedRunner',
  'runnerCaseErrorState',
  'runnerCaseIDs',
  'for _, caseID := range ids',
  'caseErr != nil'
]

export const FORBIDDEN_SOURCE = ['AutoMigrate', 'database/sql', 'net/http', 'os/exec', 'go func(', 'time.After', 'sync.WaitGroup', 'errgroup', 'cmd/server']

export function validateSource(root) {
  const problems = []
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  if (!body.startsWith('//go:build rsi_bench')) problems.push('隔离 Runner 必须放在 rsi_bench 构建标签内')
  for (const guard of SOURCE_GUARDS) {
    if (!body.includes(guard)) problems.push(`隔离 Runner 缺少守卫 ${guard}`)
  }
  for (const forbidden of FORBIDDEN_SOURCE) {
    if (body.includes(forbidden)) problems.push(`隔离 Runner 不得包含 ${forbidden}`)
  }
  if (!body.includes('elapsed.Milliseconds()')) problems.push('收据必须记录墙钟耗时')
  if (body.includes('go func') || body.includes('time.After')) problems.push('隔离 Runner 不得并发或延迟唤醒')
  const services = readFileSync(resolve(root, 'backend/cmd/server/services.go'), 'utf8')
  for (const symbol of ['IsolatedRunner', 'ErrRunnerBudget', 'ErrRunnerTimeout']) {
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
    `invocation=isolated-runner rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed}`,
    `go test -tags rsi_bench ./internal/evaluation exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m16-s10 ${row}`)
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
    process.exit(EXIT_RUNNER)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

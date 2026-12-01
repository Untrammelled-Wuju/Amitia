import { spawnSync } from 'node:child_process'
import { readdirSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_META_TRACE = 205
export const PACKAGE_DIR = 'backend/internal/meta/policy'
export const SOURCE_FILE = `${PACKAGE_DIR}/search_trace.go`
export const STEP_TOKEN = 'TestM18AS02'
export const GO_TEST_ARGS = [
  'test',
  '-tags',
  'rsi_meta',
  './internal/meta/policy',
  '-run',
  'TestM18A',
  '-count=1',
  '-v'
]

export const EVIDENCE_ROWS = [
  'trace digest deterministic=true',
  'trace rejects invalid shape=true',
  'replay keeps failure cost and branches=true',
  'replay honors budgets and early stop=true'
]

export const SOURCE_GUARDS = [
  'SearchNode',
  'SearchTrace',
  'TraceDigest',
  'ReplayTrace',
  'ReplayStep',
  'ReplayReport',
  'FailureReason',
  'Unexplored'
]

export const FORBIDDEN_TOKENS = ['AutoMigrate', 'database/sql', 'net/http', 'go func(', 'make(chan', 'time.After(']

export function packageSources(root) {
  const dir = resolve(root, PACKAGE_DIR)
  return readdirSync(dir)
    .filter((name) => name.endsWith('.go'))
    .map((name) => ({ name, body: readFileSync(resolve(dir, name), 'utf8') }))
}

export function countStepPassed(log, token) {
  return (log.match(new RegExp(`--- PASS: ${token}`, 'g')) ?? []).length
}

export function validateSource(root) {
  const problems = []
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  if (!body.startsWith('//go:build rsi_meta')) problems.push('搜索轨迹必须放在 rsi_meta 构建标签内')
  for (const guard of SOURCE_GUARDS) {
    if (!body.includes(guard)) problems.push(`搜索轨迹缺少守卫 ${guard}`)
  }
  for (const token of ['DecisionSkipFailed', 'DecisionStopBudget', 'DecisionStopEarly', 'CumulativeMicro']) {
    if (!body.includes(token)) problems.push(`搜索轨迹缺少保留项 ${token}`)
  }
  for (const source of packageSources(root)) {
    for (const token of FORBIDDEN_TOKENS) {
      if (source.body.includes(token)) problems.push(`${source.name} 不得包含 ${token}`)
    }
    if (source.body.includes('internal/interaction')) problems.push(`${source.name} 不得耦合 interaction 包`)
  }
  const services = readFileSync(resolve(root, 'backend/cmd/server/services.go'), 'utf8')
  if (services.includes('meta.')) problems.push('生产装配不得引用 meta 包')
  if (services.includes('PlanMetaSearch')) problems.push('元搜索不得进入生产装配')
  return problems
}

export function runTests(root) {
  const result = spawnSync('go', GO_TEST_ARGS, {
    cwd: resolve(root, 'backend'),
    env: cleanEnv(),
    encoding: 'utf8',
    timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return {
    exit: result.status === null ? 1 : result.status,
    passed: countStepPassed(log, STEP_TOKEN),
    total: (log.match(/--- PASS: /g) ?? []).length,
    log
  }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=meta-trace rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed} goTotal=${tests.total}`,
    `go test -tags rsi_meta ./internal/meta/policy exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m18-s02 ${row}`)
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
    process.exit(EXIT_META_TRACE)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

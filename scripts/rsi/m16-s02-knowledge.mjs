import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_KNOWLEDGE_ADAPTER = 181
export const ADAPTER_FILE = 'backend/internal/knowledge/benchmark_eval_adapter.go'
export const BENCHMARK_FILE = 'backend/internal/knowledge/benchmark.go'
export const PRIMARY_PACKAGE = './internal/knowledge'
export const PRIMARY_PATTERN = 'TestM16CS02'
export const SECONDARY_PACKAGE = './internal/evaluation'
export const SECONDARY_PATTERN = 'TestM16C'
export const SECONDARY_PASSED = 11

export const EVIDENCE_ROWS = [
  'adapter runs without persistence=true',
  'adapter keeps skip trace=true',
  'domain vector matches summary=true',
  'adapter source guard clean=true',
  'adapter rejects invalid input=true'
]

export const SOURCE_GUARDS = [
  'RunBenchmarkForEvaluation',
  'DomainVector',
  'runRetrievalBenchmark',
  'benchmarkSearchFunc',
  'runtimeSettings',
  'BenchmarkResponse'
]

const FORBIDDEN_ADAPTER = ['RecordBenchmarkRun', 's.repo', 'AutoMigrate', 'database/sql', 'net/http']

export function validateSource(root) {
  const problems = []
  const adapter = readFileSync(resolve(root, ADAPTER_FILE), 'utf8')
  if (!adapter.startsWith('//go:build rsi_bench')) problems.push('评估适配器必须放在 rsi_bench 构建标签内')
  for (const guard of SOURCE_GUARDS) {
    if (!adapter.includes(guard)) problems.push(`评估适配器缺少守卫 ${guard}`)
  }
  for (const forbidden of FORBIDDEN_ADAPTER) {
    if (adapter.includes(forbidden)) problems.push(`评估适配器不得包含 ${forbidden}`)
  }
  if (adapter.includes('RunBenchmark(')) problems.push('评估适配器不得调用 service.RunBenchmark')
  const benchmark = readFileSync(resolve(root, BENCHMARK_FILE), 'utf8')
  if (!benchmark.includes('SkipTrace: true')) problems.push('基准检索必须保持 SkipTrace: true 字面量')
  const services = readFileSync(resolve(root, 'backend/cmd/server/services.go'), 'utf8')
  if (services.includes('RunBenchmarkForEvaluation')) problems.push('生产装配不得引用 RunBenchmarkForEvaluation')
  return problems
}

function runGo(root, pkg, pattern) {
  const result = spawnSync('go', ['test', '-tags', 'rsi_bench', pkg, '-run', pattern, '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(/^--- PASS: /gm) ?? []).length, log }
}

export function runTests(root) {
  const primary = runGo(root, PRIMARY_PACKAGE, PRIMARY_PATTERN)
  const secondary = runGo(root, SECONDARY_PACKAGE, SECONDARY_PATTERN)
  return {
    primary,
    secondary,
    exit: primary.exit !== 0 ? primary.exit : secondary.exit,
    passed: primary.passed + secondary.passed,
    log: `${primary.log}${secondary.log}`
  }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=knowledge-benchmark-adapter rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed}`,
    `go test -tags rsi_bench ${PRIMARY_PACKAGE} -run ${PRIMARY_PATTERN} exit=${tests.primary.exit} passed=${tests.primary.passed}`,
    `go test -tags rsi_bench ${SECONDARY_PACKAGE} -run ${SECONDARY_PATTERN} exit=${tests.secondary.exit} passed=${tests.secondary.passed}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m16-s02 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  const problems = validateSource(root)
  const tests = runTests(root)
  process.stdout.write(renderEvidence(tests))
  if (tests.primary.exit !== 0) problems.push(`knowledge go test exit=${tests.primary.exit}`)
  if (tests.secondary.exit !== 0) problems.push(`evaluation go test exit=${tests.secondary.exit}`)
  if (tests.primary.passed !== EVIDENCE_ROWS.length) problems.push(`knowledge passed=${tests.primary.passed} want ${EVIDENCE_ROWS.length}`)
  if (tests.secondary.passed !== SECONDARY_PASSED) problems.push(`evaluation passed=${tests.secondary.passed} want ${SECONDARY_PASSED}`)
  if (tests.passed !== EVIDENCE_ROWS.length + SECONDARY_PASSED) problems.push(`累计 passed=${tests.passed} want ${EVIDENCE_ROWS.length + SECONDARY_PASSED}`)
  if (problems.length > 0) {
    process.stdout.write(`${tests.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_KNOWLEDGE_ADAPTER)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

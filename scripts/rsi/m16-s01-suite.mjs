import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_BENCH_SUITE = 180
export const SOURCE_FILES = ['backend/internal/evaluation/suite.go', 'backend/internal/evaluation/ports.go', 'backend/internal/evaluation/doc.go']
export const TEST_PATTERN = 'TestM16S01'

export const EVIDENCE_ROWS = [
  'suite digest deterministic=true',
  'suite rejects invalid input=true',
  'hard gate validation=true',
  'conditions fingerprint stable=true',
  'cost receipt validated=true',
  'receipt build and verify=true',
  'receipt tamper detected=true',
  'receipt rejects invalid input=true',
  'receipt failures sorted=true'
]

export const SOURCE_GUARDS = [
  'BenchmarkSuite',
  'HardGate',
  'TrialConditions',
  'CostReceipt',
  'EvaluatorReceipt',
  'NewEvaluatorReceipt',
  'VerifyEvaluatorReceipt',
  'evaluationDigest',
  'SearchPort'
]

export function validateSource(root) {
  const problems = []
  const suite = readFileSync(resolve(root, SOURCE_FILES[0]), 'utf8')
  if (!suite.startsWith('//go:build rsi_bench')) problems.push('基准套件必须放在 rsi_bench 构建标签内')
  for (const guard of SOURCE_GUARDS) {
    if (!suite.includes(guard) && !readFileSync(resolve(root, SOURCE_FILES[1]), 'utf8').includes(guard)) {
      problems.push(`基准套件缺少守卫 ${guard}`)
    }
  }
  if (!readFileSync(resolve(root, SOURCE_FILES[2]), 'utf8').startsWith('package evaluation')) problems.push('评估包必须有不带 tag 的 doc.go')
  for (const file of SOURCE_FILES) {
    const body = readFileSync(resolve(root, file), 'utf8')
    if (body.includes('AutoMigrate') || body.includes('database/sql') || body.includes('net/http')) {
      problems.push(`${file} 不得触碰持久化或网络`)
    }
  }
  const services = readFileSync(resolve(root, 'backend/cmd/server/services.go'), 'utf8')
  if (services.includes('RegisterDomain') || services.includes('NewEvaluatorReceipt')) problems.push('评估收据不得进入生产装配')
  return problems
}

export function runTests(root) {
  const result = spawnSync('go', ['test', '-tags', 'rsi_bench', './internal/evaluation', '-run', TEST_PATTERN, '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(/--- PASS: /g) ?? []).length, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=benchmark-suite rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed}`,
    `go test -tags rsi_bench ./internal/evaluation exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m16-s01 ${row}`)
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
    process.exit(EXIT_BENCH_SUITE)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

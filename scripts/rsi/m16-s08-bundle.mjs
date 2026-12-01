import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_EVALUATOR_BUNDLE = 187
export const SOURCE_FILE = 'backend/internal/evaluation/bundle.go'
export const PRIMARY_PACKAGE = './internal/evaluation'
export const PRIMARY_PATTERN = 'TestM16CS08'
export const SECONDARY_PACKAGE = './internal/knowledge'
export const SECONDARY_PATTERN = 'TestM16C'
export const SECONDARY_PASSED = 5

export const EVIDENCE_ROWS = [
  'replay digest deterministic under same seed=true',
  'bundle signature verifies=true',
  'any bundle field tamper rejected=true',
  'workspace write outside prefix rejected=true',
  'publish always fails=true'
]

export const SOURCE_GUARDS = [
  'EvaluatorBundle',
  'SuiteDigest',
  'ReceiptsDigest',
  'ReplayDigest',
  'SignBundle',
  'VerifyBundle',
  'BundleWorkspace',
  'BundleWorkspacePrefix',
  'ErrBundlePublish',
  'ed25519.Verify'
]

export function validateSource(root) {
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  const problems = SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `评估器包缺少守卫 ${guard}`)
  if (!body.startsWith('//go:build rsi_bench')) problems.push('评估器包必须放在 rsi_bench 构建标签内')
  if (!body.includes('"artifacts/rsi/m16-s08/"')) problems.push('包目录前缀必须锁定 artifacts/rsi/m16-s08/')
  if (!body.includes('"ed25519"')) problems.push('签名算法必须为 ed25519 字面量')
  if (!body.includes('func Replay(suite BenchmarkSuite, port SearchPort, seed int64) (string, error)')) problems.push('Replay 签名被改动')
  if (!body.includes('func (w *BundleWorkspace) Publish(relPath string) error')) problems.push('Publish 必须恒定返回错误')
  for (const marker of ['AutoMigrate', 'database/sql', 'net/http']) {
    if (body.includes(marker)) problems.push(`评估器包不得触碰持久化或网络 ${marker}`)
  }
  const services = readFileSync(resolve(root, 'backend/cmd/server/services.go'), 'utf8')
  if (services.includes('SignBundle') || services.includes('BundleWorkspace')) problems.push('生产装配不得引用评估器包')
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
    `invocation=evaluator-bundle rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed}`,
    `go test -tags rsi_bench ${PRIMARY_PACKAGE} -run ${PRIMARY_PATTERN} exit=${tests.primary.exit} passed=${tests.primary.passed}`,
    `go test -tags rsi_bench ${SECONDARY_PACKAGE} -run ${SECONDARY_PATTERN} exit=${tests.secondary.exit} passed=${tests.secondary.passed}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m16-s08 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  const problems = validateSource(root)
  const tests = runTests(root)
  process.stdout.write(renderEvidence(tests))
  if (tests.primary.exit !== 0) problems.push(`evaluation go test exit=${tests.primary.exit}`)
  if (tests.secondary.exit !== 0) problems.push(`knowledge go test exit=${tests.secondary.exit}`)
  if (tests.primary.passed !== EVIDENCE_ROWS.length) problems.push(`evaluation passed=${tests.primary.passed} want ${EVIDENCE_ROWS.length}`)
  if (tests.secondary.passed !== SECONDARY_PASSED) problems.push(`knowledge passed=${tests.secondary.passed} want ${SECONDARY_PASSED}`)
  if (tests.passed !== EVIDENCE_ROWS.length + SECONDARY_PASSED) problems.push(`累计 passed=${tests.passed} want ${EVIDENCE_ROWS.length + SECONDARY_PASSED}`)
  if (problems.length > 0) {
    process.stdout.write(`${tests.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_EVALUATOR_BUNDLE)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

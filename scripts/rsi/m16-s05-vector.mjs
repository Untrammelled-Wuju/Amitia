import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_VECTOR = 184
export const BUILD_TAG = 'rsi_bench'
export const PACKAGE_PATH = './internal/evaluation'
export const RUN_PATTERN = 'TestM16A'
export const TEST_PREFIX = 'TestM16AS05'
export const SOURCE_FILE = 'backend/internal/evaluation/vector.go'
export const TEST_FILE = 'backend/internal/evaluation/m16_a_group_test.go'
export const SERVER_FILE = 'backend/cmd/server/services.go'

export const EVIDENCE_ROWS = [
  'wilson zero success lower bound=0.000',
  'wilson full success upper bound=1.000',
  'wilson rejects invalid input=ErrEvalInterval',
  'wilson interval widens with level=true',
  'bootstrap same seed identical=true',
  'bootstrap rejects invalid input=true',
  'bootstrap point equals mean delta=true',
  'normalize clamps ratios to unit=true',
  'normalize rejects non finite=true',
  'model opinion decision weight=0.000',
  'interval validation rejects inverted=true'
]

export const SOURCE_GUARDS = [
  'EvaluationVector',
  'Normalize',
  'WilsonInterval',
  'PairedBootstrap',
  'ModelOpinion',
  'ModelOpinionDecisionWeight',
  'IntervalMethodWilson',
  'IntervalMethodPairedBootstrap',
  'quantileSorted',
  'clamp01',
  'zScore'
]

export const CASE_NAMES = [
  'TestM16AS05WilsonBoundaries',
  'TestM16AS05WilsonRejectsInvalid',
  'TestM16AS05WilsonLevelWidens',
  'TestM16AS05BootstrapDeterministic',
  'TestM16AS05BootstrapRejectsInvalid',
  'TestM16AS05BootstrapCenteredOnMean',
  'TestM16AS05NormalizeClampsRatios',
  'TestM16AS05NormalizeRejectsNonFinite',
  'TestM16AS05NormalizeIdempotent',
  'TestM16AS05ModelOpinionAdvisoryOnly',
  'TestM16AS05IntervalValidation'
]

export const FORBIDDEN_TOKENS = ['AutoMigrate', 'database/sql', 'net/http', 'go func(', 'Verdict', 'Passed', 'Status']
export const FORBIDDEN_SERVER_TOKENS = ['RegisterDomain', 'IsolatedRunner']

export function validateSource(root) {
  const problems = []
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  if (!body.startsWith('//go:build rsi_bench')) problems.push(`${SOURCE_FILE} 必须以 rsi_bench 构建标签开头`)
  for (const guard of SOURCE_GUARDS) {
    if (!body.includes(guard)) problems.push(`评估向量缺少守卫 ${guard}`)
  }
  for (const token of FORBIDDEN_TOKENS) {
    if (body.includes(token)) problems.push(`评估向量不得包含 ${token}`)
  }
  const server = readFileSync(resolve(root, SERVER_FILE), 'utf8')
  for (const token of FORBIDDEN_SERVER_TOKENS) {
    if (server.includes(token)) problems.push(`services.go 不得包含 ${token}`)
  }
  return problems
}

export function validateCases(root) {
  const problems = []
  const body = readFileSync(resolve(root, TEST_FILE), 'utf8')
  if (!body.startsWith('//go:build rsi_bench')) problems.push('M16 测试文件必须以 rsi_bench 构建标签开头')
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
  const names = [...log.matchAll(/--- PASS: (\S+)/g)].map((match) => match[1]).filter((name) => name.startsWith(TEST_PREFIX))
  const failed = [...log.matchAll(/--- FAIL: (\S+)/g)].map((match) => match[1]).filter((name) => name.startsWith(TEST_PREFIX))
  return { exit: result.status === null ? 1 : result.status, passed: names.length, failed: failed.length, names, log }
}

export function renderEvidence(tests) {
  const guards = SOURCE_GUARDS.length + CASE_NAMES.length
  const lines = [
    `invocation=evaluation-vector rows=${EVIDENCE_ROWS.length} guards=${guards} goPassed=${tests.passed} tag=${BUILD_TAG}`,
    `go test -tags ${BUILD_TAG} ${PACKAGE_PATH} -run ${RUN_PATTERN} exit=${tests.exit} failed=${tests.failed}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m16-s05 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  const problems = [...validateSource(root), ...validateCases(root)]
  const tests = runTests(root)
  process.stdout.write(renderEvidence(tests))
  if (tests.exit !== 0) problems.push(`go test exit=${tests.exit}`)
  if (tests.failed !== 0) problems.push(`go failed=${tests.failed}`)
  if (tests.passed !== CASE_NAMES.length) problems.push(`go passed=${tests.passed} want ${CASE_NAMES.length}`)
  for (const name of CASE_NAMES) {
    if (!tests.names.includes(name)) problems.push(`用例未通过 ${name}`)
  }
  if (problems.length > 0) {
    process.stdout.write(`${tests.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_VECTOR)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

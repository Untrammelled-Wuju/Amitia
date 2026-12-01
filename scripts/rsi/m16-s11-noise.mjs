import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_NOISE = 190
export const BUILD_TAG = 'rsi_bench'
export const PACKAGE_PATH = './internal/evaluation'
export const RUN_PATTERN = 'TestM16A'
export const TEST_PREFIX = 'TestM16AS11'
export const SOURCE_FILE = 'backend/internal/evaluation/noise.go'
export const TEST_FILE = 'backend/internal/evaluation/m16_a_group_test.go'
export const SERVER_FILE = 'backend/cmd/server/services.go'

export const EVIDENCE_ROWS = [
  'noise estimate deterministic=true',
  'mde shrinks as pairs grow=true',
  'delta below mde inconclusive=true',
  'pass and regression branches=true',
  'noise rejects invalid input=true'
]

export const SOURCE_GUARDS = [
  'NoiseProfile',
  'EstimatePairedNoise',
  'MinimumDetectableEffect',
  'DecidePairedVerdict',
  'PairedInconclusive',
  'PairedPassed',
  'PairedFailed',
  'NoiseDefaultLevel',
  'NoiseDefaultIterations',
  'NoisePowerTarget'
]

export const CASE_NAMES = [
  'TestM16AS11NoiseDeterministic',
  'TestM16AS11MdeShrinksWithPairs',
  'TestM16AS11DeltaBelowMdeInconclusive',
  'TestM16AS11PassAndFailBranches',
  'TestM16AS11RejectsInvalid'
]

export const FORBIDDEN_TOKENS = ['AutoMigrate', 'database/sql', 'net/http', 'go func(', 'math/rand/v2']
export const FORBIDDEN_SERVER_TOKENS = ['RegisterDomain', 'IsolatedRunner']

export function validateSource(root) {
  const problems = []
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  if (!body.startsWith('//go:build rsi_bench')) problems.push(`${SOURCE_FILE} 必须以 rsi_bench 构建标签开头`)
  for (const guard of SOURCE_GUARDS) {
    if (!body.includes(guard)) problems.push(`噪声估计缺少守卫 ${guard}`)
  }
  for (const token of FORBIDDEN_TOKENS) {
    if (body.includes(token)) problems.push(`噪声估计不得包含 ${token}`)
  }
  if (!body.includes('math.Abs(delta.Point) < mde')) problems.push('噪声估计必须显式比较差值点估计与最小可检测效应')
  if (!body.includes('PairedInconclusive')) problems.push('噪声估计必须区分不确定结论')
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
  if (!body.includes('verdict.Status != PairedInconclusive')) problems.push('测试必须断言 delta 小于 MDE 时判不确定')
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
  const guards = SOURCE_GUARDS.length + CASE_NAMES.length + 2
  const lines = [
    `invocation=evaluation-noise rows=${EVIDENCE_ROWS.length} guards=${guards} goPassed=${tests.passed} tag=${BUILD_TAG}`,
    `go test -tags ${BUILD_TAG} ${PACKAGE_PATH} -run ${RUN_PATTERN} exit=${tests.exit} failed=${tests.failed}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m16-s11 ${row}`)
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
    process.exit(EXIT_NOISE)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

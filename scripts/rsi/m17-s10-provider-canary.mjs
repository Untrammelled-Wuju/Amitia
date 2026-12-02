import { spawnSync } from 'node:child_process'
import { existsSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_PROVIDER = 202
export const PACKAGE_DIR = 'backend/internal/promotion/decision'
export const IMPL_FILES = [`${PACKAGE_DIR}/provider_canary.go`]
export const TEST_FILE = `${PACKAGE_DIR}/m17_a_group_test.go`
export const TEST_NAME = 'TestM17AS10Provider'
export const TEST_PATTERN = 'TestM17A'
export const BUILD_TAG = '//go:build rsi_promote'

export const EVIDENCE_ROWS = [
  'rules_reject_duplicate_provider',
  'rules_reject_percent_overflow',
  'rules_reject_shadow_and_canary',
  'rules_reject_invalid_percentage',
  'assign_deterministic',
  'assign_independent_services',
  'assign_shadow_takes_no_traffic',
  'assign_default_outside_buckets'
]

export const SOURCE_GUARDS = [
  'ValidateProviderRules',
  'AssignProvider',
  'ProviderAssignment',
  'ProviderRule',
  'ProviderModeShadow',
  'ProviderModeCanary',
  'stableBucket',
  'core.ErrPromotionConflict'
]

export const FORBIDDEN_SNIPPETS = ['AutoMigrate', 'database/sql', 'net/http', 'go func(', 'internal/extension/kernel']
export const SERVICES_FORBIDDEN = ['promotion.', 'PromoteCandidate', 'DecidePromotion']

export function collectPassed(log, testName = TEST_NAME) {
  const passed = new Set()
  const pattern = new RegExp(`--- PASS: ${testName}/(\\S+) `, 'g')
  for (const match of log.matchAll(pattern)) passed.add(match[1])
  return passed
}

export function missingRows(log, rows = EVIDENCE_ROWS, testName = TEST_NAME) {
  const passed = collectPassed(log, testName)
  return rows.filter((row) => !passed.has(row))
}

export function validateSource(root) {
  const problems = []
  const bodies = []
  for (const file of IMPL_FILES) {
    const path = resolve(root, file)
    if (!existsSync(path)) {
      problems.push(`${file} 缺失`)
      continue
    }
    const body = readFileSync(path, 'utf8')
    bodies.push(body)
    if (body.startsWith('//go:build rsi_')) problems.push(`${file} 必须首行声明 ${BUILD_TAG}`)
    for (const snippet of FORBIDDEN_SNIPPETS) {
      if (body.includes(snippet)) problems.push(`${file} 不得包含 ${snippet}`)
    }
    if (body.includes('\n//')) problems.push(`${file} 不得写注释`)
  }
  const joined = bodies.join('\n')
  for (const guard of SOURCE_GUARDS) {
    if (!joined.includes(guard)) problems.push(`Provider 灰度实现缺少守卫 ${guard}`)
  }
  if (!joined.includes('rule.Mode == ProviderModeShadow')) problems.push('分配必须显式排除 shadow provider 的线上流量')
  if (!joined.includes('cursor += rule.Percentage')) problems.push('分配必须按累计百分比分桶')
  const testPath = resolve(root, TEST_FILE)
  if (!existsSync(testPath)) {
    problems.push(`${TEST_FILE} 缺失`)
  } else {
    const body = readFileSync(testPath, 'utf8')
    if (body.startsWith('//go:build rsi_')) problems.push(`${TEST_FILE} 必须首行声明 ${BUILD_TAG}`)
    if (!body.includes(`func ${TEST_NAME}(`)) problems.push(`${TEST_FILE} 缺少 ${TEST_NAME}`)
    if (body.includes('t.Skip')) problems.push(`${TEST_FILE} 不得跳过用例`)
  }
  const services = resolve(root, 'backend/cmd/server/services.go')
  if (!existsSync(services)) {
    problems.push('backend/cmd/server/services.go 缺失')
  } else {
    const body = readFileSync(services, 'utf8')
    for (const snippet of SERVICES_FORBIDDEN) {
      if (body.includes(snippet)) problems.push(`生产装配不得引用晋升决策 ${snippet}`)
    }
  }
  return problems
}

export function runTests(root) {
  const result = spawnSync('go', ['test', '-tags', 'rsi_promote', './internal/promotion/decision', '-run', TEST_PATTERN, '-count=1', '-v'], {
    cwd: resolve(root, 'backend'),
    env: cleanEnv(),
    encoding: 'utf8',
    timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: collectPassed(log).size, log }
}

export function renderEvidence(tests, failures = []) {
  const missing = new Set(failures)
  const lines = [
    `invocation=promotion-provider rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed} exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m17-s10 ${row} passed=${missing.has(row) ? 'false' : 'true'}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  const problems = validateSource(root)
  const tests = runTests(root)
  const missing = missingRows(tests.log)
  process.stdout.write(renderEvidence(tests, missing))
  if (tests.exit !== 0) problems.push(`go test exit=${tests.exit}`)
  if (tests.passed !== EVIDENCE_ROWS.length) problems.push(`go passed=${tests.passed} want ${EVIDENCE_ROWS.length}`)
  for (const row of missing) problems.push(`缺少通过用例 ${TEST_NAME}/${row}`)
  if (problems.length > 0) {
    process.stdout.write(`${tests.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_PROVIDER)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

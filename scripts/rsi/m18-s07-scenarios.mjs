import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_SCENARIO_MAP = 210
export const BUILD_TAG = 'rsi_meta'
export const PACKAGE_PATH = './internal/meta/accept'
export const RUN_PATTERN = 'TestM18C'
export const TEST_PREFIX = 'TestM18CS07'
export const SOURCE_FILE = 'backend/internal/meta/accept/scenarios.go'
export const TEST_FILE = 'backend/internal/meta/accept/m18_c_group_test.go'
export const SERVER_FILE = 'backend/cmd/server/services.go'

export const EVIDENCE_ROWS = [
  'missing evidence blocked=true',
  'unknown surface rejected=true',
  'evidence attached maps without pass=true',
  'report can never produce pass=true',
  'duplicate and runnerless scenario rejected=true',
  'surface coverage deterministic=true'
]

export const SOURCE_GUARDS = [
  'Surface',
  'Scenario',
  'SurfaceOrder',
  'EvaluateScenarios',
  'ScenarioBlocked',
  'ScenarioMapped',
  'Report',
  'SurfaceCoverage',
  'meta.StatusBlocked'
]

export const CASE_NAMES = [
  'TestM18CS07EmptyEvidenceBlocked',
  'TestM18CS07UnknownSurfaceRejected',
  'TestM18CS07EvidenceAttachedMapped',
  'TestM18CS07NeverPassed',
  'TestM18CS07DuplicateAndMissingRunnerRejected',
  'TestM18CS07SurfaceCoverage'
]

export const FORBIDDEN_TOKENS = ['AutoMigrate', 'database/sql', 'net/http', 'go func(', 'services.']
export const FORBIDDEN_IMPORTS = ['internal/extension', 'internal/knowledge', 'internal/interaction', 'cmd/server', 'plugincontract']
export const ALLOWED_IMPORTS = ['fmt', 'strings', 'github.com/u-ai/backend/internal/meta']
export const BANNED_TOKENS = ['StatusPassed', '"PASSED"', 'meta.StatusFailed']

export const SURFACE_LITERALS = [
  ['SurfaceCore', 'core'],
  ['SurfaceFlutter', 'flutter'],
  ['SurfaceWeb', 'web'],
  ['SurfaceElectron', 'electron'],
  ['SurfaceCoord', 'coord'],
  ['SurfacePermission', 'permission'],
  ['SurfaceFault', 'fault']
]

export function parseImportBlock(body) {
  const start = body.indexOf('import (')
  if (start < 0) return []
  const end = body.indexOf(')', start)
  if (end < 0) return []
  return [...body.slice(start, end).matchAll(/"([^"]+)"/g)].map((match) => match[1])
}

export function parseSurfaceOrder(body) {
  const matched = body.match(/SurfaceOrder\s*=\s*\[\]Surface\{([\s\S]*?)\}/)
  if (!matched) return []
  return matched[1]
    .split(',')
    .map((item) => item.trim())
    .filter(Boolean)
}

export function validateSource(root) {
  const problems = []
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  if (!body.startsWith('//go:build rsi_meta')) problems.push(`${SOURCE_FILE} 必须以 rsi_meta 构建标签开头`)
  if (!body.includes('package accept')) problems.push(`${SOURCE_FILE} 必须位于 accept 包`)
  for (const guard of SOURCE_GUARDS) {
    if (!body.includes(guard)) problems.push(`场景映射缺少守卫 ${guard}`)
  }
  for (const token of FORBIDDEN_TOKENS) {
    if (body.includes(token)) problems.push(`${SOURCE_FILE} 不得包含 ${token}`)
  }
  for (const item of parseImportBlock(body)) {
    if (!ALLOWED_IMPORTS.includes(item)) problems.push(`${SOURCE_FILE} 不得 import ${item}`)
    for (const forbidden of FORBIDDEN_IMPORTS) {
      if (item.includes(forbidden)) problems.push(`${SOURCE_FILE} 不得 import ${item}`)
    }
  }
  for (const token of BANNED_TOKENS) {
    if (body.includes(token)) problems.push(`场景映射在结构上不可产出 PASS，出现 ${token}`)
  }
  for (const [name, literal] of SURFACE_LITERALS) {
    if (!new RegExp(`${name}\\s+Surface\\s*=\\s*"${literal}"`).test(body)) {
      problems.push(`Surface 闭集缺少 ${name}="${literal}"`)
    }
  }
  const order = parseSurfaceOrder(body)
  const expected = SURFACE_LITERALS.map(([name]) => name)
  if (order.length !== expected.length || order.some((item, index) => item !== expected[index])) {
    problems.push(`SurfaceOrder 必须固定为 ${expected.join('/')}，当前 ${order.join('/') || '空'}`)
  }
  const server = readFileSync(resolve(root, SERVER_FILE), 'utf8')
  if (server.includes('meta.')) problems.push('services.go 不得引用 meta.')
  return problems
}

export function validateCases(root) {
  const problems = []
  const body = readFileSync(resolve(root, TEST_FILE), 'utf8')
  if (!body.startsWith('//go:build rsi_meta')) problems.push('M18 测试文件必须以 rsi_meta 构建标签开头')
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
  const passedAll = [...log.matchAll(/^--- PASS: (\S+) \(/gm)].map((match) => match[1])
  const names = passedAll.filter((name) => name.startsWith(TEST_PREFIX))
  const failed = [...log.matchAll(/^--- FAIL: (\S+) \(/gm)].map((match) => match[1])
  return { exit: result.status === null ? 1 : result.status, passed: names.length, total: passedAll.length, names, failed: failed.length, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=scenario-map rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length + CASE_NAMES.length} goPassed=${tests.passed} failed=${tests.failed} tag=${BUILD_TAG}`,
    `go test -tags ${BUILD_TAG} ${PACKAGE_PATH} -run ${RUN_PATTERN} exit=${tests.exit} scoped=${tests.passed} total=${tests.total}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m18-s07 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  const problems = [...validateSource(root), ...validateCases(root)]
  const tests = runTests(root)
  process.stdout.write(renderEvidence(tests))
  if (tests.exit !== 0) problems.push(`go test exit=${tests.exit}`)
  if (tests.failed !== 0) problems.push(`go failed=${tests.failed}`)
  if (tests.passed !== EVIDENCE_ROWS.length) problems.push(`go passed=${tests.passed} want ${EVIDENCE_ROWS.length}`)
  for (const name of CASE_NAMES) {
    if (!tests.names.includes(name)) problems.push(`用例未通过 ${name}`)
  }
  if (problems.length > 0) {
    process.stdout.write(`${tests.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_SCENARIO_MAP)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

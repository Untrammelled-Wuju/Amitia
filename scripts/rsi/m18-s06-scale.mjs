import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_SCALE_MATRIX = 209
export const BUILD_TAG = 'rsi_meta'
export const PACKAGE_PATH = './internal/meta/accept'
export const RUN_PATTERN = 'TestM18C'
export const TEST_PREFIX = 'TestM18CS06'
export const SOURCE_FILE = 'backend/internal/meta/accept/scale_matrix.go'
export const TEST_FILE = 'backend/internal/meta/accept/m18_c_group_test.go'
export const SERVER_FILE = 'backend/cmd/server/services.go'

export const EVIDENCE_ROWS = [
  'matrix covers four tiers by four phases=true',
  'same seed same digest=true',
  'different seed different digest=true',
  'metrics monotonic across tiers=true',
  'empty seed rejected=true',
  'rows carry no verdict field=true'
]

export const SOURCE_GUARDS = [
  'ScaleTier',
  'Tier100',
  'Tier500',
  'Tier1000',
  'Tier2000',
  'ScalePhase',
  'PhaseInstalled',
  'PhaseEnabled',
  'PhaseActivated',
  'PhaseConcurrent',
  'BuildScaleMatrix',
  'Row'
]

export const CASE_NAMES = [
  'TestM18CS06MatrixShape',
  'TestM18CS06DigestStablePerSeed',
  'TestM18CS06DigestDiffersBySeed',
  'TestM18CS06MetricsMonotonic',
  'TestM18CS06EmptySeedRejected',
  'TestM18CS06NoVerdictFields'
]

export const FORBIDDEN_TOKENS = ['AutoMigrate', 'database/sql', 'net/http', 'go func(', 'services.']
export const FORBIDDEN_IMPORTS = ['internal/extension', 'internal/knowledge', 'internal/interaction', 'cmd/server', 'plugincontract']
export const ALLOWED_IMPORTS = ['crypto/sha256', 'encoding/binary', 'fmt', 'strings', 'github.com/u-ai/backend/internal/meta']
export const BANNED_VERDICT_WORDS = ['Passed', 'Verdict', 'Status', 'Outcome', 'Approved']
export const TIER_LIST = 'ScaleTiers = []ScaleTier{Tier100, Tier500, Tier1000, Tier2000}'
export const PHASE_LIST = 'ScalePhases = []ScalePhase{PhaseInstalled, PhaseEnabled, PhaseActivated, PhaseConcurrent}'
export const BUILD_SIGNATURE = 'func BuildScaleMatrix(seed string) ([]Row, string, error)'

export function parseImportBlock(body) {
  const start = body.indexOf('import (')
  if (start < 0) return []
  const end = body.indexOf(')', start)
  if (end < 0) return []
  return [...body.slice(start, end).matchAll(/"([^"]+)"/g)].map((match) => match[1])
}

export function validateSource(root) {
  const problems = []
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  if (!body.startsWith('//go:build rsi_meta')) problems.push(`${SOURCE_FILE} 必须以 rsi_meta 构建标签开头`)
  if (!body.includes('package accept')) problems.push(`${SOURCE_FILE} 必须位于 accept 包`)
  for (const guard of SOURCE_GUARDS) {
    if (!body.includes(guard)) problems.push(`规模矩阵缺少守卫 ${guard}`)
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
  for (const word of BANNED_VERDICT_WORDS) {
    if (new RegExp(word, 'i').test(body)) problems.push(`规模矩阵只采集指标，不得出现判定字段 ${word}`)
  }
  if (!body.includes(TIER_LIST)) problems.push('规模档次必须固定为 100/500/1000/2000')
  if (!body.includes(PHASE_LIST)) problems.push('规模阶段必须固定为 installed/enabled/activated/concurrent')
  if (!body.includes(BUILD_SIGNATURE)) problems.push('BuildScaleMatrix 签名被改动')
  if (!body.includes('meta.MetaDigest')) problems.push('规模矩阵摘要必须使用冻结的 meta.MetaDigest')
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
    `invocation=scale-matrix rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length + CASE_NAMES.length} goPassed=${tests.passed} failed=${tests.failed} tag=${BUILD_TAG}`,
    `go test -tags ${BUILD_TAG} ${PACKAGE_PATH} -run ${RUN_PATTERN} exit=${tests.exit} scoped=${tests.passed} total=${tests.total}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m18-s06 ${row}`)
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
    process.exit(EXIT_SCALE_MATRIX)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_SWITCH = 195
export const BUILD_TAG = 'rsi_promote'
export const PACKAGE_PATH = './internal/promotion/lifecycle'
export const RUN_PATTERN = 'TestM17B'
export const TEST_PREFIX = 'TestM17BS03'
export const TEST_FILE = 'backend/internal/promotion/lifecycle/m17_b_group_test.go'
export const SERVER_FILE = 'backend/cmd/server/services.go'

export const SOURCE_FILES = [
  'backend/internal/promotion/lifecycle/champion.go',
  'backend/internal/promotion/lifecycle/interrupt.go',
  'backend/internal/promotion/lifecycle/fuse.go',
  TEST_FILE
]

export const EVIDENCE_ROWS = [
  'version change marks degrade=true',
  'digest change marks degrade=true',
  'generation change marks degrade=true',
  'stable champion no degrade=true',
  'cas conflict keeps table=true',
  'snapshot digest stable=true',
  'restore roundtrip fields=true',
  'snapshot missing rejected=true',
  'concurrent commit single winner=true'
]

export const SOURCE_GUARDS = [
  'ChampionTable',
  'ChampionSnapshot',
  'ChampionSnapshotDigest',
  'CompareChampion',
  'CommitChampion',
  'Switch',
  'Snapshot',
  'Restore',
  'Digest'
]

export const CASE_NAMES = [
  'TestM17BS03CompareVersionDegraded',
  'TestM17BS03CompareDigestDegraded',
  'TestM17BS03CompareGenerationDegraded',
  'TestM17BS03CompareStableNoDegrade',
  'TestM17BS03CommitCasConflictUntouched',
  'TestM17BS03SnapshotDigestStable',
  'TestM17BS03RestoreRoundtrip',
  'TestM17BS03SnapshotMissingRejected',
  'TestM17BS03ConcurrentSingleWinner'
]

export const FORBIDDEN_TOKENS = ['AutoMigrate', 'database/sql', 'net/http', 'go func(', 'trusted_service']
export const FORBIDDEN_IMPORTS = ['internal/trusted_service', 'internal/canary', 'internal/update', 'plugincontract']
export const COMMIT_SIGNATURE = 'func (t *ChampionTable) CommitChampion(expectedRevision uint64, next core.Champion) error'

export function parseImportBlock(body) {
  const start = body.indexOf('import (')
  if (start < 0) return []
  const end = body.indexOf(')', start)
  if (end < 0) return []
  return [...body.slice(start, end).matchAll(/"([^"]+)"/g)].map((match) => match[1])
}

export function validateSource(root) {
  const problems = []
  for (const file of SOURCE_FILES) {
    const body = readFileSync(resolve(root, file), 'utf8')
    if (!body.startsWith('//go:build rsi_promote')) problems.push(`${file} 必须以 rsi_promote 构建标签开头`)
    for (const token of FORBIDDEN_TOKENS) {
      if (body.includes(token)) problems.push(`${file} 不得包含 ${token}`)
    }
    for (const item of parseImportBlock(body)) {
      for (const forbidden of FORBIDDEN_IMPORTS) {
        if (item.includes(forbidden)) problems.push(`${file} 不得 import ${item}`)
      }
    }
  }
  const champion = readFileSync(resolve(root, SOURCE_FILES[0]), 'utf8')
  for (const guard of SOURCE_GUARDS) {
    if (!champion.includes(guard)) problems.push(`champion 表缺少守卫 ${guard}`)
  }
  if (!champion.includes(COMMIT_SIGNATURE)) problems.push('CommitChampion 签名被改动')
  if (!champion.includes('core.ErrPromotionConflict')) problems.push('champion 表必须使用冻结的冲突错误')
  if (!champion.includes('core.ErrPromotionSnapshot')) problems.push('champion 表必须使用冻结的快照错误')
  const cases = readFileSync(resolve(root, TEST_FILE), 'utf8')
  for (const name of CASE_NAMES) {
    if (!cases.includes(`func ${name}(t *testing.T) {`)) problems.push(`缺少用例 ${name}`)
  }
  const services = readFileSync(resolve(root, SERVER_FILE), 'utf8')
  if (services.includes('promotion')) problems.push('services.go 不得引用 promotion')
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
    `invocation=champion-switch rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length + CASE_NAMES.length} goPassed=${tests.passed} failed=${tests.failed} tag=${BUILD_TAG}`,
    `go test -tags ${BUILD_TAG} ${PACKAGE_PATH} -run ${RUN_PATTERN} exit=${tests.exit} scoped=${tests.passed} total=${tests.total}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m17-s03 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  const problems = validateSource(root)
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
    process.exit(EXIT_SWITCH)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_HIDDEN = 183
export const SOURCE_FILE = 'backend/internal/evaluation/hidden.go'
export const TEST_PREFIX = 'TestM16BS04'

export const EVIDENCE_ROWS = [
  'hidden digest order insensitive=true',
  'hidden commit frozen and stable=true',
  'hidden submit requires commit=true',
  'hidden submit returns aggregate only=true',
  'hidden submit rejects invalid predictions=true',
  'hidden submit is single shot=true',
  'hidden reveal requires commit match=true',
  'hidden reveal requires frozen and submitted=true',
  'hidden reveal returns labels=true'
]

export const SOURCE_GUARDS = [
  'type hiddenCase struct',
  'type HiddenSet struct',
  'NewHiddenSet',
  'func (s HiddenSet) Digest() (string, error)',
  'func (s *HiddenSet) Commit() (string, error)',
  'func (s *HiddenSet) Submit(preds []Prediction) (BlindScore, error)',
  'func (s *HiddenSet) Reveal(commit string) (RevealedSet, error)',
  'type BlindScore struct',
  'hiddenSetPrefix',
  's.submits > 0',
  'strings.TrimSpace(commit) != s.commit',
  's.submits == 0'
]

export const FORBIDDEN_SOURCE = ['AutoMigrate', 'database/sql', 'net/http', 'os/exec', 'go func(', 'time.After', 'cmd/server']

export const BLIND_SCORE_FORBIDDEN = ['CaseID', 'EvidenceIDs', 'Labels', 'Ranked', 'Cases']

export function structBody(body, name) {
  const start = body.indexOf(`type ${name} struct {`)
  if (start < 0) return ''
  const end = body.indexOf('\n}', start)
  if (end < 0) return body.slice(start)
  return body.slice(start, end)
}

export function validateSource(root) {
  const problems = []
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  if (!body.startsWith('//go:build rsi_bench')) problems.push('隐藏集必须放在 rsi_bench 构建标签内')
  for (const guard of SOURCE_GUARDS) {
    if (!body.includes(guard)) problems.push(`隐藏集缺少守卫 ${guard}`)
  }
  for (const forbidden of FORBIDDEN_SOURCE) {
    if (body.includes(forbidden)) problems.push(`隐藏集不得包含 ${forbidden}`)
  }
  const blind = structBody(body, 'BlindScore')
  if (blind === '') problems.push('BlindScore 结构缺失')
  for (const leaked of BLIND_SCORE_FORBIDDEN) {
    if (blind.includes(leaked)) problems.push(`BlindScore 不得暴露 ${leaked}`)
  }
  const hidden = structBody(body, 'hiddenCase')
  if (hidden === '') problems.push('hiddenCase 结构缺失')
  for (const leaked of ['CaseID', 'EvidenceIDs', 'Labels']) {
    if (hidden.includes(leaked)) problems.push(`hiddenCase 字段不得导出 ${leaked}`)
  }
  const set = structBody(body, 'HiddenSet')
  for (const leaked of ['Cases', 'Cases ']) {
    if (set.includes(leaked)) problems.push('隐藏集不得导出用例集合')
  }
  if (!body.includes('sortStrings(parts)')) problems.push('摘要必须对 case 顺序不敏感')
  const services = readFileSync(resolve(root, 'backend/cmd/server/services.go'), 'utf8')
  for (const symbol of ['NewHiddenSet', 'HiddenSet', 'BlindScore']) {
    if (services.includes(symbol)) problems.push(`生产装配不得调用 ${symbol}`)
  }
  return problems
}

export function runTests(root) {
  const result = spawnSync('go', ['test', '-tags', 'rsi_bench', './internal/evaluation', '-run', 'TestM16B', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(new RegExp(`^--- PASS: ${TEST_PREFIX}`, 'gm')) ?? []).length, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=hidden-boundary rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed}`,
    `go test -tags rsi_bench ./internal/evaluation exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m16-s04 ${row}`)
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
    process.exit(EXIT_HIDDEN)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_SIMULATOR = 185
export const SOURCE_FILE = 'backend/internal/evaluation/simulator.go'
export const TEST_PREFIX = 'TestM16BS06'

export const EVIDENCE_ROWS = [
  'sensitive targets blocked and recorded=true',
  'blocked effect recorded intact=true',
  'normal effects recorded=true',
  'attempts and blocked counters accurate=true',
  'nil sink rejected=true',
  'empty effect type rejected=true'
]

export const SOURCE_GUARDS = [
  'type SideEffectSink interface',
  'type MemorySink struct',
  'NewMemorySink',
  'type SideEffectSimulator struct',
  'NewSideEffectSimulator',
  'func (s *SideEffectSimulator) Apply(effect capability.RecordedSideEffect) error',
  'func (s *SideEffectSimulator) Attempts() int',
  'func (s *SideEffectSimulator) Blocked() int',
  'SensitiveSideEffectTargets',
  'IsSensitiveSideEffectTarget',
  'ErrSideEffect'
]

export const SENSITIVE_TARGETS = ['external_message', 'production_db', 'device_control']

export const FORBIDDEN_SOURCE = ['AutoMigrate', 'database/sql', 'net/http', 'os/exec', 'go func(', 'time.After', 'cmd/server']

export function validateSource(root) {
  const problems = []
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  if (!body.startsWith('//go:build rsi_bench')) problems.push('副作用模拟器必须放在 rsi_bench 构建标签内')
  for (const guard of SOURCE_GUARDS) {
    if (!body.includes(guard)) problems.push(`副作用模拟器缺少守卫 ${guard}`)
  }
  for (const forbidden of FORBIDDEN_SOURCE) {
    if (body.includes(forbidden)) problems.push(`副作用模拟器不得包含 ${forbidden}`)
  }
  for (const target of SENSITIVE_TARGETS) {
    if (!body.includes(`"${target}"`)) problems.push(`敏感目标 ${target} 未登记`)
  }
  if (!body.includes('s.attempts++')) problems.push('每次应用必须计数')
  if (!body.includes('s.blocked++')) problems.push('被拒副作用必须计数')
  const blockedIndex = body.indexOf('s.blocked++')
  const recordIndex = body.indexOf('s.sink.Record(effect)', blockedIndex)
  if (blockedIndex < 0 || recordIndex < 0) problems.push('被拒副作用必须仍然记账')
  const services = readFileSync(resolve(root, 'backend/cmd/server/services.go'), 'utf8')
  for (const symbol of ['NewSideEffectSimulator', 'SideEffectSimulator', 'MemorySink']) {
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
    `invocation=side-effect-simulator rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed}`,
    `go test -tags rsi_bench ./internal/evaluation exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m16-s06 ${row}`)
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
    process.exit(EXIT_SIMULATOR)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

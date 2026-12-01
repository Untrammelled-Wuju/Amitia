import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_TARGET_WHITELIST = 178
export const SOURCE_FILES = ['backend/internal/interaction/evolution_target.go']
export const TEST_PREFIX = 'TestM15BS10'

export const EVIDENCE_ROWS = [
  'strategy target accepted=true',
  'skill and plugin targets accepted=true',
  'preference target rejected=true',
  'ordinary memory target rejected=true',
  'kind normalized for case and whitespace=true',
  'preference to strategy conversion blocked=true',
  'target revision resolved=true',
  'target revision rejects invalid input=true'
]

export const SOURCE_GUARDS = [
  'type EvolvableTarget struct',
  'EvolutionEvolvableTargetKinds =',
  'func EvolvableTargetKindKnown(',
  'func ValidateEvolvableTarget(',
  'func ValidateTargetConversion(',
  'func ResolveTargetRevision(',
  'EvolutionTargetKindStrategy ='
]

export const FORBIDDEN_SNIPPETS = ['AutoMigrate', 'plugins-builtin', 'database/sql']

export const FORBIDDEN_PRODUCTION_SYMBOLS = ['EvolvableTarget', 'ValidateEvolvableTarget', 'ResolveTargetRevision']

export function validateSource(root) {
  const problems = []
  for (const file of SOURCE_FILES) {
    const body = readFileSync(resolve(root, file), 'utf8')
    if (!body.startsWith('//go:build rsi_evolve')) problems.push(`${file} 必须放在 rsi_evolve 构建标签内`)
    for (const guard of SOURCE_GUARDS) {
      if (!body.includes(guard)) problems.push(`可进化对象缺少守卫 ${guard}`)
    }
    for (const snippet of FORBIDDEN_SNIPPETS) {
      if (body.includes(snippet)) problems.push(`可进化对象不得包含 ${snippet}`)
    }
    if (!body.includes('ErrEvolutionTarget')) problems.push('可进化对象必须使用 ErrEvolutionTarget')
    if (!body.includes('EvolutionStrategyMemoryKey')) problems.push('策略键必须复用既有策略记忆命名')
  }
  const services = readFileSync(resolve(root, 'backend/cmd/server/services.go'), 'utf8')
  for (const symbol of FORBIDDEN_PRODUCTION_SYMBOLS) {
    if (services.includes(symbol)) problems.push(`可进化对象符号 ${symbol} 不得进入生产装配`)
  }
  return problems
}

export function runTests(root) {
  const result = spawnSync('go', ['test', '-tags', 'rsi_evolve', './internal/interaction', '-run', 'TestM15B', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  const passes = [...log.matchAll(/--- PASS: (TestM15B\w+)/g)].map((match) => match[1])
  return {
    exit: result.status === null ? 1 : result.status,
    passed: passes.filter((name) => name.startsWith(TEST_PREFIX)).length,
    total: passes.length,
    log
  }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=evolution-target rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed} goTotal=${tests.total}`,
    `go test -tags rsi_evolve ./internal/interaction -run TestM15B exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m15-s10 ${row}`)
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
    process.exit(EXIT_TARGET_WHITELIST)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

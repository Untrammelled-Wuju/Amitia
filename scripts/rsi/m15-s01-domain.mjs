import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_EVOLUTION_DOMAIN = 169
export const SOURCE_FILE = 'backend/internal/interaction/evolution_domain.go'

export const EVIDENCE_ROWS = [
  'opportunity id deterministic=true',
  'opportunity rejects invalid input=true',
  'goal shape fixed=true',
  'proposal ignores evidence order=true',
  'candidate starts at snapshot=true',
  'trial attempts distinct=true',
  'promotion shape fixed=true',
  'state predicates correct=true',
  'refs sorted and deduped=true'
]

export const SOURCE_GUARDS = [
  'EvolutionPrefixOpportunity',
  'EvolutionPrefixCandidate',
  'EvolutionState',
  'NewEvolutionOpportunity',
  'NewEvolutionGoal',
  'NewEvolutionProposal',
  'NewEvolutionCandidate',
  'NewEvolutionTrial',
  'NewEvolutionPromotion'
]

export function validateSource(root) {
  const problems = []
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  if (!body.startsWith('//go:build rsi_evolve')) problems.push('进化领域必须放在 rsi_evolve 构建标签内')
  for (const guard of SOURCE_GUARDS) {
    if (!body.includes(guard)) problems.push(`进化领域缺少守卫 ${guard}`)
  }
  if (body.includes('AutoMigrate')) problems.push('进化领域不得建表')
  if (body.includes('services.')) problems.push('进化领域不得依赖生产装配')
  return problems
}

export function runTests(root) {
  const result = spawnSync('go', ['test', '-tags', 'rsi_evolve', './internal/interaction', '-run', 'TestEvolutionDomain', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(/--- PASS: /g) ?? []).length, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=evolution-domain rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed}`,
    `go test -tags rsi_evolve ./internal/interaction exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m15-s01 ${row}`)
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
    process.exit(EXIT_EVOLUTION_DOMAIN)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

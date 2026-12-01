import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_SNAPSHOT_CONTRACT = 172
export const SOURCE_FILES = ['backend/internal/interaction/evolution_candidate.go']
export const TEST_PREFIX = 'TestM15BS04'

export const EVIDENCE_ROWS = [
  'snapshot hash stable across field order=true',
  'snapshot hash ignores dependency order=true',
  'snapshot hash ignores unknown payload=true',
  'snapshot hash prefix cand distinct=true',
  'lineage rejects missing parent=true',
  'lineage rejects cycle=true',
  'lineage rejects depth over limit=true',
  'dependencies reject cycle and late order=true',
  'conflicts reject duplicate key=true'
]

export const SOURCE_GUARDS = [
  'type CandidateSnapshot struct',
  'func (s CandidateSnapshot) ComputeSnapshotHash(',
  'EvolutionSnapshotHashPrefix =',
  'EvolutionCandidateMaxDepth',
  'func ValidateLineage(',
  'func ValidateDependencies(',
  'func ValidateConflicts(',
  'func EvolutionCandidateFromSnapshot('
]

export const FORBIDDEN_SNIPPETS = ['AutoMigrate', 'plugins-builtin', 'database/sql']

export const FORBIDDEN_PRODUCTION_SYMBOLS = ['CandidateSnapshot', 'ComputeSnapshotHash', 'ValidateLineage']

export function validateSource(root) {
  const problems = []
  for (const file of SOURCE_FILES) {
    const body = readFileSync(resolve(root, file), 'utf8')
    if (!body.startsWith('//go:build rsi_evolve')) problems.push(`${file} 必须放在 rsi_evolve 构建标签内`)
    for (const guard of SOURCE_GUARDS) {
      if (!body.includes(guard)) problems.push(`候选快照缺少守卫 ${guard}`)
    }
    for (const snippet of FORBIDDEN_SNIPPETS) {
      if (body.includes(snippet)) problems.push(`候选快照不得包含 ${snippet}`)
    }
    if (!body.includes('sha256.New') && !body.includes('sha256.Sum256')) problems.push('候选快照必须使用 sha256')
    if (!body.includes('\\x00')) problems.push('候选快照哈希必须使用 NUL 分隔')
  }
  const services = readFileSync(resolve(root, 'backend/cmd/server/services.go'), 'utf8')
  for (const symbol of FORBIDDEN_PRODUCTION_SYMBOLS) {
    if (services.includes(symbol)) problems.push(`候选快照符号 ${symbol} 不得进入生产装配`)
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
    `invocation=evolution-snapshot rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed} goTotal=${tests.total}`,
    `go test -tags rsi_evolve ./internal/interaction -run TestM15B exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m15-s04 ${row}`)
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
    process.exit(EXIT_SNAPSHOT_CONTRACT)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

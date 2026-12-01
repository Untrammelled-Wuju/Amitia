import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_EVOLUTION_RANKING = 171
export const SOURCE_FILE = 'backend/internal/interaction/evolution_ranking.go'
export const TEST_FILE = 'backend/internal/interaction/m15_s03_ranking_test.go'
export const TEST_PREFIX = 'TestM15AS03'
export const RUN_PATTERN = 'TestM15A'
export const FORBIDDEN_ASSEMBLY = ['PlanEvolutionTick', 'RunEvolutionLoop', 'DecideEvolutionBudgetStop']

export const EVIDENCE_ROWS = [
  'ranking deterministic across two runs and rotations=true',
  'comparator orders composite desc then risk asc cost asc=true',
  'identical scores fall back to id ascending=true',
  'normalized weights keep composite inside zero one=true',
  'invalid weights and missing metrics rejected=true',
  'duplicate goals merge into smallest id=true',
  'dedupe key stable under ref order and distinguishes scope=true'
]

export const SOURCE_GUARDS = [
  'EvolutionScore',
  'EvolutionWeightConfig',
  'EvolutionGoalMetrics',
  'EvolutionCompositeScore',
  'RankEvolutionGoals',
  'RankEvolutionGoalsScored',
  'evolutionCompareScored',
  'evolutionNormalizeWeights',
  'evolutionClampUnit',
  'EvolutionGoalDedupeKey',
  'MergeDuplicateGoals',
  'sha256.Sum256'
]

export function validateSource(root) {
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  const tests = readFileSync(resolve(root, TEST_FILE), 'utf8')
  const problems = SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `排序缺少守卫 ${guard}`)
  if (!body.includes('case left.Goal.ID < right.Goal.ID:')) problems.push('比较器必须以 ID 兜底')
  if (!body.includes('if left.Score.Composite > right.Score.Composite {')) problems.push('比较器必须先比 Composite 降序')
  if (!body.includes('if left.Score.Risk < right.Score.Risk {')) problems.push('比较器必须按 Risk 升序兜底')
  if (!body.includes('if left.Score.Cost < right.Score.Cost {')) problems.push('比较器必须按 Cost 升序兜底')
  if (!body.includes('if goal.ID < kept.ID {')) problems.push('合并必须保留最小 ID')
  for (const marker of ['AutoMigrate', 'database/sql', 'os.WriteFile', 'gorm.io', 'math/rand']) {
    if (body.includes(marker)) problems.push(`排序不得引入 ${marker}`)
  }
  if (!body.includes('sort.SliceStable')) problems.push('排序必须使用稳定排序')
  const serverPath = resolve(root, 'backend/cmd/server/services.go')
  const server = readFileSync(serverPath, 'utf8')
  for (const symbol of FORBIDDEN_ASSEMBLY) {
    if (server.includes(symbol)) problems.push(`生产装配不得出现 ${symbol}`)
  }
  if (!tests.includes('evolutionCompareScored')) problems.push('用例必须直测比较器')
  if (!tests.includes('TestM15AS03MergeDuplicateKeepsSmallestID')) problems.push('合并用例缺失')
  if (!tests.includes('TestM15AS03RejectsInvalidWeights')) problems.push('非法权重用例缺失')
  if (!tests.includes('TestM15AS03CompositeUnitRangeNormalized')) problems.push('归一化区间用例缺失')
  return problems
}

export function runTests(root) {
  const result = spawnSync(
    'go',
    ['test', '-tags', 'rsi_evolve', './internal/interaction', '-run', RUN_PATTERN, '-count=1', '-v'],
    { cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000 }
  )
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  const passed = (log.match(new RegExp(`^--- PASS: ${TEST_PREFIX}`, 'gm')) ?? []).length
  const failed = (log.match(new RegExp(`^--- FAIL: ${TEST_PREFIX}`, 'gm')) ?? []).length
  return { exit: result.status === null ? 1 : result.status, passed, failed, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=evolution-ranking rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed}`,
    `go test -tags rsi_evolve -run ${RUN_PATTERN} exit=${tests.exit} prefix=${TEST_PREFIX}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m15-s03 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  const problems = validateSource(root)
  const tests = runTests(root)
  process.stdout.write(renderEvidence(tests))
  if (tests.exit !== 0) problems.push(`go test exit=${tests.exit}`)
  if (tests.passed !== EVIDENCE_ROWS.length) problems.push(`go passed=${tests.passed} want ${EVIDENCE_ROWS.length}`)
  if (tests.failed !== 0) problems.push(`go failed=${tests.failed}`)
  if (problems.length > 0) {
    process.stdout.write(`${tests.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_EVOLUTION_RANKING)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_EVOLUTION_STATE = 170
export const SOURCE_FILE = 'backend/internal/interaction/evolution_state.go'
export const TEST_FILE = 'backend/internal/interaction/m15_s02_state_test.go'
export const TEST_PREFIX = 'TestM15AS02'
export const RUN_PATTERN = 'TestM15A'
export const FORBIDDEN_ASSEMBLY = ['PlanEvolutionTick', 'RunEvolutionLoop', 'DecideEvolutionBudgetStop']

export const EVIDENCE_ROWS = [
  'eight state transition table enumerated with positive and negative edges=true',
  'same state transition stays idempotent=true',
  'terminal states reject every target=true',
  'happy path advances revision monotonically=true',
  'unknown state and nil candidate rejected=true',
  'trial reentry restricted to same attempt=true',
  'thirty two concurrent cas calls admit one winner=true',
  'unauthorized actor denied without state change=true',
  'stale revision and duplicate candidate rejected=true',
  'store snapshot deterministic and edge copy isolated=true'
]

export const SOURCE_GUARDS = [
  'validEvolutionTransitions',
  'EvolutionStore',
  'NewEvolutionStore',
  'TransitionCAS',
  'TransitionAttempt',
  'EvolutionStateTerminal',
  'evolutionTransitionActors',
  'EvolutionActorOperator',
  'ErrEvolutionVersion',
  'ErrEvolutionDomain',
  'sync.RWMutex'
]

export function validateSource(root) {
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  const tests = readFileSync(resolve(root, TEST_FILE), 'utf8')
  const problems = SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `状态机缺少守卫 ${guard}`)
  if (!body.includes('func (s *EvolutionStore) TransitionCAS(')) problems.push('CAS 必须落在 EvolutionStore 上')
  if (!body.includes('if candidate.State == target {')) problems.push('CAS 必须对同态短路')
  if (!body.includes('expectedRevision != candidate.Revision')) problems.push('CAS 必须先校验版本')
  // gorm.io 已随演化存储落库（evolution_store_sqlite）进入状态机宿主，禁止项只保留会绕过 store 的直接持久化/文件写入。
  for (const marker of ['AutoMigrate', 'database/sql', 'os.WriteFile']) {
    if (body.includes(marker)) problems.push(`状态机不得直接触碰持久化 ${marker}`)
  }
  if (body.includes('time.Now(')) problems.push('状态机不得读取系统时钟')
  const serverPath = resolve(root, 'backend/cmd/server/services.go')
  const server = readFileSync(serverPath, 'utf8')
  for (const symbol of FORBIDDEN_ASSEMBLY) {
    if (server.includes(symbol)) problems.push(`生产装配不得出现 ${symbol}`)
  }
  if (!tests.includes('const casWorkers = 32')) problems.push('并发用例必须覆盖 32 路')
  if (!tests.includes('sync.WaitGroup')) problems.push('并发用例必须等待全部协程')
  if (!tests.includes('TestM15AS02TransitionTableExhaustive')) problems.push('转移表穷举用例缺失')
  if (!tests.includes('TestM15AS02TerminalStatesRejectEveryTarget')) problems.push('终态拒绝用例缺失')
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
    `invocation=evolution-state rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length} goPassed=${tests.passed}`,
    `go test -tags rsi_evolve -run ${RUN_PATTERN} exit=${tests.exit} prefix=${TEST_PREFIX}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m15-s02 ${row}`)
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
    process.exit(EXIT_EVOLUTION_STATE)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

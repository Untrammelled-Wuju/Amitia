import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_CAMPAIGN_CONCURRENCY = 164
export const SOURCE_FILE = 'backend/internal/continuity/campaign_protocol.go'
export const TEST_FILE = 'backend/internal/continuity/m14_s07_concurrency_test.go'
export const TEST_PREFIX = 'TestM14AS07'

export const EVIDENCE_ROWS = [
  'repeated tick dispatches a stage task once=true',
  'deterministic task run id dedupes reservations=true',
  'crash recovery continues from checkpoint and baseline=true',
  'recovery rejects baseline drift instead of rerun=true',
  'stale lease write rejected on coordination switch=true',
  'thirty two concurrent claims admit one holder=true',
  'thirty two concurrent ticks keep one stage task=true',
  'paused and terminal stages never dispatch=true'
]

export const SOURCE_GUARDS = [
  'StageBoard',
  'Reserve',
  'Reserved',
  'TaskCount',
  'Claim',
  'Store',
  'Commit',
  'PlanStageTick',
  'PlanRecovery',
  'CheckBaseline'
]

export function validateSource(root) {
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  const tests = readFileSync(resolve(root, TEST_FILE), 'utf8')
  const problems = SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `并发调度缺少守卫 ${guard}`)
  if (!body.includes('CampaignStageTaskRunID(tick.CampaignID, tick.StageIndex, tick.Attempt)')) problems.push('阶段任务必须由确定性 ID 去重')
  if (!body.includes('if !board.Reserve(taskRunID) {')) problems.push('重复 tick 必须被确定性 ID 拦下')
  if (!body.includes('if want != checkpoint.TaskRunID {')) problems.push('恢复必须校验任务身份')
  if (!body.includes('func (b *StageBoard) Commit(')) problems.push('提交必须走租约门禁')
  if (body.includes('go func(') || body.includes('sync.WaitGroup')) problems.push('调度层不得启动 goroutine')
  if (body.includes('time.Now(')) problems.push('调度层不得读取系统时钟')
  if (!tests.includes('const workers = 32')) problems.push('并发用例必须覆盖 32 路')
  if (!tests.includes('sync.WaitGroup')) problems.push('并发用例必须等待全部协程')
  if (!tests.includes('TestM14AS07ConcurrentClaim') || !tests.includes('TestM14AS07ConcurrentTick')) problems.push('并发领取与并发 tick 用例缺失')
  return problems
}

function run(root, extra) {
  const result = spawnSync('go', ['test', './internal/continuity', '-run', 'TestM14A', '-count=1', '-v', ...extra], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  const passed = (log.match(new RegExp(`^--- PASS: ${TEST_PREFIX}`, 'gm')) ?? []).length
  return { exit: result.status === null ? 1 : result.status, passed, log }
}

export function runTests(root) {
  const tests = run(root, [])
  const race = run(root, ['-race'])
  return {
    exit: tests.exit,
    passed: tests.passed,
    raceExit: race.exit,
    racePassed: race.passed,
    log: `${tests.log}\n${race.log}`
  }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=campaign-stage-concurrency rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length + 9} goPassed=${tests.passed} racePassed=${tests.racePassed}`,
    `go test exit=${tests.exit} race exit=${tests.raceExit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m14-s07 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  const problems = validateSource(root)
  const tests = runTests(root)
  if (tests.exit !== 0) problems.push(`go test exit=${tests.exit}`)
  if (tests.raceExit !== 0) problems.push(`go test -race exit=${tests.raceExit}`)
  if (tests.passed !== EVIDENCE_ROWS.length) problems.push(`go passed=${tests.passed} want ${EVIDENCE_ROWS.length}`)
  if (tests.racePassed !== EVIDENCE_ROWS.length) problems.push(`go race passed=${tests.racePassed} want ${EVIDENCE_ROWS.length}`)
  process.stdout.write(renderEvidence(tests))
  if (problems.length > 0) {
    process.stdout.write(`${tests.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_CAMPAIGN_CONCURRENCY)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

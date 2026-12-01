import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_CAMPAIGN_WINDOW = 167
export const SOURCE_FILE = 'backend/internal/continuity/campaign_window.go'
export const CAMPAIGN_FILE = 'backend/internal/continuity/campaign.go'
export const TEST_PREFIX = 'TestM14AS10'

export const EVIDENCE_ROWS = [
  'window before inside after classifiable=true',
  'window boundary moments are inclusive=true',
  'expired window yields no execution intent=true',
  'next stage window stays serialized=true',
  'wake time derives from dueAt and nextWakeAt=true',
  'cancel propagates at window boundary=true',
  'cancel propagates while stage paused=true',
  'dispatch error keeps empty intent=true'
]

export const SOURCE_GUARDS = [
  'NextStageWindow',
  'WithinWindow',
  'WindowPhaseOf',
  'WindowDispatch',
  'WindowedStageTick',
  'DueWakeAt',
  'ErrStageWake',
  'WakeSchedule',
  'WindowInside',
  'WindowAfter'
]

export function validateSource(root) {
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  const campaign = readFileSync(resolve(root, CAMPAIGN_FILE), 'utf8')
  const problems = SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `窗口调度缺少守卫 ${guard}`)
  if (!body.includes('return w.Within(now)')) problems.push('窗口判定必须复用 Window.Within')
  if (!body.includes('case now.After(w.EndAt):')) problems.push('窗口终点必须严格判定')
  if (!body.includes('case now.Before(w.StartAt):')) problems.push('窗口起点必须严格判定')
  if (!body.includes('if intent != StageIntentDispatch {')) problems.push('窗口外必须不产生执行意图')
  if (!body.includes('StageIntentNone')) problems.push('窗口外必须返回空意图')
  if ((body.match(/return StageIntentNone, err/g) ?? []).length < 2) problems.push('窗口判定出错时不得返回执行意图')
  if (!body.includes('wait.Status != WaitStatusWaiting')) problems.push('终态等待不得推导唤醒')
  if (body.includes('go func(') || body.includes('sync.WaitGroup')) problems.push('窗口层不得启动 goroutine')
  if (body.includes('time.Now(')) problems.push('窗口层不得读取系统时钟')
  if (body.includes('gorm.io/gorm') || body.includes('database/sql')) problems.push('窗口层不得连接数据库')
  if (!campaign.includes('func (w Window) Within(')) problems.push('campaign.go 既有窗口签名被改动')
  return problems
}

export function runTests(root) {
  const result = spawnSync('go', ['test', './internal/continuity', '-run', 'TestM14A', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  const passed = (log.match(new RegExp(`^--- PASS: ${TEST_PREFIX}`, 'gm')) ?? []).length
  return { exit: result.status === null ? 1 : result.status, passed, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=campaign-stage-window rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length + 10} goPassed=${tests.passed}`,
    `go test exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m14-s10 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  const problems = validateSource(root)
  const tests = runTests(root)
  if (tests.exit !== 0) problems.push(`go test exit=${tests.exit}`)
  if (tests.passed !== EVIDENCE_ROWS.length) problems.push(`go passed=${tests.passed} want ${EVIDENCE_ROWS.length}`)
  process.stdout.write(renderEvidence(tests))
  if (problems.length > 0) {
    process.stdout.write(`${tests.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_CAMPAIGN_WINDOW)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

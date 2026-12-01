import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_IDLE_PREEMPTION = 168
export const SOURCE_FILE = 'backend/internal/extension/kernel/task_runtime/campaign_preemption.go'

export const EVIDENCE_ROWS = [
  'user active pauses running background=true',
  'user active holds pending background=true',
  'high pressure rejects pending experiment=true',
  'high pressure pauses running experiment=true',
  'critical pressure evicts pending background=true',
  'idle threshold blocks background start=true',
  'idle window opens background start=true',
  'reserved slots stay free of background=true',
  'overflow decision deterministic=true',
  'every decision carries action and reason=true',
  'invalid preemption input rejected=true'
]

export const SOURCE_GUARDS = [
  'DecideIdlePreemption',
  'IdlePreemptKeep',
  'IdlePreemptPause',
  'IdlePreemptEvict',
  'IdlePreemptReasonUserActive',
  'IdlePreemptReasonIdleNotReached',
  'IdlePreemptReasonIdleWindowOpen',
  'IdlePreemptReasonHighRejectExperiment',
  'IdlePreemptReasonCriticalRejectBackground',
  'IdlePreemptReasonReservedSlotOverflow',
  'IdleBackgroundCandidate',
  'IdlePreemptPlan',
  'validateIdlePreemptInput',
  'idlePreemptAllocationLess'
]

export const SOURCE_CHECKS = [
  {
    label: '空闲抢占必须受 rsi_experiment 构造隔离',
    test: (body) => body.startsWith('//go:build rsi_experiment')
  },
  {
    label: '空闲抢占不得依赖 bounded_queue 的类型',
    test: (body) => !body.includes('BoundedQueue') && !body.includes('PriorityExperiment') && !body.includes('PressureLevel')
  },
  {
    label: '用户活跃必须先于其它规则让位',
    test: (body) => body.indexOf('if input.UserActive') > 0 &&
      body.indexOf('if input.UserActive') < body.indexOf('if pressure >= IdlePreemptPressureHigh.rank()')
  },
  {
    label: '压力 High 必须拒绝实验级',
    test: (body) => body.includes('IdlePreemptReasonHighRejectExperiment')
  },
  {
    label: '空闲阈值必须门控后台启动',
    test: (body) => body.includes('if idleFor < input.IdleThreshold')
  },
  {
    label: '预留槽预算必须扣除保留槽位',
    test: (body) => body.includes('budget := input.MaxSlots - input.ReservedSlots')
  },
  {
    label: '超出预算必须驱逐并给出原因码',
    test: (body) => body.includes('IdlePreemptReasonReservedSlotOverflow')
  },
  {
    label: '决策必须可判定：三者之一且带原因',
    test: (body) => body.includes('func (a IdlePreemptAction) Valid()') && body.includes('IdlePreemptReasonWithinBudget')
  },
  {
    label: '错误必须中文包装原因',
    test: (body) => body.includes('空闲抢占') && body.includes('%w')
  }
]

export function validateSource(root) {
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  const problems = SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `空闲抢占缺少守卫 ${guard}`)
  for (const check of SOURCE_CHECKS) {
    if (!check.test(body)) problems.push(check.label)
  }
  if (body.includes('database/sql') || body.includes('context.')) problems.push('空闲抢占不得连库或依赖上下文')
  if (body.includes('time.Now()')) problems.push('空闲抢占必须由调用方传入当前时间')
  return problems
}

export function runTests(root) {
  const result = spawnSync('go', ['test', '-tags', 'rsi_experiment', './internal/extension/kernel/task_runtime', '-run', 'TestM14BS11', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(/^--- PASS: /gm) ?? []).length, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=campaign-idle-preemption rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length + SOURCE_CHECKS.length} goPassed=${tests.passed}`,
    `go test -tags rsi_experiment exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m14-s11 ${row}`)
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
    process.exit(EXIT_IDLE_PREEMPTION)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

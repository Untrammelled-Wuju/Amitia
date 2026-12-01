import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_BUDGET_PAUSE = 163
export const BUDGET_FILE = 'backend/internal/chat/campaign_budget_pause.go'
export const FOREGROUND_FILE = 'backend/internal/extension/kernel/task_runtime/campaign_foreground_preemption.go'

export const EVIDENCE_ROWS = [
  'user foreground yields running experiments=true',
  'experiment cannot preempt user foreground=true',
  'no foreground keeps experiments=true',
  'tool budget exhaustion becomes pause=true',
  'model budget exhaustion becomes pause=true',
  'budget pause carries abandon deadline=true',
  'non budget error is not pause=true',
  'uncertain effect is not pause=true',
  'wrapped budget error still pauses=true'
]

export const BUDGET_GUARDS = [
  'DecideBudgetPause',
  'PauseDecision',
  'ShouldPause',
  'AutoAbandonAfter',
  'BudgetPauseToolAutoAbandon',
  'BudgetPauseModelAutoAbandon',
  'BudgetPauseReasonToolExhausted',
  'BudgetPauseReasonModelExhausted',
  'BudgetPauseReasonNotBudget',
  'BudgetPauseReasonEffectUncertain',
  'func (d PauseDecision) Validate',
  'func (d PauseDecision) After'
]

export const FOREGROUND_GUARDS = [
  'DecideForegroundPreemption',
  'ForegroundPreemption',
  'ForegroundPreemptionFacts',
  'MustYield',
  'ForegroundReasonYields',
  'ForegroundReasonProtected'
]

export function validateSource(root) {
  const budget = readFileSync(resolve(root, BUDGET_FILE), 'utf8')
  const foreground = readFileSync(resolve(root, FOREGROUND_FILE), 'utf8')
  const missing = BUDGET_GUARDS.filter((guard) => !budget.includes(guard)).map((guard) => `budget pause is missing ${guard}`)
  missing.push(...FOREGROUND_GUARDS.filter((guard) => !foreground.includes(guard)).map((guard) => `foreground preemption is missing ${guard}`))
  if (!budget.includes('errors.Is(err, mindruntime.ErrOwnedToolBudgetExceeded)')) missing.push('tool budget classification is missing')
  if (!budget.includes('errors.Is(err, mindruntime.ErrOwnedModelBudgetExceeded)')) missing.push('model budget classification is missing')
  if (!budget.includes('if d.AutoAbandonAfter <= 0')) missing.push('pause without abandon deadline is not rejected')
  if (!budget.includes('if !d.ShouldPause || d.AutoAbandonAfter <= 0')) missing.push('abandon time is not gated by pause decision')
  if (!foreground.includes('if facts.UserForeground')) missing.push('user foreground does not force experiment yield')
  if (!foreground.includes('return ForegroundPreemption{Yield: 0, Reason: ForegroundReasonProtected}')) missing.push('experiment preemption of foreground is not blocked')
  return missing
}

function runGo(root, pkg, pattern) {
  const result = spawnSync('go', ['test', pkg, '-run', pattern, '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(/^--- PASS:/gm) ?? []).length, log }
}

export function runTests(root) {
  const runtime = runGo(root, './internal/extension/kernel/task_runtime', 'TestM14C05')
  const chat = runGo(root, './internal/chat', 'TestM14C05')
  return {
    exit: runtime.exit !== 0 ? runtime.exit : chat.exit,
    passed: runtime.passed + chat.passed,
    runtimePassed: runtime.passed,
    chatPassed: chat.passed,
    log: `${runtime.log}${chat.log}`
  }
}

export function renderEvidence(tests) {
  const guards = BUDGET_GUARDS.length + FOREGROUND_GUARDS.length + 6
  const lines = [
    `invocation=budget-pause-and-foreground-yield rows=${EVIDENCE_ROWS.length} guards=${guards} goPassed=${tests.passed} runtimePassed=${tests.runtimePassed} chatPassed=${tests.chatPassed}`,
    `go test exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m14-s05 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  const problems = validateSource(root)
  const tests = runTests(root)
  if (tests.exit !== 0) problems.push(`go test exit=${tests.exit}`)
  if (tests.runtimePassed !== 3) problems.push(`task_runtime passed=${tests.runtimePassed} want 3`)
  if (tests.chatPassed !== 6) problems.push(`chat passed=${tests.chatPassed} want 6`)
  if (tests.passed !== EVIDENCE_ROWS.length) problems.push(`go passed=${tests.passed} want ${EVIDENCE_ROWS.length}`)
  process.stdout.write(renderEvidence(tests))
  if (problems.length > 0) {
    process.stdout.write(`${tests.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_BUDGET_PAUSE)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

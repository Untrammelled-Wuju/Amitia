import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_RECONCILIATION = 162
export const SOURCE_FILE = 'backend/internal/extension/kernel/task_runtime/campaign_reconciliation.go'
export const JOURNAL_FILE = 'backend/internal/devicemesh/executionjournal/reconciling_state.go'

export const EVIDENCE_ROWS = [
  'absent stays queued without retry=true',
  'retryable allows auto retry=true',
  'settled completes without retry=true',
  'in flight forbids auto retry=true',
  'ambiguous maps to recovery required=true',
  'blocked maps to manual intervention=true',
  'unknown effect never settles=true',
  'ledger settled vs reconciliation retryable blocks=true',
  'ledger retryable vs reconciliation settled blocks=true',
  'only retryable auto retries=true',
  'invalid reconcile input rejected=true',
  'stage and run status stay consistent=true'
]

export const SOURCE_GUARDS = [
  'DecideCampaignReconciliation',
  'CampaignReconcileConflicts',
  'CampaignReconcileAbsent',
  'CampaignReconcileRetryable',
  'CampaignReconcileSettled',
  'CampaignReconcileInFlight',
  'CampaignReconcileAmbiguous',
  'CampaignReconcileBlocked',
  'CampaignStageNeedsReconciliation',
  'RunStatusRecoveryRequired',
  'RunStatusManualIntervention',
  'RequiresManualReview'
]

export const JOURNAL_GUARDS = [
  "ReconcilingAbsent    ReconcilingState = \"absent\"",
  "ReconcilingRetryable ReconcilingState = \"retryable\"",
  "ReconcilingSettled   ReconcilingState = \"settled\"",
  "ReconcilingInFlight  ReconcilingState = \"in_flight\"",
  "ReconcilingAmbiguous ReconcilingState = \"ambiguous\"",
  "ReconcilingBlocked   ReconcilingState = \"blocked\"",
  'return s == ReconcilingRetryable'
]

export const SOURCE_CHECKS = [
  {
    label: '阶段核对必须是纯函数且不受构建标签限制',
    test: (body) => !body.startsWith('//go:build')
  },
  {
    label: '自动重试必须仅限 retryable',
    test: (body) => body.includes('return s == CampaignReconcileRetryable')
  },
  {
    label: '人工范围必须覆盖 in_flight、ambiguous 与 blocked',
    test: (body) => body.includes('s == CampaignReconcileInFlight || s == CampaignReconcileAmbiguous || s == CampaignReconcileBlocked')
  },
  {
    label: '未知副作用不得停留在其它结论',
    test: (body) => body.includes('evidence.EffectUnknown && evidence.State != CampaignReconcileAmbiguous && evidence.State != CampaignReconcileBlocked')
  },
  {
    label: '账与核对结论相反必须升级 blocked',
    test: (body) => body.includes('CampaignReconcileReasonConflict') && body.includes('CampaignReconcileConflicts(evidence)')
  },
  {
    label: '阶段核对不得连库或依赖上下文',
    test: (body) => !body.includes('database/sql') && !body.includes('context.')
  },
  {
    label: '错误必须中文包装原因',
    test: (body) => body.includes('阶段核对') && body.includes('%w')
  },
  {
    label: '阶段核对不得反向依赖 continuity',
    test: (body) => !body.includes('internal/continuity')
  }
]

export function validateSource(root) {
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  const journal = readFileSync(resolve(root, JOURNAL_FILE), 'utf8')
  const problems = SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `阶段核对缺少守卫 ${guard}`)
  for (const check of SOURCE_CHECKS) {
    if (!check.test(body)) problems.push(check.label)
  }
  for (const guard of JOURNAL_GUARDS) {
    if (!journal.includes(guard)) problems.push(`journal 六态契约漂移: ${guard}`)
  }
  return problems
}

function runOnce(root, tagged) {
  const args = ['test']
  if (tagged) args.push('-tags', 'rsi_experiment')
  args.push('./internal/extension/kernel/task_runtime', '-run', 'TestM14BS06', '-count=1', '-v')
  const result = spawnSync('go', args, {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(/^--- PASS: /gm) ?? []).length, log }
}

export function runTests(root) {
  const plain = runOnce(root, false)
  const tagged = runOnce(root, true)
  const exit = plain.exit !== 0 ? plain.exit : tagged.exit
  return { exit, plain, tagged, passed: plain.passed + tagged.passed, log: `${plain.log}${tagged.log}` }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=campaign-stage-reconciliation rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length + SOURCE_CHECKS.length + JOURNAL_GUARDS.length} goPassed=${tests.passed}`,
    `go test exit=${tests.plain.exit}`,
    `go test -tags rsi_experiment exit=${tests.tagged.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m14-s06 ${row}`)
  return lines.join('\n') + '\n'
}

export function main(root = repoRoot) {
  const problems = validateSource(root)
  const tests = runTests(root)
  process.stdout.write(renderEvidence(tests))
  if (tests.exit !== 0) problems.push(`go test exit=${tests.exit}`)
  if (tests.plain.passed !== EVIDENCE_ROWS.length) problems.push(`go passed=${tests.plain.passed} want ${EVIDENCE_ROWS.length}`)
  if (tests.tagged.passed !== EVIDENCE_ROWS.length) problems.push(`go -tags rsi_experiment passed=${tests.tagged.passed} want ${EVIDENCE_ROWS.length}`)
  if (tests.passed !== EVIDENCE_ROWS.length * 2) problems.push(`go total passed=${tests.passed} want ${EVIDENCE_ROWS.length * 2}`)
  if (problems.length > 0) {
    process.stdout.write(`${tests.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_RECONCILIATION)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

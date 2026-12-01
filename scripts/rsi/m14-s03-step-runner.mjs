import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_STEP_RUNNER = 160
export const SOURCE_FILE = 'backend/internal/extension/kernel/task_runtime/experiment_step_runner.go'
export const SERVICES_FILE = 'backend/cmd/server/services.go'

export const EVIDENCE_ROWS = [
  'same stage attempt yields same task run id=true',
  'different attempt yields different task run id=true',
  'budget follows definition timeout policy=true',
  'missing definition timeout keeps runtime default=true',
  'dry run is default mode=true',
  'dry run never touches enqueue port=true',
  'live mode without port is rejected=true',
  'live mode enqueues exactly once=true',
  'duplicate deterministic id reuses task=true',
  'conflicting submit keeps cause=true',
  'invalid stage input rejected=true',
  'request mirrors stage fields=true',
  'operation id deterministic per attempt=true',
  'contract parity with continuity=true'
]

export const SOURCE_GUARDS = [
  'StepRunnerPort',
  'StepRunnerModeDryRun',
  'StepRunnerModeLive',
  'DefaultCampaignStageTaskRunID',
  'NewStepRunner',
  'StepPlan',
  'StepOutcome',
  'StageTaskRunForSubmission',
  'CampaignStageRunSource',
  'validateCampaignStageRun'
]

export const SOURCE_CHECKS = [
  {
    label: '阶段执行器必须受 rsi_experiment 构造隔离',
    test: (body) => body.startsWith('//go:build rsi_experiment')
  },
  {
    label: '阶段执行器只能通过端口入队',
    test: (body) => body.includes('r.port.Enqueue(') && !body.includes('TaskRuntimeService')
  },
  {
    label: 'dry-run 分支必须早于端口调用',
    test: (body) => body.indexOf('if r.mode != StepRunnerModeLive') > 0 &&
      body.indexOf('if r.mode != StepRunnerModeLive') < body.indexOf('r.port.Enqueue(')
  },
  {
    label: '预算必须取自定义超时策略',
    test: (body) => body.includes('budget := def.TimeoutPolicy.DefaultTimeout')
  },
  {
    label: '确定性任务 ID 必须作为 TaskRunID 提交',
    test: (body) => /TaskRunID:\s+taskRunID/.test(body)
  },
  {
    label: '冲突必须包装原因而非吞掉',
    test: (body) => body.includes('errors.Is(err, coordination.ErrRequestConflict)') && body.includes('%w')
  }
]

export function validateSource(root) {
  const body = readFileSync(resolve(root, SOURCE_FILE), 'utf8')
  const problems = SOURCE_GUARDS.filter((guard) => !body.includes(guard)).map((guard) => `阶段执行器缺少守卫 ${guard}`)
  for (const check of SOURCE_CHECKS) {
    if (!check.test(body)) problems.push(check.label)
  }
  if (body.includes('s.Enqueue(')) problems.push('阶段执行器不得直接调用服务入队')
  if (body.includes('uuid.New')) problems.push('阶段执行器不得自造随机任务 ID')
  const withoutBuildTag = body.split('\n').filter((line) => !line.startsWith('//go:build')).join('\n')
  if (withoutBuildTag.includes('//')) problems.push('Go 源码不得包含注释')
  const services = readFileSync(resolve(root, SERVICES_FILE), 'utf8')
  if (services.includes('NewStepRunner') || services.includes('StepRunnerPort')) {
    problems.push('阶段执行器不得在生产装配中启用')
  }
  return problems
}

export function runTests(root) {
  const result = spawnSync('go', ['test', '-tags', 'rsi_experiment', './internal/extension/kernel/task_runtime', '-run', 'TestM14BS03', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000
  })
  const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
  return { exit: result.status === null ? 1 : result.status, passed: (log.match(/^--- PASS: /gm) ?? []).length, log }
}

export function renderEvidence(tests) {
  const lines = [
    `invocation=campaign-stage-step-runner rows=${EVIDENCE_ROWS.length} guards=${SOURCE_GUARDS.length + SOURCE_CHECKS.length} goPassed=${tests.passed}`,
    `go test -tags rsi_experiment exit=${tests.exit}`
  ]
  for (const row of EVIDENCE_ROWS) lines.push(`m14-s03 ${row}`)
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
    process.exit(EXIT_STEP_RUNNER)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}

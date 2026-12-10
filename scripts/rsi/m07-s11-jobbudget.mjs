import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { repoRoot } from './toolchain-preflight.mjs'
import { renderRetiredEvidence, verifyRetiredGate } from './lib/retired-gate.mjs'

export const CARD_PREFIX = 'm07-s11'
export const EXIT_JOBBUDGET = 83

export const RETIREMENT = Object.freeze({
  reason: 'JobBudget/PlanJobBudget 与宿主资源准入 validateCloudHostResourceLimits 重复，def0b062 工单 A3 已删除',
  ledger: ['Amitia_Harness_RSI_继续推进开发文档_20261207.md:1820'],
  absent: [
    'internal/extension/kernel/task_runtime/job_budget.go',
    'internal/extension/kernel/task_runtime/job_budget_test.go'
  ],
  orphanSymbols: ['PlanJobBudget', 'JobBudget'],
  successors: [
    { file: 'internal/extension/kernel/task_runtime/host_resource_admission.go', symbol: 'validateCloudHostResourceLimits' }
  ],
  successorTests: { packagePath: './internal/extension/kernel/task_runtime', runPattern: 'TestRound2[67]', minPassed: 5 }
})

export function validateSource(root) {
  return verifyRetiredGate(root, RETIREMENT).problems
}

export function runRetirement(root) {
  return verifyRetiredGate(root, RETIREMENT)
}

export function main(root = repoRoot) {
  const evidence = runRetirement(root)
  process.stdout.write(renderRetiredEvidence(CARD_PREFIX, RETIREMENT, evidence))
  if (evidence.problems.length > 0) {
    for (const problem of evidence.problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_JOBBUDGET)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main()
}

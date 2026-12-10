import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { repoRoot } from './toolchain-preflight.mjs'
import { renderRetiredEvidence, verifyRetiredGate } from './lib/retired-gate.mjs'

export const CARD_PREFIX = 'm07-s13'
export const EXIT_NETBUDGET = 85

export const RETIREMENT = Object.freeze({
  reason: 'NetworkBucket/NetworkBudget 生产零引用，仅自身实现与测试自持，def0b062 工单 A2 已删除',
  ledger: ['Amitia_Harness_RSI_继续推进开发文档_20261207.md:1819'],
  absent: [
    'internal/extension/kernel/task_runtime/network_budget.go',
    'internal/extension/kernel/task_runtime/network_budget_test.go'
  ],
  orphanSymbols: ['NetworkBucket', 'NetworkBudget'],
  successors: []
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
    process.exit(EXIT_NETBUDGET)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main()
}

import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { repoRoot } from './toolchain-preflight.mjs'
import { renderRetiredEvidence, verifyRetiredGate } from './lib/retired-gate.mjs'

export const CARD_PREFIX = 'm07-s14'
export const EXIT_RATELIMIT = 86

export const RETIREMENT = Object.freeze({
  reason: 'task_runtime.EventLimiter 未接线（service 字段已移除），def0b062 工单 A2 已删除；限流语义由 execution.RateLimiter 承担',
  ledger: ['Amitia_Harness_RSI_继续推进开发文档_20261207.md:1819'],
  absent: [
    'internal/extension/kernel/task_runtime/event_rate_limit.go',
    'internal/extension/kernel/task_runtime/event_rate_limit_test.go'
  ],
  orphanSymbols: ['EventLimiter'],
  successors: [
    { file: 'internal/extension/kernel/execution/rate_limit.go', symbol: 'type RateLimiter' }
  ],
  successorTests: { packagePath: './internal/extension/kernel/execution', runPattern: 'TestRateLimiter', minPassed: 10 }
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
    process.exit(EXIT_RATELIMIT)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main()
}

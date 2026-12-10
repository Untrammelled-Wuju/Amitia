import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { repoRoot } from './toolchain-preflight.mjs'
import { renderRetiredEvidence, verifyRetiredGate } from './lib/retired-gate.mjs'

export const CARD_PREFIX = 'm07-s09'
export const EXIT_CPUQUOTA = 81

export const RETIREMENT = Object.freeze({
  reason: 'cpu_quota 与生产 platform/process cgroup 写入重复，def0b062 工单 A4 已删除',
  ledger: ['Amitia_Harness_RSI_继续推进开发文档_20261207.md:1832'],
  absent: [
    'internal/extension/kernel/task_runtime/cpu_quota.go',
    'internal/extension/kernel/task_runtime/cpu_quota_test.go'
  ],
  orphanSymbols: ['ApplyCPUQuota'],
  successors: [
    { file: 'internal/platform/process/process_start_linux.go', symbol: 'startProcessTreeWithLimits' }
  ],
  successorTests: { packagePath: './internal/platform/process', runPattern: 'TestRound28|TestRound30', minPassed: 3 }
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
    process.exit(EXIT_CPUQUOTA)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main()
}

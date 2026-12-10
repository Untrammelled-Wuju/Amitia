import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { repoRoot } from './toolchain-preflight.mjs'
import { renderRetiredEvidence, verifyRetiredGate } from './lib/retired-gate.mjs'

export const CARD_PREFIX = 'm07-s05'
export const EXIT_PROFILES = 77

export const RETIREMENT = Object.freeze({
  reason: 'quota_profiles 闭包无外部引用，与平台/宿主配额路径重复，def0b062 工单 A6 已删除',
  ledger: ['Amitia_Harness_RSI_继续推进开发文档_20261207.md:1833'],
  absent: [
    'internal/extension/kernel/task_runtime/quota_profiles.go',
    'internal/extension/kernel/task_runtime/quota_profiles_test.go'
  ],
  orphanSymbols: ['ResolveQuotaProfile', 'ConfigureQuotaCeiling', 'QuotaProfile'],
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
    process.exit(EXIT_PROFILES)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main()
}

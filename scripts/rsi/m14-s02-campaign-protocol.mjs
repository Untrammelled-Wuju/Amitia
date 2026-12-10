import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { repoRoot } from './toolchain-preflight.mjs'
import { renderRetiredEvidence, verifyRetiredGate } from './lib/retired-gate.mjs'

export const CARD_PREFIX = 'm14-s02'
export const EXIT_CAMPAIGN_PROTOCOL = 159

export const RETIREMENT = Object.freeze({
  reason: 'internal/continuity/campaign_protocol.go 阶段协议实现已按台账 1580 条删除，协议校验由 task_runtime 步骤执行器承接',
  ledger: ['Amitia_Harness_RSI_继续推进开发文档_20261207.md:1580'],
  absent: [
    'internal/continuity/campaign_protocol.go',
    'internal/continuity/m14_s02_protocol_test.go'
  ],
  orphanSymbols: ['CampaignStageIDPrefix', 'ValidateStageBinding'],
  successors: [
    { file: 'internal/extension/kernel/task_runtime/experiment_step_runner.go', symbol: 'validateCampaignStageRun' },
    { file: 'internal/extension/kernel/task_runtime/experiment_step_runner.go', symbol: 'CampaignStageRunSource' }
  ],
  successorTests: { packagePath: './internal/extension/kernel/task_runtime', runPattern: 'TestM14BS03', minPassed: 13 }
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
    process.exit(EXIT_CAMPAIGN_PROTOCOL)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main()
}

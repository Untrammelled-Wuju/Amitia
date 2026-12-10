import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { repoRoot } from './toolchain-preflight.mjs'
import { renderRetiredEvidence, verifyRetiredGate } from './lib/retired-gate.mjs'

export const CARD_PREFIX = 'm14-s07'
export const EXIT_CAMPAIGN_CONCURRENCY = 164

export const RETIREMENT = Object.freeze({
  reason: 'internal/continuity/campaign_protocol.go 并发语义实现已按台账 1580 条删除，并发去重由 task_runtime 阶段提交去重承接',
  ledger: ['Amitia_Harness_RSI_继续推进开发文档_20261207.md:1580'],
  absent: [
    'internal/continuity/campaign_protocol.go',
    'internal/continuity/m14_s07_concurrency_test.go'
  ],
  orphanSymbols: ['CampaignStageIDPrefix', 'ValidateStageBinding'],
  successors: [
    { file: 'internal/extension/kernel/task_runtime/campaign_stage_dedupe.go', symbol: 'DecideStageTaskSubmission' }
  ],
  successorTests: { packagePath: './internal/extension/kernel/task_runtime', runPattern: 'TestM14C09', minPassed: 5 }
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
    process.exit(EXIT_CAMPAIGN_CONCURRENCY)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main()
}

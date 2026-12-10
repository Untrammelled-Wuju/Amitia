import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { repoRoot } from './toolchain-preflight.mjs'
import { renderRetiredEvidence, verifyRetiredGate } from './lib/retired-gate.mjs'

export const CARD_PREFIX = 'm14-s10'
export const EXIT_CAMPAIGN_WINDOW = 167

export const RETIREMENT = Object.freeze({
  reason: 'internal/continuity/campaign_window.go 窗口实现已按台账 1580 条删除，恢复窗口/基线校验由 task_runtime 恢复资格判定承接',
  ledger: ['Amitia_Harness_RSI_继续推进开发文档_20261207.md:1580'],
  absent: [
    'internal/continuity/campaign_window.go',
    'internal/continuity/m14_s10_window_test.go'
  ],
  orphanSymbols: ['BaselineRevision', 'LeaseUsable'],
  successors: [
    { file: 'internal/extension/kernel/task_runtime/campaign_recovery.go', symbol: 'func (b ResumeBaseline) Validate() error' }
  ],
  successorTests: { packagePath: './internal/extension/kernel/task_runtime', runPattern: 'TestM14C04', minPassed: 11 }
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
    process.exit(EXIT_CAMPAIGN_WINDOW)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main()
}

import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { repoRoot } from './toolchain-preflight.mjs'
import { renderRetiredEvidence, verifyRetiredGate } from './lib/retired-gate.mjs'

export const CARD_PREFIX = 'm06-s12'
export const EXIT_HOT_GRANT = 76

export const RETIREMENT = Object.freeze({
  reason: 'HotResidency 的 grant/租约语义未接线，常驻语义已由 IdleReaper.WithResidentCheck + Installer.SetResident 覆盖，按台账 2822 条 #2 删除',
  ledger: ['Amitia_Harness_RSI_继续推进开发文档_20261207.md:2822'],
  absent: [
    'internal/extension/kernel/enablement/hot.go',
    'internal/extension/kernel/enablement/hot_test.go'
  ],
  orphanSymbols: ['HotResidency', 'HotGrant', 'IssueGrant', 'AcquireWithGrant'],
  successors: [
    { file: 'internal/extension/kernel/enablement/activation.go', symbol: 'func (i *Installer) SetResident(' },
    { file: 'internal/extension/kernel/enablement/idle.go', symbol: 'func (r *IdleReaper) WithResidentCheck(' }
  ],
  successorTests: { packagePath: './internal/extension/kernel/enablement', runPattern: 'TestR08SweeperReclaimsIdleAndKeepsExplicitResident', minPassed: 1 }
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
    process.exit(EXIT_HOT_GRANT)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main()
}

import assert from 'node:assert/strict'
import { mkdtempSync, mkdirSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  EVIDENCE_ROWS,
  EXIT_LEDGER_OWNERSHIP,
  SOURCE_GUARDS,
  countLedgerDeclarations,
  leaseFencing,
  replayGate,
  statePartition,
  validateSource
} from '../t07-s01-ledger-ownership.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/t-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('T07S01 退出码独占登记值', () => {
  assert.equal(EXIT_LEDGER_OWNERSHIP, 228)
  assert.equal(cardById('T07-S01').exitCode, EXIT_LEDGER_OWNERSHIP)
})

test('T07S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 2)
})

test('T07S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('T07S01 账本裁决权唯一且四态划分正确', () => {
  assert.equal(countLedgerDeclarations(repoRoot), 1)
  const partition = statePartition(repoRoot)
  assert.equal(partition.states, 4)
  assert.equal(partition.ambiguousPending, true)
  assert.equal(partition.ambiguousUnknown, true)
  assert.equal(partition.terminalCommitted, true)
  assert.equal(partition.terminalRejected, true)
  assert.equal(partition.terminalOther, false)
})

test('T07S01 重放门禁与租约围栏真实存在', () => {
  const replay = replayGate(repoRoot)
  assert.equal(replay.gated, true)
  assert.equal(replay.shadowPredicateCalls, 1)
  const lease = leaseFencing(repoRoot)
  assert.equal(lease.renewChecksOwner, true)
  assert.equal(lease.renewRejectsExpired, true)
})

test('T07S01 渲染包含全部证据行与退出码', () => {
  const card = cardById('T07-S01')
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 8 })
  assert.ok(text.includes('rows=10 exit=228 checks=8'))
  assert.equal((text.match(/t07-s01 /g) ?? []).length, 11)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('T07S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-t07s01-'))
  mkdirSync(resolve(root, 'backend/internal/devicemesh/executionjournal'), { recursive: true })
  writeFileSync(resolve(root, 'backend/internal/devicemesh/executionjournal/ledger.go'), 'package executionjournal\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('ledger.go')))
})

test('T07S01 已落盘报告通过 schema 校验', async () => {
  const { existsSync, readFileSync } = await import('node:fs')
  const path = resolve(repoRoot, 'artifacts/rsi/t-series/w4/T07-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 228)
})

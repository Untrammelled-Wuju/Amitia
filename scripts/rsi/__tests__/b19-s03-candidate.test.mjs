import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  ADAPTER_GATE_COUNT,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_CANDIDATE,
  EXPECTED_ADAPTER_COUNT,
  EXPECTED_ADAPTER_ERRORS,
  EXPECTED_APPROVAL_ORIGIN,
  EXPECTED_CONTROL,
  EXPECTED_GATES,
  EXPECTED_GENERATED_REASON,
  EXPECTED_UNVERIFIED_REASON,
  SOURCE_GUARDS,
  parseFlatRow,
  parseGateRows,
  parsePlanRows,
  parsePrefixedRows,
  tailValue,
  validateSource
} from '../b19-s03-candidate.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B19S03 退出码等于失败面 CANDIDATE 登记值', () => {
  assert.equal(EXIT_CANDIDATE, 242)
  assert.equal(card.exitCode, EXIT_CANDIDATE)
  assert.equal(card.face, 'CANDIDATE')
  assert.equal(card.worker, 'w3')
})

test('B19S03 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 11)
  assert.equal(SOURCE_GUARDS.length, 9)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(EXPECTED_GATES.length, 4)
  assert.equal(ADAPTER_GATE_COUNT, 3)
  assert.equal(EXPECTED_ADAPTER_COUNT, 14)
  assert.equal(EXPECTED_GATES.filter((gate) => gate.action === 'deny').length, 3)
  assert.equal(EXPECTED_GATES.filter((gate) => gate.action === 'require_approval').length, 1)
})

test('B19S03 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B19S03 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 12, status: 'PASSED' })
  assert.ok(text.includes('rows=11 exit=242'))
  assert.equal((text.match(/b19-s03 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B19S03 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b19-s03-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= SOURCE_GUARDS.length)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('acquisition/policy.go')))
})

test('B19S03 闸行解析保留动作与逐字原因', () => {
  const rows = [
    'gate=trust-blocked action=deny reasons=candidate trust level is blocked',
    'gate=sensitive-permission action=require_approval reasons=sensitive permission: filesystem.write',
    'gate=enable-existing action=allow_auto reasons=already installed, only enable required'
  ]
  const gates = parseGateRows(rows)
  assert.equal(gates['trust-blocked'].action, 'deny')
  assert.deepEqual(gates['trust-blocked'].reasons, ['candidate trust level is blocked'])
  assert.equal(gates['sensitive-permission'].action, 'require_approval')
  assert.equal(gates['sensitive-permission'].reasons[0], EXPECTED_GATES[3].reason)
  assert.equal(gates['enable-existing'].reasons[0], EXPECTED_CONTROL.reason)
})

test('B19S03 计划态行解析与 Adapter 行解析可靠', () => {
  const plans = parsePlanRows(['plan=trust-blocked autoAllowed=false needsApproval=false denied=true approvals=0'])
  assert.deepEqual(plans['trust-blocked'], { autoAllowed: 'false', needsApproval: 'false', denied: 'true', approvals: '0' })
  const rows = ['adapter trust=a: b', 'adapter verifiedAccepted=true generation=3 adapters=1', 'builtin adapters=14 toolAdapters=1 toolTrust=system installedIntoProduction=false']
  assert.equal(parsePrefixedRows(rows, 'adapter').trust, 'a: b')
  assert.equal(parseFlatRow(rows[2]).installedIntoProduction, 'false')
  assert.equal(tailValue('approvalOrigin=untrusted_approval_origin: x y', 'approvalOrigin'), 'untrusted_approval_origin: x y')
})

test('B19S03 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w3/B19-S03.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 242)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.gates, EXPECTED_GATES.length)
  assert.equal(report.coverage.adapterGates, ADAPTER_GATE_COUNT)
  assert.equal(report.coverage.controls, 1)
  assert.equal(report.coverage.installed, 0)
  const rows = report.rows.join('\n')
  for (const gate of EXPECTED_GATES) assert.ok(rows.includes(`gate=${gate.gate} action=${gate.action} reason=${gate.reason}`))
  assert.ok(rows.includes(EXPECTED_APPROVAL_ORIGIN))
  assert.ok(rows.includes(EXPECTED_UNVERIFIED_REASON))
  assert.ok(rows.includes(EXPECTED_GENERATED_REASON))
  assert.ok(rows.includes(EXPECTED_ADAPTER_ERRORS.external))
  assert.ok(rows.includes(EXPECTED_ADAPTER_ERRORS.builtinTrust))
})

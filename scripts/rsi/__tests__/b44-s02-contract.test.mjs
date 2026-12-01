import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_CONTRACT,
  EXPECTED_CONTRIB_STATUSES,
  EXPECTED_DESKTOP_TYPES,
  SOURCE_GUARDS,
  countCoreServiceIds,
  runDesktopContractProbe,
  validateSource
} from '../b44-s02-contract.mjs'
import { artifactPath, cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B44S02 退出码与失败面一致', () => {
  assert.equal(EXIT_CONTRACT, 241)
  assert.equal(card.exitCode, EXIT_CONTRACT)
  assert.equal(card.face, 'CONTRACT')
  assert.equal(card.negative, 'N1')
})

test('B44S02 守卫、证据与契约数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 5)
  assert.ok(SOURCE_GUARDS.length >= 4)
  assert.ok(ABSENT_GUARDS.length >= 3)
  assert.equal(EXPECTED_DESKTOP_TYPES.length, 6)
  assert.equal(EXPECTED_CONTRIB_STATUSES.length, 8)
})

test('B44S02 源码守卫全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B44S02 缺失锚点必须失败', () => {
  const root = mkdtempSync(tmpdir())
  assert.ok(validateSource(root).some((item) => item.includes('缺少锚点文件')))
})

test('B44S02 Core 目录没有桌面外壳能力', () => {
  const probe = runDesktopContractProbe(repoRoot)
  assert.equal(probe.coreServices.length, 1)
  assert.equal(probe.coreServices[0], 'CoreMemorySearchServiceID')
  assert.equal(countCoreServiceIds(repoRoot).length, 1)
})

test('B44S02 桌面贡献类型逐字冻结', () => {
  const probe = runDesktopContractProbe(repoRoot)
  assert.deepEqual(probe.types.desktopTypes, EXPECTED_DESKTOP_TYPES)
})

test('B44S02 贡献状态机逐字冻结', () => {
  const probe = runDesktopContractProbe(repoRoot)
  assert.deepEqual(probe.types.statuses, EXPECTED_CONTRIB_STATUSES)
})

test('B44S02 必需 IPC 通道全部存在', () => {
  const probe = runDesktopContractProbe(repoRoot)
  assert.equal(probe.hostKeysPresent, true)
  assert.ok(probe.ipc.hostChannels.some((item) => item.key === 'SNAPSHOT_APPLY'))
  assert.ok(probe.ipc.hostChannels.some((item) => item.key === 'ACTION_INVOKE'))
})

test('B44S02 渲染包含全部证据行', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 6, status: 'PASSED' })
  assert.ok(text.includes('rows=5 exit=241'))
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B44S02 报告通过 schema 校验', () => {
  const path = artifactPath(repoRoot, card)
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.desktopTypeCount, EXPECTED_DESKTOP_TYPES.length)
})

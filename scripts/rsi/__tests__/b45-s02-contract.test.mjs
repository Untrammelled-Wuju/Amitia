import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  CARD_ID,
  CONTRACT_TOKENS,
  EVIDENCE_ROWS,
  EXPECTED_CONTRACT_FILES,
  EXPECTED_TOTAL_DISABLED_TOKENS,
  EXIT_CONTRACT,
  contractRows,
  evaluate,
  validateSource
} from '../b45-s02-contract.mjs'
import { artifactPath, cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B45S02 退出码等于失败面 CONTRACT 登记值', () => {
  assert.equal(EXIT_CONTRACT, 241)
  assert.equal(card.exitCode, EXIT_CONTRACT)
  assert.equal(card.face, 'CONTRACT')
})

test('B45S02 契约锚点覆盖 HTTP、宿主、跨设备与双端运行时', () => {
  assert.equal(EXPECTED_CONTRACT_FILES.length, Object.keys(CONTRACT_TOKENS).length)
  assert.ok(EXPECTED_CONTRACT_FILES.includes('backend/internal/system/router.go'))
  assert.ok(EXPECTED_CONTRACT_FILES.includes('backend/internal/devicemesh/coordination/chat_management.go'))
  assert.ok(EXPECTED_CONTRACT_FILES.includes('front/src/runtime/runtime-adapter.ts'))
  assert.ok(EXPECTED_CONTRACT_FILES.includes('mobile_app/lib/core/backend_transport/routed_backend_service_api.dart'))
  assert.ok(EXPECTED_TOTAL_DISABLED_TOKENS >= 10)
})

test('B45S02 真实仓库契约负向扫描为空', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B45S02 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 5, status: 'PASSED' })
  assert.ok(text.includes('rows=4 exit=241'))
  assert.equal((text.match(/b45-s02 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B45S02 缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b45-s02-'))
  writeFileSync(resolve(root, 'README.md'), 'placeholder\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.length >= EXPECTED_CONTRACT_FILES.length)
  assert.ok(problems.every((item) => item.includes('缺失') || item.includes('仍含')))
})

test('B45S02 每个契约文件都给出命中计数行', () => {
  const rows = contractRows(repoRoot)
  assert.equal(rows.length, EXPECTED_CONTRACT_FILES.length)
  for (const row of rows) assert.ok(/命中 (\d+|NaN)/.test(row))
})

test('B45S02 evaluate 结果无问题且检查全绿', () => {
  const result = evaluate({ root: repoRoot })
  assert.deepEqual(result.problems, [])
  assert.ok(result.checks.every((item) => item.ok === true))
  assert.equal(result.coverage.disabledTokens, EXPECTED_TOTAL_DISABLED_TOKENS)
})

test('B45S02 已落盘报告通过 schema 校验', () => {
  const reportPath = artifactPath(repoRoot, card)
  if (!existsSync(reportPath)) return
  const report = JSON.parse(readFileSync(reportPath, 'utf8'))
  assert.equal(report.cardId, CARD_ID)
  assert.equal(report.status, 'PASSED')
  assert.deepEqual(verifyReport(report), [])
})

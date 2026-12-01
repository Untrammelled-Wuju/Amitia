import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CARD_ID,
  CONTROL_SERVICE_ID,
  EVIDENCE_ROWS,
  EXIT_E2E,
  PROBE_FILE,
  SOURCE_GUARDS,
  UI_SERVICE_IDS,
  caseRows,
  runGoProbe,
  runHostLifecycleProbe,
  serviceRows,
  validateSource
} from '../b44-s04-e2e.mjs'
import { artifactPath, cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B44S04 退出码与失败面一致', () => {
  assert.equal(EXIT_E2E, 243)
  assert.equal(card.exitCode, EXIT_E2E)
  assert.equal(card.face, 'E2E')
  assert.equal(card.negative, 'N3')
})

test('B44S04 守卫与证据数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 5)
  assert.ok(SOURCE_GUARDS.length >= 5)
  assert.ok(ABSENT_GUARDS.length >= 3)
  assert.deepEqual(UI_SERVICE_IDS, ['app.shell', 'app.workspace'])
})

test('B44S04 源码守卫全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B44S04 缺失锚点必须失败', () => {
  const root = mkdtempSync(tmpdir())
  assert.ok(validateSource(root).some((item) => item.includes('缺少锚点文件')))
})

test('B44S04 外壳服务返回 no_builtin 且不调用 invoker', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const cases = caseRows(probe.rows)
  assert.equal(cases.catalog.shellFound, 'false')
  assert.equal(cases.catalog.wsFound, 'false')
  assert.equal(cases.control.provider, `builtin.core/core/${CONTROL_SERVICE_ID}`)
  assert.equal(cases.control.invokerCalls, '1')
  const byService = serviceRows(probe.rows, 'nobuiltin')
  for (const service of UI_SERVICE_IDS) {
    assert.equal(byService[service]?.reason, 'no_builtin')
    assert.equal(byService[service]?.sentinel, 'true')
    assert.equal(byService[service]?.invokerCalls, '0')
    assert.equal(byService[service]?.controlInvokerCalls, '1')
  }
})

test('B44S04 宿主清理、回滚与渲染地址安全', () => {
  const probe = runHostLifecycleProbe(repoRoot)
  assert.equal(probe.cleanupOrdered, true)
  assert.equal(probe.rollbackPresent, true)
  assert.equal(probe.rendererUrlSafe, true)
})

test('B44S04 默认构建不含探针文件', () => {
  assert.equal(existsSync(resolve(repoRoot, 'backend/internal/extension/kernel/providerrouter', PROBE_FILE)), false)
})

test('B44S04 渲染包含全部证据行', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 5, status: 'PASSED' })
  assert.ok(text.includes('rows=5 exit=243'))
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B44S04 报告通过 schema 校验', () => {
  const path = artifactPath(repoRoot, card)
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.coverage.uiServicesChecked, UI_SERVICE_IDS.length)
})

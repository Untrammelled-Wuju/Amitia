import assert from 'node:assert/strict'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  EVIDENCE_ROWS,
  EXIT_PROVIDER_CATALOG,
  SOURCE_GUARDS,
  countHardFilters,
  manifestOverrideSites,
  validateSource
} from '../t05-s01-provider-catalog.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/t-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('T05S01 退出码独占登记值', () => {
  assert.equal(EXIT_PROVIDER_CATALOG, 224)
  assert.equal(cardById('T05-S01').exitCode, EXIT_PROVIDER_CATALOG)
})

test('T05S01 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 9)
  assert.equal(SOURCE_GUARDS.length, 6)
  assert.equal(ABSENT_GUARDS.length, 2)
})

test('T05S01 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('T05S01 硬过滤唯一且 manifest 覆盖点可定位', () => {
  assert.equal(countHardFilters(repoRoot), 1)
  const sites = manifestOverrideSites(repoRoot)
  assert.equal(sites.runtimeType, true)
  assert.equal(sites.handlerName, true)
  assert.equal(sites.priority, true)
})

test('T05S01 渲染包含全部证据行与退出码', () => {
  const card = cardById('T05-S01')
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 7 })
  assert.ok(text.includes('rows=9 exit=224 checks=7'))
  assert.equal((text.match(/t05-s01 /g) ?? []).length, 10)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('T05S01 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-t05s01-'))
  mkdirSync(resolve(root, 'backend/internal/extension/kernel/capability'), { recursive: true })
  writeFileSync(resolve(root, 'backend/internal/extension/kernel/capability/resolver.go'), 'package capability\n', 'utf8')
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('applyHardFilter')))
  assert.ok(problems.some((item) => item.includes('classifyRejection')))
})

test('T05S01 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/t-series/w3/T05-S01.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 224)
})

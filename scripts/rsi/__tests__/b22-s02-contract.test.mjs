import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import test from 'node:test'
import {
  ABSENT_GUARDS,
  CANDIDATE_SERVICES,
  CARD_ID,
  EVIDENCE_ROWS,
  EXIT_CONTRACT,
  EXPECTED_CATALOG_ENTRIES,
  EXPECTED_DENY_ORDER,
  EXPECTED_NO_SUBSCRIBERS,
  EXPECTED_UNKNOWN_TYPE_PREFIX,
  SOURCE_GUARDS,
  parseFlatRow,
  parseKeyedRow,
  parseRows,
  parseTailRow,
  runGoProbe,
  validateSource
} from '../b22-s02-contract.mjs'
import { cardById, renderEvidence, verifyReport } from '../lib/b-series.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

const card = cardById(CARD_ID)

test('B22S02 退出码等于失败面 CONTRACT 登记值', () => {
  assert.equal(EXIT_CONTRACT, 241)
  assert.equal(card.exitCode, EXIT_CONTRACT)
  assert.equal(card.face, 'CONTRACT')
})

test('B22S02 证据行与守卫数量固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 10)
  assert.equal(SOURCE_GUARDS.length, 4)
  assert.equal(ABSENT_GUARDS.length, 3)
  assert.equal(EXPECTED_DENY_ORDER.length, 6)
})

test('B22S02 源码守卫在真实仓库全部命中', () => {
  assert.deepEqual(validateSource(repoRoot), [])
})

test('B22S02 渲染包含全部证据行与退出码', () => {
  const text = renderEvidence(card, EVIDENCE_ROWS, { checks: 8, status: 'PASSED' })
  assert.ok(text.includes('rows=10 exit=241'))
  assert.equal((text.match(/b22-s02 /g) ?? []).length, EVIDENCE_ROWS.length + 1)
  for (const row of EVIDENCE_ROWS) assert.ok(text.includes(row))
})

test('B22S02 守卫对缺失锚点必须报错而不是静默通过', () => {
  const root = mkdtempSync(resolve(tmpdir(), 'rsi-b22-s02-'))
  const problems = validateSource(root)
  assert.ok(problems.some((item) => item.includes('缺少锚点文件')))
  assert.ok(problems.some((item) => item.includes('event_subscription.go')))
})

test('B22S02 内置目录无事件域 spec 且候选 ServiceID 零命中', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  assert.equal(probe.leftover, false)
  const catalog = parseFlatRow(probe.rows.find((row) => row.startsWith('catalog ')))
  const lookups = parseFlatRow(probe.rows.find((row) => row.startsWith('lookups ')))
  assert.equal(catalog.entries, String(EXPECTED_CATALOG_ENTRIES))
  assert.equal(catalog.eventSpecs, '0')
  assert.equal(lookups.attempted, String(CANDIDATE_SERVICES.length))
  assert.equal(lookups.found, '0')
})

test('B22S02 无内置失败语义由未注册类型与拒绝原因承担', () => {
  const probe = runGoProbe(repoRoot)
  assert.equal(probe.status, 0, probe.log)
  const unknownType = parseKeyedRow(probe.rows.find((row) => row.startsWith('unknown-type ')))
  const unknownFields = parseTailRow(`count=${unknownType.value}`)
  assert.equal(unknownFields.count, '0')
  assert.equal(unknownFields.sentinel, 'true')
  assert.ok(unknownFields.err.startsWith(EXPECTED_UNKNOWN_TYPE_PREFIX))
  assert.equal(unknownFields.err, `${EXPECTED_UNKNOWN_TYPE_PREFIX}: extension.cand.thing`)
  const deny = parseFlatRow(probe.rows.find((row) => row.startsWith('deny ')))
  assert.equal(deny.order, EXPECTED_DENY_ORDER.join(','))
  assert.equal(deny.active, '0')
  const noSubscribersRow = String(probe.rows.find((row) => row.startsWith('no-subscribers ')) ?? '')
  const text = noSubscribersRow.slice(noSubscribersRow.indexOf('text=') + 'text='.length)
  assert.equal(text, EXPECTED_NO_SUBSCRIBERS)
})

test('B22S02 错误解析保留空格与冒号', () => {
  const fields = parseTailRow('count=0 sentinel=true err=event: type extension.cand.thing not registered: event: schema not found: extension.cand.thing')
  assert.equal(fields.count, '0')
  assert.equal(fields.sentinel, 'true')
  assert.equal(fields.err, 'event: type extension.cand.thing not registered: event: schema not found: extension.cand.thing')
})

test('B22S02 探针输出行前缀可解析且不混入其他卡', () => {
  const sample = '=== RUN TestX\nb22-s02 catalog entries=1\nb22-s01 entries=36\nPASS'
  const rows = parseRows(sample)
  assert.equal(rows.length, 1)
  assert.ok(rows[0].startsWith('catalog '))
})

test('B22S02 已落盘报告通过 schema 校验', () => {
  const path = resolve(repoRoot, 'artifacts/rsi/b-series/w4/B22-S02.json')
  if (!existsSync(path)) return
  const report = JSON.parse(readFileSync(path, 'utf8'))
  assert.deepEqual(verifyReport(report), [])
  assert.equal(report.status, 'PASSED')
  assert.equal(report.evidence.exitCode, 241)
  assert.equal(report.coverage.builtinDeclaration, 'NoBuiltin')
  assert.equal(report.coverage.services, 0)
  assert.equal(report.coverage.denyReasons, EXPECTED_DENY_ORDER.length)
})

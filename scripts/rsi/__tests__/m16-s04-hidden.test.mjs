import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  BLIND_SCORE_FORBIDDEN,
  EVIDENCE_ROWS,
  EXIT_HIDDEN,
  FORBIDDEN_SOURCE,
  SOURCE_GUARDS,
  renderEvidence,
  structBody,
  validateSource
} from '../m16-s04-hidden.mjs'
import { repoRoot } from '../toolchain-preflight.mjs'

test('M16S04 退出码独占', () => assert.equal(EXIT_HIDDEN, 183))
test('M16S04 用例行数固定', () => assert.equal(EVIDENCE_ROWS.length, 9))
test('M16S04 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.ok(SOURCE_GUARDS.length >= 12)
  assert.equal(new Set(SOURCE_GUARDS).size, SOURCE_GUARDS.length)
})
test('M16S04 盲分数禁止字段', () => {
  for (const leaked of ['CaseID', 'EvidenceIDs', 'Labels', 'Ranked']) {
    assert.ok(BLIND_SCORE_FORBIDDEN.includes(leaked))
  }
})
test('M16S04 结构体切片工具可用', () => {
  const body = 'type DemoSample struct {\n\tA string\n}\n\ntype Other struct {\n\tB string\n}\n'
  assert.equal(structBody(body, 'DemoSample'), 'type DemoSample struct {\n\tA string')
  assert.equal(structBody(body, 'Missing'), '')
})
test('M16S04 反向守卫覆盖并发与持久化', () => {
  for (const forbidden of ['AutoMigrate', 'database/sql', 'net/http', 'os/exec', 'go func(', 'time.After']) {
    assert.ok(FORBIDDEN_SOURCE.includes(forbidden))
  }
})
test('M16S04 渲染包含 9 行证据', () => {
  const text = renderEvidence({ exit: 0, passed: 9 })
  assert.ok(text.startsWith('invocation=hidden-boundary'))
  assert.ok(text.includes(`rows=9 guards=${SOURCE_GUARDS.length} goPassed=9`))
  assert.equal((text.match(/m16-s04 /g) ?? []).length, 9)
})
test('M16S04 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('digest order insensitive'))
  assert.ok(EVIDENCE_ROWS[3].includes('aggregate only'))
  assert.ok(EVIDENCE_ROWS[8].includes('returns labels'))
})

import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  BENCH_ROWS,
  BRIDGE_SOURCE_FILE,
  EVIDENCE_ROWS,
  EXIT_HOLDOUT_GUARD,
  FORBIDDEN_BRIDGE,
  MEASURE_ROWS,
  SOURCE_GUARDS,
  bridgeImports,
  renderEvidence,
  stdlibOnly,
  validateSource
} from '../m18-s10-holdout.mjs'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { repoRoot } from '../toolchain-preflight.mjs'

test('M18S10 退出码独占', () => assert.equal(EXIT_HOLDOUT_GUARD, 213))
test('M18S10 用例行数固定', () => {
  assert.equal(MEASURE_ROWS.length, 9)
  assert.equal(BENCH_ROWS.length, 2)
  assert.equal(EVIDENCE_ROWS.length, 11)
  assert.deepEqual(EVIDENCE_ROWS, [...MEASURE_ROWS, ...BENCH_ROWS])
})
test('M18S10 源码守卫完整', () => {
  assert.deepEqual(validateSource(repoRoot), [])
  assert.ok(SOURCE_GUARDS.length >= 8)
  assert.equal(new Set(SOURCE_GUARDS).size, SOURCE_GUARDS.length)
})
test('M18S10 桥接只用 stdlib', () => {
  const body = readFileSync(resolve(repoRoot, BRIDGE_SOURCE_FILE), 'utf8')
  const imports = bridgeImports(body)
  assert.ok(stdlibOnly(imports))
  assert.ok(!body.includes('internal/meta'))
  for (const forbidden of ['github.com/', 'internal/']) assert.ok(FORBIDDEN_BRIDGE.includes(forbidden))
})
test('M18S10 stdlib 判定拒绝内部包', () => {
  assert.equal(stdlibOnly(['fmt', 'math']), true)
  assert.equal(stdlibOnly(['github.com/u-ai/backend/internal/meta']), false)
  assert.equal(stdlibOnly(['internal/meta']), false)
  assert.deepEqual(bridgeImports('package x\n\nimport (\n\t"fmt"\n)\n'), ['fmt'])
  assert.deepEqual(bridgeImports('package x\n'), [])
})
test('M18S10 渲染包含两条命令与 11 行证据', () => {
  const text = renderEvidence({
    measure: { exit: 0, passed: 9 },
    bench: { exit: 0, passed: 2 },
    passed: 11
  })
  assert.ok(text.startsWith('invocation=meta-holdout-guard'))
  assert.ok(text.includes(`rows=11 guards=${SOURCE_GUARDS.length} goPassed=11 measurePassed=9 benchPassed=2`))
  assert.ok(text.includes('go test -tags rsi_meta ./internal/meta/measure exit=0'))
  assert.ok(text.includes('go test -tags "rsi_meta rsi_bench" ./internal/evaluation exit=0'))
  assert.equal((text.match(/m18-s10 /g) ?? []).length, 11)
})
test('M18S10 证据行固定', () => {
  assert.ok(EVIDENCE_ROWS[0].includes('blocked'))
  assert.ok(EVIDENCE_ROWS[4].includes('dev only gain'))
  assert.ok(EVIDENCE_ROWS[10].includes('rejects invalid'))
})

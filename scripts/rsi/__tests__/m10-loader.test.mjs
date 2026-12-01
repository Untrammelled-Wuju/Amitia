import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_LOADER,
  EXPECTED,
  EXPECTED_TESTS,
  SOURCE_GUARDS,
  parseLoaderInventory,
  parseVitestOutput,
  renderEvidence,
  validateInventory,
  validateSource
} from '../m10-s02-loader.mjs'

test('S02 退出码独占', () => assert.equal(EXIT_LOADER, 112))
test('S02 加载预算固定', () => {
  assert.equal(EXPECTED.catalogue, 2000)
  assert.equal(EXPECTED.cacheLimit, 1)
  assert.equal(EXPECTED_TESTS, 16)
})
test('S02 清单解析', () => {
  const source = [
    'const limit = Math.max(1, options.cacheLimit ?? 1);',
    'this.statsValue.imported += 1;',
    'this.statsValue.evictions += 1;'
  ].join('\n')
  const tests = 'Array.from({ length: 2000 })\ntype: "web_module"\ntype: "schema_renderer"'
  assert.deepEqual(parseLoaderInventory(source, tests), {
    catalogue: 2000,
    cacheLimit: 1,
    importedPerPage: 1,
    evictionsPerSwitch: 1,
    providerEntryTypes: 2
  })
})
test('S02 清单缺失即报', () => {
  const inventory = { ...EXPECTED }
  assert.deepEqual(validateInventory(inventory), [])
  assert.ok(validateInventory({ ...inventory, catalogue: 0 }).some((problem) => problem.includes('catalogue=0')))
  assert.ok(validateInventory({ ...inventory, cacheLimit: 4 }).some((problem) => problem.includes('cacheLimit=4')))
})
test('S02 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 10)
})
test('S02 vitest 输出解析', () => {
  assert.deepEqual(parseVitestOutput('Tests  16 passed (16)'), { passed: 16, total: 16, failed: 0 })
  assert.deepEqual(parseVitestOutput('Tests  3 failed | 13 passed (16)'), { passed: 13, failed: 3, total: 16 })
  assert.equal(parseVitestOutput('no tests').failed, 1)
})
test('S02 渲染包含隔离与 15 行', () => {
  const text = renderEvidence({ vitest: { passed: 16, failed: 0, total: 16 }, typecheckExit: 0 }, EXPECTED)
  assert.ok(text.includes('isolation: catalogue=2000 cache_limit=1 provider_entry_types=2'))
  assert.ok(text.includes('guards=25'))
  assert.ok(text.includes('vitest passed=16 failed=0 total=16'))
  assert.equal((text.match(/m10-s02 /g) ?? []).length, 15)
})
test('S02 证据行固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 15)
  assert.ok(EVIDENCE_ROWS[0].includes('imported=0'))
  assert.ok(EVIDENCE_ROWS[5].includes('previous component'))
})
test('S02 空源码不产生假清单', () => {
  assert.deepEqual(parseLoaderInventory('', ''), {
    catalogue: 0,
    cacheLimit: 0,
    importedPerPage: 0,
    evictionsPerSwitch: 0,
    providerEntryTypes: 0
  })
})
test('S02 缓存上限回退为 1', () => {
  assert.equal(parseLoaderInventory('options.cacheLimit ?? 1', '').cacheLimit, 1)
  assert.equal(parseLoaderInventory('options.cacheLimit ?? 4', '').cacheLimit, 4)
})
test('S02 导入与淘汰计数独立', () => {
  assert.equal(parseLoaderInventory('this.statsValue.imported += 1', '').evictionsPerSwitch, 0)
  assert.equal(parseLoaderInventory('this.statsValue.evictions += 1', '').importedPerPage, 0)
})
test('S02 目录规模只认 2000', () => {
  assert.equal(parseLoaderInventory('', 'length: 2000').catalogue, 2000)
  assert.equal(parseLoaderInventory('', 'length: 200').catalogue, 0)
})
test('S02 Provider 入口类型计数', () => {
  assert.equal(parseLoaderInventory('', 'type: "web_module"').providerEntryTypes, 1)
  assert.equal(parseLoaderInventory('', 'type: "web_module" type: "schema_renderer" type: "other"').providerEntryTypes, 2)
})
test('S02 渲染失败仍输出证据', () => {
  const text = renderEvidence({ vitest: { passed: 13, failed: 3, total: 16 }, typecheckExit: 1 }, EXPECTED)
  assert.ok(text.includes('vitest passed=13 failed=3 total=16'))
  assert.ok(text.includes('typecheck exit=1'))
})

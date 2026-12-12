import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_ROUTE_MANIFEST,
  EXPECTED_TESTS,
  SOURCE_GUARDS,
  parseVitestOutput,
  renderEvidence,
  validateManifest,
  validateSource
} from '../m10-s09-route-manifest.mjs'

function good() {
  const rows = Array.from({ length: 92 }, (_, index) => ({
    path: `/r-${index}`,
    name: `r${index}`,
    boundary: 'native_compiled',
    coreSurface: index < 27,
    allowsExtensionChildren: index === 0,
    extensionEntry: index < 2,
    redirectOnly: index >= 79 && index < 92
  }))
  rows[0].path = '/extensions'
  rows[1].path = '/extension/page/:pageId'
  rows[1].allowsExtensionChildren = false
  return { schemaVersion: 1, total: 92, extensionEntries: 2, rows }
}

test('S09 退出码独占', () => assert.equal(EXIT_ROUTE_MANIFEST, 119))
test('S09 用例数固定', () => assert.equal(EXPECTED_TESTS, 10))
test('S09 合规清单无问题', () => assert.deepEqual(validateManifest(good()), []))
test('S09 缺失清单与行数不符被拦下', () => {
  assert.ok(validateManifest(null).some((problem) => problem.includes('missing')))
  const report = good()
  report.rows = report.rows.slice(0, 90)
  assert.ok(validateManifest(report).some((problem) => problem.includes('rows=90')))
})
test('S09 非原生边界与扩展点错误被拦下', () => {
  const report = good()
  report.rows[3].boundary = 'provider_module'
  report.rows[1].extensionEntry = false
  report.rows[2].extensionEntry = true
  const problems = validateManifest(report)
  assert.ok(problems.some((problem) => problem.includes('non-native')))
  assert.ok(problems.some((problem) => problem.includes('extension entries')))
})
test('S09 计数漂移被拦下', () => {
  const report = good()
  report.rows[26].coreSurface = false
  report.rows[90].redirectOnly = false
  const problems = validateManifest(report)
  assert.ok(problems.some((problem) => problem.includes('core surface')))
  assert.ok(problems.some((problem) => problem.includes('redirect')))
})
test('S09 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 6)
})
test('S09 渲染与 vitest 解析', () => {
  const text = renderEvidence({ vitest: { passed: 10, failed: 0, total: 10 }, typecheckExit: 0 }, good())
  assert.ok(text.includes('isolation: routes=92 extension_entries=2 core=27'))
  assert.ok(text.includes('guards=16'))
  assert.ok(text.includes('vitest passed=10 failed=0 total=10'))
  assert.equal((text.match(/m10-s09 /g) ?? []).length, 10)
  assert.deepEqual(parseVitestOutput('Tests  10 passed (10)'), { passed: 10, total: 10, failed: 0 })
  assert.equal(EVIDENCE_ROWS.length, 10)
})

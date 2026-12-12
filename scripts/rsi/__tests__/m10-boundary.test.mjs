import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  EVIDENCE_ROWS,
  EXIT_BOUNDARY,
  EXPECTED,
  EXPECTED_TESTS,
  SOURCE_GUARDS,
  parseCoreRoots,
  parseNodeFields,
  parseNodeTypes,
  parseProviderEntries,
  parseRouteInventory,
  parseStylePatchKeys,
  parseStyleRuleFields,
  parseVitestOutput,
  renderEvidence,
  validateInventory,
  validateSource
} from '../m10-s01-boundary.mjs'

test('S01 退出码独占', () => assert.equal(EXIT_BOUNDARY, 111))
test('S01 期望矩阵固定', () => {
  assert.equal(EXPECTED.namedRoutes, 76)
  assert.equal(EXPECTED.declarations, 92)
  assert.equal(EXPECTED.redirects, 16)
  assert.equal(EXPECTED.redirectOnly, 13)
  assert.equal(EXPECTED.coreSurface, 27)
  assert.equal(EXPECTED_TESTS, 17)
})
test('S01 路由盘点解析', () => {
  const body = [
    '{ path: "/chat", name: "chat", component: Chat },',
    '{ path: "/developer", redirect: "/runtime-debug" },',
    '{ path: "/kernel", name: "kernel", meta: { coreSurface: true } },',
    '{ path: "/extensions", name: "extensionsHub", meta: { allowsExtensionChildren: true } }'
  ].join('\n')
  assert.deepEqual(parseRouteInventory(body), {
    namedRoutes: 3,
    declarations: 4,
    redirects: 1,
    redirectOnly: 1,
    coreSurface: 1,
    allowsExtensionChildren: 1
  })
})
test('S01 core 根解析', () => {
  const body = 'export const CORE_ROUTE_PATHS = [\n  "/web-access",\n  "/onboarding",\n  "/404",\n] as const;'
  assert.equal(parseCoreRoots(body), 3)
  assert.equal(parseCoreRoots('nothing'), 0)
})
test('S01 节点类型白名单解析', () => {
  const body = [
    'export const ALLOWED_NODE_TYPES = new Set<string>([',
    '  "page",',
    '  "section",',
    ']);',
    'export const FORBIDDEN_NODE_TYPES = new Set<string>([',
    '  "html",',
    ']);'
  ].join('\n')
  assert.deepEqual(parseNodeTypes(body), { allowed: 2, forbidden: 1 })
})
test('S01 节点字段解析', () => {
  const body = 'export interface SchemaUINode {\n  id: string;\n  type: string;\n  children?: SchemaUINode[];\n}'
  assert.equal(parseNodeFields(body), 3)
})
test('S01 样式补丁键解析', () => {
  const body = 'for (const key of ["palette", "typography", "layout"]) {'
  assert.equal(parseStylePatchKeys(body), 3)
  assert.equal(parseStylePatchKeys('nothing'), 0)
})
test('S01 样式规则字段解析', () => {
  const body = 'export const DYNAMIC_STYLE_RULE_FIELDS = [\n  "target",\n  "properties",\n] as const;'
  assert.equal(parseStyleRuleFields(body), 2)
})
test('S01 Provider 入口解析', () => {
  const body = 'export const PROVIDER_ENTRY_BOUNDARIES: Readonly<Record<string, CompileBoundary>> = {\n  builtin_native: "native_compiled",\n  web_module: "provider_module",\n};'
  assert.equal(parseProviderEntries(body), 2)
})
test('S01 矩阵不一致即报', () => {
  const inventory = { ...EXPECTED }
  assert.deepEqual(validateInventory(inventory), [])
  assert.ok(validateInventory({ ...inventory, coreSurface: 26 }).some((problem) => problem.includes('coreSurface=26')))
})
test('S01 源码守卫完整', () => {
  assert.deepEqual(validateSource(process.cwd()), [])
  assert.equal(SOURCE_GUARDS.length, 10)
})
test('S01 vitest 输出解析', () => {
  assert.deepEqual(parseVitestOutput('Tests  17 passed (17)'), { passed: 17, total: 17, failed: 0 })
  assert.deepEqual(parseVitestOutput('Tests  2 failed | 15 passed (17)'), { passed: 15, failed: 2, total: 17 })
  assert.equal(parseVitestOutput('no tests').failed, 1)
})
test('S01 渲染包含隔离与 14 行', () => {
  const text = renderEvidence(
    { vitest: { passed: 17, failed: 0, total: 17 }, typecheckExit: 0 },
    EXPECTED
  )
  assert.ok(text.includes('isolation: native_routes=76 provider_routes=separate schema_node_types=35'))
  assert.ok(text.includes('guards=26'))
  assert.ok(text.includes('vitest passed=17 failed=0 total=17'))
  assert.ok(text.includes('typecheck exit=0'))
  assert.equal((text.match(/m10-s01 /g) ?? []).length, 14)
})
test('S01 证据行固定', () => {
  assert.equal(EVIDENCE_ROWS.length, 14)
  assert.ok(EVIDENCE_ROWS[0].includes('redirectOnly=13'))
  assert.ok(EVIDENCE_ROWS[5].includes('style patch keys=6'))
})

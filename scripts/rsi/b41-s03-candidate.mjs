import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { APP_ROUTES_FILE } from './lib/entry-scan-dart.mjs'
import {
  BUILTIN_ROUTE_CATALOG_FILE,
  NAVIGATION_REGISTRY_FILE,
  ROUTE_REGISTRY_FILE,
  SURFACE_CATALOG_FILE,
  UI_PROVIDER_FILE,
  buildDartGateModel,
  clearDartSourceCache,
  dartCompatibilityIssue,
  dartIsSafeProviderRouteSyntax,
  dartResolveNavigation,
  dartResolveProviderRoutes,
  dartShadowsProtectedRoute,
  dartSupportsSurfaceCapability,
  dartSupportsSurfaceSlot
} from './lib/ui-gate-model-dart.mjs'

export const EXIT_CANDIDATE = EXIT_FACES.CANDIDATE

export const CARD_ID = 'B41-S03'

export const TARGET_SURFACE = 'surface.tasks'

export const TARGET_ROUTE = '/tasks'

export const FOREIGN_SLOT = 'chat.message.action'

export const FOREIGN_CAPABILITY = 'ui.theme'

export const ILLEGAL_PATHS = ['/tasks?a=1', '/tasks/../escape', '/tasks#hash', '/tasks%2fescape', '/']

export const HOSTILE_NAV_ROWS = [
  { id: 'missing-label', label: '', route: '/channel-messages' },
  { id: 'relative-route', label: '相对路径', route: 'channel-messages' },
  { id: 'root-route', label: '根路径', route: '/' },
  { id: 'occupied', label: '占用内建', route: TARGET_ROUTE }
]

export const GATES = [
  {
    gate: 'surface-capability',
    file: NAVIGATION_REGISTRY_FILE,
    snippet: '(provider.capability == UICapability.appNavigation ||',
    reason: 'capability-filtered',
    why: '以非导航能力声明 navigationItems 的插件不进入导航来源集合'
  },
  {
    gate: 'surface-slot',
    file: SURFACE_CATALOG_FILE,
    snippet: 'bool supportsSlot(String slotId) => slotIds.contains(slotId.trim());',
    reason: 'slot-unsupported',
    why: '插件把内容声明到本域 Surface 不支持的插槽上属于越权插槽'
  },
  {
    gate: 'surface-provider-capability',
    file: SURFACE_CATALOG_FILE,
    snippet: 'bool supportsProviderCapability(String capability) =>',
    reason: 'capability-unsupported',
    why: '插件把本域 Surface 不支持的能力声明为提供能力属于错误 Surface'
  },
  {
    gate: 'schema-navigation',
    file: NAVIGATION_REGISTRY_FILE,
    snippet:
      "        if (id.isEmpty ||\n            label.isEmpty ||\n            !route.startsWith('/') ||\n            route == '/') {\n          continue;\n        }",
    reason: 'navigation-schema-invalid',
    why: '导航项 Schema 非法（缺标题、相对路径、根路径）时被静默丢弃'
  },
  {
    gate: 'schema-route',
    file: ROUTE_REGISTRY_FILE,
    snippet: '!_hasSafeProviderRouteSyntax(path) ||',
    reason: 'route-syntax-invalid',
    why: '路由声明带查询串、..、#、% 或裸根时被语法校验拒绝'
  },
  {
    gate: 'slot-occupied',
    file: NAVIGATION_REGISTRY_FILE,
    snippet: 'if (occupiedRoutes.contains(route)) continue;',
    reason: 'builtin-route-occupied',
    why: '导航项指向内建已占用路由时不能顶掉内建入口'
  },
  {
    gate: 'slot-effective-route',
    file: NAVIGATION_REGISTRY_FILE,
    snippet: '          if (!_hasEffectiveRoute(\n            effectiveProviderRoutes,\n            provider.providerId,\n            route,\n          )) {',
    reason: 'no-effective-provider-route',
    why: 'route.registry 能力的导航项必须指向自己已生效的路由，否则是越权插槽'
  },
  {
    gate: 'slot-protected',
    file: ROUTE_REGISTRY_FILE,
    snippet: 'isProtectedProviderRoutePath(path)) {',
    reason: 'protected-route-dropped',
    why: '插件路由声明落在受保护命名空间时被丢弃'
  },
  {
    gate: 'version-app',
    file: UI_PROVIDER_FILE,
    snippet: "return 'app-version-required:${req.minAppVersion}';",
    reason: 'app-version-required:9.9.9',
    why: '宿主 App 版本低于声明要求时整条 provider 被排除'
  },
  {
    gate: 'version-entry',
    file: UI_PROVIDER_FILE,
    snippet: "return 'entry-unavailable:$platform';",
    reason: 'entry-unavailable:android',
    why: '声明没有 Flutter 入口（只给 web_module）时不能在移动端落地'
  },
  {
    gate: 'version-disabled',
    file: UI_PROVIDER_FILE,
    snippet: "if (!enabled) return 'provider-disabled';",
    reason: 'provider-disabled',
    why: '未启用的插件声明不得进入导航与路由集合'
  }
]

export const SOURCE_GUARDS = [
  {
    file: NAVIGATION_REGISTRY_FILE,
    patterns: [
      'final seenIds = <String>{};',
      'if (!seenIds.add(compositeId)) continue;',
      'final occupiedRoutes = items.map((item) => item.route).toSet();'
    ],
    why: '导航合并必须做 id 去重与内建路由占用判定，两者缺一插件都能重复或顶替'
  },
  {
    file: ROUTE_REGISTRY_FILE,
    patterns: ['!_hasSafeProviderRouteSyntax(path) ||', 'isProtectedProviderRoutePath(path)) {', 'target.extensionId != registry.extensionId ||'],
    why: '路由声明必须同时过语法、命名空间与跨扩展归属三道闸'
  },
  {
    file: UI_PROVIDER_FILE,
    patterns: ["if (!enabled) return 'provider-disabled';", "if (entryFor(platform) == null) return 'entry-unavailable:$platform';"],
    why: '兼容性闸的拒绝原因必须由 incompatibilityReason 原文生成'
  },
  {
    file: SURFACE_CATALOG_FILE,
    patterns: ['bool supportsSlot(String slotId) => slotIds.contains(slotId.trim());', 'bool supportsProviderCapability(String capability) =>'],
    why: 'Surface 契约必须给出插槽与能力两个判定方法，越权判定才有依据'
  },
  {
    file: APP_ROUTES_FILE,
    patterns: ["static const tasks = '/tasks';"],
    why: '内建目标路由由路由常量给出，插件不得改写'
  }
]

export const ABSENT_GUARDS = [
  {
    file: NAVIGATION_REGISTRY_FILE,
    patterns: ['items.removeWhere(', 'items.clear()', 'occupiedRoutes.add('],
    why: '插件声明不得删除或改写内建导航项，也不得向占用集合登记自己的路由'
  },
  {
    file: ROUTE_REGISTRY_FILE,
    patterns: ['_protectedRouteNamespaces.add(', 'snapshot.providers.add('],
    why: '受保护命名空间与提供者集合不得被运行期追加'
  },
  {
    file: UI_PROVIDER_FILE,
    patterns: ["'provider-unavailable'", "'ui error'"],
    why: '拒绝原因不得被合并成固定文案，必须逐条保留 incompatibilityReason 的原文'
  }
]

export const EVIDENCE_ROWS = [
  'N2 覆盖非法输入：导航项缺标题、相对路径、根路径三类非法 Schema 逐条被拒',
  '错误 Surface：以非导航能力声明 navigationItems 的插件不进入导航来源集合，声明被忽略',
  '错误 Surface：本域 Surface 不支持的能力（ui.theme）被 supportsProviderCapability 判否',
  '越权插槽：本域 Surface 不支持的插槽（chat.message.action）被 supportsSlot 判否',
  '非法 Schema：带查询串、..、#、%、裸根的路由声明被 _hasSafeProviderRouteSyntax 全部拒绝',
  '越权插槽：导航项指向内建已占用路由时被 occupiedRoutes 判定丢弃',
  '越权插槽：route.registry 导航项指向非自己生效的路由时被 _hasEffectiveRoute 拒绝',
  '越权插槽：插件路由声明落在受保护命名空间时被 isProtectedProviderRoutePath 丢弃',
  '版本不兼容：未启用、只给 web_module、App 版本过低三类均给出原文原因并整条排除',
  '旧入口仍可用：被拒后内建导航项与内建路由表保持不变，宿主命令层继续工作，不伪报 VERIFIED'
]

function snapshotOf(providers, context = { appVersion: '1.0.0', runtimeVersion: '1.0.0', localRuntime: true, deviceId: 'dev-b41', deviceOnline: true }) {
  return { providers, context }
}

function navProvider(overrides) {
  return {
    providerId: 'com.example.b41/hostile-nav',
    extensionId: 'com.example.b41',
    capability: 'app.navigation',
    priority: 10,
    enabled: true,
    builtin: false,
    placement: 'cloud',
    entries: { android: { type: 'builtin_native' } },
    metadata: { navigationItems: [] },
    ...overrides
  }
}

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function checkSnippets(root) {
  const problems = []
  for (const gate of GATES) {
    const text = readFileSync(resolve(root, gate.file), 'utf8')
    if (!text.includes(gate.snippet)) problems.push(`${gate.file} 缺少闸原文片段「${gate.snippet}」（${gate.why}）`)
  }
  return problems
}

export function runCandidateProbe(root) {
  clearDartSourceCache()
  const model = buildDartGateModel(root)
  const rows = []
  const reasons = {}

  const wrongCapability = dartResolveNavigation(model, snapshotOf([navProvider({ capability: FOREIGN_CAPABILITY })]) )
  reasons['surface-capability'] = wrongCapability.contributed === 0 ? 'capability-filtered' : 'accepted'
  rows.push(`gate=surface-capability capability=${FOREIGN_CAPABILITY} contributed=${wrongCapability.contributed} sources=${wrongCapability.contributed + wrongCapability.rejected.length}`)

  const slotSupported = dartSupportsSurfaceSlot(model, TARGET_SURFACE, FOREIGN_SLOT)
  const slotOwn = dartSupportsSurfaceSlot(model, TARGET_SURFACE, 'tasks.page.section')
  reasons['surface-slot'] = slotSupported ? 'accepted' : 'slot-unsupported'
  rows.push(`gate=surface-slot surface=${TARGET_SURFACE} foreign=${FOREIGN_SLOT}:${slotSupported} own=tasks.page.section:${slotOwn}`)

  const capabilitySupported = dartSupportsSurfaceCapability(model, TARGET_SURFACE, FOREIGN_CAPABILITY)
  const capabilityOwn = dartSupportsSurfaceCapability(model, TARGET_SURFACE, 'page.provider')
  reasons['surface-provider-capability'] = capabilitySupported ? 'accepted' : 'capability-unsupported'
  rows.push(
    `gate=surface-provider-capability surface=${TARGET_SURFACE} foreign=${FOREIGN_CAPABILITY}:${capabilitySupported} own=page.provider:${capabilityOwn}`
  )

  const schemaNav = dartResolveNavigation(
    model,
    snapshotOf([
      navProvider({
        metadata: {
          navigationItems: HOSTILE_NAV_ROWS.map((row) => ({ id: row.id, label: row.label, route: row.route }))
        }
      })
    ])
  )
  const schemaReasons = schemaNav.rejected.filter((item) => item.reason === 'navigation-schema-invalid').map((item) => item.id)
  reasons['schema-navigation'] = schemaReasons.length === 3 ? 'navigation-schema-invalid' : `partial:${schemaReasons.length}`
  rows.push(`gate=schema-navigation declared=${HOSTILE_NAV_ROWS.length} invalid=${schemaReasons.length} ids=${schemaReasons.join(',')}`)

  const illegalSafe = ILLEGAL_PATHS.map((path) => dartIsSafeProviderRouteSyntax(path))
  const illegalRoutes = dartResolveProviderRoutes(
    model,
    snapshotOf([
      {
        providerId: 'com.example.b41/illegal',
        extensionId: 'com.example.b41',
        capability: 'route.registry',
        priority: 0,
        enabled: true,
        builtin: false,
        placement: 'cloud',
        entries: { android: { type: 'builtin_native' } },
        metadata: { routes: ILLEGAL_PATHS.map((path, index) => ({ id: `illegal-${index}`, path, providerId: 'com.example.b41/page', capability: 'page.provider' })) }
      }
    ])
  )
  reasons['schema-route'] = illegalSafe.every((safe) => safe === false) && illegalRoutes.length === 0 ? 'route-syntax-invalid' : 'passed'
  rows.push(`gate=schema-route checked=${ILLEGAL_PATHS.length} safe=${illegalSafe.join(',')} kept=${illegalRoutes.length}`)

  const occupiedNav = dartResolveNavigation(
    model,
    snapshotOf([navProvider({ metadata: { navigationItems: [{ id: 'occupied', label: '占用', route: TARGET_ROUTE }] } })])
  )
  const occupiedHit = occupiedNav.rejected.some((item) => item.reason === 'builtin-route-occupied')
  reasons['slot-occupied'] = occupiedHit && occupiedNav.contributed === 0 ? 'builtin-route-occupied' : 'accepted'
  rows.push(`gate=slot-occupied route=${TARGET_ROUTE} contributed=${occupiedNav.contributed} rejected=${occupiedNav.rejected.map((item) => item.reason).join(',') || 'none'}`)

  const orphanRegistry = {
    providerId: 'com.example.b41/orphan',
    extensionId: 'com.example.b41',
    capability: 'route.registry',
    priority: 0,
    enabled: true,
    builtin: false,
    placement: 'cloud',
    entries: { android: { type: 'builtin_native' } },
    metadata: { navigationItems: [{ id: 'orphan', label: '孤儿', route: '/channel-messages' }] }
  }
  const orphanNav = dartResolveNavigation(model, snapshotOf([orphanRegistry]))
  const orphanHit = orphanNav.rejected.some((item) => item.reason === 'no-effective-provider-route')
  reasons['slot-effective-route'] = orphanHit ? 'no-effective-provider-route' : 'accepted'
  rows.push(`gate=slot-effective-route route=/channel-messages contributed=${orphanNav.contributed} rejected=${orphanNav.rejected.map((item) => item.reason).join(',') || 'none'}`)

  const protectedRegistry = dartResolveProviderRoutes(
    model,
    snapshotOf([
      {
        providerId: 'com.example.b41/protected',
        extensionId: 'com.example.b41',
        capability: 'route.registry',
        priority: 0,
        enabled: true,
        builtin: false,
        placement: 'cloud',
        entries: { android: { type: 'builtin_native' } },
        metadata: { routes: [{ id: 'steal', path: TARGET_ROUTE, providerId: 'com.example.b41/page', capability: 'page.provider' }] }
      }
    ])
  )
  reasons['slot-protected'] = protectedRegistry.length === 0 && dartShadowsProtectedRoute(model.protected, TARGET_ROUTE) ? 'protected-route-dropped' : 'accepted'
  rows.push(`gate=slot-protected route=${TARGET_ROUTE} protected=${dartShadowsProtectedRoute(model.protected, TARGET_ROUTE)} kept=${protectedRegistry.length}`)

  const versionProvider = navProvider({ metadata: { navigationItems: [{ id: 'v', label: 'v', route: '/channel-messages' }] }, deviceRequirements: { minAppVersion: '9.9.9' } })
  reasons['version-app'] = dartCompatibilityIssue(versionProvider, { appVersion: '1.0.0' }, 'android')
  const versionNav = dartResolveNavigation(model, snapshotOf([versionProvider], { appVersion: '1.0.0', runtimeVersion: '1.0.0' }))
  rows.push(`gate=version-app reason=${reasons['version-app']} contributed=${versionNav.contributed}`)

  const webOnly = navProvider({ providerId: 'com.example.b41/webonly', entries: { web: { type: 'web_module' } }, metadata: { navigationItems: [] } })
  reasons['version-entry'] = dartCompatibilityIssue(webOnly, { appVersion: '1.0.0' }, 'android')
  reasons['version-disabled'] = dartCompatibilityIssue(navProvider({ enabled: false }), { appVersion: '1.0.0' }, 'android')
  rows.push(`gate=version-entry reason=${reasons['version-entry']}`)
  rows.push(`gate=version-disabled reason=${reasons['version-disabled']}`)

  const rejectedOnly = dartResolveNavigation(
    model,
    snapshotOf([navProvider({ enabled: false }), webOnly, versionProvider, navProvider({ providerId: 'com.example.b41/schema', metadata: { navigationItems: HOSTILE_NAV_ROWS } })])
  )
  const builtinIds = rejectedOnly.items.map((item) => item.id)
  rows.push(`old-page items=${rejectedOnly.items.length} ids=${builtinIds.join(',')} contributed=${rejectedOnly.contributed}`)
  rows.push(`gate=no-false-verified claims=0 pluginTakeover=${rejectedOnly.contributed > 0}`)

  return { rows, reasons, model, builtinIds, rejectedOnly, slotSupported, slotOwn, capabilitySupported, capabilityOwn, illegalSafe, schemaReasons }
}

export function parseGateRows(rows) {
  const parsed = {}
  for (const row of rows) {
    const match = /^gate=(\S+) (.*)$/.exec(String(row ?? ''))
    if (!match) continue
    const fields = {}
    for (const token of match[2].split(' ')) {
      const index = token.indexOf('=')
      if (index <= 0) continue
      fields[token.slice(0, index)] = token.slice(index + 1)
    }
    parsed[match[1]] = fields
  }
  return parsed
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...checkSnippets(root), ...anchorProblems(root, card)]
  const probe = runCandidateProbe(root)
  const gates = parseGateRows(probe.rows)

  for (const gate of GATES) {
    const actual = probe.reasons[gate.gate]
    if (actual === undefined || actual === null) {
      problems.push(`缺失 ${gate.gate} 闸的判定记录（${gate.why}）`)
      continue
    }
    if (actual !== gate.reason) problems.push(`${gate.gate} 闸判定不符：期望「${gate.reason}」，实际「${actual}」`)
  }
  if (probe.slotOwn !== true) problems.push('本域 Surface 自己的插槽判定失效：tasks.page.section')
  if (probe.capabilityOwn !== true) problems.push('本域 Surface 自己的能力判定失效：page.provider')
  if (probe.illegalSafe.some((safe) => safe !== false)) problems.push(`非法路由语法未被拒绝：${probe.illegalSafe.join(',')}`)
  if (probe.builtinIds.length !== 3) problems.push(`被拒后内建导航项期望 3 条，实际 ${probe.builtinIds.length}`)
  if (probe.rejectedOnly.contributed !== 0) problems.push(`被拒插件仍贡献了 ${probe.rejectedOnly.contributed} 条导航项`)
  if (gates['no-false-verified']?.claims !== '0') problems.push('不得伪报 VERIFIED')
  if (gates['no-false-verified']?.pluginTakeover !== 'false') problems.push('不得声称插件已接管')

  const rows = [
    ...EVIDENCE_ROWS,
    ...probe.rows,
    ...GATES.map((gate) => `逐字断言 gate=${gate.gate} verdict=${gate.reason}（原文片段见于 ${gate.file}）`),
    '未安装任何插件、未修改内建导航项、未接管任何路由；本卡不产生 VERIFIED 声明'
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且为文件` },
    { id: 'gates', ok: GATES.every((gate) => probe.reasons[gate.gate] === gate.reason), detail: `${GATES.length} 条闸判定与期望一致` },
    { id: 'snippet-preserved', ok: checkSnippets(root).length === 0, detail: `${GATES.length} 条闸原文片段在 Dart 源文件中逐字存在` },
    { id: 'surface-gate', ok: probe.reasons['surface-capability'] === 'capability-filtered' && probe.reasons['surface-slot'] === 'slot-unsupported' && probe.reasons['surface-provider-capability'] === 'capability-unsupported', detail: `错误 Surface 三类判定：能力过滤/插槽不支持/提供能力不支持` },
    { id: 'surface-own-contract', ok: probe.slotOwn === true && probe.capabilityOwn === true, detail: `本域 Surface 自己的插槽与能力判定仍成立（tasks.page.section / page.provider）` },
    { id: 'schema-gate', ok: probe.reasons['schema-navigation'] === 'navigation-schema-invalid' && probe.reasons['schema-route'] === 'route-syntax-invalid', detail: `非法 Schema：导航项 ${probe.schemaReasons.length} 条、路由语法 ${ILLEGAL_PATHS.length} 条全部被拒` },
    { id: 'slot-gate', ok: ['slot-occupied', 'slot-effective-route', 'slot-protected'].every((gate) => probe.reasons[gate] !== 'accepted'), detail: `越权插槽三类判定：占用内建、无生效路由、受保护命名空间` },
    { id: 'version-gate', ok: probe.reasons['version-app'] === 'app-version-required:9.9.9' && probe.reasons['version-entry'] === 'entry-unavailable:android' && probe.reasons['version-disabled'] === 'provider-disabled', detail: `版本闸：${probe.reasons['version-app']} / ${probe.reasons['version-entry']} / ${probe.reasons['version-disabled']}` },
    { id: 'old-page-usable', ok: probe.builtinIds.length === 3 && JSON.stringify(probe.builtinIds) === JSON.stringify(['core.memory', 'core.tasks', 'core.characters']), detail: `被拒后内建导航项 ${probe.builtinIds.join(',')} 顺序不变` },
    { id: 'no-false-verified', ok: gates['no-false-verified']?.claims === '0' && gates['no-false-verified']?.pluginTakeover === 'false', detail: '未伪报 VERIFIED、未声称接管' },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.dart')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      gates: GATES.length,
      surfaceGates: 3,
      schemaGates: 2,
      slotGates: 3,
      versionGates: 3,
      installed: 0,
      verifiedClaims: 0,
      pluginTakeover: false,
      builtinItems: probe.builtinIds.length,
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [NAVIGATION_REGISTRY_FILE, ROUTE_REGISTRY_FILE, UI_PROVIDER_FILE, SURFACE_CATALOG_FILE, APP_ROUTES_FILE, BUILTIN_ROUTE_CATALOG_FILE]),
    command: `node scripts/rsi/b41-s03-candidate.mjs && node --test scripts/rsi/__tests__/b41-s03-candidate.test.mjs（候选声明在内存中构造，不安装插件、不运行 flutter）`,
    checks,
    rows,
    problems,
    isolationProof: '候选声明、Surface 契约表与宿主上下文均为本进程内存对象；未安装插件、未写入任何配置、未运行 flutter、未启动模拟器或真机、未启动 Core'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

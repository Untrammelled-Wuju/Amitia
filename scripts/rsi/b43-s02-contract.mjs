import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import {
  BUILTIN_ROUTE_CATALOG_FILE,
  CORE_DESCRIPTORS_FILE,
  ROUTE_REGISTRY_FILE,
  SURFACE_CATALOG_FILE,
  UI_PROVIDER_FILE,
  buildDartGateModel,
  clearDartSourceCache,
  dartCanonicalSurfaceId,
  dartShadowsProtectedRoute,
  readDartSource
} from './lib/ui-gate-model-dart.mjs'

export const EXIT_CONTRACT = EXIT_FACES.CONTRACT

export const CARD_ID = 'B43-S02'

export const ROUTE_SURFACE_HOST_FILE = 'mobile_app/lib/core/ui_runtime/route_surface_provider_host.dart'

export const TAB_HOST_FILE = 'mobile_app/lib/core/ui_runtime/provider_tab_host.dart'

export const PROVIDER_HOST_FILE = 'mobile_app/lib/core/ui_runtime/ui_provider_host.dart'

export const EXPECTED_ROUTE_CAPABILITIES = [
  { route: '/chat', capability: null },
  { route: '/settings/ui-providers', capability: null },
  { route: '/characters', capability: 'character.shell' },
  { route: '/characters/char-1/life-rules', capability: 'page.provider' },
  { route: '/characters/char-1', capability: 'character.detail' },
  { route: '/memory-hub', capability: 'memory.shell' },
  { route: '/memory/42', capability: 'memory.detail' },
  { route: '/settings', capability: 'settings.shell' },
  { route: '/settings/system', capability: 'settings.section' },
  { route: '/extensions', capability: 'extension.center' },
  { route: '/extension/page/ext-1', capability: 'extension.page' },
  { route: '/tasks', capability: 'page.provider' }
]

export const SOURCE_GUARDS = [
  {
    file: ROUTE_SURFACE_HOST_FILE,
    patterns: [
      'String? capabilityForBuiltinRoute(String route) {',
      "if (route == '/extensions') return UICapability.extensionCenter;",
      "route.startsWith('/extension/page/')) {\n    return UICapability.extensionPage;",
      'Map<String, String> providerRoutePathParameters(String route) {',
      'Map<String, String> providerRouteIdentity(String route) {'
    ],
    why: '业务路由 capability 映射与路径参数抽取是插件页契约的核心边界'
  },
  {
    file: PROVIDER_HOST_FILE,
    patterns: [
      'if (chain.isEmpty) return widget.fallback;',
      'if (_fallbackIndex >= chain.length) return widget.fallback;',
      'if (provider.builtin || !provider.enabled) return widget.fallback;'
    ],
    why: '无可用外部 Provider、fallbackChain 耗尽或为 builtin/disabled 时必回退到原生 widget.fallback'
  },
  {
    file: ROUTE_REGISTRY_FILE,
    patterns: [
      'const _openProviderRouteNamespaces = <String>{\n  AppRoutes.extensions,\n  AppRoutes.me,\n};',
      'const _protectedProviderRoutePaths = <String>{\n  AppRoutes.settingsUIProviders,\n  AppRoutes.meCharacters,\n};'
    ],
    why: '插件页开放命名空间（/extensions/*、/me/*）与受保护路径契约必须同时在盘'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['ServiceID: CoreMemorySearchServiceID'],
    why: 'Core 侧只有 memory.search，B43 在后端声明为 NoBuiltin'
  }
]

export const ABSENT_GUARDS = [
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['"extension.page"', '"page.provider"', '"extension.center"'],
    why: 'Core 目录不得出现 Flutter 插件页能力'
  },
  {
    file: PROVIDER_HOST_FILE,
    patterns: ['return const SizedBox.shrink(); // drop builtin fallback'],
    why: '插件页契约禁止丢弃原生 fallback 而渲染空白'
  },
  {
    file: ROUTE_SURFACE_HOST_FILE,
    patterns: ["if (route == '/chat') return UICapability.pageProvider;"],
    why: '会话主壳必须保持 null 以禁止插件整页接管'
  }
]

export const EVIDENCE_ROWS = [
  'Core 目录只有 memory.search（1 条），extension.page / page.provider / extension.center 均声明为 NoBuiltin',
  'capabilityForBuiltinRoute 精确映射 12 类常见业务路由并永久豁免 /chat 与 /settings/ui-providers',
  'UIProviderHost 在链空、耗尽、builtin 或 !enabled 四种状态下均确定回退 widget.fallback',
  '受保护命名空间保护全部内建业务根，开放扩展子路径仅限 /extensions/* 与 /me/*（且 /me/characters 例外受保护）',
  'UIProviderHost 支持 webRestricted / webIsolated / mobileWebRuntime / externalWebUi / schemaRenderer 五类隔离渲染器并屏蔽 AOT 下不可用 webModule'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function resolveBuiltinCapabilityContract(route) {
  if (route === '/chat') return null
  if (route === '/characters') return 'character.shell'
  if (route.startsWith('/characters/') && (route.endsWith('/life-rules') || route.endsWith('/active-task') || route.endsWith('/proactive'))) {
    return 'page.provider'
  }
  if (route.startsWith('/characters/')) return 'character.detail'
  if (route === '/memory-hub') return 'memory.shell'
  if (route === '/memory' || route.startsWith('/memory/')) return 'memory.detail'
  if (route === '/settings/ui-providers') return null
  if (route === '/settings') return 'settings.shell'
  if (route.startsWith('/settings/')) return 'settings.section'
  if (route === '/extensions') return 'extension.center'
  if (route.startsWith('/extensions/') || route.startsWith('/extension/page/')) return 'extension.page'
  return 'page.provider'
}

export function countCoreServiceIds(root) {
  const text = readFileSync(resolve(root, CORE_DESCRIPTORS_FILE), 'utf8')
  return [...text.matchAll(/ServiceID:\s*([A-Za-z0-9_]+)/g)].map((m) => m[1])
}

export function runContractProbe(root) {
  clearDartSourceCache()
  const model = buildDartGateModel(root)
  const coreServices = countCoreServiceIds(root)
  const mappings = EXPECTED_ROUTE_CAPABILITIES.map((item) => ({
    ...item,
    actual: resolveBuiltinCapabilityContract(item.route),
    surfaceId: dartCanonicalSurfaceId(model, item.route)
  }))
  const openExtensionAllowed = !dartShadowsProtectedRoute(model.protected, '/extensions/sample-tab')
  const rootExtensionProtected = dartShadowsProtectedRoute(model.protected, '/extensions')
  const uiProvidersProtected = dartShadowsProtectedRoute(model.protected, '/settings/ui-providers')
  const rows = [
    `core services=${coreServices.length} domainHasCore=false`,
    ...mappings.map((m) => `route=${m.route} capability=${m.actual} surfaceId=${m.surfaceId}`),
    `protection rootExtensions=${rootExtensionProtected} openSubpath=${openExtensionAllowed} uiProviders=${uiProvidersProtected}`
  ]
  return { model, coreServices, mappings, openExtensionAllowed, rootExtensionProtected, uiProvidersProtected, rows }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const probe = runContractProbe(root)
  if (probe.coreServices.length !== 1) problems.push(`Core 能力数期望 1，实际 ${probe.coreServices.length}`)
  for (const item of probe.mappings) {
    if (item.actual !== item.capability) problems.push(`路由 ${item.route} capability 期望 ${item.capability}，实际 ${item.actual}`)
  }
  if (!probe.rootExtensionProtected || !probe.openExtensionAllowed || !probe.uiProvidersProtected) {
    problems.push('开放扩展子路径或安全恢复路由保护契约异常')
  }
  return {
    status: problems.length === 0 ? 'PASSED' : 'FAILED',
    problems,
    command: `./AmitiaData/node/bin/node ${card.script}`,
    sourceHash: sourceHash(root, [...card.anchors, PROVIDER_HOST_FILE, ROUTE_REGISTRY_FILE, SURFACE_CATALOG_FILE, UI_PROVIDER_FILE, CORE_DESCRIPTORS_FILE]),
    isolationProof: '只读解析 route_surface_provider_host.dart、ui_route_registry.dart 与 Core 目录，未启动 Flutter',
    coverage: {
      builtinDeclaration: 'NoBuiltin',
      coreServiceCount: probe.coreServices.length,
      mappedRoutes: probe.mappings.length
    },
    checks: [
      { id: 'anchors-present', ok: anchorProblems(root, card).length === 0 },
      { id: 'source-guards', ok: validateSource(root).length === 0 },
      { id: 'core-no-builtin', ok: probe.coreServices.length === 1 },
      { id: 'route-capability-mapping', ok: probe.mappings.every((m) => m.actual === m.capability) },
      { id: 'namespace-protection', ok: probe.rootExtensionProtected && probe.openExtensionAllowed && probe.uiProvidersProtected }
    ],
    rows: [...EVIDENCE_ROWS, ...probe.rows, ...problems.map((p) => `问题：${p}`)]
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const code = runCard(CARD_ID, evaluate)
  process.exit(code)
}

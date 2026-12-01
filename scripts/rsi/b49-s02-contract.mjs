import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import {
  ROUTE_REGISTRY_FILE,
  UI_PROVIDER_FILE,
  buildDartGateModel,
  clearDartSourceCache,
  dartCanonicalSurfaceId,
  dartShadowsProtectedRoute,
  readDartSource
} from './lib/ui-gate-model-dart.mjs'

export const EXIT_CONTRACT = EXIT_FACES.CONTRACT

export const CARD_ID = 'B49-S02'

export const SETTINGS_NAV_FILE = 'mobile_app/lib/core/settings/settings_navigation.dart'
export const SETTINGS_PAGE_FILE = 'mobile_app/lib/features/settings/presentation/pages/settings_page.dart'
export const ROUTE_SURFACE_FILE = 'mobile_app/lib/core/ui_runtime/route_surface_provider_host.dart'
export const CORE_DESCRIPTORS_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'

export const EXPECTED_CATEGORIES = ['ai', 'appearance', 'privacy', 'devices', 'maintenance', 'about']
export const EXPECTED_CAPABILITIES = ['settings.shell', 'settings.section']

export const SOURCE_GUARDS = [
  {
    file: SETTINGS_NAV_FILE,
    patterns: [
      'class SettingsCategory {',
      'List<SettingsCategory> buildSettingsCategories({',
      "id: 'ai'",
      "id: 'appearance'",
      "id: 'privacy'",
      "id: 'devices'",
      "id: 'maintenance'",
      "id: 'about'"
    ],
    why: 'Flutter 设置分类必须保持固定模型、构造器与六个内建分类'
  },
  {
    file: SETTINGS_PAGE_FILE,
    patterns: ['class SettingsPage extends ConsumerWidget {', 'buildSettingsCategories(', 'fallbackRoute: AppRoutes.settings'],
    why: 'Flutter 设置页必须由分类构造器生成并保留设置主页回退'
  },
  {
    file: ROUTE_SURFACE_FILE,
    patterns: [
      'String? capabilityForBuiltinRoute(String route) {',
      "if (route == '/settings/ui-providers') return null;",
      "if (route == '/settings') return UICapability.settingsShell;",
      "if (route.startsWith('/settings/')) return UICapability.settingsSection;"
    ],
    why: 'Flutter 设置路由必须映射 settings.shell/settings.section，并豁免 UI Provider 恢复页'
  },
  {
    file: UI_PROVIDER_FILE,
    patterns: ['static const settingsShell = \'settings.shell\';', 'static const settingsSection = \'settings.section\';', 'settingsShell,', 'settingsSection,'],
    why: 'Flutter 设置能力必须在 UI Provider 契约和能力白名单内'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['ServiceID: CoreMemorySearchServiceID'],
    why: 'Core 当前只有 memory.search，Flutter 设置界面属于 NoBuiltin'
  }
]

export const ABSENT_GUARDS = [
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['"settings.read"', '"settings.write"', '"settings.shell"', '"settings.section"'],
    why: 'Core 能力目录不得出现未原子接入的 Flutter 设置服务'
  },
  {
    file: ROUTE_SURFACE_FILE,
    patterns: ["if (route == '/settings') return UICapability.pageProvider;", "if (route == '/settings/ui-providers') return UICapability.settingsSection;"],
    why: '设置主壳与恢复页不得被泛化页面 Provider 绕过'
  },
  {
    file: SETTINGS_NAV_FILE,
    patterns: ['shared_preferences', 'package:http/', 'runApp('],
    why: '设置分类构造禁止直接持久化、联网或启动应用'
  }
]

export const EVIDENCE_ROWS = [
  'Core 能力目录只有 memory.search 一条 CoreCapabilitySpec，B49 在 Core 侧声明为 NoBuiltin',
  'Flutter 设置六个分类 ai/appearance/privacy/devices/maintenance/about 全部由 buildSettingsCategories 构造',
  '/settings 映射 settings.shell，/settings/* 映射 settings.section，/settings/ui-providers 永久豁免接管',
  'settings.shell / settings.section 均在 UI Provider 能力常量与 all 白名单内',
  '全部 Flutter 设置路由受 /settings 内建命名空间保护',
  '设置分类页面统一保留 fallbackRoute: AppRoutes.settings'
]

export function resolveSettingsCapability(route) {
  if (route === '/settings/ui-providers') return null
  if (route === '/settings') return 'settings.shell'
  if (route.startsWith('/settings/')) return 'settings.section'
  return null
}

export function countCoreServiceIds(root) {
  const text = readFileSync(resolve(root, CORE_DESCRIPTORS_FILE), 'utf8')
  return [...text.matchAll(/ServiceID:\s*([A-Za-z0-9_]+)/g)].map((match) => match[1])
}

export function parseSettingsCategories(root) {
  const text = readDartSource(root, SETTINGS_NAV_FILE)
  return [...new Set([...text.matchAll(/\bid:\s*'([^']+)'/g)].map((match) => match[1]))]
}

export function runContractProbe(root) {
  clearDartSourceCache()
  const model = buildDartGateModel(root)
  const categories = parseSettingsCategories(root)
  const coreServices = countCoreServiceIds(root)
  const routeSamples = [
    '/settings',
    '/settings/system',
    '/settings/models/llm',
    '/settings/devices/add',
    '/settings/toolbox/log',
    '/settings/ui-providers'
  ]
  const mappings = routeSamples.map((route) => ({
    route,
    capability: resolveSettingsCapability(route),
    surfaceId: dartCanonicalSurfaceId(model, route),
    protected: dartShadowsProtectedRoute(model.protected, route)
  }))
  const capabilities = model.capabilities
  return {
    model,
    categories,
    coreServices,
    mappings,
    capabilities,
    rows: [
      `core services=${coreServices.length} domainHasCore=false`,
      `categories=${categories.join(',')}`,
      ...mappings.map((item) => `route=${item.route} capability=${item.capability} surfaceId=${item.surfaceId} protected=${item.protected}`)
    ]
  }
}

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const probe = runContractProbe(root)
  if (probe.coreServices.length !== 1) problems.push(`Core 能力数期望 1，实际 ${probe.coreServices.length}`)
  if (JSON.stringify(probe.categories) !== JSON.stringify(EXPECTED_CATEGORIES)) {
    problems.push(`Flutter 设置分类漂移：${probe.categories.join(',')}`)
  }
  const missingCapabilities = EXPECTED_CAPABILITIES.filter((capability) => !probe.capabilities.includes(capability))
  if (missingCapabilities.length > 0) problems.push(`Flutter UI 能力白名单缺少设置能力：${missingCapabilities.join(',')}`)
  for (const item of probe.mappings) {
    if (item.capability !== resolveSettingsCapability(item.route)) problems.push(`设置路由 ${item.route} 能力映射漂移`)
    if (!item.surfaceId.startsWith('surface.settings.')) problems.push(`设置路由 ${item.route} 未映射设置 Surface：${item.surfaceId}`)
    if (!item.protected) problems.push(`设置路由 ${item.route} 未受保护`)
  }
  return {
    status: problems.length === 0 ? 'PASSED' : 'FAILED',
    problems,
    command: `./AmitiaData/node/bin/node ${card.script} && ./AmitiaData/node/bin/node --test scripts/rsi/__tests__/b49-s02-contract.test.mjs`,
    sourceHash: sourceHash(root, [
      SETTINGS_NAV_FILE,
      SETTINGS_PAGE_FILE,
      ROUTE_SURFACE_FILE,
      ROUTE_REGISTRY_FILE,
      UI_PROVIDER_FILE,
      CORE_DESCRIPTORS_FILE
    ]),
    isolationProof: '只读解析 Flutter 设置分类、路由能力、Surface 与 Core 描述符，未运行 Flutter',
    coverage: {
      builtinDeclaration: 'NoBuiltin',
      coreServiceCount: probe.coreServices.length,
      categoryCount: probe.categories.length,
      mappedRoutes: probe.mappings.length,
      protectedRoutes: probe.mappings.filter((item) => item.protected).length,
      recoveryRoutes: probe.mappings.filter((item) => item.capability === null).length
    },
    checks: [
      { id: 'anchors-present', ok: anchorProblems(root, card).length === 0 },
      { id: 'source-guards', ok: validateSource(root).length === 0 },
      { id: 'core-no-builtin', ok: probe.coreServices.length === 1 },
      { id: 'categories-exact', ok: JSON.stringify(probe.categories) === JSON.stringify(EXPECTED_CATEGORIES) },
      { id: 'capability-whitelist', ok: missingCapabilities.length === 0 },
      { id: 'route-capabilities', ok: probe.mappings.every((item) => item.capability === resolveSettingsCapability(item.route)) },
      { id: 'settings-surfaces', ok: probe.mappings.every((item) => item.surfaceId.startsWith('surface.settings.')) },
      { id: 'protected-routes', ok: probe.mappings.every((item) => item.protected) },
      { id: 'safe-recovery-route', ok: probe.mappings.find((item) => item.route === '/settings/ui-providers')?.capability === null }
    ],
    rows: [...EVIDENCE_ROWS, ...probe.rows, ...problems.map((problem) => `问题：${problem}`)]
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

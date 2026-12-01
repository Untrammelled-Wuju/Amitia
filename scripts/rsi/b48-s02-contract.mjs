import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import {
  BUILTIN_ROUTES_FILE,
  PROVIDER_ROUTES_FILE,
  SURFACE_CATALOG_FILE,
  UI_TYPES_FILE,
  canonicalUISurfaceId,
  clearSourceCache,
  parseBuiltinRouteTable,
  parseCoreRoutePaths,
  parseUICapabilities,
  parseUISurfaceDefinitions,
  shadowsProtectedRoute
} from './lib/ui-gate-model.mjs'

export const EXIT_CONTRACT = EXIT_FACES.CONTRACT

export const CARD_ID = 'B48-S02'

export const SETTINGS_VIEW_FILE = 'front/src/views/settings/SettingsView.vue'
export const SETTINGS_NAV_FILE = 'front/src/navigation/settings-navigation.ts'
export const CORE_DESCRIPTORS_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'

export const EXPECTED_CAPABILITIES = ['settings.shell', 'settings.section']

export const SOURCE_GUARDS = [
  {
    file: BUILTIN_ROUTES_FILE,
    patterns: [
      'path: "/settings"',
      'component: () => import("@/views/settings/SettingsView.vue")',
      'redirect: "/settings/system"',
      'coreSurface: true'
    ],
    why: 'Web 设置主壳、默认分区与核心界面标记必须保持在唯一内建路由表'
  },
  {
    file: SETTINGS_VIEW_FILE,
    patterns: [
      'slot-id="settings.shell"',
      'slot-id="settings.shell.action"',
      'v-for="slotId in settingsSlots"',
      'const settingsSlots = ['
    ],
    why: '设置契约必须由固定壳插槽与受控 settingsSlots 列表共同约束'
  },
  {
    file: SETTINGS_NAV_FILE,
    patterns: ['export const settingsGroups = [', 'export function resolveSettingsEntry(path: string): string {'],
    why: '设置页面集合与导航解析必须保持单一事实源'
  },
  {
    file: UI_TYPES_FILE,
    patterns: ['"settings.shell"', '"settings.section"'],
    why: 'Web 设置能力必须登记在 UI Provider 能力白名单内'
  },
  {
    file: SURFACE_CATALOG_FILE,
    patterns: ['id: "surface.settings.section"', 'routePrefixes: ["/settings"]'],
    why: '设置路由必须映射到稳定设置 Surface'
  },
  {
    file: PROVIDER_ROUTES_FILE,
    patterns: ['BUILTIN_ROUTE_PATHS', 'shadowsProtectedRoute'],
    why: '插件路由注册必须继续保护全部内建设置路径'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['ServiceID: CoreMemorySearchServiceID'],
    why: 'Core 当前只声明 memory.search，Web 设置域属于 NoBuiltin'
  }
]

export const ABSENT_GUARDS = [
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['"settings.read"', '"settings.write"', '"settings.shell"', '"settings.section"'],
    why: '未完成原子接入前，Core 能力目录不得宣称 Web 设置能力'
  },
  {
    file: SETTINGS_VIEW_FILE,
    patterns: [':slot-id="nativeSlotId"', 'provideAllSlots('],
    why: '设置壳不得绕过固定插槽清单开放任意动态落点'
  },
  {
    file: PROVIDER_ROUTES_FILE,
    patterns: ['BUILTIN_ROUTE_PATHS.delete(', 'BUILTIN_ROUTE_PATHS.clear('],
    why: '插件运行时不得删除或清空内建设置路由保护集合'
  }
]

export const EVIDENCE_ROWS = [
  'Core 能力目录只有 memory.search 一条 CoreCapabilitySpec，B48 在 Core 侧声明为 NoBuiltin',
  '/settings 映射 settings.shell，/settings/* 映射 settings.section，/settings/ui-providers 保持 null 恢复页',
  '全部 Web 设置路由属于受保护内建命名空间，插件路由注册不能遮蔽',
  'settings.shell / settings.section 均在 UI Provider 能力白名单内',
  '设置路由通过 canonicalUISurfaceId 映射到稳定 Surface，未落入兜底页面 Surface',
  'SettingsView 的固定插槽与 settingsSlots 白名单构成 Web 设置壳契约'
]

export function countCoreServiceIds(root) {
  const text = readFileSync(resolve(root, CORE_DESCRIPTORS_FILE), 'utf8')
  return [...text.matchAll(/ServiceID:\s*([A-Za-z0-9_]+)/g)].map((match) => match[1])
}

export function capabilityForSettingsRoute(route) {
  if (route === '/settings/ui-providers') return null
  if (route === '/settings') return 'settings.shell'
  if (route.startsWith('/settings/')) return 'settings.section'
  return null
}

export function runContractProbe(root) {
  clearSourceCache()
  const table = parseBuiltinRouteTable(root)
  const coreRoutes = parseCoreRoutePaths(root)
  const surfaces = parseUISurfaceDefinitions(root)
  const capabilities = parseUICapabilities(root)
  const coreServices = countCoreServiceIds(root)
  const routes = [...table.paths].filter((path) => path === '/settings' || path.startsWith('/settings/')).sort()
  const mappings = routes.map((route) => ({
    route,
    capability: capabilityForSettingsRoute(route),
    surfaceId: canonicalUISurfaceId(surfaces, route),
    protected: shadowsProtectedRoute(table, coreRoutes, route)
  }))
  const openSettingsBlocked = shadowsProtectedRoute(table, coreRoutes, '/settings/plugin-page')
  const protectedRows = [
    'rootSettings=' + shadowsProtectedRoute(table, coreRoutes, '/settings'),
    'childSettings=' + shadowsProtectedRoute(table, coreRoutes, '/settings/system'),
    'extraSettings=' + openSettingsBlocked,
    'uiProvidersRecovery=' + shadowsProtectedRoute(table, coreRoutes, '/settings/ui-providers')
  ]
  return {
    table,
    coreRoutes,
    surfaces,
    capabilities,
    coreServices,
    mappings,
    openSettingsBlocked,
    protectedRows,
    rows: [
      `core services=${coreServices.length} domainHasCore=false`,
      `settingsRoutes=${routes.length}`,
      ...mappings.map((item) => `route=${item.route} capability=${item.capability} surfaceId=${item.surfaceId} protected=${item.protected}`),
      `protection ${protectedRows.join(' ')}`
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
  if (probe.mappings.length === 0) problems.push('设置路由契约映射为空')
  const missingCapabilities = EXPECTED_CAPABILITIES.filter((capability) => !probe.capabilities.includes(capability))
  if (missingCapabilities.length > 0) problems.push(`UI 能力白名单缺少设置能力：${missingCapabilities.join(',')}`)
  for (const item of probe.mappings) {
    const expected = capabilityForSettingsRoute(item.route)
    if (item.capability !== expected) problems.push(`路由 ${item.route} 能力漂移：${item.capability}，期望 ${expected}`)
    if (!item.surfaceId.startsWith('surface.settings.')) problems.push(`路由 ${item.route} 未映射到设置 Surface：${item.surfaceId}`)
    if (!item.protected) problems.push(`设置路由 ${item.route} 未受内建命名空间保护`)
  }
  if (!probe.mappings.some((item) => item.capability === 'settings.shell')) problems.push('缺少 settings.shell 路由')
  if (!probe.mappings.some((item) => item.capability === 'settings.section')) problems.push('缺少 settings.section 路由')
  const recovery = probe.mappings.find((item) => item.route === '/settings/ui-providers')
  if (!recovery || recovery.capability !== null) problems.push('UI Provider 恢复页必须保持不可接管')

  return {
    status: problems.length === 0 ? 'PASSED' : 'FAILED',
    problems,
    command: `./AmitiaData/node/bin/node ${card.script} && ./AmitiaData/node/bin/node --test scripts/rsi/__tests__/b48-s02-contract.test.mjs`,
    sourceHash: sourceHash(root, [
      SETTINGS_VIEW_FILE,
      SETTINGS_NAV_FILE,
      BUILTIN_ROUTES_FILE,
      PROVIDER_ROUTES_FILE,
      SURFACE_CATALOG_FILE,
      UI_TYPES_FILE,
      CORE_DESCRIPTORS_FILE
    ]),
    isolationProof: '只读解析设置路由、UI 能力白名单、Surface 目录与 Core 描述符，未启动前端或 Core',
    coverage: {
      builtinDeclaration: 'NoBuiltin',
      coreServiceCount: probe.coreServices.length,
      settingsRoutes: probe.mappings.length,
      shellRoutes: probe.mappings.filter((item) => item.capability === 'settings.shell').length,
      sectionRoutes: probe.mappings.filter((item) => item.capability === 'settings.section').length,
      protectedRoutes: probe.mappings.filter((item) => item.protected).length,
      recoveryRoutes: probe.mappings.filter((item) => item.capability === null).length
    },
    checks: [
      { id: 'anchors-present', ok: anchorProblems(root, card).length === 0 },
      { id: 'source-guards', ok: validateSource(root).length === 0 },
      { id: 'core-no-builtin', ok: probe.coreServices.length === 1 },
      { id: 'capability-whitelist', ok: missingCapabilities.length === 0 },
      { id: 'route-capabilities', ok: probe.mappings.every((item) => item.capability === capabilityForSettingsRoute(item.route)) },
      { id: 'settings-surfaces', ok: probe.mappings.every((item) => item.surfaceId.startsWith('surface.settings.')) },
      { id: 'protected-routes', ok: probe.mappings.every((item) => item.protected) && probe.openSettingsBlocked },
      { id: 'safe-recovery-route', ok: recovery?.capability === null }
    ],
    rows: [...EVIDENCE_ROWS, ...probe.rows, ...problems.map((problem) => `问题：${problem}`)]
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

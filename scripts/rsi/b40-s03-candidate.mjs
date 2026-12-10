import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import {
  BUILTIN_ROUTES_FILE,
  NAVIGATION_FILE,
  PAGE_PROVIDER_FILE,
  PROVIDER_ROUTES_FILE,
  PROVIDER_RUNTIME_FILE,
  canonicalUISurfaceId,
  clearSourceCache,
  collectProviderRoutes,
  hasSafeRouteSyntax,
  parseBuiltinRouteTable,
  parseCoreRoutePaths,
  parseNavigationRegistry,
  parseUISurfaceDefinitions,
  providerCompatibilityIssue,
  providerMatchesRoute,
  resolvePageProvider,
  resolvePageTitle,
  shadowsProtectedRoute
} from './lib/ui-gate-model.mjs'
import {
  CLIENT_RUNTIME_FILE,
  EXTENSION_PAGE_HOST_FILE,
  clearSlotCache,
  clientContributionIssue,
  clientPageStates,
  declarativeContributionIssues,
  parseHostSlotInventory,
  resolvePluginSurfaceKind
} from './lib/ui-slot-model.mjs'

export const EXIT_CANDIDATE = EXIT_FACES.CANDIDATE

export const CARD_ID = 'B40-S03'

export const HOSTILE_SURFACE = 'surface.plugin.unknown'

export const DOMAIN_PAGE_URL = '/extension/page/rsi-b40-page'

export const DOMAIN_CONTAINER_ROUTE = '/extensions'

export const REJECTED_PAGE_URLS = [DOMAIN_PAGE_URL, DOMAIN_CONTAINER_ROUTE, '/chat', '/memory']

export const TEXT_GATES = [
  {
    gate: 'schema-client-code',
    file: CLIENT_RUNTIME_FILE,
    snippet: 'clientCode is not supported',
    expected: 'client package com.example.b40@1.0.0 contribution panel clientCode is not supported',
    why: '动态 Schema 里带可执行 clientCode 的声明必须被原样拒绝'
  },
  {
    gate: 'schema-source-missing',
    file: CLIENT_RUNTIME_FILE,
    snippet: 'requires a published schema source',
    expected: 'client package com.example.b40@1.0.0 contribution panel requires a published schema source',
    why: '没有已发布 Schema 来源的贡献无法渲染，必须在归一化阶段拒绝'
  },
  {
    gate: 'schema-source-half',
    file: CLIENT_RUNTIME_FILE,
    snippet: 'requires both sourceExtensionId and sourceContributionId',
    expected: 'client package com.example.b40@1.1.0 contribution panel requires both sourceExtensionId and sourceContributionId',
    why: 'Schema 来源只给一半属于非法声明；B40 复核后成对校验已前移，半来源精确命中该拒绝'
  },
  {
    gate: 'schema-node-projection',
    file: CLIENT_RUNTIME_FILE,
    snippet: 'requires eventTypes and startEvents',
    expected: 'conversation node node-1 requires eventTypes and startEvents',
    why: '会话节点声明缺少投影事件时必须被拒绝'
  },
  {
    gate: 'slot-undeclared',
    file: CLIENT_RUNTIME_FILE,
    snippet: 'is not declared',
    expected: 'client slot character.detail.action is not declared',
    why: '插件向未声明的宿主插槽注入属于越权插槽，必须被原样拒绝'
  },
  {
    gate: 'slot-cross-owner',
    file: CLIENT_RUNTIME_FILE,
    snippet: 'belongs to ${existing.parentSlotId}, not ${normalizedSlotId}',
    expected: 'child slot chat.header.action belongs to chat.sidebar.panel, not extension.page.main',
    why: '子插槽归属不可跨贡献转移，声明他人父插槽必须被拒绝'
  },
  {
    gate: 'slot-duplicate',
    file: CLIENT_RUNTIME_FILE,
    snippet: 'already registered',
    expected: 'client slot contribution extension.page.main/com.example.b40:panel already registered',
    why: '重复注册同一插槽贡献属于重复请求，必须被拒绝而不是叠加'
  },
  {
    gate: 'provider-disabled',
    file: PROVIDER_RUNTIME_FILE,
    snippet: 'return "provider-disabled"',
    expected: 'provider-disabled',
    why: '未授权的插件 UI 声明必须被原样拒绝'
  },
  {
    gate: 'entry-unavailable',
    file: PROVIDER_RUNTIME_FILE,
    snippet: 'return `entry-unavailable:${platform}`',
    expected: 'entry-unavailable:web',
    why: '声明没有 web 入口时不能落地到 Web 宿主'
  },
  {
    gate: 'app-version',
    file: PROVIDER_RUNTIME_FILE,
    snippet: 'return `app-version-required:${req.minAppVersion}`',
    expected: 'app-version-required:9.9.9',
    why: '宿主 App 版本低于声明要求时必须原文拒绝'
  },
  {
    gate: 'runtime-version',
    file: PROVIDER_RUNTIME_FILE,
    snippet: 'return `runtime-version-required:${req.minRuntimeVersion}`',
    expected: 'runtime-version-required:9.9.9',
    why: '宿主运行时版本低于声明要求时必须原文拒绝'
  }
]

export const PREDICATE_GATES = [
  { gate: 'surface-mismatch', field: 'matched', value: 'false', why: '错误的 Surface 选择器匹配不到本域任何路由' },
  { gate: 'surface-kind', field: 'mismatch', value: 'true', why: '声明为 schema 页却以 client_module 沙箱注册时，Surface 判定仍给 schema，声明与渲染类型不一致' },
  { gate: 'illegal-route-syntax', field: 'safe', value: 'false', why: '非法路由 Schema（查询串）被语法校验拒绝' },
  { gate: 'illegal-route-syntax', field: 'kept', value: '0', why: '非法路由不进入候选集' },
  { gate: 'privileged-namespace', field: 'shadowed', value: 'true', why: '越权占用内建扩展页命名空间' },
  { gate: 'privileged-namespace', field: 'kept', value: '0', why: '越权命名空间的声明被丢弃' },
  { gate: 'surface-kind-client', field: 'kind', value: 'none', why: '未登记为 schema/native 的贡献类型走 client_module 渲染' }
]

export const SOURCE_GUARDS = [
  {
    file: PROVIDER_RUNTIME_FILE,
    patterns: [
      'if (!provider.enabled) return "provider-disabled"',
      'if (!selectProviderEntry(provider, platform)) return `entry-unavailable:${platform}`',
      'if (compareVersion(ctx.appVersion, req.minAppVersion) < 0) return `app-version-required:${req.minAppVersion}`',
      'if (compareVersion(ctx.runtimeVersion, req.minRuntimeVersion) < 0) return `runtime-version-required:${req.minRuntimeVersion}`'
    ],
    why: '四类文本拒绝原因必须由兼容性闸原文生成，逐字断言才有意义'
  },
  {
    file: PROVIDER_ROUTES_FILE,
    patterns: ['!hasSafeRouteSyntax(path) ||', 'shadowsProtectedRoute(path) ||', 'if (corePaths.has(route.path) || shadowsProtectedRoute(route.path)) continue;'],
    why: '非法路由 Schema 与越权命名空间必须在收集期与装配期都被拦下'
  },
  {
    file: CLIENT_RUNTIME_FILE,
    patterns: [
      'if (!parentDefinition) throw new Error(`client slot ${normalizedSlotId} is not declared`);',
      'throw new Error(`child slot ${child.slotId} belongs to ${existing.parentSlotId}, not ${normalizedSlotId}`);',
      'throw new Error(`client slot contribution ${normalizedSlotId}/${mapKey} already registered`);',
      'throw new Error(`client package ${id}@${version} contribution ${item.key || "?"} clientCode is not supported`);',
      'throw new Error(`conversation node ${key} requires eventTypes and startEvents`);'
    ],
    why: '插槽与动态 Schema 的拒绝原因必须是运行时原文，本卡逐字断言'
  },
  {
    file: PAGE_PROVIDER_FILE,
    patterns: ['const builtin = providers.find(', 'if (routeCandidates.length > 0) return routeCandidates[0];', 'return builtin;'],
    why: '被拒候选不得顶替内建页面，解析必须回落到内建提供者'
  },
  {
    file: EXTENSION_PAGE_HOST_FILE,
    patterns: ['const isError = computed(', '未知页面类型', 'failed: "失败"', 'incompatible: "不兼容"'],
    why: '旧入口仍可用由内建扩展页宿主承接：错误状态徽标与未知类型占位都在宿主内，不白屏'
  },
  {
    file: BUILTIN_ROUTES_FILE,
    patterns: ['{ path: "/extension/page/:pageId", name: "extensionPage"'],
    why: '内建扩展页路由是旧入口仍可用的最后依据'
  }
]

export const ABSENT_GUARDS = [
  {
    file: PAGE_PROVIDER_FILE,
    patterns: ['document.', 'localStorage', 'fetch('],
    why: '页面解析必须是纯函数，不得在解析期触碰 DOM、存储或网络'
  },
  {
    file: CLIENT_RUNTIME_FILE,
    patterns: ['localStorage.setItem', 'sessionStorage.setItem'],
    why: '插槽注册与拒绝不得写浏览器存储，被拒声明不能留下副作用'
  },
  {
    file: BUILTIN_ROUTES_FILE,
    patterns: ['providerId:', 'trustLevel:'],
    why: '内建路由表不得携带插件身份或信任字段，旧页面与插件声明必须彻底分离'
  }
]

export const EVIDENCE_ROWS = [
  'N2 覆盖非法输入与重复请求两类：非法动态 Schema、非法路由语法、重复插槽注册逐条被拒',
  '错误 Surface：声明选取 surface.plugin.unknown 的候选匹配不到本域路由，不产生任何页面',
  '错误 Surface：渲染类型判定按 kind 优先，schema_page 声明即使 sandbox 为 client_module 仍拿到 schema 渲染器，本卡把该优先级作为观察记录',
  '非法 Schema：clientCode、缺少已发布 Schema 来源、来源只给一半、会话节点缺投影事件四类均被原文拒绝',
  '非法 Schema：带查询串的路由声明被 hasSafeRouteSyntax 拒绝，不进入候选集',
  '越权插槽：向未声明插槽注入被 client slot ... is not declared 拒绝',
  '越权插槽：声明他人父插槽的子插槽被 child slot ... belongs to ..., not ... 拒绝',
  '重复请求：同插槽同 key 的二次注册被 client slot contribution ... already registered 拒绝',
  '版本不兼容：未启用、无 web 入口、App 版本过低、运行时版本过低四类均给出原文原因',
  '旧入口仍可用：被拒后内建路由表与导航项保持不变，内建扩展页宿主以状态徽标承接失败，不伪报 VERIFIED'
]

function provider(overrides) {
  return {
    providerId: 'com.example.b40/plugin/page',
    extensionId: 'com.example.b40',
    capability: 'page.provider',
    mode: 'replace',
    priority: 9999,
    entries: { web: { type: 'builtin_native' } },
    enabled: true,
    ...overrides
  }
}

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function checkSnippets(root) {
  const problems = []
  for (const gate of TEXT_GATES) {
    const text = readFileSync(resolve(root, gate.file), 'utf8')
    if (!text.includes(gate.snippet)) problems.push(`${gate.file} 缺少拒绝原文片段「${gate.snippet}」（${gate.why}）`)
  }
  return problems
}

export function runCandidateProbe(root) {
  clearSourceCache()
  clearSlotCache()
  const table = parseBuiltinRouteTable(root)
  const coreRoutes = parseCoreRoutePaths(root)
  const definitions = parseUISurfaceDefinitions(root)
  const nav = parseNavigationRegistry(root)
  const inventory = parseHostSlotInventory(root)
  const rows = []
  const reasons = {}

  const surfaceMismatch = provider({ metadata: { surfaces: [HOSTILE_SURFACE] } })
  const matched = providerMatchesRoute(surfaceMismatch, DOMAIN_PAGE_URL, definitions)
  const canonical = canonicalUISurfaceId(definitions, DOMAIN_PAGE_URL)
  rows.push(`gate=surface-mismatch matched=${matched} declaredSurface=${HOSTILE_SURFACE} targetSurface=${canonical}`)

  const schemaContribution = { kind: 'schema_page', sandbox: 'client_module' }
  const surfaceKind = resolvePluginSurfaceKind(schemaContribution)
  const clientKind = resolvePluginSurfaceKind({ kind: 'web_page', sandbox: 'client_module' })
  rows.push(
    `gate=surface-kind kind=${surfaceKind} declaredSandbox=${schemaContribution.sandbox} expectedForSandbox=none mismatch=${surfaceKind !== 'none'}`
  )
  rows.push(`gate=surface-kind-client kind=${clientKind} declaredKind=web_page sandbox=client_module`)

  const illegalPath = '/extension/page?a=1'
  const illegalRegistry = provider({
    providerId: 'com.example.b40/illegal',
    capability: 'route.registry',
    metadata: { routes: [{ id: 'illegal', path: illegalPath, providerId: 'com.example.b40/plugin/page', capability: 'page.provider' }] }
  })
  rows.push(`gate=illegal-route-syntax safe=${hasSafeRouteSyntax(illegalPath)} kept=${collectProviderRoutes(illegalRegistry, table, coreRoutes).length} path=${illegalPath}`)

  const privilegedRegistry = provider({
    providerId: 'com.example.b40/privileged',
    capability: 'route.registry',
    metadata: { routes: [{ id: 'steal', path: DOMAIN_PAGE_URL, providerId: 'com.example.b40/plugin/page', capability: 'page.provider' }] }
  })
  rows.push(
    `gate=privileged-namespace shadowed=${shadowsProtectedRoute(table, coreRoutes, DOMAIN_PAGE_URL)} kept=${collectProviderRoutes(privilegedRegistry, table, coreRoutes).length} path=${DOMAIN_PAGE_URL}`
  )

  const declarative = declarativeContributionIssues({
    id: 'com.example.b40',
    version: '1.0.0',
    contributions: [{ key: 'panel', slotId: 'extension.page.main', clientCode: 'export default {}' }]
  })
  reasons['schema-client-code'] = declarative[0] ?? null

  const noSource = declarativeContributionIssues({
    id: 'com.example.b40',
    version: '1.0.0',
    contributions: [{ key: 'panel', slotId: 'extension.page.main' }]
  })
  reasons['schema-source-missing'] = noSource[0] ?? null

  const halfSource = declarativeContributionIssues({
    id: 'com.example.b40',
    version: '1.1.0',
    contributions: [{ key: 'panel', slotId: 'extension.page.main', sourceExtensionId: 'com.example.b40' }]
  })
  reasons['schema-source-half'] = halfSource[0] ?? null
  rows.push(
    `observe=schema-source-half actual=${reasons['schema-source-half'] ?? 'none'} note=B40 复核后成对校验前移，半来源精确命中（TS 运行时与 ui-slot-model 已同口径）`
  )

  const badNode = declarativeContributionIssues({
    id: 'com.example.b40',
    version: '1.0.0',
    contributions: [],
    conversationNodes: [{ key: 'node-1', sourceExtensionId: 'com.example.b40', sourceContributionId: 'panel', projection: { eventTypes: [], startEvents: [] } }]
  })
  reasons['schema-node-projection'] = badNode[0] ?? null

  const declaredSlots = new Map([
    ['extension.page.main', { kind: 'single', scope: 'root' }],
    ['provider.page.provider', { kind: 'single', scope: 'root' }],
    ['chat.header.action', { kind: 'list', scope: 'session', parentSlotId: 'chat.sidebar.panel' }]
  ])
  reasons['slot-undeclared'] =
    clientContributionIssue({ pluginId: 'com.example.b40', slotId: 'character.detail.action', key: 'panel', component: {} }, { declaredSlots }) ?? null
  reasons['slot-cross-owner'] =
    clientContributionIssue(
      {
        pluginId: 'com.example.b40',
        slotId: 'extension.page.main',
        key: 'panel',
        component: {},
        children: [{ slotId: 'chat.header.action', kind: 'list', scope: 'session' }]
      },
      { declaredSlots, prefixes: inventory.prefixes }
    ) ?? null
  reasons['slot-duplicate'] =
    clientContributionIssue(
      { pluginId: 'com.example.b40', slotId: 'extension.page.main', key: 'panel', component: {} },
      { declaredSlots, activeContributions: new Set(['extension.page.main/com.example.b40:panel']) }
    ) ?? null

  const textCases = [
    { gate: 'provider-disabled', provider: provider({ enabled: false }), context: { platform: 'web', appVersion: '1.0.0', runtimeVersion: '1.0.0' } },
    { gate: 'entry-unavailable', provider: provider({ entries: { android: { type: 'builtin_native' } } }), context: { platform: 'web', appVersion: '1.0.0' } },
    { gate: 'app-version', provider: provider({ deviceRequirements: { minAppVersion: '9.9.9' } }), context: { platform: 'web', appVersion: '1.0.0' } },
    { gate: 'runtime-version', provider: provider({ deviceRequirements: { minRuntimeVersion: '9.9.9' } }), context: { platform: 'web', runtimeVersion: '1.0.0' } }
  ]
  for (const item of textCases) {
    reasons[item.gate] = providerCompatibilityIssue(item.provider, item.context, 'web')
  }

  const rejected = [
    surfaceMismatch,
    provider({ enabled: false }),
    provider({ entries: { android: { type: 'builtin_native' } } }),
    provider({ deviceRequirements: { minAppVersion: '9.9.9' } }),
    provider({ deviceRequirements: { minRuntimeVersion: '9.9.9' } })
  ]
  const context = { platform: 'web', appVersion: '1.0.0', runtimeVersion: '1.0.0', localRuntime: true, deviceId: 'dev-b40', deviceOnline: true }
  const resolvedAfterReject = REJECTED_PAGE_URLS.map(
    (path) => `${path}=${resolvePageProvider(rejected, null, 'page.provider', path, context, definitions) === null ? 'builtin-render' : 'plugin'}`
  )
  const titles = ['/chat', '/memory', DOMAIN_PAGE_URL].map((path) => `${path}=${resolvePageTitle(path, nav.items, nav.pageTitles)}`)
  const states = clientPageStates(root)
  const errorStates = ['failed', 'disabled', 'not_installed', 'incompatible'].filter((state) => states.includes(state))
  rows.push(`old-page routes=${table.routes.length} navItems=${nav.items.length} resolved=${resolvedAfterReject.join(' ')}`)
  rows.push(`old-page titles=${titles.join(' ')} states=${states.length} errorStates=${errorStates.join(',')}`)
  rows.push(`gate=no-false-verified claims=0 pluginTakeover=${resolvedAfterReject.some((row) => !row.endsWith('builtin-render'))}`)

  return { rows, reasons, table, nav, definitions, inventory, matched, surfaceKind, canonical, resolvedAfterReject, titles, states, errorStates }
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

  for (const gate of TEXT_GATES) {
    const actual = probe.reasons[gate.gate]
    if (actual === undefined || actual === null) {
      problems.push(`缺失 ${gate.gate} 闸的拒绝记录（${gate.why}）`)
      continue
    }
    if (actual !== gate.expected) problems.push(`${gate.gate} 闸拒绝原因未逐字保留：期望「${gate.expected}」，实际「${actual}」`)
  }
  for (const gate of PREDICATE_GATES) {
    const actual = gates[gate.gate]?.[gate.field]
    if (actual === undefined) {
      problems.push(`缺失 ${gate.gate} 闸的判定记录（${gate.why}）`)
      continue
    }
    if (actual !== gate.value) problems.push(`${gate.gate} 闸判定不符：期望 ${gate.field}=${gate.value}，实际 ${actual}`)
  }
  const takenOver = probe.resolvedAfterReject.filter((row) => !row.endsWith('builtin-render'))
  if (takenOver.length > 0) problems.push(`旧入口被候选接管：${takenOver.join(', ')}`)
  if (probe.titles[0] !== '/chat=新对话' || probe.titles[1] !== '/memory=记忆') problems.push(`旧入口标题解析失效：${probe.titles.join(' ')}`)
  if (probe.errorStates.length !== 4) problems.push(`扩展页宿主错误状态不全：${probe.errorStates.join(',')}`)
  if (gates['no-false-verified']?.claims !== '0') problems.push('不得伪报 VERIFIED')
  if (gates['no-false-verified']?.pluginTakeover !== 'false') problems.push('不得声称插件已接管')

  const rows = [
    ...EVIDENCE_ROWS,
    ...probe.rows,
    ...TEXT_GATES.map((gate) => `逐字断言 gate=${gate.gate} reason=${gate.expected}（原文片段见于 ${gate.file}）`),
    ...PREDICATE_GATES.map((gate) => `谓词断言 gate=${gate.gate} ${gate.field}=${gate.value}`),
    '未安装任何插件、未修改内建路由表、未接管任何页面；本卡不产生 VERIFIED 声明'
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且为文件` },
    { id: 'text-gates', ok: TEXT_GATES.every((gate) => probe.reasons[gate.gate] === gate.expected), detail: `${TEXT_GATES.length} 条文本拒绝原因逐字一致` },
    { id: 'snippet-preserved', ok: checkSnippets(root).length === 0, detail: `${TEXT_GATES.length} 条拒绝原文片段在源文件中逐字存在` },
    { id: 'predicate-gates', ok: PREDICATE_GATES.every((gate) => gates[gate.gate]?.[gate.field] === gate.value), detail: `${PREDICATE_GATES.length} 条谓词判定符合期望` },
    { id: 'surface-gate', ok: gates['surface-mismatch']?.matched === 'false' && gates['surface-kind']?.mismatch === 'true' && gates['surface-kind-client']?.kind === 'none', detail: `错误 Surface 匹配=${gates['surface-mismatch']?.matched}，schema_page 判定=${gates['surface-kind']?.kind}（声明 sandbox=client_module），web_page 判定=${gates['surface-kind-client']?.kind}` },
    { id: 'schema-gate', ok: ['schema-client-code', 'schema-source-missing', 'schema-source-half', 'schema-node-projection'].every((gate) => typeof probe.reasons[gate] === 'string') && probe.reasons['schema-source-half'] === 'client package com.example.b40@1.1.0 contribution panel requires both sourceExtensionId and sourceContributionId', detail: '四类动态 Schema 非法声明全部被拒，半来源精确命中成对校验（B40 复核后口径）' },
    { id: 'slot-gate', ok: ['slot-undeclared', 'slot-cross-owner', 'slot-duplicate'].every((gate) => typeof probe.reasons[gate] === 'string'), detail: '越权插槽与重复注册全部被拒' },
    { id: 'version-gate', ok: ['provider-disabled', 'entry-unavailable', 'app-version', 'runtime-version'].every((gate) => typeof probe.reasons[gate] === 'string'), detail: '四类兼容性拒绝全部有原文原因' },
    { id: 'route-gate', ok: gates['illegal-route-syntax']?.safe === 'false' && gates['illegal-route-syntax']?.kept === '0' && gates['privileged-namespace']?.shadowed === 'true' && gates['privileged-namespace']?.kept === '0', detail: '非法路由与越权命名空间均未进入候选集' },
    { id: 'old-page-usable', ok: takenOver.length === 0 && probe.titles[0] === '/chat=新对话' && probe.titles[1] === '/memory=记忆', detail: `被拒后内建路由 ${probe.table.routes.length} 条、导航 ${probe.nav.items.length} 条、标题回退正常` },
    { id: 'error-state-hosted', ok: probe.errorStates.length === 4, detail: `扩展页宿主承接 ${probe.states.length} 个状态，错误状态 ${probe.errorStates.join('/')}` },
    { id: 'no-false-verified', ok: gates['no-false-verified']?.claims === '0' && gates['no-false-verified']?.pluginTakeover === 'false', detail: '未伪报 VERIFIED、未声称接管' },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && (item.includes('.ts') || item.includes('.vue'))), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      gates: TEXT_GATES.length + PREDICATE_GATES.length,
      textGates: TEXT_GATES.length,
      predicateGates: PREDICATE_GATES.length,
      rejected: TEXT_GATES.length + PREDICATE_GATES.length,
      installed: 0,
      verifiedClaims: 0,
      pluginTakeover: false,
      hostStates: probe.states.length,
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [PROVIDER_RUNTIME_FILE, PROVIDER_ROUTES_FILE, PAGE_PROVIDER_FILE, CLIENT_RUNTIME_FILE, EXTENSION_PAGE_HOST_FILE, BUILTIN_ROUTES_FILE, NAVIGATION_FILE]),
    command: `node scripts/rsi/b40-s03-candidate.mjs && node --test scripts/rsi/__tests__/b40-s03-candidate.test.mjs（候选声明在内存中构造，不安装插件、不启动前端）`,
    checks,
    rows,
    problems,
    isolationProof: '候选声明、插槽表与宿主上下文均为本进程内存对象；未安装插件、未写入任何配置、未启动前端构建、未打开浏览器、未启动 Core'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

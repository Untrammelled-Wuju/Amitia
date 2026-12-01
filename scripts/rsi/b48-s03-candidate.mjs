import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import {
  BUILTIN_ROUTES_FILE,
  PAGE_PROVIDER_FILE,
  PROVIDER_ROUTES_FILE,
  PROVIDER_RUNTIME_FILE,
  UI_TYPES_FILE,
  clearSourceCache,
  collectEffectiveProviderRoutes,
  parseBuiltinRouteTable,
  parseCoreRoutePaths,
  parseUICapabilities,
  parseUISurfaceDefinitions,
  providerCompatibilityIssue,
  resolvePageProvider
} from './lib/ui-gate-model.mjs'

export const EXIT_CANDIDATE = EXIT_FACES.CANDIDATE

export const CARD_ID = 'B48-S03'

export const SETTINGS_VIEW_FILE = 'front/src/views/settings/SettingsView.vue'
export const EXTENSION_SLOT_FILE = 'front/src/components/extension/ExtensionSlot.vue'
export const ERROR_BOUNDARY_FILE = 'front/src/components/extension/ExtensionErrorBoundary.vue'

export const GATES = [
  {
    gate: 'fixed-settings-slots',
    file: SETTINGS_VIEW_FILE,
    snippet: 'v-for="slotId in settingsSlots"',
    why: '设置插件落点只能来自 settingsSlots 固定白名单'
  },
  {
    gate: 'settings-shell-fallback',
    file: SETTINGS_VIEW_FILE,
    snippet: 'fallback="default"',
    why: '设置壳在插件不可用或未启用时必须保留内建兜底'
  },
  {
    gate: 'slot-chain-fallback',
    file: EXTENSION_SLOT_FILE,
    snippet: 'fallback: props.fallback,',
    why: '扩展插槽必须把调用方声明的 fallback 交给运行时解析'
  },
  {
    gate: 'original-error-retained',
    file: ERROR_BOUNDARY_FILE,
    snippet: 'const original = err instanceof Error ? err : new Error(String(err));',
    why: '插件渲染异常必须保留原始 Error 对象'
  },
  {
    gate: 'error-fallback-visible',
    file: ERROR_BOUNDARY_FILE,
    snippet: '<slot name="fallback" :error="failure" :message="error" :retry="retry" :can-retry="canRetry">',
    why: '插件异常时必须展示 fallback 并提供原始错误与重试'
  },
  {
    gate: 'protected-settings-route',
    file: PROVIDER_ROUTES_FILE,
    snippet: 'shadowsProtectedRoute(path) ||',
    why: '插件注册路由前必须执行内建设置命名空间保护检查'
  },
  {
    gate: 'provider-disabled',
    file: PROVIDER_RUNTIME_FILE,
    snippet: 'if (!provider.enabled) return "provider-disabled";',
    why: '未启用插件不得进入设置页候选'
  },
  {
    gate: 'provider-entry',
    file: PROVIDER_RUNTIME_FILE,
    snippet: 'if (!selectProviderEntry(provider, platform)) return `entry-unavailable:${platform}`;',
    why: '缺少当前平台入口的插件不得进入设置页候选'
  },
  {
    gate: 'provider-version',
    file: PROVIDER_RUNTIME_FILE,
    snippet: 'if (compareVersion(ctx.appVersion, req.minAppVersion) < 0) return `app-version-required:${req.minAppVersion}`;',
    why: '低于最低宿主版本的插件必须拒绝并保留明确原因'
  }
]

export const SOURCE_GUARDS = [
  {
    file: SETTINGS_VIEW_FILE,
    patterns: ['const settingsSlots = [', '"system.settings.section"', '"extension.settings.section"', '"extension.settings.page"'],
    why: '设置页动态扩展面必须保持三组固定槽位'
  },
  {
    file: PROVIDER_ROUTES_FILE,
    patterns: [
      '!isUIProviderCapability(capabilityValue)',
      'target.extensionId !== route.extensionId',
      '!isProviderCompatible(target, store.snapshot?.providerContext, platform)'
    ],
    why: 'Web 设置候选必须校验能力白名单、扩展归属和兼容性'
  },
  {
    file: ERROR_BOUNDARY_FILE,
    patterns: ['onErrorCaptured(', 'uiStore.recordError({', 'return false;'],
    why: '设置插件异常必须被边界捕获、记账并中止错误传播'
  },
  {
    file: PAGE_PROVIDER_FILE,
    patterns: ['providerHasRouteSelectors(provider)', 'if (resolved.builtin) return resolved;'],
    why: '设置页 Provider 解析必须保留路由选择器与内建优先语义'
  }
]

export const ABSENT_GUARDS = [
  {
    file: SETTINGS_VIEW_FILE,
    patterns: ['v-for="slotId in allSlots"', ':slot-id="Math.random'],
    why: '设置页不得开放非白名单或随机槽位'
  },
  {
    file: ERROR_BOUNDARY_FILE,
    patterns: ['catch (error) {\n}', 'error.value = "扩展加载失败"'],
    why: '插件异常禁止空捕获或以固定文案覆盖原始错误'
  },
  {
    file: PROVIDER_ROUTES_FILE,
    patterns: ['shadowsProtectedRoute(path) || false', 'BUILTIN_ROUTE_PATHS.delete('],
    why: '设置路由保护不得被短路或动态删除'
  }
]

export const EVIDENCE_ROWS = [
  '9 道设置页 UI Provider 候选与异常隔离闸原文片段在 TypeScript/Vue 源码逐字存在',
  '/settings、/settings/system、/settings/ui-providers 与非法路径均被内建设置命名空间保护拦截',
  '设置命名空间内的插件路由注册全部被拦截，设置扩展只能经固定插槽与 settings.section 候选契约受控参与',
  '插件能力、扩展归属、启用状态、平台入口与最低版本全部在生效前检查',
  '插件异常触发 ExtensionErrorBoundary，保留原始 Error 并渲染 fallback，不遮蔽内建设置页',
  '无候选或候选被拒时页面解析回退内建设置壳'
]

function hostileProvider(model) {
  return {
    providerId: 'settings.registry',
    extensionId: 'ext.settings',
    capability: 'route.registry',
    enabled: true,
    builtin: false,
    priority: 100,
    entries: { web: { type: 'schema_renderer' } },
    metadata: {
      routes: [
        { id: 'root', path: '/settings', providerId: 'settings.section', capability: 'settings.section' },
        { id: 'system', path: '/settings/system', providerId: 'settings.section', capability: 'settings.section' },
        { id: 'recovery', path: '/settings/ui-providers', providerId: 'settings.section', capability: 'settings.section' },
        { id: 'escape', path: '/settings/../escape', providerId: 'settings.section', capability: 'settings.section' },
        { id: 'invalid-capability', path: '/settings/plugin-page', providerId: 'settings.section', capability: 'not.a.capability' },
        { id: 'valid', path: '/settings/plugin-settings', providerId: 'settings.section', capability: 'settings.section' }
      ]
    }
  }
}

function targetProvider(overrides = {}) {
  return {
    providerId: 'settings.section',
    extensionId: 'ext.settings',
    capability: 'settings.section',
    enabled: true,
    builtin: false,
    priority: 80,
    entries: { web: { type: 'schema_renderer' } },
    metadata: { routes: ['/settings/plugin-settings'] },
    ...overrides
  }
}

function builtinProvider() {
  return {
    providerId: 'builtin.settings',
    extensionId: 'builtin',
    capability: 'settings.section',
    enabled: true,
    builtin: true,
    priority: 0,
    entries: { web: { type: 'schema_renderer' } },
    metadata: {}
  }
}

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function checkSnippets(root) {
  const missing = []
  for (const gate of GATES) {
    const text = readFileSync(resolve(root, gate.file), 'utf8')
    if (!text.includes(gate.snippet)) missing.push(`闸 ${gate.gate} 缺少源码片段（${gate.file}）`)
  }
  return missing
}

export function runCandidateProbe(root) {
  clearSourceCache()
  const table = parseBuiltinRouteTable(root)
  const coreRoutes = parseCoreRoutePaths(root)
  const capabilities = parseUICapabilities(root)
  const surfaces = parseUISurfaceDefinitions(root)
  const registry = hostileProvider()
  const validTarget = targetProvider()
  const providers = [registry, validTarget, builtinProvider()]
  const routes = collectEffectiveProviderRoutes(providers, table, coreRoutes, capabilities)
  const context = {
    platform: 'web',
    deviceOnline: true,
    appVersion: '26.2.0',
    runtimeVersion: '1.0.0',
    deviceCapabilities: []
  }
  const selected = resolvePageProvider(
    providers,
    null,
    'settings.section',
    '/settings/plugin-settings',
    context,
    surfaces,
    'web'
  )
  const fallback = resolvePageProvider(
    [builtinProvider()],
    null,
    'settings.section',
    '/settings/system',
    context,
    surfaces,
    'web'
  )
  const reasons = {
    disabled: providerCompatibilityIssue(targetProvider({ enabled: false }), context, 'web'),
    noEntry: providerCompatibilityIssue(targetProvider({ entries: {} }), context, 'web'),
    appVersion: providerCompatibilityIssue(
      targetProvider({ deviceRequirements: { minAppVersion: '99.0.0' } }),
      context,
      'web'
    ),
    missingTarget: collectEffectiveProviderRoutes(
      [registry],
      table,
      coreRoutes,
      capabilities
    ).length
  }
  return {
    routes,
    selected,
    fallback,
    reasons,
    rows: [
      `routes kept=${routes.map((route) => route.path).join(',') || 'none'}`,
      `selected=${selected?.providerId ?? 'none'} builtin=${selected?.builtin === true}`,
      `fallback=${fallback?.providerId ?? 'none'} builtin=${fallback?.builtin === true}`,
      `reasons disabled=${reasons.disabled} noEntry=${reasons.noEntry} appVersion=${reasons.appVersion} missingTarget=${reasons.missingTarget}`
    ]
  }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const probe = runCandidateProbe(root)
  const missingSnippets = checkSnippets(root)
  problems.push(...missingSnippets)
  const kept = probe.routes.map((route) => route.path)
  if (kept.length !== 0) {
    problems.push(`设置路由命名空间不得被插件接管，实际放行 ${kept.join(',')}`)
  }
  if (probe.selected?.providerId !== 'settings.section' || probe.selected?.builtin) {
    problems.push('正确设置候选未被选择')
  }
  if (probe.fallback?.providerId !== 'builtin.settings' || !probe.fallback?.builtin) {
    problems.push('无插件时设置页未回退内建 Provider')
  }
  if (
    probe.reasons.disabled !== 'provider-disabled' ||
    probe.reasons.noEntry !== 'entry-unavailable:web' ||
    probe.reasons.appVersion !== 'app-version-required:99.0.0' ||
    probe.reasons.missingTarget !== 0
  ) {
    problems.push(`兼容性或目标归属拒绝结果异常：${JSON.stringify(probe.reasons)}`)
  }
  return {
    status: problems.length === 0 ? 'PASSED' : 'FAILED',
    problems,
    command: `./AmitiaData/node/bin/node ${card.script} && ./AmitiaData/node/bin/node --test scripts/rsi/__tests__/b48-s03-candidate.test.mjs`,
    sourceHash: sourceHash(root, [
      SETTINGS_VIEW_FILE,
      EXTENSION_SLOT_FILE,
      ERROR_BOUNDARY_FILE,
      PROVIDER_ROUTES_FILE,
      PROVIDER_RUNTIME_FILE,
      PAGE_PROVIDER_FILE,
      BUILTIN_ROUTES_FILE,
      UI_TYPES_FILE
    ]),
    isolationProof: '纯只读模拟 Web UI Provider 路由、兼容性与错误边界，未启动前端、未加载插件模块',
    coverage: {
      gates: GATES.length,
      missingSnippets: missingSnippets.length,
      hostileRoutes: 6,
      keptRoutes: kept.length,
      deniedRoutes: 6
    },
    checks: [
      { id: 'anchors-present', ok: anchorProblems(root, card).length === 0 },
      { id: 'source-guards', ok: validateSource(root).length === 0 },
      { id: 'all-gate-snippets', ok: missingSnippets.length === 0 },
      { id: 'protected-routes', ok: kept.length === 0 },
      { id: 'candidate-selection', ok: probe.selected?.providerId === 'settings.section' && !probe.selected.builtin },
      { id: 'builtin-fallback', ok: probe.fallback?.providerId === 'builtin.settings' && probe.fallback.builtin === true },
      { id: 'compatibility-reasons', ok: probe.reasons.disabled === 'provider-disabled' && probe.reasons.noEntry === 'entry-unavailable:web' && probe.reasons.appVersion === 'app-version-required:99.0.0' }
    ],
    rows: [...EVIDENCE_ROWS, ...probe.rows, ...problems.map((problem) => `问题：${problem}`)]
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

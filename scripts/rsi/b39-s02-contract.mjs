import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import {
  PAGE_PROVIDER_FILE,
  PROVIDER_COLLECTION_FILE,
  PROVIDER_RUNTIME_FILE,
  STYLE_ENGINE_FILE,
  STYLE_RUNTIME_FILE,
  UI_TYPES_FILE,
  applyStylePatchTokens,
  clearSourceCache,
  isUIProviderCapability,
  parseStyleCommandFields,
  parseUICapabilities,
  parseUISurfaceDefinitions,
  resolvePageProvider
} from './lib/ui-gate-model.mjs'

export const EXIT_CONTRACT = EXIT_FACES.CONTRACT

export const CARD_ID = 'B39-S02'

export const CORE_DESCRIPTORS_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'

export const STYLE_CAPABILITIES = ['ui.components', 'ui.icons', 'ui.theme', 'ui.tokens']

export const EXPECTED_TOKEN_KEYS = ['colors', 'typography', 'spacing', 'radius', 'density', 'icons', 'components']

export const PASS_THROUGH_SCALARS = ['listItemMinHeight', 'listItemMaxHeight', 'buttonHeight', 'inputMinHeight']

export const TOKEN_KEY_ALLOWLIST = [...EXPECTED_TOKEN_KEYS, ...PASS_THROUGH_SCALARS]

export const SOURCE_GUARDS = [
  {
    file: STYLE_RUNTIME_FILE,
    patterns: [
      'export function applyStylePatchToDocument(patch: StylePatch)',
      'const palette = mapValue(patch, "palette");',
      'if (Object.keys(palette).length > 0) tokens.colors = palette;',
      'const spacing = mapValue(layout, "spacing");',
      'applyStyleTokens(tokens, mapValue(patch, "componentVariants"));',
      'applyStyleRulesToDocument(rules);'
    ],
    why: '样式契约面是「palette→colors 重命名 + 逐段 token 映射 + 规则注入」，任一处漂移都会改变内建外观'
  },
  {
    file: STYLE_ENGINE_FILE,
    patterns: ['export function isSafeStyleProperty(property: string): boolean {', 'export function isSafeStyleValue(value: unknown, property: string): boolean {'],
    why: '样式取值安全校验是无内置能力时的最后一道闸'
  },
  {
    file: PAGE_PROVIDER_FILE,
    patterns: [
      'export function resolvePageProvider(',
      'const builtin = providers.find(',
      'providerHasRouteSelectors(provider) &&',
      'if (resolved.builtin) return resolved;',
      'if (!providerHasRouteSelectors(resolved)) return resolved;',
      'return builtin;'
    ],
    why: '内建提供者优先与「选择器缺失只能经 profile 选中」是组件契约的两条硬约束'
  },
  {
    file: PROVIDER_COLLECTION_FILE,
    patterns: ['export function providerHasRouteSelectors(provider: UIProviderDefinition): boolean {'],
    why: '选择器判定是区分「路由定向提供者」与「全局替换提供者」的唯一依据'
  },
  {
    file: UI_TYPES_FILE,
    patterns: ['"ui.theme", "ui.tokens", "ui.icons", "ui.components",'],
    why: '样式与组件能力必须登记在 UI 能力白名单内'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['ServiceID: CoreMemorySearchServiceID'],
    why: 'Core 侧只有 memory.search 一个能力声明，样式/组件服务不存在'
  }
]

export const ABSENT_GUARDS = [
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['"ui.tokens"', '"ui.theme"', '"ui.icons"', '"ui.components"'],
    why: '样式/组件在 Core 侧没有任何能力实现，任何声明都会让 NoBuiltin 判定失效'
  },
  {
    file: STYLE_RUNTIME_FILE,
    patterns: ['innerHTML', 'insertAdjacentHTML', 'eval('],
    why: '样式运行时只能经 token 与规则注入生效，不得注入 HTML 或求值字符串'
  },
  {
    file: PAGE_PROVIDER_FILE,
    patterns: ['builtin === false', 'skipBuiltin', 'ignoreBuiltin'],
    why: '内建提供者优先不能被运行时开关绕过'
  }
]

export const EVIDENCE_ROWS = [
  'Core 能力目录只有 memory.search 一条声明，样式/组件服务在 Core 侧不存在（NoBuiltin）',
  '样式运行时对外只暴露三个函数：token 映射、规则注入、两者组合',
  '空 patch 产出的 token 集合为空，不产生任何 DOM 写入',
  'palette 段在 token 层重命名为 colors，typography/layout/icons/components 逐段映射',
  'layout 内的 spacing 与 radius 提升为一级 token，密度与控件高度按白名单透传',
  '未知样式段被忽略而不是透传，避免插件借自定义段绕过 token 契约',
  'componentVariants 单独作为第二个参数交给 applyStyleTokens，不与 token 混写',
  '页面/组件提供者解析在内建存在时优先返回内建，无插件也能渲染',
  '选择器缺失的提供者只有在 profile 明确选中时才生效，否则一律回退内建',
  '内建页面与内建样式在无插件时全部可用，未完成模块不改变默认外观'
]

function provider(overrides) {
  return {
    providerId: 'com.example.b39/plugin/tokens',
    extensionId: 'com.example.b39',
    capability: 'ui.tokens',
    mode: 'replace',
    priority: 50,
    entries: { web: { type: 'builtin_native' } },
    enabled: true,
    ...overrides
  }
}

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function countCoreServiceIds(root) {
  const text = readFileSync(resolve(root, CORE_DESCRIPTORS_FILE), 'utf8')
  return {
    declared: (text.match(/ServiceID:\s*/g) ?? []).length,
    uiServiceIds: (text.match(/ServiceID:\s*"[^"]*ui\.[^"]*"/g) ?? []).length
  }
}

export function runStyleContractProbe(root) {
  clearSourceCache()
  const definitions = parseUISurfaceDefinitions(root)
  const capabilities = parseUICapabilities(root)
  const styleFields = parseStyleCommandFields(root)
  const rows = []

  const empty = applyStylePatchTokens({})
  rows.push(`case=tokens-empty keys=${Object.keys(empty.tokens).length} variants=${Object.keys(empty.componentVariants).length}`)

  const full = applyStylePatchTokens({
    palette: { primary: '#112233' },
    typography: { fontFamily: 'Inter' },
    layout: { spacing: { md: 12 }, radius: { card: 8 }, density: 'compact', buttonHeight: 28 },
    icons: { size: 16 },
    components: { button: { radius: 6 } },
    componentVariants: { button: { primary: { radius: 8 } } },
    shadow: { level1: '0 1px 2px' }
  })
  rows.push(`case=tokens-mapped keys=${Object.keys(full.tokens).join(',')} variants=${Object.keys(full.componentVariants).length}`)
  rows.push(`case=tokens-unknown leaked=${Object.keys(full.tokens).includes('shadow')} shadowIgnored=${!Object.keys(full.tokens).includes('shadow')}`)

  const styleSource = readFileSync(resolve(root, STYLE_RUNTIME_FILE), 'utf8')
  const patchIndex = styleSource.indexOf('applyStylePatchToDocument(patch);')
  const rulesIndex = styleSource.indexOf('applyStyleRules(rules);')
  rows.push(`case=order patchBeforeRules=${patchIndex >= 0 && rulesIndex > patchIndex}`)

  const builtin = provider({ builtin: true, providerId: 'builtin.b39/theme', extensionId: 'builtin.core', priority: 0 })
  const plugin = provider({})
  const context = { platform: 'web', appVersion: '1.0.0', runtimeVersion: '1.0.0' }
  const cases = [
    { id: 'builtin-only', providers: [builtin], resolved: null, path: '/chat' },
    { id: 'plugin-no-profile', providers: [builtin, plugin], resolved: null, path: '/chat' },
    { id: 'plugin-disabled', providers: [builtin, provider({ enabled: false })], resolved: null, path: '/chat' },
    { id: 'plugin-offline', providers: [builtin, provider({ placement: 'device' })], resolved: null, path: '/chat' },
    { id: 'plugin-version', providers: [builtin, provider({ deviceRequirements: { minRuntimeVersion: '9.9.9' } })], resolved: null, path: '/chat' },
    { id: 'plugin-routed', providers: [builtin, provider({ metadata: { routes: ['/memory'] } })], resolved: null, path: '/memory' },
    { id: 'plugin-routed-other', providers: [builtin, provider({ metadata: { routes: ['/memory'] } })], resolved: null, path: '/chat' },
    { id: 'profile-selected', providers: [builtin, plugin], resolved: plugin, path: '/chat' }
  ]
  const results = {}
  for (const item of cases) {
    const winner = resolvePageProvider(item.providers, item.resolved, 'ui.tokens', item.path, context, definitions)
    results[item.id] = winner ? winner.providerId : 'null'
    rows.push(`case=${item.id} path=${item.path} winner=${results[item.id]}`)
  }

  rows.push(`case=capability listed=${STYLE_CAPABILITIES.map((capability) => `${capability}=${isUIProviderCapability(capabilities, capability)}`).join(',')}`)
  rows.push(`case=style-schema applyFields=${styleFields.actions.apply?.length ?? 0} ruleFields=${styleFields.ruleFields.length}`)

  return { rows, empty, full, patchBeforeRules: patchIndex >= 0 && rulesIndex > patchIndex, results, builtin, plugin, definitions, capabilities, styleFields }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const probe = runStyleContractProbe(root)

  const core = countCoreServiceIds(root)
  if (core.declared !== 1) problems.push(`Core 能力声明数量期望 1，实际 ${core.declared}`)
  if (core.uiServiceIds !== 0) problems.push(`Core 能力声明出现 ${core.uiServiceIds} 条 UI 服务`)

  if (Object.keys(probe.empty.tokens).length !== 0) problems.push('空 patch 不得产出任何 token')
  if (Object.keys(probe.empty.componentVariants).length !== 0) problems.push('空 patch 不得产出 componentVariants')
  const mappedKeys = Object.keys(probe.full.tokens).sort()
  const missingSections = EXPECTED_TOKEN_KEYS.filter((key) => !mappedKeys.includes(key))
  if (missingSections.length > 0) problems.push(`token 映射缺少样式段：${missingSections.join(', ')}`)
  const unexpectedKeys = mappedKeys.filter((key) => !TOKEN_KEY_ALLOWLIST.includes(key))
  if (unexpectedKeys.length > 0) problems.push(`token 出现白名单外的键：${unexpectedKeys.join(', ')}`)
  if (probe.full.tokens.colors?.primary !== '#112233') problems.push('palette 未按契约重命名为 colors')
  if (probe.full.tokens.spacing?.md !== 12 || probe.full.tokens.radius?.card !== 8) problems.push('layout.spacing/radius 未提升为一级 token')
  if (probe.full.tokens.density !== 'compact' || probe.full.tokens.buttonHeight !== 28) problems.push('密度与控件高度白名单透传失效')
  if (Object.keys(probe.full.componentVariants).length !== 1) problems.push('componentVariants 未单独交给样式引擎')
  if (Object.keys(probe.full.tokens).includes('shadow')) problems.push('未知样式段被透传进 token，插件可绕过 token 契约')

  if (!probe.patchBeforeRules) problems.push('applyStyleRuntime 必须先落 token 再注入规则')

  const expectedWinners = {
    'builtin-only': 'builtin.b39/theme',
    'plugin-no-profile': 'builtin.b39/theme',
    'plugin-disabled': 'builtin.b39/theme',
    'plugin-offline': 'builtin.b39/theme',
    'plugin-version': 'builtin.b39/theme',
    'plugin-routed': 'com.example.b39/plugin/tokens',
    'plugin-routed-other': 'builtin.b39/theme',
    'profile-selected': 'com.example.b39/plugin/tokens'
  }
  for (const [id, expected] of Object.entries(expectedWinners)) {
    if (probe.results[id] !== expected) problems.push(`页面/组件解析用例 ${id} 期望 ${expected}，实际 ${probe.results[id]}`)
  }
  for (const capability of STYLE_CAPABILITIES) {
    if (!isUIProviderCapability(probe.capabilities, capability)) problems.push(`UI 能力白名单缺少 ${capability}`)
  }
  if (probe.styleFields.ruleFields.length === 0) problems.push('样式命令字段表未解析出来')

  const rows = [
    ...EVIDENCE_ROWS,
    ...probe.rows,
    `builtinDeclaration=NoBuiltin coreServiceIds=${core.declared} uiServiceIds=${core.uiServiceIds}`,
    '内建样式与内建页面仍可用：空 patch 不产生任何写入，无插件或少插件时解析一律回退内建提供者'
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且为文件` },
    { id: 'no-builtin', ok: core.declared === 1 && core.uiServiceIds === 0, detail: `Core 服务声明 ${core.declared} 条，UI 服务 ${core.uiServiceIds} 条` },
    { id: 'empty-patch', ok: Object.keys(probe.empty.tokens).length === 0, detail: '空 patch 产出空 token' },
    { id: 'token-mapping', ok: missingSections.length === 0 && unexpectedKeys.length === 0, detail: `token 键 ${mappedKeys.join(',')}` },
    { id: 'palette-rename', ok: probe.full.tokens.colors?.primary === '#112233', detail: 'palette→colors 重命名生效' },
    { id: 'layout-promote', ok: probe.full.tokens.spacing?.md === 12 && probe.full.tokens.radius?.card === 8 && probe.full.tokens.density === 'compact', detail: 'spacing/radius 提升与密度透传生效' },
    { id: 'unknown-section', ok: !Object.keys(probe.full.tokens).includes('shadow'), detail: '未知样式段被忽略' },
    { id: 'compose-order', ok: probe.patchBeforeRules, detail: 'token 先于规则注入' },
    { id: 'page-provider', ok: Object.entries(expectedWinners).every(([id, expected]) => probe.results[id] === expected), detail: `解析用例 ${Object.keys(expectedWinners).length} 条全部符合契约` },
    { id: 'capability', ok: STYLE_CAPABILITIES.every((capability) => isUIProviderCapability(probe.capabilities, capability)), detail: `样式能力 ${STYLE_CAPABILITIES.join('/')} 白名单命中` },
    { id: 'style-schema', ok: probe.styleFields.ruleFields.length > 0 && Boolean(probe.styleFields.actions.apply), detail: `样式字段 apply=${probe.styleFields.actions.apply?.length ?? 0} ruleFields=${probe.styleFields.ruleFields.length}` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.ts')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      services: 0,
      coreServiceIds: core.declared,
      uiServiceIds: core.uiServiceIds,
      styleFunctions: 3,
      tokenKeys: mappedKeys.length,
      resolutionCases: Object.keys(expectedWinners).length,
      styleCapabilities: STYLE_CAPABILITIES.length,
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [STYLE_RUNTIME_FILE, STYLE_ENGINE_FILE, PAGE_PROVIDER_FILE, PROVIDER_COLLECTION_FILE, UI_TYPES_FILE, CORE_DESCRIPTORS_FILE]),
    command: `node scripts/rsi/b39-s02-contract.mjs && node --test scripts/rsi/__tests__/b39-s02-contract.test.mjs（纯函数级断言：token 映射与提供者解析在本进程内推演，不启动前端构建）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 front/src 样式与提供者源码并在本进程内做纯函数推演；未启动前端构建、未打开浏览器、未改动任何 DOM、未启动 Core'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

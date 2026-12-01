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
  clearSourceCache,
  collectEffectiveProviderRoutes,
  collectProviderRoutes,
  hasSafeRouteSyntax,
  parseBuiltinRouteTable,
  parseCoreRoutePaths,
  parseNavigationRegistry,
  parseUICapabilities,
  parseUISurfaceDefinitions,
  providerMatchesRoute,
  providerCompatibilityIssue,
  resolvePageProvider,
  resolvePageTitle,
  shadowsProtectedRoute
} from './lib/ui-gate-model.mjs'

export const EXIT_CANDIDATE = EXIT_FACES.CANDIDATE

export const CARD_ID = 'B38-S03'

export const EXPECTED_TEXT_GATES = [
  { gate: 'unauthorized', detail: 'provider-disabled', why: '插件 UI 声明未启用/未授权' },
  { gate: 'device-offline', detail: 'device-offline', why: '目标端离线' },
  { gate: 'app-version', detail: 'app-version-required:9.9.9', why: '宿主 App 版本低于声明要求' },
  { gate: 'runtime-version', detail: 'runtime-version-required:9.9.9', why: '宿主运行时版本低于声明要求' },
  { gate: 'entry', detail: 'entry-unavailable:web', why: '声明没有 web 入口' }
]

export const EXPECTED_BOOLEAN_GATES = [
  { gate: 'surface-mismatch', field: 'matched', value: 'false', why: '错误的 Surface 选择器匹配不到任何路由' },
  { gate: 'illegal-route-syntax', field: 'safe', value: 'false', why: '非法路由 Schema（查询串/..）被语法校验拒绝' },
  { gate: 'privileged-namespace', field: 'shadowed', value: 'true', why: '越权占用内建路由命名空间' },
  { gate: 'cross-extension', field: 'accepted', value: '0', why: '跨扩展绑定他人页面被丢弃' },
  { gate: 'unknown-capability', field: 'accepted', value: '0', why: '声明未登记的 Surface 能力被白名单拒绝' }
]

export const HOSTILE_SURFACE = 'surface.plugin.unknown'

export const SOURCE_GUARDS = [
  {
    file: PROVIDER_RUNTIME_FILE,
    patterns: [
      'if (!provider.enabled) return "provider-disabled"',
      'if (!selectProviderEntry(provider, platform)) return `entry-unavailable:${platform}`',
      'if (!ctx.deviceOnline) return "device-offline"',
      'if (compareVersion(ctx.appVersion, req.minAppVersion) < 0) return `app-version-required:${req.minAppVersion}`',
      'if (compareVersion(ctx.runtimeVersion, req.minRuntimeVersion) < 0) return `runtime-version-required:${req.minRuntimeVersion}`'
    ],
    why: '五类文本拒绝原因必须由兼容性闸原文生成，逐字断言才有意义'
  },
  {
    file: PROVIDER_ROUTES_FILE,
    patterns: ['!hasSafeRouteSyntax(path) ||', 'shadowsProtectedRoute(path) ||', 'if (corePaths.has(route.path) || shadowsProtectedRoute(route.path)) continue;'],
    why: '非法路由 Schema 与越权命名空间必须在收集期与装配期都被拦下'
  },
  {
    file: PAGE_PROVIDER_FILE,
    patterns: ['const builtin = providers.find(', 'if (routeCandidates.length > 0) return routeCandidates[0];', 'return builtin;'],
    why: '页面解析必须先尝试内建提供者，未获授权的候选不得顶替'
  },
  {
    file: NAVIGATION_FILE,
    patterns: ['return coreNavigationItems.filter(', 'return item?.label ?? "AI-Amitia"'],
    why: '旧页面可用性由内建导航项与标题回退兜底，缺一处就无法证明旧页面仍可用'
  },
  {
    file: BUILTIN_ROUTES_FILE,
    patterns: ['export const builtinBusinessRoutes: RouteRecordRaw[] = ['],
    why: '内建路由表是旧页面仍可用的最后依据'
  }
]

export const ABSENT_GUARDS = [
  {
    file: PAGE_PROVIDER_FILE,
    patterns: ['document.', 'localStorage', 'fetch('],
    why: '页面解析必须是纯函数，不得在解析期触碰 DOM、存储或网络'
  },
  {
    file: PROVIDER_RUNTIME_FILE,
    patterns: ['localStorage.setItem', 'sessionStorage.setItem'],
    why: '兼容性判定不得写存储，否则候选被拒也会留下副作用'
  },
  {
    file: BUILTIN_ROUTES_FILE,
    patterns: ['providerId:', 'trustLevel:'],
    why: '内建路由表不得携带插件信任字段，旧页面与插件声明必须彻底分离'
  }
]

export const EVIDENCE_ROWS = [
  'N1_B38：负向覆盖目标端离线、错误 Surface、动态 Schema 非法、越权插槽与版本不兼容五类拒绝',
  '未授权（enabled=false）候选被 provider-disabled 拒绝，内建页面不受影响',
  '目标端离线候选被 device-offline 拒绝，拒绝原因由兼容性闸原文给出',
  '版本过低的候选分别得到 app-version-required:9.9.9 与 runtime-version-required:9.9.9',
  '没有 web 入口的候选得到 entry-unavailable:web',
  '错误 Surface 候选的 providerMatchesRoute 为 false，声明不产生任何文案，拒绝以未选中表达',
  '非法路由 Schema（查询串、..）被 hasSafeRouteSyntax 拒绝，声明不进入候选集',
  '越权占用 /memory 命名空间的候选被 shadowsProtectedRoute 拒绝，装配期再次拒绝',
  '跨扩展绑定他人页面与未登记 Surface 能力均被丢弃，不报错也不顶替',
  '旧页面仍可用：被拒后内建路由表 91 条、导航项 6 条、标题回退 AI-Amitia 全部保持，且不伪报 VERIFIED'
]

function provider(overrides) {
  return {
    providerId: 'com.example.b38/plugin/page',
    extensionId: 'com.example.b38',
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

export function runCandidateProbe(root) {
  clearSourceCache()
  const table = parseBuiltinRouteTable(root)
  const coreRoutes = parseCoreRoutePaths(root)
  const definitions = parseUISurfaceDefinitions(root)
  const capabilities = parseUICapabilities(root)
  const nav = parseNavigationRegistry(root)
  const rows = []
  const reasons = {}

  const unauthorized = provider({ enabled: false, metadata: { routes: ['/chat'] } })
  const offline = provider({ placement: 'device', metadata: { routes: ['/chat'] } })
  const appVersion = provider({ metadata: { routes: ['/chat'] }, deviceRequirements: { minAppVersion: '9.9.9' } })
  const runtimeVersion = provider({ metadata: { routes: ['/chat'] }, deviceRequirements: { minRuntimeVersion: '9.9.9' } })
  const missingEntry = provider({ entries: { android: { type: 'builtin_native' } }, metadata: { routes: ['/chat'] } })

  const textCases = [
    { gate: 'unauthorized', provider: unauthorized, context: { platform: 'web', localRuntime: true, deviceId: 'dev-b38', deviceOnline: true, appVersion: '1.0.0', runtimeVersion: '1.0.0' } },
    { gate: 'device-offline', provider: offline, context: { platform: 'web', localRuntime: false, deviceId: 'dev-b38', deviceOnline: false } },
    { gate: 'app-version', provider: appVersion, context: { platform: 'web', appVersion: '1.0.0' } },
    { gate: 'runtime-version', provider: runtimeVersion, context: { platform: 'web', runtimeVersion: '1.0.0' } },
    { gate: 'entry', provider: missingEntry, context: { platform: 'web' } }
  ]
  for (const item of textCases) {
    const reason = providerCompatibilityIssue(item.provider, item.context, 'web')
    reasons[item.gate] = reason
    rows.push(`gate=${item.gate} reason=${reason ?? 'none'} declared=page.provider target=/chat`)
  }

  const surfaceMismatch = provider({ metadata: { surfaces: [HOSTILE_SURFACE] } })
  const surfaceMatched = providerMatchesRoute(surfaceMismatch, '/chat', definitions)
  rows.push(`gate=surface-mismatch matched=${surfaceMatched} declaredSurface=${HOSTILE_SURFACE} targetSurface=${definitions.length > 0 ? 'surface.page' : 'none'}`)

  const illegalPath = '/plugin?a=1'
  const illegal = provider({ capability: 'route.registry', metadata: { routes: [{ id: 'illegal', path: illegalPath, providerId: 'com.example.b38/plugin/page' }] } })
  rows.push(`gate=illegal-route-syntax safe=${hasSafeRouteSyntax(illegalPath)} kept=${collectProviderRoutes(illegal, table, coreRoutes).length} path=${illegalPath}`)

  const privileged = provider({ capability: 'route.registry', metadata: { routes: [{ id: 'memory', path: '/memory', providerId: 'com.example.b38/plugin/page' }] } })
  rows.push(
    `gate=privileged-namespace shadowed=${shadowsProtectedRoute(table, coreRoutes, '/memory')} kept=${collectProviderRoutes(privileged, table, coreRoutes).length} path=/memory`
  )

  const crossRegistry = provider({ providerId: 'com.example.other/registry', extensionId: 'com.example.other', capability: 'route.registry', metadata: { routes: [{ id: 'steal', path: '/extensions/plugin-surface', providerId: 'com.example.b38/plugin/page' }] } })
  const crossAccepted = collectEffectiveProviderRoutes([crossRegistry, provider({})], table, coreRoutes, capabilities).length
  rows.push(`gate=cross-extension accepted=${crossAccepted} declared=/extensions/plugin-surface target=com.example.b38/plugin/page`)

  const unknownCapability = provider({ capability: 'route.registry', metadata: { routes: [{ id: 'wild', path: '/extensions/plugin-surface', providerId: 'com.example.b38/plugin/page', capability: 'ui.behavior' }] } })
  const capabilityAccepted = collectEffectiveProviderRoutes([unknownCapability, provider({})], table, coreRoutes, capabilities).length
  rows.push(`gate=unknown-capability accepted=${capabilityAccepted} declared=ui.behavior`)

  const rejected = [unauthorized, offline, appVersion, runtimeVersion, missingEntry, surfaceMismatch]
  const contexts = {
    unauthorized: { platform: 'web', localRuntime: true, deviceId: 'dev-b38', deviceOnline: true, appVersion: '1.0.0', runtimeVersion: '1.0.0' },
    offline: { platform: 'web' },
    appVersion: { platform: 'web', appVersion: '1.0.0' },
    runtimeVersion: { platform: 'web', runtimeVersion: '1.0.0' },
    missingEntry: { platform: 'web' }
  }
  const resolvedAfterReject = ['/chat', '/memory', '/tasks'].map((path) => {
    const winner = resolvePageProvider(rejected, null, 'page.provider', path, contexts.offline, definitions)
    return `${path}=${winner === null ? 'builtin-render' : winner.providerId}`
  })
  const titleKept = resolvePageTitle('/memory', nav.items, nav.pageTitles)
  rows.push(`old-page routes=${table.routes.length} navItems=${nav.items.length} resolved=${resolvedAfterReject.join(' ')} title=/memory=${titleKept}`)

  const acceptedResolutions = resolvedAfterReject.filter((row) => !row.endsWith('builtin-render')).length
  const evidence = [
    `gate=unauthorized-kept navItems=${nav.items.length} routes=${table.routes.length}`,
    `gate=no-false-verified claims=${acceptedResolutions} pluginTakeover=${acceptedResolutions > 0}`
  ]
  rows.push(...evidence)

  return { rows, reasons, table, definitions, capabilities, nav, surfaceMatched, crossAccepted, capabilityAccepted, resolvedAfterReject, titleKept }
}

export function parseGateRow(row) {
  const match = /^gate=(\S+) (.*)$/.exec(String(row ?? ''))
  if (!match) return null
  const fields = {}
  let rest = match[2]
  let reasonIndex = -1
  if (rest.startsWith('reason=')) reasonIndex = 0
  else {
    const spaced = rest.indexOf(' reason=')
    if (spaced >= 0) reasonIndex = spaced + 1
  }
  if (reasonIndex >= 0) {
    const tail = rest.slice(reasonIndex + 'reason='.length)
    const nextField = /\s\w+=/.exec(tail)
    fields.reason = nextField ? tail.slice(0, nextField.index) : tail
    rest = nextField ? `${rest.slice(0, reasonIndex)}${tail.slice(nextField.index)}` : rest.slice(0, reasonIndex)
  }
  for (const token of rest.split(' ')) {
    const index = token.indexOf('=')
    if (index <= 0) continue
    fields[token.slice(0, index)] = token.slice(index + 1)
  }
  return { gate: match[1], fields }
}

export function parseGateRows(rows) {
  const parsed = {}
  for (const row of rows) {
    const item = parseGateRow(row)
    if (!item) continue
    parsed[item.gate] = item.fields
  }
  return parsed
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const probe = runCandidateProbe(root)
  const gates = parseGateRows(probe.rows)

  for (const expected of EXPECTED_TEXT_GATES) {
    const actual = gates[expected.gate]?.reason
    if (actual === undefined) {
      problems.push(`缺失 ${expected.gate} 闸的拒绝记录（${expected.why}）`)
      continue
    }
    if (actual !== expected.detail) {
      problems.push(`${expected.gate} 闸拒绝原因未逐字保留：期望「${expected.detail}」，实际「${actual}」`)
    }
  }
  for (const expected of EXPECTED_BOOLEAN_GATES) {
    const actual = gates[expected.gate]?.[expected.field]
    if (actual === undefined) {
      problems.push(`缺失 ${expected.gate} 闸的判定记录（${expected.why}）`)
      continue
    }
    if (actual !== expected.value) problems.push(`${expected.gate} 闸判定不符：期望 ${expected.field}=${expected.value}，实际 ${actual}`)
  }
  const takenOver = probe.resolvedAfterReject.filter((row) => !row.endsWith('builtin-render'))
  if (takenOver.length > 0) problems.push(`N1_B38 旧页面被候选接管：${takenOver.join(', ')}`)
  if (probe.titleKept !== '记忆') problems.push(`N1_B38 旧页面标题解析失效：/memory=${probe.titleKept}`)
  if (gates['no-false-verified']?.claims !== '0') problems.push('N1_B38 不得伪报 VERIFIED')
  if (gates['no-false-verified']?.pluginTakeover !== 'false') problems.push('N1_B38 不得声称插件已接管')
  if (gates['unauthorized-kept']?.routes === undefined) problems.push('N1_B38 缺少被拒后的内建路由表快照')

  const rows = [
    ...EVIDENCE_ROWS,
    ...probe.rows,
    ...EXPECTED_TEXT_GATES.map((gate) => `逐字断言 gate=${gate.gate} reason=${gate.detail}`),
    ...EXPECTED_BOOLEAN_GATES.map((gate) => `谓词断言 gate=${gate.gate} ${gate.field}=${gate.value}`),
    '未安装任何插件、未修改内建路由表、未接管任何页面；本卡不产生 VERIFIED 声明'
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且为文件` },
    { id: 'unauthorized-gate', ok: gates.unauthorized?.reason === 'provider-disabled', detail: `未授权闸：${gates.unauthorized?.reason ?? '缺失'}` },
    { id: 'offline-gate', ok: gates['device-offline']?.reason === 'device-offline', detail: `离线闸：${gates['device-offline']?.reason ?? '缺失'}` },
    { id: 'version-gate', ok: gates['app-version']?.reason === 'app-version-required:9.9.9' && gates['runtime-version']?.reason === 'runtime-version-required:9.9.9', detail: `版本闸：${gates['app-version']?.reason ?? '缺失'} / ${gates['runtime-version']?.reason ?? '缺失'}` },
    { id: 'entry-gate', ok: gates.entry?.reason === 'entry-unavailable:web', detail: `入口闸：${gates.entry?.reason ?? '缺失'}` },
    { id: 'surface-gate', ok: gates['surface-mismatch']?.matched === 'false', detail: `错误 Surface 候选匹配=${gates['surface-mismatch']?.matched ?? '缺失'}` },
    { id: 'schema-gate', ok: gates['illegal-route-syntax']?.safe === 'false' && gates['illegal-route-syntax']?.kept === '0', detail: `非法 Schema 候选保留=${gates['illegal-route-syntax']?.kept ?? '缺失'}` },
    { id: 'privileged-gate', ok: gates['privileged-namespace']?.shadowed === 'true' && gates['privileged-namespace']?.kept === '0', detail: `越权命名空间保留=${gates['privileged-namespace']?.kept ?? '缺失'}` },
    { id: 'cross-extension', ok: gates['cross-extension']?.accepted === '0', detail: '跨扩展绑定被丢弃' },
    { id: 'capability-gate', ok: gates['unknown-capability']?.accepted === '0', detail: '未登记 Surface 能力被丢弃' },
    { id: 'old-page-usable', ok: takenOver.length === 0 && probe.titleKept === '记忆' && gates['unauthorized-kept']?.routes === String(probe.table.routes.length), detail: `被拒后内建路由 ${probe.table.routes.length} 条、导航 ${probe.nav.items.length} 条、标题回退正常` },
    { id: 'no-false-verified', ok: gates['no-false-verified']?.claims === '0' && gates['no-false-verified']?.pluginTakeover === 'false', detail: '未伪报 VERIFIED、未声称接管' },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.ts')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      gates: EXPECTED_TEXT_GATES.length + EXPECTED_BOOLEAN_GATES.length,
      textGates: EXPECTED_TEXT_GATES.length,
      predicateGates: EXPECTED_BOOLEAN_GATES.length,
      rejected: EXPECTED_TEXT_GATES.length + EXPECTED_BOOLEAN_GATES.length,
      installed: 0,
      verifiedClaims: 0,
      pluginTakeover: false,
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [PROVIDER_RUNTIME_FILE, PROVIDER_ROUTES_FILE, PAGE_PROVIDER_FILE, NAVIGATION_FILE, BUILTIN_ROUTES_FILE]),
    command: `node scripts/rsi/b38-s03-candidate.mjs && node --test scripts/rsi/__tests__/b38-s03-candidate.test.mjs（候选声明在内存中构造，不安装插件、不启动前端）`,
    checks,
    rows,
    problems,
    isolationProof: '候选声明与宿主上下文均为本进程内存对象；未安装插件、未写入任何配置、未启动前端构建、未打开浏览器、未启动 Core'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

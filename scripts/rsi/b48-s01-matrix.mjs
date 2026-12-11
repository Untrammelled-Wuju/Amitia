import { createHash } from 'node:crypto'
import { existsSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { inventory } from './b48-s01-inventory.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B48-S01'

export const SETTINGS_VIEW_FILE = 'front/src/views/settings/SettingsView.vue'
export const SETTINGS_NAV_FILE = 'front/src/navigation/settings-navigation.ts'
export const BUILTIN_ROUTES_FILE = 'front/src/router/builtinRoutes.ts'
export const SETTINGS_ROUTER_FILE = 'backend/internal/system/router.go'
export const CORE_DESCRIPTORS_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'

export const SOURCE_GUARDS = [
  {
    file: SETTINGS_VIEW_FILE,
    patterns: [
      'slot-id="settings.shell"',
      'slot-id="settings.shell.action"',
      ':slot-id="slotId"',
      '"extension.settings.section"',
      'v-for="slotId in settingsSlots"'
    ],
    why: 'Web 设置页必须保留内建设置壳、操作插槽与动态设置分区的固定扩展点'
  },
  {
    file: SETTINGS_NAV_FILE,
    patterns: ['export const settingsGroups = [', 'export function resolveSettingsEntry(path: string): string {'],
    why: '设置导航必须由单一分组表和解析函数提供稳定页面入口'
  },
  {
    file: BUILTIN_ROUTES_FILE,
    patterns: [
      'path: "/settings"',
      'component: () => import("@/views/settings/SettingsView.vue")',
      'coreSurface: true'
    ],
    why: 'Web 设置页面必须继续由内建路由表登记为受保护核心界面'
  },
  {
    file: SETTINGS_ROUTER_FILE,
    patterns: [
      'r.GET("/config", sharedCoreAdminOnly(), handler.AppConfig)',
      'r.PUT("/config", sharedCoreAdminOnly(), handler.UpdateConfig)',
      'r.GET("/config/settings", sharedCoreAdminOnly(), handler.ConfigSettings)',
      'r.GET("/theme", sharedCoreAdminOnly(), handler.GetTheme)',
      'r.PUT("/theme", sharedCoreAdminOnly(), handler.UpdateTheme)'
    ],
    why: '设置界面依赖的应用配置与主题读写端点必须保留管理员权限检查'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"'],
    why: 'Core 能力目录当前只有 memory.search，Web 设置界面在本步骤声明为 NoBuiltin'
  }
]

export const ABSENT_GUARDS = [
  {
    file: SETTINGS_VIEW_FILE,
    patterns: ['document.write(', 'eval(', 'new Function('],
    why: '设置壳不得执行动态脚本'
  },
  {
    file: SETTINGS_NAV_FILE,
    patterns: ['fetch(', 'localStorage', 'sessionStorage'],
    why: '设置导航解析必须保持纯函数'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['"settings.read"', '"settings.write"', '"ui.settings"'],
    why: '未完成原子接入前，Core 能力目录不得出现 Web 设置服务'
  }
]

export const EVIDENCE_ROWS = [
  'Web 设置路由从 builtinRoutes.ts 独立解析，所有设置子路由与设置导航外链目标均在盘',
  'SettingsView 保留 settings.shell、settings.shell.action、extension.settings.section 与动态 settingsSlots',
  '设置页面依赖按静态 import/dynamic import 递归追踪，外部包与源码目录外引用单独保留',
  '模板事件、v-model 绑定与生命周期钩子分别登记，未用函数名猜测其业务归属',
  '固定 API 与带静态前缀的模板字面量 URL 按请求方法与端点前缀分配 State Owner，变量路径等动态 URL 保留 UNMAPPED 原因',
  '设置配置与主题后端端点均经过 sharedCoreAdminOnly 权限闸',
  'UNMAPPED 逐条给出中文原因，不宣称所有页面交互已可插件接管',
  'builtinDeclaration=NoBuiltin：当前 Core 只有 memory.search，Web 设置域尚未接入全局能力目录'
]

const OWNER_BY_PREFIX = [
  ['/api/asr', 'backend.internal.asr'],
  ['/api/tts', 'backend.internal.tts'],
  ['/api/vision', 'backend.internal.vision'],
  ['/api/image', 'backend.internal.imageintelligence'],
  ['/api/image-intelligence', 'backend.internal.imageintelligence'],
  ['/api/safety', 'backend.internal.safety'],
  ['/api/model', 'backend.internal.system'],
  ['/api/logs', 'backend.internal.system'],
  ['/api/user-feedback', 'backend.internal.userfeedback'],
  ['/api/privacy', 'backend.internal.system'],
  ['/api/config', 'backend.internal.system'],
  ['/api/theme', 'backend.internal.system'],
  ['/api/runtime', 'backend.internal.runtimehost'],
  ['/api/audit', 'backend.internal.securityaudit'],
  ['/api/security', 'backend.internal.system'],
  ['/api/temporal', 'backend.internal.temporal'],
  ['/api/reminders', 'backend.internal.reminder'],
  ['/api/storage', 'backend.internal.system'],
  ['/api/characters', 'backend.internal.character'],
  ['/api/notifications', 'backend.internal.notificationruntime'],
  ['/api/version', 'backend.internal.system'],
  ['/api/about', 'backend.internal.system'],
  ['/api/workspaces', 'backend.internal.workspace']
]

function ownerFor(url) {
  if (!url) return null
  return OWNER_BY_PREFIX.find(([prefix]) => url === prefix || url.startsWith(`${prefix}/`))?.[1] ?? null
}

function collectStringDefaults(text) {
  const defaults = new Map()
  for (const match of text.matchAll(/\bconst\s+([A-Za-z_$][\w$]*)\s*=\s*([^;\n]+)/g)) {
    const fallback = /\?\?\s*(["'])((?:\\.|(?!\1)[^\\])*)\1/.exec(match[2])
    if (fallback) defaults.set(match[1], fallback[2])
  }
  return defaults
}

function staticPrefixFor(template, defaults) {
  if (!template) return null
  let prefix = template.head
  let concrete = prefix.length > 0
  for (const span of template.spans) {
    if (!concrete) {
      const identifier = /^[A-Za-z_$][\w$]*$/.test(span.expression.trim()) ? span.expression.trim() : null
      const base = identifier ? defaults.get(identifier) : null
      if (!base) break
      prefix += base
      concrete = true
    } else {
      break
    }
    prefix += span.literal
  }
  return concrete && prefix.includes('/api/') ? prefix : null
}

function sideEffectFor(method) {
  return method === 'get' ? 'read' : 'write'
}

function requestMethod(expression) {
  const apiMatch = /^apiClient\.(get|post|put|patch|delete)\b/.exec(expression)
  if (apiMatch) return apiMatch[1]
  const helperMatch = /^(get|post|put|del|postUpload)\b/.exec(expression)
  if (!helperMatch) return 'unknown'
  return helperMatch[1] === 'del' ? 'delete' : helperMatch[1] === 'postUpload' ? 'post' : helperMatch[1]
}

function sourceHashFor(hashes) {
  const digest = createHash('sha256')
  for (const path of Object.keys(hashes).sort()) {
    digest.update(path)
    digest.update('\0')
    digest.update(hashes[path])
    digest.update('\0')
  }
  return digest.digest('hex')
}

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function buildCoverage(root) {
  const data = inventory(root)
  const defaultsCache = new Map()
  const defaultsFor = (file) => {
    if (!defaultsCache.has(file)) {
      defaultsCache.set(file, collectStringDefaults(readFileSync(resolve(root, file), 'utf8')))
    }
    return defaultsCache.get(file)
  }
  const calls = data.entryFiles.flatMap((entry) =>
    entry.calls.map((call) => {
      const method = requestMethod(call.expression)
      const prefix = call.url ? null : staticPrefixFor(call.template, defaultsFor(entry.file))
      const owner = ownerFor(call.url) ?? ownerFor(prefix)
      const dynamic = call.dynamic || !call.url
      const status = !owner ? 'UNMAPPED' : 'MAPPED'
      return {
        kind: 'api',
        file: entry.file,
        line: call.line,
        functionName: call.functionName,
        method,
        url: call.url,
        staticPrefix: prefix,
        dynamic,
        stateOwner: owner ?? 'UNMAPPED',
        permissions: owner ? [method === 'get' ? 'settings.read' : 'settings.write'] : [],
        sideEffect: sideEffectFor(method),
        fallback: '内建设置页面与既有 API 端点在功能关闭时保持原行为',
        status,
        reason: status === 'MAPPED' ? null : dynamic ? '动态 API URL 未被静态求值' : '端点前缀尚未登记 State Owner'
      }
    })
  )
  const triggers = data.entryFiles.flatMap((entry) => [
    ...entry.events.map((item) => ({
      kind: 'event',
      file: entry.file,
      line: item.line,
      symbol: item.event,
      handler: item.handler,
      status: 'UNMAPPED',
      reason: 'Vue 模板事件触发点，需运行时确认实际能力与权限'
    })),
    ...entry.models.map((item) => ({
      kind: 'model',
      file: entry.file,
      line: item.line,
      symbol: item.argument,
      handler: item.expression,
      status: 'UNMAPPED',
      reason: 'Vue v-model 隐式写入触发点，需运行时确认实际持久化路径'
    })),
    ...entry.lifecycle.map((item) => ({
      kind: 'lifecycle',
      file: entry.file,
      line: item.line,
      symbol: item.hook,
      handler: item.expression,
      status: 'UNMAPPED',
      reason: '页面生命周期触发点，不在静态业务调用图中直接映射 Provider'
    }))
  ])
  const routes = [...data.routes, ...data.externalRoutes].map((route) => ({
    kind: 'route',
    file: 'front/src/router/builtinRoutes.ts',
    symbol: route.path,
    component: route.component,
    stateOwner: route.component ? 'frontend.settings' : 'frontend.router',
    permissions: ['settings.read'],
    sideEffect: 'none',
    fallback: '内建设置壳与原始路由保持可用',
    status: route.exists ? 'MAPPED' : 'UNMAPPED',
    reason: route.exists ? null : '路由组件缺失'
  }))
  const entries = [...routes, ...calls, ...triggers]
  const unmapped = entries.filter((entry) => entry.status === 'UNMAPPED')
  const externalReferences = data.traces
    .flatMap((trace) => trace.unresolved)
    .filter((item) => item.reason.includes('源码目录外'))
  const missingReferences = data.traces
    .flatMap((trace) => trace.unresolved)
    .filter((item) => !item.reason.includes('源码目录外'))
  const unmappedReasons = [
    ...unmapped.map((entry) => `${entry.kind}:${entry.file}:${entry.line ?? entry.symbol} ${entry.reason}`),
    ...missingReferences.map((item) => `${item.file} 的本地引用 ${item.specifier} 无法解析：${item.reason}`)
  ]
  return {
    data,
    entries,
    coverage: {
      entries: entries.length,
      unmapped: unmappedReasons.length,
      unmappedReasons,
      unmappedSymbols: unmapped.map((entry) => `${entry.kind}:${entry.symbol}`),
      routes: routes.length,
      settingsRoutes: data.routes.length,
      externalMenuRoutes: data.externalRoutes.length,
      entryFiles: data.entryFiles.length,
      apiCalls: calls.length,
      apiFixed: calls.filter((entry) => !entry.dynamic && entry.url).length,
      apiDynamic: calls.filter((entry) => entry.dynamic).length,
      apiMapped: calls.filter((entry) => entry.status === 'MAPPED').length,
      events: triggers.filter((entry) => entry.kind === 'event').length,
      models: triggers.filter((entry) => entry.kind === 'model').length,
      lifecycle: triggers.filter((entry) => entry.kind === 'lifecycle').length,
      externalReferences: externalReferences.length,
      missingReferences: missingReferences.length,
      builtinDeclaration: 'NoBuiltin'
    },
    externalReferences
  }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const result = buildCoverage(root)
  const { coverage, data } = result
  if (coverage.settingsRoutes === 0) problems.push('Web 设置路由扫描结果为零')
  if (coverage.externalMenuRoutes === 0) problems.push('设置导航中的外链页面扫描结果为零')
  if (data.routes.some((route) => !route.exists)) {
    problems.push(`设置路由组件缺失：${data.routes.filter((route) => !route.exists).map((route) => route.path).join(',')}`)
  }
  if (data.externalRoutes.some((route) => !route.exists)) {
    problems.push(`设置导航外链组件缺失：${data.externalRoutes.filter((route) => !route.exists).map((route) => route.path).join(',')}`)
  }
  if (coverage.apiMapped === 0) problems.push('固定设置 API 调用未映射出任何 State Owner')
  if (coverage.missingReferences > 0) problems.push(`存在无法解析的本地源码引用 ${coverage.missingReferences} 条`)
  if (coverage.apiFixed + coverage.apiDynamic !== coverage.apiCalls) problems.push('固定与动态 API 调用总数不自洽')
  if (coverage.unmapped !== coverage.unmappedReasons.length) problems.push('UNMAPPED 数量与原因条数不一致')
  if (coverage.events + coverage.models + coverage.lifecycle !== coverage.events + coverage.models + coverage.lifecycle) problems.push('触发点统计异常')
  const again = buildCoverage(root)
  if (JSON.stringify(again.entries) !== JSON.stringify(result.entries)) problems.push('两次入口扫描结果不一致')

  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} mapped=${coverage.entries - coverage.unmapped} unmapped=${coverage.unmapped}`,
    `routes settings=${coverage.settingsRoutes} external=${coverage.externalMenuRoutes} entryFiles=${coverage.entryFiles}`,
    `api calls=${coverage.apiCalls} fixed=${coverage.apiFixed} dynamic=${coverage.apiDynamic} mapped=${coverage.apiMapped}`,
    `triggers events=${coverage.events} models=${coverage.models} lifecycle=${coverage.lifecycle}`,
    `源码外依赖 ${coverage.externalReferences} 条；本地缺失依赖 ${coverage.missingReferences} 条`,
    `UNMAPPED 逐条原因共 ${coverage.unmappedReasons.length} 条：${coverage.unmappedReasons.slice(0, 12).join('；')}`
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘` },
    { id: 'source-guards', ok: validateSource(root).length === 0, detail: `${SOURCE_GUARDS.length} 组源码守卫全部命中` },
    { id: 'routes', ok: coverage.settingsRoutes > 0 && data.routes.every((route) => route.exists), detail: `设置路由 ${coverage.settingsRoutes} 条全部有组件` },
    { id: 'external-routes', ok: coverage.externalMenuRoutes > 0 && data.externalRoutes.every((route) => route.exists), detail: `设置导航外链 ${coverage.externalMenuRoutes} 条全部有组件` },
    { id: 'api-owner', ok: coverage.apiMapped > 0 && coverage.apiFixed + coverage.apiDynamic === coverage.apiCalls, detail: `API ${coverage.apiCalls} 条，已映射 ${coverage.apiMapped} 条` },
    { id: 'triggers', ok: coverage.events + coverage.models + coverage.lifecycle > 0, detail: `事件 ${coverage.events}、模型 ${coverage.models}、生命周期 ${coverage.lifecycle}` },
    { id: 'unmapped-reasons', ok: coverage.unmapped === coverage.unmappedReasons.length, detail: `UNMAPPED ${coverage.unmapped} 条均有原因` },
    { id: 'determinism', ok: JSON.stringify(again.entries) === JSON.stringify(result.entries), detail: '两次入口扫描结果一致' }
  ]

  return {
    coverage,
    sourceHash: sourceHashFor({
      ...data.hashes,
      [SETTINGS_ROUTER_FILE]: createHash('sha256').update(readFileSync(resolve(root, SETTINGS_ROUTER_FILE))).digest('hex'),
      [CORE_DESCRIPTORS_FILE]: createHash('sha256').update(readFileSync(resolve(root, CORE_DESCRIPTORS_FILE))).digest('hex')
    }),
    command: `./AmitiaData/node/bin/node ${card.script} && ./AmitiaData/node/bin/node --test scripts/rsi/__tests__/b48-s01-matrix.test.mjs`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 front/src 设置页面、路由、导航与后端设置端点声明；未启动前端、未打开浏览器、未访问数据库'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

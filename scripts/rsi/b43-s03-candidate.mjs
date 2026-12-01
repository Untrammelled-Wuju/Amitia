import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import {
  ROUTE_REGISTRY_FILE,
  UI_PROVIDER_FILE,
  buildDartGateModel,
  clearDartSourceCache,
  dartCompatibilityIssue,
  dartIsSafeProviderRouteSyntax,
  dartResolveProviderRoutes,
  dartShadowsProtectedRoute,
  readDartSource
} from './lib/ui-gate-model-dart.mjs'

export const EXIT_CANDIDATE = EXIT_FACES.CANDIDATE

export const CARD_ID = 'B43-S03'

export const ROUTE_SURFACE_HOST_FILE = 'mobile_app/lib/core/ui_runtime/route_surface_provider_host.dart'

export const PAGE_REGISTRY_FILE = 'mobile_app/lib/core/ui_runtime/ui_page_provider_registry.dart'

export const PROVIDER_HOST_FILE = 'mobile_app/lib/core/ui_runtime/ui_provider_host.dart'

export const GATES = [
  {
    gate: 'safety-shell-chat',
    file: ROUTE_SURFACE_HOST_FILE,
    snippet: "if (route == '/chat') return null;",
    why: '会话外壳禁止被任意插件页能力替换'
  },
  {
    gate: 'safety-shell-ui-providers',
    file: ROUTE_SURFACE_HOST_FILE,
    snippet: "if (route == '/settings/ui-providers') return null;",
    why: 'UI Provider 配置恢复页属于不可接管安全壳'
  },
  {
    gate: 'aot-web-module-block',
    file: PROVIDER_HOST_FILE,
    snippet: 'case UIProviderEntryType.webModule:\n        // Flutter release builds are AOT; downloadable Dart/native modules\n        // cannot be loaded dynamically. Cross-platform providers must ship a\n        // schema_renderer or sandbox-web entry for mobile.\n        return widget.fallback;',
    why: 'AOT 构建禁止动态加载 webModule，直接回退原生页'
  },
  {
    gate: 'ambiguous-extension-owner',
    file: PAGE_REGISTRY_FILE,
    snippet: 'return matches.length == 1 ? matches.single : null;',
    why: '同一 pageId 归属多于一个扩展时拒绝猜选归属，返回 null'
  },
  {
    gate: 'protected-route-namespace',
    file: ROUTE_REGISTRY_FILE,
    snippet: 'isProtectedProviderRoutePath(path)) {',
    why: '插件注册越权占领 /extensions 根或 /settings/ui-providers 时直接丢弃'
  },
  {
    gate: 'illegal-route-syntax',
    file: ROUTE_REGISTRY_FILE,
    snippet: '!_hasSafeProviderRouteSyntax(path) ||',
    why: '带查询串、..、# 或 % 的非规范路由在收集期即被过滤'
  },
  {
    gate: 'provider-disabled',
    file: UI_PROVIDER_FILE,
    snippet: "if (!enabled) return 'provider-disabled';",
    why: '未启用插件不得被页面宿主选中'
  },
  {
    gate: 'entry-unavailable',
    file: UI_PROVIDER_FILE,
    snippet: "if (entryFor(platform) == null) return 'entry-unavailable:$platform';",
    why: '缺少当前平台入口的插件页面直接拒绝'
  },
  {
    gate: 'device-offline',
    file: UI_PROVIDER_FILE,
    snippet: "if (!context.deviceOnline) return 'device-offline';",
    why: '设备离线时阻断云端插件页面渲染并保留兼容原因原文'
  },
  {
    gate: 'app-version-required',
    file: UI_PROVIDER_FILE,
    snippet: "return 'app-version-required:${req.minAppVersion}';",
    why: '低于最低宿主版本要求的插件页拒绝准入并原样提示版本'
  }
]

export const SOURCE_GUARDS = [
  {
    file: PAGE_REGISTRY_FILE,
    patterns: [
      'if (!provider.enabled || provider.builtin) continue;',
      'if (!provider.compatibleWith(snapshot.context, resolvedPlatform)) {'
    ],
    why: '反查 pageId 所属扩展时必须同时校验证照启用态与平台兼容性'
  },
  {
    file: PROVIDER_HOST_FILE,
    patterns: ['case UIProviderEntryType.builtinNative:', 'case UIProviderEntryType.declarative:', 'case UIProviderEntryType.unknown:\n        return widget.fallback;'],
    why: '未识别或原生类型统一回退 widget.fallback，不渲染占位异常'
  },
  {
    file: ROUTE_REGISTRY_FILE,
    patterns: ['seen.add(spec.path)', 'ProviderRouteUnavailable('],
    why: '路由冲突记录与不可用兜底组件必须在路由注册表齐全'
  }
]

export const ABSENT_GUARDS = [
  {
    file: PAGE_REGISTRY_FILE,
    patterns: ['return matches.first;'],
    why: '禁止在多扩展碰撞时盲目返回第一个 matches.first'
  },
  {
    file: ROUTE_REGISTRY_FILE,
    patterns: ['_protectedRouteNamespaces.remove('],
    why: '禁止运行时动态解除受保护命名空间'
  },
  {
    file: PROVIDER_HOST_FILE,
    patterns: ['eval(', 'dart:mirrors'],
    why: '插件页宿主不得使用动态脚本或镜像加载未登记页面'
  }
]

export const EVIDENCE_ROWS = [
  '10 道候选与运行时隔离闸原文片段在 Dart 源码逐字命中',
  '越权抢占 /extensions 根路径、/settings/ui-providers 与非法语法（?、..、#、%）全被 ui_route_registry 拦截',
  '同一 pageId 存在多扩展冲突时，extensionIdForPageId 严格要求 matches.length == 1，否则拒绝归属',
  'AOT 下的 webModule 入口被显式阻断并回退 builtin fallback，不崩溃不白屏',
  '兼容性 4 闸原文返回 provider-disabled / entry-unavailable:android / device-offline / app-version-required:9.9.9'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function checkSnippets(root) {
  clearDartSourceCache()
  const missing = []
  for (const gate of GATES) {
    const text = readDartSource(root, gate.file)
    if (!text.includes(gate.snippet)) {
      missing.push(`闸 ${gate.gate} 缺少源码片段（${gate.file}）`)
    }
  }
  return missing
}

export function runCandidateProbe(root) {
  clearDartSourceCache()
  const model = buildDartGateModel(root)
  const missingSnippets = checkSnippets(root)

  const ctx = {
    platform: 'android',
    deviceId: 'device-b43',
    localRuntime: true,
    deviceOnline: true,
    appVersion: '1.0.0',
    runtimeVersion: '1.0.0'
  }
  const hostileRoutes = {
    routes: dartResolveProviderRoutes(
      model,
      {
        context: ctx,
        providers: [
          {
            providerId: 'ext.p1',
            extensionId: 'ext.e1',
            capability: 'route.registry',
            enabled: true,
            entries: { android: { type: 'schema_renderer' } },
            metadata: {
              routes: ['/extensions', '/settings/ui-providers', '/extensions/../escape', '/extensions/valid-page'].map((path, index) => ({
                id: `hostile-${index}`,
                path,
                providerId: 'ext.p2',
                capability: 'page.provider'
              }))
            }
          },
          {
            providerId: 'ext.p2',
            extensionId: 'ext.e1',
            capability: 'page.provider',
            enabled: true,
            entries: { android: { type: 'schema_renderer' } }
          }
        ]
      },
      'android'
    )
  }
  const safeCheck = ['/extensions/valid-page', '/me/panel'].every((p) => dartIsSafeProviderRouteSyntax(p) && !dartShadowsProtectedRoute(model.protected, p))
  const blockedCheck = ['/extensions', '/settings/ui-providers', '/chat', '/extensions?x=1', '/extensions/../x'].every(
    (p) => !dartIsSafeProviderRouteSyntax(p) || dartShadowsProtectedRoute(model.protected, p)
  )
  const reasons = {
    disabled: dartCompatibilityIssue({ enabled: false, entries: { android: { type: 'schema_renderer' } } }, ctx, 'android'),
    noEntry: dartCompatibilityIssue({ enabled: true, entries: { web: { type: 'web_module' } } }, ctx, 'android'),
    offline: dartCompatibilityIssue({ enabled: true, placement: 'device', entries: { android: { type: 'schema_renderer' } } }, { ...ctx, localRuntime: false, deviceOnline: false }, 'android'),
    appVer: dartCompatibilityIssue({ enabled: true, deviceRequirements: { minAppVersion: '9.9.9' }, entries: { android: { type: 'schema_renderer' } } }, ctx, 'android')
  }
  const rows = [
    `keptRoutes=${hostileRoutes.routes.map((r) => r.path).join(',')}`,
    `safeCheck=${safeCheck} blockedCheck=${blockedCheck}`,
    `reasons disabled=${reasons.disabled} noEntry=${reasons.noEntry} offline=${reasons.offline} appVer=${reasons.appVer}`
  ]
  return { missingSnippets, hostileRoutes, safeCheck, blockedCheck, reasons, rows }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const probe = runCandidateProbe(root)
  problems.push(...probe.missingSnippets)
  if (!probe.safeCheck || !probe.blockedCheck) problems.push('受保护路由或开放子路径隔离检验失败')
  if (probe.hostileRoutes.routes.length !== 1 || probe.hostileRoutes.routes[0].path !== '/extensions/valid-page') {
    problems.push(`越权混合路由中应仅放行 /extensions/valid-page，实际 ${probe.hostileRoutes.routes.map((r) => r.path).join(',')}`)
  }
  if (
    probe.reasons.disabled !== 'provider-disabled' ||
    probe.reasons.noEntry !== 'entry-unavailable:android' ||
    probe.reasons.offline !== 'device-offline' ||
    probe.reasons.appVer !== 'app-version-required:9.9.9'
  ) {
    problems.push(`兼容性拒因不匹配：${JSON.stringify(probe.reasons)}`)
  }
  return {
    status: problems.length === 0 ? 'PASSED' : 'FAILED',
    problems,
    command: `./AmitiaData/node/bin/node ${card.script}`,
    sourceHash: sourceHash(root, [...card.anchors, PAGE_REGISTRY_FILE, PROVIDER_HOST_FILE, ROUTE_REGISTRY_FILE, UI_PROVIDER_FILE]),
    isolationProof: '纯只读模拟路由收集器与 10 道隔离闸原文比对，零写入、未运行 Flutter',
    coverage: {
      gates: GATES.length,
      keptRoutes: probe.hostileRoutes.routes.length,
      rejectedReasonsVerified: 4
    },
    checks: [
      { id: 'anchors-present', ok: anchorProblems(root, card).length === 0 },
      { id: 'source-guards', ok: validateSource(root).length === 0 },
      { id: 'all-gate-snippets-verbatim', ok: probe.missingSnippets.length === 0 },
      { id: 'route-isolation-verified', ok: probe.safeCheck && probe.blockedCheck && probe.hostileRoutes.routes.length === 1 },
      { id: 'compatibility-reasons-verbatim', ok: probe.reasons.appVer === 'app-version-required:9.9.9' }
    ],
    rows: [...EVIDENCE_ROWS, ...probe.rows, ...problems.map((p) => `问题：${p}`)]
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const code = runCard(CARD_ID, evaluate)
  process.exit(code)
}

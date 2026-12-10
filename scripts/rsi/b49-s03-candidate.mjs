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
  dartCompatibilityIssue,
  dartIsSafeProviderRouteSyntax,
  dartResolveProviderRoutes,
  dartShadowsProtectedRoute,
  readDartSource
} from './lib/ui-gate-model-dart.mjs'

export const EXIT_CANDIDATE = EXIT_FACES.CANDIDATE

export const CARD_ID = 'B49-S03'

export const SETTINGS_PAGE_FILE = 'mobile_app/lib/features/settings/presentation/pages/settings_page.dart'
export const EXTENSION_SLOT_FILE = 'mobile_app/lib/core/ui_runtime/mobile_extension_slot.dart'
export const PROVIDER_HOST_FILE = 'mobile_app/lib/core/ui_runtime/ui_provider_host.dart'
export const ROUTE_SURFACE_FILE = 'mobile_app/lib/core/ui_runtime/route_surface_provider_host.dart'
export const PAGE_PROVIDER_FILE = 'mobile_app/lib/core/ui_runtime/ui_page_provider_registry.dart'

export const GATES = [
  {
    gate: 'settings-route-shell',
    file: ROUTE_SURFACE_FILE,
    snippet: "if (route == '/settings') return UICapability.settingsShell;",
    why: '/settings 必须映射 settings.shell'
  },
  {
    gate: 'settings-route-section',
    file: ROUTE_SURFACE_FILE,
    snippet: "if (route.startsWith('/settings/')) return UICapability.settingsSection;",
    why: '/settings/* 必须映射 settings.section'
  },
  {
    gate: 'settings-recovery-exempt',
    file: ROUTE_SURFACE_FILE,
    snippet: "if (route == '/settings/ui-providers') return null;",
    why: 'UI Provider 恢复页必须保持不可接管'
  },
  {
    gate: 'settings-page-fallback',
    file: SETTINGS_PAGE_FILE,
    snippet: 'fallbackRoute: AppRoutes.settings,',
    why: '设置分类页必须回退内建设置主页'
  },
  {
    gate: 'provider-chain-empty-fallback',
    file: PROVIDER_HOST_FILE,
    snippet: 'if (chain.isEmpty) return widget.fallback;',
    why: '无候选 Provider 时必须返回内建 fallback'
  },
  {
    gate: 'provider-chain-exhausted-fallback',
    file: PROVIDER_HOST_FILE,
    snippet: 'if (_fallbackIndex >= chain.length) return widget.fallback;',
    why: 'fallbackChain 耗尽时必须返回内建 fallback'
  },
  {
    gate: 'extension-slot-empty-fallback',
    file: EXTENSION_SLOT_FILE,
    snippet: 'if (contributions.isEmpty) return _fallbackWidget(context, fallbackMode);',
    why: '设置扩展插槽无贡献时必须渲染声明的 fallback'
  },
  {
    gate: 'ambiguous-page-owner',
    file: PAGE_PROVIDER_FILE,
    snippet: 'return matches.length == 1 ? matches.single : null;',
    why: '多扩展冲突归属必须返回 null 而非猜选'
  },
  {
    gate: 'aot-web-module-block',
    file: PROVIDER_HOST_FILE,
    snippet: 'case UIProviderEntryType.webModule:',
    why: 'Flutter AOT 构建不得加载动态 webModule'
  }
]

export const SOURCE_GUARDS = [
  {
    file: SETTINGS_PAGE_FILE,
    patterns: ['fallbackRoute: AppRoutes.settings', 'buildSettingsCategories('],
    why: 'Flutter 设置页面必须保留分类构造与内建回退'
  },
  {
    file: ROUTE_SURFACE_FILE,
    patterns: ['UIPageProviderRegistry.resolve(', 'fallback: widget.child,'],
    why: '设置 Surface 候选解析必须以内建 child 作为 fallback'
  },
  {
    file: EXTENSION_SLOT_FILE,
    patterns: ['_fallbackWidget(', 'if (contributions.isEmpty)', 'fallback: _fallbackWidget('],
    why: '设置扩展插槽必须对空贡献与贡献渲染失败保留 fallback'
  },
  {
    file: PROVIDER_HOST_FILE,
    patterns: ['if (chain.isEmpty) return widget.fallback;', 'if (_fallbackIndex >= chain.length) return widget.fallback;', 'MobilePageFailureJournal.record('],
    why: 'Flutter Provider 宿主必须记录页面失败并最终回退内建视图'
  }
]

export const ABSENT_GUARDS = [
  {
    file: ROUTE_SURFACE_FILE,
    patterns: ['return const SizedBox.shrink(); // drop settings fallback'],
    why: '设置 Surface 不得以空白组件替代内建 fallback'
  },
  {
    file: EXTENSION_SLOT_FILE,
    patterns: ['catch (_) {}', 'catch (e) {}'],
    why: '插件插槽错误链禁止空捕获'
  },
  {
    file: PROVIDER_HOST_FILE,
    patterns: ['eval(', 'dart:mirrors'],
    why: 'Flutter Provider 宿主禁止动态脚本或镜像加载'
  }
]

export const EVIDENCE_ROWS = [
  '9 道 Flutter 设置候选、路由和运行时隔离闸原文片段在 Dart 源码逐字存在',
  '/settings 与 /settings/* 全部受内建命名空间保护，插件 route.registry 无法注册设置替代路由',
  'settings.shell / settings.section 只能经受控 Provider 解析，候选被拒或链耗尽时返回内建 child',
  'MobileExtensionSlot 在无贡献、无快照或贡献失败时使用声明 fallback',
  '同一 pageId 多扩展归属冲突返回 null，不猜选扩展',
  'Flutter AOT 下 webModule 入口明确阻断并回退 widget.fallback'
]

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
  clearDartSourceCache()
  const model = buildDartGateModel(root)
  const context = {
    platform: 'android',
    deviceId: 'device-b49',
    localRuntime: true,
    deviceOnline: true,
    appVersion: '26.2.0',
    runtimeVersion: '1.0.0'
  }
  const hostileRoutes = dartResolveProviderRoutes(
    model,
    {
      context,
      providers: [
        {
          providerId: 'settings.registry',
          extensionId: 'ext.settings',
          capability: 'route.registry',
          enabled: true,
          entries: { android: { type: 'schema_renderer' } },
          metadata: {
            routes: ['/settings', '/settings/system', '/settings/ui-providers', '/settings/../escape', '/settings/plugin'].map((path, index) => ({
              id: `hostile-${index}`,
              path,
              providerId: 'settings.section',
              capability: 'settings.section'
            }))
          }
        },
        {
          providerId: 'settings.section',
          extensionId: 'ext.settings',
          capability: 'settings.section',
          enabled: true,
          entries: { android: { type: 'schema_renderer' } }
        }
      ]
    },
    'android'
  )
  const reasons = {
    disabled: dartCompatibilityIssue({ enabled: false, entries: { android: { type: 'schema_renderer' } } }, context, 'android'),
    noEntry: dartCompatibilityIssue({ enabled: true, entries: { web: { type: 'web_module' } } }, context, 'android'),
    offline: dartCompatibilityIssue(
      { enabled: true, placement: 'device', entries: { android: { type: 'schema_renderer' } } },
      { ...context, localRuntime: false, deviceOnline: false },
      'android'
    ),
    appVersion: dartCompatibilityIssue(
      { enabled: true, deviceRequirements: { minAppVersion: '99.0.0' }, entries: { android: { type: 'schema_renderer' } } },
      context,
      'android'
    )
  }
  const safeSyntax = ['/settings', '/settings/system', '/settings/ui-providers'].every((path) => dartIsSafeProviderRouteSyntax(path))
  const protectedRoutes = ['/settings', '/settings/system', '/settings/ui-providers'].every((path) => dartShadowsProtectedRoute(model.protected, path))
  return {
    model,
    context,
    hostileRoutes,
    reasons,
    safeSyntax,
    protectedRoutes,
    rows: [
      `routes kept=${hostileRoutes.map((route) => route.path).join(',') || 'none'}`,
      `capabilities settingsShell=${model.capabilities.includes('settings.shell')} settingsSection=${model.capabilities.includes('settings.section')}`,
      `reasons disabled=${reasons.disabled} noEntry=${reasons.noEntry} offline=${reasons.offline} appVersion=${reasons.appVersion}`,
      `safeSyntax=${safeSyntax} protectedRoutes=${protectedRoutes}`
    ]
  }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const missingSnippets = checkSnippets(root)
  problems.push(...missingSnippets)
  const probe = runCandidateProbe(root)
  if (probe.hostileRoutes.length !== 0) problems.push(`Flutter 设置路由不得被插件注册，实际放行 ${probe.hostileRoutes.map((item) => item.path).join(',')}`)
  if (!probe.safeSyntax || !probe.protectedRoutes) problems.push('设置路径语法或命名空间保护判定异常')
  if (!probe.model.capabilities.includes('settings.shell') || !probe.model.capabilities.includes('settings.section')) {
    problems.push('Flutter UI 能力白名单缺少设置能力')
  }
  if (
    probe.reasons.disabled !== 'provider-disabled' ||
    probe.reasons.noEntry !== 'entry-unavailable:android' ||
    probe.reasons.offline !== 'device-offline' ||
    probe.reasons.appVersion !== 'app-version-required:99.0.0'
  ) {
    problems.push(`Flutter 设置候选拒因异常：${JSON.stringify(probe.reasons)}`)
  }
  return {
    status: problems.length === 0 ? 'PASSED' : 'FAILED',
    problems,
    command: `./AmitiaData/node/bin/node ${card.script} && ./AmitiaData/node/bin/node --test scripts/rsi/__tests__/b49-s03-candidate.test.mjs`,
    sourceHash: sourceHash(root, [
      SETTINGS_PAGE_FILE,
      EXTENSION_SLOT_FILE,
      PROVIDER_HOST_FILE,
      ROUTE_SURFACE_FILE,
      PAGE_PROVIDER_FILE,
      ROUTE_REGISTRY_FILE,
      UI_PROVIDER_FILE
    ]),
    isolationProof: '只读模拟 Flutter 设置路由、Provider 兼容性与插槽 fallback，未运行 Flutter',
    coverage: {
      gates: GATES.length,
      missingSnippets: missingSnippets.length,
      hostileRoutes: 5,
      keptRoutes: probe.hostileRoutes.length,
      protectedRoutes: 3
    },
    checks: [
      { id: 'anchors-present', ok: anchorProblems(root, card).length === 0 },
      { id: 'source-guards', ok: validateSource(root).length === 0 },
      { id: 'all-gate-snippets', ok: missingSnippets.length === 0 },
      { id: 'settings-route-protection', ok: probe.hostileRoutes.length === 0 && probe.protectedRoutes },
      { id: 'capability-whitelist', ok: probe.model.capabilities.includes('settings.shell') && probe.model.capabilities.includes('settings.section') },
      { id: 'compatibility-reasons', ok: probe.reasons.disabled === 'provider-disabled' && probe.reasons.noEntry === 'entry-unavailable:android' && probe.reasons.offline === 'device-offline' && probe.reasons.appVersion === 'app-version-required:99.0.0' }
    ],
    rows: [...EVIDENCE_ROWS, ...probe.rows, ...problems.map((problem) => `问题：${problem}`)]
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

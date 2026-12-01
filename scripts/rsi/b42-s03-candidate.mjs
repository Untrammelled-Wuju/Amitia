import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { clearDartSourceCache, readDartSource } from './lib/ui-gate-model-dart.mjs'

export const EXIT_CANDIDATE = EXIT_FACES.CANDIDATE

export const CARD_ID = 'B42-S03'

export const DYNAMIC_RUNTIME_FILE = 'mobile_app/lib/core/ui_runtime/mobile_dynamic_runtime.dart'

export const STYLE_RUNTIME_FILE = 'mobile_app/lib/core/ui_runtime/mobile_style_runtime.dart'

export const BOUNDARY_POLICY_FILE = 'mobile_app/lib/core/ui_runtime/ui_boundary_policy.dart'

export const STYLE_PREVIEW_FILE = 'mobile_app/lib/core/ui_runtime/mobile_style_preview.dart'

export const UI_PROVIDER_FILE = 'mobile_app/lib/core/ui_runtime/ui_provider.dart'

export const GATES = [
  {
    gate: 'unsupported-layout',
    file: BOUNDARY_POLICY_FILE,
    snippet: "throw UiBoundaryException(\n      'unsupported_layout',\n      'layout \"$layout\" cannot be applied at runtime; a Dart source patch is required',",
    why: '未在 kSupportedLayouts 登记的任意布局必须抛出 unsupported_layout，禁止静默降级'
  },
  {
    gate: 'unknown-page-field',
    file: BOUNDARY_POLICY_FILE,
    snippet: "throw UiBoundaryException(\n      'unknown_field',\n      'dynamic page fields are not supported: ${unknown.join(', ')}',",
    why: '超出 kDynamicPageFields 集合的扩展字段必须整体拒绝并点名字段'
  },
  {
    gate: 'invalid-kind',
    file: DYNAMIC_RUNTIME_FILE,
    snippet: "throw const UiBoundaryException('invalid_kind', 'kind is required');",
    why: '缺失 dispatch kind 必须在归一化期被 UiBoundaryException 拦下'
  },
  {
    gate: 'unsupported-kind',
    file: DYNAMIC_RUNTIME_FILE,
    snippet: "throw UiBoundaryException(\n      'unsupported_kind',\n      'dispatch kind \"$kind\" is not implemented on Flutter; a Dart source patch is required',",
    why: '未实现的 dispatch kind 必须明示需要源码补丁，不允许静默丢弃或跳过'
  },
  {
    gate: 'strict-priority-tie',
    file: DYNAMIC_RUNTIME_FILE,
    snippet: "throw StateError(\n        'UI slot $cell has multiple entries at strict priority '",
    why: '同优先级并发占位冲突必须在 _shadowWinner 阶段直接抛错拒绝覆盖'
  },
  {
    gate: 'style-revision-required',
    file: STYLE_PREVIEW_FILE,
    snippet: "throw const StylePreviewException('revision_required', 'style preview requires a positive expectedRevision');",
    why: '缺少正整数 expectedRevision 的样式变更预览禁止推进'
  },
  {
    gate: 'style-revision-conflict',
    file: STYLE_PREVIEW_FILE,
    snippet: "throw StylePreviewException(\n      'revision_conflict',\n      'style revision conflict: expected $expectedRevision, current ${current.revision}',",
    why: '并发或陈旧 revision 的样式变更必须拒绝并透传期望与当前版本号'
  },
  {
    gate: 'style-invalid-field',
    file: STYLE_PREVIEW_FILE,
    snippet: "throw StylePreviewException('invalid_field', 'style fields are not mutable: ${unknown.join(', ')}', fields: unknown);",
    why: '修改非白名单样式字段直接报 invalid_field'
  },
  {
    gate: 'style-rule-target',
    file: STYLE_PREVIEW_FILE,
    snippet: "throw const StylePreviewException('invalid_rule', 'style rule target is required');",
    why: '空 target 样式规则禁止注入样式文档'
  },
  {
    gate: 'style-empty-preview',
    file: STYLE_PREVIEW_FILE,
    snippet: "throw const StylePreviewException('empty_preview', 'style preview has no changes');",
    why: '空变更预览拒绝提交，防止空转刷新版本'
  },
  {
    gate: 'style-verify-rollback',
    file: STYLE_PREVIEW_FILE,
    snippet: "throw const StylePreviewException('verify_failed', 'style readback does not match the preview');",
    why: '读回校验失败时回滚 previous 快照并抛出 verify_failed'
  },
  {
    gate: 'provider-compatibility',
    file: UI_PROVIDER_FILE,
    snippet: "if (!enabled) return 'provider-disabled';",
    why: '未启用的扩展 Provider 不得进入动态贡献注入流程'
  }
]

export const SOURCE_GUARDS = [
  {
    file: BOUNDARY_POLICY_FILE,
    patterns: ['unknown_field', 'unsupported_layout', 'dynamic page fields are not supported:'],
    why: '动态页面白名单闸必须保留原始错误码与字段名'
  },
  {
    file: DYNAMIC_RUNTIME_FILE,
    patterns: [
      'if (sourceExtensionId.isEmpty ||\n            sourceContributionId.isEmpty ||',
      'projection == null) {',
      '_matchesDeclarativeOwner(owner, item.matchRules)'
    ],
    why: '缺失来源扩展/贡献或声明式匹配规则非法时不得落槽'
  },
  {
    file: STYLE_PREVIEW_FILE,
    patterns: ['nothing_to_undo', 'no style snapshot to restore', 'invalid_history'],
    why: '样式历史回退在空栈或非法容量下必须给出显式异常'
  },
  {
    file: UI_PROVIDER_FILE,
    patterns: [
      "if (entryFor(platform) == null) return 'entry-unavailable:$platform';",
      "if (!context.deviceOnline) return 'device-offline';",
      "if (_compareVersion(context.appVersion!, req.minAppVersion!) < 0) {\n        return 'app-version-required:${req.minAppVersion}';"
    ],
    why: '候选准入前置校验必须覆盖平台入口、离线状态与最低版本门槛'
  }
]

export const ABSENT_GUARDS = [
  {
    file: BOUNDARY_POLICY_FILE,
    patterns: ["return 'stack'; // fallback unknown"],
    why: '未知布局必须抛 unsupported_layout，不得悄悄回退到 stack'
  },
  {
    file: STYLE_PREVIEW_FILE,
    patterns: ['catch (_) {}', 'catch (e) {}'],
    why: '预览与激活回滚链禁止吞异常'
  },
  {
    file: DYNAMIC_RUNTIME_FILE,
    patterns: ['eval(', 'SharedPreferences'],
    why: '动态运行时禁止执行脚本或写入持久化状态'
  }
]

export const EVIDENCE_ROWS = [
  '12 道静态与契约拒绝闸（布局/字段/kind/严格优先级/revision/样式字段/规则/回读/启用态）在 Dart 源码逐字存在',
  '未知布局或未实现 dispatch kind 一律抛 UiBoundaryException，明确要求 Dart source patch',
  '严格同优先级冲突在 _shadowWinner 抛 StateError 拒绝覆盖现有高优或平级插槽',
  '样式预览与激活严格校验 expectedRevision 与 readback，失败回滚 previous 快照不污损当前主题',
  '版本不兼容与未启用插件在进入动态装配前被 incompatibilityReason 原文拦截'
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
  const missingSnippets = checkSnippets(root)
  const boundaryText = readDartSource(root, BOUNDARY_POLICY_FILE)
  const supportedOperators = ['eq', 'ne', 'in', 'not_in', 'contains', 'exists']
  const dynamicText = readDartSource(root, DYNAMIC_RUNTIME_FILE)
  const operatorHits = supportedOperators.every((op) => dynamicText.includes(`operator == '${op}'`))
  const styleText = readDartSource(root, STYLE_RUNTIME_FILE)
  const scopeGuard = styleText.includes('AmitiaStyleScopeData') && boundaryText.includes('kDynamicPageFields')

  const rows = [
    ...GATES.map((g) => `gate=${g.gate} file=${g.file.split('/').pop()} verified=${!missingSnippets.some((m) => m.includes(g.gate))}`),
    `declarative operators (${supportedOperators.join(',')}) present=${operatorHits}`,
    `scope/page guard present=${scopeGuard}`
  ]
  return { missingSnippets, operatorHits, scopeGuard, rows }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const probe = runCandidateProbe(root)
  problems.push(...probe.missingSnippets)
  if (!probe.operatorHits) problems.push('声明式条件操作符集合不完整')
  if (!probe.scopeGuard) problems.push('样式作用域或动态页面边界声明缺失')
  return {
    status: problems.length === 0 ? 'PASSED' : 'FAILED',
    problems,
    command: `./AmitiaData/node/bin/node ${card.script}`,
    sourceHash: sourceHash(root, [...card.anchors, BOUNDARY_POLICY_FILE, STYLE_PREVIEW_FILE, UI_PROVIDER_FILE]),
    isolationProof: '只读核验 Dart 侧 12 道动态 Schema/样式准入与异常闸原文，零写入、未运行 Flutter',
    coverage: {
      gates: GATES.length,
      missingSnippets: probe.missingSnippets.length,
      operatorCount: 6
    },
    checks: [
      { id: 'anchors-present', ok: anchorProblems(root, card).length === 0 },
      { id: 'source-guards', ok: validateSource(root).length === 0 },
      { id: 'all-gate-snippets-verbatim', ok: probe.missingSnippets.length === 0 },
      { id: 'declarative-operators-complete', ok: probe.operatorHits },
      { id: 'scope-page-guard-present', ok: probe.scopeGuard }
    ],
    rows: [...EVIDENCE_ROWS, ...probe.rows, ...problems.map((p) => `问题：${p}`)]
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const code = runCard(CARD_ID, evaluate)
  process.exit(code)
}

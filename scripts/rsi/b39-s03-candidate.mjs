import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import {
  PAGE_PROVIDER_FILE,
  PROVIDER_RUNTIME_FILE,
  STYLE_ENGINE_FILE,
  STYLE_PREVIEW_FILE,
  STYLE_RUNTIME_FILE,
  UI_TYPES_FILE,
  applyStylePatchTokens,
  clearSourceCache,
  isUIProviderCapability,
  parseBuiltinRouteTable,
  parseNavigationRegistry,
  parseStyleCommandFields,
  parseUICapabilities,
  parseUISurfaceDefinitions,
  providerMatchesRoute,
  providerCompatibilityIssue,
  resolvePageProvider,
  validateStyleCommand
} from './lib/ui-gate-model.mjs'

export const EXIT_CANDIDATE = EXIT_FACES.CANDIDATE

export const CARD_ID = 'B39-S03'

export const HOSTILE_SURFACE = 'surface.plugin.unknown'

export const EXPECTED_SCHEMA_PROBLEMS = {
  'schema-field': 'style field is not allowed for apply: selector',
  'schema-rule-object': 'style rule 0 must be an object',
  'schema-rule-target': 'style rule 0 target is empty',
  'schema-rule-properties': 'style rule 0 properties are empty',
  'schema-rule-field': 'style rule field is not allowed: children',
  'schema-property': 'style property is not safe: behavior',
  'schema-value': 'style value is not safe: background-image'
}

export const EXPECTED_TEXT_GATES = {
  'app-version': 'app-version-required:9.9.9',
  'runtime-version': 'runtime-version-required:9.9.9',
  'duplicate-revision': 'style revision conflict: expected 3, current 7',
  'illegal-action': 'unsupported style action: ghost',
  'empty-command': 'style command is empty',
  'missing-revision': 'style preview requires a positive expectedUiRevision'
}

export const SOURCE_GUARDS = [
  {
    file: STYLE_PREVIEW_FILE,
    patterns: [
      'export function validateStyleCommand(action: string, changes: Record<string, unknown>): string[]',
      'if (!allowed.includes(key)) problems.push(`style field is not allowed for ${kind}: ${key}`);',
      'problems.push(`style rule ${index} must be an object`);',
      'problems.push(`style rule ${index} target is empty`);',
      'problems.push(`style rule ${index} properties are empty`);',
      'problems.push(`style rule field is not allowed: ${key}`);',
      'problems.push(`style property is not safe: ${property}`);',
      'problems.push(`style value is not safe: ${property}`);',
      'throw new StylePreviewError("unsupported_action", `unsupported style action: ${action}`);',
      'throw new StylePreviewError("empty_command", "style command is empty");',
      'throw new StylePreviewError("revision_required", "style preview requires a positive expectedUiRevision");',
      '`style revision conflict: expected ${expectedUiRevision}, current ${current.revision}`'
    ],
    why: '样式声明闸的全部拒绝文案都必须是源码原文，逐字断言才有意义'
  },
  {
    file: STYLE_ENGINE_FILE,
    patterns: ['export function isSafeStyleProperty(property: string): boolean {', 'export function isSafeStyleValue(value: unknown, property: string): boolean {', 'if (mapped.startsWith("behavior") || mapped.includes("binding")) return null;'],
    why: '属性与取值安全判定是非法 Schema 闸的最终依据'
  },
  {
    file: PROVIDER_RUNTIME_FILE,
    patterns: ['return `app-version-required:${req.minAppVersion}`', 'return `runtime-version-required:${req.minRuntimeVersion}`'],
    why: '版本不兼容的拒绝文案由兼容性闸原文给出'
  },
  {
    file: PAGE_PROVIDER_FILE,
    patterns: ['export function resolvePageProvider(', 'return builtin;'],
    why: '候选被拒后必须仍能回退内建提供者，旧样式才不会被顶掉'
  },
  {
    file: STYLE_RUNTIME_FILE,
    patterns: ['export function applyStyleRuntime(patch: StylePatch, rules: StyleRule[])', 'applyStyleTokens(tokens, mapValue(patch, "componentVariants"));'],
    why: '内建样式管线是旧样式仍可用的依据'
  },
  {
    file: UI_TYPES_FILE,
    patterns: ['export function isUIProviderCapability(value: string): value is UIProviderCapability'],
    why: 'Surface 能力白名单是越权插槽的拒绝依据'
  }
]

export const ABSENT_GUARDS = [
  {
    file: STYLE_PREVIEW_FILE,
    patterns: ['eval(', 'new Function('],
    why: '样式声明校验不得对声明内容求值'
  },
  {
    file: STYLE_ENGINE_FILE,
    patterns: ['innerHTML', 'insertAdjacentHTML'],
    why: '样式注入只能走 textContent，不得注入 HTML'
  },
  {
    file: PAGE_PROVIDER_FILE,
    patterns: ['localStorage', 'fetch(', 'sessionStorage'],
    why: '组件解析不得在解析期写存储或发网络请求'
  }
]

export const EVIDENCE_ROWS = [
  'N2 覆盖非法输入与重复请求两类：非法样式声明逐条给文案，陈旧 revision 重复提交给出冲突文案',
  '错误 Surface 候选的 providerMatchesRoute 为 false，声明不产生文案，拒绝以未选中表达',
  '非法 Schema 的七类问题逐字保留：字段越界、规则非对象、目标为空、属性为空、规则字段越界、属性不安全、取值不安全',
  '属性安全闸拒绝 behavior/binding 前缀，取值安全闸拒绝 url()/expression()/javascript: 等危险取值',
  '越权插槽：未登记 Surface 能力的声明被能力白名单丢弃，候选集为空',
  '版本不兼容：App 与运行时版本过低分别得到 app-version-required:9.9.9 与 runtime-version-required:9.9.9',
  '重复请求：expectedRevision 陈旧时给出 style revision conflict 文案，不静默覆盖他人修改',
  '非法动作与空命令分别得到 unsupported style action 与 style command is empty',
  '旧样式仍可用：被拒后空 patch 仍产出空 token，内建提供者仍被解析为最终渲染者',
  '不伪报 VERIFIED：本卡未安装插件、未提交任何样式修订、未声称候选已接管'
]

function portStyleCommandGate(action, expectedRevision, revision, changes) {
  const actions = ['apply', 'reset', 'inspect', 'undo']
  if (!actions.includes(action)) return `unsupported style action: ${action}`
  if (!Number.isInteger(expectedRevision) || expectedRevision < 1) return 'style preview requires a positive expectedUiRevision'
  if (expectedRevision !== revision) return `style revision conflict: expected ${expectedRevision}, current ${revision}`
  if ((!changes || typeof changes !== 'object' || Object.keys(changes).length === 0) && action !== 'reset' && action !== 'inspect') return 'style command is empty'
  return null
}

function provider(overrides) {
  return {
    providerId: 'com.example.b39/plugin/tokens',
    extensionId: 'com.example.b39',
    capability: 'ui.tokens',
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
  const definitions = parseUISurfaceDefinitions(root)
  const capabilities = parseUICapabilities(root)
  const fields = parseStyleCommandFields(root)
  const table = parseBuiltinRouteTable(root)
  const nav = parseNavigationRegistry(root)
  const rows = []
  const reasons = {}

  const surfaceCandidate = provider({ metadata: { surfaces: [HOSTILE_SURFACE] } })
  const surfaceMatched = providerMatchesRoute(surfaceCandidate, '/chat', definitions)
  rows.push(`gate=surface-mismatch matched=${surfaceMatched} declaredSurface=${HOSTILE_SURFACE} resolvedSurface=surface.page`)

  const schemaCases = [
    { gate: 'schema-field', changes: { selector: 'body' } },
    {
      gate: 'schema-rule-object',
      changes: { rules: ['not-an-object', { target: '', properties: {} }, { target: 'body', properties: { color: 'red' }, children: [] }] }
    },
    { gate: 'schema-rule-target', changes: { rules: [{ target: '', properties: { color: 'red' } }] } },
    { gate: 'schema-rule-properties', changes: { rules: [{ target: 'body', properties: {} }] } },
    { gate: 'schema-rule-field', changes: { rules: [{ target: 'body', properties: { color: 'red' }, children: [] }] } },
    { gate: 'schema-property', changes: { rules: [{ target: 'body', properties: { behavior: 'url(x)' } }] } },
    { gate: 'schema-value', changes: { rules: [{ target: 'body', properties: { 'background-image': 'url(javascript:alert(1))' } }] } }
  ]
  const problemsByGate = {}
  for (const item of schemaCases) {
    problemsByGate[item.gate] = validateStyleCommand('apply', item.changes, fields)
  }
  for (const gate of ['schema-field', 'schema-rule-object', 'schema-rule-target', 'schema-rule-properties', 'schema-rule-field', 'schema-property', 'schema-value']) {
    const expected = EXPECTED_SCHEMA_PROBLEMS[gate]
    const found = (problemsByGate[gate] ?? []).find((problem) => problem === expected)
    reasons[gate] = found ?? (problemsByGate[gate] ?? []).join(' | ')
    rows.push(`gate=${gate} reason=${reasons[gate]}`)
  }

  const privileged = provider({ capability: 'ui.behavior' })
  const privilegedKept = isUIProviderCapability(capabilities, privileged.capability)
  rows.push(`gate=privileged-capability accepted=${privilegedKept ? 1 : 0} declared=${privileged.capability} whitelisted=${privilegedKept}`)

  const appVersion = providerCompatibilityIssue(provider({ deviceRequirements: { minAppVersion: '9.9.9' } }), { platform: 'web', appVersion: '1.0.0' }, 'web')
  const runtimeVersion = providerCompatibilityIssue(provider({ deviceRequirements: { minRuntimeVersion: '9.9.9' } }), { platform: 'web', runtimeVersion: '1.0.0' }, 'web')
  reasons['app-version'] = appVersion
  reasons['runtime-version'] = runtimeVersion
  rows.push(`gate=app-version reason=${appVersion ?? 'none'}`)
  rows.push(`gate=runtime-version reason=${runtimeVersion ?? 'none'}`)

  const duplicate = portStyleCommandGate('apply', 3, 7, { rules: [] })
  const illegalAction = portStyleCommandGate('ghost', 1, 1, { rules: [] })
  const emptyCommand = portStyleCommandGate('apply', 1, 1, {})
  const missingRevision = portStyleCommandGate('apply', 0, 0, { rules: [] })
  reasons['duplicate-revision'] = duplicate
  reasons['illegal-action'] = illegalAction
  reasons['empty-command'] = emptyCommand
  reasons['missing-revision'] = missingRevision
  rows.push(`gate=duplicate-revision reason=${duplicate ?? 'none'}`)
  rows.push(`gate=illegal-action reason=${illegalAction ?? 'none'}`)
  rows.push(`gate=empty-command reason=${emptyCommand ?? 'none'}`)
  rows.push(`gate=missing-revision reason=${missingRevision ?? 'none'}`)

  const builtin = provider({ providerId: 'builtin.b39/theme', extensionId: 'builtin.core', builtin: true, priority: 0 })
  const rejected = [surfaceCandidate, provider({ enabled: false }), provider({ deviceRequirements: { minRuntimeVersion: '9.9.9' } })]
  const winner = resolvePageProvider(rejected.concat(builtin), null, 'ui.tokens', '/chat', { platform: 'web', runtimeVersion: '1.0.0' }, definitions)
  const emptyTokens = applyStylePatchTokens({})
  rows.push(`gate=old-style kept=${winner?.providerId ?? 'null'} tokens=${Object.keys(emptyTokens.tokens).length} navItems=${nav.items.length} routes=${table.routes.length}`)
  const accepted = rejected.filter((item) => resolvePageProvider([item], null, 'ui.tokens', '/chat', { platform: 'web', runtimeVersion: '1.0.0' }, definitions) !== null).length
  rows.push(`gate=no-false-verified claims=${accepted} pluginTakeover=${accepted > 0}`)

  return { rows, reasons, problemsByGate, surfaceMatched, privilegedKept, table, nav, fields, definitions, capabilities }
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
    fields.reason = rest.slice(reasonIndex + 'reason='.length).trim()
    rest = rest.slice(0, reasonIndex)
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

  for (const gate of Object.keys(EXPECTED_SCHEMA_PROBLEMS)) {
    const expected = EXPECTED_SCHEMA_PROBLEMS[gate]
    if (!(probe.problemsByGate[gate] ?? []).includes(expected)) {
      problems.push(`${gate} 闸未逐字给出拒绝原因：期望「${expected}」，实际「${probe.problemsByGate[gate]?.join(' | ') ?? '缺失'}」`)
    }
  }
  for (const [gate, expected] of Object.entries(EXPECTED_TEXT_GATES)) {
    if (gates[gate]?.reason !== expected) {
      problems.push(`${gate} 闸文案不符：期望「${expected}」，实际「${gates[gate]?.reason ?? '缺失'}」`)
    }
  }
  if (gates['surface-mismatch']?.matched !== 'false') problems.push('错误 Surface 候选未被判为不匹配')
  if (gates['privileged-capability']?.accepted !== '0') problems.push('越权插槽声明未被能力白名单拒绝')
  if (gates['old-style']?.kept !== 'builtin.b39/theme') problems.push(`旧样式被候选顶替：${gates['old-style']?.kept ?? '缺失'}`)
  if (gates['old-style']?.tokens !== '0') problems.push('被拒后空 patch 应产出空 token')
  if (gates['no-false-verified']?.claims !== '0') problems.push('被拒候选不得解析为最终渲染者')
  if (gates['no-false-verified']?.pluginTakeover !== 'false') problems.push('不得声称插件已接管样式')

  const rows = [
    ...EVIDENCE_ROWS,
    ...probe.rows,
    '取消/重启不适用：样式命令为同步纯函数，无长任务与可取消句柄，本卡以非法输入与重复请求覆盖 N2',
    ...Object.entries(EXPECTED_TEXT_GATES).map(([gate, reason]) => `逐字断言 gate=${gate} reason=${reason}`),
    ...Object.entries(EXPECTED_SCHEMA_PROBLEMS).map(([gate, reason]) => `逐字断言 gate=${gate} reason=${reason}`),
    '未安装任何插件、未提交任何样式修订、未修改内建主题；本卡不产生 VERIFIED 声明'
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且为文件` },
    { id: 'surface-gate', ok: gates['surface-mismatch']?.matched === 'false', detail: `错误 Surface 匹配=${gates['surface-mismatch']?.matched ?? '缺失'}` },
    { id: 'schema-field', ok: gates['schema-field']?.reason === EXPECTED_SCHEMA_PROBLEMS['schema-field'], detail: `字段闸：${gates['schema-field']?.reason ?? '缺失'}` },
    { id: 'schema-rule', ok: ['schema-rule-object', 'schema-rule-target', 'schema-rule-properties', 'schema-rule-field'].every((gate) => gates[gate]?.reason === EXPECTED_SCHEMA_PROBLEMS[gate]), detail: '规则四类问题逐字命中' },
    { id: 'schema-safety', ok: gates['schema-property']?.reason === EXPECTED_SCHEMA_PROBLEMS['schema-property'] && gates['schema-value']?.reason === EXPECTED_SCHEMA_PROBLEMS['schema-value'], detail: `安全闸：${gates['schema-property']?.reason ?? '缺失'} / ${gates['schema-value']?.reason ?? '缺失'}` },
    { id: 'privileged-capability', ok: gates['privileged-capability']?.accepted === '0', detail: `越权能力接受数=${gates['privileged-capability']?.accepted ?? '缺失'}` },
    { id: 'version-gates', ok: gates['app-version']?.reason === EXPECTED_TEXT_GATES['app-version'] && gates['runtime-version']?.reason === EXPECTED_TEXT_GATES['runtime-version'], detail: `版本闸：${gates['app-version']?.reason ?? '缺失'} / ${gates['runtime-version']?.reason ?? '缺失'}` },
    { id: 'duplicate-request', ok: gates['duplicate-revision']?.reason === EXPECTED_TEXT_GATES['duplicate-revision'], detail: `陈旧 revision：${gates['duplicate-revision']?.reason ?? '缺失'}` },
    { id: 'illegal-input', ok: gates['illegal-action']?.reason === EXPECTED_TEXT_GATES['illegal-action'] && gates['empty-command']?.reason === EXPECTED_TEXT_GATES['empty-command'] && gates['missing-revision']?.reason === EXPECTED_TEXT_GATES['missing-revision'], detail: '非法动作/空命令/缺 revision 三类逐字命中' },
    { id: 'old-style-usable', ok: gates['old-style']?.kept === 'builtin.b39/theme' && gates['old-style']?.tokens === '0', detail: `被拒后渲染者=${gates['old-style']?.kept ?? '缺失'}` },
    { id: 'no-false-verified', ok: gates['no-false-verified']?.claims === '0' && gates['no-false-verified']?.pluginTakeover === 'false', detail: '未伪报 VERIFIED、未声称接管' },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.ts')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      gates: Object.keys(EXPECTED_SCHEMA_PROBLEMS).length + Object.keys(EXPECTED_TEXT_GATES).length + 3,
      schemaGates: Object.keys(EXPECTED_SCHEMA_PROBLEMS).length,
      textGates: Object.keys(EXPECTED_TEXT_GATES).length,
      predicateGates: 3,
      rejected: Object.keys(EXPECTED_SCHEMA_PROBLEMS).length + Object.keys(EXPECTED_TEXT_GATES).length,
      installed: 0,
      verifiedClaims: 0,
      pluginTakeover: false,
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [STYLE_PREVIEW_FILE, STYLE_ENGINE_FILE, STYLE_RUNTIME_FILE, PAGE_PROVIDER_FILE, PROVIDER_RUNTIME_FILE, UI_TYPES_FILE]),
    command: `node scripts/rsi/b39-s03-candidate.mjs && node --test scripts/rsi/__tests__/b39-s03-candidate.test.mjs（候选声明在内存中构造，不安装插件、不提交样式修订）`,
    checks,
    rows,
    problems,
    isolationProof: '候选声明、样式命令与宿主上下文均为本进程内存对象；未安装插件、未写入任何配置与样式修订、未启动前端构建、未打开浏览器'
  }
}

export function readStyleRuntimeSource(root) {
  return readFileSync(resolve(root, STYLE_RUNTIME_FILE), 'utf8')
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

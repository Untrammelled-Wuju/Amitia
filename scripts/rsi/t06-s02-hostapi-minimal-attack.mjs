import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { checkAbsent, checkGuards, guardRows, runCard, sourceHash } from './lib/t-series.mjs'

export const EXIT_HOSTAPI_MINIMAL_ATTACK = 227

const GATEWAY = 'backend/internal/extension/kernel/host_api/gateway.go'
const SCOPES = 'backend/internal/extension/kernel/host_api/scope_adapter.go'
const TYPES = 'backend/internal/extension/kernel/host_api/types.go'

export const SOURCE_GUARDS = [
  {
    file: GATEWAY,
    patterns: [
      'route, ok := g.findRoute(request.Method, request.Version)',
      'fmt.Sprintf("method %s v%d not found", request.Method, request.Version)',
      'Code:    ErrorCodeMethodNotFound,',
      'if version == 0 {'
    ],
    why: '未注册方法与不存在的版本在路由解析阶段即拒绝，错误只点名方法与版本'
  },
  {
    file: GATEWAY,
    patterns: [
      'if g.scopeCheck == nil {',
      'targetChecker, ok := g.scopeCheck.(TargetScopeChecker)',
      '"host_api: target scope snapshot %s requires a target scope checker (fail closed)"',
      'Code:    ErrorCodeScopeDenied,'
    ],
    why: '跨 Scope 调用无检查器时 fail closed，拒绝分类为 scope_denied'
  },
  {
    file: SCOPES,
    patterns: [
      'func (c *ManagerScopeChecker) CheckTarget(',
      'if snap.ExtensionID != "" && snap.ExtensionID != extID {',
      '"%w: snapshot extension %s does not match caller %s"',
      'if identity.Generation > 0 && snap.Generation != identity.Generation {'
    ],
    why: '快照必须属于调用方扩展与同一代，跨扩展/陈旧代次直接拒绝并保留原始原因'
  },
  {
    file: TYPES,
    patterns: [
      'ErrorCodeMethodNotFound            = "method_not_found"',
      'ErrorCodeVersionUnsupported        = "version_unsupported"',
      'ErrorCodeScopeDenied               = "scope_denied"'
    ],
    why: '未注册方法、版本不匹配、越界 Scope 三类拒绝在契约里必须可区分'
  }
]

export const ABSENT_GUARDS = [
  {
    file: GATEWAY,
    patterns: ['string(request.Input)'],
    why: '禁止把请求输入原样写入错误消息（会带出 token/secret）'
  },
  {
    file: GATEWAY,
    patterns: ['fmt.Sprintf("%v", request)'],
    why: '禁止整体打印请求结构（含输入与凭证）'
  },
  {
    file: SCOPES,
    patterns: ['if snap.ExtensionID != "" && snap.ExtensionID != extID {\n\t\treturn nil'],
    why: '禁止放过跨扩展的 Scope 快照'
  }
]

export const EVIDENCE_ROWS = [
  '未注册方法在 findRoute 阶段被拒，返回 failed/method_not_found 并点名方法与版本',
  '路由按 方法+版本 精确匹配，请求版本不存在时同样落到 not found 分支',
  '错误消息只拼 method 与 version，不拼入 request.Input，token 不会出现在拒绝文案里',
  '版本不匹配当前归类为 method_not_found，ErrorCodeVersionUnsupported 定义了但 Call 未使用（已记为审计发现）',
  'Scope 检查器缺失时 fail closed 返回 scope_denied',
  '目标 Scope 请求需要 TargetScopeChecker，缺失时报 requires a target scope checker',
  'ManagerScopeChecker 校验快照 ExtensionID 与调用方一致，跨扩展快照被拒',
  'ManagerScopeChecker 校验快照 Generation 与调用方一致，陈旧代次被拒',
  '拒绝原因保留 "does not match caller" 原文，调用方可直接定位越界维度',
  '把输入写入错误、整体打印请求、放过跨扩展快照三处禁止项在源码中缺席'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function rejectionShape(root) {
  const gateway = readFileSync(resolve(root, GATEWAY), 'utf8')
  const scopes = readFileSync(resolve(root, SCOPES), 'utf8')
  return {
    methodNotFound: gateway.includes('Code:    ErrorCodeMethodNotFound,'),
    versionUnsupportedUnused: !gateway.includes('ErrorCodeVersionUnsupported'),
    methodOnlyMessage: gateway.includes('fmt.Sprintf("method %s v%d not found", request.Method, request.Version)'),
    inputEcho: gateway.includes('string(request.Input)') || gateway.includes('fmt.Sprintf("%v", request)'),
    extensionIdentityGuard: scopes.includes('if snap.ExtensionID != "" && snap.ExtensionID != extID {'),
    generationGuard: scopes.includes('if identity.Generation > 0 && snap.Generation != identity.Generation {'),
    targetCheckerRequired: gateway.includes('"host_api: target scope snapshot %s requires a target scope checker (fail closed)"')
  }
}

export function runGoMinimalAttackTests(root) {
  const run = spawnSync(
    'go',
    ['test', '-tags', 'rsi_trust', './internal/extension/kernel/host_api', '-run', 'TestRSIHostAPIMinimal', '-count=1'],
    { cwd: resolve(root, 'backend'), encoding: 'utf8' }
  )
  return { status: run.status, output: `${run.stdout ?? ''}${run.stderr ?? ''}` }
}

function evaluate({ root }) {
  const problems = validateSource(root)
  const shape = rejectionShape(root)
  if (!shape.methodNotFound) problems.push('未注册方法未归类为 method_not_found')
  if (!shape.methodOnlyMessage) problems.push('未注册方法错误消息必须只含方法与版本')
  if (shape.inputEcho) problems.push('错误路径出现请求输入回显')
  if (!shape.extensionIdentityGuard) problems.push('Scope 快照缺少扩展身份一致性校验')
  if (!shape.generationGuard) problems.push('Scope 快照缺少代次一致性校验')
  if (!shape.targetCheckerRequired) problems.push('目标 Scope 缺少检查器时未 fail closed')
  const go = runGoMinimalAttackTests(root)
  if (go.status !== 0) problems.push(`go test -tags rsi_trust 最小授权攻击用例失败：\n${go.output}`)

  const checks = [
    { id: 'source-guards', ok: !problems.some((item) => item.startsWith('backend/') && item.includes('缺少')), detail: `${SOURCE_GUARDS.length} 组锚点全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'method-not-found', ok: shape.methodNotFound, detail: '未注册方法 failed/method_not_found' },
    { id: 'version-mismatch-classified', ok: shape.methodOnlyMessage && shape.versionUnsupportedUnused, detail: '版本不匹配归入 method_not_found，ErrorCodeVersionUnsupported 未被 Call 使用（已记为审计发现）' },
    { id: 'no-input-echo', ok: !shape.inputEcho, detail: '错误路径不回显 request.Input，token 不外泄' },
    { id: 'cross-scope-identity', ok: shape.extensionIdentityGuard && shape.generationGuard, detail: '快照扩展身份与代次双重校验' },
    { id: 'target-checker-fail-closed', ok: shape.targetCheckerRequired, detail: '目标 Scope 无检查器即 scope_denied' },
    { id: 'go-minimal-attack', ok: go.status === 0, detail: go.status === 0 ? 'TestRSIHostAPIMinimal* 全过（含 token 不泄露断言）' : go.output.trim() }
  ]

  return {
    sourceHash: sourceHash(root, [GATEWAY, SCOPES, TYPES]),
    command: `node scripts/rsi/t06-s02-hostapi-minimal-attack.mjs && cd backend && go test -tags rsi_trust ./internal/extension/kernel/host_api -run TestRSIHostAPIMinimal -count=1`,
    checks,
    rows: guardRows(SOURCE_GUARDS),
    problems
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard('T06-S02', evaluate)
}

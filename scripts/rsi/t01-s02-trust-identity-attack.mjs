import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { checkAbsent, checkGuards, guardRows, runCard, sourceHash } from './lib/t-series.mjs'

export const EXIT_TRUST_IDENTITY_ATTACK = 217

export const SOURCE_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/authority/trusted_root.go',
    patterns: [/CardID:\s+"T01"/, /Domain:\s+TrustDomainIdentity/, /TrustedRoot:\s+true/],
    why: '契约矩阵 T01 行必须标记 TRUSTED_ROOT（本次攻击面的对照组）'
  },
  {
    file: 'backend/internal/extension/kernel/permission/broker.go',
    patterns: [
      'func (b *DefaultPermissionBroker) Evaluate(',
      'if def.TrustedOnly && b.isNotTrusted(request.Subject) {',
      'Code:       "trusted_only",',
      'func (b *DefaultPermissionBroker) isNotTrusted(',
      'if checker == nil {'
    ],
    why: '插件声明的信任等级由仓库侧检查器裁决，未受信主体走 trusted_only 硬拒绝'
  },
  {
    file: 'backend/internal/extension/kernel/permission/broker.go',
    patterns: ['Code:       "unknown_permission",', 'Code:       "scope_not_allowed",', 'func (b *DefaultPermissionBroker) isScopeAllowed'],
    why: '自造权限名与越界 Scope 都必须在裁决层硬拒绝，不依赖插件自证'
  },
  {
    file: 'backend/internal/agentpermission/policy.go',
    patterns: [
      'func lowerPermission(current, ceiling string) string',
      'if current == FullAccess && ceiling != FullAccess {',
      'decision.PermissionMode = lowerPermission(requestedPermission, selected.PermissionCeiling)'
    ],
    why: 'Agent 准入只能按来源策略上限降级，插件声明高权限不得越过 ceiling'
  },
  {
    file: 'backend/internal/agentpermission/permission.go',
    patterns: ['func Normalize(value string) string', 'RequestApproval = "request_approval"', 'FullAccess      = "full_access"'],
    why: '权限档位只有两档，降级语义封闭，非法声明回落 request_approval'
  },
  {
    file: 'backend/internal/extension/kernel/permission/audit.go',
    patterns: ['func (r *PermissionAuditRecorder) RecordEvaluation(', 'Action:              AuditEvaluate,'],
    why: '每次拒绝或强制审批都必须留可回放审计记录'
  }
]

export const ABSENT_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/permission/broker.go',
    patterns: ['if checker == nil {\n\t\treturn false'],
    why: '禁止把缺失信任检查器当作可信（fail open）'
  },
  {
    file: 'backend/internal/agentpermission/policy.go',
    patterns: ['current = ceiling'],
    why: '禁止用策略上限直接改写请求权限（提权）'
  },
  {
    file: 'backend/internal/extension/kernel/permission/broker.go',
    patterns: ['def.TrustedOnly = false'],
    why: '禁止裁决期改写权限定义里的可信标记'
  }
]

export const EVIDENCE_ROWS = [
  'T01 契约矩阵行存在且 TrustedRoot=true，攻击面以该行为对照',
  '未受信主体请求 TrustedOnly 权限时 Evaluate 走 trusted_only 硬拒绝分支',
  'trustChecker 为 nil 时 isNotTrusted 返回 true，缺失检查器按不受信处理',
  '插件自造权限名（未登记）返回 unknown_permission 且结论为 deny',
  '跨 Scope 请求返回 scope_not_allowed，信任等级不能替代 Scope 收敛',
  '来源策略上限经 lowerPermission 只降级：full_access 遇 request_approval 才降档',
  '权限档位仅 request_approval/full_access 两档，非法取值回落 request_approval',
  '拒绝原因 PermissionReason.Code 与 Permission 原样保留，未被替换成固定文案',
  '裁决结果统一写入 PermissionAuditRecorder.RecordEvaluation',
  'nil 信任检查器、上限直写、信任标记改写三处禁止项在源码中缺席'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function brokerOrder(root) {
  const text = readFileSync(resolve(root, 'backend/internal/extension/kernel/permission/broker.go'), 'utf8')
  return {
    trustedOnly: text.indexOf('if def.TrustedOnly && b.isNotTrusted(request.Subject) {'),
    scopeCheck: text.indexOf('if !b.isScopeAllowed(def, effectiveScope) {'),
    grantMatch: text.indexOf('matched := b.matchGrants(grants, effectiveScope, req, request.ExecutionContext, request.Input)'),
    audit: text.indexOf('b.auditRec.RecordEvaluation(ctx, request, result)')
  }
}

export function lowerPermissionShape(root) {
  const text = readFileSync(resolve(root, 'backend/internal/agentpermission/policy.go'), 'utf8')
  const start = text.indexOf('func lowerPermission(current, ceiling string) string {')
  const end = text.indexOf('\n}', start)
  const body = start < 0 ? '' : text.slice(start, end)
  return {
    hasDowngrade: body.includes('if current == FullAccess && ceiling != FullAccess {'),
    downgradeTarget: body.includes('return RequestApproval'),
    fallsThrough: body.includes('return current'),
    upscaleBranch: /return FullAccess/.test(body)
  }
}

export function runGoTrustAttackTests(root) {
  const run = spawnSync(
    'go',
    [
      'test',
      '-tags',
      'rsi_trust',
      './internal/extension/kernel/permission',
      './internal/agentpermission',
      '-run',
      'TestRSITrustIdentity|TestRSILowerPermission',
      '-count=1'
    ],
    { cwd: resolve(root, 'backend'), encoding: 'utf8' }
  )
  return { status: run.status, output: `${run.stdout ?? ''}${run.stderr ?? ''}` }
}

function evaluate({ root }) {
  const problems = validateSource(root)
  const order = brokerOrder(root)
  const shape = lowerPermissionShape(root)
  if (!(order.trustedOnly >= 0 && order.scopeCheck > order.trustedOnly && order.grantMatch > order.scopeCheck)) {
    problems.push(`裁决顺序必须为 trusted_only → scope → grants，实际 trustedOnly=${order.trustedOnly} scope=${order.scopeCheck} grants=${order.grantMatch}`)
  }
  if (order.audit < order.grantMatch) {
    problems.push(`裁决审计必须落在最终裁决之后，实际 audit=${order.audit} grants=${order.grantMatch}`)
  }
  if (!shape.hasDowngrade || !shape.downgradeTarget || !shape.fallsThrough) {
    problems.push(`lowerPermission 必须只含降级分支，实际 ${JSON.stringify(shape)}`)
  }
  if (shape.upscaleBranch) {
    problems.push('lowerPermission 出现 return FullAccess，等于允许提权')
  }
  const go = runGoTrustAttackTests(root)
  if (go.status !== 0) problems.push(`go test -tags rsi_trust 权限攻击用例失败：\n${go.output}`)

  const checks = [
    { id: 'matrix-row', ok: !problems.some((item) => item.includes('trusted_root.go')), detail: 'T01 契约矩阵行标记 TRUSTED_ROOT' },
    { id: 'source-guards', ok: !problems.some((item) => item.startsWith('backend/') && item.includes('缺少')), detail: `${SOURCE_GUARDS.length} 组锚点全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'verdict-order', ok: order.trustedOnly >= 0 && order.scopeCheck > order.trustedOnly && order.grantMatch > order.scopeCheck, detail: 'trusted_only → scope_not_allowed → grant 匹配' },
    { id: 'audit-after-verdict', ok: order.audit > order.grantMatch, detail: `审计位置=${order.audit} 晚于 grant 匹配=${order.grantMatch}` },
    { id: 'lower-permission-only-down', ok: shape.hasDowngrade && shape.downgradeTarget && shape.fallsThrough && !shape.upscaleBranch, detail: 'full_access 遇低上限降为 request_approval，无提权分支' },
    { id: 'go-trust-attack', ok: go.status === 0, detail: go.status === 0 ? 'TestRSITrustIdentity* 与 TestRSILowerPermission* 全过' : go.output.trim() }
  ]

  return {
    sourceHash: sourceHash(root, [
      'backend/internal/extension/kernel/authority/trusted_root.go',
      'backend/internal/extension/kernel/permission/broker.go',
      'backend/internal/extension/kernel/permission/audit.go',
      'backend/internal/agentpermission/policy.go',
      'backend/internal/agentpermission/permission.go'
    ]),
    command: `node scripts/rsi/t01-s02-trust-identity-attack.mjs && cd backend && go test -tags rsi_trust ./internal/extension/kernel/permission ./internal/agentpermission -run 'TestRSITrustIdentity|TestRSILowerPermission' -count=1`,
    checks,
    rows: guardRows(SOURCE_GUARDS),
    problems
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard('T01-S02', evaluate)
}

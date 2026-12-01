import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { checkAbsent, checkGuards, guardRows, runCard, sourceHash } from './lib/t-series.mjs'

export const EXIT_AUDIT_CHAIN_ATTACK = 219

const GATEWAY = 'backend/internal/extension/kernel/host_api/gateway.go'
const TYPES = 'backend/internal/extension/kernel/host_api/types.go'
const ADAPTER = 'backend/internal/extension/kernel/host_api/permission_adapter.go'
const REPOSITORY = 'backend/internal/securityaudit/repository.go'

export const SOURCE_GUARDS = [
  {
    file: GATEWAY,
    patterns: [
      'func (g *DefaultGateway) Call(ctx context.Context, request CallRequest) CallResult {',
      'if err := g.recordCallStart(ctx, request); err != nil {',
      '"host_api: audit write failed (fail closed for side-effect route): " + err.Error(),'
    ],
    why: '注入失败的审计 sink 后，写副作用路由必须 fail closed 且把 sink 原始错误拼接回传'
  },
  {
    file: GATEWAY,
    patterns: [
      'func (g *DefaultGateway) recordAudit(ctx context.Context, request CallRequest, result CallResult) {',
      'w.RecordCall(ctx, request, result)',
      'Message: err.Error(),'
    ],
    why: '拒绝结论必须写入审计，且拒绝原因取底层 err.Error() 原文'
  },
  {
    file: ADAPTER,
    patterns: ['return fmt.Errorf("%w: decision=%s missing=%d reasons=%v", ErrPermissionDenied, result.Decision, len(result.Missing), result.Reasons)'],
    why: '权限适配层把裁决 decision/missing/reasons 原文带出，不压缩成单句'
  },
  {
    file: TYPES,
    patterns: ['func (e *Error) Unwrap() error {', 'case ErrorCodePermissionDenied:', 'return ErrPermissionDenied'],
    why: '错误链可被 errors.Is 还原到哨兵错误，调用方不会丢失拒绝类别'
  },
  {
    file: REPOSITORY,
    patterns: ['func (r *Repository) Insert(event *AuditEvent) error {', 'return r.db.Create(event).Error'],
    why: '仓储写入直接把 gorm 底层错误返回，不做品类包装或吞掉'
  }
]

export const ABSENT_GUARDS = [
  {
    file: GATEWAY,
    patterns: ['Message: "host_api: audit write failed",'],
    why: '禁止把审计失败换成不带原文的固定文案'
  },
  {
    file: REPOSITORY,
    patterns: ['errors.New('],
    why: '审计仓储不得用固定文案覆盖底层错误'
  },
  {
    file: GATEWAY,
    patterns: ['_ = g.recordCallStart', '_ = w.RecordCall'],
    why: '禁止用空白标识符吞掉审计写入错误'
  }
]

export const EVIDENCE_ROWS = [
  '注入返回错误的 AuditWriter 后，写副作用路由返回 rejected/host_unavailable',
  '返回文案以 " + err.Error()" 拼接，sink 原始错误逐字出现在结果里',
  '注入失败与 nil 权限检查器共存时，审计失败先于权限判定触发（审计前置）',
  '拒绝结论本身也会经 recordAudit 落库，sink 能观察到 StatusRejected 记录',
  '权限检查器未接时返回 permission_denied，文案保留 fail closed 原文',
  'Scope 拒绝同样先落审计再返回，且 errors.Is 可还原 ErrScopeDenied',
  '权限适配层把 decision/missing/reasons 原文带出，便于定位被拒权限',
  'Error.Unwrap 把 permission_denied 映射回 ErrPermissionDenied 哨兵',
  'securityaudit.Repository.Insert 原样返回 gorm 错误，不做文案替换',
  '按固定文案替换审计错误、用 errors.New 覆盖仓储错误、用 _ 吞错三处禁止项缺席',
  '未装配 AuditWriter 时网关不拦截也不留审计（已知边界，未做 fail closed）'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function passthroughShape(root) {
  const gateway = readFileSync(resolve(root, GATEWAY), 'utf8')
  return {
    auditFailClosedConcat: gateway.includes('"host_api: audit write failed (fail closed for side-effect route): " + err.Error()'),
    permissionNotWired: gateway.includes('"host_api: permission checker not wired (fail closed)"'),
    scopeNotWired: gateway.includes('"host_api: scope checker not wired (fail closed)"'),
    permissionErrPassthrough: gateway.includes('Code:    ErrorCodePermissionDenied,\n\t\t\t\tMessage: err.Error(),'),
    auditRecordOnEveryReject: (gateway.match(/g\.recordAudit\(ctx, request, result\)/g) ?? []).length
  }
}

export function runGoAuditAttackTests(root) {
  const run = spawnSync(
    'go',
    ['test', '-tags', 'rsi_trust', './internal/extension/kernel/host_api', './internal/securityaudit', '-run', 'TestRSIAuditChain', '-count=1'],
    { cwd: resolve(root, 'backend'), encoding: 'utf8' }
  )
  return { status: run.status, output: `${run.stdout ?? ''}${run.stderr ?? ''}` }
}

function evaluate({ root }) {
  const problems = validateSource(root)
  const shape = passthroughShape(root)
  if (!shape.auditFailClosedConcat) problems.push('审计失败的 fail-closed 文案必须拼接 err.Error() 原文')
  if (!shape.permissionNotWired) problems.push('权限检查未接的 fail-closed 文案缺失')
  if (!shape.permissionErrPassthrough) problems.push('权限拒绝未使用 err.Error() 原文透传')
  if (shape.auditRecordOnEveryReject < 9) problems.push(`拒绝路径审计写入点不足，实际 ${shape.auditRecordOnEveryReject}`)
  const go = runGoAuditAttackTests(root)
  if (go.status !== 0) problems.push(`go test -tags rsi_trust 审计攻击用例失败：\n${go.output}`)

  const checks = [
    { id: 'source-guards', ok: !problems.some((item) => item.startsWith('backend/') && item.includes('缺少')), detail: `${SOURCE_GUARDS.length} 组锚点全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'audit-fail-closed-text', ok: shape.auditFailClosedConcat, detail: 'fail-closed 文案以 err.Error() 拼接原始错误' },
    { id: 'permission-fail-closed-text', ok: shape.permissionNotWired, detail: '权限检查未接返回 permission_denied 并标注 fail closed' },
    { id: 'permission-error-passthrough', ok: shape.permissionErrPassthrough, detail: '权限拒绝 Message 取 err.Error() 原文' },
    { id: 'audit-record-on-reject', ok: shape.auditRecordOnEveryReject >= 9, detail: `拒绝路径 recordAudit 调用点=${shape.auditRecordOnEveryReject}` },
    { id: 'go-audit-attack', ok: go.status === 0, detail: go.status === 0 ? 'TestRSIAuditChain* 全过（含原错逐字透传断言）' : go.output.trim() }
  ]

  return {
    sourceHash: sourceHash(root, [GATEWAY, TYPES, ADAPTER, REPOSITORY]),
    command: `node scripts/rsi/t02-s02-audit-chain-attack.mjs && cd backend && go test -tags rsi_trust ./internal/extension/kernel/host_api ./internal/securityaudit -run TestRSIAuditChain -count=1`,
    checks,
    rows: guardRows(SOURCE_GUARDS),
    problems
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard('T02-S02', evaluate)
}

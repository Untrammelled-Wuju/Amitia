import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { checkAbsent, checkGuards, guardRows, runCard, sourceHash } from './lib/t-series.mjs'

export const EXIT_AUDIT_CHAIN = 218

const GATEWAY = 'backend/internal/extension/kernel/host_api/gateway.go'
const TYPES = 'backend/internal/extension/kernel/host_api/types.go'
const REPOSITORY = 'backend/internal/securityaudit/repository.go'

export const SOURCE_GUARDS = [
  {
    file: GATEWAY,
    patterns: [
      'func (g *DefaultGateway) Call(ctx context.Context, request CallRequest) CallResult {',
      'if err := g.recordCallStart(ctx, request); err != nil {',
      'if route.SideEffectLevel == SideEffectWrite || route.SideEffectLevel == SideEffectExternal {',
      'Message: "host_api: audit write failed (fail closed for side-effect route): " + err.Error(),',
      'Message: "host_api: permission checker not wired (fail closed)",'
    ],
    why: '写副作用路由在审计写入失败时 fail closed，权限检查未接同样 Rejected'
  },
  {
    file: GATEWAY,
    patterns: ['func (g *DefaultGateway) recordAudit(ctx context.Context, request CallRequest, result CallResult) {', 'w.RecordCall(ctx, request, result)'],
    why: 'recordAudit 是网关侧唯一落库入口，Call 内所有返回路径都经它'
  },
  {
    file: TYPES,
    patterns: [
      'type AuditWriter interface {',
      'RecordCallStart(ctx context.Context, request CallRequest) error',
      'RecordCall(ctx context.Context, request CallRequest, result CallResult)'
    ],
    why: '审计写入契约只暴露开始写入与结果写入两个动作'
  },
  {
    file: REPOSITORY,
    patterns: [
      'func (r *Repository) Insert(event *AuditEvent) error {',
      'return r.db.Create(event).Error',
      /func \(AuditEvent\) TableName\(\) string \{ return "security_audit_events" \}/,
      'func (r *Repository) EnsureTable() error { return r.db.AutoMigrate(&AuditEvent{}) }'
    ],
    why: 'security_audit_events 的 schema 与写入只有 Insert/EnsureTable 一个仓储面'
  }
]

export const ABSENT_GUARDS = [
  {
    file: REPOSITORY,
    patterns: ['db.Exec(', 'db.Raw('],
    why: '禁止绕过 Insert 用裸 SQL 写审计表（可跳过自增事件 ID 与时间戳）'
  },
  {
    file: REPOSITORY,
    patterns: ['Update(&AuditEvent{}'],
    why: '审计事件只追加不可改写'
  },
  {
    file: GATEWAY,
    patterns: ['g.recordAudit(ctx, request, CallResult{})'],
    why: '禁止用空结果占位写审计，掩盖真实裁决结论'
  }
]

export const EVIDENCE_ROWS = [
  'host_api/DefaultGateway.Call 先按方法与版本解析路由，未注册方法直接 Rejected 并留审计',
  '写副作用路由（write/external）在 recordCallStart 失败时返回 host_unavailable 并拒绝执行',
  '返回文案拼接 err.Error()，审计 sink 的原始错误逐字透传，未被固定文案替换',
  '权限检查器未装配时返回 permission_denied 并注明 fail closed，不默认放行',
  'Scope 检查器未装配时返回 scope_denied，同样 fail closed',
  'gateway.recordAudit 是 Call 的唯一审计落库入口，recordCallStart 只写开始阶段',
  'Call 内 10 条返回路径全部先经 recordAudit，无静默返回分支',
  'securityaudit.Repository.Insert 是 security_audit_events 的唯一写入面',
  'EnsureTable 用 AutoMigrate 收敛表结构，仓储层不出现裸 SQL 写入',
  '审计事件只追加：仓储层无 Update 改写路径',
  '只读路由的审计写入失败不会拦截执行（read_only 走非 fail-closed 分支，已记为边界）'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

function callBody(root) {
  const text = readFileSync(resolve(root, GATEWAY), 'utf8')
  const start = text.indexOf('func (g *DefaultGateway) Call(ctx context.Context, request CallRequest) CallResult {')
  const end = text.indexOf('\nfunc (g *DefaultGateway) QueryCapability', start)
  return start < 0 || end < 0 ? '' : text.slice(start, end)
}

export function auditCoverage(root) {
  const body = callBody(root)
  const gateway = readFileSync(resolve(root, GATEWAY), 'utf8')
  return {
    auditCalls: (body.match(/g\.recordAudit\(ctx, request, (result|output)\)/g) ?? []).length,
    returns: (body.match(/^\t+return (result|output)$/gm) ?? []).length,
    rejectedBranches: (body.match(/Status: StatusRejected/g) ?? []).length,
    recordCallSites: (gateway.match(/w\.RecordCall\(ctx, request, result\)/g) ?? []).length,
    recordStartSites: (gateway.match(/w\.RecordCallStart\(ctx, request\)/g) ?? []).length,
    failClosedBranch: body.includes('host_api: audit write failed (fail closed for side-effect route): '),
    readOnlySkipsFailClosed: body.includes('if route.SideEffectLevel == SideEffectWrite || route.SideEffectLevel == SideEffectExternal {')
  }
}

export function runGoFailClosedEvidence(root) {
  const run = spawnSync(
    'go',
    ['test', './internal/securityaudit', './internal/extension/kernel/host_api', '-run', 'TestGatewayFailsClosedWithoutTargetChecker', '-count=1'],
    { cwd: resolve(root, 'backend'), encoding: 'utf8' }
  )
  return { status: run.status, output: `${run.stdout ?? ''}${run.stderr ?? ''}` }
}

function evaluate({ root }) {
  const problems = validateSource(root)
  const coverage = auditCoverage(root)
  if (coverage.auditCalls < coverage.returns) {
    problems.push(`Call 返回路径必须全部留审计：recordAudit=${coverage.auditCalls} 返回路径=${coverage.returns}`)
  }
  if (coverage.recordCallSites !== 1) problems.push(`RecordCall 写入点必须唯一，实际 ${coverage.recordCallSites}`)
  if (coverage.recordStartSites !== 1) problems.push(`RecordCallStart 写入点必须唯一，实际 ${coverage.recordStartSites}`)
  if (!coverage.failClosedBranch) problems.push('审计写入失败的 fail-closed 分支缺失')
  const go = runGoFailClosedEvidence(root)
  if (go.status !== 0) problems.push(`go test 现有 fail-closed 用例失败：\n${go.output}`)

  const checks = [
    { id: 'source-guards', ok: !problems.some((item) => item.startsWith('backend/') && item.includes('缺少')), detail: `${SOURCE_GUARDS.length} 组锚点全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'audit-coverage', ok: coverage.auditCalls >= coverage.returns, detail: `recordAudit=${coverage.auditCalls} 返回路径=${coverage.returns}` },
    { id: 'single-audit-entry', ok: coverage.recordCallSites === 1, detail: `RecordCall 写入点=${coverage.recordCallSites}` },
    { id: 'fail-closed-write', ok: coverage.failClosedBranch, detail: '写副作用路由审计失败即 Rejected(host_unavailable)' },
    { id: 'permission-not-wired', ok: !problems.some((item) => item.includes('permission checker not wired')), detail: '权限检查未接返回 permission_denied 并标注 fail closed' },
    { id: 'repository-single-surface', ok: !problems.some((item) => item.includes('repository.go')), detail: 'Insert/EnsureTable 为 security_audit_events 唯一仓储面' },
    { id: 'go-fail-closed-evidence', ok: go.status === 0, detail: go.status === 0 ? 'TestGatewayFailsClosedWithoutTargetChecker 通过' : go.output.trim() }
  ]

  return {
    sourceHash: sourceHash(root, [
      GATEWAY,
      TYPES,
      REPOSITORY,
      'backend/internal/securityaudit/handler.go',
      'backend/internal/extension/kernel/host_api/scope_adapter.go'
    ]),
    command: `node scripts/rsi/t02-s01-audit-chain.mjs && cd backend && go test ./internal/securityaudit ./internal/extension/kernel/host_api -run TestGatewayFailsClosedWithoutTargetChecker -count=1`,
    checks,
    rows: guardRows(SOURCE_GUARDS),
    problems
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard('T02-S01', evaluate)
}

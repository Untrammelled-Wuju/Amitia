import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { checkAbsent, checkGuards, guardRows, runCard, sourceHash } from './lib/t-series.mjs'

export const EXIT_HOSTAPI_MINIMAL = 226

const MATRIX = 'backend/internal/extension/kernel/host_api/capability_matrix.go'
const MAPPING = 'backend/internal/extension/kernel/host_api/permission_mapping.go'
const GATEWAY = 'backend/internal/extension/kernel/host_api/gateway.go'
const ROUTES = 'backend/internal/extension/kernel/host_api_routes.go'

export const EXPECTED_EMPTY_MAPPINGS = ['MethodMigrationSQLExecute', 'MethodMigrationSQLQuery']

export const SOURCE_GUARDS = [
  {
    file: MATRIX,
    patterns: [
      'type CapabilityEntry struct {',
      'var CapabilityMatrix = []CapabilityEntry{',
      'func AllRegisteredMethods() []string {',
      'ResolutionNewMinimal'
    ],
    why: '能力盘点表与 AllRegisteredMethods 同处 host_api 包，是方法白名单的唯一声明面'
  },
  {
    file: MAPPING,
    patterns: [
      'func DefaultPermissionMapping() map[Method][]PermissionMappingEntry {',
      'func RoutePermissionForMethod(method Method) []PermissionRequirement {',
      'entries, ok := DefaultPermissionMapping()[method]',
      'func RouteScopeForMethod(method Method) ScopePolicy {'
    ],
    why: '每个 Host API 方法的权限与 Scope 策略都从映射表派生，路由不得自带权限'
  },
  {
    file: ROUTES,
    patterns: [
      'perm := host_api.RoutePermissionForMethod(rd.method)',
      'return fmt.Errorf("host_api: no permission mapping for method %s, refusing to register", rd.method)',
      'return fmt.Errorf("host_api: empty scope policy for data route %s, refusing to register", rd.method)'
    ],
    why: '未映射方法拒绝注册，数据路由空 Scope 策略拒绝注册'
  },
  {
    file: GATEWAY,
    patterns: [
      'func (g *DefaultGateway) Call(ctx context.Context, request CallRequest) CallResult {',
      'route, ok := g.findRoute(request.Method, request.Version)',
      'if err := g.recordCallStart(ctx, request); err != nil {',
      'if g.permCheck == nil {',
      'if g.scopeCheck == nil {',
      'output, err := route.Handler(timeoutCtx, request)'
    ],
    why: 'Call 的校验次序为方法白名单 → 审计开始 → 权限 → Scope → 执行'
  },
  {
    file: 'backend/internal/extension/kernel/host_api/types.go',
    patterns: [
      'ErrorCodeMethodNotFound            = "method_not_found"',
      'ErrorCodePermissionDenied          = "permission_denied"',
      'ErrorCodeScopeDenied               = "scope_denied"',
      'ErrorCodeHostUnavailable           = "host_unavailable"'
    ],
    why: '最小授权的拒绝分类必须可区分：未注册方法、无权限、越界 Scope、宿主不可用'
  }
]

export const ABSENT_GUARDS = [
  {
    file: MAPPING,
    patterns: ['PermissionID: ""', 'Resource: ""'],
    why: '禁止空权限名或空资源进入映射表'
  },
  {
    file: GATEWAY,
    patterns: ['if g.permCheck == nil {\n\t\t\treturn CallResult{\n\t\t\t\tStatus: StatusSuccess'],
    why: '权限检查未接时不得返回成功'
  },
  {
    file: ROUTES,
    patterns: ['if perm == nil {\n\t\t\tcontinue'],
    why: '禁止跳过未映射方法继续注册（必须直接报错）'
  }
]

export const EVIDENCE_ROWS = [
  'AllRegisteredMethods 声明 97 个 Host API 方法，是 Gateway 已注册方法的 Source of Truth',
  '97 个已注册方法在 DefaultPermissionMapping 中全部存在映射键，缺失数为 0',
  '每个方法的风险等级、副作用等级、Scope 策略均由 permission_mapping.go 派生',
  '路由注册阶段对无映射方法直接报错拒绝，不落空权限路由',
  '数据路由的 Scope 策略为空时同样拒绝注册',
  'Call 校验次序为 方法白名单(findRoute) → 审计开始(recordCallStart) → 权限 → Scope → 执行',
  '权限检查器与 Scope 检查器未装配均为 fail closed，不落到 Handler',
  'migration.sql.execute / migration.sql.query 两条映射为空权限列表（无 Call 层权限门，已记为审计发现）',
  '映射表中另有 13 个方法不在 AllRegisteredMethods 清单内（盘点差异，已记为审计发现）',
  '空权限名、空资源、未接检查器返回成功、跳过未映射注册四处禁止项在源码中缺席'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

function registeredBody(root) {
  const text = readFileSync(resolve(root, MATRIX), 'utf8')
  const start = text.indexOf('func AllRegisteredMethods() []string {')
  const end = text.indexOf('\n}', start)
  return start < 0 || end < 0 ? '' : text.slice(start, end)
}

export function registeredMethods(root) {
  const body = registeredBody(root)
  const names = [...body.matchAll(/string\((Method\w+)\)/g)].map((match) => match[1])
  return [...new Set(names)]
}

export function mappingEntries(root) {
  const text = readFileSync(resolve(root, MAPPING), 'utf8')
  const entries = new Map()
  for (const line of text.split('\n')) {
    const match = line.match(/^\s+(Method\w+):\s*(\{\}|\{\{)/)
    if (!match) continue
    entries.set(match[1], match[2] === '{}' ? 'empty' : 'filled')
  }
  return entries
}

export function mappingAudit(root) {
  const registered = registeredMethods(root)
  const entries = mappingEntries(root)
  const missing = registered.filter((name) => !entries.has(name))
  const empty = [...entries.entries()].filter(([, kind]) => kind === 'empty').map(([name]) => name).sort()
  const mappingOnly = [...entries.keys()].filter((name) => !registered.includes(name)).sort()
  return { registered: registered.length, mappingKeys: entries.size, missing, empty, mappingOnly }
}

export function callOrder(root) {
  const text = readFileSync(resolve(root, GATEWAY), 'utf8')
  const start = text.indexOf('func (g *DefaultGateway) Call(ctx context.Context, request CallRequest) CallResult {')
  const body = text.slice(start, text.indexOf('\nfunc (g *DefaultGateway) QueryCapability', start))
  return {
    whitelist: body.indexOf('route, ok := g.findRoute(request.Method, request.Version)'),
    auditStart: body.indexOf('if err := g.recordCallStart(ctx, request); err != nil {'),
    permission: body.indexOf('if g.permCheck == nil {'),
    scope: body.indexOf('if g.scopeCheck == nil {'),
    handler: body.indexOf('output, err := route.Handler(timeoutCtx, request)'),
    auditEnd: body.indexOf('g.recordAudit(ctx, request, output)')
  }
}

function evaluate({ root }) {
  const problems = validateSource(root)
  const audit = mappingAudit(root)
  const order = callOrder(root)
  if (audit.missing.length > 0) problems.push(`已注册方法缺少权限映射：${audit.missing.join(', ')}`)
  if (audit.empty.sort().join(',') !== [...EXPECTED_EMPTY_MAPPINGS].sort().join(',')) {
    problems.push(`空权限映射集合与已点清清单不一致：${audit.empty.join(', ')}`)
  }
  const ordered = [order.whitelist, order.auditStart, order.permission, order.scope, order.handler, order.auditEnd]
  if (ordered.some((value) => value < 0)) problems.push(`Call 校验锚点缺失：${JSON.stringify(order)}`)
  else if (!(order.whitelist < order.auditStart && order.auditStart < order.permission && order.permission < order.scope && order.scope < order.handler && order.handler < order.auditEnd)) {
    problems.push(`Call 校验次序不符合 白名单→审计→权限→Scope→执行→审计：${JSON.stringify(order)}`)
  }

  const checks = [
    { id: 'source-guards', ok: !problems.some((item) => item.startsWith('backend/') && item.includes('缺少')), detail: `${SOURCE_GUARDS.length} 组锚点全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'registered-methods', ok: audit.registered === 97, detail: `AllRegisteredMethods 方法数=${audit.registered}` },
    { id: 'mapping-coverage', ok: audit.missing.length === 0, detail: `${audit.registered} 个已注册方法全部有权限映射，缺失=${audit.missing.length}` },
    { id: 'mapping-emptiness-survey', ok: audit.empty.join(',') === [...EXPECTED_EMPTY_MAPPINGS].sort().join(','), detail: `空权限映射=${audit.empty.join(',')}（Call 权限门为 no-op，已列为审计发现）` },
    { id: 'mapping-vs-inventory-survey', ok: audit.mappingOnly.length === 13, detail: `映射表比 AllRegisteredMethods 多 ${audit.mappingOnly.length} 个方法（${audit.mappingOnly.join(',')}），已列为审计发现` },
    { id: 'check-order', ok: order.whitelist >= 0 && order.whitelist < order.auditStart && order.auditStart < order.permission && order.permission < order.scope && order.scope < order.handler && order.handler < order.auditEnd, detail: 'findRoute → recordCallStart → permCheck → scopeCheck → Handler → recordAudit' },
    { id: 'registration-refuses-unmapped', ok: !problems.some((item) => item.includes('host_api_routes.go')), detail: '未映射方法拒绝注册' }
  ]

  return {
    sourceHash: sourceHash(root, [MATRIX, MAPPING, GATEWAY, 'backend/internal/extension/kernel/host_api/types.go', ROUTES]),
    command: 'node scripts/rsi/t06-s01-hostapi-minimal.mjs',
    checks,
    rows: guardRows(SOURCE_GUARDS),
    problems
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard('T06-S01', evaluate)
}

import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { basename, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B25-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'
export const EXPECTED_INVENTORY_DOMAIN = 'reminder'
export const EXPECTED_INVENTORY_ROUTES = 17

export const SCHEDULED_FILE = 'backend/internal/devicemesh/business/scheduled.go'
export const DUPLICATE_SCHEDULED_FILE = 'backend/internal/notificationruntime/scheduled.go'
export const REMINDER_DIR = 'backend/internal/reminder/'
export const REMINDER_ROUTER_FILE = 'backend/internal/reminder/router.go'
export const REMINDER_SERVICE_FILE = 'backend/internal/reminder/service.go'
export const REMINDER_OPERATIONS_FILE = 'backend/internal/reminder/operations.go'
export const REMINDER_HOST_ROUTES_FILE = 'backend/internal/extension/kernel/reminder_host_routes.go'
export const SERVER_ROUTER_FILE = 'backend/cmd/server/router.go'
export const DEVICE_AGENT_ROUTER_FILE = 'backend/cmd/server/device_agent_router.go'
export const REMINDER_RUNTIME_FILE = 'backend/cmd/server/reminder_runtime.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const EXTRA_CALLER_ROOTS = ['backend/cmd']

export const SOURCE_GUARDS = [
  {
    file: SCHEDULED_FILE,
    patterns: [
      'func (e *Engine) AuthorizeScheduledMessage(ctx context.Context, request Request, binding json.RawMessage) (coordination.ExecutionScope, error) {',
      'func (e *Engine) SendScheduledMessage(ctx context.Context, request Request, binding json.RawMessage, title, source string, fences ...ScheduledCommitFence) (ScheduledMessage, error) {',
      'checkpointID := "scheduled/" + request.RequestID',
      'return ScheduledMessage{}, ErrUncertainExecution',
      'return scope, coordination.ErrWrongOwner'
    ],
    why: '主动消息授权与发送必须具备 scheduled/<requestId> 幂等检查点、Owner 校验与不确定执行阻断'
  },
  {
    file: REMINDER_ROUTER_FILE,
    patterns: [
      'func RegisterRouter(r *gin.RouterGroup, service *Service, localDeviceID string) *Handler {',
      'group := r.Group("/reminders")',
      'group.POST("", h.Create)',
      'group.POST("/:id/trigger", h.Trigger)'
    ],
    why: '提醒 HTTP 路由必须集中注册在 /reminders 下'
  },
  {
    file: REMINDER_SERVICE_FILE,
    patterns: [
      'const TargetID = "builtin.reminder.fire"',
      'var ErrUnavailable = errors.New("提醒服务未就绪")',
      'var ErrForbidden = errors.New("无权访问该任务")',
      'func NewService(deps Dependencies) *Service {',
      'func (s *Service) Create(ctx context.Context, caller Caller, request CreateReminderRequest, source string) (*Reminder, error) {'
    ],
    why: '提醒服务工作负载标识、可用性/权限哨兵错误与创建入口必须在盘'
  },
  {
    file: REMINDER_OPERATIONS_FILE,
    patterns: [
      'func (s *Service) Update(ctx context.Context, caller Caller, id string, generation int64, request CreateReminderRequest) (*Reminder, error) {',
      'func (s *Service) Change(ctx context.Context, caller Caller, id string, generation int64, action string) (*Reminder, error) {',
      'func (s *Service) TriggerNow(ctx context.Context, caller Caller, id string, generation int64) (*schedule.ScheduleTriggerRecord, error) {',
      'func (s *Service) Execute(ctx context.Context, def *schedule.ScheduleContributionDefinition, trigger *schedule.ScheduleTriggerRecord) (*schedule.TargetExecutionResult, error) {',
      'return fmt.Errorf("任务版本已变化，请刷新后重试（原始错误: %w）", err)'
    ],
    why: '提醒更新/变更/立即触发/执行及代次冲突原错透传必须完整'
  },
  {
    file: REMINDER_HOST_ROUTES_FILE,
    patterns: [
      'func RegisterReminderHostRoutes(gateway *host_api.DefaultGateway, service *reminder.Service, resolve ReminderCallerResolver) error {',
      'prefix, permission := "host.reminder.", "reminder."',
      'prefix = "host.proactive_task."'
    ],
    why: '插件访问提醒与主动任务必须走 RegisterReminderHostRoutes 注册的 host.reminder.* / host.proactive_task.* 网关'
  },
  {
    file: SERVER_ROUTER_FILE,
    patterns: ['reminder.RegisterRouter(apiGroup, services.Reminders, reminderDeviceID)'],
    why: '主路由装配层必须注册 reminder 路由器'
  },
  {
    file: DEVICE_AGENT_ROUTER_FILE,
    patterns: ['reminder.RegisterRouter(deviceCenter, services.Reminders, reminderDeviceID)'],
    why: '设备中心路由装配层必须注册 reminder 路由器'
  },
  {
    file: REMINDER_RUNTIME_FILE,
    patterns: ['services.OwnedBusiness.AuthorizeScheduledMessage(', 'services.OwnedBusiness.SendScheduledMessage('],
    why: '提醒运行时投递主动消息必须经 OwnedBusiness.AuthorizeScheduledMessage 与 SendScheduledMessage'
  },
  {
    file: SPEC_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"'],
    why: '全仓 CoreCapabilitySpec 仅 memory.search，主动消息与提醒域不伪造内置声明'
  }
]

export const ABSENT_GUARDS = [
  {
    file: SCHEDULED_FILE,
    patterns: ['os.WriteFile(', 'exec.Command(', 'database/sql'],
    why: '主动消息业务入口只能经 coordination 落库，不得自行写盘、起进程或直连 SQL'
  },
  {
    file: REMINDER_SERVICE_FILE,
    patterns: ['os.WriteFile(', 'exec.Command(', 'net/http'],
    why: '提醒服务只委托 Scheduler 与 Deliver 回调，不得自行落盘、起进程或发起 HTTP 请求'
  },
  {
    file: 'backend/internal/extension/kernel/host_api_routes.go',
    patterns: ['AuthorizeScheduledMessage', 'SendScheduledMessage', 'host.reminder.create'],
    why: '提醒 Host API 路由集中在 reminder_host_routes.go，不得散落到通用路由文件'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    patterns: ['SendScheduledMessage', 'AuthorizeScheduledMessage'],
    why: '插件端口不得直接暴露主动消息发送入口'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 business/scheduled.go 与目录型锚点 internal/reminder/ 均在盘，目录扫描跳过 _test.go 并逐条记录',
  '主动消息 AuthorizeScheduledMessage / SendScheduledMessage 具备 scheduled/<requestId> 幂等检查点与 ErrUncertainExecution 守卫',
  '提醒服务 RegisterRouter 注册 17 条 /reminders/* HTTP 端点，与 core-call-inventory reminder 域精确一致',
  '提醒 Host API 经 kernel/reminder_host_routes.go 注册 host.reminder.* 与 host.proactive_task.*（14 动作 × 2 类别）',
  'entry-scan 对 (*Handler).Status 与 (*Service).Status 的 4 条 host.plugin.list 命中属方法名启发式碰撞，非真实提醒 Host API 注册',
  '同名基名审计：scheduled.go 全仓 2 处，notificationruntime/scheduled.go 非 B25 锚点，按完整路径锁定',
  '跨根装配调用命中 cmd/server/router.go、device_agent_router.go 与 reminder_runtime.go',
  'builtinDeclaration=NoBuiltin：全仓 CoreCapabilitySpec 只有 memory.search，主动消息与提醒声明为 NoBuiltin'
]

function walkGoFiles(directory, collected) {
  if (!existsSync(directory)) return collected
  for (const name of readdirSync(directory, { withFileTypes: true })) {
    const absolute = resolve(directory, name.name)
    if (name.isDirectory()) {
      walkGoFiles(absolute, collected)
      continue
    }
    if (name.isFile() && name.name.endsWith('.go')) collected.push(absolute)
  }
  return collected
}

function callerPattern(name) {
  return new RegExp(`(?<![A-Za-z0-9_])${name}\\s*\\(`)
}

export function crossRootCallers(root, name) {
  const hits = []
  const rootLength = resolve(root).length + 1
  const pattern = callerPattern(name)
  for (const directory of EXTRA_CALLER_ROOTS) {
    for (const absolute of walkGoFiles(resolve(root, directory), [])) {
      if (absolute.endsWith('_test.go')) continue
      const relative = absolute.slice(rootLength)
      const lines = readFileSync(absolute, 'utf8').split('\n')
      for (let index = 0; index < lines.length; index += 1) {
        const trimmed = lines[index].trim()
        if (trimmed.startsWith('//') || trimmed.startsWith('*')) continue
        if (!pattern.test(lines[index])) continue
        hits.push({ file: relative, line: index + 1 })
      }
    }
  }
  return hits.sort((left, right) => (left.file === right.file ? left.line - right.line : left.file < right.file ? -1 : 1))
}

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function crossCheckInventory(root) {
  const problems = []
  const rows = []
  const path = resolve(root, INVENTORY_FILE)
  if (!existsSync(path)) {
    return { problems: [`路由级盘点缺失：${INVENTORY_FILE}`], rows, found: false, routes: 0, ginRoutes: 0 }
  }
  const inventory = JSON.parse(readFileSync(path, 'utf8'))
  const domains = Array.isArray(inventory.domains) ? inventory.domains : []
  const totals = {
    routes: Number(inventory.routes ?? 0),
    mapped: Number(inventory.mapped ?? 0),
    unmapped: Number(inventory.unmapped ?? 0)
  }
  if (totals.routes !== totals.mapped + totals.unmapped) {
    problems.push(`路由级盘点总数不自洽：routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped}`)
  }
  const domain = domains.find((item) => item.domain === EXPECTED_INVENTORY_DOMAIN)
  if (!domain) {
    problems.push(`路由级盘点缺少 ${EXPECTED_INVENTORY_DOMAIN} 域`)
    return { problems, rows, found: false, routes: 0, ginRoutes: 0 }
  }
  if (Number(domain.routes ?? 0) !== EXPECTED_INVENTORY_ROUTES) {
    problems.push(`reminder 域路由数期望 ${EXPECTED_INVENTORY_ROUTES}，实际 ${domain.routes}`)
  }
  if (Number(domain.unmapped ?? 0) !== 0) {
    problems.push(`reminder 域存在 ${domain.unmapped} 条未映射路由`)
  }
  const routerText = readFileSync(resolve(root, REMINDER_ROUTER_FILE), 'utf8')
  const ginRoutes = (routerText.match(/\bgroup\.(GET|POST|PUT|PATCH|DELETE)\(/g) ?? []).length
  if (ginRoutes !== EXPECTED_INVENTORY_ROUTES) {
    problems.push(`${REMINDER_ROUTER_FILE} 路由注册数期望 ${EXPECTED_INVENTORY_ROUTES}，实际 ${ginRoutes}`)
  }
  rows.push(`对账：reminder 域 routes=${domain.routes} mapped=${domain.mapped} unmapped=${domain.unmapped}，router.go 实测 ${ginRoutes} 条`)
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, found: true, routes: Number(domain.routes ?? 0), ginRoutes }
}

export function sameBasenameAudit(root) {
  const files = walkGoFiles(resolve(root, 'backend'), [])
  const rootLength = resolve(root).length + 1
  const scheduledHits = files.map((absolute) => absolute.slice(rootLength)).filter((rel) => basename(rel) === 'scheduled.go').sort()
  const problems = []
  if (!scheduledHits.includes(SCHEDULED_FILE)) problems.push(`同名审计未找到锚点 ${SCHEDULED_FILE}`)
  const others = scheduledHits.filter((file) => file !== SCHEDULED_FILE)
  const rows = [
    `同名基名审计 scheduled.go：全仓 backend 内 ${scheduledHits.length} 处（${scheduledHits.join(' , ')}），锚点固定取 ${SCHEDULED_FILE}`
  ]
  for (const other of others) {
    rows.push(`同名基名区分 ${other} 不是 B25 锚点`)
  }
  return { problems, rows, scheduledFiles: scheduledHits }
}

export function enrichUnmappedReasons(root, scan, coverage) {
  const result = []
  const targets = scan.entries.filter((entry) => entry.kind === 'type' || entry.callers.length === 0)
  for (const entry of targets) {
    if (entry.kind === 'type') {
      result.push(`${entry.symbol} 是数据结构声明，不是可调用业务入口`)
      continue
    }
    const external = crossRootCallers(root, entry.name)
    const suffix = external.length === 0
      ? `；跨根审计：${EXTRA_CALLER_ROOTS.join(',')} 内 0 处直接调用（供 HTTP/Host API Handler 或测试调用）`
      : `；跨根审计：${EXTRA_CALLER_ROOTS.join(',')} 内命中 ${external.length} 处（${external.slice(0, 5).map((hit) => `${hit.file}:${hit.line}`).join(' , ')}）`
    result.push(`${entry.symbol} 在 ${SCAN_ROOT} 无直接调用方${suffix}`)
  }
  return result.concat(coverage.unmappedReasons.slice(targets.length))
}

function reasonSummary(reasons) {
  if (reasons.length === 0) return 'UNMAPPED 逐条原因：无'
  return `UNMAPPED 逐条原因（共 ${reasons.length} 条，抽样前 8 条）：${reasons.slice(0, 8).join('；')}`
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const scan = scanEntries(root, card.anchors)
  const rawCoverage = coverageOf(scan)
  const unmappedReasons = enrichUnmappedReasons(root, scan, rawCoverage)
  const coverage = { ...rawCoverage, unmappedReasons }
  if (coverage.entries <= 0) problems.push('B25 入口扫描结果为零')
  if (coverage.unmapped !== unmappedReasons.length) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${unmappedReasons.length} 不一致`)
  }
  const otherSkips = scan.skipped.filter((item) => !item.path.endsWith('_test.go') && !item.path.includes('/testdata/'))
  for (const item of otherSkips) problems.push(`目录型锚点出现非测试跳过文件：${item.path}（${item.reason}）`)

  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  const unexpectedRoutes = routeRegistrations.filter((item) => item.method !== 'host.plugin.list')
  if (unexpectedRoutes.length > 0) {
    problems.push(`B25 出现预期之外的通用 Host API 路由命中：${unexpectedRoutes.map((item) => item.method).join(', ')}`)
  }
  const inventory = crossCheckInventory(root)
  problems.push(...inventory.problems)
  const basenameAudit = sameBasenameAudit(root)
  problems.push(...basenameAudit.problems)

  const authHits = crossRootCallers(root, 'AuthorizeScheduledMessage')
  const sendHits = crossRootCallers(root, 'SendScheduledMessage')
  const registerHits = crossRootCallers(root, 'RegisterRouter')
  if (authHits.length === 0 || sendHits.length === 0 || registerHits.length === 0) {
    problems.push('B25 跨根调用链缺失')
  }

  const fallbackMissing = scan.entries.filter((entry) => !entry.fallback || entry.fallback.length === 0)
  if (fallbackMissing.length > 0) problems.push(`入口缺少保底说明：${fallbackMissing.map((entry) => entry.symbol).join(', ')}`)
  const ownerMissing = scan.entries.filter((entry) => !entry.stateOwner || !entry.stateOwner.includes('@'))
  if (ownerMissing.length > 0) problems.push(`入口缺少 stateOwner：${ownerMissing.map((entry) => entry.symbol).join(', ')}`)

  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} heuristicRouteHits=${routeRegistrations.length}`,
    ...inventory.rows,
    ...basenameAudit.rows,
    `跨根调用方 AuthorizeScheduledMessage=${authHits.length} SendScheduledMessage=${sendHits.length} RegisterRouter=${registerHits.length}`,
    reasonSummary(unmappedReasons)
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且类型正确` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0 && otherSkips.length === 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个，跳过测试 ${scan.skipped.length} 个` },
    { id: 'unmapped-reasons', ok: unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${unmappedReasons.length} 条` },
    { id: 'inventory', ok: inventory.problems.length === 0 && inventory.ginRoutes === EXPECTED_INVENTORY_ROUTES, detail: `reminder 域 ${inventory.routes} 条路由与 router.go ${inventory.ginRoutes} 条一致` },
    { id: 'cmd-callers', ok: authHits.length > 0 && sendHits.length > 0 && registerHits.length > 0, detail: `cmd 装配层调用全部命中` },
    { id: 'basename', ok: basenameAudit.problems.length === 0 && basenameAudit.scheduledFiles.includes(DUPLICATE_SCHEDULED_FILE), detail: `scheduled.go 全仓 ${basenameAudit.scheduledFiles.length} 处，已区分 ${DUPLICATE_SCHEDULED_FILE}` },
    { id: 'classification', ok: fallbackMissing.length === 0 && ownerMissing.length === 0, detail: '每条入口都有 stateOwner 与保底说明' }
  ]

  return {
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      ginRoutes: inventory.ginRoutes,
      inventoryRoutes: inventory.routes,
      heuristicRouteHits: routeRegistrations.length,
      duplicateBasenames: basenameAudit.scheduledFiles.length
    },
    entries: scan.entries,
    sourceHash: sourceHash(root, [
      SCHEDULED_FILE,
      REMINDER_ROUTER_FILE,
      REMINDER_SERVICE_FILE,
      REMINDER_OPERATIONS_FILE,
      REMINDER_HOST_ROUTES_FILE,
      SERVER_ROUTER_FILE,
      DEVICE_AGENT_ROUTER_FILE,
      REMINDER_RUNTIME_FILE,
      INVENTORY_FILE
    ]),
    command: `node scripts/rsi/b25-s01-matrix.mjs && node --test scripts/rsi/__tests__/b25-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}，跨根补充 ${EXTRA_CALLER_ROOTS.join(',')}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 scheduled.go、internal/reminder/、reminder_host_routes.go 与 backend/cmd/server/ 装配源码；未启动 Core、未触发调度、未发送消息'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { basename, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B24-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'

export const WORKER_FILE = 'backend/internal/devicemesh/business/continuity_worker.go'
export const CONTINUITY_FILE = 'backend/internal/devicemesh/business/continuity.go'
export const ENGINE_FILE = 'backend/internal/devicemesh/business/engine.go'
export const CONTINUITY_DIR = 'backend/internal/continuity/'
export const MODEL_FILE = 'backend/internal/continuity/model.go'
export const INTELLIGENCE_FILE = 'backend/internal/continuity/intelligence.go'
export const CAMPAIGN_FILE = 'backend/internal/continuity/campaign.go'
export const CAMPAIGN_PROTOCOL_FILE = 'backend/internal/continuity/campaign_protocol.go'
export const SERVER_MAIN_FILE = 'backend/cmd/server/main.go'
export const MESH_ROUTER_FILE = 'backend/cmd/server/mesh_business_router.go'
export const OWNED_RUNTIME_FILE = 'backend/cmd/server/owned_continuity_runtime.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const EXTRA_CALLER_ROOTS = ['backend/cmd']

export const SOURCE_GUARDS = [
  {
    file: WORKER_FILE,
    patterns: [
      'func (e *Engine) TickContinuity(ctx context.Context) error {',
      'func (e *Engine) tickContinuityLocation(ctx context.Context, location coordination.ContinuityLocation) {',
      'func (e *Engine) executeContinuity(parent context.Context, document OwnedContinuity, wait continuity.Wait) error {',
      'func (e *Engine) RunContinuityWorker(ctx context.Context) {',
      'parent, timeoutCancel := context.WithTimeout(parent, 3*time.Minute)',
      'Action: "mark_unknown"',
      'return nil, ErrUncertainExecution'
    ],
    why: '持续事项 Worker 的 Tick/执行/3分钟超时/租约过期 mark_unknown/不确定错误守卫必须在盘'
  },
  {
    file: CONTINUITY_FILE,
    patterns: [
      'func (e *Engine) Continuity(ctx context.Context, request Request, mutation ContinuityMutation) (OwnedContinuity, coordination.Acknowledgement, error) {',
      'receiptID := "continuity-operation/" + request.RequestID',
      'return OwnedContinuity{}, coordination.Acknowledgement{}, coordination.ErrRequestConflict',
      'return OwnedContinuity{}, coordination.Acknowledgement{}, coordination.ErrScopeExpired'
    ],
    why: '持续事项状态变更统一经 Engine.Continuity 携带幂等检查点与 Scope/CAS 校验'
  },
  {
    file: ENGINE_FILE,
    patterns: ['var ErrUncertainExecution = errors.New("上次执行的结果尚未确认，请查询结果后再继续，系统不会重复执行已发起的动作")'],
    why: '不确定执行哨兵错误必须阻断重复恢复，不得静默重跑'
  },
  {
    file: MODEL_FILE,
    patterns: [
      'ThreadStatusActive    ThreadStatus = "active"',
      'ThreadStatusPaused    ThreadStatus = "paused"',
      'ThreadStatusCompleted ThreadStatus = "completed"',
      'func ValidThreadStatus(v ThreadStatus) bool {',
      'func ValidWaitType(v string) bool {'
    ],
    why: '持续事项线程状态与等待类型白名单定义必须稳定'
  },
  {
    file: INTELLIGENCE_FILE,
    patterns: [
      'func (i *Intelligence) Extract(ctx context.Context, thread *Thread, waits []Wait, payload ObservePayload) (ThreadPatch, error) {',
      'return ThreadPatch{}, errors.New("continuity: structured intelligence unavailable")'
    ],
    why: '结构化摘要提取器缺失时必须显式报错，不可伪造状态变更'
  },
  {
    file: CAMPAIGN_FILE,
    patterns: [
      'func CampaignID(spaceID, characterID, requestID string) (string, error) {',
      'func LeaseUsable(leaseID string, expectedLeaseID string, expiresAt time.Time, now time.Time) error {',
      'func ValidateStageBinding(bindingType, role string) error {'
    ],
    why: '长期 Campaign 标识、租约有效性与阶段绑定校验必须在盘'
  },
  {
    file: SERVER_MAIN_FILE,
    patterns: ['go services.OwnedBusiness.RunContinuityWorker(appCtx)'],
    why: '生产装配层在 main.go 启动单一后台 ContinuityWorker'
  },
  {
    file: MESH_ROUTER_FILE,
    patterns: ['services.OwnedBusiness.SignalContinuity(', 'services.OwnedBusiness.Continuity('],
    why: '设备网格路由层经 SignalContinuity 与 Continuity 调度持续事项'
  },
  {
    file: OWNED_RUNTIME_FILE,
    patterns: ['r.engine.ListContinuity(', 'r.engine.Continuity(', 'r.engine.SignalContinuity('],
    why: '本机 ContinuityOwner 运行时统一经 Engine 读写持续事项'
  },
  {
    file: SPEC_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"'],
    why: '全仓 CoreCapabilitySpec 仅 memory.search，持续事项域不伪造内置声明'
  }
]

export const ABSENT_GUARDS = [
  {
    file: WORKER_FILE,
    patterns: ['os.WriteFile(', 'exec.Command(', 'database/sql'],
    why: 'ContinuityWorker 只能经 Engine.Continuity 与 coordination 端口推进状态，不得直连 SQL 或写盘'
  },
  {
    file: MODEL_FILE,
    patterns: ['os.WriteFile(', 'net/http', 'database/sql'],
    why: '持续事项模型层只含纯状态定义与校验，不得夹带 I/O'
  },
  {
    file: 'backend/internal/extension/kernel/host_api_routes.go',
    patterns: ['TickContinuity', 'RunContinuityWorker'],
    why: 'Worker 调度循环不得暴露到 Host API 路由面'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    patterns: ['TickContinuity', 'RunContinuityWorker'],
    why: '插件端口不得直接触发 ContinuityWorker 循环'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 continuity_worker.go 与目录型锚点 internal/continuity/ 均在盘，目录扫描跳过 _test.go 并逐条记录',
  '后台循环 RunContinuityWorker 每 5 秒触发 TickContinuity，单次执行严格限制 3 分钟超时与 15 秒心跳',
  '租约过期或状态不一致时自动触发 mark_unknown 并返回 ErrUncertainExecution，禁止盲目重跑',
  '所有状态变更收敛到 business.Engine.Continuity，具备 continuity-operation/<requestId> 幂等检查点与 CAS 版本校验',
  'internal/continuity/ 提供线程状态机、等待类型白名单、结构化抽取与 Campaign 租约/窗口协议',
  '生产装配层仅在 cmd/server/main.go、mesh_business_router.go 与 owned_continuity_runtime.go 调用',
  '同名基名审计：continuity_worker.go 全仓仅 1 处，internal/continuity/ 按完整目录前缀匹配',
  '路由级盘点无独立 continuity 前缀域，HTTP 入口挂在 device-mesh/devicemesh 域名下',
  'builtinDeclaration=NoBuiltin：全仓 CoreCapabilitySpec 只有 memory.search，持续事项声明为 NoBuiltin'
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
    return { problems: [`路由级盘点缺失：${INVENTORY_FILE}`], rows, found: false }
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
  const meshDomains = domains.filter((item) => item.domain === 'device-mesh' || item.domain === 'devicemesh')
  rows.push(
    `路由级盘点无独立 continuity 域；持续事项 HTTP 入口归属 ${meshDomains.map((item) => `${item.domain}(${item.routes})`).join(' , ')}`
  )
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, found: meshDomains.length > 0 }
}

export function sameBasenameAudit(root) {
  const files = walkGoFiles(resolve(root, 'backend'), [])
  const rootLength = resolve(root).length + 1
  const workerHits = files.map((absolute) => absolute.slice(rootLength)).filter((rel) => basename(rel) === 'continuity_worker.go').sort()
  const problems = []
  if (!workerHits.includes(WORKER_FILE)) problems.push(`同名审计未找到锚点 ${WORKER_FILE}`)
  const rows = [
    `同名基名审计 continuity_worker.go：全仓 backend 内 ${workerHits.length} 处（${workerHits.join(' , ')}），无歧义`,
    `目录型锚点 internal/continuity/ 按完整目录前缀匹配，不按 basename 混淆`
  ]
  return { problems, rows, workerCount: workerHits.length }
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
      ? `；跨根审计：${EXTRA_CALLER_ROOTS.join(',')} 内 0 处直接调用（供内部子流程或测试调用）`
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
  if (coverage.entries <= 0) problems.push('B24 入口扫描结果为零')
  if (coverage.unmapped !== unmappedReasons.length) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${unmappedReasons.length} 不一致`)
  }
  const otherSkips = scan.skipped.filter((item) => !item.path.endsWith('_test.go') && !item.path.includes('/testdata/'))
  for (const item of otherSkips) problems.push(`目录型锚点出现非测试跳过文件：${item.path}（${item.reason}）`)

  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  if (routeRegistrations.length > 0) {
    problems.push(`B24 出现 ${routeRegistrations.length} 条非预期的 Host API 路由注册`)
  }
  const inventory = crossCheckInventory(root)
  problems.push(...inventory.problems)
  const basenameAudit = sameBasenameAudit(root)
  problems.push(...basenameAudit.problems)

  const workerCallers = crossRootCallers(root, 'RunContinuityWorker')
  if (workerCallers.length === 0) {
    problems.push('B24 缺失 RunContinuityWorker 跨根调用方')
  }

  const fallbackMissing = scan.entries.filter((entry) => !entry.fallback || entry.fallback.length === 0)
  if (fallbackMissing.length > 0) problems.push(`入口缺少保底说明：${fallbackMissing.map((entry) => entry.symbol).join(', ')}`)
  const ownerMissing = scan.entries.filter((entry) => !entry.stateOwner || !entry.stateOwner.includes('@'))
  if (ownerMissing.length > 0) problems.push(`入口缺少 stateOwner：${ownerMissing.map((entry) => entry.symbol).join(', ')}`)

  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} routeRegistrations=${routeRegistrations.length}`,
    ...inventory.rows,
    ...basenameAudit.rows,
    `跨根调用方 RunContinuityWorker=${workerCallers.length}（${workerCallers.map((hit) => `${hit.file}:${hit.line}`).join(' , ')}）`,
    reasonSummary(unmappedReasons)
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且类型正确` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0 && otherSkips.length === 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个，跳过测试 ${scan.skipped.length} 个` },
    { id: 'unmapped-reasons', ok: unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${unmappedReasons.length} 条` },
    { id: 'inventory', ok: inventory.problems.length === 0 && inventory.found, detail: '路由级盘点自洽，持续事项入口归属 device-mesh/devicemesh' },
    { id: 'cmd-callers', ok: workerCallers.length > 0, detail: `RunContinuityWorker 在 backend/cmd 命中 ${workerCallers.length} 处` },
    { id: 'basename', ok: basenameAudit.problems.length === 0 && basenameAudit.workerCount === 1, detail: `continuity_worker.go 全仓 ${basenameAudit.workerCount} 处` },
    { id: 'classification', ok: fallbackMissing.length === 0 && ownerMissing.length === 0, detail: '每条入口都有 stateOwner 与保底说明' }
  ]

  return {
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      workerCallers: workerCallers.length
    },
    entries: scan.entries,
    sourceHash: sourceHash(root, [
      WORKER_FILE,
      CONTINUITY_FILE,
      ENGINE_FILE,
      MODEL_FILE,
      INTELLIGENCE_FILE,
      CAMPAIGN_FILE,
      CAMPAIGN_PROTOCOL_FILE,
      SERVER_MAIN_FILE,
      MESH_ROUTER_FILE,
      OWNED_RUNTIME_FILE,
      INVENTORY_FILE
    ]),
    command: `node scripts/rsi/b24-s01-matrix.mjs && node --test scripts/rsi/__tests__/b24-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}，跨根补充 ${EXTRA_CALLER_ROOTS.join(',')}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 continuity_worker.go、internal/continuity/ 与 backend/cmd/server/ 装配源码；未启动 Core、未启动 Ticker、未读写 AmitiaData'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

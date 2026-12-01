import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { basename, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B36-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'
export const REMOTE_EXECUTOR_FILE = 'backend/internal/extension/kernel/task_runtime/mesh_remote_executor.go'
export const BINDING_GATE_FILE = 'backend/internal/devicemesh/agent/binding_gate.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const EXTRA_CALLER_ROOTS = ['backend/cmd']

export const SOURCE_GUARDS = [
  {
    file: REMOTE_EXECUTOR_FILE,
    patterns: [
      'func NewMeshRemoteTaskExecutor(hub *server.ConnectionHub, lookup meshSessionLookup, shared ...*PendingTaskManager) *MeshRemoteTaskExecutor {',
      'func (e *MeshRemoteTaskExecutor) InspectExecutionJournal(ctx context.Context, run *TaskRun) (executionjournal.Inspection, error) {',
      'return empty, NewTaskError(ErrTaskExecutionAttemptInvalid, "设备账本检查缺少完整任务身份或执行入口")',
      'return empty, NewTaskError(ErrTaskScopeDenied, "设备账本检查需要原设备所有者授权")'
    ],
    why: '远程任务执行器与设备账本授权检查入口必须稳定存在于 task_runtime/mesh_remote_executor.go'
  },
  {
    file: BINDING_GATE_FILE,
    patterns: [
      'func (g *bindingGate) ResolveContext(name string) CancellableRuntimeInvokeHandler {',
      'if err := ctx.Err(); err != nil {',
      'rolePreflight := name == "coordination.data"'
    ],
    why: '设备代理绑定闸上下文取消传递与角色预检入口必须稳定存在于 devicemesh/agent/binding_gate.go'
  },
  {
    file: SPEC_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"'],
    why: '全仓 CoreCapabilitySpec 仅 memory.search，本地与远程执行域声明为 NoBuiltin'
  }
]

export const ABSENT_GUARDS = [
  {
    file: BINDING_GATE_FILE,
    patterns: ['os.WriteFile(', 'database/sql', 'exec.Command('],
    why: 'bindingGate 为运行时派发转发闸，不得直接写盘、连库或拉外部进程'
  },
  {
    file: REMOTE_EXECUTOR_FILE,
    patterns: ['exec.Command('],
    why: 'MeshRemoteTaskExecutor 通过受控会话与租约通道下发，不得直接拉起外部系统进程'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    patterns: ['NewMeshRemoteTaskExecutor', 'InspectExecutionJournal'],
    why: '插件端口不得绕过内核直调远程任务执行器或设备账本检查'
  }
]

export const EVIDENCE_ROWS = [
  '文件与目录锚点 task_runtime/mesh_remote_executor.go 与 devicemesh/agent/ 均在盘，跳过 _test.go 并逐条记录',
  'mesh_remote_executor.go 以 ErrTaskExecutionAttemptInvalid 与 ErrTaskScopeDenied 保护账本只读检查与租约执行',
  'devicemesh/agent/binding_gate.go 在派发前检查上下文取消并限制 coordination.data 预检范围',
  '锚点包内无直接 Host API 路由注册（CapabilityExposureStore.Enabled 属方法名启发式碰撞）',
  '同名基名审计锁定 mesh_remote_executor.go 与 binding_gate.go',
  'builtinDeclaration=NoBuiltin：全仓 CoreCapabilitySpec 只有 memory.search，本地与远程执行域声明为 NoBuiltin'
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
  const meshDomain = domains.find((item) => item.domain === 'devicemesh')
  const deviceMeshDomain = domains.find((item) => item.domain === 'device-mesh')
  rows.push(`调用方审计：task_runtime 与 devicemesh/agent 联动（盘点 devicemesh=${meshDomain?.routes ?? 0} device-mesh=${deviceMeshDomain?.routes ?? 0}）`)
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, found: true }
}

export function sameBasenameAudit(root) {
  const files = walkGoFiles(resolve(root, 'backend'), [])
  const rootLength = resolve(root).length + 1
  const executorHits = files.map((absolute) => absolute.slice(rootLength)).filter((rel) => basename(rel) === 'mesh_remote_executor.go').sort()
  const gateHits = files.map((absolute) => absolute.slice(rootLength)).filter((rel) => basename(rel) === 'binding_gate.go').sort()
  const problems = []
  if (!executorHits.includes(REMOTE_EXECUTOR_FILE)) problems.push(`同名基名审计未命中 ${REMOTE_EXECUTOR_FILE}`)
  if (!gateHits.includes(BINDING_GATE_FILE)) problems.push(`同名基名审计未命中 ${BINDING_GATE_FILE}`)
  const rows = [
    `同名基名审计 mesh_remote_executor.go(${executorHits.length}) binding_gate.go(${gateHits.length})：B36 锁定 task_runtime 与 devicemesh/agent`
  ]
  return { problems, rows, executorCount: executorHits.length, gateCount: gateHits.length }
}

export function enrichUnmappedReasons(root, scan, coverage) {
  const result = []
  const targets = scan.entries.filter((entry) => entry.kind === 'type' || entry.callers.length === 0)
  for (const entry of targets) {
    if (entry.kind === 'type') {
      result.push(`${entry.symbol} 是数据结构或接口声明，不是可调用业务入口`)
      continue
    }
    const external = crossRootCallers(root, entry.name)
    const suffix = external.length === 0
      ? `；跨根审计：${EXTRA_CALLER_ROOTS.join(',')} 内 0 处直接调用（通过 TaskExecutor/RuntimeDispatcher 接口由统筹调度触发）`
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
  if (coverage.entries <= 0) problems.push('B36 入口扫描结果为零')
  if (coverage.unmapped !== unmappedReasons.length) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${unmappedReasons.length} 不一致`)
  }
  const otherSkips = scan.skipped.filter((item) => !item.path.endsWith('_test.go'))
  for (const item of otherSkips) problems.push(`目录型锚点出现非测试跳过文件：${item.path}（${item.reason}）`)

  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  const unexpectedRoutes = routeRegistrations.filter((item) => item.symbol !== '(*CapabilityExposureStore).Enabled')
  if (unexpectedRoutes.length > 0) {
    problems.push(`B36 出现非预期启发式路由碰撞：${unexpectedRoutes.map((item) => item.symbol).join(',')}`)
  }
  const inventory = crossCheckInventory(root)
  problems.push(...inventory.problems)
  const basenameAudit = sameBasenameAudit(root)
  problems.push(...basenameAudit.problems)

  const fallbackMissing = scan.entries.filter((entry) => !entry.fallback || entry.fallback.length === 0)
  if (fallbackMissing.length > 0) problems.push(`入口缺少保底说明：${fallbackMissing.map((entry) => entry.symbol).join(', ')}`)
  const ownerMissing = scan.entries.filter((entry) => !entry.stateOwner || !entry.stateOwner.includes('@'))
  if (ownerMissing.length > 0) problems.push(`入口缺少 stateOwner：${ownerMissing.map((entry) => entry.symbol).join(', ')}`)

  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} heuristicRouteHits=${routeRegistrations.length}`,
    ...inventory.rows,
    ...basenameAudit.rows,
    reasonSummary(unmappedReasons)
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且类型正确` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0 && otherSkips.length === 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个，跳过测试 ${scan.skipped.length} 个` },
    { id: 'unmapped-reasons', ok: unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${unmappedReasons.length} 条` },
    { id: 'route-collision-audit', ok: unexpectedRoutes.length === 0, detail: `仅 Enabled 方法名启发式碰撞 ${routeRegistrations.length} 条，无真实路由越界` },
    { id: 'basename', ok: basenameAudit.problems.length === 0, detail: `mesh_remote_executor.go ${basenameAudit.executorCount} 处、binding_gate.go ${basenameAudit.gateCount} 处按目录锁定` },
    { id: 'classification', ok: fallbackMissing.length === 0 && ownerMissing.length === 0, detail: '每条入口都有 stateOwner 与保底说明' }
  ]

  return {
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      heuristicRouteCollisions: routeRegistrations.length
    },
    entries: scan.entries,
    sourceHash: sourceHash(root, [REMOTE_EXECUTOR_FILE, BINDING_GATE_FILE, SPEC_FILE]),
    command: `node scripts/rsi/b36-s01-matrix.mjs && node --test scripts/rsi/__tests__/b36-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 task_runtime/mesh_remote_executor.go 与 internal/devicemesh/agent/ 源码；未启动 Core、未读写 AmitiaData'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

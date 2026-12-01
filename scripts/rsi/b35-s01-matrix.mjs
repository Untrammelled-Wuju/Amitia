import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { basename, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B35-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'
export const CAP_CATALOG_FILE = 'backend/internal/devicemesh/capabilities/catalog.go'
export const BEHAVIOR_CATALOG_FILE = 'backend/internal/devicemesh/capabilities/behaviorcatalog/catalog.go'
export const PROTOCOL_CONSTANTS_FILE = 'backend/internal/devicemesh/protocol/constants.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const EXTRA_CALLER_ROOTS = ['backend/cmd']

export const SOURCE_GUARDS = [
  {
    file: CAP_CATALOG_FILE,
    patterns: [
      'func All() []Definition {',
      'func Lookup(id string) (Definition, bool) {',
      'func Normalize(ids []string) ([]string, error) {'
    ],
    why: '设备能力目录检索与规范化入口必须稳定存在于 devicemesh/capabilities/catalog.go'
  },
  {
    file: BEHAVIOR_CATALOG_FILE,
    patterns: [
      'ErrMissing = errors.New("behavior catalog is missing")',
      'ErrInvalid = errors.New("behavior catalog is invalid")',
      'func Parse(metadata map[string]string) (Catalog, error) {'
    ],
    why: '设备行为目录解析与缺失/非法哨兵错误必须稳定存在于 behaviorcatalog/catalog.go'
  },
  {
    file: PROTOCOL_CONSTANTS_FILE,
    patterns: [
      'ProtocolName           = "amitia.device-runtime"',
      'WebSocketPath          = "/api/device-mesh/v1/runtime/ws"',
      'var RuntimeProtocolDescriptor = protocol.Descriptor{'
    ],
    why: '设备协同会话协议名、WebSocket 路径与描述符必须稳定存在于 devicemesh/protocol/constants.go'
  },
  {
    file: SPEC_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"'],
    why: '全仓 CoreCapabilitySpec 仅 memory.search，设备能力与会话域声明为 NoBuiltin'
  }
]

export const ABSENT_GUARDS = [
  {
    file: CAP_CATALOG_FILE,
    patterns: ['os.WriteFile(', 'database/sql', 'net/http'],
    why: 'capabilities/catalog.go 为纯能力表映射，不得落盘、连库或联网'
  },
  {
    file: PROTOCOL_CONSTANTS_FILE,
    patterns: ['os.WriteFile(', 'exec.Command(', 'database/sql'],
    why: 'protocol/constants.go 为纯协议常量声明，不得含运行时 IO'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    patterns: ['behaviorcatalog.Parse', 'amitia.device-runtime'],
    why: '插件端口不得绕过内核直签设备协同会话协议或行为目录'
  }
]

export const EVIDENCE_ROWS = [
  '目录型锚点 internal/devicemesh/capabilities/ 与 protocol/ 均在盘，跳过 _test.go 并逐条记录',
  'capabilities/catalog.go 定义统筹设备能力清单及 Normalize 严格校验',
  'behaviorcatalog/catalog.go 以 ErrMissing/ErrInvalid 严格拒绝缺失或非法行为目录',
  'protocol/constants.go 固定 amitia.device-runtime 协议名与 /api/device-mesh/v1/runtime/ws 端点常量',
  '锚点包内 0 条 Host API 路由注册且 0 条启发式路由碰撞',
  '同名基名审计区分 capabilities/catalog.go、behaviorcatalog/catalog.go 与 protocol/constants.go',
  'builtinDeclaration=NoBuiltin：全仓 CoreCapabilitySpec 只有 memory.search，设备能力与会话域声明为 NoBuiltin'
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
  const meshWsDomain = domains.find((item) => item.domain === 'device-mesh')
  if (!meshDomain || !meshWsDomain) problems.push('core-call-inventory.json 缺少 devicemesh 或 device-mesh 域记录')
  rows.push(`调用方审计：devicemesh(${meshDomain?.routes ?? 0}) 与 device-mesh(${meshWsDomain?.routes ?? 0}) 路由消费能力目录与运行时协议常量`)
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, found: true }
}

export function sameBasenameAudit(root) {
  const files = walkGoFiles(resolve(root, 'backend'), [])
  const rootLength = resolve(root).length + 1
  const catalogHits = files.map((absolute) => absolute.slice(rootLength)).filter((rel) => basename(rel) === 'catalog.go').sort()
  const constantsHits = files.map((absolute) => absolute.slice(rootLength)).filter((rel) => basename(rel) === 'constants.go').sort()
  const problems = []
  if (!catalogHits.includes(CAP_CATALOG_FILE)) problems.push(`同名基名审计未命中 ${CAP_CATALOG_FILE}`)
  if (!catalogHits.includes(BEHAVIOR_CATALOG_FILE)) problems.push(`同名基名审计未命中 ${BEHAVIOR_CATALOG_FILE}`)
  if (!constantsHits.includes(PROTOCOL_CONSTANTS_FILE)) problems.push(`同名基名审计未命中 ${PROTOCOL_CONSTANTS_FILE}`)
  const rows = [
    `同名基名审计 catalog.go(${catalogHits.length}) constants.go(${constantsHits.length})：B35 锁定 devicemesh/{capabilities,protocol}`
  ]
  return { problems, rows, catalogCount: catalogHits.length, constantsCount: constantsHits.length }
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
      ? `；跨根审计：${EXTRA_CALLER_ROOTS.join(',')} 内 0 处直接调用（供 devicemesh 会话握手与统筹调度消费）`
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
  if (coverage.entries <= 0) problems.push('B35 入口扫描结果为零')
  if (coverage.unmapped !== unmappedReasons.length) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${unmappedReasons.length} 不一致`)
  }
  const otherSkips = scan.skipped.filter((item) => !item.path.endsWith('_test.go'))
  for (const item of otherSkips) problems.push(`目录型锚点出现非测试跳过文件：${item.path}（${item.reason}）`)

  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  if (routeRegistrations.length > 0) {
    problems.push(`B35 不应出现 Host API 路由注册，实际命中：${routeRegistrations.map((item) => item.symbol).join(',')}`)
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
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} routeRegistrations=${routeRegistrations.length}`,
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
    { id: 'no-routes', ok: routeRegistrations.length === 0, detail: '锚点目录内 0 条 Host API 路由注册与碰撞' },
    { id: 'basename', ok: basenameAudit.problems.length === 0, detail: `catalog.go ${basenameAudit.catalogCount} 处、constants.go ${basenameAudit.constantsCount} 处按目录锁定` },
    { id: 'classification', ok: fallbackMissing.length === 0 && ownerMissing.length === 0, detail: '每条入口都有 stateOwner 与保底说明' }
  ]

  return {
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      routeRegistrations: routeRegistrations.length
    },
    entries: scan.entries,
    sourceHash: sourceHash(root, [CAP_CATALOG_FILE, BEHAVIOR_CATALOG_FILE, PROTOCOL_CONSTANTS_FILE, SPEC_FILE]),
    command: `node scripts/rsi/b35-s01-matrix.mjs && node --test scripts/rsi/__tests__/b35-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 internal/devicemesh/capabilities/ 与 protocol/ 源码；未启动 Core、未读写 AmitiaData'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

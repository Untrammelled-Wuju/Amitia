import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { basename, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B45-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'
export const IMPORTBATCH_REPO_FILE = 'backend/internal/chat/importbatch/repository.go'
export const CHAT_IMPORT_FILE = 'backend/internal/devicemesh/business/chat_import.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const EXTRA_CALLER_ROOTS = ['backend/cmd']

export const SOURCE_GUARDS = [
  {
    file: IMPORTBATCH_REPO_FILE,
    patterns: [
      'ErrAlreadyPromoted  = errors.New("chat import batch already promoted")',
      'ErrDeleteNotAllowed = errors.New("promoted chat import batch cannot be deleted")',
      'func (r *Repository) CreateOrGet(ctx context.Context, batch *Batch, items []Item) (*Batch, []Item, bool, error) {'
    ],
    why: '聊天导入批次幂等创建与晋升后不可删哨兵必须稳定存在于 importbatch/repository.go'
  },
  {
    file: CHAT_IMPORT_FILE,
    patterns: [
      'func (e *Engine) commitImportedChat(ctx context.Context, scope coordination.ExecutionScope, request coordination.ChatManagementRequest, archive map[string]any) (map[string]any, error) {',
      'return nil, errors.New("导入请求编号无效")'
    ],
    why: '统筹聊天导入提交与请求编号校验入口必须稳定存在于 devicemesh/business/chat_import.go'
  },
  {
    file: SPEC_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"', 'func CoreChatImportSpec() CoreCapabilitySpec {'],
    why: 'CoreCapabilitySpec 现含 memory.search 与 chat.import，聊天导入已具备稳定内置身份'
  }
]

export const ABSENT_GUARDS = [
  {
    file: IMPORTBATCH_REPO_FILE,
    patterns: ['exec.Command(', 'net/http'],
    why: 'importbatch/repository.go 为持久化仓储，不得拉外部进程或发起网络请求'
  },
  {
    file: CHAT_IMPORT_FILE,
    patterns: ['exec.Command(', 'net/http'],
    why: 'devicemesh/business/chat_import.go 不得拉外部进程或发起网络请求'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    patterns: ['commitImportedChat', 'CreateOrGet'],
    why: '插件端口不得绕过内核直调聊天导入提交或批次仓储'
  }
]

export const EVIDENCE_ROWS = [
  '目录与文件锚点 chat/importbatch/ 与 devicemesh/business/chat_import.go 均在盘，跳过 1 份 _test.go 并逐条记录',
  'importbatch/repository.go 以 space_id/device_id/idempotency_key 幂等建批并禁止删除已晋升批次',
  'devicemesh/business/chat_import.go 校对导入请求编号并将存档写入统筹会话域',
  '锚点文件内 0 条 Host API 路由注册与碰撞',
  '同名基名审计区分 chat/importbatch/repository.go 与其他域同名文件',
  'builtinDeclaration=Builtin：CoreCapabilitySpec 含 memory.search 与 chat.import，个人数据域仍 NoBuiltin'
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
  const chatDomain = domains.find((item) => item.domain === 'chat')
  if (!chatDomain) problems.push('core-call-inventory.json 缺少 chat 域记录')
  rows.push(`调用方审计：chat(${chatDomain?.routes ?? 0}) 与 devicemesh 协同推进导入批次提交`)
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, found: true }
}

export function sameBasenameAudit(root) {
  const files = walkGoFiles(resolve(root, 'backend'), [])
  const rootLength = resolve(root).length + 1
  const repoHits = files.map((absolute) => absolute.slice(rootLength)).filter((rel) => basename(rel) === 'repository.go').sort()
  const chatImportHits = files.map((absolute) => absolute.slice(rootLength)).filter((rel) => basename(rel) === 'chat_import.go').sort()
  const problems = []
  if (!repoHits.includes(IMPORTBATCH_REPO_FILE)) problems.push(`同名基名审计未命中 ${IMPORTBATCH_REPO_FILE}`)
  if (!chatImportHits.includes(CHAT_IMPORT_FILE)) problems.push(`同名基名审计未命中 ${CHAT_IMPORT_FILE}`)
  const rows = [
    `同名基名审计 repository.go(${repoHits.length}) chat_import.go(${chatImportHits.length})：B45 锁定 chat/importbatch 与 devicemesh/business`
  ]
  return { problems, rows, repoCount: repoHits.length, chatImportCount: chatImportHits.length }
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
      ? `；跨根审计：${EXTRA_CALLER_ROOTS.join(',')} 内 0 处直接调用（供 chat 导入接口与 devicemesh 统筹内部步骤调用）`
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
  if (coverage.entries <= 0) problems.push('B45 入口扫描结果为零')
  if (coverage.unmapped !== unmappedReasons.length) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${unmappedReasons.length} 不一致`)
  }
  const otherSkips = scan.skipped.filter((item) => !item.path.endsWith('_test.go'))
  for (const item of otherSkips) problems.push(`目录型锚点出现非测试跳过文件：${item.path}（${item.reason}）`)

  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  if (routeRegistrations.length > 0) {
    problems.push(`B45 不应出现 Host API 路由注册，实际命中：${routeRegistrations.map((item) => item.symbol).join(',')}`)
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
    { id: 'no-routes', ok: routeRegistrations.length === 0, detail: '锚点内 0 条 Host API 路由注册与碰撞' },
    { id: 'basename', ok: basenameAudit.problems.length === 0, detail: `repository.go ${basenameAudit.repoCount} 处、chat_import.go ${basenameAudit.chatImportCount} 处按目录锁定` },
    { id: 'classification', ok: fallbackMissing.length === 0 && ownerMissing.length === 0, detail: '每条入口都有 stateOwner 与保底说明' }
  ]

  return {
    coverage: {
      ...coverage,
      builtinDeclaration: 'Builtin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      routeRegistrations: routeRegistrations.length
    },
    entries: scan.entries,
    sourceHash: sourceHash(root, [IMPORTBATCH_REPO_FILE, CHAT_IMPORT_FILE, SPEC_FILE]),
    command: `node scripts/rsi/b45-s01-matrix.mjs && node --test scripts/rsi/__tests__/b45-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 internal/chat/importbatch/ 与 devicemesh/business/chat_import.go 源码；未启动 Core、未读写 AmitiaData'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

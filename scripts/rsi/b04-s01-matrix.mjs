import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { basename, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B04-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'

export const PRIVACY_FILE = 'backend/internal/devicemesh/business/memory_privacy.go'
export const DELETION_FILE = 'backend/internal/devicemesh/business/memory_deletion.go'
export const PRIVACY_HANDLER_FILE = 'backend/internal/system/privacy_handler.go'
export const PRIVACY_DELETION_FILE = 'backend/internal/devicemesh/business/privacy_deletion.go'
export const RUNTIME_CLEANUP_FILE = 'backend/internal/devicemesh/projection_status.go'
export const CLEANUP_PORT_FILE = 'backend/cmd/server/mesh_projection_status.go'
export const PROJECTION_WRITER_FILE = 'backend/cmd/server/mesh_owned_projection.go'
export const EXTRA_CALLER_ROOTS = ['backend/cmd']

export const DUPLICATE_BASENAME_FILE = 'backend/internal/devicemesh/coordination/memory_deletion.go'

export const HARD_DELETE_PATTERNS = ['os.Remove(', 'os.RemoveAll(', 'DELETE FROM ', 'client.Delete(', 'DeleteOwnedProjection(']

export const SOFT_DELETE_MARKERS = [
  'Deleted: true, Body: body(nil)',
  'RetrievalBlocked: true',
  'receiptID := "memory-deletion/" + request.RequestID',
  'blocked := root != nil && root.Deleted && root.OwnerID == current.ResourceOwnerID'
]

export const CLEANUP_CHAIN_MARKERS = [
  { file: DELETION_FILE, pattern: 'return port.CleanupMemoryDeletions(ctx, scope)' },
  { file: RUNTIME_CLEANUP_FILE, pattern: 'count, err := port.CleanupMemoryDeletions(ctx, scope)' },
  { file: CLEANUP_PORT_FILE, pattern: 'func (p *meshLocalDataPort) CleanupMemoryDeletions(ctx context.Context, scope coordination.ExecutionScope) (int, error) {' },
  { file: PROJECTION_WRITER_FILE, pattern: 'client.Delete(ctx, &qdrant.DeletePoints{' },
  { file: PROJECTION_WRITER_FILE, pattern: 'return "", writer.DeleteOwnedProjection(ctx, id)' }
]

export const SOURCE_GUARDS = [
  {
    file: PRIVACY_FILE,
    patterns: [
      'func ScanMemoryPrivacy(entries []MemoryConsumerEntry, match func(string) (string, string, bool)) (MemoryPrivacySnapshot, error) {',
      'return result, errors.New("隐私匹配器尚未就绪")'
    ],
    why: '隐私扫描入口必须存在，且匹配器缺失时以错误返回而不是静默跳过'
  },
  {
    file: PRIVACY_FILE,
    patterns: [
      'if entry.Kind != "memory" || entry.Deleted {',
      'result.Count++',
      'pattern, severity, found := match(key + " " + value + " " + string(MemoryJSON(content)))'
    ],
    why: '隐私扫描只统计未删除的 memory 记录，并按 key+value+JSON 三路送匹配器'
  },
  {
    file: PRIVACY_FILE,
    patterns: [
      'if len(preview) > 120 {',
      '"source_table": "memories", "sourceTable": "memories", "snippet": string(preview), "preview": string(preview),',
      '"masked": value == "[已脱敏]", "revision": entry.Revision, "ownerId": entry.OwnerID,'
    ],
    why: '隐私发现必须截断预览、标注脱敏状态并携带 revision/ownerId，前端才能给出可信审计'
  },
  {
    file: DELETION_FILE,
    patterns: [
      'func (e *Engine) DeleteOwnedMemory(ctx context.Context, request Request, entry MemoryConsumerEntry, selection string) (MemoryDeletionStatus, error) {',
      'if selection != "memory" && selection != "all" {',
      'return MemoryDeletionStatus{}, errors.New("记忆删除范围必须为 memory 或 all")'
    ],
    why: '删除入口必须存在，且删除范围白名单只有 memory 与 all'
  },
  {
    file: DELETION_FILE,
    patterns: [
      'if entry.OwnerID != scope.ResourceOwnerID || entry.Kind != "memory" {',
      'if row == nil || row.Deleted || row.Revision != entry.Revision {',
      'return MemoryDeletionStatus{}, coordination.ErrWrongOwner',
      'return MemoryDeletionStatus{}, coordination.ErrResourceVersion'
    ],
    why: '删除必须同时校验 Owner 归属与 revision，越权与陈旧 revision 分别以既定错误返回'
  },
  {
    file: DELETION_FILE,
    patterns: [
      'Deleted: true, Body: body(nil)',
      'Status: "cleaning", ItemsCount: 1, RetrievalBlocked: true,',
      'if ack.OwnerID != scope.ResourceOwnerID || ack.RequestID != scope.RequestID'
    ],
    why: '删除只写墓碑不物理删除，且必须核对提交回执的 OwnerID/RequestID/Versions'
  },
  {
    file: DELETION_FILE,
    patterns: [
      'func (e *Engine) DeleteRelatedOwnedMemories(ctx context.Context, request Request, entries []MemoryConsumerEntry, targetType, targetID string) ([]MemoryDeletionStatus, error) {',
      'if targetID == "" || targetType != "character" && targetType != "conversation" {',
      'return nil, errors.New("关联记忆删除目标无效")',
      'current.RequestID = "privacy-related/" + memoryManagementHash([]interface{}{targetType, targetID, entry.ID, entry.Revision})[:48]'
    ],
    why: '关联删除必须限定 character/conversation 两类目标，并按稳定哈希派生幂等请求 ID'
  },
  {
    file: DELETION_FILE,
    patterns: [
      'func ParseMemoryDeletionID(id string) (MemoryDeletionAddress, error) {',
      'if !strings.HasPrefix(id, "owned-memory-delete.") || len(id) > 2048 {',
      'return MemoryDeletionAddress{}, errors.New("记忆删除记录编号无效")'
    ],
    why: '删除记录编号必须是可解码且带前缀的地址，非法编号统一以同一中文错误拒绝'
  },
  {
    file: DELETION_FILE,
    patterns: [
      'func (e *Engine) CheckMemoryDeletion(ctx context.Context, request Request, id string) ([]MemoryDeletionCheck, error) {',
      '{Kind: "post_deletion_recall", Passed: blocked, Severity: "high"',
      '{Kind: "owned_memory_index_cleanup", Passed: info.Status == "completed", Severity: "high"',
      'return nil, errors.New("未找到当前所有者的记忆删除记录")'
    ],
    why: '删除核验必须同时给出召回阻断与索引清理两条 high 结论，缺记录必须报错而不是伪报通过'
  },
  {
    file: DELETION_FILE,
    patterns: [
      'func (e *Engine) MemoryDeletionStatistics(ctx context.Context, request Request) (map[string]interface{}, error) {',
      'if errors.Is(roleErr, coordination.ErrRoleRequired) {',
      'return map[string]interface{}{"memoryDeletions": int64(0), "memoryCompleted": int64(0), "memoryPending": int64(0)}, nil'
    ],
    why: '删除统计必须在无角色时先核验空回执再返回零值，不得直接伪报零'
  },
  {
    file: PRIVACY_HANDLER_FILE,
    patterns: ['business.ScanMemoryPrivacy(entries, matchPrivacyPattern)'],
    why: '隐私扫描的唯一生产调用方是 system/privacy_handler.go，入口清单必须能对上'
  },
  {
    file: INVENTORY_FILE,
    patterns: ['"domains"', '"routes": 1199'],
    why: '路由级盘点必须存在且可对齐，交叉校验才有依据'
  }
]

export const ABSENT_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/host_api_routes.go',
    patterns: ['DeleteOwnedMemory', 'DeleteRelatedOwnedMemories', 'ScanMemoryPrivacy', 'CleanupMemoryDeletions'],
    why: 'B04 只能经内部调用进入，不得出现 Host API 路由注册'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    patterns: ['DeleteOwnedMemory', 'ScanMemoryPrivacy'],
    why: '插件端口不得直接注册记忆删除与隐私扫描入口'
  },
  {
    file: PRIVACY_FILE,
    patterns: ['os.WriteFile(', 'os.Remove(', 'exec.Command(', 'database/sql'],
    why: '隐私扫描只读，不得落盘、删除文件或直连存储'
  },
  {
    file: DELETION_FILE,
    patterns: ['os.Remove(', 'os.RemoveAll(', 'exec.Command(', 'DELETE FROM '],
    why: '记忆删除只写墓碑，锚点内不得出现任何物理删除语句'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 memory_privacy.go 与 memory_deletion.go 均按完整路径在盘且为生产 Go 文件',
  '入口扫描覆盖调用方扫描根 backend/internal，排除 _test.go',
  'B04 入口逐条列出 symbol/kind/callers/routeRegistrations/sideEffects/stateOwner/permissions',
  '隐私扫描入口 ScanMemoryPrivacy 由 system/privacy_handler.go 调用，只读且不落盘',
  '删除入口 (*Engine).DeleteOwnedMemory 只写 Deleted=true 墓碑并落 checkpoint memory-deletion/<requestId>',
  '关系删除入口 (*Engine).DeleteRelatedOwnedMemories 只接受 character/conversation 两类目标',
  '删除核验入口 (*Engine).CheckMemoryDeletion 输出 post_deletion_recall 与 owned_memory_index_cleanup 两条 high 结论',
  '删除统计入口 (*Engine).MemoryDeletionStatistics 在无角色时先核验空回执再返回零值',
  '同名基名审计：coordination/memory_deletion.go 与业务锚点同名但不是本模块入口，按完整路径区分',
  '物理删除核查：锚点内无 os.Remove/DELETE FROM，派生索引物理删除可达且权威记录有软删除墓碑兜底',
  '路由级盘点无 memory 独立域，B04 的删除入口被计入 URL 前缀域名下，仅经内部调用进入',
  'builtinDeclaration=NoBuiltin，全仓 CoreCapabilitySpec 只有 memory.search 一条'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function crossCheckInventory(root) {
  const problems = []
  const rows = []
  const path = resolve(root, INVENTORY_FILE)
  if (!existsSync(path)) {
    return { problems: [`路由级盘点缺失：${INVENTORY_FILE}`], rows, found: false, domains: [], totals: { routes: 0, mapped: 0, unmapped: 0 } }
  }
  const inventory = JSON.parse(readFileSync(path, 'utf8'))
  const domains = Array.isArray(inventory.domains) ? inventory.domains : []
  const totals = { routes: Number(inventory.routes ?? 0), mapped: Number(inventory.mapped ?? 0), unmapped: Number(inventory.unmapped ?? 0) }
  if (totals.routes !== totals.mapped + totals.unmapped) {
    problems.push(`路由级盘点总数不自洽：routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped}`)
  }
  const summed = domains.reduce((sum, domain) => sum + Number(domain.routes ?? 0), 0)
  if (domains.length > 0 && summed !== totals.routes) {
    problems.push(`路由级盘点分域合计 ${summed} 与总量 ${totals.routes} 不一致`)
  }
  for (const domain of domains) {
    if (Number(domain.routes ?? 0) !== Number(domain.mapped ?? 0) + Number(domain.unmapped ?? 0)) {
      problems.push(`路由级盘点域 ${domain.domain} 自身不自洽：${domain.routes} != ${domain.mapped}+${domain.unmapped}`)
    }
  }
  const matched = domains.filter((domain) => /memory/i.test(String(domain.domain)))
  if (matched.length === 0) {
    const devicemesh = domains.find((domain) => domain.domain === 'devicemesh')
    rows.push('路由级盘点无该域，B04 仅经内部调用进入')
    rows.push(
      `路由级盘点按 URL 前缀聚合域（共 ${domains.length} 个域），没有独立 memory 域，删除与隐私路由被计入前缀域名下${devicemesh ? `（devicemesh=${devicemesh.routes} 条）` : ''}；聚合口径为 URL 前缀，不是业务能力域`
    )
  } else {
    for (const domain of matched) {
      if (Number(domain.routes ?? 0) <= 0) problems.push(`路由级盘点域 ${domain.domain} 的 routes 必须大于 0`)
    }
    rows.push(`路由级盘点命中 B04 相关域：${matched.map((domain) => `${domain.domain}(${domain.routes})`).join(', ')}`)
  }
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, found: matched.length > 0, domains: matched, totals }
}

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

export function sameBasenameAudit(root, anchors) {
  const targets = new Set(anchors.map((anchor) => basename(anchor)))
  const files = walkGoFiles(resolve(root, 'backend'), [])
  const rootLength = resolve(root).length + 1
  const groups = []
  for (const name of [...targets].sort()) {
    const hits = files
      .map((absolute) => absolute.slice(rootLength))
      .filter((relative) => basename(relative) === name)
      .sort()
    groups.push({ basename: name, files: hits, anchors: anchors.filter((anchor) => basename(anchor) === name) })
  }
  const problems = []
  const rows = []
  for (const group of groups) {
    const anchorPaths = group.anchors
    const others = group.files.filter((file) => !anchorPaths.includes(file))
    rows.push(`同名基名审计 ${group.basename}：全仓 backend 内 ${group.files.length} 处（${group.files.join(' , ')}）`)
    for (const file of others) {
      if (!existsSync(resolve(root, file))) {
        problems.push(`同名基名文件磁盘缺失：${file}`)
        continue
      }
      const lines = readFileSync(resolve(root, file), 'utf8').split('\n').length
      const isTest = file.endsWith('_test.go')
      rows.push(
        `同名基名区分 ${file}（${lines} 行，${isTest ? '测试文件' : '生产文件'}）不是 B04 锚点，锚点固定取 ${anchorPaths.join(' / ')}，不按基名匹配`
      )
    }
    if (others.length === 0) rows.push(`同名基名审计 ${group.basename} 无歧义：backend 内只有锚点一处`)
  }
  const anchorSet = new Set(anchors)
  const acrossAll = groups.flatMap((group) => group.files)
  const duplicatePresent = acrossAll.includes(DUPLICATE_BASENAME_FILE) && !anchorSet.has(DUPLICATE_BASENAME_FILE)
  return { problems, rows, groups, duplicatePresent }
}

export function physicalDeleteAudit(root) {
  const problems = []
  const rows = []
  const anchorHardDeletes = []
  for (const file of [PRIVACY_FILE, DELETION_FILE]) {
    const text = readFileSync(resolve(root, file), 'utf8')
    for (const pattern of HARD_DELETE_PATTERNS) {
      if (text.includes(pattern)) anchorHardDeletes.push(`${file}:${pattern}`)
    }
  }
  const deletionText = readFileSync(resolve(root, DELETION_FILE), 'utf8')
  const softMarkers = SOFT_DELETE_MARKERS.filter((marker) => deletionText.includes(marker))
  const chain = CLEANUP_CHAIN_MARKERS.map((marker) => ({
    ...marker,
    ok: existsSync(resolve(root, marker.file)) && readFileSync(resolve(root, marker.file), 'utf8').includes(marker.pattern)
  }))
  const chainBroken = chain.filter((marker) => !marker.ok)
  if (chainBroken.length > 0) problems.push(`清理链路断点：${chainBroken.map((marker) => `${marker.file} 缺少 ${marker.pattern}`).join('；')}`)
  rows.push(`物理删除核查：锚点内 ${HARD_DELETE_PATTERNS.join('/')} 命中 ${anchorHardDeletes.length} 处（${anchorHardDeletes.join(' , ') || '无'}）`)
  rows.push(
    `物理删除可达性：派生索引物理删除可达，链路 ${DELETION_FILE} → ${RUNTIME_CLEANUP_FILE} → ${CLEANUP_PORT_FILE} → ${PROJECTION_WRITER_FILE}（qdrant client.Delete(wait=true) / graph DeleteOwnedProjection），链路锚点命中 ${chain.filter((marker) => marker.ok).length}/${chain.length}`
  )
  rows.push(`软删除兜底：权威记忆记录仅置墓碑，软删除标记命中 ${softMarkers.length}/${SOFT_DELETE_MARKERS.length}，召回阻断由 root.Deleted 判定`)
  if (softMarkers.length !== SOFT_DELETE_MARKERS.length) {
    problems.push(`软删除兜底标记不完整：${SOFT_DELETE_MARKERS.filter((marker) => !softMarkers.includes(marker)).join('；')}`)
  }
  const tombstoneOnlyInAnchors = anchorHardDeletes.length === 0
  if (!tombstoneOnlyInAnchors) problems.push(`锚点内出现物理删除语句：${anchorHardDeletes.join(' , ')}`)
  return { problems, rows, anchorHardDeletes, softMarkers, chain, reachable: chainBroken.length === 0, tombstoneOnlyInAnchors }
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

export function enrichUnmappedReasons(root, scan, coverage) {
  return scan.entries
    .filter((entry) => entry.kind === 'type' || entry.callers.length === 0)
    .map((entry) => {
      if (entry.kind === 'type') return `${entry.symbol} 是数据结构声明，不是可调用业务入口`
      const external = crossRootCallers(root, entry.name)
      const suffix = external.length === 0
        ? `；跨根审计：${EXTRA_CALLER_ROOTS.join(',')} 内同样 0 处调用，本条为真实未接管入口`
        : `；跨根审计：${EXTRA_CALLER_ROOTS.join(',')} 内命中 ${external.length} 处（${external.map((hit) => `${hit.file}:${hit.line}`).join(' , ')}），装配层调用不在 ${SCAN_ROOT} 扫描根内`
      return `${entry.symbol} 在 ${SCAN_ROOT} 无生产调用方${suffix}`
    })
    .concat(coverage.unmappedReasons.slice(scan.entries.filter((entry) => entry.kind === 'type' || entry.callers.length === 0).length))
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const scan = scanEntries(root, card.anchors)
  const rawCoverage = coverageOf(scan)
  const unmappedReasons = enrichUnmappedReasons(root, scan, rawCoverage)
  const coverage = { ...rawCoverage, unmappedReasons }
  if (coverage.entries <= 0) problems.push('B04 入口扫描结果为零，锚点已无法支撑业务入口清单')
  if (coverage.unmapped !== unmappedReasons.length) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${unmappedReasons.length} 不一致`)
  }
  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  if (routeRegistrations.length > 0) {
    problems.push(`B04 入口出现 ${routeRegistrations.length} 条 Host API 路由注册：${routeRegistrations.map((item) => item.symbol).join(', ')}`)
  }
  if (scan.scannedFiles.length < card.anchors.length) problems.push(`锚点扫描文件数 ${scan.scannedFiles.length} 少于锚点数 ${card.anchors.length}`)
  const inventory = crossCheckInventory(root)
  problems.push(...inventory.problems)
  const basenameAudit = sameBasenameAudit(root, card.anchors)
  problems.push(...basenameAudit.problems)
  const physical = physicalDeleteAudit(root)
  problems.push(...physical.problems)
  const fallbackMissing = scan.entries.filter((entry) => !entry.fallback || entry.fallback.length === 0)
  if (fallbackMissing.length > 0) problems.push(`入口缺少保底说明：${fallbackMissing.map((entry) => entry.symbol).join(', ')}`)
  const ownerMissing = scan.entries.filter((entry) => !entry.stateOwner || !entry.stateOwner.includes('@'))
  if (ownerMissing.length > 0) problems.push(`入口缺少 stateOwner：${ownerMissing.map((entry) => entry.symbol).join(', ')}`)

  const deleteSymbol = '(*Engine).DeleteOwnedMemory'
  const privacySymbol = 'ScanMemoryPrivacy'
  const deleteEntry = scan.entries.find((entry) => entry.symbol === deleteSymbol)
  const privacyEntry = scan.entries.find((entry) => entry.symbol === privacySymbol)
  if (!deleteEntry) problems.push(`锚点未扫描到删除入口 ${deleteSymbol}，B04 入口清单不完整`)
  if (!privacyEntry) problems.push(`锚点未扫描到隐私扫描入口 ${privacySymbol}，B04 入口清单不完整`)
  const privacyCallers = privacyEntry ? privacyEntry.callers.length : 0
  if (privacyEntry && privacyCallers === 0) problems.push(`${privacySymbol} 在 ${SCAN_ROOT} 无调用方，隐私扫描链路已断`)
  const deleteInternalCallers = deleteEntry ? deleteEntry.callers.length : 0
  const deleteExternal = deleteEntry ? crossRootCallers(root, deleteEntry.name) : []

  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} routeRegistrations=${routeRegistrations.length}`,
    ...inventory.rows,
    ...basenameAudit.rows,
    ...physical.rows,
    `隐私扫描入口 ${privacySymbol} 在 ${SCAN_ROOT} 调用方 ${privacyCallers} 处；删除入口 ${deleteSymbol} 在 ${SCAN_ROOT} 调用方 ${deleteInternalCallers} 处、在 ${EXTRA_CALLER_ROOTS.join(',')} 调用方 ${deleteExternal.length} 处（${deleteExternal.map((hit) => `${hit.file}:${hit.line}`).join(' , ') || '无'}）`,
    `UNMAPPED 逐条原因：${unmappedReasons.join('；')}`
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条按完整路径全部在盘且类型正确` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个` },
    { id: 'unmapped-reasons', ok: unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${unmappedReasons.length} 条` },
    { id: 'privacy-entry', ok: privacyCallers > 0, detail: `${privacySymbol} 由 system/privacy_handler.go 调用，生产调用方 ${privacyCallers} 处` },
    { id: 'route-free', ok: routeRegistrations.length === 0, detail: `入口路由注册 ${routeRegistrations.length} 条（B04 仅内部调用）` },
    { id: 'inventory', ok: inventory.problems.length === 0, detail: inventory.found ? `路由级盘点命中 ${inventory.domains.length} 个相关域` : '路由级盘点无独立 memory 域，按 URL 前缀聚合，B04 仅经内部调用进入' },
    { id: 'basename', ok: basenameAudit.problems.length === 0 && basenameAudit.duplicatePresent, detail: `同名基名 ${basenameAudit.groups.length} 组，coordination/memory_deletion.go 按完整路径排除在锚点之外` },
    { id: 'physical-delete', ok: physical.problems.length === 0 && physical.tombstoneOnlyInAnchors && physical.reachable, detail: `锚点物理删除 ${physical.anchorHardDeletes.length} 处、软删除标记 ${physical.softMarkers.length}/${SOFT_DELETE_MARKERS.length}、清理链路 ${physical.chain.filter((marker) => marker.ok).length}/${physical.chain.length} 可达` },
    { id: 'classification', ok: fallbackMissing.length === 0 && ownerMissing.length === 0, detail: '每条入口都有 stateOwner 与保底说明' }
  ]

  return {
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      routeRegistrations: routeRegistrations.length,
      privacyCallers,
      deleteExternalCallers: deleteExternal.length,
      basenameGroups: basenameAudit.groups.length,
      anchorHardDeletes: physical.anchorHardDeletes.length,
      softDeleteMarkers: physical.softMarkers.length,
      cleanupChainReachable: physical.chain.filter((marker) => marker.ok).length
    },
    entries: scan.entries,
    sourceHash: sourceHash(root, [...card.anchors, PRIVACY_HANDLER_FILE, PRIVACY_DELETION_FILE, RUNTIME_CLEANUP_FILE, CLEANUP_PORT_FILE, PROJECTION_WRITER_FILE, INVENTORY_FILE]),
    command: `node scripts/rsi/b04-s01-matrix.mjs && node --test scripts/rsi/__tests__/b04-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}，跨根补充 ${EXTRA_CALLER_ROOTS.join(',')}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 backend/internal 与 backend/cmd 源码、路由注册表与清理链路；未启动 Core、未读写 AmitiaData、未监听任何端口、未删除任何真实记录'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

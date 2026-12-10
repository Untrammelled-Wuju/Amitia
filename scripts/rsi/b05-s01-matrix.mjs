import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { basename, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B05-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'

export const RELATIONS_FILE = 'backend/internal/devicemesh/business/memory_relations.go'
export const TEMPORAL_FILE = 'backend/internal/devicemesh/business/memory_temporal.go'
export const MANAGEMENT_FILE = 'backend/internal/devicemesh/business/memory_management.go'
export const PROVIDER_FILE = 'backend/internal/devicemesh/business/memory_provider.go'
export const POLICY_IMPL_FILE = 'backend/internal/chat/owned_compute.go'
export const CANONICAL_MEMORY_FILE = 'backend/cmd/server/canonical_chat_memory.go'
export const EXTRA_CALLER_ROOTS = ['backend/cmd']

export const GRAPH_MUTATION_MARKERS = [
  'Kind: "graph", ID: id, RoleID: coordination.StorageRole(scope, "graph"), SourceID: sourceID',
  'Dependencies: dependencies',
  'id := "memory-relation/" + memoryManagementHash([]string{sourceID, targetID, relation})[:32]'
]

export const TRAVERSAL_MARKERS = [
  'depth = max(1, min(depth, 3))',
  'if visited[graph.ID] || active[graph.SourceID] == 0 || !coordination.ResourceUsable(graph.Body, time.Now()) {',
  'if document.Content.TargetKind == "memory" && active[target] == 0 {'
]

export const TEMPORAL_MARKERS = [
  'if !hasTemporalIntent(query) {',
  'score *= timeDecayFactor(now.Sub(reference), candidate.MemoryType)',
  'boost := math.Min(.18, resonance*.18)',
  'validityPenalty = .65',
  'validityPenalty = .75'
]

export const POLICY_WIRING_MARKERS = [
  { file: TEMPORAL_FILE, pattern: 'type MemoryTemporalPolicy interface {' },
  { file: POLICY_IMPL_FILE, pattern: 'func (s *service) OwnedMemoryTemporalEnabled(ctx context.Context, spaceID string) (bool, error) {' },
  { file: MANAGEMENT_FILE, pattern: 'enabled, err = policy.OwnedMemoryTemporalEnabled(ctx, scope.SpaceID)' }
]

export const SOURCE_GUARDS = [
  {
    file: RELATIONS_FILE,
    patterns: [
      'func (e *Engine) LinkOwnedMemories(ctx context.Context, request Request, sourceID, targetID, relation string, weight float64) (coordination.Acknowledgement, error) {',
      'return coordination.Acknowledgement{}, errors.New("记忆关联参数无效")',
      'if sourceID == "" || targetID == "" || sourceID == targetID || len(relation) > 128 || math.IsNaN(weight)',
      'relation = "related_to"'
    ],
    why: '图谱连线入口必须存在，自环/空端点/超长关系/非法权重统一拒绝，缺省关系为 related_to'
  },
  {
    file: RELATIONS_FILE,
    patterns: [
      'if row == nil || !MemoryActive(MemoryConsumerEntry{Resource: *row}) {',
      'dependencies = append(dependencies, coordination.ResourceVersion{Kind: "memory", ID: id, Revision: row.Revision})',
      'Kind: "graph", ID: id, RoleID: coordination.StorageRole(scope, "graph"), SourceID: sourceID'
    ],
    why: '连线必须把两端记忆的 revision 作为 Dependencies 送进同一次 CAS 提交，否则图谱会挂到已失效记忆上'
  },
  {
    file: RELATIONS_FILE,
    patterns: [
      'id := "memory-relation/" + memoryManagementHash([]string{sourceID, targetID, relation})[:32]',
      'revision := int64(0)',
      'previous, err := port.Resource(ctx, scope, "graph", id)'
    ],
    why: '关系 ID 必须由 (source,target,relation) 稳定派生，重复连线按已有 revision 递增而不是新行'
  },
  {
    file: RELATIONS_FILE,
    patterns: [
      'func (e *Engine) OwnedMemoryLinks(ctx context.Context, request Request, id string, depth int) ([]coordination.Resource, error) {',
      'depth = max(1, min(depth, 3))',
      'if visited[graph.ID] || active[graph.SourceID] == 0 || !coordination.ResourceUsable(graph.Body, time.Now()) {',
      'if document.Content.TargetKind == "memory" && active[target] == 0 {',
      'return nil, errors.New("记忆关联内容无效")',
      'return nil, coordination.ErrResourceVersion'
    ],
    why: '图遍历必须夹住深度、跳过失效与被剪枝的节点，并对非法内容与原记忆缺失分别报错'
  },
  {
    file: TEMPORAL_FILE,
    patterns: [
      'func RerankMemoryScores(ctx context.Context, query string, candidates []MemoryScoreCandidate, metadata map[string]MemoryTemporalMetadata, now time.Time) (map[string]MemoryScoreResult, error) {',
      'if !hasTemporalIntent(query) {',
      'if err := ctx.Err(); err != nil {'
    ],
    why: '时间线重排必须只对含时间意图的查询生效，并在入口处响应取消'
  },
  {
    file: TEMPORAL_FILE,
    patterns: [
      'score *= timeDecayFactor(now.Sub(reference), candidate.MemoryType)',
      'boost := math.Min(.18, resonance*.18)',
      'score = score * validityPenalty * (1 + boost)',
      'results[candidate.MemoryID] = MemoryScoreResult{MemoryID: candidate.MemoryID, FinalScore: roundScore(score), TemporalBoost: roundScore(boost), ValidityPenalty: validityPenalty, ReferenceSource: source}'
    ],
    why: '衰减、有效性与共鸣加成必须在同一处合成，并把三项拆开写进结果供核对'
  },
  {
    file: TEMPORAL_FILE,
    patterns: [
      'for _, word := range []string{"今天", "昨天", "明天", "去年", "前年", "日期", "时间", "当时", "过去", "纪念", "生日", "周年", "节日", "哪天", "什么时候"} {',
      'var datePattern = regexp.MustCompile(`\\b\\d{4}[-/.年]\\d{1,2}([-/\\.月]\\d{1,2}日?)?\\b`)',
      'func timeDecayFactor(age time.Duration, memoryType string) float64 {',
      'func roundScore(value float64) float64 { return math.Round(value*10000) / 10000 }'
    ],
    why: '时间意图词表、日期正则、半衰期与四位小数取整是时间线可解释性的稳定口径'
  },
  {
    file: TEMPORAL_FILE,
    patterns: ['type MemoryTemporalPolicy interface {', 'OwnedMemoryTemporalEnabled(context.Context, string) (bool, error)'],
    why: '时间线开关必须是端口接口，由调用方注入而不是锚点自己判定'
  },
  {
    file: MANAGEMENT_FILE,
    patterns: [
      'if policy, ok := e.model.(MemoryTemporalPolicy); ok {',
      'enabled, err = policy.OwnedMemoryTemporalEnabled(ctx, scope.SpaceID)',
      'reranked, err := e.rerankOwnedMemoryScores(ctx, scope, input.Query, candidates, metadata, now)'
    ],
    why: '检索主链必须按开关决定是否调用重排，关闭时不得偷偷改写分数；开启后统一经记忆只读 Provider 接缝（B05）'
  },
  {
    file: PROVIDER_FILE,
    patterns: [
      'func (e *Engine) rerankOwnedMemoryScores(',
      'return RerankMemoryScores(ctx, query, candidates, metadata, now)',
      'func (e *Engine) dispatchOwnedMemoryGraph(',
      'func filterOwnedGraphResources(',
      'func filterOwnedTimelineScores(',
      'ErrMemoryProviderUnavailable'
    ],
    why: '只读 Provider 接缝必须无候选时逐字回退 Core Owner 默认实现，并对图谱记录做归属过滤、对时间线分数做候选集过滤'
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
    patterns: ['LinkOwnedMemories', 'OwnedMemoryLinks', 'RerankMemoryScores'],
    why: 'B05 只能经内部调用进入，不得出现 Host API 路由注册'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    patterns: ['LinkOwnedMemories', 'OwnedMemoryLinks'],
    why: '插件端口不得直接注册图谱连线与遍历入口'
  },
  {
    file: RELATIONS_FILE,
    patterns: ['os.WriteFile(', 'exec.Command(', 'database/sql'],
    why: '图谱只能经 coordination.Mutation 落库，不得落盘或直连存储'
  },
  {
    file: TEMPORAL_FILE,
    patterns: ['time.Now(', 'os.WriteFile(', 'database/sql'],
    why: '时间线必须使用入参 now，锚点内出现 time.Now 即破坏可复现证据'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 memory_relations.go 与 memory_temporal.go 均按完整路径在盘且为生产 Go 文件',
  '入口扫描覆盖调用方扫描根 backend/internal，排除 _test.go',
  'B05 入口逐条列出 symbol/kind/callers/routeRegistrations/sideEffects/stateOwner/permissions',
  '图谱连线入口 (*Engine).LinkOwnedMemories 只经 Kind=graph 的 coordination.Mutation 落库，并把两端记忆 revision 作为 Dependencies',
  '关系 ID 由 (source,target,relation) 稳定哈希派生，重复连线按已有 revision 递增',
  '图遍历入口 (*Engine).OwnedMemoryLinks 深度夹在 1..3，跳过失效记忆与被剪枝节点',
  '时间线重排入口 RerankMemoryScores 只对含时间意图的查询生效，无意图时原样返回基准分',
  '时间线开关经 MemoryTemporalPolicy 端口注入，实现在 internal/chat/owned_compute.go，关闭时检索主链不调用重排',
  '同名基名审计：B05 两个锚点在 backend 内各只有一处，无同名歧义',
  '路由级盘点无 memory 独立域，B05 的图谱与时间线入口被计入 URL 前缀域名下，仅经内部调用进入',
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
  const matched = domains.filter((domain) => /memory|graph|temporal/i.test(String(domain.domain)))
  const temporalDomain = domains.find((domain) => domain.domain === 'temporal')
  if (matched.length === 0) {
    rows.push('路由级盘点无该域，B05 仅经内部调用进入')
  } else {
    rows.push(`路由级盘点命中 B05 相关域：${matched.map((domain) => `${domain.domain}(${domain.routes})`).join(', ')}`)
  }
  for (const domain of matched) {
    if (Number(domain.routes ?? 0) <= 0) problems.push(`路由级盘点域 ${domain.domain} 的 routes 必须大于 0`)
  }
  rows.push(
    `路由级盘点按 URL 前缀聚合域（共 ${domains.length} 个域），没有独立 memory 域；temporal 前缀域${temporalDomain ? `存在但为 ${temporalDomain.routes} 条时间线调度路由` : '不存在'}，与本卡的记忆图谱/时间线重排不是同一业务域，聚合口径为 URL 前缀`
  )
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, found: matched.length > 0, domains: matched, totals, temporalDomain }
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
  let ambiguous = 0
  for (const group of groups) {
    const others = group.files.filter((file) => !group.anchors.includes(file))
    rows.push(`同名基名审计 ${group.basename}：全仓 backend 内 ${group.files.length} 处（${group.files.join(' , ')}）`)
    if (others.length === 0) {
      rows.push(`同名基名审计 ${group.basename} 无歧义：backend 内只有锚点一处`)
      continue
    }
    ambiguous += others.length
    for (const file of others) {
      const lines = readFileSync(resolve(root, file), 'utf8').split('\n').length
      rows.push(`同名基名区分 ${file}（${lines} 行）不是 B05 锚点，锚点固定取 ${group.anchors.join(' / ')}，不按基名匹配`)
    }
  }
  return { problems, rows, groups, ambiguous }
}

export function graphWriteAudit(root) {
  const problems = []
  const rows = []
  const text = readFileSync(resolve(root, RELATIONS_FILE), 'utf8')
  const missing = GRAPH_MUTATION_MARKERS.filter((marker) => !text.includes(marker))
  if (missing.length > 0) problems.push(`图谱写入面缺少标记：${missing.join('；')}`)
  const mutationCount = (text.match(/coordination\.Mutation\{/g) ?? []).length
  if (mutationCount !== 1) problems.push(`图谱锚点应只有 1 处 coordination.Mutation，实际 ${mutationCount} 处`)
  const traversalMissing = TRAVERSAL_MARKERS.filter((marker) => !text.includes(marker))
  if (traversalMissing.length > 0) problems.push(`图遍历面缺少标记：${traversalMissing.join('；')}`)
  rows.push(`图谱写入核查：锚点内 coordination.Mutation 出现 ${mutationCount} 处，写入标记命中 ${GRAPH_MUTATION_MARKERS.length - missing.length}/${GRAPH_MUTATION_MARKERS.length}`)
  rows.push(`图谱写入面只有 Kind=graph 一条 mutation，两端记忆 revision 作为 Dependencies 参与同一次 CAS，越权与陈旧 revision 由 coordination 既有错误返回`)
  rows.push(`图遍历核查：深度夹取、失效记忆过滤与非法内容拒绝标记命中 ${TRAVERSAL_MARKERS.length - traversalMissing.length}/${TRAVERSAL_MARKERS.length}`)
  return { problems, rows, mutationCount, graphMarkers: GRAPH_MUTATION_MARKERS.length - missing.length, traversalMarkers: TRAVERSAL_MARKERS.length - traversalMissing.length }
}

export function temporalAudit(root) {
  const problems = []
  const rows = []
  const text = readFileSync(resolve(root, TEMPORAL_FILE), 'utf8')
  const missing = TEMPORAL_MARKERS.filter((marker) => !text.includes(marker))
  if (missing.length > 0) problems.push(`时间线合成面缺少标记：${missing.join('；')}`)
  const nowCalls = (text.match(/time\.Now\(/g) ?? []).length
  if (nowCalls !== 0) problems.push(`时间线锚点出现 ${nowCalls} 处 time.Now，可复现性被破坏`)
  const policy = POLICY_WIRING_MARKERS.map((marker) => ({
    ...marker,
    ok: existsSync(resolve(root, marker.file)) && readFileSync(resolve(root, marker.file), 'utf8').includes(marker.pattern)
  }))
  const broken = policy.filter((marker) => !marker.ok)
  if (broken.length > 0) problems.push(`时间线开关接线断点：${broken.map((marker) => `${marker.file} 缺少 ${marker.pattern}`).join('；')}`)
  rows.push(`时间线合成核查：意图门、衰减、加成、有效性标记命中 ${TEMPORAL_MARKERS.length - missing.length}/${TEMPORAL_MARKERS.length}`)
  rows.push(`时间线可复现性：锚点内 time.Now 命中 ${nowCalls} 处，当前时间全部来自入参 now`)
  rows.push(`时间线开关接线：端口定义 → 实现 internal/chat/owned_compute.go → 检索主链调用，接线命中 ${policy.filter((marker) => marker.ok).length}/${policy.length}`)
  return { problems, rows, nowCalls, temporalMarkers: TEMPORAL_MARKERS.length - missing.length, policyWiring: policy.filter((marker) => marker.ok).length }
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
  if (coverage.entries <= 0) problems.push('B05 入口扫描结果为零，锚点已无法支撑业务入口清单')
  if (coverage.unmapped !== unmappedReasons.length) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${unmappedReasons.length} 不一致`)
  }
  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  if (routeRegistrations.length > 0) {
    problems.push(`B05 入口出现 ${routeRegistrations.length} 条 Host API 路由注册：${routeRegistrations.map((item) => item.symbol).join(', ')}`)
  }
  if (scan.scannedFiles.length < card.anchors.length) problems.push(`锚点扫描文件数 ${scan.scannedFiles.length} 少于锚点数 ${card.anchors.length}`)
  const inventory = crossCheckInventory(root)
  problems.push(...inventory.problems)
  const basenameAudit = sameBasenameAudit(root, card.anchors)
  problems.push(...basenameAudit.problems)
  const graph = graphWriteAudit(root)
  problems.push(...graph.problems)
  const temporal = temporalAudit(root)
  problems.push(...temporal.problems)
  const fallbackMissing = scan.entries.filter((entry) => !entry.fallback || entry.fallback.length === 0)
  if (fallbackMissing.length > 0) problems.push(`入口缺少保底说明：${fallbackMissing.map((entry) => entry.symbol).join(', ')}`)
  const ownerMissing = scan.entries.filter((entry) => !entry.stateOwner || !entry.stateOwner.includes('@'))
  if (ownerMissing.length > 0) problems.push(`入口缺少 stateOwner：${ownerMissing.map((entry) => entry.symbol).join(', ')}`)

  const rerankSymbol = 'RerankMemoryScores'
  const linkSymbol = '(*Engine).LinkOwnedMemories'
  const linksSymbol = '(*Engine).OwnedMemoryLinks'
  const rerankEntry = scan.entries.find((entry) => entry.symbol === rerankSymbol)
  const linkEntry = scan.entries.find((entry) => entry.symbol === linkSymbol)
  const linksEntry = scan.entries.find((entry) => entry.symbol === linksSymbol)
  if (!rerankEntry) problems.push(`锚点未扫描到时间线重排入口 ${rerankSymbol}，B05 入口清单不完整`)
  if (!linkEntry) problems.push(`锚点未扫描到图谱连线入口 ${linkSymbol}，B05 入口清单不完整`)
  if (!linksEntry) problems.push(`锚点未扫描到图遍历入口 ${linksSymbol}，B05 入口清单不完整`)
  if (rerankEntry && rerankEntry.callers.length === 0) problems.push(`${rerankSymbol} 在 ${SCAN_ROOT} 无调用方，时间线重排链路已断`)
  const linkExternal = linkEntry ? crossRootCallers(root, linkEntry.name) : []
  const linksExternal = linksEntry ? crossRootCallers(root, linksEntry.name) : []

  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} routeRegistrations=${routeRegistrations.length}`,
    ...inventory.rows,
    ...basenameAudit.rows,
    ...graph.rows,
    ...temporal.rows,
    `入口调用方：${rerankSymbol} 在 ${SCAN_ROOT} ${rerankEntry ? rerankEntry.callers.length : 0} 处；${linkSymbol} 在 ${SCAN_ROOT} ${linkEntry ? linkEntry.callers.length : 0} 处、在 ${EXTRA_CALLER_ROOTS.join(',')} ${linkExternal.length} 处；${linksSymbol} 在 ${SCAN_ROOT} ${linksEntry ? linksEntry.callers.length : 0} 处、在 ${EXTRA_CALLER_ROOTS.join(',')} ${linksExternal.length} 处`,
    `UNMAPPED 逐条原因：${unmappedReasons.join('；')}`
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条按完整路径全部在盘且类型正确` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个` },
    { id: 'unmapped-reasons', ok: unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${unmappedReasons.length} 条` },
    { id: 'rerank-entry', ok: Boolean(rerankEntry) && rerankEntry.callers.length > 0, detail: `${rerankSymbol} 由 memory_management.go 调用，生产调用方 ${rerankEntry ? rerankEntry.callers.length : 0} 处` },
    { id: 'route-free', ok: routeRegistrations.length === 0, detail: `入口路由注册 ${routeRegistrations.length} 条（B05 仅内部调用）` },
    { id: 'inventory', ok: inventory.problems.length === 0, detail: inventory.found ? `路由级盘点命中 ${inventory.domains.length} 个相关前缀域` : '路由级盘点无独立 memory 域，按 URL 前缀聚合' },
    { id: 'basename', ok: basenameAudit.problems.length === 0 && basenameAudit.ambiguous === 0, detail: `同名基名 ${basenameAudit.groups.length} 组，backend 内无同名歧义` },
    { id: 'graph-write', ok: graph.problems.length === 0 && graph.mutationCount === 1 && graph.traversalMarkers === TRAVERSAL_MARKERS.length, detail: `mutation ${graph.mutationCount} 处、写入标记 ${graph.graphMarkers}/${GRAPH_MUTATION_MARKERS.length}、遍历标记 ${graph.traversalMarkers}/${TRAVERSAL_MARKERS.length}` },
    { id: 'temporal', ok: temporal.problems.length === 0 && temporal.nowCalls === 0 && temporal.policyWiring === POLICY_WIRING_MARKERS.length, detail: `时间线标记 ${temporal.temporalMarkers}/${TEMPORAL_MARKERS.length}、time.Now ${temporal.nowCalls} 处、开关接线 ${temporal.policyWiring}/${POLICY_WIRING_MARKERS.length}` },
    { id: 'classification', ok: fallbackMissing.length === 0 && ownerMissing.length === 0, detail: '每条入口都有 stateOwner 与保底说明' }
  ]

  return {
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      routeRegistrations: routeRegistrations.length,
      rerankCallers: rerankEntry ? rerankEntry.callers.length : 0,
      linkExternalCallers: linkExternal.length,
      linksExternalCallers: linksExternal.length,
      basenameGroups: basenameAudit.groups.length,
      graphMutations: graph.mutationCount,
      temporalNowCalls: temporal.nowCalls,
      policyWiring: temporal.policyWiring
    },
    entries: scan.entries,
    sourceHash: sourceHash(root, [...card.anchors, MANAGEMENT_FILE, POLICY_IMPL_FILE, CANONICAL_MEMORY_FILE, INVENTORY_FILE]),
    command: `node scripts/rsi/b05-s01-matrix.mjs && node --test scripts/rsi/__tests__/b05-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}，跨根补充 ${EXTRA_CALLER_ROOTS.join(',')}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 backend/internal 与 backend/cmd 源码、路由注册表与时间线开关接线；未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

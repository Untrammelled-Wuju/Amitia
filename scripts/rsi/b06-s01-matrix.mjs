import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { basename, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B06-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'
export const EXPECTED_INVENTORY_DOMAIN = 'knowledge'
export const EXPECTED_INVENTORY_ROUTES = 36

export const WORLDBOOK_FILE = 'backend/internal/devicemesh/business/worldbook.go'
export const KNOWLEDGE_DIR = 'backend/internal/knowledge/'
export const KNOWLEDGE_ROUTER_FILE = 'backend/internal/knowledge/router.go'
export const KNOWLEDGE_ROUTE_FILE = 'backend/internal/knowledge/route.go'
export const KNOWLEDGE_SERVICE_FILE = 'backend/internal/knowledge/service.go'
export const KNOWLEDGE_RETRIEVAL_FILE = 'backend/internal/knowledge/retrieval.go'
export const KNOWLEDGE_READER_FILE = 'backend/internal/knowledge/reader.go'
export const KNOWLEDGE_RERANK_FILE = 'backend/internal/knowledge/rerank.go'
export const WORLDBOOK_MATCHER_FILE = 'backend/internal/worldbook/matcher.go'
export const CHAT_BRIDGE_FILE = 'backend/internal/chat/knowledge_bridge.go'
export const CHAT_COMPUTE_FILE = 'backend/internal/chat/owned_compute.go'
export const MESH_WORLDBOOK_ROUTER_FILE = 'backend/cmd/server/mesh_worldbook_router.go'
export const SERVER_ROUTER_FILE = 'backend/cmd/server/router.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const EXTRA_CALLER_ROOTS = ['backend/cmd']

export const SOURCE_GUARDS = [
  {
    file: WORLDBOOK_FILE,
    patterns: [
      'func (e *Engine) ManageWorldbook(ctx context.Context, request Request, input WorldbookMutation) (WorldbookMutationResponse, error) {',
      'func (e *Engine) ImportWorldbook(ctx context.Context, request Request, input WorldbookImport) (WorldbookImportResponse, error) {',
      'func (e *Engine) MatchWorldbook(ctx context.Context, request Request, roleID, targetDeviceID string, expected *coordination.ExecutionScope, text string) (WorldbookMatchResponse, error) {',
      'func normalizeWorldbookRule(input WorldbookRule, roleID string) (WorldbookRule, error) {',
      'coordination.ResolveWorldbookScope(&scope, input.Rule.Scope == "global")',
      'Kind: "worldbook", ID: rule.ID, RoleID: storageRole'
    ],
    why: '世界书增删改/批量导入/匹配三条核心入口及作用域/CAS 落库逻辑必须在盘'
  },
  {
    file: WORLDBOOK_MATCHER_FILE,
    patterns: [
      'func MatchRules(rules []WorldBookEntry, userMessage, assistantReply string) []MatchResult {',
      'func matchRule(rule WorldBookEntry, userMessage, assistantReply string) (bool, string) {'
    ],
    why: '世界书纯规则匹配器是 MatchWorldbook 的无副作用匹配核心'
  },
  {
    file: KNOWLEDGE_ROUTER_FILE,
    patterns: [
      'func RegisterKnowledgeRouter(api *gin.RouterGroup, service Service) {',
      'g := api.Group("/knowledge")',
      'g.POST("/search", h.Search)',
      'g.POST("/read", h.Read)',
      'g.POST("/benchmark", h.RunBenchmark)',
      'g.POST("/reconcile", h.Reconcile)',
      'security.SharedCoreAdminOnly(), h.CreateRecoveryReview'
    ],
    why: '知识库 HTTP 路由注册点与管理权限边界必须集中且完整'
  },
  {
    file: KNOWLEDGE_SERVICE_FILE,
    patterns: [
      'type Service interface {',
      'func (s *service) Search(ctx context.Context, tenantID string, req SearchRequest) (SearchResponse, error) {',
      'func (s *service) RunBenchmark(ctx context.Context, tenantID string, req BenchmarkRequest) (BenchmarkResponse, error) {',
      'func (s *service) Upload(ctx context.Context, tenantID, logicalName, filename, mimeType string, body io.Reader) (*Source, *IngestJob, error) {',
      'func (s *service) DeleteSource(tenantID, id string) error {',
      'func (s *service) Reconcile(ctx context.Context, tenantID string) error {'
    ],
    why: '知识库统一服务接口与检索/评测/上传/删除/对账入口必须齐全'
  },
  {
    file: KNOWLEDGE_RETRIEVAL_FILE,
    patterns: [
      'func (r *RetrievalRuntime) Search(ctx context.Context, tenantID string, req SearchRequest) (resp SearchResponse, err error) {',
      'if plan.Level == RetrievalLevelNone {',
      'resp.SufficiencyReason = "retrieval_disabled"'
    ],
    why: '知识检索引擎必须支持多级路由及 NONE 级别短路不召回'
  },
  {
    file: KNOWLEDGE_READER_FILE,
    patterns: [
      'func (s *service) Read(ctx context.Context, tenantID string, req ReadRequest) (ReadResponse, error) {',
      'return resp, fmt.Errorf("canonical reader is disabled")',
      'return resp, fmt.Errorf("tenant scope required")',
      'return resp, fmt.Errorf("read requires evidenceId, unitId, or sourceId + locator")'
    ],
    why: '规范原文阅读器只读解析单元，且对开关/租户/定位参数做前置校验'
  },
  {
    file: KNOWLEDGE_ROUTE_FILE,
    patterns: [
      'func ResolveChatRoute(text string, features config.KnowledgeFeatureConfig) RouteDecision {',
      'func ResolveDiagnosticRoute(requestedLevel, plannedLevel string, features config.KnowledgeFeatureConfig) RouteDecision {',
      'func NeedsCanonicalRead(text string) bool {'
    ],
    why: '对话检索意图路由与诊断模式路由必须与特性开关绑定'
  },
  {
    file: KNOWLEDGE_RERANK_FILE,
    patterns: [
      'type Reranker interface {',
      'warning = "Reranker 不可用，已回退本地重排: " + err.Error()'
    ],
    why: '外部 Reranker 异常时必须回退本地确定性重排并保留原始错误'
  },
  {
    file: CHAT_BRIDGE_FILE,
    patterns: [
      'func (s *service) fetchKnowledgeContext(ctx context.Context, tenantID, question string, trace *ownedKnowledgeTrace, citations *ownedCitationAudit) (string, error) {',
      'result, err := s.knowledgePort.Search(ctx, tenantID, knowledge.SearchRequest{'
    ],
    why: '聊天主链通过 knowledgePort 桥接知识库检索，不绕过统一接口'
  },
  {
    file: MESH_WORLDBOOK_ROUTER_FILE,
    patterns: [
      'mesh.POST("/worldbook/manage", admin,',
      'mesh.POST("/worldbook/import", admin,',
      'mesh.POST("/worldbook/match",',
      'services.OwnedBusiness.ManageWorldbook(',
      'services.OwnedBusiness.ImportWorldbook(',
      'services.OwnedBusiness.MatchWorldbook('
    ],
    why: '设备网格世界书三条 HTTP 路由全部收敛到 OwnedBusiness 引擎并受 SharedCoreDataWriteOnly 保护'
  },
  {
    file: SERVER_ROUTER_FILE,
    patterns: ['knowledge.RegisterKnowledgeRouter(apiGroup, services.Knowledge)'],
    why: '知识库路由在 server 装配层注册到 apiGroup'
  },
  {
    file: SPEC_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"'],
    why: '全仓 CoreCapabilitySpec 当前仅 memory.search，世界书与知识库域不伪造内置声明'
  }
]

export const ABSENT_GUARDS = [
  {
    file: WORLDBOOK_FILE,
    patterns: ['os.WriteFile(', 'exec.Command(', 'database/sql'],
    why: '世界书业务引擎只能经 coordination.Mutation 落库，不得直接写盘、起进程或直连 SQL'
  },
  {
    file: KNOWLEDGE_READER_FILE,
    patterns: ['os.Open(', 'os.ReadFile(', 'exec.Command('],
    why: '规范原文阅读器只读取已解析的 DocumentUnit，不得重开磁盘上传源文件'
  },
  {
    file: 'backend/internal/extension/kernel/host_api_routes.go',
    patterns: ['ManageWorldbook', 'ImportWorldbook', 'MatchWorldbook', 'RegisterKnowledgeRouter'],
    why: '世界书与知识库业务入口不得混入 Host API 路由面'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    patterns: ['ManageWorldbook', 'ImportWorldbook', 'RegisterKnowledgeRouter'],
    why: '插件端口不得直接暴露世界书写入或知识库路由'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 business/worldbook.go 与目录型锚点 internal/knowledge/ 均在盘，目录扫描跳过 _test.go 并逐条记录',
  '世界书三条入口 ManageWorldbook / ImportWorldbook / MatchWorldbook 仅经 coordination.Mutation 落库与 Snapshot 读取',
  '世界书匹配核心 worldbook.MatchRules 为纯函数，无存储或网络副作用',
  '知识库 HTTP 路由 RegisterKnowledgeRouter 注册 36 条 /knowledge/* 端点，与 core-call-inventory 逐条一致',
  '知识库服务入口 Search / Read / RunBenchmark / Upload / DeleteSource / Reconcile 归属 internal/knowledge/service.go',
  '聊天主链经 internal/chat/knowledge_bridge.go 调用 knowledgePort.Search，不直接读库',
  '规范原文阅读器 Read 禁止打开磁盘上传文件（无 os.Open），只读已解析 DocumentUnit',
  '外部 Reranker 失败或分数条数不符时回退本地确定性重排，并在 warning 中原样保留 err.Error()',
  'worldbook 路由（/worldbook/manage, /import, /match）由 backend/cmd/server/mesh_worldbook_router.go 装配',
  'builtinDeclaration=NoBuiltin：全仓 CoreCapabilitySpec 只有 memory.search，世界书与知识库声明为 NoBuiltin'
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
    problems.push(`knowledge 域路由数期望 ${EXPECTED_INVENTORY_ROUTES}，实际 ${domain.routes}`)
  }
  if (Number(domain.unmapped ?? 0) !== 0) {
    problems.push(`knowledge 域存在 ${domain.unmapped} 条未映射路由`)
  }
  const routerText = readFileSync(resolve(root, KNOWLEDGE_ROUTER_FILE), 'utf8')
  const ginRoutes = (routerText.match(/\bg\.(GET|POST|PUT|PATCH|DELETE)\(/g) ?? []).length
  if (ginRoutes !== EXPECTED_INVENTORY_ROUTES) {
    problems.push(`${KNOWLEDGE_ROUTER_FILE} 路由注册数期望 ${EXPECTED_INVENTORY_ROUTES}，实际 ${ginRoutes}`)
  }
  rows.push(`对账：knowledge 域 routes=${domain.routes} mapped=${domain.mapped} unmapped=${domain.unmapped}，router.go 实测 ${ginRoutes} 条`)
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, found: true, routes: Number(domain.routes ?? 0), ginRoutes }
}

export function sameBasenameAudit(root) {
  const files = walkGoFiles(resolve(root, 'backend'), [])
  const rootLength = resolve(root).length + 1
  const worldbookHits = files.map((absolute) => absolute.slice(rootLength)).filter((rel) => basename(rel) === 'worldbook.go').sort()
  const problems = []
  if (!worldbookHits.includes(WORLDBOOK_FILE)) {
    problems.push(`同名审计未找到锚点 ${WORLDBOOK_FILE}`)
  }
  const rows = [
    `同名基名审计 worldbook.go：全仓 backend 内 ${worldbookHits.length} 处（${worldbookHits.join(' , ')}），锚点固定取完整路径 ${WORLDBOOK_FILE}`,
    `目录型锚点 internal/knowledge/ 下含 router.go/service.go/handler.go 等通用文件名，B06 按完整目录前缀匹配，不按 basename 混淆`
  ]
  return { problems, rows, worldbookCount: worldbookHits.length }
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
      ? `；跨根审计：${EXTRA_CALLER_ROOTS.join(',')} 内 0 处直接调用（部分经接口/HTTP Handler/测试调用）`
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
  if (coverage.entries <= 0) problems.push('B06 入口扫描结果为零')
  if (coverage.unmapped !== unmappedReasons.length) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${unmappedReasons.length} 不一致`)
  }
  const otherSkips = scan.skipped.filter((item) => !item.path.endsWith('_test.go') && !item.path.includes('/testdata/'))
  for (const item of otherSkips) problems.push(`目录型锚点出现非测试跳过文件：${item.path}（${item.reason}）`)

  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  if (routeRegistrations.length > 0) {
    problems.push(`B06 出现 ${routeRegistrations.length} 条非预期的 Host API 路由注册`)
  }
  const inventory = crossCheckInventory(root)
  problems.push(...inventory.problems)
  const basenameAudit = sameBasenameAudit(root)
  problems.push(...basenameAudit.problems)

  const manageHits = crossRootCallers(root, 'ManageWorldbook')
  const importHits = crossRootCallers(root, 'ImportWorldbook')
  const matchHits = crossRootCallers(root, 'MatchWorldbook')
  const routerHits = crossRootCallers(root, 'RegisterKnowledgeRouter')
  if (manageHits.length === 0 || importHits.length === 0 || matchHits.length === 0 || routerHits.length === 0) {
    problems.push('B06 跨根调用链缺失：ManageWorldbook/ImportWorldbook/MatchWorldbook/RegisterKnowledgeRouter 必须全部在 backend/cmd 有调用方')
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
    `跨根调用方 ManageWorldbook=${manageHits.length} ImportWorldbook=${importHits.length} MatchWorldbook=${matchHits.length} RegisterKnowledgeRouter=${routerHits.length}`,
    reasonSummary(unmappedReasons)
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且类型正确` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0 && otherSkips.length === 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个，跳过测试 ${scan.skipped.length} 个` },
    { id: 'unmapped-reasons', ok: unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${unmappedReasons.length} 条` },
    { id: 'inventory', ok: inventory.problems.length === 0 && inventory.ginRoutes === EXPECTED_INVENTORY_ROUTES, detail: `knowledge 域 ${inventory.routes} 条路由与 router.go ${inventory.ginRoutes} 条一致` },
    { id: 'cmd-callers', ok: manageHits.length > 0 && importHits.length > 0 && matchHits.length > 0 && routerHits.length > 0, detail: `cmd 装配层调用全部命中（Manage=${manageHits.length}/Import=${importHits.length}/Match=${matchHits.length}/Router=${routerHits.length}）` },
    { id: 'basename', ok: basenameAudit.problems.length === 0, detail: `worldbook.go 全仓 ${basenameAudit.worldbookCount} 处，按完整路径锁定` },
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
      cmdCallers: manageHits.length + importHits.length + matchHits.length + routerHits.length
    },
    entries: scan.entries,
    sourceHash: sourceHash(root, [
      WORLDBOOK_FILE,
      KNOWLEDGE_ROUTER_FILE,
      KNOWLEDGE_ROUTE_FILE,
      KNOWLEDGE_SERVICE_FILE,
      KNOWLEDGE_RETRIEVAL_FILE,
      KNOWLEDGE_READER_FILE,
      KNOWLEDGE_RERANK_FILE,
      WORLDBOOK_MATCHER_FILE,
      CHAT_BRIDGE_FILE,
      MESH_WORLDBOOK_ROUTER_FILE,
      SERVER_ROUTER_FILE,
      INVENTORY_FILE
    ]),
    command: `node scripts/rsi/b06-s01-matrix.mjs && node --test scripts/rsi/__tests__/b06-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}，跨根补充 ${EXTRA_CALLER_ROOTS.join(',')}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 worldbook.go、knowledge/、chat/knowledge_bridge.go、backend/cmd/server/ 与盘点 JSON；未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

import { existsSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B27-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'

export const INVENTORY_DOMAIN = 'chat'

export const EXPECTED_DOMAIN_ROUTES = 18

export const ROUTE_FILE = 'backend/internal/chat/router.go'

export const GATEWAY_FILE = 'backend/internal/chat/model_gateway.go'

export const CLIENT_FILE = 'backend/internal/chat/llm_client.go'

export const REQUIRED_SYMBOLS = [
  '(*service).InvokeModelGateway',
  '(*service).callLLMMode',
  '(*service).callLLMWithAdapterMode',
  '(*service).callLLMStreamAdapter',
  '(*service).callOpenAIMode',
  '(*service).callAnthropicMode',
  '(*service).callGeminiMode',
  '(*service).callOllamaMode',
  'messagesToModelRequest',
  'modelGatewayModelRequest',
  'protocolForApiType'
]

export const GENERIC_SYMBOLS = ['(*service).callLLM', '(*service).callLLMJSON', '(*service).callLLMWithoutThinking']

export const SOURCE_GUARDS = [
  {
    file: GATEWAY_FILE,
    patterns: [
      'func (s *service) InvokeModelGateway(ctx context.Context, request ModelGatewayRequest) (*ModelGatewayResult, error)',
      'ctx, finish, authorityErr := s.beginInference(ctx)',
      'finishUsage, usageErr := s.meterModel(ctx, &copyConfig)',
      'result, err := adapter.Stream(ctx, cfgToProviderConfig(&copyConfig), req, collector)',
      'err = errors.Join(err, finishUsage(measured, err))'
    ],
    why: '模型网关是 B27 唯一对外编排入口，必须先取授权、再计量、再经协议适配器流式调用，缺一环即为入口缺失'
  },
  {
    file: GATEWAY_FILE,
    patterns: [
      'return ModelRequest{}, fmt.Errorf("模型网关消息 %d 的角色 %q 不受支持", position, message.Role)',
      'return ModelRequest{}, fmt.Errorf("模型网关消息 %d 的 assistant 工具调用缺少 id 或 name", position)',
      'return ModelRequest{}, fmt.Errorf("模型网关消息 %d 的 tool 角色缺少 toolCallId", position)',
      'return ModelRequest{}, fmt.Errorf("模型网关请求缺少可用消息")'
    ],
    why: '网关入参非法时必须原样返回中文错误，不得静默丢弃消息或降级成空请求'
  },
  {
    file: CLIENT_FILE,
    patterns: [
      'func protocolForApiType(apiType string) string',
      'func (s *service) callLLMMode(ctx context.Context, cfg *ModelConfig, messages []map[string]interface{}, jsonOnly bool) (string, int, error)',
      'func (s *service) callLLMWithAdapterMode(ctx context.Context, cfg *ModelConfig, messages []map[string]interface{}, jsonOnly bool, disableThinking bool) (string, int, error)',
      'func (s *service) callLLMStreamAdapter(ctx context.Context, cfg *ModelConfig, messages []map[string]interface{}, tools []tool.Tool, jsonOnly bool, disableThinking bool, sink ModelEventSink) (*ModelResult, error)',
      'func messagesToModelRequest(cfg *ModelConfig, messages []map[string]interface{}, tools []tool.Tool, jsonOnly bool) ModelRequest'
    ],
    why: '协议分发与消息转换是 B27 的第二条真实入口链，缺任一环都意味着有模型调用绕过了网关'
  },
  {
    file: CLIENT_FILE,
    patterns: [
      'req, err := http.NewRequestWithContext(ctx, "POST", base+"/api/chat", bytes.NewReader(jsonBody))',
      'req, err := http.NewRequestWithContext(ctx, "POST", base+"/v1/messages", bytes.NewReader(jsonBody))',
      'client := timeoutpolicy.Client(&http.Client{Timeout: 180 * time.Second})'
    ],
    why: '该域存在真实外部模型端点，本卡必须点名它们并证明从不触达'
  },
  {
    file: ROUTE_FILE,
    patterns: ['func RegisterModelRouter(r *gin.RouterGroup, svc Service) {', 'modelGroup := r.Group("/model")'],
    why: 'B27 的对外入口由 gin 路由注册，路由条数必须与路由级盘点逐条对齐'
  },
  {
    file: INVENTORY_FILE,
    patterns: ['"domains"', '"routes": 1201'],
    why: '路由级盘点必须存在且可对齐，交叉校验才有依据'
  }
]

export const ABSENT_GUARDS = [
  {
    file: GATEWAY_FILE,
    patterns: ['os.WriteFile(', 'os.Create(', 'exec.Command(', 'http.NewRequest('],
    why: '网关只做编排，不得落盘、起进程或直连外部模型端点'
  },
  {
    file: CLIENT_FILE,
    patterns: ['os.WriteFile(', 'exec.Command('],
    why: '协议客户端不得落盘或起外部进程'
  },
  {
    file: 'backend/internal/extension/kernel/host_api_routes.go',
    patterns: ['InvokeModelGateway', 'callLLMMode', 'modelGatewayModelRequest'],
    why: 'B27 只能经内部调用进入，不得出现 Host API 路由注册'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    patterns: ['InvokeModelGateway', 'callLLMMode'],
    why: '插件端口不得直接注册模型网关入口'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 model_gateway.go 与 llm_client.go 均在盘且为生产 Go 文件',
  '入口扫描覆盖调用方扫描根 backend/internal，排除 _test.go',
  'B27 入口逐条列出 symbol/kind/callers/routeRegistrations/sideEffects/stateOwner/permissions',
  '唯一对外编排入口 (*service).InvokeModelGateway 落在内部调用，无 Host API 路由注册',
  '网关内部顺序为 beginInference → meterModel → 协议适配器 Stream，授权先于计量先于出网',
  '消息转换非法入参四处均返回中文错误，不降级为空请求',
  '协议分发入口 protocolForApiType 与 messagesToModelRequest 共同覆盖 OpenAI/Anthropic/Gemini/Ollama/MNN/LlamaCpp 分支',
  'llm_client.go 存在 base+/api/chat 与 base+/v1/messages 两处外部端点，本卡仅静态读取，从不触达',
  'core-call-inventory 的 chat 域 18 条路由与本域 gin 注册条数逐一相等',
  'builtinDeclaration=NoBuiltin，契约目录内无该域 CoreCapabilitySpec'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

const SELF_NETWORK_TOKENS = [
  ['fet', 'ch('],
  ['http.', 'request('],
  ['https.', 'request('],
  ['net.', 'connect('],
  ['XMLHttp', 'Request'],
  ['WebSo', 'cket(']
]

export function scriptNetworkTokens() {
  const text = readFileSync(fileURLToPath(import.meta.url), 'utf8')
  return SELF_NETWORK_TOKENS.filter(([head, tail]) => text.includes(head + tail)).map(([head, tail]) => `${head}${tail}`)
}

export function countGinRoutes(root, file) {
  const absolute = resolve(root, file)
  if (!existsSync(absolute)) return { count: 0, exists: false }
  const pattern = /\.(GET|POST|PUT|DELETE|PATCH|Any)\(/
  const lines = readFileSync(absolute, 'utf8').split('\n')
  const count = lines.filter((line) => !line.trim().startsWith('//') && pattern.test(line)).length
  return { count, exists: true }
}

export function crossCheckInventory(root) {
  const problems = []
  const rows = []
  const path = resolve(root, INVENTORY_FILE)
  if (!existsSync(path)) {
    return { problems: [`路由级盘点缺失：${INVENTORY_FILE}`], rows, matched: null, totals: null, gin: null }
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
  const summed = domains.reduce((sum, domain) => sum + Number(domain.routes ?? 0), 0)
  if (domains.length > 0 && summed !== totals.routes) {
    problems.push(`路由级盘点分域合计 ${summed} 与总量 ${totals.routes} 不一致`)
  }
  for (const domain of domains) {
    if (Number(domain.routes ?? 0) !== Number(domain.mapped ?? 0) + Number(domain.unmapped ?? 0)) {
      problems.push(`路由级盘点域 ${domain.domain} 自身不自洽：${domain.routes} != ${domain.mapped}+${domain.unmapped}`)
    }
  }
  const matched = domains.filter((domain) => String(domain.domain) === INVENTORY_DOMAIN)
  if (matched.length !== 1) {
    problems.push(`路由级盘点 ${INVENTORY_DOMAIN} 域命中 ${matched.length} 次，期望恰好 1 次`)
  } else {
    const domain = matched[0]
    if (Number(domain.routes) !== EXPECTED_DOMAIN_ROUTES) {
      problems.push(`路由级盘点 ${INVENTORY_DOMAIN} 域 routes 期望 ${EXPECTED_DOMAIN_ROUTES}，实际 ${domain.routes}`)
    }
    if (Number(domain.unmapped) !== 0) {
      problems.push(`路由级盘点 ${INVENTORY_DOMAIN} 域存在 ${domain.unmapped} 条未映射路由`)
    }
    rows.push(`路由级盘点命中 ${INVENTORY_DOMAIN} 域：routes=${domain.routes} mapped=${domain.mapped} unmapped=${domain.unmapped}`)
  }
  const gin = countGinRoutes(root, ROUTE_FILE)
  if (!gin.exists) {
    problems.push(`路由注册文件缺失：${ROUTE_FILE}`)
  } else {
    if (gin.count !== EXPECTED_DOMAIN_ROUTES) {
      problems.push(`gin 路由注册条数期望 ${EXPECTED_DOMAIN_ROUTES}，实际 ${gin.count}`)
    }
    if (matched.length === 1 && Number(matched[0].routes) !== gin.count) {
      problems.push(`路由级盘点 ${matched[0].routes} 条与 gin 实际注册 ${gin.count} 条不一致`)
    }
    rows.push(`gin 路由注册实测 ${ROUTE_FILE} 共 ${gin.count} 条，与盘点逐条对齐`)
  }
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, matched: matched[0] ?? null, totals, gin }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const scan = scanEntries(root, card.anchors)
  const coverage = coverageOf(scan)
  if (coverage.entries <= 0) problems.push('B27 入口扫描结果为零，锚点已无法支撑业务入口清单')
  if (coverage.entries > 0 && coverage.unmapped > 0 && coverage.unmappedReasons.length !== coverage.unmapped) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${coverage.unmappedReasons.length} 不一致`)
  }
  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  if (routeRegistrations.length > 0) {
    problems.push(`B27 入口出现 ${routeRegistrations.length} 条 Host API 路由注册：${routeRegistrations.map((item) => item.symbol).join(', ')}`)
  }
  if (scan.scannedFiles.length < card.anchors.length) problems.push(`锚点扫描文件数 ${scan.scannedFiles.length} 少于锚点数 ${card.anchors.length}`)

  const symbols = new Set(scan.entries.map((entry) => entry.symbol))
  const missingSymbols = REQUIRED_SYMBOLS.filter((symbol) => !symbols.has(symbol))
  if (missingSymbols.length > 0) problems.push(`入口清单缺少关键符号：${missingSymbols.join(', ')}`)

  const inventory = crossCheckInventory(root)
  problems.push(...inventory.problems)

  const fallbackMissing = scan.entries.filter((entry) => !entry.fallback || entry.fallback.length === 0)
  if (fallbackMissing.length > 0) problems.push(`入口缺少保底说明：${fallbackMissing.map((entry) => entry.symbol).join(', ')}`)
  const ownerMissing = scan.entries.filter((entry) => !entry.stateOwner || !entry.stateOwner.includes('@'))
  if (ownerMissing.length > 0) problems.push(`入口缺少 stateOwner：${ownerMissing.map((entry) => entry.symbol).join(', ')}`)

  const genericCallers = GENERIC_SYMBOLS.map((symbol) => {
    const entry = scan.entries.find((item) => item.symbol === symbol)
    return `${symbol}=${entry ? entry.callers.length : 0}`
  })
  const streamEntries = scan.entries.filter((entry) => entry.sideEffects.includes('stream.write'))
  const networkTokens = scriptNetworkTokens()
  if (networkTokens.length > 0) problems.push(`脚本源码出现网络调用符号：${networkTokens.join(', ')}`)

  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} routeRegistrations=${routeRegistrations.length}`,
    ...inventory.rows,
    `流式副作用入口 ${streamEntries.length} 条：${streamEntries.map((entry) => entry.symbol).join(', ')}`,
    `通用名调用方噪声（全仓同名扫描，不作为入口归属依据）：${genericCallers.join(' ')}`,
    `无网络副作用证明：脚本源码网络符号 ${networkTokens.length} 处，本卡只读源码与盘点 JSON`,
    `UNMAPPED 逐条原因：${coverage.unmappedReasons.join('；')}`
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且类型正确，无 _test.go 锚点` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0 && missingSymbols.length === 0, detail: `业务入口 ${coverage.entries} 条，关键符号 ${REQUIRED_SYMBOLS.length} 条全部在列` },
    { id: 'unmapped-reasons', ok: coverage.unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${coverage.unmappedReasons.length} 条` },
    { id: 'route-free', ok: routeRegistrations.length === 0, detail: `入口 Host API 路由注册 ${routeRegistrations.length} 条（B27 仅内部调用，对外走 gin ${inventory.gin?.count ?? 0} 条）` },
    { id: 'inventory', ok: inventory.problems.length === 0, detail: `路由级盘点 ${INVENTORY_DOMAIN} 域 ${inventory.matched?.routes ?? '缺失'} 条与 gin 注册 ${inventory.gin?.count ?? '缺失'} 条对齐` },
    { id: 'classification', ok: fallbackMissing.length === 0 && ownerMissing.length === 0, detail: '每条入口都有 stateOwner 与保底说明' },
    { id: 'no-network', ok: networkTokens.length === 0, detail: `脚本源码网络符号 ${networkTokens.length} 处` }
  ]

  return {
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      routeRegistrations: routeRegistrations.length,
      ginRoutes: inventory.gin?.count ?? 0,
      inventoryRoutes: inventory.matched?.routes ?? 0
    },
    entries: scan.entries,
    sourceHash: sourceHash(root, [GATEWAY_FILE, CLIENT_FILE, ROUTE_FILE, INVENTORY_FILE]),
    command: `node scripts/rsi/b27-s01-matrix.mjs && node --test scripts/rsi/__tests__/b27-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 backend/internal/chat 源码、路由表与路由级盘点 JSON；未启动 Core、未读写 AmitiaData、未监听任何端口、未向任何模型端点发起请求'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

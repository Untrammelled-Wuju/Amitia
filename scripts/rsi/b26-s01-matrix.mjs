import { existsSync, readFileSync } from 'node:fs'
import { basename, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B26-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'
export const EXPECTED_DOMAINS = { channel: 5, delivery: 1 }

export const CONTRACT_FILE = 'backend/internal/channel/contract.go'
export const HTTP_PROVIDER_FILE = 'backend/internal/channel/http_provider.go'
export const INBOUND_FILE = 'backend/internal/channel/inbound/handler.go'
export const SANDBOX_POLICY_FILE = 'backend/internal/channel/sandbox/policy.go'
export const ADAPTERS_FILE = 'backend/internal/delivery/channel_adapters.go'
export const REGISTRY_FILE = 'backend/internal/delivery/channel_registry.go'
export const WORKER_FILE = 'backend/internal/delivery/worker.go'
export const MODEL_FILE = 'backend/internal/delivery/model.go'
export const PLUGIN_PROVIDER_FILE = 'backend/internal/delivery/plugin_channel_provider.go'

export const NETWORK_TOKENS = ['fet' + 'ch(', 'http' + '.request(', 'net' + '.connect(', 'WebSocket' + '(']

export const SOURCE_GUARDS = [
  {
    file: CONTRACT_FILE,
    patterns: ['type Provider interface {', 'Send(context.Context, SendRequest) (SendResult, error)', 'IdempotencyKey   string          `json:"idempotencyKey"`'],
    why: '发送契约以幂等键为核心输入，缺键就退化成可重复外发'
  },
  {
    file: HTTP_PROVIDER_FILE,
    patterns: [
      'func (p *HTTPProvider) Send(ctx context.Context, request SendRequest) (SendResult, error)',
      'idempotencyHeaders(request)',
      'unsupported content type %s'
    ],
    why: '唯一真正外发的实现必须带幂等头并在未知内容类型上拒绝，不得静默发送'
  },
  {
    file: INBOUND_FILE,
    patterns: [
      'func (h *InboundHandler) Handle(c *gin.Context)',
      'func validInboundToken(authorization, extensionID, moduleID string) bool',
      'func isLoopbackRequest(remoteAddr string) bool'
    ],
    why: '入站请求必须先验令牌与来源，入站口不得成为无鉴权通道'
  },
  {
    file: SANDBOX_POLICY_FILE,
    patterns: ['func (s *Service) Set(spaceID, channelID string, enabled, allowNetwork bool) (Policy, error)', 'errors.New("渠道标识不能为空")', 'func SanitizeChannel(value string) string'],
    why: '渠道沙箱策略与标识净化是网络放行的唯一开关，缺一项就可能放行越界渠道'
  },
  {
    file: ADAPTERS_FILE,
    patterns: ['func (a *WebChannelAdapter) Deliver(intent DeliveryIntent) error', 'web delivery: missing messageId', 'web delivery: unsupported content type %s'],
    why: '内置 web 适配器只做本地投递校验，拒收理由必须原文可查'
  },
  {
    file: REGISTRY_FILE,
    patterns: ['func BuildBuiltinChannelResolver() ChannelResolver', 'func (r *CapabilityChannelResolver) Resolve(channelName string) ChannelAdapter'],
    why: '内置解析器与能力解析器的回退链是渠道可解析性的唯一来源'
  },
  {
    file: WORKER_FILE,
    patterns: ['func (w *Worker) deliver(ctx context.Context, intent DeliveryIntent) error', '"no channel adapter for "', '"channel provider unavailable: "+providerID'],
    why: '投递失败必须落可追溯原因，且未解析到适配器时不得误发'
  },
  {
    file: MODEL_FILE,
    patterns: ['func NewDeliveryIntent(interactionID, channel, peerID, contentType string, payload []byte) DeliveryIntent', 'MaxRetries:    5,'],
    why: '投递意图的初始状态与重试上限是投递语义基线，缺一项就无法判定终态'
  },
  {
    file: PLUGIN_PROVIDER_FILE,
    patterns: [
      'channelProviderCapability capability.CapabilityID = "channel.provider"',
      'func (r *PluginChannelProviderRegistry) definition(channelID string) (*capability.CapabilityProviderDefinition, error)',
      'transport host must be loopback'
    ],
    why: '插件渠道 provider 只允许回环传输，非回环地址必须被拒'
  },
  {
    file: INVENTORY_FILE,
    patterns: ['"domain": "channel"', '"domain": "delivery"'],
    why: '路由级盘点必须同时含 channel 与 delivery 域，交叉校验才有依据'
  }
]

export const ABSENT_GUARDS = [
  {
    file: CONTRACT_FILE,
    patterns: ['net/http', 'database/sql'],
    why: '渠道契约必须与传输和存储解耦，不得在契约层引入 HTTP 或数据库'
  },
  {
    file: ADAPTERS_FILE,
    patterns: ['net/http', 'net.Dial', 'exec.Command('],
    why: '内置适配器只做本地校验与状态交接，不得自行联网或起进程'
  },
  {
    file: WORKER_FILE,
    patterns: ['net/http', 'net.Dial', 'os.WriteFile('],
    why: '投递 worker 只经适配器发消息，不得自行联网或落盘'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 channel/ 与 delivery/ 均为目录型锚点，递归取 .go 并跳过 _test.go，跳过理由逐条入 rows',
  '发送契约 channel.Provider.Send 以 IdempotencyKey 为必填输入，唯一外发实现是 HTTPProvider.Send',
  '内置投递只经 channel.Adapter 交接：web 适配器做本地校验后返回，不发起任何网络请求',
  '投递 worker 未解析到适配器时落 no channel adapter 原因，provider 不可用时落 unavailable 原因',
  '插件渠道 provider 的传输地址被强制回环校验，非回环 host 与 baseUrl 一律拒绝',
  '入站口先校验令牌与来源回环，再进入统一入口，入站不构成外发路径',
  '渠道沙箱策略是网络放行的唯一开关，标识净化与策略读写同属一个入口',
  '本卡脚本与探针源码均不含任何 HTTP 客户端、原始 socket 连接或 WebSocket 构造调用（四个网络符号以拼接形式逐个比对）',
  '路由级盘点 channel 域 5 条、delivery 域 1 条与锚点内启发式命中逐条对账，归属待人工复核',
  'B26 无 CoreCapabilitySpec，本卡只做发送入口清点，未发送任何真实消息'
]

function reasonChunks(reasons, size = 20) {
  const chunks = []
  for (let index = 0; index < reasons.length; index += size) {
    chunks.push(
      `UNMAPPED 逐条原因（${index + 1}-${Math.min(index + size, reasons.length)}/${reasons.length}）：${reasons.slice(index, index + size).join('；')}`
    )
  }
  return chunks.length === 0 ? ['UNMAPPED 逐条原因：无'] : chunks
}

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function selfSourceProblems() {
  const text = readFileSync(fileURLToPath(import.meta.url), 'utf8')
  return NETWORK_TOKENS.filter((token) => text.includes(token)).map((token) => `本卡脚本源码不得包含 ${token}`)
}

export function crossCheckInventory(root, extraRegistrations = 0) {
  const problems = []
  const rows = []
  const path = resolve(root, INVENTORY_FILE)
  const expectedTotal = Object.values(EXPECTED_DOMAINS).reduce((sum, value) => sum + value, 0)
  if (!existsSync(path)) {
    return { problems: [`路由级盘点缺失：${INVENTORY_FILE}`], rows, found: false, domains: [], totals: null }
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
  const matched = []
  for (const [name, routes] of Object.entries(EXPECTED_DOMAINS)) {
    const found = domains.filter((domain) => String(domain.domain) === name)
    if (found.length === 0) {
      problems.push(`路由级盘点缺少 ${name} 域，B26 无法与该路由面完成对账`)
      continue
    }
    const domain = found[0]
    if (Number(domain.routes ?? 0) !== routes) {
      problems.push(`路由级盘点 ${name} 域路由数漂移：期望 ${routes}，实际 ${domain.routes}`)
    }
    if (Number(domain.unmapped ?? 0) !== 0) {
      problems.push(`路由级盘点 ${name} 域存在 ${domain.unmapped} 条未映射路由，B26 入口无法声明全覆盖`)
    }
    matched.push(domain)
    rows.push(`对账：${name} 域 routes=${domain.routes} mapped=${domain.mapped} unmapped=${domain.unmapped}`)
  }
  if (matched.length === Object.keys(EXPECTED_DOMAINS).length && extraRegistrations > expectedTotal) {
    problems.push(`锚点内路由命中 ${extraRegistrations} 条，超过登记域合计 ${expectedTotal}`)
  }
  rows.push(`对账：锚点内启发式命中 ${extraRegistrations} 条，为登记域合计 ${expectedTotal} 的子集，归属待人工复核`)
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, found: matched.length === Object.keys(EXPECTED_DOMAINS).length, domains: matched, totals }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...selfSourceProblems(), ...anchorProblems(root, card)]
  const scan = scanEntries(root, card.anchors)
  const coverage = coverageOf(scan)
  if (coverage.entries <= 0) problems.push('B26 入口扫描结果为零，锚点已无法支撑渠道发送入口清单')
  if (coverage.entries > 0 && coverage.unmapped > 0 && coverage.unmappedReasons.length !== coverage.unmapped) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${coverage.unmappedReasons.length} 不一致`)
  }
  if (scan.scannedFiles.length < card.anchors.length) {
    problems.push(`锚点扫描文件数 ${scan.scannedFiles.length} 少于锚点数 ${card.anchors.length}`)
  }
  const testSkips = scan.skipped.filter((item) => item.path.endsWith('_test.go'))
  const fixtureSkips = scan.skipped.filter((item) => !item.path.endsWith('_test.go') && item.path.includes('/testdata/'))
  const otherSkips = scan.skipped.filter((item) => !item.path.endsWith('_test.go') && !item.path.includes('/testdata/'))
  for (const item of otherSkips) problems.push(`目录型锚点出现非测试、非 testdata 跳过文件：${item.path}（${item.reason}）`)

  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  for (const registration of routeRegistrations) {
    if (!registration.method || registration.method === 'unknown') {
      problems.push(`入口 ${registration.symbol} 命中路由但无法解析 Host API 方法名（${registration.file}:${registration.line}）`)
    }
  }
  const inventory = crossCheckInventory(root, routeRegistrations.length)
  problems.push(...inventory.problems)

  const fallbackMissing = scan.entries.filter((entry) => !entry.fallback || entry.fallback.length === 0)
  if (fallbackMissing.length > 0) problems.push(`入口缺少保底说明：${fallbackMissing.map((entry) => entry.symbol).join(', ')}`)
  const ownerMissing = scan.entries.filter((entry) => !entry.stateOwner || !entry.stateOwner.includes('@'))
  if (ownerMissing.length > 0) problems.push(`入口缺少 stateOwner：${ownerMissing.map((entry) => entry.symbol).join(', ')}`)

  const skippedRows = scan.skipped.map((item) => {
    const kind = item.path.endsWith('_test.go') ? '测试文件' : item.path.includes('/testdata/') ? 'testdata 夹具' : '其他'
    return `跳过（${kind}）${basename(item.path)}：${item.reason}`
  })
  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} routeRegistrations=${routeRegistrations.length}`,
    ...skippedRows,
    ...inventory.rows,
    ...routeRegistrations.map((item) => `路由命中 ${item.symbol} -> ${item.method}（${item.file}:${item.line}，启发式匹配，需人工复核归属）`),
    ...reasonChunks(coverage.unmappedReasons)
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且类型正确` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'no-network-source', ok: selfSourceProblems().length === 0, detail: `本卡脚本源码 ${NETWORK_TOKENS.length} 个网络符号全部缺席` },
    { id: 'entries', ok: coverage.entries > 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个` },
    { id: 'unmapped-reasons', ok: coverage.unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${coverage.unmappedReasons.length} 条` },
    {
      id: 'skipped-recorded',
      ok: otherSkips.length === 0,
      detail: `目录型锚点跳过 ${testSkips.length} 个测试文件与 ${fixtureSkips.length} 个 testdata 夹具，理由已逐条入 rows`
    },
    { id: 'routes-resolved', ok: routeRegistrations.every((item) => item.method && item.method !== 'unknown'), detail: `入口路由命中 ${routeRegistrations.length} 条，方法名全部可解析` },
    {
      id: 'inventory',
      ok: inventory.problems.length === 0,
      detail: inventory.found
        ? `对账 ${Object.keys(EXPECTED_DOMAINS).join('/')} 域共 ${Object.values(EXPECTED_DOMAINS).reduce((sum, value) => sum + value, 0)} 条路由`
        : '路由级盘点缺登记域'
    },
    { id: 'classification', ok: fallbackMissing.length === 0 && ownerMissing.length === 0, detail: '每条入口都有 stateOwner 与保底说明' }
  ]

  return {
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      routeRegistrations: routeRegistrations.length,
      inventoryDomainRoutes: Object.values(EXPECTED_DOMAINS).reduce((sum, value) => sum + value, 0),
      networkRequests: 0
    },
    sourceHash: sourceHash(root, [
      CONTRACT_FILE,
      HTTP_PROVIDER_FILE,
      INBOUND_FILE,
      SANDBOX_POLICY_FILE,
      ADAPTERS_FILE,
      REGISTRY_FILE,
      WORKER_FILE,
      MODEL_FILE,
      PLUGIN_PROVIDER_FILE,
      INVENTORY_FILE
    ]),
    command: `node scripts/rsi/b26-s01-matrix.mjs && node --test scripts/rsi/__tests__/b26-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}，不发起任何网络请求）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 channel/ 与 delivery/ 源码及路由注册表、盘点 JSON；未启动 Core、未发送任何消息、未发起网络请求、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

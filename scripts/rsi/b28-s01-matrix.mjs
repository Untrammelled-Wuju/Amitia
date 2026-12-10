import { existsSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B28-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'

export const INVENTORY_DOMAIN = 'asr'

export const EXPECTED_DOMAIN_ROUTES = 13

export const ROUTE_FILE = 'backend/internal/asr/asr.go'

export const SERVICE_FILE = 'backend/internal/asr/service.go'

export const RUNTIME_FILE = 'backend/internal/asr/runtime_recognizer.go'

export const REQUIRED_SYMBOLS = [
  'ActiveRuntimeConfig',
  'SupportsSegmentPCM',
  'RecognizePCM',
  'NewService',
  '(*service).Create',
  '(*service).Update',
  '(*service).Activate',
  '(*service).GetActiveConfig',
  '(*service).GetActiveApiKey',
  '(*service).TestConnection',
  '(*service).ListProviders'
]

export const GENERIC_SYMBOLS = ['(*service).List', '(*service).Delete']

export const SOURCE_GUARDS = [
  {
    file: SERVICE_FILE,
    patterns: [
      'type Service interface {',
      'func NewService(repo Repository) Service { return &service{repo: repo} }',
      'func (s *service) TestConnection(id int) error',
      'return fmt.Errorf("ASR配置不存在")',
      'return "", fmt.Errorf("没有激活的ASR配置")',
      'return fmt.Errorf("API Key未设置")'
    ],
    why: 'ASR 配置管理的业务入口与中文错误文案是 B28 的配置面契约，缺一条即为入口缺失'
  },
  {
    file: SERVICE_FILE,
    patterns: [
      'configs[i].HasApiKey = configs[i].ApiKey != ""',
      'configs[i].ApiKey = ""',
      'cfg.HasApiKey = cfg.ApiKey != ""',
      'cfg.ApiKey = ""'
    ],
    why: '对外返回值必须把凭据抹成空串只保留 HasApiKey，任何一处漏抹都会泄露 API Key'
  },
  {
    file: RUNTIME_FILE,
    patterns: [
      'func ActiveRuntimeConfig() (*AsrConfig, error)',
      'if asrService == nil {',
      'errors.New("ASR service is not initialized")',
      'func SupportsSegmentPCM(cfg *AsrConfig) bool',
      'func RecognizePCM(ctx context.Context, cfg *AsrConfig, pcm []byte, language string) (string, error)',
      'return "", errors.New("active ASR provider does not support private PCM segment recognition")'
    ],
    why: '识别运行时的三条入口必须存在，且不支持私有 PCM 段时必须原样报错而不是回落公网音频'
  },
  {
    file: RUNTIME_FILE,
    patterns: ['adapter := NewSegmentASRAdapter(cfg)', 'adapter.SetLanguage(strings.TrimSpace(language))', 'adapter.AppendPCM(pcm)', 'return adapter.Recognize(ctx)'],
    why: 'PCM 识别只能经段式适配器单一路径，任何旁路都意味着出现未登记的识别入口'
  },
  {
    file: ROUTE_FILE,
    patterns: [
      'const asrSubmitUri = "https://openspeech.bytedance.com/api/v3/auc/bigmodel/submit"',
      'func RegisterAsrRouter(r *gin.RouterGroup, ctx *app.AppContext) {',
      'func RegisterPublicAsrRouter(r gin.IRouter) {'
    ],
    why: '该域存在真实外部语音端点与 gin 路由注册，本卡必须点名端点并核对路由条数'
  },
  {
    file: INVENTORY_FILE,
    patterns: ['"domains"', '"routes": 1199'],
    why: '路由级盘点必须存在且可对齐，交叉校验才有依据'
  }
]

export const ABSENT_GUARDS = [
  {
    file: SERVICE_FILE,
    patterns: ['os.WriteFile(', 'exec.Command(', 'net/http'],
    why: '配置服务只做仓库读写与校验，不得落盘、起进程或发起网络请求'
  },
  {
    file: RUNTIME_FILE,
    patterns: ['os.WriteFile(', 'exec.Command(', 'net/http', '"asr.recognize"'],
    why: '识别运行时不得自带网络客户端，也不得出现伪造成内置能力的服务标识'
  },
  {
    file: 'backend/internal/extension/kernel/host_api_routes.go',
    patterns: ['RecognizePCM', 'ActiveRuntimeConfig', 'SupportsSegmentPCM'],
    why: 'B28 只能经内部调用进入，不得出现 Host API 路由注册'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    patterns: ['RecognizePCM', 'ActiveRuntimeConfig'],
    why: '插件端口不得直接注册语音识别入口'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 service.go 与 runtime_recognizer.go 均在盘且为生产 Go 文件',
  '入口扫描覆盖调用方扫描根 backend/internal，排除 _test.go',
  'B28 入口逐条列出 symbol/kind/callers/routeRegistrations/sideEffects/stateOwner/permissions',
  '配置面入口 NewService 与 9 个 Service 方法全部落在内部调用，无 Host API 路由注册',
  '对外返回一律抹掉 ApiKey 只保留 HasApiKey，四处抹除点齐全',
  '识别运行时入口 ActiveRuntimeConfig/SupportsSegmentPCM/RecognizePCM 三处齐全',
  '非私有 PCM 提供者必须原样返回不支持错误，不回落公网音频',
  'asr.go 存在 https://openspeech.bytedance.com/api/v3/auc/bigmodel/submit 外部端点，本卡仅静态读取，从不触达',
  'core-call-inventory 的 asr 域 13 条路由与本域 gin 注册条数逐一相等',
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
  if (coverage.entries <= 0) problems.push('B28 入口扫描结果为零，锚点已无法支撑业务入口清单')
  if (coverage.entries > 0 && coverage.unmapped > 0 && coverage.unmappedReasons.length !== coverage.unmapped) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${coverage.unmappedReasons.length} 不一致`)
  }
  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  if (routeRegistrations.length > 0) {
    problems.push(`B28 入口出现 ${routeRegistrations.length} 条 Host API 路由注册：${routeRegistrations.map((item) => item.symbol).join(', ')}`)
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
  const networkTokens = scriptNetworkTokens()
  if (networkTokens.length > 0) problems.push(`脚本源码出现网络调用符号：${networkTokens.join(', ')}`)

  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} routeRegistrations=${routeRegistrations.length}`,
    ...inventory.rows,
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
    { id: 'route-free', ok: routeRegistrations.length === 0, detail: `入口 Host API 路由注册 ${routeRegistrations.length} 条（B28 仅内部调用，对外走 gin ${inventory.gin?.count ?? 0} 条）` },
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
    sourceHash: sourceHash(root, [SERVICE_FILE, RUNTIME_FILE, ROUTE_FILE, INVENTORY_FILE]),
    command: `node scripts/rsi/b28-s01-matrix.mjs && node --test scripts/rsi/__tests__/b28-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 backend/internal/asr 源码、路由表与路由级盘点 JSON；未启动 Core、未读写 AmitiaData、未监听任何端口、未向 openspeech.bytedance.com 或任何语音服务发起请求'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B31-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'

export const INVENTORY_DOMAINS = [
  { domain: 'imagegen', routes: 8, routeFile: 'backend/internal/imagegen/router.go', anchored: true },
  { domain: 'imageintelligence', routes: 2, routeFile: 'backend/internal/imageintelligence/router.go', anchored: false }
]

export const CONTRACT_DIR = 'backend/internal/extension/kernel/plugincontract'

export const IMAGE_DIR = 'backend/internal/imagegen/'

export const PROVIDER_DIR = 'backend/internal/imageprovider/'

export const IMAGE_SERVICE = 'backend/internal/imagegen/service.go'

export const IMAGE_ROUTER = 'backend/internal/imagegen/router.go'

export const PROVIDER_API = 'backend/internal/imageprovider/provider.go'

export const PROVIDER_GATE = 'backend/internal/imageprovider/execution_gate.go'

export const PROVIDER_ERRORS = 'backend/internal/imageprovider/errors.go'

export const PROVIDER_PRICING = 'backend/internal/imageprovider/pricing.go'

export const ABSTRACTION_FILES = [
  'backend/internal/imagegen/configuration_context.go',
  'backend/internal/imagegen/handler.go',
  'backend/internal/imagegen/model.go',
  'backend/internal/imagegen/repository.go',
  'backend/internal/imagegen/router.go',
  'backend/internal/imagegen/service.go',
  'backend/internal/imageprovider/capabilities.go',
  'backend/internal/imageprovider/errors.go',
  'backend/internal/imageprovider/execution_gate.go',
  'backend/internal/imageprovider/pricing.go',
  'backend/internal/imageprovider/provider.go',
  'backend/internal/imageprovider/result.go',
  'backend/internal/imageprovider/defaultregistry/registry.go',
  'backend/internal/imageprovider/backgroundremoval/provider.go',
  'backend/internal/imageprovider/backgroundremoval/local/local.go',
  'backend/internal/imageprovider/backgroundremoval/local/cleanup.go'
]

export const ADAPTER_FILES = [
  'backend/internal/imageprovider/seedream/adapter.go',
  'backend/internal/imageprovider/stability/adapter.go',
  'backend/internal/imageprovider/tongyi/adapter.go',
  'backend/internal/imageprovider/cloudbridge/provider.go'
]

export const ENDPOINT_FILES = [...ADAPTER_FILES, IMAGE_SERVICE, 'backend/internal/imageprovider/defaultregistry/registry.go']

export const REQUIRED_ENDPOINTS = [
  'https://ark.cn-beijing.volces.com/api/v3',
  'https://api.stability.ai/v2beta',
  'https://dashscope.aliyuncs.com/api/v1',
  'https://api.openai.com/v1',
  'https://api.siliconflow.cn/v1',
  'https://open.bigmodel.cn/api/paas/v4'
]

export const DOMAIN_CONTRACT_TOKENS = ['"imagegen.', '"image.', 'CoreImage', 'imageGenerate']

export const GENERIC_ENTRY_NAMES = [
  'New',
  'List',
  'Get',
  'Create',
  'Update',
  'Delete',
  'Query',
  'Submit',
  'Cancel',
  'Register',
  'Resolve',
  'Describe',
  'Capabilities',
  'ValidateConfig',
  'Probe',
  'Error',
  'Unwrap'
]

export const REQUIRED_SYMBOLS = [
  'RegisterImageGenRouter',
  'Service',
  'NewService',
  '(*service).List',
  '(*service).GetByID',
  '(*service).GetRuntimeByID',
  '(*service).Create',
  '(*service).Update',
  '(*service).Delete',
  '(*service).Activate',
  '(*service).GetActive',
  '(*service).TestConnection',
  '(*service).ListProviders',
  '(*service).requireProvider',
  'normalizeConfigUpdates',
  'redactConfigForResponse',
  'ImageGenConfig',
  'Repository',
  'Handler',
  'NewHandler',
  '(*Handler).TestConnection',
  '(*Handler).GetProviders',
  'ImageGenerationProvider',
  'ExtendedProvider',
  'ConnectionProbe',
  'Registry',
  'NewRegistry',
  '(*Registry).Register',
  '(*Registry).RegisterWithDescriptor',
  '(*Registry).Resolve',
  '(*Registry).Select',
  '(*Registry).Describe',
  'NormalizeProviderName',
  'ExecutionGate',
  'NewExecutionGate',
  '(*ExecutionGate).Acquire',
  '(*ExecutionGate).Release',
  '(*ExecutionGate).Close',
  'LocalProvider',
  'NewLocalProvider',
  '(*Adapter).Submit',
  '(*Adapter).Query',
  '(*Adapter).Cancel',
  '(*Adapter).Probe',
  'ProviderError',
  'ClassifyHTTPError',
  'NewPricingCatalog',
  '(*PricingCatalog).Estimate',
  '(*Provider).DescribeConfig'
]

export const SOURCE_GUARDS = [
  {
    file: IMAGE_SERVICE,
    patterns: [
      'type Service interface {',
      'func NewService(repo Repository, registry *imageprovider.Registry) Service {',
      'func (s *service) TestConnection(ctx context.Context, id int) (map[string]interface{}, error) {',
      'func (s *service) requireProvider(apiType string) error {',
      'func (s *service) ListProviders() []ProviderInfo {'
    ],
    why: '生图配置服务与 10 个 Service 方法是 B31 的业务面契约，缺一条即为入口缺失'
  },
  {
    file: IMAGE_SERVICE,
    patterns: ['cfg.HasApiKey = cfg.ApiKey != ""', 'cfg.ApiKey = ""', 'func redactConfigForResponse(cfg *ImageGenConfig) {'],
    why: '对外返回必须把 ApiKey 抹成空串只保留 HasApiKey，任何一处漏抹都会泄露云服务凭据'
  },
  {
    file: IMAGE_SERVICE,
    patterns: [
      'return fmt.Errorf("生图 Provider 不能为空")',
      'return fmt.Errorf("生图 Provider Registry 不可用")',
      'return fmt.Errorf("生图 Provider %s 未注册", name)',
      'return nil, fmt.Errorf("生图模型配置不存在: %w", err)',
      'return nil, fmt.Errorf("API Key未配置")'
    ],
    why: '生图 Provider 解析失败与配置缺失必须原样透传中文错误，不得静默回落或改写成固定文案'
  },
  {
    file: IMAGE_SERVICE,
    patterns: ['func normalizeConfigUpdates(updates map[string]interface{}) map[string]interface{} {', 'allowed := map[string]bool{"name": true, "api_type": true'],
    why: '入参归一化只放行白名单列，api_key 空串不得覆盖既有凭据'
  },
  {
    file: IMAGE_ROUTER,
    patterns: ['func RegisterImageGenRouter(r *gin.RouterGroup, svc Service) {', 'g := r.Group("/imagegen")', 'security.SharedCoreAdminOnly()'],
    why: '该域存在真实 gin 路由注册且配置面强制 SharedCoreAdminOnly，本卡必须点名路由条数与鉴权算子'
  },
  {
    file: PROVIDER_API,
    patterns: [
      'type ImageGenerationProvider interface {',
      'type Registry struct {',
      'func NormalizeProviderName(name string) string {',
      'if provider, ok := r.Resolve("cloud_core"); ok {'
    ],
    why: 'Provider 抽象与注册表是 B31 的能力面契约，空 Key 时必须退到 cloud_core 而不是任意外部 provider'
  },
  {
    file: PROVIDER_GATE,
    patterns: ['type ExecutionGate struct {', 'func NewExecutionGate(maxPerKey, ratePerSec int) *ExecutionGate {', 'func (g *ExecutionGate) Acquire(ctx context.Context, key string) error {', 'func (g *ExecutionGate) Close() {'],
    why: '并发与速率闸必须先于外部调用生效，闸门存在是"不误发请求"的结构前提'
  },
  {
    file: PROVIDER_ERRORS,
    patterns: ['func ClassifyHTTPError(status int, body string) *ProviderError {', 'func IsRetriable(err error) bool {'],
    why: '外部云错误必须按可重试/不可重试分类，分类函数缺失即无法断言错误面'
  },
  {
    file: PROVIDER_PRICING,
    patterns: ['func NewPricingCatalog() *PricingCatalog {', 'func (c *PricingCatalog) Estimate('],
    why: '计价目录是生图成本面的唯一出处，缺失即无法核对'
  },
  {
    file: INVENTORY_FILE,
    patterns: ['"domains"', '"routes": 1199'],
    why: '路由级盘点必须存在且可对齐，交叉校验才有依据'
  }
]

export const ABSENT_GUARDS = [
  {
    file: IMAGE_SERVICE,
    patterns: ['net/http', 'os.WriteFile(', 'exec.Command(', 'database/sql', '"imagegen.generate"'],
    why: '配置服务只做仓库读写与 Provider 解析，不得自带 HTTP 客户端、落盘、起进程或伪造内置服务标识'
  },
  {
    file: IMAGE_ROUTER,
    patterns: ['net/http', 'host_api', '"imagegen.generate"'],
    why: '生图路由只做 gin 注册，不得自行拨号，也不得出现内置服务标识'
  },
  {
    file: PROVIDER_API,
    patterns: ['net/http', 'os.WriteFile(', '"imagegen.generate"'],
    why: 'Provider 抽象层不得自带 HTTP 客户端，网络着落只能发生在具体适配器内'
  },
  {
    file: PROVIDER_GATE,
    patterns: ['net/http'],
    why: '并发闸只做内存计数，不得自行建连'
  },
  {
    file: 'backend/internal/extension/kernel/host_api_routes.go',
    patterns: ['RegisterImageGenRouter', 'imagegen', 'imageprovider', 'NormalizeProviderName'],
    why: 'B31 只能经本域 gin 路由进入，不得出现 Host API 路由注册'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    patterns: ['RegisterImageGenRouter', 'imagegen', 'imageprovider'],
    why: '插件端口不得直接注册生图入口'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 imagegen/ 与 imageprovider/ 均为目录型锚点，递归扫描非测试 Go 文件',
  '入口扫描覆盖调用方扫描根 backend/internal，排除 _test.go，并逐条登记 skipped 原因',
  'B31 入口逐条列出 symbol/kind/callers/routeRegistrations/sideEffects/stateOwner/permissions',
  '配置面入口 NewService 与 10 个 Service 方法全部落在内部调用，无 Host API 路由注册',
  '对外返回一律抹掉 ApiKey 只保留 HasApiKey，抹除点集中在 redactConfigForResponse',
  'Provider 解析唯一出口 requireProvider/registry.Select：未注册即原样报错，空 Key 退 cloud_core',
  '抽象层与配置面 16 个非测试 Go 文件零 net/http；真实拨号只落在 seedream/stability/tongyi/cloudbridge 四个适配器',
  'imagegen 域 6 条外部云端点仅作为字面常量被读取，本卡从不解析域名、从不建连',
  'core-call-inventory 的 imagegen 域 8 条与 imageintelligence 域 2 条分别与本域 gin 注册对齐（后者为邻域，B31 锚点不认领）',
  'builtinDeclaration=NoBuiltin，契约目录内无该域 CoreCapabilitySpec'
]

const SELF_NETWORK_TOKENS = [
  ['fet', 'ch('],
  ['http.', 'request('],
  ['https.', 'request('],
  ['net.', 'connect('],
  ['XMLHttp', 'Request'],
  ['WebSo', 'cket(']
]

const SELF_SPAWN_TOKENS = ['child' + '_process', 'spawn' + 'Sync(']

export function scriptNetworkTokens() {
  const text = readFileSync(fileURLToPath(import.meta.url), 'utf8')
  return SELF_NETWORK_TOKENS.filter(([head, tail]) => text.includes(head + tail)).map(([head, tail]) => `${head}${tail}`)
}

export function scriptSpawnTokens() {
  const text = readFileSync(fileURLToPath(import.meta.url), 'utf8')
  return SELF_SPAWN_TOKENS.filter((token) => text.includes(token))
}

export function countGinRoutes(root, file) {
  const absolute = resolve(root, file)
  if (!existsSync(absolute)) return { count: 0, exists: false }
  const pattern = /\.(GET|POST|PUT|DELETE|PATCH|Any)\(/
  const lines = readFileSync(absolute, 'utf8').split('\n')
  const count = lines.filter((line) => !line.trim().startsWith('//') && pattern.test(line)).length
  return { count, exists: true }
}

export function externalEndpoints(root) {
  const found = new Set()
  for (const file of ENDPOINT_FILES) {
    const absolute = resolve(root, file)
    if (!existsSync(absolute)) continue
    for (const match of readFileSync(absolute, 'utf8').matchAll(/https:\/\/[A-Za-z0-9._/-]+/g)) found.add(match[0])
  }
  return [...found].sort()
}

export function scanNetworkPosture(root) {
  const clean = []
  const dirty = []
  const missing = []
  for (const file of ABSTRACTION_FILES) {
    const absolute = resolve(root, file)
    if (!existsSync(absolute)) {
      missing.push(file)
      continue
    }
    if (readFileSync(absolute, 'utf8').includes('net/http')) dirty.push(file)
    else clean.push(file)
  }
  const adapters = []
  for (const file of ADAPTER_FILES) {
    const absolute = resolve(root, file)
    if (!existsSync(absolute)) {
      missing.push(file)
      continue
    }
    if (readFileSync(absolute, 'utf8').includes('net/http')) adapters.push(file)
  }
  return { clean, dirty, adapters, missing }
}

export function scanDomainContract(root) {
  const absolute = resolve(root, CONTRACT_DIR)
  if (!existsSync(absolute)) return { files: [], hits: [] }
  const files = readdirSync(absolute, { withFileTypes: true })
    .filter((item) => item.isFile() && item.name.endsWith('.go') && !item.name.endsWith('_test.go'))
    .map((item) => item.name)
    .sort()
  const hits = []
  for (const name of files) {
    const text = readFileSync(resolve(absolute, name), 'utf8')
    for (const token of DOMAIN_CONTRACT_TOKENS) {
      if (text.includes(token)) hits.push(`${name} ${token}`)
    }
  }
  return { files, hits }
}

export function crossCheckInventory(root) {
  const problems = []
  const rows = []
  const checked = []
  const path = resolve(root, INVENTORY_FILE)
  if (!existsSync(path)) {
    return { problems: [`路由级盘点缺失：${INVENTORY_FILE}`], rows, checked, totals: null }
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
  for (const expected of INVENTORY_DOMAINS) {
    const matched = domains.filter((domain) => String(domain.domain) === expected.domain)
    if (matched.length !== 1) {
      problems.push(`路由级盘点 ${expected.domain} 域命中 ${matched.length} 次，期望恰好 1 次`)
      checked.push({ domain: expected.domain, inventoryRoutes: null, ginRoutes: null, anchored: expected.anchored })
      continue
    }
    const domain = matched[0]
    if (Number(domain.routes) !== expected.routes) {
      problems.push(`路由级盘点 ${expected.domain} 域 routes 期望 ${expected.routes}，实际 ${domain.routes}`)
    }
    if (Number(domain.unmapped) !== 0) {
      problems.push(`路由级盘点 ${expected.domain} 域存在 ${domain.unmapped} 条未映射路由`)
    }
    const gin = countGinRoutes(root, expected.routeFile)
    if (!gin.exists) {
      problems.push(`路由注册文件缺失：${expected.routeFile}`)
    } else if (gin.count !== expected.routes) {
      problems.push(`${expected.routeFile} gin 路由注册条数期望 ${expected.routes}，实际 ${gin.count}`)
    } else if (Number(domain.routes) !== gin.count) {
      problems.push(`路由级盘点 ${domain.routes} 条与 gin 实际注册 ${gin.count} 条不一致`)
    }
    const claim = expected.anchored ? '本卡锚点认领' : '邻域，B31 锚点不认领但需对账'
    rows.push(
      `路由级盘点命中 ${expected.domain} 域：routes=${domain.routes} mapped=${domain.mapped} unmapped=${domain.unmapped}，gin 实测 ${expected.routeFile} 共 ${gin.count} 条（${claim}）`
    )
    checked.push({ domain: expected.domain, inventoryRoutes: Number(domain.routes), ginRoutes: gin.count, anchored: expected.anchored })
  }
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, checked, totals }
}

export function routeNoise(scan) {
  const noise = []
  for (const entry of scan.entries) {
    if (entry.routeRegistrations.length === 0) continue
    noise.push({ symbol: entry.symbol, file: entry.file, count: entry.routeRegistrations.length, generic: GENERIC_ENTRY_NAMES.includes(entry.name) })
  }
  return noise
}

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const scan = scanEntries(root, card.anchors)
  const coverage = coverageOf(scan)
  if (coverage.entries <= 0) problems.push('B31 入口扫描结果为零，锚点已无法支撑业务入口清单')
  if (coverage.entries > 0 && coverage.unmapped > 0 && coverage.unmappedReasons.length !== coverage.unmapped) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${coverage.unmappedReasons.length} 不一致`)
  }
  if (scan.scannedFiles.length < 2) problems.push(`目录型锚点应至少扫出 2 个 Go 文件，实际 ${scan.scannedFiles.length}`)
  if (scan.skipped.length === 0) problems.push('目录型锚点必须登记 skipped 原因，实际为空')

  const noise = routeNoise(scan)
  const realRegistrations = noise.filter((item) => !item.generic)
  if (realRegistrations.length > 0) {
    problems.push(`B31 入口出现 ${realRegistrations.length} 条非通用名的 Host API 路由注册：${realRegistrations.map((item) => item.symbol).join(', ')}`)
  }

  const symbols = new Set(scan.entries.map((entry) => entry.symbol))
  const missingSymbols = REQUIRED_SYMBOLS.filter((symbol) => !symbols.has(symbol))
  if (missingSymbols.length > 0) problems.push(`入口清单缺少关键符号：${missingSymbols.join(', ')}`)

  const inventory = crossCheckInventory(root)
  problems.push(...inventory.problems)

  const fallbackMissing = scan.entries.filter((entry) => !entry.fallback || entry.fallback.length === 0)
  if (fallbackMissing.length > 0) problems.push(`入口缺少保底说明：${fallbackMissing.map((entry) => entry.symbol).join(', ')}`)
  const ownerMissing = scan.entries.filter((entry) => !entry.stateOwner || !entry.stateOwner.includes('@'))
  if (ownerMissing.length > 0) problems.push(`入口缺少 stateOwner：${ownerMissing.map((entry) => entry.symbol).join(', ')}`)

  const posture = scanNetworkPosture(root)
  if (posture.missing.length > 0) problems.push(`网络面清点文件缺失：${posture.missing.join(', ')}`)
  if (posture.dirty.length > 0) problems.push(`抽象层与配置面不得自带 HTTP 客户端：${posture.dirty.join(', ')}`)
  if (posture.adapters.length !== ADAPTER_FILES.length) {
    problems.push(`真实云适配器应全部登记为拨号方，期望 ${ADAPTER_FILES.length} 个，实际 ${posture.adapters.length} 个`)
  }

  const endpoints = externalEndpoints(root)
  const missingEndpoints = REQUIRED_ENDPOINTS.filter((endpoint) => !endpoints.includes(endpoint))
  if (missingEndpoints.length > 0) problems.push(`外部云端点登记缺失：${missingEndpoints.join(', ')}`)

  const contract = scanDomainContract(root)
  if (contract.hits.length > 0) problems.push(`契约目录出现 B31 相关 spec 痕迹：${contract.hits.join(', ')}`)

  const networkTokens = scriptNetworkTokens()
  const spawnTokens = scriptSpawnTokens()
  if (networkTokens.length > 0) problems.push(`脚本源码出现网络调用符号：${networkTokens.join(', ')}`)
  if (spawnTokens.length > 0) problems.push(`脚本源码出现子进程符号：${spawnTokens.join(', ')}`)

  const skippedRows = scan.skipped.map((item) => `${item.path.slice(root.length + 1)}→${item.reason}`)
  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length}`,
    ...inventory.rows,
    `外部端点静态登记 ${endpoints.length} 条：${endpoints.join(' ')}`,
    `网络面清点：抽象层与配置面 ${posture.clean.length} 个文件零 net/http；真实拨号方 ${posture.adapters.length} 个：${posture.adapters.join(' ')}`,
    `契约目录扫描 ${contract.files.length} 个非测试 Go 文件，image 域痕迹 ${contract.hits.length} 处`,
    `通用名路由命中噪声（全仓同名扫描，不作为入口归属依据）：${noise.map((item) => `${item.file}:${item.symbol}=${item.count}`).join(' ')}`,
    `skipped 逐条原因：${skippedRows.join('；')}`,
    `无网络副作用证明：脚本源码网络符号 ${networkTokens.length} 处、子进程符号 ${spawnTokens.length} 处；本卡无 go test、无子进程，6 条外部端点仅作为字面常量被读取`,
    `UNMAPPED 逐条原因：${coverage.unmappedReasons.join('；')}`
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `目录型锚点 ${card.anchors.length} 条在盘且为目录，无 _test.go 锚点` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0 && missingSymbols.length === 0, detail: `业务入口 ${coverage.entries} 条，关键符号 ${REQUIRED_SYMBOLS.length} 条全部在列` },
    { id: 'unmapped-reasons', ok: coverage.unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${coverage.unmappedReasons.length} 条` },
    { id: 'skipped-reasons', ok: scan.skipped.length > 0 && scan.skipped.every((item) => item.reason.length > 0), detail: `目录型锚点 skipped ${scan.skipped.length} 条，逐条给出原因` },
    { id: 'route-free', ok: realRegistrations.length === 0, detail: `非通用名 Host API 路由注册 ${realRegistrations.length} 条（imagegen 对外只走 gin ${inventory.checked[0]?.ginRoutes ?? 0} 条）` },
    {
      id: 'inventory',
      ok: inventory.problems.length === 0 && inventory.checked.length === INVENTORY_DOMAINS.length,
      detail: `imagegen ${inventory.checked[0]?.inventoryRoutes ?? '缺失'} 条 / gin ${inventory.checked[0]?.ginRoutes ?? '缺失'} 条；imageintelligence ${inventory.checked[1]?.inventoryRoutes ?? '缺失'} 条 / gin ${inventory.checked[1]?.ginRoutes ?? '缺失'} 条（邻域）`
    },
    { id: 'classification', ok: fallbackMissing.length === 0 && ownerMissing.length === 0, detail: `每条入口都有 stateOwner 与保底说明（${coverage.entries} 条）` },
    { id: 'network-posture', ok: posture.dirty.length === 0 && posture.missing.length === 0 && posture.adapters.length === ADAPTER_FILES.length, detail: `抽象层零 net/http，拨号方限定 ${posture.adapters.length} 个适配器` },
    { id: 'endpoints-declared', ok: missingEndpoints.length === 0 && endpoints.length >= REQUIRED_ENDPOINTS.length, detail: `外部端点登记 ${endpoints.length} 条全部为字面常量，未解析未建连` },
    { id: 'no-network', ok: networkTokens.length === 0 && spawnTokens.length === 0, detail: `脚本源码网络符号 ${networkTokens.length} 处、子进程符号 ${spawnTokens.length} 处` }
  ]

  return {
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      skippedReasons: skippedRows,
      routeRegistrations: realRegistrations.length,
      routeNoise: noise.length,
      ginRoutes: inventory.checked[0]?.ginRoutes ?? 0,
      adjacentRoutes: inventory.checked[1]?.inventoryRoutes ?? 0,
      inventoryRoutes: inventory.checked[0]?.inventoryRoutes ?? 0,
      endpoints: endpoints.length,
      dialerFiles: posture.adapters.length
    },
    entries: scan.entries,
    sourceHash: sourceHash(root, [IMAGE_SERVICE, IMAGE_ROUTER, PROVIDER_API, PROVIDER_GATE, PROVIDER_ERRORS, PROVIDER_PRICING, INVENTORY_FILE]),
    command: `node scripts/rsi/b31-s01-matrix.mjs && node --test scripts/rsi/__tests__/b31-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof:
      '仅静态读取 backend/internal/imagegen 与 backend/internal/imageprovider 源码、gin 路由表与路由级盘点 JSON；未启动 Core、未读写 AmitiaData、未监听任何端口、未解析 ark.cn-beijing.volces.com 或任何生图云域名，未发起任何请求'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

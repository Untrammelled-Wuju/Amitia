import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B29-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'

export const INVENTORY_DOMAINS = [{ domain: 'tts', routes: 19, routeFile: 'backend/internal/tts/router.go' }]

export const CONTRACT_DIR = 'backend/internal/extension/kernel/plugincontract'

export const SERVICE_FILE = 'backend/internal/tts/service.go'

export const ROUTE_FILE = 'backend/internal/tts/router.go'

export const ENGINE_FILE = 'backend/internal/tts/engine.go'

export const CLONE_FILE = 'backend/internal/tts/voice_clone.go'

export const STREAMING_FILE = 'backend/internal/tts/streaming.go'

export const PRIVATE_SPEECH_FILE = 'backend/internal/tts/private_speech.go'

export const REPOSITORY_FILE = 'backend/internal/tts/repository.go'

export const ENDPOINT_FILES = [ENGINE_FILE, CLONE_FILE, STREAMING_FILE, PRIVATE_SPEECH_FILE, REPOSITORY_FILE]

export const REQUIRED_ENDPOINTS = [
  'https://openspeech.bytedance.com/api/v3/tts/unidirectional/sse',
  'https://openspeech.bytedance.com/api/v3/tts/voice_clone',
  'https://openspeech.bytedance.com/api/v1/mega_tts/audio/upload',
  'https://openspeech.bytedance.com/api/v1/mega_tts/status',
  'https://api.openai.com/v1',
  'https://tts.speech.microsoft.com',
  'https://speech.platform.bing.com',
  'https://api.elevenlabs.io/v1',
  'https://api.minimax.chat/v1',
  'https://nls-gateway.cn-shanghai.aliyuncs.com'
]

export const DOMAIN_CONTRACT_TOKENS = ['"tts.', 'CoreTTS', 'ttsSynthesize']

export const REQUIRED_SYMBOLS = [
  'RegisterTtsRouter',
  'Service',
  'service',
  'NewService',
  'redactConfigForResponse',
  'normalizeConfigUpdates',
  '(*service).List',
  '(*service).GetByID',
  '(*service).GetProviderConfigByID',
  '(*service).Create',
  '(*service).Update',
  '(*service).Delete',
  '(*service).Activate',
  '(*service).GetActive',
  '(*service).GetAvailableVoices',
  '(*service).GetEmotions',
  '(*service).Test',
  '(*service).Synthesize',
  '(*service).SynthesizePreview',
  '(*service).SynthesizeWithSpeaker',
  '(*service).SynthesizeForCharacter',
  '(*service).ListClonedVoices',
  '(*service).GetClonedVoice',
  '(*service).GetClonedVoiceBySpeakerID',
  '(*service).ResolveClonedVoiceProviderConfig',
  '(*service).SaveClonedVoice',
  '(*service).DeleteClonedVoiceMetadata',
  '(*service).ListProviders'
]

export const SOURCE_GUARDS = [
  {
    file: SERVICE_FILE,
    patterns: [
      'type Service interface {',
      'func NewService(repo Repository) Service { return &service{repo: repo} }',
      'func (s *service) Synthesize(voiceID int, text string) (*SynthesizeResponse, error)',
      'func (s *service) SynthesizePreview(req *SynthesizePreviewRequest) (*SynthesizeResponse, error)',
      'func (s *service) SynthesizeWithSpeaker(spaceID, speakerID, text string) (*SynthesizeResponse, error)',
      'func (s *service) SynthesizeForCharacter(spaceID, charID string, text string) (*SynthesizeResponse, error)'
    ],
    why: 'TTS 配置服务与四条合成入口是 B29 的业务面契约，缺一条即为入口缺失'
  },
  {
    file: SERVICE_FILE,
    patterns: [
      'cfg.HasApiKey = cfg.ApiKey != ""',
      'cfg.ApiKey = ""',
      'cfg.RealtimeAccessToken = ""',
      'cfg.RealtimeSecretKey = ""'
    ],
    why: '对外返回必须把 ApiKey 与实时流凭据抹成空串只保留 HasApiKey，任何一处漏抹都会泄露云服务凭据'
  },
  {
    file: SERVICE_FILE,
    patterns: [
      'return nil, fmt.Errorf("音色配置不存在")',
      'return nil, fmt.Errorf("没有可用的音色配置")',
      'return nil, fmt.Errorf("试听文本不能为空")',
      'return nil, fmt.Errorf("复刻音色不存在或不属于当前用户")',
      'return nil, fmt.Errorf("复刻音色试听需要使用火山引擎 TTS 配置")'
    ],
    why: 'TTS 的中文错误文案是配置面与复刻面试听契约，必须原样存在而不得改写成固定文案'
  },
  {
    file: SERVICE_FILE,
    patterns: [
      'func normalizeConfigUpdates(updates map[string]interface{}) map[string]interface{} {',
      '"api_key": true, "realtime_access_token": true, "realtime_secret_key": true,',
      'if text, ok := value.(string); ok && text == "" {'
    ],
    why: '空串不得覆盖密钥列，密钥列必须走 preserveOnEmpty 白名单而不是被清空'
  },
  {
    file: ROUTE_FILE,
    patterns: [
      'func RegisterTtsRouter(r *gin.RouterGroup, ctx *app.AppContext) {',
      'ttsGroup := r.Group("/tts")',
      'security.SharedCoreAdminOnly()'
    ],
    why: '该域存在真实 gin 路由注册且管理面强制 SharedCoreAdminOnly，本卡必须点名路由条数与鉴权算子'
  },
  {
    file: ENGINE_FILE,
    patterns: ['const volcanoSSEUri = "https://openspeech.bytedance.com/api/v3/tts/unidirectional/sse"'],
    why: '合成面存在真实外部语音端点，本卡必须点名该端点并声明只静态读取、从不触达'
  },
  {
    file: CLONE_FILE,
    patterns: ['const volcanoCloneUri = "https://openspeech.bytedance.com/api/v3/tts/voice_clone"'],
    why: '复刻面同样存在真实外部端点，必须与合成面一并登记为只读对象'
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
    patterns: ['net/http', 'os.WriteFile(', 'exec.Command(', 'database/sql', '"tts.synthesize"'],
    why: '配置服务只做仓库读写与入参归一化，不得自带 HTTP 客户端、落盘、起进程或伪造内置服务标识'
  },
  {
    file: ROUTE_FILE,
    patterns: ['net/http', 'host_api', '"tts.synthesize"'],
    why: 'TTS 路由只做 gin 注册，不得自行拨号，也不得出现内置服务标识'
  },
  {
    file: 'backend/internal/extension/kernel/host_api_routes.go',
    patterns: ['RegisterTtsRouter', 'SynthesizePreview', 'SynthesizeWithSpeaker', 'SynthesizeForCharacter'],
    why: 'B29 只能经本域 gin 路由进入，不得出现 Host API 路由注册'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    patterns: ['RegisterTtsRouter', 'SynthesizePreview'],
    why: '插件端口不得直接注册语音合成入口'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 service.go 与 router.go 均在盘且为生产 Go 文件',
  '入口扫描覆盖调用方扫描根 backend/internal，排除 _test.go',
  'B29 入口逐条列出 symbol/kind/callers/routeRegistrations/sideEffects/stateOwner/permissions',
  '配置面入口 NewService 与 22 个 Service 方法全部落在内部调用，无 Host API 路由注册',
  '对外返回一律抹掉 ApiKey/RealtimeAccessToken/RealtimeSecretKey 只保留 HasApiKey，四处抹除点齐全',
  '合成面四条入口 Synthesize/SynthesizePreview/SynthesizeWithSpeaker/SynthesizeForCharacter 齐全',
  '入参归一化只放行白名单列，密钥列空串不得覆盖既有凭据',
  'tts 域存在 10 条真实外部语音端点，本卡仅静态读取常量，从不解析域名、从不建连',
  'core-call-inventory 的 tts 域 19 条路由与本域 gin 注册条数逐一相等',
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
      checked.push({ domain: expected.domain, inventoryRoutes: null, ginRoutes: null })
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
    rows.push(
      `路由级盘点命中 ${expected.domain} 域：routes=${domain.routes} mapped=${domain.mapped} unmapped=${domain.unmapped}，gin 实测 ${expected.routeFile} 共 ${gin.count} 条，逐条对齐`
    )
    checked.push({ domain: expected.domain, inventoryRoutes: Number(domain.routes), ginRoutes: gin.count })
  }
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, checked, totals }
}

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const scan = scanEntries(root, card.anchors)
  const coverage = coverageOf(scan)
  if (coverage.entries <= 0) problems.push('B29 入口扫描结果为零，锚点已无法支撑业务入口清单')
  if (coverage.entries > 0 && coverage.unmapped > 0 && coverage.unmappedReasons.length !== coverage.unmapped) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${coverage.unmappedReasons.length} 不一致`)
  }
  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  if (routeRegistrations.length > 0) {
    problems.push(`B29 入口出现 ${routeRegistrations.length} 条 Host API 路由注册：${routeRegistrations.map((item) => item.symbol).join(', ')}`)
  }
  if (scan.scannedFiles.length < card.anchors.length) {
    problems.push(`锚点扫描文件数 ${scan.scannedFiles.length} 少于锚点数 ${card.anchors.length}`)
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

  const endpoints = externalEndpoints(root)
  const missingEndpoints = REQUIRED_ENDPOINTS.filter((endpoint) => !endpoints.includes(endpoint))
  if (missingEndpoints.length > 0) problems.push(`外部语音端点登记缺失：${missingEndpoints.join(', ')}`)

  const contract = scanDomainContract(root)
  if (contract.hits.length > 0) problems.push(`契约目录出现 B29 相关 spec 痕迹：${contract.hits.join(', ')}`)

  const networkTokens = scriptNetworkTokens()
  const spawnTokens = scriptSpawnTokens()
  if (networkTokens.length > 0) problems.push(`脚本源码出现网络调用符号：${networkTokens.join(', ')}`)
  if (spawnTokens.length > 0) problems.push(`脚本源码出现子进程符号：${spawnTokens.join(', ')}`)

  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} routeRegistrations=${routeRegistrations.length}`,
    ...inventory.rows,
    `外部端点静态登记 ${endpoints.length} 条：${endpoints.join(' ')}`,
    `契约目录扫描 ${contract.files.length} 个非测试 Go 文件，tts 痕迹 ${contract.hits.length} 处`,
    `skipped 逐条原因：${scan.skipped.length === 0 ? '无（锚点均为生产 Go 文件）' : scan.skipped.map((item) => `${item.path}→${item.reason}`).join('；')}`,
    `无网络副作用证明：脚本源码网络符号 ${networkTokens.length} 处、子进程符号 ${spawnTokens.length} 处；本卡无 go test、无子进程，外部端点仅作为字面常量被读取`,
    `UNMAPPED 逐条原因：${coverage.unmappedReasons.join('；')}`
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且类型正确，无 _test.go 锚点` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0 && missingSymbols.length === 0, detail: `业务入口 ${coverage.entries} 条，关键符号 ${REQUIRED_SYMBOLS.length} 条全部在列` },
    { id: 'unmapped-reasons', ok: coverage.unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${coverage.unmappedReasons.length} 条` },
    { id: 'route-free', ok: routeRegistrations.length === 0, detail: `入口 Host API 路由注册 ${routeRegistrations.length} 条（B29 对外只走 gin ${inventory.checked[0]?.ginRoutes ?? 0} 条）` },
    { id: 'inventory', ok: inventory.problems.length === 0, detail: `路由级盘点 tts 域 ${inventory.checked[0]?.inventoryRoutes ?? '缺失'} 条与 gin 注册 ${inventory.checked[0]?.ginRoutes ?? '缺失'} 条对齐` },
    { id: 'classification', ok: fallbackMissing.length === 0 && ownerMissing.length === 0, detail: '每条入口都有 stateOwner 与保底说明' },
    { id: 'endpoints-declared', ok: missingEndpoints.length === 0 && endpoints.length >= REQUIRED_ENDPOINTS.length, detail: `外部端点登记 ${endpoints.length} 条全部为字面常量，未解析未建连` },
    { id: 'no-network', ok: networkTokens.length === 0 && spawnTokens.length === 0, detail: `脚本源码网络符号 ${networkTokens.length} 处、子进程符号 ${spawnTokens.length} 处` }
  ]

  return {
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      skippedReasons: scan.skipped.map((item) => `${item.path}→${item.reason}`),
      routeRegistrations: routeRegistrations.length,
      ginRoutes: inventory.checked[0]?.ginRoutes ?? 0,
      inventoryRoutes: inventory.checked[0]?.inventoryRoutes ?? 0,
      endpoints: endpoints.length
    },
    entries: scan.entries,
    sourceHash: sourceHash(root, [SERVICE_FILE, ROUTE_FILE, ENGINE_FILE, CLONE_FILE, INVENTORY_FILE]),
    command: `node scripts/rsi/b29-s01-matrix.mjs && node --test scripts/rsi/__tests__/b29-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof:
      '仅静态读取 backend/internal/tts 源码、gin 路由表与路由级盘点 JSON；未启动 Core、未读写 AmitiaData、未监听任何端口、未解析 openspeech.bytedance.com 或任何语音服务域名，未发起任何请求'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

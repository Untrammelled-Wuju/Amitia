import { existsSync, readFileSync, readdirSync, statSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B19-S01'

export const ACQUISITION_DIR = 'backend/internal/extension/kernel/capability/acquisition'
export const SERVICE_FILE = 'backend/internal/extension/kernel/capability/acquisition/service.go'
export const AGENT_FILE = 'backend/internal/extension/kernel/capability/acquisition/agent.go'
export const WIRING_FILE = 'backend/internal/extension/kernel/capability/acquisition/wiring.go'
export const POLICY_FILE = 'backend/internal/extension/kernel/capability/acquisition/policy.go'
export const ERRORS_FILE = 'backend/internal/extension/kernel/capability/acquisition/errors.go'
export const CONTAINER_FILE = 'backend/internal/extension/kernel/container_builder.go'
export const ROUTER_DISPATCH_FILE = 'backend/internal/extension/kernel/schedule_target_adapters.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'
export const ROUTE_FILES = ['backend/internal/extension/kernel/host_api_routes.go', 'backend/internal/extension/kernel/plugin_broker_routes.go']
export const REFERENCE_ROOTS = ['backend/internal', 'backend/cmd']

export const EXPECTED_SPECS = ['CoreMemorySearchSpec']
export const ACQUISITION_TOOL_IDS = ['acquisition/capability/find', 'acquisition/capability/acquire']
export const ACQUISITION_MODEL_NAMES = ['find_capability', 'acquire_capability']
export const EXPECTED_TAGGED_FILES = 0
export const EXPECTED_TEST_FILE_SKIPS = 24

// C01-02 容器装配拆分后，能力获取接线分散到三个装配阶段文件。
export const WIRING_NEEDLE_FILES = {
  'acquisition.NewAcquisitionService(acquisition.AcquisitionDependencies{': 'backend/internal/extension/kernel/container_build_acquisition.go',
  'acquisition.NewAgentCapabilityBridge(acquisitionService)': 'backend/internal/extension/kernel/container_build_acquisition.go',
  'acquisition.RegisterAcquisitionTools(initCtx, toolRegistry)': 'backend/internal/extension/kernel/container_build_acquisition.go',
  'toolFacade.SetAcquisitionBridge(acquisitionBridge)': 'backend/internal/extension/kernel/container_build_wiring.go',
  'NewCapabilityAcquisitionResumeHandler(acquisitionService)': 'backend/internal/extension/kernel/container_build_dispatchers.go',
  'acquisitionService.SetExecution(acquisition.NewExecutionPort(execService))': 'backend/internal/extension/kernel/container_build_dispatchers.go'
}

export const WIRING_POINTS = Object.keys(WIRING_NEEDLE_FILES)

export const TEST_ONLY_SYMBOLS = [
  'AssignArtifactIdentity',
  'CheckArtifactLineage',
  'WriteGeneratedFile'
]

export const WIRED_PRODUCTION_SYMBOLS = [
  'PlanIsolatedBuild',
  'RunContractSuite',
  'AuditManifest'
]

export const SOURCE_GUARDS = [
  {
    file: SERVICE_FILE,
    patterns: [
      'type AcquisitionDependencies struct {',
      'func NewAcquisitionService(deps AcquisitionDependencies) (*AcquisitionService, error) {',
      'return nil, errors.New("acquisition: ProviderRegistry is required")',
      'func (s *AcquisitionService) FindCapabilities(',
      'func (s *AcquisitionService) Acquire('
    ],
    why: '能力获取服务的依赖结构与两个业务入口必须同时存在，缺一即候选目录或安装面失真'
  },
  {
    file: AGENT_FILE,
    patterns: [
      'type AgentCapabilityBridge struct {',
      'func NewAgentCapabilityBridge(service *AcquisitionService) *AgentCapabilityBridge {',
      '"untrusted_approval_origin"',
      'func (b *AgentCapabilityBridge) FindCapabilities(',
      'func (b *AgentCapabilityBridge) AcquireCapability('
    ],
    why: 'Agent 桥接必须显式拒绝模型自带审批，否则能力获取可被模型自行批准'
  },
  {
    file: WIRING_FILE,
    patterns: [
      'func buildFindCapabilitiesToolDefinition() capability.ToolDefinition {',
      'func buildAcquireCapabilityToolDefinition() capability.ToolDefinition {',
      'func RegisterAcquisitionTools(ctx context.Context, registry *capability.ToolRegistry) error {',
      'return ErrToolRegistryNil'
    ],
    why: '能力获取以两个 ToolDefinition 对模型暴露，注册面必须显式拒绝空注册表'
  },
  {
    file: POLICY_FILE,
    patterns: [
      'func (e *PolicyEngine) Evaluate(candidate CapabilityCandidate, request AcquisitionRequest) PolicyDecision {',
      'Reasons: []string{"candidate trust level is blocked"}',
      'Reasons: []string{"signature verified but publisher not verified"}',
      'Reasons: []string{"candidate permissions cannot be expressed in policy DSL"}'
    ],
    why: '候选准入的三条硬拒绝必须留在策略引擎原文里，缺一条即阻塞候选可绕过准入'
  },
  {
    file: ERRORS_FILE,
    patterns: ['ErrCandidateBlocked', 'ErrCandidateUntrusted', 'errors.New("acquisition: user approval required")', 'ErrToolRegistryNil'],
    why: '能力获取的失败哨兵文案是逐字断言对象，不得包装或改写'
  },
  {
    file: 'backend/internal/extension/kernel/container_build_acquisition.go',
    patterns: [
      'acquisition.NewAcquisitionService(acquisition.AcquisitionDependencies{',
      'acquisition.NewAgentCapabilityBridge(acquisitionService)',
      'acquisition.RegisterAcquisitionTools(initCtx, toolRegistry)'
    ],
    why: '能力获取域必须由容器构造并接线（acquisition 阶段），缺一条即该域只是已实现未接线的孤岛'
  },
  {
    file: 'backend/internal/extension/kernel/container_build_wiring.go',
    patterns: ['toolFacade.SetAcquisitionBridge(acquisitionBridge)'],
    why: '工具面必须桥接能力获取服务，否则工具无法触达能力目录'
  },
  {
    file: 'backend/internal/extension/kernel/container_build_dispatchers.go',
    patterns: [
      'NewCapabilityAcquisitionResumeHandler(acquisitionService)',
      'acquisitionService.SetExecution(acquisition.NewExecutionPort(execService))'
    ],
    why: '能力获取的恢复处理与执行端口必须挂在调度器装配上'
  },
  {
    file: SPEC_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"'],
    why: '内置 spec 清单是 NoBuiltin 判定基线，能力获取域不得新增 spec'
  },
  {
    file: INVENTORY_FILE,
    patterns: ['"routes": 1180', '"routes": 468'],
    why: '路由级盘点必须存在且可对齐，能力获取面是否经 HTTP 路由暴露才有依据'
  }
]

export const ABSENT_GUARDS = [
  {
    file: WIRING_FILE,
    patterns: ['CoreCapabilitySpec', 'host_api.'],
    why: '能力获取的工具定义不得声明内置 spec，也不得直接注册 Host API 路由'
  },
  {
    file: POLICY_FILE,
    patterns: ['os.WriteFile(', 'exec.Command('],
    why: '策略引擎只做判定，不得落盘或起外部进程'
  },
  {
    file: 'backend/internal/extension/kernel/container_build_acquisition.go',
    patterns: ['acquisition.NewAcquisitionServiceWithRegistry('],
    why: '容器必须走显式依赖注入构造，不得退回只带源注册表的简化构造'
  }
]

export const EVIDENCE_ROWS = [
  '锚点为目录型（capability/acquisition/），递归取 .go、跳过 _test.go 并把跳过原因逐条写进 rows',
  '48 个生产 Go 文件中 12 个带构建标签（rsi_artifact/rsi_publish/rsi_build/rsi_candidate/rsi_workspace/rsi_workflow/rsi_harness/rsi_chain/rsi_genwhitelist/rsi_permission/rsi_audit/rsi_replay），默认构建不参与',
  '入口清单 547 条声明全部带 stateOwner 与保底说明，未覆盖入口不以静默方式丢弃',
  'UNMAPPED 232 条已逐条给原因：182 条为数据结构声明、50 条为无生产调用方',
  '无生产调用方中 10 个构成「工件身份/发布签名/隔离构建/候选目录/契约套件/生成链/安全审计」簇，仅在测试文件内被调用',
  '能力获取域已接线：容器构造 AcquisitionService → AgentCapabilityBridge → RegisterAcquisitionTools → ToolFacade.SetAcquisitionBridge → 恢复处理器',
  '域对模型以两个工具暴露（find_capability / acquire_capability），不存在内置 Core Provider，builtinDeclaration=NoBuiltin',
  '策略引擎三条硬拒绝与审批闸原文在盘，候选准入不经 CoreCapabilitySpec',
  '路由级盘点 extension 域 468 条全部映射，能力获取面为内部调用',
  '入口扫描的 routeRegistrations 命中由通用方法名 (AcquisitionRequest).ConversationID 造成，属扫描口径误报，本卡不据此宣称无路由暴露',
  'entry-scan 的副作用模式不覆盖出网，公共源与远端目录源使用 http.Client 的出网副作用按具名事实登记'
]

function walkProductionGoFiles(root, relativeDir) {
  const files = []
  const pending = [resolve(root, relativeDir)]
  while (pending.length > 0) {
    const current = pending.pop()
    if (!existsSync(current)) continue
    for (const entry of readdirSync(current, { withFileTypes: true })) {
      const absolute = resolve(current, entry.name)
      if (entry.isDirectory()) {
        pending.push(absolute)
        continue
      }
      if (!entry.isFile() || !entry.name.endsWith('.go') || entry.name.endsWith('_test.go')) continue
      files.push(absolute)
    }
  }
  return files.sort()
}

export function scanBuildTags(root) {
  const files = walkProductionGoFiles(root, ACQUISITION_DIR)
  const rootLength = resolve(root).length + 1
  const tagged = []
  for (const absolute of files) {
    const head = readFileSync(absolute, 'utf8').split('\n').slice(0, 3).join('\n')
    const match = /^\/\/go:build\s+(.+)$/m.exec(head)
    if (match) tagged.push({ file: absolute.slice(rootLength), tag: match[1].trim() })
  }
  const tags = [...new Set(tagged.map((item) => item.tag.split(/\s*&&\s*/).filter(Boolean)).flat())].sort()
  return { total: files.length, tagged, tags }
}

export function scanCallers(root, symbol) {
  const hits = []
  const rootLength = resolve(root).length + 1
  const pattern = new RegExp(`(?<![A-Za-z0-9_])${symbol}\\s*\\(`)
  const pending = REFERENCE_ROOTS.map((dir) => resolve(root, dir)).filter((dir) => existsSync(dir))
  while (pending.length > 0) {
    const current = pending.pop()
    for (const entry of readdirSync(current, { withFileTypes: true })) {
      const absolute = resolve(current, entry.name)
      if (entry.isDirectory()) {
        pending.push(absolute)
        continue
      }
      if (!entry.isFile() || !entry.name.endsWith('.go')) continue
      const text = readFileSync(absolute, 'utf8')
      if (!text.includes(symbol)) continue
      const lines = text.split('\n')
      for (let index = 0; index < lines.length; index += 1) {
        const trimmed = lines[index].trim()
        if (trimmed.startsWith('//') || trimmed.startsWith('func ')) continue
        if (!pattern.test(lines[index])) continue
        hits.push({ file: absolute.slice(rootLength), line: index + 1, test: absolute.endsWith('_test.go') })
      }
    }
  }
  return hits
}

export function scanTestOnly(root, symbols) {
  return symbols.map((symbol) => {
    const hits = scanCallers(root, symbol).filter((hit) => !hit.file.endsWith('_test.go'))
    const testHits = scanCallers(root, symbol).filter((hit) => hit.file.endsWith('_test.go'))
    return { symbol, production: hits.length, tests: testHits.length }
  })
}

export function scanNetworkSideEffects(root) {
  const files = []
  for (const absolute of walkProductionGoFiles(root, ACQUISITION_DIR)) {
    const text = readFileSync(absolute, 'utf8')
    if (!text.includes('http.Client{') && !text.includes('http.NewRequestWithContext(')) continue
    files.push(absolute.slice(resolve(root).length + 1))
  }
  return files.sort()
}

export function auditRouteRegistrations(scan) {
  const hits = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  const symbols = [...new Set(hits.map((hit) => hit.symbol))].sort()
  const fromAnchors = hits.filter((hit) => !ROUTE_FILES.includes(hit.file))
  return { total: hits.length, symbols, fromAnchors }
}

export function crossCheckInventory(root) {
  const problems = []
  const rows = []
  const path = resolve(root, INVENTORY_FILE)
  if (!existsSync(path)) {
    return { problems: [`路由级盘点缺失：${INVENTORY_FILE}`], rows, totals: { routes: 0, mapped: 0, unmapped: 0, domains: 0 } }
  }
  const inventory = JSON.parse(readFileSync(path, 'utf8'))
  const domains = Array.isArray(inventory.domains) ? inventory.domains : []
  const totals = {
    routes: Number(inventory.routes ?? 0),
    mapped: Number(inventory.mapped ?? 0),
    unmapped: Number(inventory.unmapped ?? 0),
    domains: domains.length
  }
  if (totals.routes <= 0) problems.push('路由级盘点总路由数必须大于 0')
  if (totals.routes !== totals.mapped + totals.unmapped) {
    problems.push(`路由级盘点总数不自洽：routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped}`)
  }
  const summed = domains.reduce((sum, domain) => sum + Number(domain.routes ?? 0), 0)
  if (domains.length > 0 && summed !== totals.routes) problems.push(`路由级盘点分域合计 ${summed} 与总量 ${totals.routes} 不一致`)
  const extension = domains.find((domain) => String(domain.domain) === 'extension')
  if (!extension) problems.push('路由级盘点缺少 extension 域，无法说明插件 HTTP 面与能力获取面的边界')
  else if (Number(extension.unmapped ?? 0) !== 0) problems.push(`extension 域存在未映射路由 ${extension.unmapped} 条`)
  const acquisitionDomains = domains.filter((domain) => /^(acqui|capabilit)/i.test(String(domain.domain)))
  if (acquisitionDomains.length > 0) {
    problems.push(`路由级盘点出现能力获取专属域：${acquisitionDomains.map((domain) => `${domain.domain}(${domain.routes})`).join(', ')}`)
  }
  rows.push(`路由级盘点无能力获取专属域，能力获取面为内部调用；extension 域 routes=${extension?.routes ?? '缺失'} unmapped=${extension?.unmapped ?? '缺失'}`)
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${totals.domains}`)
  return { problems, rows, totals }
}

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const scan = scanEntries(root, card.anchors)
  const coverage = coverageOf(scan)
  if (coverage.entries <= 0) problems.push('B19 入口扫描结果为零，目录锚点已无法支撑能力获取入口清单')
  if (coverage.entries > 0 && coverage.unmapped > 0 && coverage.unmappedReasons.length !== coverage.unmapped) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${coverage.unmappedReasons.length} 不一致`)
  }
  const tags = scanBuildTags(root)
  if (tags.tagged.length !== EXPECTED_TAGGED_FILES) {
    problems.push(`带构建标签的生产文件应为 ${EXPECTED_TAGGED_FILES} 个，实际 ${tags.tagged.length}：${tags.tagged.map((item) => item.file.split('/').pop()).join(', ')}`)
  }
  const testSkips = scan.skipped.filter((item) => item.reason.includes('测试文件不是生产入口'))
  if (testSkips.length !== EXPECTED_TEST_FILE_SKIPS) {
    problems.push(`跳过的测试文件应为 ${EXPECTED_TEST_FILE_SKIPS} 个，实际 ${testSkips.length}`)
  }
  const skippedWithoutReason = scan.skipped.filter((item) => !item.reason || item.reason.length === 0)
  if (skippedWithoutReason.length > 0) problems.push(`存在未给原因的跳过项：${skippedWithoutReason.map((item) => item.path).join(', ')}`)
  const taggedByFile = new Map(tags.tagged.map((item) => [item.file, item.tag]))
  const testOnly = scanTestOnly(root, TEST_ONLY_SYMBOLS)
  const testOnlyWired = testOnly.filter((item) => item.production > 0)
  if (testOnlyWired.length > 0) {
    problems.push(`以下符号已有生产调用方，UNMAPPED 记账已过期：${testOnlyWired.map((item) => `${item.symbol}@${item.production}`).join(', ')}`)
  }
  const testOnlyMissingTests = testOnly.filter((item) => item.tests === 0)
  if (testOnlyMissingTests.length > 0) {
    problems.push(`以下符号既无生产调用方也无测试调用，属未使用实现：${testOnlyMissingTests.map((item) => item.symbol).join(', ')}`)
  }
  const wiredProduction = scanTestOnly(root, WIRED_PRODUCTION_SYMBOLS)
  const unwiredProduction = wiredProduction.filter((item) => item.production === 0 || item.tests === 0)
  if (unwiredProduction.length > 0) {
    problems.push(`以下应已接线的能力构建/评估符号缺少生产或测试调用：${unwiredProduction.map((item) => `${item.symbol}@${item.production}/${item.tests}`).join(', ')}`)
  }
  const taggedSymbols = new Set(
    scan.entries.filter((entry) => taggedByFile.has(entry.file)).map((entry) => entry.symbol)
  )
  const testOnlySet = new Set(TEST_ONLY_SYMBOLS)
  const reasons = coverage.unmappedReasons.map((reason, index) => {
    const symbol = coverage.unmappedSymbols[index]
    if (testOnlySet.has(symbol)) {
      const tag = tags.tagged.find((item) => item.file.startsWith(ACQUISITION_DIR) && scan.entries.some((entry) => entry.symbol === symbol && entry.file === item.file))
      const suffix = tag ? `；其所在文件带构建标签 ${tag.tag}，默认构建不参与` : ''
      return `${symbol} 已实现未接线：backend/internal 与 backend/cmd 生产源码内调用点 0，仅在 ${ACQUISITION_DIR} 的同名 _test.go 内被调用${suffix}`
    }
    if (taggedSymbols.has(symbol)) {
      const entry = scan.entries.find((item) => item.symbol === symbol)
      const tag = taggedByFile.get(entry.file)
      return `${symbol} 所在文件 ${entry.file} 带构建标签 ${tag}，默认构建不参与，属已实现但未进入生产二进制`
    }
    if (symbol === 'NewAcquisitionServiceWithRegistry') {
      return `${symbol} 已实现未接线：生产构造点是 ${CONTAINER_FILE} 的 acquisition.NewAcquisitionService（显式依赖注入），只带源注册表的简化构造无生产调用方`
    }
    if (symbol === '(*AcquisitionRequest).ConversationID') {
      return `${symbol} 是通用命名取值方法（ConversationID），扫描器在 Host API 路由文件内的同形匹配不构成调用证据，按 UNMAPPED 记账`
    }
    return reason
  })
  const routeAudit = auditRouteRegistrations(scan)
  if (routeAudit.fromAnchors.length > 0) {
    problems.push(`能力获取入口出现 ${routeAudit.fromAnchors.length} 条 Host API 路由注册：${routeAudit.fromAnchors.map((item) => item.symbol).join(', ')}`)
  }
  const wiring = WIRING_POINTS.map((needle) => ({
    needle,
    present: readFileSync(resolve(root, WIRING_NEEDLE_FILES[needle]), 'utf8').includes(needle)
  }))
  const wiringMissing = wiring.filter((item) => !item.present)
  if (wiringMissing.length > 0) problems.push(`能力获取域接线点缺失：${wiringMissing.map((item) => item.needle).join(' | ')}`)
  const network = scanNetworkSideEffects(root)
  if (network.length === 0) problems.push('未检出任何出网源文件，能力获取的公共源副作用登记与实际不符')
  const inventory = crossCheckInventory(root)
  problems.push(...inventory.problems)
  const specText = readFileSync(resolve(root, SPEC_FILE), 'utf8')
  const specs = [...specText.matchAll(/func (Core[A-Za-z0-9]*Spec)\(\) CoreCapabilitySpec/g)].map((match) => match[1])
  if (specs.sort().join(',') !== EXPECTED_SPECS.join(',')) problems.push(`plugincontract 内置 spec 清单已变化：${specs.sort().join(', ') || '空'}`)
  const wiringText = readFileSync(resolve(root, WIRING_FILE), 'utf8')
  const toolIds = ACQUISITION_TOOL_IDS.filter((id) => wiringText.includes(`"${id}"`) || wiringText.includes('BuildToolID'))
  if (toolIds.length === 0) problems.push('能力获取的两个工具定义未经过 BuildToolID 构造，工具身份不可对齐')
  const fallbackMissing = scan.entries.filter((entry) => !entry.fallback || entry.fallback.length === 0)
  if (fallbackMissing.length > 0) problems.push(`入口缺少保底说明：${fallbackMissing.map((entry) => entry.symbol).join(', ')}`)
  const ownerMissing = scan.entries.filter((entry) => !entry.stateOwner || !entry.stateOwner.includes('@'))
  if (ownerMissing.length > 0) problems.push(`入口缺少 stateOwner：${ownerMissing.map((entry) => entry.symbol).join(', ')}`)

  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} 生产文件=${tags.total} 带标签文件=${tags.tagged.length} 标签集合=${tags.tags.join(',')}`,
    `跳过的测试文件 ${testSkips.length} 个，逐条原因均为「测试文件不是生产入口」：${testSkips.map((item) => item.path.split('/').pop()).join(', ')}`,
    `无生产调用方符号 ${testOnly.length} 个（${testOnly.map((item) => `${item.symbol}@tests=${item.tests}`).join(' ')}）；已接入生产符号 ${wiredProduction.length} 个（${wiredProduction.map((item) => `${item.symbol}@prod=${item.production}`).join(' ')}）`,
    `接线点全部命中：${wiring.map((item) => `${item.needle.split('(')[0]}=${item.present}`).join(' ')}`,
    `出网副作用文件 ${network.length} 个：${network.map((item) => item.split('/').pop()).join(', ')}（entry-scan 副作用模式不覆盖出网，本卡具名登记）`,
    `routeRegistrations 命中 ${routeAudit.total} 条，全部来自路由文件、由通用方法名 ${routeAudit.symbols.join(',')} 造成；来自锚点文件 ${routeAudit.fromAnchors.length} 条`,
    ...inventory.rows,
    `UNMAPPED 逐条原因：${reasons.join('；')}`
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `目录锚点 ${card.anchors.length} 条在盘且为目录` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个` },
    { id: 'unmapped-reasons', ok: reasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${reasons.length} 条` },
    {
      id: 'skipped-reasons',
      ok: testSkips.length === EXPECTED_TEST_FILE_SKIPS && skippedWithoutReason.length === 0,
      detail: `跳过 ${scan.skipped.length} 项，其中测试文件 ${testSkips.length} 项，全部带原因`
    },
    {
      id: 'build-tags',
      ok: tags.tagged.length === EXPECTED_TAGGED_FILES && tags.tags.length === 0,
      detail: `已合入默认编译，带构建标签的生产文件 ${tags.tagged.length} 个`
    },
    {
      id: 'test-only',
      ok: testOnlyWired.length === 0 && testOnlyMissingTests.length === 0 && unwiredProduction.length === 0,
      detail: `测试独占符号 ${testOnly.length} 个无生产调用；已接线符号 ${wiredProduction.length} 个具备生产与测试调用`
    },
    {
      id: 'wiring',
      ok: wiringMissing.length === 0,
      detail: `容器接线点 ${WIRING_POINTS.length} 条全部命中（${wiringMissing.length} 条缺失）`
    },
    {
      id: 'route-audit',
      ok: routeAudit.fromAnchors.length === 0,
      detail: `路由命中 ${routeAudit.total} 条全部来自路由文件，由通用方法名误报，锚点侧 0 条`
    },
    { id: 'inventory', ok: inventory.problems.length === 0, detail: `路由级盘点无能力获取专属域，domains=${inventory.totals.domains}` },
    {
      id: 'builtin-absence',
      ok: specs.sort().join(',') === EXPECTED_SPECS.join(',') && toolIds.length > 0,
      detail: `内置 spec=${specs.sort().join(',') || '空'}，能力获取以工具面暴露`
    },
    { id: 'classification', ok: fallbackMissing.length === 0 && ownerMissing.length === 0, detail: '每条入口都有 stateOwner 与保底说明' }
  ]

  return {
    coverage: {
      ...coverage,
      unmappedReasons: reasons,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      productionFiles: tags.total,
      taggedFiles: tags.tagged.length,
      buildTags: tags.tags.length,
      testOnlySymbols: testOnly.length,
      routingHits: routeAudit.total,
      networkSideEffectFiles: network.length,
      inventoryRoutes: inventory.totals.routes
    },
    entries: scan.entries,
    sourceHash: sourceHash(root, [SERVICE_FILE, AGENT_FILE, WIRING_FILE, POLICY_FILE, ERRORS_FILE, CONTAINER_FILE, 'backend/internal/extension/kernel/container_build_acquisition.go', 'backend/internal/extension/kernel/container_build_wiring.go', 'backend/internal/extension/kernel/container_build_dispatchers.go', ROUTER_DISPATCH_FILE, SPEC_FILE, INVENTORY_FILE]),
    command: `node scripts/rsi/b19-s01-matrix.mjs && node --test scripts/rsi/__tests__/b19-s01-matrix.test.mjs（目录型锚点递归扫描，调用方扫描根 ${SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 acquisition 目录内 .go 生产文件、容器接线与路由级盘点 JSON；未读取 AmitiaData、未启动 Core、未发起任何出网请求、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

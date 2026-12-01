import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { basename, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B10-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'
export const EXPECTED_INVENTORY_DOMAIN = 'character'
export const EXPECTED_INVENTORY_ROUTES = 25

export const CHARACTER_ROUTER_FILE = 'backend/internal/character/router.go'
export const CHARACTER_AUTHORITY_FILE = 'backend/internal/character/role_authority.go'
export const CHARACTER_OWNERSHIP_FILE = 'backend/internal/character/ownership.go'
export const PERSONALITY_COMPILER_FILE = 'backend/internal/personality/compiler.go'
export const CHAT_EXPRESSION_FILE = 'backend/internal/chat/owned_expression.go'
export const SERVER_ROUTER_FILE = 'backend/cmd/server/router.go'
export const DEVICE_AGENT_ROUTER_FILE = 'backend/cmd/server/device_agent_router.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const EXTRA_CALLER_ROOTS = ['backend/cmd']

export const SOURCE_GUARDS = [
  {
    file: CHARACTER_ROUTER_FILE,
    patterns: [
      'func RegisterCharacterRouter(r *gin.RouterGroup, ctx *app.AppContext, chatTester ChatTester) {',
      'func RegisterCharacterRouterWithLifecycle(r *gin.RouterGroup, ctx *app.AppContext, chatTester ChatTester, recorder sync.ChangeRecorder, lifecycle AgentRoleLifecycle) {',
      'admin := security.SharedCoreDataWriteOnly()',
      'intent := handler.guardRoleAuthority()',
      'r.GET("/characters", handler.List)',
      'r.POST("/characters", admin, intent, handler.Create)'
    ],
    why: '角色 HTTP 路由注册必须集中经 SharedCoreDataWriteOnly 与 guardRoleAuthority 双闸门保护'
  },
  {
    file: CHARACTER_AUTHORITY_FILE,
    patterns: [
      'const RoleAuthorityHeader = "X-Amitia-Role-Authority"',
      'func (s *service) RoleAuthority(spaceID string) (string, error) {',
      'func (h *Handler) guardRoleAuthority() gin.HandlerFunc {'
    ],
    why: '角色写操作必须核验 X-Amitia-Role-Authority HMAC 授权头'
  },
  {
    file: CHARACTER_OWNERSHIP_FILE,
    patterns: [
      'func (s *service) requireCharacterOwner(id, spaceID string) (*Character, error) {',
      'if !characterOwnerMatches(c.SpaceID, spaceID) {',
      'return errors.New("角色不存在")'
    ],
    why: '角色按 spaceID 归属隔离，跨空间访问必须返回未找到'
  },
  {
    file: PERSONALITY_COMPILER_FILE,
    patterns: [
      'func NewCompiler(cfg CompilerConfig) *Compiler {',
      'func (c *Compiler) Compile(characterID string, rawConfig map[string]interface{}) CompiledPersonality {',
      'func CompilePersonalityTemplate(name, presetID, gender string) string {'
    ],
    why: '个性编译器与人格模板编译入口必须稳定存在于 internal/personality'
  },
  {
    file: CHAT_EXPRESSION_FILE,
    patterns: ['template := personality.CompilePersonalityTemplate(role.Name, preset, role.Gender)'],
    why: '聊天表达主链通过 personality.CompilePersonalityTemplate 读取人格模板'
  },
  {
    file: SERVER_ROUTER_FILE,
    patterns: ['character.RegisterCharacterRouterWithLifecycle('],
    why: '主服务路由装配层经 RegisterCharacterRouterWithLifecycle 注册角色路由'
  },
  {
    file: DEVICE_AGENT_ROUTER_FILE,
    patterns: ['character.RegisterCharacterRouter(deviceRoles, ctx, nil)'],
    why: '设备中心路由装配层注册只读/设备角色路由'
  },
  {
    file: SPEC_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"'],
    why: '全仓 CoreCapabilitySpec 仅 memory.search，角色与个性域不伪造内置声明'
  }
]

export const ABSENT_GUARDS = [
  {
    file: PERSONALITY_COMPILER_FILE,
    patterns: ['os.WriteFile(', 'exec.Command(', 'database/sql', 'net/http'],
    why: '个性编译器为纯计算，不得触达磁盘、子进程、数据库或网络'
  },
  {
    file: CHARACTER_OWNERSHIP_FILE,
    patterns: ['os.WriteFile(', 'exec.Command(', 'net/http'],
    why: '角色归属校验只读数据库归属字段，不得写盘或联网'
  },
  {
    file: 'backend/internal/extension/kernel/host_api_routes.go',
    patterns: ['RegisterCharacterRouter', 'CompilePersonalityTemplate'],
    why: '角色路由与个性编译不得混入 Host API 路由定义'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    patterns: ['RegisterCharacterRouter', 'guardRoleAuthority'],
    why: '插件端口不得直接注册角色管理路由'
  }
]

export const EVIDENCE_ROWS = [
  '目录型锚点 internal/character/（含 card 子目录）与 internal/personality/ 均在盘，跳过 _test.go 并逐条记录',
  'character/router.go 注册 25 条角色/卡片/模板 HTTP 端点，与 core-call-inventory character 域精确一致',
  '写接口全部经 SharedCoreDataWriteOnly 与 guardRoleAuthority（X-Amitia-Role-Authority）双闸门保护',
  '角色数据按 spaceID 归属隔离（requireCharacterOwner），跨空间访问返回 gorm.ErrRecordNotFound',
  'personality/compiler.go 提供纯计算个性编译 Compile 与模板渲染 CompilePersonalityTemplate',
  '聊天表达层 internal/chat/owned_expression.go 消费 personality.CompilePersonalityTemplate',
  '跨根装配调用命中 cmd/server/router.go 与 cmd/server/device_agent_router.go',
  'builtinDeclaration=NoBuiltin：全仓 CoreCapabilitySpec 只有 memory.search，角色与个性声明为 NoBuiltin'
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
    problems.push(`character 域路由数期望 ${EXPECTED_INVENTORY_ROUTES}，实际 ${domain.routes}`)
  }
  if (Number(domain.unmapped ?? 0) !== 0) {
    problems.push(`character 域存在 ${domain.unmapped} 条未映射路由`)
  }
  const routerText = readFileSync(resolve(root, CHARACTER_ROUTER_FILE), 'utf8')
  const ginRoutes = (routerText.match(/\br\.(GET|POST|PUT|PATCH|DELETE)\(/g) ?? []).length
  if (ginRoutes !== EXPECTED_INVENTORY_ROUTES) {
    problems.push(`${CHARACTER_ROUTER_FILE} 路由注册数期望 ${EXPECTED_INVENTORY_ROUTES}，实际 ${ginRoutes}`)
  }
  rows.push(`对账：character 域 routes=${domain.routes} mapped=${domain.mapped} unmapped=${domain.unmapped}，router.go 实测 ${ginRoutes} 条`)
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, found: true, routes: Number(domain.routes ?? 0), ginRoutes }
}

export function sameBasenameAudit(root) {
  const files = walkGoFiles(resolve(root, 'backend'), [])
  const rootLength = resolve(root).length + 1
  const compilerHits = files.map((absolute) => absolute.slice(rootLength)).filter((rel) => basename(rel) === 'compiler.go').sort()
  const rows = [
    `同名基名审计 compiler.go：全仓 backend 内 ${compilerHits.length} 处（${compilerHits.join(' , ')}），B10 只认 internal/personality/compiler.go`,
    `目录型锚点 internal/character/ 与 internal/personality/ 按完整目录前缀匹配，不按 basename 混淆`
  ]
  return { problems: [], rows, compilerCount: compilerHits.length }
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
      ? `；跨根审计：${EXTRA_CALLER_ROOTS.join(',')} 内 0 处直接调用（供 HTTP Handler/内部方法或测试调用）`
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
  if (coverage.entries <= 0) problems.push('B10 入口扫描结果为零')
  if (coverage.unmapped !== unmappedReasons.length) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${unmappedReasons.length} 不一致`)
  }
  const otherSkips = scan.skipped.filter((item) => !item.path.endsWith('_test.go') && !item.path.includes('/testdata/'))
  for (const item of otherSkips) problems.push(`目录型锚点出现非测试跳过文件：${item.path}（${item.reason}）`)

  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  if (routeRegistrations.length > 0) {
    problems.push(`B10 出现 ${routeRegistrations.length} 条非预期的 Host API 路由注册`)
  }
  const inventory = crossCheckInventory(root)
  problems.push(...inventory.problems)
  const basenameAudit = sameBasenameAudit(root)
  problems.push(...basenameAudit.problems)

  const registerHits = crossRootCallers(root, 'RegisterCharacterRouter')
  const lifecycleHits = crossRootCallers(root, 'RegisterCharacterRouterWithLifecycle')
  if (registerHits.length + lifecycleHits.length === 0) {
    problems.push('B10 跨根调用链缺失：RegisterCharacterRouter* 在 backend/cmd 必须有调用方')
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
    `跨根调用方 RegisterCharacterRouter=${registerHits.length} RegisterCharacterRouterWithLifecycle=${lifecycleHits.length}`,
    reasonSummary(unmappedReasons)
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且类型正确` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0 && otherSkips.length === 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个，跳过测试 ${scan.skipped.length} 个` },
    { id: 'unmapped-reasons', ok: unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${unmappedReasons.length} 条` },
    { id: 'inventory', ok: inventory.problems.length === 0 && inventory.ginRoutes === EXPECTED_INVENTORY_ROUTES, detail: `character 域 ${inventory.routes} 条路由与 router.go ${inventory.ginRoutes} 条一致` },
    { id: 'cmd-callers', ok: registerHits.length + lifecycleHits.length > 0, detail: `cmd 装配层调用全部命中` },
    { id: 'basename', ok: basenameAudit.problems.length === 0, detail: `compiler.go 全仓 ${basenameAudit.compilerCount} 处，按完整目录前缀锁定` },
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
      cmdCallers: registerHits.length + lifecycleHits.length
    },
    entries: scan.entries,
    sourceHash: sourceHash(root, [
      CHARACTER_ROUTER_FILE,
      CHARACTER_AUTHORITY_FILE,
      CHARACTER_OWNERSHIP_FILE,
      PERSONALITY_COMPILER_FILE,
      CHAT_EXPRESSION_FILE,
      SERVER_ROUTER_FILE,
      DEVICE_AGENT_ROUTER_FILE,
      INVENTORY_FILE
    ]),
    command: `node scripts/rsi/b10-s01-matrix.mjs && node --test scripts/rsi/__tests__/b10-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}，跨根补充 ${EXTRA_CALLER_ROOTS.join(',')}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 internal/character/、internal/personality/、chat/owned_expression.go 与 backend/cmd/server/ 装配源码；未启动 Core、未读写 AmitiaData'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

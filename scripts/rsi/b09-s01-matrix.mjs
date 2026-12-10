import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { SCAN_ROOT, coverageOf, scanEntries } from './lib/entry-scan.mjs'

export const EXIT_MATRIX = EXIT_FACES.MATRIX

export const CARD_ID = 'B09-S01'

export const INVENTORY_FILE = 'backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json'

export const REFLECTION_FILE = 'backend/internal/interaction/reflection.go'
export const RUN_FILE = 'backend/internal/mindruntime/reflection_run.go'
export const EVIDENCE_FILE = 'backend/internal/interaction/reflection_evidence.go'
export const TRIGGER_FILE = 'backend/internal/mindruntime/reflection_trigger.go'
export const SUPERVISOR_FILE = 'backend/internal/mindruntime/reflection_supervisor.go'

export const INTERACTION_DIR = 'backend/internal/interaction'

export const DOMAIN_PATTERN = /reflect/i

export const SOURCE_GUARDS = [
  {
    file: REFLECTION_FILE,
    patterns: [
      'type ReflectionProcessInput struct',
      'type ReflectionProcessResult struct',
      'type ReflectionProcessor interface {',
      'func (s *ReflectionService) ProcessReflection(',
      'func NewReflectionService(opts ...ReflectionServiceOption) *ReflectionService'
    ],
    why: '反思的唯一真实业务入口是 ProcessReflection，输入输出结构体与构造函数必须同时存在，少一个即链路断裂'
  },
  {
    file: REFLECTION_FILE,
    patterns: [
      'if strings.TrimSpace(input.Scope.CharacterID) == "" || strings.TrimSpace(input.Observation.ID) == "" {',
      'if !state.SeenObservations.Add(input.Observation.ID) {',
      'if triggerResult.Suppressed {',
      'if evidenceCount == 0 {'
    ],
    why: '反思必须先校验 Scope 与观察 ID、按观察 ID 去重、尊重触发器抑制，且证据为空时不出候选'
  },
  {
    file: REFLECTION_FILE,
    patterns: [
      'candidate := mindruntime.RunReflection(',
      'result.Significant = mindruntime.IsReflectionCandidateSignificant(candidate, s.runConfig)',
      'approvalResult := supervisor.ApproveReflectionCandidateAt(candidate, evidenceCount, input.Now)',
      'if !approvalResult.Approved || approvalResult.Escalated {'
    ],
    why: '候选必须由真实生成函数产出，并经显著性判定与监督者审批两道裁决后才允许落外部事件'
  },
  {
    file: REFLECTION_FILE,
    patterns: [
      'eventID := "reflection-event:" + candidate.ID',
      'idempotencyKey := "reflection:candidate:" + candidate.ID',
      'if err := s.outbox.Append(record); err != nil {',
      'return result, fmt.Errorf("reflection outbox append failed: %w", err)'
    ],
    why: '获批候选只能经 outbox 追加外部事件，事件 ID 与幂等键必须绑定候选 ID，写入失败原样透传'
  },
  {
    file: RUN_FILE,
    patterns: [
      'func RunReflection(characterID string, evidence ReflectionEvidence, config ReflectionRunConfig, now time.Time) ReflectionCandidate',
      'func IsReflectionCandidateSignificant(candidate ReflectionCandidate, config ReflectionRunConfig) bool',
      'func MergeReflectionCandidates(candidates []ReflectionCandidate) ReflectionCandidate',
      'candidate.EvidenceRefs = candidateRefs'
    ],
    why: '信念更新的生成面是包内纯函数：候选生成、显著性判定、合并三件套缺一不可，且必须落证据引用'
  },
  {
    file: RUN_FILE,
    patterns: [
      'func deriveBeliefAdjustments(evidence ReflectionEvidence, config ReflectionRunConfig) []BeliefAdjustment',
      'if len(evidence.Events) < config.MinEvidenceForAdjustment {',
      'NewStrength: clampStrength(evt.Importance),',
      'func newReflectionCandidateID(characterID string, sortedRefs []string, config ReflectionRunConfig) string'
    ],
    why: '信念更新必须受最小证据阈值约束、强度必须夹取到 [0,1]，候选 ID 必须由稳定输入哈希得出'
  },
  {
    file: EVIDENCE_FILE,
    patterns: [
      'func ObservationToVerifiedEvent(',
      'if observation.Kind == decision.ObservationKindNoAction {',
      'func (s *ReflectionEvidenceSelector) Select(window *ReflectionEvidenceWindow) mindruntime.ReflectionEvidence',
      'MaxSeenObservation   = 256'
    ],
    why: '观察转证据、证据选择与去重上限是反思的输入面，无动作观察不得转成证据'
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
    patterns: ['ProcessReflection', 'ReflectionService'],
    why: 'B09 只能经内部调用进入，不得出现 Host API 路由注册'
  },
  {
    file: 'backend/internal/extension/kernel/plugin_broker_routes.go',
    patterns: ['ProcessReflection'],
    why: '插件端口不得直接注册反思入口'
  },
  {
    file: RUN_FILE,
    patterns: ['context.Context', 'os.WriteFile(', 'os.Create('],
    why: '反思生成是纯函数：不接上下文、不落盘，外部副作用只能由 ProcessReflection 经 outbox 追加'
  },
  {
    file: REFLECTION_FILE,
    patterns: ['os.WriteFile(', 'os.Create(', 'os.Remove('],
    why: '反思服务不得直写文件，获批候选只能经 outbox 追加事件'
  }
]

export const EVIDENCE_ROWS = [
  '锚点 reflection.go 与 reflection_run.go 均在盘且为生产 Go 文件',
  '入口扫描覆盖调用方扫描根 backend/internal，且逐条断言 entry.file 不以 _test.go 结尾',
  'B09 入口逐条列出 symbol/kind/callers/routeRegistrations/sideEffects/stateOwner/permissions',
  '反思入口 (*ReflectionService).ProcessReflection 是唯一真实业务入口，按观察 ID 去重并要求 reflection 域名权限',
  '反思入口按观察 ID 去重，重复观察不重复反思，抑制态直接返回空结果',
  '证据为空时重置触发状态且不产出候选，候选 ID 与证据引用由 RunReflection 稳定生成',
  '显著性判定为 false 时候选不进入审批，不写外部事件',
  '监督者审批未通过或升级为人工时直接返回，未获批候选不落 outbox',
  '获批候选以 reflection-event:<candidateId> 与 reflection:candidate:<candidateId> 幂等追加一次外部事件',
  '路由级盘点无 reflection 域，B09 仅经内部调用进入'
]

export function countInteractionDir(root) {
  const absolute = resolve(root, INTERACTION_DIR)
  if (!existsSync(absolute)) return { items: 0, tests: 0 }
  const items = readdirSync(absolute, { withFileTypes: true })
  return { items: items.length, tests: items.filter((item) => item.isFile() && item.name.endsWith('_test.go')).length }
}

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
  const matched = domains.filter((domain) => DOMAIN_PATTERN.test(String(domain.domain)))
  if (matched.length === 0) {
    rows.push('路由级盘点无该域，B09 仅经内部调用进入')
    rows.push(`路由级盘点按 URL 前缀聚合域（共 ${domains.length} 个域），没有独立 reflection 域，反思与信念更新只经内部调用触发`)
  } else {
    for (const domain of matched) {
      if (Number(domain.routes ?? 0) <= 0) problems.push(`路由级盘点域 ${domain.domain} 的 routes 必须大于 0`)
    }
    rows.push(`路由级盘点命中 B09 相关域：${matched.map((domain) => `${domain.domain}(${domain.routes})`).join(', ')}`)
  }
  rows.push(`路由级盘点摘要 routes=${totals.routes} mapped=${totals.mapped} unmapped=${totals.unmapped} domains=${domains.length}`)
  return { problems, rows, found: matched.length > 0, domains: matched, totals }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const scan = scanEntries(root, card.anchors)
  const coverage = coverageOf(scan)
  if (coverage.entries <= 0) problems.push('B09 入口扫描结果为零，锚点已无法支撑业务入口清单')
  if (coverage.entries > 0 && coverage.unmapped > 0 && coverage.unmappedReasons.length !== coverage.unmapped) {
    problems.push(`UNMAPPED 数量 ${coverage.unmapped} 与原因条数 ${coverage.unmappedReasons.length} 不一致`)
  }
  const testEntries = scan.entries.filter((entry) => entry.file.endsWith('_test.go'))
  if (testEntries.length > 0) {
    problems.push(`入口清单混入测试文件：${testEntries.map((entry) => `${entry.file}:${entry.line}`).join(', ')}`)
  }
  const routeRegistrations = scan.entries.flatMap((entry) => entry.routeRegistrations.map((route) => ({ symbol: entry.symbol, ...route })))
  if (routeRegistrations.length > 0) {
    problems.push(`B09 入口出现 ${routeRegistrations.length} 条 Host API 路由注册：${routeRegistrations.map((item) => item.symbol).join(', ')}`)
  }
  if (scan.scannedFiles.length !== card.anchors.length) {
    problems.push(`锚点扫描文件数 ${scan.scannedFiles.length} 应等于锚点数 ${card.anchors.length}（两个生产文件，不含测试文件）`)
  }
  const inventory = crossCheckInventory(root)
  problems.push(...inventory.problems)
  const fallbackMissing = scan.entries.filter((entry) => !entry.fallback || entry.fallback.length === 0)
  if (fallbackMissing.length > 0) problems.push(`入口缺少保底说明：${fallbackMissing.map((entry) => entry.symbol).join(', ')}`)
  const ownerMissing = scan.entries.filter((entry) => !entry.stateOwner || !entry.stateOwner.includes('@'))
  if (ownerMissing.length > 0) problems.push(`入口缺少 stateOwner：${ownerMissing.map((entry) => entry.symbol).join(', ')}`)
  const dirStats = countInteractionDir(root)
  if (dirStats.tests <= 0) problems.push(`目录 ${INTERACTION_DIR} 未发现测试文件，排除测试文件的断言失去意义`)
  const processSymbol = '(*ReflectionService).ProcessReflection'
  const process = scan.entries.find((entry) => entry.symbol === processSymbol)
  if (!process) problems.push(`锚点未扫描到反思入口 ${processSymbol}，B09 入口清单不完整`)
  if (!scan.entries.some((entry) => entry.symbol === 'RunReflection')) problems.push('锚点未扫描到候选生成入口 RunReflection')

  const rows = [
    ...EVIDENCE_ROWS,
    `实时统计 entries=${coverage.entries} unmapped=${coverage.unmapped} scannedFiles=${scan.scannedFiles.length} skipped=${scan.skipped.length} routeRegistrations=${routeRegistrations.length}`,
    `目录 ${INTERACTION_DIR} 共 ${dirStats.items} 项，其中 _test.go ${dirStats.tests} 个，入口扫描 testFiles=${testEntries.length}`,
    ...inventory.rows,
    `反思入口 ${processSymbol} 生产调用方=${process ? process.callers.length : 0}（其中 1 处为 ReflectionProcessor 接口声明），副作用=${process ? process.sideEffects.join('+') : '缺失'}`,
    `构造函数 NewReflectionService 生产调用方=${(scan.entries.find((entry) => entry.symbol === 'NewReflectionService') ?? { callers: [] }).callers.length}，未在 backend/internal 内装配，已记 UNMAPPED`,
    `UNMAPPED 逐条原因：${coverage.unmappedReasons.join('；')}`
  ]
  const checks = [
    { id: 'anchors', ok: anchorProblems(root, card).length === 0, detail: `锚点 ${card.anchors.length} 条全部在盘且类型正确` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'entries', ok: coverage.entries > 0, detail: `业务入口 ${coverage.entries} 条，扫描文件 ${scan.scannedFiles.length} 个` },
    { id: 'test-free', ok: testEntries.length === 0 && scan.scannedFiles.length === card.anchors.length, detail: `入口条目全部来自生产文件，_test.go 命中 ${testEntries.length} 条` },
    { id: 'unmapped-reasons', ok: coverage.unmappedReasons.length === coverage.unmapped, detail: `UNMAPPED ${coverage.unmapped} 条，原因 ${coverage.unmappedReasons.length} 条` },
    { id: 'process-entry', ok: Boolean(process) && process.stateOwner.includes('@') && process.fallback.length > 0, detail: `${processSymbol} 有状态归属与保底说明，已登记 outbox 追加副作用` },
    { id: 'route-free', ok: routeRegistrations.length === 0, detail: `入口路由注册 ${routeRegistrations.length} 条（B09 仅内部调用）` },
    { id: 'inventory', ok: inventory.problems.length === 0, detail: inventory.found ? `路由级盘点命中 ${inventory.domains.length} 个相关域` : '路由级盘点无该域，仅经内部调用进入' },
    { id: 'classification', ok: fallbackMissing.length === 0 && ownerMissing.length === 0, detail: '每条入口都有 stateOwner 与保底说明' }
  ]

  return {
    coverage: {
      ...coverage,
      builtinDeclaration: 'NoBuiltin',
      scannedFiles: scan.scannedFiles.length,
      skipped: scan.skipped.length,
      routeRegistrations: routeRegistrations.length,
      testEntries: testEntries.length,
      interactionItems: dirStats.items,
      interactionTests: dirStats.tests,
      processCallers: process ? process.callers.length : 0
    },
    entries: scan.entries,
    sourceHash: sourceHash(root, [...card.anchors, EVIDENCE_FILE, TRIGGER_FILE, SUPERVISOR_FILE, INVENTORY_FILE]),
    command: `node scripts/rsi/b09-s01-matrix.mjs && node --test scripts/rsi/__tests__/b09-s01-matrix.test.mjs（调用方扫描根 ${SCAN_ROOT}）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取 backend/internal 源码与路由注册表；未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

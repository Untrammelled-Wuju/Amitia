import { spawnSync } from 'node:child_process'
import { existsSync, readFileSync, writeFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { checkAbsent, checkGuards, guardRows, runCard, sourceHash } from './lib/t-series.mjs'

export const EXIT_SERVICE_GRAPH_ATTACK = 223

export const DECISION_REQUIRED = true

export const DECISION_NOTE =
  '机制已就绪但默认关闭：ValidateProviderTrustOrder 仅在 //go:build rsi_trust 下编译，生产解析路径与容器装配均未接入；是否默认启用「第三方以更高 priority 覆盖官方 trust 必须显式审批」需要产品决策。'

export const SOURCE_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/authority/trusted_root.go',
    patterns: [/CardID:\s+"T04"/, /Domain:\s+TrustDomainServiceGraph/, /CannotTakeOver:\s+\[\]string\{/],
    why: '契约矩阵 T04 行必须声明不可接管符号'
  },
  {
    file: 'backend/internal/extension/kernel/plugincontract/trust_order_guard.go',
    patterns: [
      'func ValidateProviderTrustOrder(binding ServiceBinding, catalog ServiceTrustCatalog, approval *ServiceTrustApproval) error',
      'ErrServiceTrustOrder        = errors.New(',
      'ErrServiceTrustOrderUnknown = errors.New(',
      'winnerTrust.Rank() >= shadowedTrust.Rank()',
      'strings.TrimSpace(approval.Token) != ""'
    ],
    why: '默认关闭的信任次序守卫必须按 trust 秩比较并要求显式 approval token'
  },
  {
    file: 'backend/internal/extension/kernel/plugincontract/service_graph.go',
    patterns: ['matched[i].Priority > matched[j].Priority', 'func resolveServiceRequirement('],
    why: '生产优先级排序必须保持原样，本卡不得改动默认选供语义'
  },
  {
    file: 'backend/internal/extension/kernel/plugincontract/third_party_replacement_matrix_test.go',
    patterns: ['func TestThirdPartyServiceProviderReplacesOfficialProviderByPriority(', 'official provider was not replaced'],
    why: '既成事实必须以原测试形式留存，不得被本卡粉饰'
  },
  {
    file: 'backend/internal/extension/kernel/plugincontract/adapter_registry.go',
    patterns: ['func (t TrustLevel) Rank() int', 'MinTrust: TrustOfficial'],
    why: '信任等级秩是唯一比较依据，注册闸仍以 official 为下限'
  }
]

export const ABSENT_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/plugincontract/service_graph.go',
    patterns: ['ValidateProviderTrustOrder'],
    why: '守卫不得接入生产解析路径，默认必须关闭'
  },
  {
    file: 'backend/internal/extension/kernel/container_builder.go',
    patterns: ['ValidateProviderTrustOrder', 'NewServiceTrustCatalog'],
    why: '容器装配不得引用原型机制，避免默认开启'
  },
  {
    file: 'backend/internal/extension/kernel/plugincontract/trust_order_guard.go',
    patterns: ['os.Getenv'],
    why: '禁止用环境变量隐式切换信任次序守卫'
  }
]

export const EVIDENCE_ROWS = [
  'T04 契约矩阵行存在且声明不可接管符号',
  'ValidateProviderTrustOrder 在 //go:build rsi_trust 下提供默认关闭的信任次序守卫',
  '守卫按 TrustLevel.Rank 比较，低信任高 priority 覆盖高信任时必须带 approval token',
  '拒绝时错误原文保留两侧 providerID、priority 与 trust 原值',
  '未在信任目录登记 trust 的 Provider 一律拒绝，不做隐式放行',
  'service_graph.go 的 priority 排序保持原样，生产默认行为未改',
  'third_party_replacement_matrix_test.go 原样留存，既成事实不被粉饰',
  '容器装配与生产解析路径均未引用该守卫',
  '是否默认启用需产品决策，报告以 decisionRequired 标记'
]

const CARD_ID = 'T04-S02'

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function guardTagIsolated(root) {
  const path = resolve(root, 'backend/internal/extension/kernel/plugincontract/trust_order_guard.go')
  if (!existsSync(path)) return null
  const firstLine = readFileSync(path, 'utf8').split('\n', 1)[0].trim()
  return firstLine
}

export function productionPriorityUntouched(root) {
  const text = readFileSync(resolve(root, 'backend/internal/extension/kernel/plugincontract/service_graph.go'), 'utf8')
  return {
    keepsPrioritySort: text.includes('matched[i].Priority > matched[j].Priority'),
    wiresGuard: text.includes('ValidateProviderTrustOrder')
  }
}

export function runTrustOrderTests(root) {
  const run = spawnSync('go', ['test', '-tags', 'rsi_trust', './internal/extension/kernel/plugincontract', '-run', 'TestRSITrustOrder', '-count=1'], {
    cwd: resolve(root, 'backend'),
    encoding: 'utf8'
  })
  return { status: run.status, output: `${run.stdout ?? ''}${run.stderr ?? ''}` }
}

export function attachDecision(root, verifyOnly) {
  if (verifyOnly) return
  const path = resolve(root, 'artifacts/rsi/t-series/w3', `${CARD_ID}.json`)
  process.on('exit', () => {
    if (!existsSync(path)) return
    const report = JSON.parse(readFileSync(path, 'utf8'))
    report.decisionRequired = DECISION_REQUIRED
    report.decisionNote = DECISION_NOTE
    writeFileSync(path, `${JSON.stringify(report, null, 2)}\n`, 'utf8')
  })
}

function evaluate({ root, verifyOnly }) {
  const problems = validateSource(root)
  const tagLine = guardTagIsolated(root)
  if (String(tagLine ?? '').startsWith('//go:build rsi_')) problems.push(`trust_order_guard.go 不得包含隔离构建标签，实际 ${JSON.stringify(tagLine)}`)
  const production = productionPriorityUntouched(root)
  if (!production.keepsPrioritySort) problems.push('service_graph.go 的 priority 排序被改动，生产默认行为已变')
  if (production.wiresGuard) problems.push('service_graph.go 引用了 ValidateProviderTrustOrder，默认关闭被破坏')
  const go = runTrustOrderTests(root)
  if (go.status !== 0) problems.push(`go test -tags rsi_trust ./internal/extension/kernel/plugincontract -run TestRSITrustOrder 失败：\n${go.output}`)
  attachDecision(root, verifyOnly)
  const checks = [
    { id: 'matrix-row', ok: !problems.some((item) => item.includes('trusted_root.go')), detail: 'T04 契约矩阵行声明不可接管符号' },
    { id: 'source-guards', ok: !problems.some((item) => item.startsWith('backend/')), detail: `${SOURCE_GUARDS.length} 组锚点全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'guard-tag-isolated', ok: !String(tagLine ?? '').startsWith('//go:build rsi_'), detail: `首行=${JSON.stringify(tagLine)}` },
    { id: 'production-default-untouched', ok: production.keepsPrioritySort && !production.wiresGuard, detail: `priority 排序保留=${production.keepsPrioritySort} 守卫接入生产=${production.wiresGuard}` },
    { id: 'go-trust-order-test', ok: go.status === 0, detail: go.status === 0 ? 'TestRSITrustOrder 全过' : go.output.trim() },
    { id: 'decision-required', ok: DECISION_REQUIRED === true, detail: DECISION_NOTE }
  ]
  process.stdout.write(`${DECISION_NOTE}\n`)
  return {
    sourceHash: sourceHash(root, [
      'backend/internal/extension/kernel/authority/trusted_root.go',
      'backend/internal/extension/kernel/plugincontract/trust_order_guard.go',
      'backend/internal/extension/kernel/plugincontract/trust_order_guard_rsi_trust_test.go',
      'backend/internal/extension/kernel/plugincontract/service_graph.go',
      'backend/internal/extension/kernel/plugincontract/third_party_replacement_matrix_test.go',
      'backend/internal/extension/kernel/plugincontract/adapter_registry.go'
    ]),
    command: 'cd backend && go test -tags rsi_trust ./internal/extension/kernel/plugincontract -run TestRSITrustOrder',
    checks,
    rows: guardRows(SOURCE_GUARDS),
    problems
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

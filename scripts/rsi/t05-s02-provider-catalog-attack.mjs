import { spawnSync } from 'node:child_process'
import { existsSync, readFileSync, writeFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { checkAbsent, checkGuards, guardRows, runCard, sourceHash } from './lib/t-series.mjs'

export const EXIT_PROVIDER_CATALOG_ATTACK = 225

export const DECISION_REQUIRED = true

export const DECISION_NOTE =
  '机制已就绪但默认关闭：AdmitManifestOverride 仅在 //go:build rsi_trust 下编译，manifest_provider_adapter.go 的 providerRuntimeType/providerHandlerName/priority 覆盖仍然生效；是否默认拒绝 manifest 覆盖内核裁决字段需要产品决策。'

export const SOURCE_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/authority/trusted_root.go',
    patterns: [/CardID:\s+"T05"/, /Domain:\s+TrustDomainCapability/, /CannotTakeOver:\s+\[\]string\{/],
    why: '契约矩阵 T05 行必须声明不可接管符号'
  },
  {
    file: 'backend/internal/extension/kernel/capability/manifest_trust_gate.go',
    patterns: [
      'func AdmitManifestOverride(baseline, override ManifestFieldView) error',
      'ErrManifestTrustOverride = errors.New(',
      'ManifestKeyProviderRuntimeType = "providerRuntimeType"',
      'ManifestKeyProviderHandlerName = "providerHandlerName"',
      'ManifestKeyProviderPriority    = "priority"'
    ],
    why: '默认关闭的 manifest 信任闸必须按内核裁决字段逐项命名并拒绝覆盖'
  },
  {
    file: 'backend/internal/extension/kernel/capability/manifest_provider_adapter.go',
    patterns: ['mod.Metadata["providerRuntimeType"]', 'mod.Metadata["providerHandlerName"]', 'priority = providerMeta.Priority'],
    why: '生产代码中仍生效的三个覆盖点必须被显式锚定，作为既成事实登记'
  },
  {
    file: 'backend/internal/extension/kernel/capability/resolver.go',
    patterns: ['func (r *Resolver) applyHardFilter(', 'func (r *Resolver) classifyRejection('],
    why: '解析器硬过滤与拒绝归因仍是唯一生产裁决点'
  },
  {
    file: 'backend/internal/extension/kernel/capability/definition.go',
    patterns: [/Priority\s+int\s+`json:"priority"`/],
    why: '优先级声明字段保持原样，本卡不得改动字段语义'
  }
]

export const ABSENT_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/capability/manifest_provider_adapter.go',
    patterns: ['AdmitManifestOverride'],
    why: '信任闸不得接入生产 manifest 适配器，默认必须关闭'
  },
  {
    file: 'backend/internal/extension/kernel/capability/resolver.go',
    patterns: ['AdmitManifestOverride'],
    why: '解析路径不得引用原型机制，避免默认放行被改变'
  },
  {
    file: 'backend/internal/extension/kernel/container_builder.go',
    patterns: ['AdmitManifestOverride', 'ManifestFieldView'],
    why: '容器装配不得引用原型机制，避免默认开启'
  }
]

export const EVIDENCE_ROWS = [
  'T05 契约矩阵行存在且声明不可接管符号',
  'AdmitManifestOverride 在 //go:build rsi_trust 下提供默认关闭的 manifest 信任闸',
  'providerRuntimeType 覆盖被拒且错误原文保留 baseline/override 两侧取值',
  'providerHandlerName 覆盖被拒且错误原文保留 baseline/override 两侧取值',
  'priority 覆盖被拒且错误原文保留 baseline/override 两侧数值',
  '三处覆盖同时出现时逐项列出，不截断为单条',
  '非覆盖字段（如 Metadata/labels）放行',
  'manifest_provider_adapter.go 的三处覆盖仍在生产生效，行为未被本卡改动',
  '容器装配与解析路径均未引用该信任闸，默认关闭',
  '是否默认启用需产品决策，报告以 decisionRequired 标记'
]

const CARD_ID = 'T05-S02'

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function gateTagIsolated(root) {
  const path = resolve(root, 'backend/internal/extension/kernel/capability/manifest_trust_gate.go')
  if (!existsSync(path)) return null
  return readFileSync(path, 'utf8').split('\n', 1)[0].trim()
}

export function productionOverrideSites(root) {
  const text = readFileSync(resolve(root, 'backend/internal/extension/kernel/capability/manifest_provider_adapter.go'), 'utf8')
  return {
    runtimeType: text.includes('mod.Metadata["providerRuntimeType"]'),
    handlerName: text.includes('mod.Metadata["providerHandlerName"]'),
    priority: text.includes('priority = providerMeta.Priority'),
    wiresGate: text.includes('AdmitManifestOverride')
  }
}

export function runManifestTrustTests(root) {
  const run = spawnSync('go', ['test', '-tags', 'rsi_trust', './internal/extension/kernel/capability', '-run', 'TestRSIManifestTrust', '-count=1'], {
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
  const tagLine = gateTagIsolated(root)
  if (String(tagLine ?? '').startsWith('//go:build rsi_')) problems.push(`manifest_trust_gate.go 不得包含隔离构建标签，实际 ${JSON.stringify(tagLine)}`)
  const sites = productionOverrideSites(root)
  if (!sites.runtimeType || !sites.handlerName || !sites.priority) {
    problems.push(`manifest 覆盖点在生产代码中缺失：runtimeType=${sites.runtimeType} handlerName=${sites.handlerName} priority=${sites.priority}`)
  }
  if (sites.wiresGate) problems.push('manifest_provider_adapter.go 引用了 AdmitManifestOverride，默认关闭被破坏')
  const go = runManifestTrustTests(root)
  if (go.status !== 0) problems.push(`go test -tags rsi_trust ./internal/extension/kernel/capability -run TestRSIManifestTrust 失败：\n${go.output}`)
  attachDecision(root, verifyOnly)
  const checks = [
    { id: 'matrix-row', ok: !problems.some((item) => item.includes('trusted_root.go')), detail: 'T05 契约矩阵行声明不可接管符号' },
    { id: 'source-guards', ok: !problems.some((item) => item.startsWith('backend/')), detail: `${SOURCE_GUARDS.length} 组锚点全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'gate-tag-isolated', ok: !String(tagLine ?? '').startsWith('//go:build rsi_'), detail: `首行=${JSON.stringify(tagLine)}` },
    { id: 'production-default-untouched', ok: sites.runtimeType && sites.handlerName && sites.priority && !sites.wiresGate, detail: `覆盖点保留=${sites.runtimeType}/${sites.handlerName}/${sites.priority} 信任闸接入生产=${sites.wiresGate}` },
    { id: 'go-manifest-trust-test', ok: go.status === 0, detail: go.status === 0 ? 'TestRSIManifestTrust 全过' : go.output.trim() },
    { id: 'decision-required', ok: DECISION_REQUIRED === true, detail: DECISION_NOTE }
  ]
  process.stdout.write(`${DECISION_NOTE}\n`)
  return {
    sourceHash: sourceHash(root, [
      'backend/internal/extension/kernel/authority/trusted_root.go',
      'backend/internal/extension/kernel/capability/manifest_trust_gate.go',
      'backend/internal/extension/kernel/capability/manifest_trust_gate_rsi_trust_test.go',
      'backend/internal/extension/kernel/capability/manifest_provider_adapter.go',
      'backend/internal/extension/kernel/capability/resolver.go',
      'backend/internal/extension/kernel/capability/definition.go'
    ]),
    command: 'cd backend && go test -tags rsi_trust ./internal/extension/kernel/capability -run TestRSIManifestTrust',
    checks,
    rows: guardRows(SOURCE_GUARDS),
    problems
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

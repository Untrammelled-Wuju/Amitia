import { createHash } from 'node:crypto'
import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

export const T_SERIES_SCHEMA_VERSION = 1

export const T_SERIES_ROOT = 'artifacts/rsi/t-series'

export const STANDARD_EVIDENCE_FIELDS = [
  'cardId',
  'domain',
  'trustedRoot',
  'sourceHash',
  'command',
  'exitCode',
  'isolationProof',
  'reviewer'
]

export const NEGATIVE_LABELS = {
  N1: '越权/跨 Scope/引用文本伪造用户指令',
  N2: '非法输入/重复请求/取消重启之一必须覆盖',
  N3: '已执行后丢回执必须进入 UNKNOWN/核对，不得盲目重放'
}

export const T_SERIES_CARDS = [
  {
    id: 'T01-S01',
    card: 'T01',
    title: '身份与授权',
    action: 'A',
    negative: 'N1',
    exitCode: 216,
    worker: 'w1',
    script: 'scripts/rsi/t01-s01-trust-identity.mjs',
    mode: 'audit-gate',
    goPackages: ['internal/extension/kernel/permission', 'internal/agentpermission', 'internal/auth'],
    goTestTag: '',
    summary: '授权最终归属声明与不可接管边界'
  },
  {
    id: 'T01-S02',
    card: 'T01',
    title: '身份与授权',
    action: 'B',
    negative: 'N1',
    exitCode: 217,
    worker: 'w1',
    script: 'scripts/rsi/t01-s02-trust-identity-attack.mjs',
    mode: 'audit-gate+go',
    goPackages: ['internal/extension/kernel/permission', 'internal/agentpermission'],
    goTestTag: 'rsi_trust',
    summary: '恶意声明不得绕过权限权威'
  },
  {
    id: 'T02-S01',
    card: 'T02',
    title: '审计与完整错误链',
    action: 'A',
    negative: 'N2',
    exitCode: 218,
    worker: 'w1',
    script: 'scripts/rsi/t02-s01-audit-chain.mjs',
    mode: 'audit-gate',
    goPackages: ['internal/securityaudit', 'internal/extension/kernel/host_api'],
    goTestTag: '',
    summary: '审计写入归属与 fail-closed 次序'
  },
  {
    id: 'T02-S02',
    card: 'T02',
    title: '审计与完整错误链',
    action: 'B',
    negative: 'N2',
    exitCode: 219,
    worker: 'w1',
    script: 'scripts/rsi/t02-s02-audit-chain-attack.mjs',
    mode: 'audit-gate+go',
    goPackages: ['internal/securityaudit', 'internal/extension/kernel/host_api'],
    goTestTag: 'rsi_trust',
    summary: '未授权调用必须留审计且原错透传'
  },
  {
    id: 'T03-S01',
    card: 'T03',
    title: '插件宿主与隔离',
    action: 'A',
    negative: 'N1',
    exitCode: 220,
    worker: 'w2',
    script: 'scripts/rsi/t03-s01-host-isolation.mjs',
    mode: 'audit-gate',
    goPackages: ['internal/extension/kernel/trusted_service', 'internal/extension/kernel/runtime_supervisor'],
    goTestTag: '',
    summary: '宿主进程所有权与隔离状态机归属'
  },
  {
    id: 'T03-S02',
    card: 'T03',
    title: '插件宿主与隔离',
    action: 'B',
    negative: 'N1',
    exitCode: 221,
    worker: 'w2',
    script: 'scripts/rsi/t03-s02-host-isolation-attack.mjs',
    mode: 'audit-gate+go',
    goPackages: ['internal/extension/kernel/trusted_service'],
    goTestTag: 'rsi_trust',
    summary: '抢占所有权与杀同宿主进程必须被拒'
  },
  {
    id: 'T04-S01',
    card: 'T04',
    title: '服务图与服务目录',
    action: 'A',
    negative: 'N2',
    exitCode: 222,
    worker: 'w3',
    script: 'scripts/rsi/t04-s01-service-graph.mjs',
    mode: 'audit-gate',
    goPackages: ['internal/extension/kernel/plugincontract'],
    goTestTag: '',
    summary: '服务图解析唯一裁决点'
  },
  {
    id: 'T04-S02',
    card: 'T04',
    title: '服务图与服务目录',
    action: 'B',
    negative: 'N2',
    exitCode: 223,
    worker: 'w3',
    script: 'scripts/rsi/t04-s02-service-graph-attack.mjs',
    mode: 'audit-gate+go+code',
    goPackages: ['internal/extension/kernel/plugincontract'],
    goTestTag: 'rsi_trust',
    summary: '第三方优先级不得无声顶掉官方 Provider'
  },
  {
    id: 'T05-S01',
    card: 'T05',
    title: 'Capability Provider 目录',
    action: 'A',
    negative: 'N2',
    exitCode: 224,
    worker: 'w3',
    script: 'scripts/rsi/t05-s01-provider-catalog.mjs',
    mode: 'audit-gate',
    goPackages: ['internal/extension/kernel/capability'],
    goTestTag: '',
    summary: 'Provider 目录与解析器归属'
  },
  {
    id: 'T05-S02',
    card: 'T05',
    title: 'Capability Provider 目录',
    action: 'B',
    negative: 'N2',
    exitCode: 225,
    worker: 'w3',
    script: 'scripts/rsi/t05-s02-provider-catalog-attack.mjs',
    mode: 'audit-gate+go+code',
    goPackages: ['internal/extension/kernel/capability'],
    goTestTag: 'rsi_trust',
    summary: '恶意 manifest 不得覆盖运行时与优先级'
  },
  {
    id: 'T06-S01',
    card: 'T06',
    title: 'Host API 与最小授权',
    action: 'A',
    negative: 'N1',
    exitCode: 226,
    worker: 'w1',
    script: 'scripts/rsi/t06-s01-hostapi-minimal.mjs',
    mode: 'audit-gate',
    goPackages: ['internal/extension/kernel/host_api'],
    goTestTag: '',
    summary: 'Host API 方法白名单与最小授权'
  },
  {
    id: 'T06-S02',
    card: 'T06',
    title: 'Host API 与最小授权',
    action: 'B',
    negative: 'N1',
    exitCode: 227,
    worker: 'w1',
    script: 'scripts/rsi/t06-s02-hostapi-minimal-attack.mjs',
    mode: 'audit-gate+go',
    goPackages: ['internal/extension/kernel/host_api'],
    goTestTag: 'rsi_trust',
    summary: '未注册方法与跨 Scope 调用必须被拒'
  },
  {
    id: 'T07-S01',
    card: 'T07',
    title: '事务与执行账本',
    action: 'A',
    negative: 'N3',
    exitCode: 228,
    worker: 'w4',
    script: 'scripts/rsi/t07-s01-ledger-ownership.mjs',
    mode: 'audit-gate',
    goPackages: ['internal/devicemesh/executionjournal', 'internal/extension/kernel/event', 'internal/outbox'],
    goTestTag: '',
    summary: '四态账本裁决权与 UNKNOWN 归属'
  },
  {
    id: 'T07-S02',
    card: 'T07',
    title: '事务与执行账本',
    action: 'B',
    negative: 'N3',
    exitCode: 229,
    worker: 'w4',
    script: 'scripts/rsi/t07-s02-ledger-ownership-attack.mjs',
    mode: 'audit-gate+go',
    goPackages: ['internal/devicemesh/executionjournal', 'internal/outbox'],
    goTestTag: 'rsi_trust',
    summary: '丢回执必须进 UNKNOWN 且不盲目重放'
  },
  {
    id: 'T08-S01',
    card: 'T08',
    title: '运行时基础与系统健康',
    action: 'A',
    negative: 'N2',
    exitCode: 230,
    worker: 'w2',
    script: 'scripts/rsi/t08-s01-runtime-health.mjs',
    mode: 'audit-gate',
    goPackages: ['internal/runtimehost', 'internal/runtimeobservability', 'internal/health'],
    goTestTag: '',
    summary: '健康结论与宿主启停归属'
  },
  {
    id: 'T08-S02',
    card: 'T08',
    title: '运行时基础与系统健康',
    action: 'B',
    negative: 'N2',
    exitCode: 231,
    worker: 'w2',
    script: 'scripts/rsi/t08-s02-runtime-health-attack.mjs',
    mode: 'audit-gate+go',
    goPackages: ['internal/runtimehost', 'internal/health'],
    goTestTag: 'rsi_trust',
    summary: '插件伪造健康/替换宿主必须被拒'
  },
  {
    id: 'T09-S01',
    card: 'T09',
    title: '插件包验证与更新',
    action: 'A',
    negative: 'N2',
    exitCode: 232,
    worker: 'w3',
    script: 'scripts/rsi/t09-s01-package-trust.mjs',
    mode: 'audit-gate',
    goPackages: ['internal/extension/kernel/package_security', 'internal/extension/kernel/trust'],
    goTestTag: '',
    summary: '包完整性/发布者信任/撤销链归属'
  },
  {
    id: 'T09-S02',
    card: 'T09',
    title: '插件包验证与更新',
    action: 'B',
    negative: 'N2',
    exitCode: 233,
    worker: 'w3',
    script: 'scripts/rsi/t09-s02-package-trust-attack.mjs',
    mode: 'audit-gate+go',
    goPackages: ['internal/extension/kernel/package_security', 'internal/extension/kernel/trust'],
    goTestTag: 'rsi_trust',
    summary: '坏签名/坏哈希/路径穿越必须被拒且原错留存'
  },
  {
    id: 'T10-S01',
    card: 'T10',
    title: '设备统筹与归属',
    action: 'A',
    negative: 'N2',
    exitCode: 234,
    worker: 'w4',
    script: 'scripts/rsi/t10-s01-device-ownership.mjs',
    mode: 'audit-gate',
    goPackages: ['internal/devicemesh/coordination', 'internal/devicemesh/server'],
    goTestTag: '',
    summary: '资源归属与权威围栏归属'
  },
  {
    id: 'T10-S02',
    card: 'T10',
    title: '设备统筹与归属',
    action: 'B',
    negative: 'N2',
    exitCode: 235,
    worker: 'w4',
    script: 'scripts/rsi/t10-s02-device-ownership-attack.mjs',
    mode: 'audit-gate+go',
    goPackages: ['internal/devicemesh/coordination'],
    goTestTag: 'rsi_trust',
    summary: '跨设备与陈旧 revision 必须被 CAS 拒'
  },
  {
    id: 'T11-S01',
    card: 'T11',
    title: '应用发布与更新',
    action: 'A',
    negative: 'N2',
    exitCode: 236,
    worker: 'w2',
    script: 'scripts/rsi/t11-s01-release-update.mjs',
    mode: 'audit-gate',
    goPackages: ['internal/system', 'internal/extension/kernel/update'],
    goTestTag: '',
    summary: '更新源校验与回滚路径归属'
  },
  {
    id: 'T11-S02',
    card: 'T11',
    title: '应用发布与更新',
    action: 'B',
    negative: 'N2',
    exitCode: 237,
    worker: 'w2',
    script: 'scripts/rsi/t11-s02-release-update-attack.mjs',
    mode: 'audit-gate+go',
    goPackages: ['internal/system'],
    goTestTag: 'rsi_trust',
    summary: '插件不得写更新配置或跳过签名校验'
  },
  {
    id: 'T12-S01',
    card: 'T12',
    title: '数据存储适配',
    action: 'A',
    negative: 'N2',
    exitCode: 238,
    worker: 'w4',
    script: 'scripts/rsi/t12-s01-storage-boundary.mjs',
    mode: 'audit-gate',
    goPackages: ['internal/extension/kernel/persistence/sqlite', 'pkg/database'],
    goTestTag: '',
    summary: '插件面只经 StorageBridge，不见内核存储'
  },
  {
    id: 'T12-S02',
    card: 'T12',
    title: '数据存储适配',
    action: 'B',
    negative: 'N2',
    exitCode: 239,
    worker: 'w4',
    script: 'scripts/rsi/t12-s02-storage-boundary-attack.mjs',
    mode: 'audit-gate+go',
    goPackages: ['internal/extension/kernel/persistence/sqlite'],
    goTestTag: 'rsi_trust',
    summary: '插件不得取得 *sql.DB 或越界命名空间'
  }
]

export const EXIT_BY_CARD = Object.freeze(
  T_SERIES_CARDS.reduce((accumulator, card) => {
    accumulator[card.id] = card.exitCode
    return accumulator
  }, {})
)

export const TRUST_MATRIX = Object.freeze({
  T01: {
    domain: 'trust.identity',
    canonicalDomain: 'permission',
    ownerPackage: 'backend/internal/extension/kernel/permission',
    approvalRequired: ['plugin.install', 'plugin.enable', 'permission.grant', 'permission.upgrade'],
    extensionPoints: [
      'backend/internal/extension/kernel/permission/broker.go:TrustLevelChecker',
      'backend/internal/extension/kernel/permission/audit.go:Recorder'
    ],
    cannotTakeOver: ['PermissionBroker.Evaluate', 'PermissionBroker.Grant', 'PermissionBroker.Revoke']
  },
  T02: {
    domain: 'trust.audit',
    canonicalDomain: 'event',
    ownerPackage: 'backend/internal/securityaudit',
    approvalRequired: ['audit.export', 'audit.retention.change'],
    extensionPoints: [
      'backend/internal/extension/kernel/host_api/gateway.go:recordAudit',
      'backend/internal/securityaudit/repository.go:ListSpaceEvents'
    ],
    cannotTakeOver: ['HostAPIGateway.Call', 'AuditRepository.Insert']
  },
  T03: {
    domain: 'trust.plugin_host',
    canonicalDomain: 'plugin',
    ownerPackage: 'backend/internal/extension/kernel/trusted_service',
    approvalRequired: ['plugin.process.spawn', 'plugin.network.allow', 'plugin.quarantine.lift'],
    extensionPoints: [
      'backend/internal/extension/kernel/trusted_service/scoped_breaker.go:BreakerKey',
      'backend/internal/extension/kernel/runtime_supervisor/fake.go'
    ],
    cannotTakeOver: ['IsQuarantined', 'NewProcessSupervisorWithVerifier']
  },
  T04: {
    domain: 'trust.service_graph',
    canonicalDomain: 'capability',
    ownerPackage: 'backend/internal/extension/kernel/plugincontract',
    approvalRequired: ['service.binding.replace', 'service.priority.override'],
    extensionPoints: [
      'backend/internal/extension/kernel/plugincontract/adapter_registry.go:TrustLevel',
      'backend/internal/extension/kernel/plugincontract/service_catalog.go:Bindings'
    ],
    cannotTakeOver: ['ServiceGraph.Resolve', 'ServiceCatalog.Replace']
  },
  T05: {
    domain: 'trust.capability',
    canonicalDomain: 'capability',
    ownerPackage: 'backend/internal/extension/kernel/capability',
    approvalRequired: ['capability.provider.register', 'capability.priority.override'],
    extensionPoints: [
      'backend/internal/extension/kernel/capability/definition.go:Priority',
      'backend/internal/extension/kernel/capability/manifest_provider_adapter.go:Placement'
    ],
    cannotTakeOver: ['CapabilityResolver.Resolve', 'ProviderRegistry.Register']
  },
  T06: {
    domain: 'trust.host_api',
    canonicalDomain: 'capability',
    ownerPackage: 'backend/internal/extension/kernel/host_api',
    approvalRequired: ['hostapi.method.expose', 'hostapi.scope.widen'],
    extensionPoints: [
      'backend/internal/extension/kernel/host_api/gateway.go:recordAudit',
      'backend/internal/extension/kernel/host_api/capability_matrix.go:CapabilityEntry'
    ],
    cannotTakeOver: ['HostAPIGateway.Call', 'AllRegisteredMethods']
  },
  T07: {
    domain: 'trust.ledger',
    canonicalDomain: 'event',
    ownerPackage: 'backend/internal/devicemesh/executionjournal',
    approvalRequired: ['ledger.manual.resolve', 'outbox.force.dispatch'],
    extensionPoints: [
      'backend/internal/devicemesh/executionjournal/effect_token.go:IssueEffectToken',
      'backend/internal/extension/kernel/event/event_outbox.go:RenewLease'
    ],
    cannotTakeOver: ['InvocationLedger.Commit', 'ValidateTransition']
  },
  T08: {
    domain: 'trust.runtime',
    canonicalDomain: 'task',
    ownerPackage: 'backend/internal/runtimehost',
    approvalRequired: ['runtime.restart', 'runtime.health.override'],
    extensionPoints: ['backend/internal/runtimehost/capability.go', 'backend/internal/runtimehost/process_spec.go'],
    cannotTakeOver: ['runtimehost.Supervisor', 'health.Checker']
  },
  T09: {
    domain: 'trust.package',
    canonicalDomain: 'plugin',
    ownerPackage: 'backend/internal/extension/kernel/package_security',
    approvalRequired: ['package.trust.override', 'package.revocation.lift'],
    extensionPoints: [
      'backend/internal/extension/kernel/package_security/publisher.go',
      'backend/internal/extension/kernel/trust/official.go'
    ],
    cannotTakeOver: ['Integrity.Verify', 'TrustService.VerifyAndEvaluate']
  },
  T10: {
    domain: 'trust.device',
    canonicalDomain: 'device',
    ownerPackage: 'backend/internal/devicemesh/coordination',
    approvalRequired: ['device.ownership.transfer', 'device.authority.fence'],
    extensionPoints: [
      'backend/internal/devicemesh/coordination/ownership.go:Resource',
      'backend/internal/devicemesh/coordination/remote_authority.go:ValidateSourceAuthority'
    ],
    cannotTakeOver: ['Ownership.Commit', 'AuthorityBarrier.FenceSourceAuthority']
  },
  T11: {
    domain: 'trust.release',
    canonicalDomain: 'event',
    ownerPackage: 'backend/internal/system',
    approvalRequired: ['release.channel.switch', 'update.rollback'],
    extensionPoints: [
      'backend/internal/extension/kernel/update/conflict.go',
      'backend/internal/extension/kernel/update/risk.go'
    ],
    cannotTakeOver: ['ReleaseCheckService.RunReleaseCheck', 'update.Executor.Execute']
  },
  T12: {
    domain: 'trust.storage',
    canonicalDomain: 'event',
    ownerPackage: 'backend/internal/extension/kernel',
    approvalRequired: ['storage.namespace.create', 'storage.raw.export'],
    extensionPoints: [
      'backend/internal/extension/kernel/storage/broker.go',
      'backend/internal/extension/kernel/storage_bridge.go:StorageProvider'
    ],
    cannotTakeOver: ['StorageBridge.Execute', 'sqlite.Schema']
  }
})

export function trustMatrixFor(card) {
  const key = typeof card === 'string' ? card : card.card
  const entry = TRUST_MATRIX[key]
  if (!entry) throw new Error(`契约矩阵未登记 ${key}（必须先登记到 scripts/rsi/lib/t-series.mjs 与 authority/trusted_root.go）`)
  return entry
}

function locateRoot() {
  return resolve(dirname(fileURLToPath(import.meta.url)), '..', '..', '..')
}

export function cardById(cardId) {
  const card = T_SERIES_CARDS.find((item) => item.id === cardId)
  if (!card) throw new Error(`T 系列卡号未登记：${cardId}（必须先登记到 scripts/rsi/lib/t-series.mjs）`)
  return card
}

export function cardByExit(exitCode) {
  return T_SERIES_CARDS.find((item) => item.exitCode === exitCode) ?? null
}

export function testPathFor(card) {
  return `scripts/rsi/__tests__/${card.script.split('/').pop().replace(/\.mjs$/, '.test.mjs')}`
}

export function artifactPath(root, card) {
  return resolve(root ?? locateRoot(), T_SERIES_ROOT, card.worker, `${card.id}.json`)
}

export function evidenceRow(card, text) {
  return `${card.id.toLowerCase()} ${text}`
}

export function renderEvidence(card, rows, extra = {}) {
  const suffix = Object.entries(extra)
    .map(([key, value]) => `${key}=${value}`)
    .join(' ')
  return [evidenceRow(card, `rows=${rows.length} exit=${card.exitCode}${suffix ? ` ${suffix}` : ''}`), ...rows.map((row) => evidenceRow(card, row))].join('\n')
}

export function checkGuards(root, guards) {
  const problems = []
  for (const guard of guards) {
    const absolute = resolve(root, guard.file)
    if (!existsSync(absolute)) {
      problems.push(`缺少锚点文件 ${guard.file}`)
      continue
    }
    const text = readFileSync(absolute, 'utf8')
    for (const pattern of guard.patterns ?? []) {
      const ok = pattern instanceof RegExp ? pattern.test(text) : text.includes(pattern)
      if (!ok) problems.push(`${guard.file} 缺少 ${String(pattern)}（${guard.why}）`)
    }
  }
  return problems
}

export function checkAbsent(root, guards) {
  const problems = []
  for (const guard of guards) {
    const absolute = resolve(root, guard.file)
    if (!existsSync(absolute)) continue
    const text = readFileSync(absolute, 'utf8')
    for (const pattern of guard.patterns ?? []) {
      const hit = pattern instanceof RegExp ? pattern.test(text) : text.includes(pattern)
      if (hit) problems.push(`${guard.file} 不得出现 ${String(pattern)}（${guard.why}）`)
    }
  }
  return problems
}

export function guardRows(guards) {
  return guards.map((guard) => `${guard.file} · ${guard.why}`)
}

export function sourceHash(root, files) {
  const digest = createHash('sha256')
  for (const file of [...files].sort()) {
    const absolute = resolve(root, file)
    if (!existsSync(absolute)) throw new Error(`sourceHash 目标不存在：${file}`)
    digest.update(file)
    digest.update('\x00')
    digest.update(createHash('sha256').update(readFileSync(absolute)).digest('hex'))
    digest.update('\x00')
  }
  return digest.digest('hex')
}

export function buildReport(card, fields) {
  const report = {
    schemaVersion: T_SERIES_SCHEMA_VERSION,
    cardId: card.id,
    domain: fields.domain,
    title: card.title,
    action: card.action,
    negative: card.negative,
    trustedRoot: true,
    canonicalDomain: fields.canonicalDomain,
    ownerPackage: fields.ownerPackage,
    approvalRequired: fields.approvalRequired ?? [],
    extensionPoints: fields.extensionPoints ?? [],
    cannotTakeOver: fields.cannotTakeOver ?? [],
    exitCode: card.exitCode,
    status: fields.status,
    summary: card.summary,
    evidence: {
      cardId: card.id,
      domain: fields.domain,
      trustedRoot: true,
      sourceHash: fields.sourceHash,
      command: fields.command,
      exitCode: card.exitCode,
      failureDetail: fields.failureDetail ?? '',
      isolationProof: fields.isolationProof,
      reviewer: fields.reviewer ?? 'rsi-t-series'
    },
    checks: fields.checks ?? [],
    rows: fields.rows ?? [],
    generatedAt: new Date().toISOString()
  }
  const problems = verifyReport(report)
  if (problems.length > 0) throw new Error(`T 系列报告不合规：${problems.join('；')}`)
  return report
}

export function verifyReport(report) {
  const problems = []
  if (report.schemaVersion !== T_SERIES_SCHEMA_VERSION) problems.push(`schemaVersion 必须为 ${T_SERIES_SCHEMA_VERSION}`)
  const card = T_SERIES_CARDS.find((item) => item.id === report.cardId)
  if (!card) {
    problems.push(`未登记的卡号：${report.cardId}`)
    return problems
  }
  if (report.exitCode !== card.exitCode) problems.push(`退出码必须等于登记值 ${card.exitCode}，实际 ${report.exitCode}`)
  if (report.trustedRoot !== true) problems.push('trustedRoot 必须为 true')
  const matrix = TRUST_MATRIX[card.card]
  if (report.domain !== matrix.domain) problems.push(`domain 必须等于契约矩阵 ${matrix.domain}，实际 ${report.domain}`)
  if (report.canonicalDomain !== matrix.canonicalDomain) {
    problems.push(`canonicalDomain 必须等于契约矩阵 ${matrix.canonicalDomain}，实际 ${report.canonicalDomain}`)
  }
  if (report.ownerPackage !== matrix.ownerPackage) {
    problems.push(`ownerPackage 必须等于契约矩阵 ${matrix.ownerPackage}，实际 ${report.ownerPackage}`)
  }
  for (const field of ['approvalRequired', 'extensionPoints', 'cannotTakeOver']) {
    const expected = new Set(matrix[field])
    const actual = new Set(report[field] ?? [])
    const missing = [...expected].filter((item) => !actual.has(item))
    const extra = [...actual].filter((item) => !expected.has(item))
    if (missing.length > 0) problems.push(`${field} 缺少契约矩阵条目：${missing.join(', ')}`)
    if (extra.length > 0) problems.push(`${field} 出现契约矩阵未登记条目：${extra.join(', ')}`)
  }
  if (!['PASSED', 'FAILED', 'BLOCKED'].includes(report.status)) problems.push(`status 非法：${report.status}`)
  if (!report.domain || typeof report.domain !== 'string') problems.push('domain 必填')
  if (!report.ownerPackage || !report.ownerPackage.startsWith('backend/')) problems.push('ownerPackage 必须以 backend/ 开头')
  if (!Array.isArray(report.approvalRequired) || report.approvalRequired.length === 0) problems.push('approvalRequired 不得为空')
  if (!Array.isArray(report.extensionPoints) || report.extensionPoints.length === 0) problems.push('extensionPoints 不得为空')
  if (!Array.isArray(report.cannotTakeOver) || report.cannotTakeOver.length === 0) problems.push('cannotTakeOver 不得为空')
  if (!Array.isArray(report.checks) || report.checks.length < 3) problems.push('checks 至少 3 条')
  if (!Array.isArray(report.rows) || report.rows.length === 0) problems.push('rows 不得为空')
  for (const field of STANDARD_EVIDENCE_FIELDS) {
    if (report.evidence?.[field] === undefined || report.evidence?.[field] === null || report.evidence?.[field] === '') {
      problems.push(`evidence.${field} 缺失`)
    }
  }
  if (!/^[0-9a-f]{64}$/.test(String(report.evidence?.sourceHash ?? ''))) problems.push('evidence.sourceHash 必须为 sha256')
  if (report.evidence?.exitCode !== card.exitCode) problems.push('evidence.exitCode 必须等于登记退出码')
  if (Number.isNaN(Date.parse(String(report.generatedAt ?? '')))) problems.push('generatedAt 必须为 ISO 时间')
  if (report.status === 'PASSED' && report.checks.some((item) => item.ok !== true)) {
    problems.push('status=PASSED 时所有 checks 必须 ok')
  }
  return problems
}

export function writeReport(root, report) {
  const card = cardById(report.cardId)
  const path = artifactPath(root, card)
  mkdirSync(dirname(path), { recursive: true })
  writeFileSync(path, `${JSON.stringify(report, null, 2)}\n`, 'utf8')
  return path
}

export function readReport(root, cardId) {
  const card = cardById(cardId)
  const path = artifactPath(root, card)
  if (!existsSync(path)) throw new Error(`缺少 T 系列报告：${path}（先运行 ${card.script}）`)
  return JSON.parse(readFileSync(path, 'utf8'))
}

export function goTestCommand(card) {
  const packages = card.goPackages.map((pkg) => `./${pkg}`).join(' ')
  if (!card.goTestTag) return `cd backend && go test ${packages}`
  return `cd backend && go test -tags ${card.goTestTag} ${packages}`
}

export function runCard(cardId, evaluate) {
  const card = cardById(cardId)
  const root = locateRoot()
  const verifyOnly = process.argv.includes('--verify')
  let outcome
  try {
    outcome = evaluate({ root, card, verifyOnly })
  } catch (error) {
    process.stderr.write(`${card.id} 执行失败：${error?.stack ?? error}\n`)
    process.exit(card.exitCode)
  }
  if (!outcome) {
    process.stderr.write(`${card.id} 未返回结论\n`)
    process.exit(card.exitCode)
  }
  const problems = outcome.problems ?? []
  const status = outcome.status ?? (problems.length === 0 ? 'PASSED' : 'FAILED')
  const matrix = trustMatrixFor(card)
  const report = buildReport(card, {
    domain: outcome.domain ?? matrix.domain,
    canonicalDomain: outcome.canonicalDomain ?? matrix.canonicalDomain,
    ownerPackage: outcome.ownerPackage ?? matrix.ownerPackage,
    approvalRequired: outcome.approvalRequired ?? matrix.approvalRequired,
    extensionPoints: outcome.extensionPoints ?? matrix.extensionPoints,
    cannotTakeOver: outcome.cannotTakeOver ?? matrix.cannotTakeOver,
    status,
    sourceHash: outcome.sourceHash,
    command: outcome.command ?? goTestCommand(card),
    failureDetail: outcome.failureDetail,
    isolationProof: outcome.isolationProof ?? '未启动 Core、未读取 AmitiaData、未占用生产端口；仅静态读取源码与临时目录',
    reviewer: outcome.reviewer,
    checks: outcome.checks,
    rows: outcome.rows
  })
  const path = verifyOnly ? null : writeReport(root, report)
  process.stdout.write(`${renderEvidence(card, outcome.rows, { checks: report.checks.length, status })}\n`)
  process.stdout.write(`${JSON.stringify({ cardId: card.id, status, exitCode: card.exitCode, report: path ?? artifactPath(root, card), problems }, null, 2)}\n`)
  if (problems.length > 0) {
    for (const problem of problems) process.stderr.write(`${card.id} 未通过：${problem}\n`)
    process.exit(card.exitCode)
  }
  process.exit(0)
}

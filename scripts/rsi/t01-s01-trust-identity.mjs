import { spawnSync } from 'node:child_process'
import { readFileSync, readdirSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { checkAbsent, checkGuards, goTestCommand, guardRows, runCard, sourceHash } from './lib/t-series.mjs'

export const EXIT_TRUST_IDENTITY = 216

export const SOURCE_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/authority/trusted_root.go',
    patterns: [/CardID:\s+"T01"/, /Domain:\s+TrustDomainIdentity/, /TrustedRoot:\s+true/],
    why: '契约矩阵 T01 行必须标记 TRUSTED_ROOT'
  },
  {
    file: 'backend/internal/extension/kernel/permission/broker.go',
    patterns: [
      'type PermissionBroker interface',
      'type TrustLevelChecker interface',
      'func (b *DefaultPermissionBroker) Evaluate',
      'func (b *DefaultPermissionBroker) Grant',
      'func (b *DefaultPermissionBroker) Revoke',
      'func (b *DefaultPermissionBroker) SetTrustLevelChecker'
    ],
    why: '授权最终裁决点与信任钩子必须同处可信根'
  },
  {
    // C01-02 容器装配拆分后，信任检查器注入迁入 container_build_foundation.go。
    file: 'backend/internal/extension/kernel/container_build_foundation.go',
    patterns: ['permBroker.SetTrustLevelChecker(newRepositoryPermissionTrustChecker'],
    why: '信任检查器由容器装配（foundation 阶段），插件无法注入'
  },
  {
    file: 'backend/internal/extension/kernel/container_builder.go',
    patterns: ['authority.MustValidate()'],
    why: '容器装配仍调用可信根强校验'
  },
  {
    file: 'backend/internal/agentpermission/policy.go',
    patterns: ['func (s *Service) Evaluate', 'func lowerPermission'],
    why: 'Agent 准入只能降级权限，不能提权'
  },
  {
    file: 'backend/internal/extension/kernel/execution/approval_broker.go',
    patterns: ['func (b *ApprovalBroker) Await', 'func (b *ApprovalBroker) ResolveWithActor'],
    why: '用户审批是可信根内唯一放行动作'
  },
  {
    file: 'backend/internal/extension/kernel/permission/audit.go',
    patterns: ['func (r *PermissionAuditRecorder) RecordEvaluation', 'func (r *PermissionAuditRecorder) RecordGrant'],
    why: '每次裁决与授予都必须留审计记录'
  }
]

export const ABSENT_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/container_build_foundation.go',
    patterns: ['SetTrustLevelChecker(nil)'],
    why: '禁止用 nil 信任检查器静默关闭信任判定'
  },
  {
    file: 'backend/internal/extension/kernel/permission/broker.go',
    patterns: ['backend/internal/extension/kernel/domain"'],
    why: '授权包不得反向依赖插件定义模型作为授权依据'
  }
]

export const EVIDENCE_ROWS = [
  'T01 契约矩阵行存在且 TrustedRoot=true',
  'PermissionBroker 接口暴露 Evaluate/Grant/Revoke 且为唯一裁决入口',
  'TrustLevelChecker 由 kernel 容器注入，第三方无法替换实现',
  'Agent 准入策略只允许 lowerPermission 降级',
  '用户审批经由 ApprovalBroker.Await 与 ResolveWithActor',
  '裁决与授予均写入 PermissionAuditRecorder',
  'nil 信任检查器被守卫禁止',
  '授权包不反向依赖插件定义模型'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function countBrokerDeclarations(root) {
  const dir = resolve(root, 'backend/internal/extension/kernel/permission')
  let count = 0
  for (const name of readdirSync(dir)) {
    if (!name.endsWith('.go') || name.endsWith('_test.go')) continue
    const text = readFileSync(resolve(dir, name), 'utf8')
    for (const _ of text.matchAll(/type\s+DefaultPermissionBroker\s+struct/g)) count += 1
  }
  return count
}

export function runGoAuthorityTests(root) {
  const run = spawnSync('go', ['test', './internal/extension/kernel/authority', '-run', 'TestTrustedRoot', '-count=1'], {
    cwd: resolve(root, 'backend'),
    encoding: 'utf8'
  })
  return { status: run.status, output: `${run.stdout ?? ''}${run.stderr ?? ''}` }
}

function evaluate({ root }) {
  const problems = validateSource(root)
  const brokerCount = countBrokerDeclarations(root)
  if (brokerCount !== 1) problems.push(`permission 包内 DefaultPermissionBroker 声明数必须为 1，实际 ${brokerCount}`)
  const go = runGoAuthorityTests(root)
  if (go.status !== 0) problems.push(`go test ./internal/extension/kernel/authority 失败：\n${go.output}`)
  const checks = [
    { id: 'matrix-row', ok: !problems.some((item) => item.includes('trusted_root.go')), detail: 'T01 契约矩阵行标记 TRUSTED_ROOT' },
    { id: 'source-guards', ok: !problems.some((item) => item.startsWith('backend/')), detail: `${SOURCE_GUARDS.length} 组锚点全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'single-broker', ok: brokerCount === 1, detail: `DefaultPermissionBroker 声明数=${brokerCount}` },
    { id: 'trust-wiring', ok: !problems.some((item) => item.includes('container_build_foundation.go') || item.includes('container_builder.go')), detail: '容器注入 RepositoryPermissionTrustChecker' },
    { id: 'go-authority-test', ok: go.status === 0, detail: go.status === 0 ? 'TestTrustedRoot 全过' : go.output.trim() }
  ]
  return {
    domain: 'trust.identity',
    canonicalDomain: 'permission',
    ownerPackage: 'backend/internal/extension/kernel/permission',
    approvalRequired: ['plugin.install', 'plugin.enable', 'permission.grant', 'permission.upgrade'],
    extensionPoints: [
      'backend/internal/extension/kernel/permission/broker.go:TrustLevelChecker',
      'backend/internal/extension/kernel/permission/audit.go:Recorder'
    ],
    cannotTakeOver: ['PermissionBroker.Evaluate', 'PermissionBroker.Grant', 'PermissionBroker.Revoke'],
    sourceHash: sourceHash(root, [
      'backend/internal/extension/kernel/authority/trusted_root.go',
      'backend/internal/extension/kernel/permission/broker.go',
      'backend/internal/extension/kernel/permission/audit.go',
      'backend/internal/agentpermission/policy.go',
      'backend/internal/extension/kernel/execution/approval_broker.go',
      'backend/internal/extension/kernel/container_builder.go',
      'backend/internal/extension/kernel/container_build_foundation.go'
    ]),
    command: `node scripts/rsi/t01-s01-trust-identity.mjs && ${goTestCommand({ goPackages: ['internal/extension/kernel/authority'], goTestTag: '' })} -run TestTrustedRoot`,
    checks,
    rows: guardRows(SOURCE_GUARDS),
    problems
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard('T01-S01', evaluate)
}

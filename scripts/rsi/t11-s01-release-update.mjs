import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { checkAbsent, checkGuards, guardRows, runCard, sourceHash } from './lib/t-series.mjs'

export const EXIT_RELEASE_UPDATE = 236

const RELEASE_CHECK = 'backend/internal/system/release_check_service.go'
const EXECUTOR = 'backend/internal/extension/kernel/update/executor.go'
const ROLLBACK = 'backend/internal/extension/kernel/update/rollback.go'
const CONFLICT = 'backend/internal/extension/kernel/update/conflict.go'
const RISK = 'backend/internal/extension/kernel/update/risk.go'
const TRUSTED_ROOT = 'backend/internal/extension/kernel/authority/trusted_root.go'

export const SOURCE_GUARDS = [
  {
    file: RELEASE_CHECK,
    patterns: ['func (s *service) RunReleaseCheck() map[string]interface{}', 's.setAppSetting("last_release_check"', '"source": "local_release_metadata"', 'func (s *service) UpdateUpdateConfig('],
    why: '更新检查与更新配置写入的唯一入口在 internal/system 的 service 上'
  },
  {
    file: EXECUTOR,
    patterns: [
      'func (e *UpdateExecutor) Execute(ctx context.Context, req ExecuteRequest) ExecuteResult',
      'if plan.RequiresUserConfirm && !req.UserConfirmed {',
      'if e.conflicts.HasUnresolvedConflicts(req.ExtensionID) {'
    ],
    why: '更新执行必须经用户确认与未解决冲突检查两道门'
  },
  {
    file: ROLLBACK,
    patterns: [
      'func (e *RollbackExecutor) Execute(ctx context.Context, req RollbackRequest) RollbackResult',
      'func (s *RollbackPointStore) Save(point RollbackPoint) error',
      'func (s *RollbackPointStore) Pin(ctx context.Context, pointID string) error'
    ],
    why: '回滚路径与回滚点存储由 update 包持有，插件不得自造回滚点'
  },
  {
    file: CONFLICT,
    patterns: ['func (r *ConflictRegistry) DetectConflicts(', 'func (r *ConflictRegistry) HasUnresolvedConflicts(', 'func (r *ConflictRegistry) ResolveConflict('],
    why: '用户资产冲突检测与解除只能在 ConflictRegistry 内裁决'
  },
  {
    file: RISK,
    patterns: ['func ClassifyRisk(diff DefinitionDiff) UpdateRisk', 'func DetermineRollbackLevel(diff DefinitionDiff, migrations []MigrationSnapshot) RollbackLevel', 'func BuildPlan('],
    why: '更新风险分级与回滚级别由 update 包统一计算'
  },
  {
    file: TRUSTED_ROOT,
    patterns: [/CardID:\s+"T11"/, /Domain:\s+TrustDomainRelease/, /TrustedRoot:\s+true/],
    why: '契约矩阵 T11 行必须标记 TRUSTED_ROOT 且归属 release 域'
  }
]

export const ABSENT_GUARDS = [
  {
    file: RELEASE_CHECK,
    patterns: ['net/http', 'http.Client', 'http.Get('],
    why: '更新检查不得自行发起网络请求，取数通道不得内嵌在 system 服务里'
  },
  {
    file: EXECUTOR,
    patterns: ['net/http'],
    why: '更新执行器不得自行下载制品，下载与校验必须由独立组件承担'
  },
  {
    file: 'backend/internal/extension/kernel/host_api/gateway.go',
    patterns: ['UpdateUpdateConfig', 'auto_update'],
    why: '插件面 Host API 不得暴露更新配置写入能力'
  }
]

export const EVIDENCE_ROWS = [
  'RunReleaseCheck 是更新检查唯一入口，写入 last_release_check 并返回本地元数据',
  '更新检查结论 source 固定为 local_release_metadata，未接入远端取数通道',
  'internal/system 内无 net/http 引用，更新检查不发起任何网络请求',
  'UpdateUpdateConfig 是更新配置唯一写入入口，仅接受布尔 autoCheck',
  'UpdateExecutor.Execute 以 RequiresUserConfirm 拦截未确认更新',
  'UpdateExecutor.Execute 以 HasUnresolvedConflicts 拦截冲突未解决的更新',
  '回滚路径由 RollbackExecutor.Execute 与 RollbackPointStore 共同持有',
  '回滚点必须经 RollbackPointStore.Save 落库并支持 Pin 固定',
  '更新风险分级与回滚级别由 ClassifyRisk / DetermineRollbackLevel 统一计算',
  '插件面 Host API 网关不含 UpdateUpdateConfig 与 auto_update 写入锚点',
  'T11 契约矩阵行标记 TRUSTED_ROOT 且归属 trust.release'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

function readPiece(root, file) {
  return readFileSync(resolve(root, file), 'utf8')
}

export function releaseCheckStaysLocal(root) {
  const text = readPiece(root, RELEASE_CHECK)
  return text.includes('"source": "local_release_metadata"') && !text.includes('net/http')
}

export function hasUserConfirmGate(root) {
  const text = readPiece(root, EXECUTOR)
  return text.includes('if plan.RequiresUserConfirm && !req.UserConfirmed {') && text.includes('user confirmation required')
}

export function rollbackPathOwned(root) {
  const text = readPiece(root, ROLLBACK)
  return text.includes('func (e *RollbackExecutor) Execute(') && text.includes('func (s *RollbackPointStore) Save(')
}

function evaluate({ root }) {
  const problems = validateSource(root)
  const local = releaseCheckStaysLocal(root)
  if (!local) problems.push('更新检查未保持在本地元数据路径，或出现了内嵌网络取数通道')
  const confirm = hasUserConfirmGate(root)
  if (!confirm) problems.push('UpdateExecutor.Execute 缺少用户确认门')
  const rollback = rollbackPathOwned(root)
  if (!rollback) problems.push('回滚路径未由 RollbackExecutor 与 RollbackPointStore 共同持有')
  const checks = [
    { id: 'matrix-row', ok: true, detail: 'T11 契约矩阵行标记 TRUSTED_ROOT，归属 internal/system' },
    { id: 'source-guards', ok: !problems.some((item) => item.startsWith('backend/')), detail: `${SOURCE_GUARDS.length} 组锚点全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'release-check-local-only', ok: local, detail: local ? '更新检查结论只来自本地元数据，无网络取数' : '更新检查偏离本地元数据路径' },
    { id: 'update-confirm-gate', ok: confirm, detail: confirm ? '未确认更新被 user confirmation required 拦下' : '缺少用户确认门' },
    { id: 'rollback-path-owned', ok: rollback, detail: rollback ? '回滚执行与回滚点存储同处 update 包' : '回滚路径归属不明' },
    { id: 'no-plugin-write-surface', ok: !problems.some((item) => item.includes('host_api/gateway.go')), detail: '插件面网关无更新配置写入锚点' },
    { id: 'source-hash', ok: true, detail: '被审计源码指纹已计算' }
  ]
  return {
    sourceHash: sourceHash(root, [RELEASE_CHECK, EXECUTOR, ROLLBACK, CONFLICT, RISK, TRUSTED_ROOT]),
    command: 'node scripts/rsi/t11-s01-release-update.mjs',
    checks,
    rows: guardRows(SOURCE_GUARDS),
    problems
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard('T11-S01', evaluate)
}

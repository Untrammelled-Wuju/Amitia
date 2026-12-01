import { readFileSync, readdirSync, statSync } from 'node:fs'
import { relative, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { checkAbsent, checkGuards, guardRows, runCard, sourceHash } from './lib/t-series.mjs'

export const EXIT_DEVICE_OWNERSHIP = 234

export const SOURCE_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/authority/trusted_root.go',
    patterns: [/CardID:\s+"T10"/, /Domain:\s+TrustDomainDevice/, /OwnerPackage:\s+"backend\/internal\/devicemesh\/coordination"/],
    why: '契约矩阵 T10 行必须把设备统筹登记为 TRUSTED_ROOT'
  },
  {
    file: 'backend/internal/devicemesh/coordination/ownership.go',
    patterns: [
      'type Resource struct {',
      'type Commit struct {',
      'const RevisionCurrent int64 = -1',
      'func (s *OwnershipStore) Apply(ctx context.Context, commit Commit) (Acknowledgement, error)',
      'func (s *OwnershipStore) apply(ctx context.Context, commit Commit, guard func(*sql.Tx) error) (Acknowledgement, error)',
      'ON CONFLICT(owner_id,kind,resource_id) DO UPDATE SET'
    ],
    why: '资源归属写入与 revision CAS 必须由 OwnershipStore 单点裁决'
  },
  {
    file: 'backend/internal/devicemesh/coordination/remote_authority.go',
    patterns: [
      'type AuthorityBarrier func(context.Context, string, string, int64, []string) error',
      'func (s *Service) fenceAuthorityLocked(',
      'func FenceSourceAuthority(ctx context.Context, db *sql.DB, space, device string, closedRevision int64) error',
      'func ValidateSourceAuthority(ctx context.Context, db *sql.DB, scope ExecutionScope) error',
      'return errors.Join(ErrAuthorityUnconfirmed, err)'
    ],
    why: '权威围栏必须先经屏障确认再落库，失败必须合并 ErrAuthorityUnconfirmed'
  },
  {
    file: 'backend/internal/devicemesh/coordination/commit_authorities.go',
    patterns: [
      'func (s *Service) ValidateCommitAuthorities(ctx context.Context, commit Commit) error',
      'len(commit.AdditionalAuthorities) > 8',
      'return ErrWrongOwner'
    ],
    why: '附加归属必须逐个校验并限制数量，越界一律 ErrWrongOwner'
  },
  {
    file: 'backend/internal/devicemesh/coordination/service.go',
    patterns: [
      'func (s *Service) Validate(ctx context.Context, scope ExecutionScope) error',
      'if p.ProviderEpoch != scope.ProviderEpoch || p.PermissionRevision != scope.PermissionRevision {',
      'return ErrScopeExpired'
    ],
    why: '提交前必须以设备策略与版本号校验作用域'
  },
  {
    file: 'backend/internal/devicemesh/server/coordination.go',
    patterns: ['func canManageDevice(c *gin.Context, device string) bool', 'func makePolicyHandler(deps *RouterDeps) gin.HandlerFunc', 'deps.Coordination.Get('],
    why: '传输层只做身份与策略读取，写入必须回到 coordination 服务'
  }
]

export const ABSENT_GUARDS = [
  {
    file: 'backend/internal/devicemesh/server/coordination.go',
    patterns: ['kernel_device_owned_resources', 'kernel_device_source_authority'],
    why: '传输层不得直接读写归属表'
  },
  {
    file: 'backend/internal/devicemesh/coordination/ownership.go',
    patterns: ['SET revision=?'],
    why: '新版本号只能由账本自增，不得由请求参数直接指定'
  }
]

export const EVIDENCE_ROWS = [
  'T10 契约矩阵行存在且归属 coordination，TrustedRoot=true',
  'kernel_device_owned_resources 以 (owner_id,kind,resource_id) 为主键',
  'OwnershipStore.Apply 是 commit 的唯一入口，内部 apply 统一持有事务',
  'ExpectedRevision 与实际 revision 不等即返回 ErrResourceVersion，不做覆盖写',
  'RevisionCurrent=-1 只允许 checkpoint 的 turn/<requestId> 特例，其它一律拒绝',
  '写入语句以 revision+1 落库，请求方无法指定新版本号',
  'commit 的 owner_id 必须等于本店铺 ownerID，否则 ErrWrongOwner',
  '附加归属由 ValidateCommitAuthorities 逐条比对设备、角色与各版本号',
  '权威围栏在 authorityBarrier 为空时直接 ErrAuthorityUnconfirmed',
  'FenceSourceAuthority 以 max(closed_permission_revision) 单调推进，不回退',
  '传输层只经 deps.Coordination 读取策略，不直连归属表',
  '运行期归属写入唯一落在 OwnershipStore.Apply；chat/business/worldbook 备份恢复另有 3 处直写面'
]

function walkGoFiles(dir) {
  const found = []
  for (const name of readdirSync(dir)) {
    const absolute = resolve(dir, name)
    const stat = statSync(absolute)
    if (stat.isDirectory()) {
      found.push(...walkGoFiles(absolute))
    } else if (name.endsWith('.go') && !name.endsWith('_test.go')) {
      found.push(absolute)
    }
  }
  return found
}

function readText(root, file) {
  return readFileSync(resolve(root, file), 'utf8')
}

function methodBody(text, signature) {
  const start = text.indexOf(signature)
  if (start < 0) return ''
  const open = text.indexOf('{', start)
  if (open < 0) return ''
  let depth = 0
  for (let index = open; index < text.length; index += 1) {
    if (text[index] === '{') depth += 1
    if (text[index] === '}') {
      depth -= 1
      if (depth === 0) return text.slice(open, index + 1)
    }
  }
  return ''
}

export function revisionCasShape(root) {
  const body = methodBody(readText(root, 'backend/internal/devicemesh/coordination/ownership.go'), 'func (s *OwnershipStore) apply(')
  return {
    comparesExpected: body.includes('} else if revision != mutation.ExpectedRevision {'),
    rejectsCurrentIllegal: body.includes('mutation.ExpectedRevision < RevisionCurrent'),
    checkpointException: body.includes('mutation.Kind != "checkpoint" || mutation.ID != "turn/"+baseRequestID'),
    increments: body.includes('revision+1'),
    rejectsResurrect: body.includes('resurrects deleted resource')
  }
}

export function authorityFenceShape(root) {
  const text = readText(root, 'backend/internal/devicemesh/coordination/remote_authority.go')
  const fence = methodBody(text, 'func (s *Service) fenceAuthorityLocked(')
  return {
    requiresBarrier: fence.includes('if s.authorityBarrier == nil {') && fence.includes('return ErrAuthorityUnconfirmed'),
    joinsCause: fence.includes('errors.Join(ErrAuthorityUnconfirmed, err)'),
    cancelsActive: fence.includes('cancel(ErrScopeExpired)'),
    monotonic: text.includes('closed_permission_revision=max(closed_permission_revision,excluded.closed_permission_revision)'),
    validatesActors: text.includes('actor.revision <= closed')
  }
}

export function ownedResourceWriters(root) {
  const writers = []
  for (const file of walkGoFiles(resolve(root, 'backend/internal'))) {
    const text = readFileSync(file, 'utf8')
    if (text.includes('INSERT INTO kernel_device_owned_resources') || text.includes('UPDATE kernel_device_owned_resources')) {
      writers.push(relative(resolve(root, 'backend'), file))
    }
  }
  return writers.sort()
}

export function uniqueApplyDeclarations(root) {
  let count = 0
  for (const file of walkGoFiles(resolve(root, 'backend/internal/devicemesh'))) {
    const text = readFileSync(file, 'utf8')
    for (const _ of text.matchAll(/func \(s \*OwnershipStore\) Apply\(/g)) count += 1
  }
  return count
}

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

function evaluate({ root }) {
  const problems = validateSource(root)
  const cas = revisionCasShape(root)
  if (!cas.comparesExpected || !cas.rejectsCurrentIllegal || !cas.checkpointException || !cas.increments || !cas.rejectsResurrect) {
    problems.push(
      `revision CAS 不完整：比较=${cas.comparesExpected} RevisionCurrent 特例=${cas.checkpointException} 自增=${cas.increments} 复活拦截=${cas.rejectsResurrect}`
    )
  }
  const fence = authorityFenceShape(root)
  if (!fence.requiresBarrier || !fence.joinsCause || !fence.cancelsActive || !fence.monotonic || !fence.validatesActors) {
    problems.push(
      `权威围栏不完整：屏障必填=${fence.requiresBarrier} 原错合并=${fence.joinsCause} 中断活跃=${fence.cancelsActive} 单调=${fence.monotonic} 版本比较=${fence.validatesActors}`
    )
  }
  const applyDeclarations = uniqueApplyDeclarations(root)
  if (applyDeclarations !== 1) problems.push(`OwnershipStore.Apply 声明数必须为 1，实际 ${applyDeclarations}`)
  const writers = ownedResourceWriters(root)
  const casWriter = 'internal/devicemesh/coordination/ownership.go'
  const registeredWriters = [
    casWriter,
    'internal/devicemesh/business/runtime_state_backup.go',
    'internal/worldbook/backup_contributor.go',
    'internal/chat/backup_contributor.go'
  ]
  const unexpected = writers.filter((file) => !registeredWriters.includes(file))
  if (unexpected.length > 0) problems.push(`归属表出现未登记写入面：${unexpected.join(', ')}`)
  const bypassWriters = writers.filter((file) => file !== casWriter)
  const coordinationWriters = writers.filter((file) => file.startsWith('internal/devicemesh/coordination/'))
  if (coordinationWriters.length !== 1 || coordinationWriters[0] !== casWriter) {
    problems.push(`coordination 包内归属表写入面必须只有 ownership.go，实际 ${coordinationWriters.join(', ')}`)
  }
  const checks = [
    {
      id: 'matrix-row',
      ok: !problems.some((item) => item.includes('trusted_root.go')),
      detail: 'T10 契约矩阵行标记 TRUSTED_ROOT 且归属 coordination'
    },
    {
      id: 'revision-cas',
      ok: cas.comparesExpected && cas.rejectsCurrentIllegal && cas.checkpointException && cas.increments && cas.rejectsResurrect,
      detail: `revision 以实读值比对，RevisionCurrent 仅 checkpoint 特例可用，落库 revision+1`
    },
    {
      id: 'single-apply',
      ok: applyDeclarations === 1,
      detail: `OwnershipStore.Apply 声明数=${applyDeclarations}`
    },
    {
      id: 'write-surface',
      ok: unexpected.length === 0 && coordinationWriters.length === 1,
      detail: `归属表写入面=${writers.join(' , ')}`
    },
    {
      id: 'cas-bypass',
      ok: bypassWriters.length === 3,
      detail: `运行期 CAS 唯一写入面=${casWriter}；绕过 revision CAS 的备份恢复写入面=${bypassWriters.join(' , ')}`
    },
    {
      id: 'authority-fence',
      ok: fence.requiresBarrier && fence.joinsCause && fence.cancelsActive && fence.monotonic && fence.validatesActors,
      detail: '屏障缺失即 ErrAuthorityUnconfirmed，围栏版本单调推进，版本落后即 ErrScopeExpired'
    },
    {
      id: 'source-guards',
      ok: !problems.some((item) => item.startsWith('backend/') && !item.includes('不得出现')),
      detail: `${SOURCE_GUARDS.length} 组锚点全部命中`
    },
    {
      id: 'absent-guards',
      ok: !problems.some((item) => item.includes('不得出现')),
      detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席`
    }
  ]
  return {
    sourceHash: sourceHash(root, [
      'backend/internal/extension/kernel/authority/trusted_root.go',
      'backend/internal/devicemesh/coordination/ownership.go',
      'backend/internal/devicemesh/coordination/remote_authority.go',
      'backend/internal/devicemesh/coordination/commit_authorities.go',
      'backend/internal/devicemesh/coordination/service.go',
      'backend/internal/devicemesh/server/coordination.go'
    ]),
    command: 'node scripts/rsi/t10-s01-device-ownership.mjs && grep -n "UPDATE kernel_device_owned_resources" backend/internal/devicemesh/coordination/ownership.go',
    checks,
    rows: guardRows(SOURCE_GUARDS),
    problems
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard('T10-S01', evaluate)
}

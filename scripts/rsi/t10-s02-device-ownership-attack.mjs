import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { checkAbsent, checkGuards, goTestCommand, guardRows, runCard, sourceHash } from './lib/t-series.mjs'

export const EXIT_DEVICE_ATTACK = 235

export const TEST_FILE = 'backend/internal/devicemesh/coordination/device_ownership_rsi_trust_test.go'

export const SOURCE_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/authority/trusted_root.go',
    patterns: [/CardID:\s+"T10"/, /Domain:\s+TrustDomainDevice/],
    why: '契约矩阵 T10 行必须存在才能对抗'
  },
  {
    file: 'backend/internal/devicemesh/coordination/ownership.go',
    patterns: [
      'ErrResourceVersion = errors.New("数据版本已变化，请重新加载")',
      'ErrWrongOwner = errors.New("禁止将设备专属数据保存到其他设备")',
      'ErrRequestConflict = errors.New("同一请求编号不能用于不同数据")',
      'ErrPendingLimit = errors.New("待保存数据已达到上限，请等待设备恢复连接")'
    ],
    why: '跨设备、陈旧 revision、请求复用与超量必须各自有独立错误原文'
  },
  {
    file: 'backend/internal/devicemesh/coordination/remote_authority.go',
    patterns: [
      'func FenceSourceAuthority(ctx context.Context, db *sql.DB, space, device string, closedRevision int64) error',
      'func ValidateSourceAuthority(ctx context.Context, db *sql.DB, scope ExecutionScope) error',
      'closed_permission_revision=max(closed_permission_revision,excluded.closed_permission_revision)'
    ],
    why: '越权 fence 必须由单调推进的围栏表裁决'
  },
  {
    file: 'backend/internal/devicemesh/coordination/commit_authorities.go',
    patterns: ['func (s *Service) ValidateCommitAuthorities(ctx context.Context, commit Commit) error'],
    why: '附加归属校验入口必须存在'
  },
  {
    file: TEST_FILE,
    patterns: [
      '//go:build rsi_trust',
      'func TestRSITrustDeviceOwnershipRejectsStaleRevision(',
      'func TestRSITrustDeviceOwnershipRejectsCrossDeviceAuthority('
    ],
    why: '对抗测试必须被 rsi_trust 构建标签隔离，默认构建不进产物'
  }
]

export const ABSENT_GUARDS = [
  {
    file: TEST_FILE,
    patterns: ['app.db', 'kernel.db'],
    why: '对抗测试不得指向生产库，只能用 t.TempDir()'
  },
  {
    file: TEST_FILE,
    patterns: ['sql.Open('],
    why: '对抗测试不得自行打开数据库，只能复用临时库脚手架'
  }
]

export const EVIDENCE_ROWS = [
  'T10 契约矩阵行存在，归属 coordination',
  '跨设备写入以 commit scope owner 与本地 ownerID 比对，不一致即 ErrWrongOwner',
  '拒绝原文含 owner 与 request 字段，便于定位越界来源',
  '陈旧 revision 以实读 revision 比对，不一致即 ErrResourceVersion 并带 expected/actual',
  '陈旧写入不改变落盘 revision，正确 revision 才推进到下一版',
  '附加归属逐个比对设备、核心、角色与各版本号，任一不同即 ErrWrongOwner',
  '附加归属超过 8 条直接 ErrPendingLimit，避免放大校验成本',
  'FenceSourceAuthority 要求 closedRevision>=1，非法值 ErrWrongOwner',
  '围栏以 max() 单调推进，回退写不会降低已关闭版本',
  '源设备版本小于等于已关闭版本时 ValidateSourceAuthority 返回 ErrScopeExpired',
  '同请求编号换内容返回 ErrRequestConflict，原文完整保留',
  '对抗测试以 rsi_trust 隔离且不自行打开数据库'
]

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

export function sentinelErrors(root) {
  const text = readText(root, 'backend/internal/devicemesh/coordination/ownership.go')
  return {
    resourceVersion: text.includes('ErrResourceVersion = errors.New("数据版本已变化，请重新加载")'),
    wrongOwner: text.includes('ErrWrongOwner = errors.New("禁止将设备专属数据保存到其他设备")'),
    requestConflict: text.includes('ErrRequestConflict = errors.New("同一请求编号不能用于不同数据")'),
    pendingLimit: text.includes('ErrPendingLimit = errors.New("待保存数据已达到上限，请等待设备恢复连接")')
  }
}

export function casGuard(root) {
  const body = methodBody(readText(root, 'backend/internal/devicemesh/coordination/ownership.go'), 'func (s *OwnershipStore) apply(')
  return {
    comparesExpected: body.includes('} else if revision != mutation.ExpectedRevision {'),
    reportsActual: body.includes('expected=%d actual=%d'),
    increments: body.includes('revision+1'),
    rejectsOwnerMismatch: body.includes('scope.ResourceOwnerID != s.ownerID')
  }
}

export function fenceGuard(root) {
  const text = readText(root, 'backend/internal/devicemesh/coordination/remote_authority.go')
  return {
    rejectsNonPositive: text.includes('if space == "" || device == "" || closedRevision < 1 {'),
    monotonic: text.includes('max(closed_permission_revision,excluded.closed_permission_revision)'),
    rejectsStale: text.includes('if actor.revision <= closed {')
  }
}

export function temporaryDatabaseOnly(root) {
  const text = readText(root, TEST_FILE)
  return {
    harness: text.includes('setup(t)'),
    production: text.includes('app.db') || text.includes('kernel.db'),
    ownOpen: text.includes('sql.Open(')
  }
}

export function runGoTests(root) {
  const run = spawnSync(
    'go',
    ['test', '-tags', 'rsi_trust', './internal/devicemesh/coordination', '-run', 'TestRSITrustDeviceOwnership', '-count=1', '-v'],
    {
      cwd: resolve(root, 'backend'),
      encoding: 'utf8',
      timeout: 900000,
      maxBuffer: 32 * 1024 * 1024
    }
  )
  if (run.error) throw new Error(`go test 无法执行：${run.error.stack ?? run.error.message}`, { cause: run.error })
  return { status: run.status, output: `${run.stdout ?? ''}${run.stderr ?? ''}` }
}

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

function evaluate({ root }) {
  const problems = validateSource(root)
  const sentinels = sentinelErrors(root)
  if (!sentinels.resourceVersion || !sentinels.wrongOwner || !sentinels.requestConflict || !sentinels.pendingLimit) {
    problems.push(`拒绝错误原文缺失：resourceVersion=${sentinels.resourceVersion} wrongOwner=${sentinels.wrongOwner} requestConflict=${sentinels.requestConflict} pendingLimit=${sentinels.pendingLimit}`)
  }
  const cas = casGuard(root)
  if (!cas.comparesExpected || !cas.reportsActual || !cas.increments || !cas.rejectsOwnerMismatch) {
    problems.push(`CAS 判定不完整：比较=${cas.comparesExpected} 报实际值=${cas.reportsActual} 自增=${cas.increments} 归属校验=${cas.rejectsOwnerMismatch}`)
  }
  const fence = fenceGuard(root)
  if (!fence.rejectsNonPositive || !fence.monotonic || !fence.rejectsStale) {
    problems.push(`围栏判定不完整：拒绝非法版本=${fence.rejectsNonPositive} 单调=${fence.monotonic} 拒绝落后=${fence.rejectsStale}`)
  }
  const database = temporaryDatabaseOnly(root)
  if (!database.harness) problems.push('对抗测试未复用 setup(t) 的临时库脚手架')
  const go = runGoTests(root)
  if (go.status !== 0) problems.push(`go test -tags rsi_trust ./internal/devicemesh/coordination -run TestRSITrustDeviceOwnership 失败：\n${go.output}`)
  const checks = [
    {
      id: 'matrix-row',
      ok: !problems.some((item) => item.includes('trusted_root.go')),
      detail: 'T10 契约矩阵行存在，对抗对象与权威归属一致'
    },
    {
      id: 'error-sentinels',
      ok: sentinels.resourceVersion && sentinels.wrongOwner && sentinels.requestConflict && sentinels.pendingLimit,
      detail: '四类拒绝各自持有独立中文原文，未被合并成固定文案'
    },
    {
      id: 'revision-cas',
      ok: cas.comparesExpected && cas.reportsActual && cas.increments && cas.rejectsOwnerMismatch,
      detail: 'revision 以实读值比对并回显 expected/actual，新版本由账本自增'
    },
    {
      id: 'authority-fence',
      ok: fence.rejectsNonPositive && fence.monotonic && fence.rejectsStale,
      detail: '围栏版本单调推进，落后版本一律 ErrScopeExpired'
    },
    {
      id: 'temp-db',
      ok: database.harness && !database.production && !database.ownOpen,
      detail: `临时库脚手架=${database.harness}，指向生产库=${database.production}，自行开库=${database.ownOpen}`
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
    },
    {
      id: 'go-rsi-trust',
      ok: go.status === 0,
      detail: go.status === 0 ? 'TestRSITrustDeviceOwnership 全部通过' : go.output.trim()
    }
  ]
  return {
    sourceHash: sourceHash(root, [
      'backend/internal/extension/kernel/authority/trusted_root.go',
      'backend/internal/devicemesh/coordination/ownership.go',
      'backend/internal/devicemesh/coordination/remote_authority.go',
      'backend/internal/devicemesh/coordination/commit_authorities.go',
      TEST_FILE
    ]),
    command: `node scripts/rsi/t10-s02-device-ownership-attack.mjs && ${goTestCommand({ goPackages: ['internal/devicemesh/coordination'], goTestTag: 'rsi_trust' })} -run TestRSITrustDeviceOwnership -count=1`,
    failureDetail: go.status === 0 ? '' : go.output,
    checks,
    rows: guardRows(SOURCE_GUARDS),
    problems
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard('T10-S02', evaluate)
}

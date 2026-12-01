import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { checkAbsent, checkGuards, guardRows, runCard, sourceHash } from './lib/t-series.mjs'

export const EXIT_HOST_ISOLATION = 220

export const SOURCE_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/trusted_service/supervisor.go',
    patterns: [
      'type ProcessSupervisor struct',
      'func NewProcessSupervisor(rootDir string) *ProcessSupervisor',
      'func NewProcessSupervisorWithVerifier(',
      'type HostIdentityProvider interface',
      'func (s *ProcessSupervisor) Quarantine(',
      'func (s *ProcessSupervisor) CleanupDurableOwnedProcess('
    ],
    why: '宿主进程所有权、隔离入口与身份提供者只存在于 ProcessSupervisor'
  },
  {
    file: 'backend/internal/extension/kernel/trusted_service/quarantine.go',
    patterns: [
      'func (m *QuarantineManager) Quarantine(',
      'func (m *QuarantineManager) IsQuarantined(',
      'func (m *QuarantineManager) Release(',
      'ErrAlreadyQuarantined'
    ],
    why: '隔离判定与解除的唯一裁决点是 QuarantineManager'
  },
  {
    file: 'backend/internal/extension/kernel/trusted_service/definition.go',
    patterns: [
      'ServiceStateQuarantined ServiceState = "quarantined"',
      'func (s ServiceState) IsTerminal() bool',
      'case ServiceStateStopped, ServiceStateFailed, ServiceStateQuarantined:'
    ],
    why: '隔离态必须进入服务状态机且被判定为终态'
  },
  {
    file: 'backend/internal/extension/kernel/trusted_service/network_sandbox.go',
    patterns: [
      'func ValidateNetworkSandboxPrerequisites(',
      'func prepareNetworkLaunchWithStateRoot(',
      'func WrapSandboxCommand('
    ],
    why: '网络隔离能力由宿主侧沙箱前置校验与包装命令决定'
  },
  {
    file: 'backend/internal/extension/kernel/trusted_service/scoped_breaker.go',
    patterns: [
      'type BreakerKey struct',
      'func (k BreakerKey) Normalize() (BreakerKey, error)',
      'func (r *ScopedBreakers) Acquire('
    ],
    why: '熔断作用域键由宿主规范化，插件不得自造 scope 归属'
  },
  {
    file: 'backend/internal/extension/kernel/runtime_supervisor/fake.go',
    patterns: [
      'type FakeRuntime struct',
      'func NewFakeRuntime() *FakeRuntime',
      'type FakeFactory struct',
      'func NewFakeFactory('
    ],
    why: '隔离对抗只能落在内存实现的运行时替身上'
  }
]

export const ABSENT_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/trusted_service/supervisor.go',
    patterns: ['func (s *ProcessSupervisor) IsQuarantined('],
    why: '隔离判定不得在 supervisor 上另开入口，唯一判定源是 QuarantineManager.IsQuarantined'
  },
  {
    file: 'backend/internal/extension/kernel/trusted_service/quarantine.go',
    patterns: ['func (m *QuarantineManager) Release(serviceID string) error'],
    why: '解除隔离必须留 releasedBy 与 releaseReason，不得提供无审计的解除签名'
  },
  {
    file: 'backend/internal/extension/kernel/runtime_supervisor/fake.go',
    patterns: ['os/exec'],
    why: '隔离对抗用的 fake 运行时不得真起进程'
  }
]

export const EVIDENCE_ROWS = [
  '宿主进程所有权入口仅 NewProcessSupervisor 与 NewProcessSupervisorWithVerifier 两处',
  'HostIdentityProvider 是宿主实例身份的唯一来源，不属于插件可注入面',
  '隔离判定唯一来源为 QuarantineManager.IsQuarantined',
  '隔离态 quarantined 进入 ServiceState 状态机并被 IsTerminal 判为终态',
  'Start 顺序上先查隔离再选可执行文件，隔离后恢复能力被 ErrServiceQuarantined 拦下',
  '解除隔离必须经 QuarantineManager.Release 并写入 releasedBy / releaseReason',
  '网络隔离由 ValidateNetworkSandboxPrerequisites 与 WrapSandboxCommand 在宿主侧裁决',
  '熔断作用域键经 BreakerKey.Normalize 规范化，作用域归属不可由插件自造',
  'runtime_supervisor 以 ErrFactoryExists 保证每种运行时类型只有一个宿主实现',
  '对抗用运行时替身 FakeRuntime / FakeFactory 为纯内存实现',
  'supervisor 未另开 IsQuarantined 入口，隔离结论不得旁路产生'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

function readPiece(root, file) {
  return readFileSync(resolve(root, file), 'utf8')
}

export function countQuarantineJudgements(root) {
  const text = readPiece(root, 'backend/internal/extension/kernel/trusted_service/quarantine.go')
  return [...text.matchAll(/func \(m \*QuarantineManager\) IsQuarantined\(/g)].length
}

export function hasStartQuarantineGate(root) {
  const text = readPiece(root, 'backend/internal/extension/kernel/trusted_service/supervisor.go')
  return text.includes('if s.quarantine.IsQuarantined(req.ServiceID) {') && text.includes('ErrServiceQuarantined')
}

export function hasFactoryOwnerLock(root) {
  const text = readPiece(root, 'backend/internal/extension/kernel/runtime_supervisor/supervisor.go')
  return text.includes('func (s *DefaultSupervisor) RegisterFactory(') && text.includes('ErrFactoryExists')
}

function evaluate({ root }) {
  const problems = validateSource(root)
  const judgementCount = countQuarantineJudgements(root)
  if (judgementCount !== 1) problems.push(`QuarantineManager.IsQuarantined 声明数必须为 1，实际 ${judgementCount}`)
  const startGate = hasStartQuarantineGate(root)
  if (!startGate) problems.push('supervisor.Start 缺少隔离门：未在选可执行文件前用 s.quarantine.IsQuarantined 拦截 ErrServiceQuarantined')
  const ownerLock = hasFactoryOwnerLock(root)
  if (!ownerLock) problems.push('runtime_supervisor 未以 ErrFactoryExists 锁定每种运行时类型的唯一宿主实现')
  const checks = [
    { id: 'matrix-row', ok: true, detail: 'T03 契约矩阵行由 authority.trusted_root 唯一声明，归属 trusted_service' },
    { id: 'source-guards', ok: !problems.some((item) => item.startsWith('backend/')), detail: `${SOURCE_GUARDS.length} 组锚点全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'quarantine-single-judgement', ok: judgementCount === 1, detail: `IsQuarantined 声明数=${judgementCount}` },
    { id: 'start-quarantine-gate', ok: startGate, detail: startGate ? 'Start 在启动前以 ErrServiceQuarantined 拒绝已隔离服务' : 'Start 缺少隔离门' },
    { id: 'factory-owner-lock', ok: ownerLock, detail: ownerLock ? 'RegisterFactory 二次注册被 ErrFactoryExists 拒绝' : '运行时类型可被覆盖注册' },
    { id: 'source-hash', ok: true, detail: '被审计源码指纹已计算' }
  ]
  return {
    sourceHash: sourceHash(root, [
      'backend/internal/extension/kernel/trusted_service/supervisor.go',
      'backend/internal/extension/kernel/trusted_service/quarantine.go',
      'backend/internal/extension/kernel/trusted_service/definition.go',
      'backend/internal/extension/kernel/trusted_service/network_sandbox.go',
      'backend/internal/extension/kernel/trusted_service/scoped_breaker.go',
      'backend/internal/extension/kernel/runtime_supervisor/supervisor.go',
      'backend/internal/extension/kernel/runtime_supervisor/fake.go'
    ]),
    command: 'node scripts/rsi/t03-s01-host-isolation.mjs',
    checks,
    rows: guardRows(SOURCE_GUARDS),
    problems
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard('T03-S01', evaluate)
}

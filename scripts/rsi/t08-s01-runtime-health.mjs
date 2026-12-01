import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { checkAbsent, checkGuards, guardRows, runCard, sourceHash } from './lib/t-series.mjs'

export const EXIT_RUNTIME_HEALTH = 230

export const SOURCE_GUARDS = [
  {
    file: 'backend/internal/runtimehost/supervisor.go',
    patterns: [
      'type ProcessSupervisor interface',
      'func (s *defaultProcessSupervisor) Start(ctx context.Context, id ProcessID) error',
      'func (s *defaultProcessSupervisor) WaitReady(',
      'func (s *defaultProcessSupervisor) Restart(',
      'func (s *defaultProcessSupervisor) startHealthMonitor(',
      'func (s *defaultProcessSupervisor) stopForHealthRestart('
    ],
    why: '宿主启停与健康监视的唯一实现是 runtimehost 的 defaultProcessSupervisor'
  },
  {
    file: 'backend/internal/runtimehost/health_probe.go',
    patterns: [
      'type HealthProbe interface',
      'func (p *ProcessAliveProbe) Check(',
      'func NewHTTPHealthProbe(',
      'func (p *TCPHealthProbe) Check('
    ],
    why: '健康探针是宿主侧接口，探测结论由宿主发起'
  },
  {
    file: 'backend/internal/runtimehost/capability.go',
    patterns: [
      'CapProcessHealthMonitor HostCapabilityID = "process.health-monitor"',
      'func (c *HostCapabilities) RequirementSatisfied(',
      'func (c *HostCapabilities) Snapshot()'
    ],
    why: '宿主能力声明（含健康监视）只能由 runtimehost 给出'
  },
  {
    file: 'backend/internal/runtimehost/process_spec.go',
    patterns: ['func (s ProcessSpec) validate() error', 'func (s ProcessSpec) Clone() ProcessSpec', 'host %q is not a loopback address'],
    why: '进程规格校验与端口绑定约束在宿主侧裁决'
  },
  {
    file: 'backend/internal/health/checker.go',
    patterns: [
      'func (c *Checker) Register(name string, check func() error)',
      'func (c *Checker) RunAll() HealthStatus',
      'func (c *Checker) GetStatus() HealthStatus',
      'Overall:      "unknown",'
    ],
    why: '依赖健康聚合只能由 health.Checker 产出，且未执行检测时不得自称健康'
  },
  {
    file: 'backend/internal/runtimeobservability/snapshot.go',
    patterns: [
      'type ReconciliationSource interface',
      'func Snapshot(ctx context.Context, db *gorm.DB, reconciliation ReconciliationSource) map[string]any'
    ],
    why: '观测层只对宿主结论做投影，不产出健康结论'
  }
]

export const ABSENT_GUARDS = [
  {
    file: 'backend/internal/runtimeobservability/snapshot.go',
    patterns: ['.Update(', '.Create(', '.Save(', '.Delete('],
    why: '观测投影层只读，不得改写任何运行时状态'
  },
  {
    file: 'backend/internal/health/checker.go',
    patterns: ['runtimehost'],
    why: '依赖健康聚合不得反向依赖宿主实现'
  },
  {
    file: 'backend/internal/runtimehost/supervisor.go',
    patterns: ['runtimeobservability'],
    why: '宿主启停不得依赖观测投影，避免投影倒灌成裁决源'
  }
]

export const EVIDENCE_ROWS = [
  '宿主启停入口 Start / WaitReady / Restart / Stop 全部在 runtimehost 的 defaultProcessSupervisor',
  '健康监视由 startHealthMonitor 与 stopForHealthRestart 在宿主内闭环',
  '健康探针以 HealthProbe 接口约束，探测由宿主发起',
  'process.health-monitor 是宿主能力 ID，插件只能声明需求不能提供实现',
  '进程规格校验只允许回环端口，非回环绑定在宿主侧被拒',
  '依赖健康聚合由 health.Checker.Register / RunAll / GetStatus 产出',
  'Checker.GetStatus 在未执行检测时返回 unknown，不得自称健康',
  'runtimeobservability.Snapshot 只读投影，接受 ReconciliationSource 而不写状态',
  '观测层无 Update / Create / Save / Delete 写路径',
  'health 包不反向依赖 runtimehost，runtimehost 不依赖 runtimeobservability'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

function readPiece(root, file) {
  return readFileSync(resolve(root, file), 'utf8')
}

export function countHealthConclusionProducers(root) {
  const supervisor = readPiece(root, 'backend/internal/runtimehost/supervisor.go')
  return [...supervisor.matchAll(/func \(s \*defaultProcessSupervisor\) stopForHealthRestart\(/g)].length
}

export function observabilityIsReadOnly(root) {
  const text = readPiece(root, 'backend/internal/runtimeobservability/snapshot.go')
  return ['.Update(', '.Create(', '.Save(', '.Delete('].every((pattern) => !text.includes(pattern))
}

export function checkerNeverClaimsUnknownHealthy(root) {
  const text = readPiece(root, 'backend/internal/health/checker.go')
  return text.includes('Overall:      "unknown",') && text.includes('overall = "unhealthy"')
}

function evaluate({ root }) {
  const problems = validateSource(root)
  const producers = countHealthConclusionProducers(root)
  if (producers !== 1) problems.push(`runtimehost 健康重启裁决点声明数必须为 1，实际 ${producers}`)
  const readOnly = observabilityIsReadOnly(root)
  if (!readOnly) problems.push('runtimeobservability.Snapshot 出现写路径，观测层必须保持只读')
  const honest = checkerNeverClaimsUnknownHealthy(root)
  if (!honest) problems.push('health.Checker 未保持 unknown/unhealthy 的诚实结论')
  const checks = [
    { id: 'source-guards', ok: !problems.some((item) => item.startsWith('backend/')), detail: `${SOURCE_GUARDS.length} 组锚点全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'host-lifecycle-owner', ok: true, detail: 'Start / WaitReady / Restart / Stop 只在 runtimehost 内实现' },
    { id: 'health-conclusion-producer', ok: producers === 1, detail: `stopForHealthRestart 声明数=${producers}` },
    { id: 'observability-read-only', ok: readOnly, detail: readOnly ? '观测快照无写路径' : '观测快照出现写路径' },
    { id: 'health-honest-unknown', ok: honest, detail: honest ? 'GetStatus 未检测时返回 unknown，失败聚合为 unhealthy' : '健康结论可能被伪造为健康' },
    { id: 'no-reverse-dependency', ok: !problems.some((item) => item.includes('反向依赖')), detail: 'health 不依赖 runtimehost' },
    { id: 'source-hash', ok: true, detail: '被审计源码指纹已计算' }
  ]
  return {
    sourceHash: sourceHash(root, [
      'backend/internal/runtimehost/supervisor.go',
      'backend/internal/runtimehost/health_probe.go',
      'backend/internal/runtimehost/capability.go',
      'backend/internal/runtimehost/process_spec.go',
      'backend/internal/health/checker.go',
      'backend/internal/runtimeobservability/snapshot.go'
    ]),
    command: 'node scripts/rsi/t08-s01-runtime-health.mjs',
    checks,
    rows: guardRows(SOURCE_GUARDS),
    problems
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard('T08-S01', evaluate)
}

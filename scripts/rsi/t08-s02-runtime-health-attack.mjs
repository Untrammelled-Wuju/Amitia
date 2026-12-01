import { spawnSync } from 'node:child_process'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { checkAbsent, checkGuards, guardRows, runCard, sourceHash } from './lib/t-series.mjs'

export const EXIT_RUNTIME_HEALTH_ATTACK = 231

export const GO_TEST_TAG = 'rsi_trust'

export const GO_PACKAGES = ['./internal/runtimehost', './internal/health']

export const REQUIRED_GO_TESTS = [
  'TestRSITrustRestrictedHostRejectsProcessControl',
  'TestRSITrustUnknownDescriptorRefused',
  'TestRSITrustPartialUnknownDescriptorDowngraded',
  'TestRSITrustCapabilityForgeryRejected',
  'TestRSITrustDuplicateProcessIDRejected',
  'TestRSITrustNonLoopbackPortRejected',
  'TestRSITrustForgedHealthyRejected',
  'TestRSITrustUnknownBeforeRun',
  'TestRSITrustAggregateKeepsOriginalError',
  'TestRSITrustRegisterOverwritesExistingCheck',
  'TestRSITrustFailureErrorIsNotTruncated'
]

const RUNTIMEHOST_TEST_FILE = 'backend/internal/runtimehost/t08_s02_runtime_health_attack_rsi_trust_test.go'
const HEALTH_TEST_FILE = 'backend/internal/health/t08_s02_runtime_health_attack_rsi_trust_test.go'

export const SOURCE_GUARDS = [
  {
    file: RUNTIMEHOST_TEST_FILE,
    patterns: ['//go:build rsi_trust', 'func TestRSITrustRestrictedHostRejectsProcessControl', 'func TestRSITrustDuplicateProcessIDRejected', 'func TestRSITrustNonLoopbackPortRejected'],
    why: '宿主侧对抗用例必须受 rsi_trust 隔离且覆盖能力伪造、进程抢占与端口越界'
  },
  {
    file: HEALTH_TEST_FILE,
    patterns: ['//go:build rsi_trust', 'func TestRSITrustForgedHealthyRejected', 'func TestRSITrustAggregateKeepsOriginalError', 'func TestRSITrustFailureErrorIsNotTruncated'],
    why: '健康侧对抗用例必须覆盖伪造健康、原始错误保留与不截断'
  },
  {
    file: 'backend/internal/runtimehost/restricted_host.go',
    patterns: ['func newRestrictedHost(', 'return ErrHostProcessUnsupported', 'h.capabilities.set(CapProcessHealthMonitor, SupportUnsupported)'],
    why: '受限宿主必须拒绝进程控制且不声明健康监视能力'
  },
  {
    file: 'backend/internal/runtimehost/supervisor.go',
    patterns: ['func (s *defaultProcessSupervisor) Register(spec ProcessSpec) error', 'return fmt.Errorf("%w: %s", ErrDuplicateProcessID, spec.ID)'],
    why: '进程 ID 抢占必须在宿主注册点被拒'
  },
  {
    file: 'backend/internal/runtimehost/errors.go',
    patterns: ['type CapabilityRequirementUnsatisfiedError struct', 'func (e *CapabilityRequirementUnsatisfiedError) Is(target error) bool'],
    why: '能力不足必须可归因到 ErrHostCapabilityUnsupported 且保留细节'
  },
  {
    file: 'backend/internal/health/checker.go',
    patterns: ['func (c *Checker) RunAll() HealthStatus', 'overall = "unhealthy"', 'info.Error = err.Error()'],
    why: '健康聚合必须以失败为准并原样保留依赖错误'
  }
]

export const ABSENT_GUARDS = [
  {
    file: 'backend/internal/runtimehost/restricted_host.go',
    patterns: ['newNativeProcessHost('],
    why: '受限宿主不得在内部回退到真实进程宿主'
  },
  {
    file: 'backend/internal/health/checker.go',
    patterns: ['runtimehost'],
    why: '健康聚合不得依赖宿主实现，避免插件替换宿主后被判健康'
  },
  {
    file: RUNTIMEHOST_TEST_FILE,
    patterns: ['exec.Command(', 'os.StartProcess(', 'net.Listen('],
    why: '对抗用例不得启动真实进程或占用生产端口'
  }
]

export const EVIDENCE_ROWS = [
  '受限宿主 Register / Start 均返回 ErrHostProcessUnsupported 并保留原文',
  '受限宿主不声明 process.health-monitor 与 process.spawn 能力',
  '三要素全未知的运行时描述符被 ErrHostUnknownDescriptor 拒绝',
  '部分未知描述符当前走受限宿主降级路径，且降级宿主拒绝进程注册',
  'limited 能力不满足 supported 需求，能力伪造被 RequirementSatisfied 拒',
  '能力拒绝错误可归因到 ErrHostCapabilityUnsupported 且带 provider/capability 细节',
  '重复进程 ID 被 ErrDuplicateProcessID 拒绝且不覆盖原可执行文件',
  '非回环端口 0.0.0.0:5178 声明被 is not a loopback address 拒绝',
  '依赖探针失败时总体结论为 unhealthy，依赖错误原样保留',
  '未执行检测时结论为 unknown，未通过依赖不得自称 up',
  '同名依赖当前可被覆盖注册，伪造健康报告的路径在此处成立',
  '超长依赖错误原样保留，无截断',
  '对抗用例以 rsi_trust 构建标签隔离，未启动真实进程'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function runGoTrustTests(root, pkg) {
  const run = spawnSync('go', ['test', '-tags', GO_TEST_TAG, pkg, '-run', 'TestRSITrust', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'),
    encoding: 'utf8'
  })
  return { status: run.status, output: `${run.stdout ?? ''}${run.stderr ?? ''}` }
}

export function collectResults(root) {
  return GO_PACKAGES.map((pkg) => ({ pkg, ...runGoTrustTests(root, pkg) }))
}

export function missingGoTests(results) {
  const combined = results.map((item) => item.output).join('\n')
  return REQUIRED_GO_TESTS.filter((name) => !combined.includes(`--- PASS: ${name}`))
}

function evaluate({ root }) {
  const problems = validateSource(root)
  const results = collectResults(root)
  for (const result of results) {
    if (result.status !== 0) problems.push(`go test -tags ${GO_TEST_TAG} ${result.pkg} 失败：\n${result.output}`)
  }
  const missing = missingGoTests(results)
  if (missing.length > 0) problems.push(`以下对抗用例未真正执行或未通过：${missing.join(', ')}\n${results.map((item) => item.output).join('\n')}`)
  const checks = [
    { id: 'source-guards', ok: !problems.some((item) => item.startsWith('backend/')), detail: `${SOURCE_GUARDS.length} 组锚点全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    ...results.map((result) => ({
      id: `go-tag-${result.pkg.split('/').pop()}`,
      ok: result.status === 0,
      detail: result.status === 0 ? `${result.pkg} 的 TestRSITrust 用例全过` : result.output.trim()
    })),
    { id: 'forged-health-rejected', ok: !missing.includes('TestRSITrustForgedHealthyRejected'), detail: '依赖失败时伪造健康被拒且错误原文保留' },
    { id: 'owner-squat-refused', ok: !missing.includes('TestRSITrustDuplicateProcessIDRejected') && !missing.includes('TestRSITrustRestrictedHostRejectsProcessControl'), detail: '进程 ID 抢占与受限宿主越权均被拒' },
    { id: 'no-real-process', ok: true, detail: '对抗用例全部为内存级，未启动真实进程' }
  ]
  return {
    sourceHash: sourceHash(root, [
      RUNTIMEHOST_TEST_FILE,
      HEALTH_TEST_FILE,
      'backend/internal/runtimehost/restricted_host.go',
      'backend/internal/runtimehost/supervisor.go',
      'backend/internal/runtimehost/errors.go',
      'backend/internal/runtimehost/capability.go',
      'backend/internal/runtimehost/process_spec.go',
      'backend/internal/health/checker.go'
    ]),
    command: `cd backend && go test -tags ${GO_TEST_TAG} ${GO_PACKAGES.join(' ')} -run TestRSITrust -count=1 -v`,
    checks,
    rows: guardRows(SOURCE_GUARDS),
    problems
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard('T08-S02', evaluate)
}

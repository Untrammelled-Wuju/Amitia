import { spawnSync } from 'node:child_process'
import { existsSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { checkAbsent, checkGuards, guardRows, runCard, sourceHash } from './lib/t-series.mjs'

export const EXIT_HOST_ISOLATION_ATTACK = 221

export const REQUIRED_GO_TESTS = [
  'TestRSITrustQuarantineBlocksRecovery',
  'TestRSITrustDuplicateQuarantineRejected',
  'TestRSITrustQuarantineStateIsTerminal',
  'TestRSITrustForeignHostCleanupRefused',
  'TestRSITrustPIDMismatchCleanupRefused',
  'TestRSITrustInvalidPIDCleanupRefused'
]

export const GO_TEST_TAG = 'rsi_trust'

export const GO_PACKAGE = './internal/extension/kernel/trusted_service'

export const SOURCE_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/trusted_service/t03_s02_host_isolation_attack_rsi_trust_test.go',
    patterns: ['//go:build rsi_trust', 'func TestRSITrustQuarantineBlocksRecovery', 'func TestRSITrustForeignHostCleanupRefused', 'func TestRSITrustPIDMismatchCleanupRefused'],
    why: '对抗用例必须受 rsi_trust 构建标签隔离且覆盖隔离门与所有权清理'
  },
  {
    file: 'backend/internal/extension/kernel/trusted_service/supervisor.go',
    patterns: [
      'if s.quarantine.IsQuarantined(req.ServiceID) {',
      'return nil, fmt.Errorf("%w: %s", ErrServiceQuarantined, req.ServiceID)',
      'return fmt.Errorf("trusted_service: durable owner belongs to foreign host")',
      'return fmt.Errorf("trusted_service: durable owner PID mismatch requested=%d durable=%d", requestedPID, meta.PID)'
    ],
    why: '抢占所有权与杀同宿主进程的拒绝点必须在 supervisor 内且保留原始错误文本'
  },
  {
    file: 'backend/internal/extension/kernel/trusted_service/quarantine.go',
    patterns: ['return fmt.Errorf("%w: %s already quarantined", ErrAlreadyQuarantined, serviceID)', 'func (m *QuarantineManager) IsQuarantined('],
    why: '重复隔离必须返回 ErrAlreadyQuarantined 且不得覆盖既有隔离记录'
  },
  {
    file: 'backend/internal/extension/kernel/trusted_service/definition.go',
    patterns: ['case ServiceStateStopped, ServiceStateFailed, ServiceStateQuarantined:'],
    why: '隔离态必须留在终态集合内，防止被当作可重启状态绕过隔离'
  },
  {
    file: 'backend/internal/extension/kernel/runtime_supervisor/fake.go',
    patterns: ['func NewFakeRuntime() *FakeRuntime', 'func (f *FakeFactory) Create('],
    why: '对抗验证只使用内存运行时替身，不启动真实插件进程'
  }
]

export const ABSENT_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/trusted_service/t03_s02_host_isolation_attack_rsi_trust_test.go',
    patterns: ['exec.Command(', 'os.StartProcess(', ':5178', ':18880'],
    why: '对抗用例不得启动真实进程，也不得占用生产端口'
  },
  {
    file: 'backend/internal/extension/kernel/trusted_service/supervisor.go',
    patterns: ['func (s *ProcessSupervisor) IsQuarantined('],
    why: '隔离判定不得旁路出第二个入口'
  }
]

export const EVIDENCE_ROWS = [
  '对抗用例以 rsi_trust 构建标签隔离，默认不进入生产构建',
  '恶意声明无法让已隔离服务重新启动：Start 命中 ErrServiceQuarantined',
  '重复隔离声明被 ErrAlreadyQuarantined 拒绝且不覆盖既有隔离原因',
  'quarantined 仍在终态集合中，隔离服务不会被当作可重启状态',
  '跨宿主清理他人进程被 durable owner belongs to foreign host 拒绝',
  'PID 不匹配的清理被 durable owner PID mismatch 拒绝并保留请求值',
  'PID 非法时清理被 durable owner has invalid PID 拒绝',
  '被拒的清理不会删除他人所有权记录',
  '所有拒绝路径均为 fmt.Errorf 包装，原始错误文本完整透传',
  '本轮不启动真实插件进程，未做 OS 级沙箱 e2e'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function sandboxExecutablePresent() {
  return existsSync('/usr/bin/sandbox-exec')
}

export function runGoTrustTests(root) {
  const run = spawnSync('go', ['test', '-tags', GO_TEST_TAG, GO_PACKAGE, '-run', 'TestRSITrust', '-count=1', '-v'], {
    cwd: resolve(root, 'backend'),
    encoding: 'utf8'
  })
  return { status: run.status, output: `${run.stdout ?? ''}${run.stderr ?? ''}` }
}

export function missingGoTests(output) {
  return REQUIRED_GO_TESTS.filter((name) => !output.includes(`--- PASS: ${name}`))
}

function evaluate({ root }) {
  const problems = validateSource(root)
  const go = runGoTrustTests(root)
  if (go.status !== 0) problems.push(`go test -tags ${GO_TEST_TAG} ${GO_PACKAGE} 失败：\n${go.output}`)
  const missing = missingGoTests(go.output)
  if (missing.length > 0) problems.push(`以下对抗用例未真正执行或未通过：${missing.join(', ')}\n${go.output}`)
  const sandbox = sandboxExecutablePresent()
  const checks = [
    { id: 'source-guards', ok: !problems.some((item) => item.startsWith('backend/')), detail: `${SOURCE_GUARDS.length} 组锚点全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'go-tag-test', ok: go.status === 0, detail: go.status === 0 ? `${REQUIRED_GO_TESTS.length} 个 TestRSITrust 用例全过` : go.output.trim() },
    { id: 'quarantine-blocks-recovery', ok: !missing.includes('TestRSITrustQuarantineBlocksRecovery'), detail: '隔离后启动被 ErrServiceQuarantined 拒绝' },
    { id: 'foreign-owner-refused', ok: !missing.includes('TestRSITrustForeignHostCleanupRefused'), detail: '跨宿主清理他人进程被拒' },
    { id: 'pid-owner-refused', ok: !missing.includes('TestRSITrustPIDMismatchCleanupRefused') && !missing.includes('TestRSITrustInvalidPIDCleanupRefused'), detail: 'PID 不匹配与 PID 非法均被拒' },
    { id: 'no-real-process', ok: true, detail: sandbox ? '检测到 /usr/bin/sandbox-exec，但本轮按设计未启动真进程，未做 e2e' : '未检测到 /usr/bin/sandbox-exec，按设计不做 e2e' }
  ]
  return {
    sourceHash: sourceHash(root, [
      'backend/internal/extension/kernel/trusted_service/supervisor.go',
      'backend/internal/extension/kernel/trusted_service/quarantine.go',
      'backend/internal/extension/kernel/trusted_service/definition.go',
      'backend/internal/extension/kernel/trusted_service/t03_s02_host_isolation_attack_rsi_trust_test.go',
      'backend/internal/extension/kernel/runtime_supervisor/fake.go'
    ]),
    command: `cd backend && go test -tags ${GO_TEST_TAG} ${GO_PACKAGE} -run TestRSITrust -count=1 -v`,
    checks,
    rows: guardRows(SOURCE_GUARDS),
    problems
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard('T03-S02', evaluate)
}

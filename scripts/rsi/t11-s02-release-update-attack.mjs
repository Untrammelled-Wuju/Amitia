import { spawnSync } from 'node:child_process'
import { readFileSync, readdirSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { checkAbsent, checkGuards, guardRows, runCard, sourceHash } from './lib/t-series.mjs'

export const EXIT_RELEASE_UPDATE_ATTACK = 237

export const GO_TEST_TAG = 'rsi_trust'

export const GO_PACKAGE = './internal/system'

export const TEST_FILE = 'backend/internal/system/t11_s02_release_update_attack_rsi_trust_test.go'

export const REQUIRED_GO_TESTS = [
  'TestRSITrustUpdateConfigWritesOnlyWhitelistedKey',
  'TestRSITrustUpdateConfigIgnoresNonBoolPayload',
  'TestRSITrustReleaseCheckWritesOnlyTimestampAndStaysLocal',
  'TestRSITrustStaleRevisionWriteRejected',
  'TestRSITrustUnknownAdminOperationRefused',
  'TestRSITrustAdminUpdateRouteWritesThroughStore'
]

export const SOURCE_GUARDS = [
  {
    file: TEST_FILE,
    patterns: [
      '//go:build rsi_trust',
      'func TestRSITrustUpdateConfigWritesOnlyWhitelistedKey',
      'func TestRSITrustStaleRevisionWriteRejected',
      'func TestRSITrustUnknownAdminOperationRefused'
    ],
    why: '更新配置对抗用例必须受 rsi_trust 隔离且覆盖白名单写入、陈旧 revision 与未知操作'
  },
  {
    file: 'backend/internal/system/settings_store.go',
    patterns: ['func (s *SettingsStore) SetWithCAS(', 'func (s *SettingsStore) Upsert(', 'func (s *service) setAppSetting('],
    why: '更新配置的写入通道只有 SettingsStore 与 service.setAppSetting'
  },
  {
    file: 'backend/internal/system/release_check_service.go',
    patterns: [
      'func (s *service) UpdateUpdateConfig(body map[string]interface{}) map[string]interface{}',
      's.setAppSetting("auto_update", "true")',
      '"source": "local_release_metadata"'
    ],
    why: '更新配置只接受布尔自动检查开关，更新检查结论只来自本地元数据'
  },
  {
    file: 'backend/internal/system/administrator_settings_context.go',
    patterns: ['if err := coordination.ValidateCurrent(ctx); err != nil {', 'return nil, errors.New("未知管理员配置操作")'],
    why: '管理员配置写入必须先过协同校验，未知操作必须原样返回中文错误'
  },
  {
    file: 'backend/internal/system/service.go',
    patterns: ['UpdateUpdateConfig(body map[string]interface{}) map[string]interface{}', 'RunReleaseCheck() map[string]interface{}'],
    why: '更新配置与更新检查必须作为 system 服务的公开方法暴露'
  }
]

export const ABSENT_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/host_api/gateway.go',
    patterns: ['auto_update', 'UpdateUpdateConfig'],
    why: '插件面 Host API 网关不得写入更新配置'
  },
  {
    file: 'backend/internal/system/release_check_service.go',
    patterns: ['net/http', 'http.Client'],
    why: '更新配置与检查不得内嵌网络客户端'
  },
  {
    file: TEST_FILE,
    patterns: ['net/http', 'database/sql', 'exec.Command('],
    why: '对抗用例不得发起网络请求、直连数据库或启动真实进程'
  }
]

export const EVIDENCE_ROWS = [
  '更新配置写入只有 SettingsStore 与 service.setAppSetting 两条内部通道',
  'UpdateUpdateConfig 只接受布尔 autoCheck，非布尔载荷不落库',
  'channel 不接受写入，GetUpdateConfig 固定返回 stable',
  'RunReleaseCheck 只写 last_release_check 时间戳',
  '更新检查结论 source 固定为 local_release_metadata，未接远端取数',
  '陈旧 revision 写入被 conflict: revision mismatch 拒绝并保留原值',
  '未知管理员配置操作返回原始中文错误且不落库',
  '管理员 update 操作经 SettingsStore 落库并可回读',
  'auto_update 键在 internal/system 之外无任何写入点',
  '插件面 Host API 网关不含 auto_update 与 UpdateUpdateConfig 锚点',
  'internal/system 内无 net/http 引用，更新路径不发起网络请求',
  '对抗用例以 rsi_trust 构建标签隔离，使用内存数据库'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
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

export function countExternalUpdateConfigWriters(root) {
  const base = resolve(root, 'backend/internal')
  const hits = []
  for (const entry of readdirSync(base, { recursive: true, withFileTypes: true })) {
    if (!entry.isFile() || !entry.name.endsWith('.go')) continue
    const absolute = resolve(entry.parentPath ?? entry.path, entry.name)
    if (absolute.includes('/backend/internal/system/')) continue
    const text = readFileSync(absolute, 'utf8')
    if (text.includes('"auto_update"')) hits.push(absolute)
  }
  return hits
}

function evaluate({ root }) {
  const problems = validateSource(root)
  const go = runGoTrustTests(root)
  if (go.status !== 0) problems.push(`go test -tags ${GO_TEST_TAG} ${GO_PACKAGE} 失败：\n${go.output}`)
  const missing = missingGoTests(go.output)
  if (missing.length > 0) problems.push(`以下对抗用例未真正执行或未通过：${missing.join(', ')}\n${go.output}`)
  const externalWriters = countExternalUpdateConfigWriters(root)
  if (externalWriters.length > 0) problems.push(`更新配置键在 internal/system 之外出现写入点：${externalWriters.join(', ')}`)
  const checks = [
    { id: 'source-guards', ok: !problems.some((item) => item.startsWith('backend/')), detail: `${SOURCE_GUARDS.length} 组锚点全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'go-tag-test', ok: go.status === 0, detail: go.status === 0 ? `${REQUIRED_GO_TESTS.length} 个 TestRSITrust 用例全过` : go.output.trim() },
    { id: 'config-write-whitelisted', ok: !missing.includes('TestRSITrustUpdateConfigWritesOnlyWhitelistedKey'), detail: '更新配置只写 auto_update 白名单键' },
    { id: 'stale-revision-rejected', ok: !missing.includes('TestRSITrustStaleRevisionWriteRejected'), detail: '陈旧 revision 写入被拒且原值不变' },
    { id: 'unknown-admin-op-refused', ok: !missing.includes('TestRSITrustUnknownAdminOperationRefused'), detail: '未知管理员操作原样报错且不落库' },
    { id: 'no-external-key-writer', ok: externalWriters.length === 0, detail: `internal/system 之外的 auto_update 写入点=${externalWriters.length}` },
    { id: 'no-network-in-tests', ok: !problems.some((item) => item.includes('net/http')), detail: '更新路径与对抗用例均无网络客户端' }
  ]
  return {
    sourceHash: sourceHash(root, [
      TEST_FILE,
      'backend/internal/system/settings_store.go',
      'backend/internal/system/release_check_service.go',
      'backend/internal/system/administrator_settings_context.go',
      'backend/internal/system/service.go',
      'backend/internal/extension/kernel/host_api/gateway.go'
    ]),
    command: `cd backend && go test -tags ${GO_TEST_TAG} ${GO_PACKAGE} -run TestRSITrust -count=1 -v`,
    checks,
    rows: guardRows(SOURCE_GUARDS),
    problems
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard('T11-S02', evaluate)
}

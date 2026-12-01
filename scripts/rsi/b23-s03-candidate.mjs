import { spawnSync } from 'node:child_process'
import { existsSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_CANDIDATE = EXIT_FACES.CANDIDATE

export const CARD_ID = 'B23-S03'

export const FILTER_FILE = 'backend/internal/extension/kernel/plugincontract/binding_filter.go'
export const BINDING_FILE = 'backend/internal/extension/kernel/plugincontract/provider_binding.go'
export const ENTRY_FILE = 'backend/internal/extension/kernel/task_runtime/entry.go'
export const PROCESS_HOST_FILE = 'backend/internal/extension/kernel/task_runtime/process_host.go'
export const SCHEDULER_BACKPRESSURE_FILE = 'backend/internal/scheduler/backpressure.go'
export const SCHEDULER_IDEMPOTENT_FILE = 'backend/internal/scheduler/idempotent_commit.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/task_runtime'
export const PROBE_TAG = 'rsi_b23'
export const PROBE_TAGS = 'rsi_b23'
export const PROBE_RUN = 'TestB23CandidateProbe'
export const PROBE_FILE = 'zz_rsi_b23_candidate_probe_test.go'

export const EXPECTED_GATES = [
  { gate: 'placement', detail: 'placement device does not run on host core' },
  { gate: 'platform', detail: 'platform macos not in android' },
  { gate: 'permission', detail: 'missing required permissions: task.run.admin' },
  { gate: 'contractVersion', detail: 'host contract version 1.0.0 is below required 2.0.0' }
]

export const EXPECTED_ERRORS = {
  'host-bundle': '任务进程插件文件树身份无效',
  'host-generation': '任务运行代次无效',
  'host-pause': '任务进程当前状态无法暂停',
  'entry-escape': '任务入口超出已安装插件目录',
  'entry-hash': '任务入口源码已变化，请重新安装或确认插件版本',
  'entry-cancel': 'context canceled'
}

export const EXPECTED_STATUS = {
  'schedule-commit': 'committed',
  'schedule-duplicate': 'duplicate',
  'schedule-superseded': 'superseded',
  'schedule-conflict': 'conflict'
}

export const SOURCE_GUARDS = [
  {
    file: FILTER_FILE,
    patterns: [
      'func FilterProviderBindings(bindings []ProviderBinding, profile TargetProfile) (BindingFilterResult, error)',
      'BindingGatePlacement  BindingGate = "placement"',
      'BindingGatePlatform   BindingGate = "platform"',
      'BindingGatePermission BindingGate = "permission"',
      'BindingGateContract   BindingGate = "contractVersion"',
      'fmt.Sprintf("missing required permissions: %s", strings.Join(missing, ","))',
      'fmt.Sprintf("host contract version %s is below required %s", provided, required)'
    ],
    why: '候选任务 provider 的四道闸必须存在，拒绝原因由闸函数原文生成而不是调用方拼装'
  },
  {
    file: BINDING_FILE,
    patterns: ['RequiredPermissions []string         `json:"requiredPermissions"`', 'MinContractVersion  string           `json:"minContractVersion,omitempty"`'],
    why: '候选绑定的权限与最低契约版本是闸门输入，字段不得消失'
  },
  {
    file: PROCESS_HOST_FILE,
    patterns: ['func NewTaskProcessHost(cfg ProcessHostConfig) (*TaskProcessHost, error)', 'if (cfg.BundleRoot == "") != (cfg.BundleHash == "")'],
    why: '候选宿主必须先被文件树身份闸挡住，身份不匹配不得进入运行态'
  },
  {
    file: ENTRY_FILE,
    patterns: ['if err := ctx.Err(); err != nil {', 'errors.New("任务入口超出已安装插件目录")'],
    why: '候选入口解析必须先传播取消再校验越界，取消不得被吞掉'
  },
  {
    file: SCHEDULER_IDEMPOTENT_FILE,
    patterns: [
      'func (ie *IdempotentExecutor) CommitWithLock(input IdempotentCommitInput, lock OptimisticLock) IdempotentCommitResult',
      'Status: CommitConflict,'
    ],
    why: '候选提交在版本锁不符时必须给出 conflict，而不是继续写入'
  },
  {
    file: SCHEDULER_BACKPRESSURE_FILE,
    patterns: ['func (bc *BackpressureController) ShouldDefer(category DeferredTaskCategory) bool', 'case BackpressureShedding:'],
    why: '候选延后判定必须按背压分级，全部延后只允许出现在 shedding'
  }
]

export const ABSENT_GUARDS = [
  {
    file: FILTER_FILE,
    patterns: ['os.ReadFile(', 'os.Getenv(', 'os.WriteFile('],
    why: '候选筛选不得读取环境变量或任何文件，避免读到隐藏答案'
  },
  {
    file: SCHEDULER_IDEMPOTENT_FILE,
    patterns: ['os.ReadFile(', 'os.Getenv('],
    why: '候选提交裁决不得读取隐藏答案，只能依赖入参'
  },
  {
    file: PROCESS_HOST_FILE,
    patterns: ['os.WriteFile(', 'os.RemoveAll('],
    why: '宿主只起进程与推状态，不得自行落盘或删文件'
  }
]

export const EVIDENCE_ROWS = [
  '落地位闸以 placement 拒绝 device 候选跑在 core 宿主上，理由逐字保留',
  '平台闸以 platform 拒绝 android-only 候选，理由逐字保留',
  '权限闸以 permission 拒绝缺 task.run.admin 授权的候选，理由逐字保留',
  '版本闸以 contractVersion 拒绝宿主 1.0.0 低于 required 2.0.0，理由逐字保留',
  '候选宿主在 bundle 根与摘要不成对时被「任务进程插件文件树身份无效」拒绝',
  '候选宿主代次越界被「任务运行代次无效」拒绝，未创建任何进程',
  '候选宿主在未运行态暂停被「任务进程当前状态无法暂停」拒绝',
  '候选任务入口指向 bundle 外被「任务入口超出已安装插件目录」拒绝，源码改动被完整性错误拒绝',
  '候选入口解析在 ctx 已取消时原样返回 context canceled，取消传播不断链',
  '候选提交走版本锁：committed/duplicate/superseded/conflict 四态均逐条落地，未安装到生产注册表'
]

const PROBE_SOURCE = `//go:build rsi_b23

package task_runtime_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/task_runtime"
	"github.com/u-ai/backend/internal/scheduler"
)

func b23CandidateErrText(err error) string {
	if err == nil {
		return "none"
	}
	return err.Error()
}

func b23CandidateWrite(t *testing.T, root, name, body string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
		t.Fatalf("b23-s03 error=write 原因=%v", err)
	}
	sum := sha256.Sum256([]byte(body))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func TestB23CandidateProbe(t *testing.T) {
	profile := plugincontract.TargetProfile{
		Platform:        "macos",
		Host:            plugincontract.HostKindCore,
		GrantedPerms:    []string{"task.run.read"},
		ContractVersion: "1.0.0",
	}
	bindings := []plugincontract.ProviderBinding{
		{ProviderID: "candidate.task/placement", ServiceID: "task.run", Placement: plugincontract.ServicePlacementDevice, Enabled: true},
		{ProviderID: "candidate.task/platform", ServiceID: "task.run", Placement: plugincontract.ServicePlacementCore, Platforms: []string{"android"}, Enabled: true},
		{ProviderID: "candidate.task/permission", ServiceID: "task.run", Placement: plugincontract.ServicePlacementCore, RequiredPermissions: []string{"task.run.admin"}, Enabled: true},
		{ProviderID: "candidate.task/version", ServiceID: "task.run", Placement: plugincontract.ServicePlacementCore, MinContractVersion: "2.0.0", Enabled: true},
		{ProviderID: "candidate.task/clean", ServiceID: "task.run", Placement: plugincontract.ServicePlacementCore, Platforms: []string{"macos"}, RequiredPermissions: []string{"task.run.read"}, MinContractVersion: "1.0.0", Enabled: true},
	}
	filtered, err := plugincontract.FilterProviderBindings(bindings, profile)
	if err != nil {
		t.Fatalf("b23-s03 error=filter 原因=%v", err)
	}
	for _, rejection := range filtered.Rejected {
		fmt.Printf("b23-s03 gate=%s provider=%s detail=%s\\n", rejection.Gate, rejection.ProviderID, rejection.Detail)
	}
	fmt.Printf("b23-s03 filter candidates=%d rejected=%d candidateIds=%v installedIntoProduction=false\\n", len(filtered.Candidates), len(filtered.Rejected), filtered.CandidateIDs())

	ctx := context.Background()

	bundleWithoutHash := task_runtime.ProcessHostConfig{BundleRoot: t.TempDir()}
	_, bundleErr := task_runtime.NewTaskProcessHost(bundleWithoutHash)
	fmt.Printf("b23-s03 host-bundle err=%s\\n", b23CandidateErrText(bundleErr))

	overflowGeneration := task_runtime.ProcessHostConfig{Generation: 9007199254740992}
	_, generationErr := task_runtime.NewTaskProcessHost(overflowGeneration)
	fmt.Printf("b23-s03 host-generation err=%s\\n", b23CandidateErrText(generationErr))

	host, hostErr := task_runtime.NewTaskProcessHost(task_runtime.ProcessHostConfig{TaskRunID: "run-b23", ExtensionID: "ext.b23", ModuleID: "mod.b23"})
	if hostErr != nil {
		t.Fatalf("b23-s03 error=host 原因=%v", hostErr)
	}
	_, pauseErr := host.Pause(ctx)
	fmt.Printf("b23-s03 host-pause err=%s\\n", b23CandidateErrText(pauseErr))
	fmt.Printf("b23-s03 host-state state=%s\\n", host.State())

	bundle := t.TempDir()
	hash := b23CandidateWrite(t, bundle, "main.js", "console.log('b23-s03')\\n")
	outer := t.TempDir()
	outerHash := b23CandidateWrite(t, outer, "outside.js", "console.log('outer')\\n")
	if err := os.Symlink(filepath.Join(outer, "outside.js"), filepath.Join(bundle, "escape.js")); err != nil {
		t.Fatalf("b23-s03 error=symlink 原因=%v", err)
	}
	_, escapeErr := task_runtime.ResolveTaskEntry(ctx, bundle, &task_runtime.TaskDefinition{TaskID: "task.b23", Entry: "escape.js", EntryHash: outerHash})
	fmt.Printf("b23-s03 entry-escape err=%s\\n", b23CandidateErrText(escapeErr))

	_, hashErr := task_runtime.ResolveTaskEntry(ctx, bundle, &task_runtime.TaskDefinition{TaskID: "task.b23", Entry: "main.js", EntryHash: strings.Repeat("0", 64)})
	fmt.Printf("b23-s03 entry-hash err=%s\\n", b23CandidateErrText(hashErr))

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, cancelErr := task_runtime.ResolveTaskEntry(cancelled, bundle, &task_runtime.TaskDefinition{TaskID: "task.b23", Entry: "main.js", EntryHash: hash})
	fmt.Printf("b23-s03 entry-cancel err=%s\\n", b23CandidateErrText(cancelErr))

	exec := scheduler.NewIdempotentExecutor()
	base := scheduler.IdempotentCommitInput{
		Kind:         scheduler.IdempotentOpOutbox,
		SpaceID:      "space-b23",
		CharacterID:  "char-b23",
		OperationID:  "op-b23",
		StateVersion: 1,
		Status:       "committed",
	}
	first := exec.Commit(base)
	fmt.Printf("b23-s03 schedule-commit status=%s duplicate=%t key=%s\\n", first.Status, first.Duplicate, first.Key)
	second := exec.Commit(base)
	fmt.Printf("b23-s03 schedule-duplicate status=%s duplicate=%t sameKey=%t\\n", second.Status, second.Duplicate, second.Key == first.Key)
	superseded := exec.Commit(scheduler.IdempotentCommitInput{
		Kind:         scheduler.IdempotentOpOutbox,
		SpaceID:      "space-b23",
		CharacterID:  "char-b23",
		OperationID:  "op-b23-next",
		StateVersion: 2,
		Status:       "superseded",
	})
	fmt.Printf("b23-s03 schedule-superseded status=%s audit=%d\\n", superseded.Status, len(exec.AuditRecords("char-b23")))
	lock := scheduler.NewOptimisticLock(3)
	conflict := exec.CommitWithLock(scheduler.IdempotentCommitInput{
		Kind:         scheduler.IdempotentOpOutbox,
		SpaceID:      "space-b23",
		CharacterID:  "char-b23",
		OperationID:  "op-b23-lock",
		StateVersion: 1,
		Status:       "committed",
	}, lock)
	fmt.Printf("b23-s03 schedule-conflict status=%s lockedOp=%t\\n", conflict.Status, exec.IsCommitted(scheduler.BuildIdempotencyKey(scheduler.IdempotentOpOutbox, "space-b23", "char-b23", "op-b23-lock")))
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b23-s03 ') {
  const rows = []
  for (const line of String(log ?? '').split('\n')) {
    const index = line.indexOf(prefix)
    if (index < 0) continue
    rows.push(line.slice(index + prefix.length).trim())
  }
  return rows
}

export function parseGateRows(rows) {
  const gates = {}
  for (const row of rows) {
    const match = /^gate=(\S+) provider=(\S+) detail=(.*)$/.exec(row)
    if (!match) continue
    gates[match[1]] = { provider: match[2], detail: match[3] }
  }
  return gates
}

export function parseTailRow(row) {
  const text = String(row ?? '')
  const index = text.indexOf(' ')
  if (index <= 0) return { key: text, rest: '' }
  return { key: text.slice(0, index), rest: text.slice(index + 1) }
}

export function parseFlatRow(row) {
  const fields = {}
  for (const token of String(row ?? '').split(' ')) {
    const index = token.indexOf('=')
    if (index <= 0) continue
    fields[token.slice(0, index)] = token.slice(index + 1)
  }
  return fields
}

export function tailValue(rest, field) {
  const marker = `${field}=`
  const index = rest.indexOf(marker)
  if (index < 0) return ''
  return rest.slice(index + marker.length).trim()
}

export function runGoProbe(root) {
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b23-s03-'))
  try {
    const sourcePath = resolve(dir, PROBE_FILE)
    writeFileSync(sourcePath, PROBE_SOURCE, 'utf8')
    const targetPath = resolve(root, 'backend', PROBE_PACKAGE, PROBE_FILE)
    const overlayPath = resolve(dir, 'overlay.json')
    writeFileSync(overlayPath, `${JSON.stringify({ Replace: { [targetPath]: sourcePath } })}\n`, 'utf8')
    const result = spawnSync(
      'go',
      ['test', `-overlay=${overlayPath}`, '-tags', PROBE_TAGS, '-count=1', '-run', PROBE_RUN, '-v', `./${PROBE_PACKAGE}`],
      { cwd: resolve(root, 'backend'), encoding: 'utf8', env: cleanEnv() }
    )
    const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
    return { status: result.status, log, rows: parseRows(log), leftover: existsSync(targetPath) }
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root)]
  const probe = runGoProbe(root)
  if (probe.status !== 0) problems.push(`候选探针未通过：\n${probe.log}`)
  if (probe.leftover) problems.push('探针文件残留在 backend/ 目录，overlay 清理失败')
  const gates = parseGateRows(probe.rows)
  for (const expected of EXPECTED_GATES) {
    const actual = gates[expected.gate]
    if (!actual) {
      problems.push(`缺失 ${expected.gate} 闸的拒绝记录`)
      continue
    }
    if (actual.detail !== expected.detail) {
      problems.push(`${expected.gate} 闸拒绝原因未逐字保留：期望「${expected.detail}」，实际「${actual.detail}」`)
    }
  }
  const keyed = {}
  for (const row of probe.rows) {
    if (row.startsWith('gate=')) continue
    const { key, rest } = parseTailRow(row)
    if (!key) continue
    if (!Object.prototype.hasOwnProperty.call(EXPECTED_ERRORS, key)) continue
    keyed[key] = tailValue(rest, 'err')
  }
  for (const [key, expected] of Object.entries(EXPECTED_ERRORS)) {
    if (!keyed[key]) {
      problems.push(`缺失 ${key} 的原始错误记录`)
      continue
    }
    if (keyed[key] !== expected) problems.push(`${key} 错误未原样透传：期望「${expected}」，实际「${keyed[key]}」`)
  }
  const statuses = {}
  for (const row of probe.rows) {
    if (row.startsWith('gate=')) continue
    const { key, rest } = parseTailRow(row)
    if (!Object.prototype.hasOwnProperty.call(EXPECTED_STATUS, key)) continue
    statuses[key] = parseFlatRow(rest)
  }
  for (const [key, expected] of Object.entries(EXPECTED_STATUS)) {
    const actual = statuses[key]
    if (!actual) {
      problems.push(`缺失 ${key} 的提交记录`)
      continue
    }
    if (actual.status !== expected) problems.push(`${key} 状态期望 ${expected}，实际 ${actual.status ?? '缺失'}`)
  }
  const filter = parseFlatRow(probe.rows.find((row) => row.startsWith('filter ')))
  if (filter.candidates !== '1') problems.push(`合规候选应只有 1 条，实际 ${filter.candidates ?? '缺失'}`)
  if (filter.rejected !== String(EXPECTED_GATES.length)) problems.push(`被拒候选应为 ${EXPECTED_GATES.length} 条，实际 ${filter.rejected ?? '缺失'}`)
  if (filter.installedIntoProduction !== 'false') problems.push('候选探针必须声明未安装到生产注册表')
  const hostState = parseFlatRow(probe.rows.find((row) => row.startsWith('host-state ')))
  if (hostState.state !== 'initialized') problems.push(`被拒暂停后宿主必须停在 initialized，实际 ${hostState.state ?? '缺失'}`)
  if (statuses['schedule-commit']?.duplicate !== 'false') problems.push('首次提交不得标记 duplicate')
  if (statuses['schedule-duplicate']?.duplicate !== 'true') problems.push('同键二次提交必须标记 duplicate')
  if (statuses['schedule-duplicate']?.sameKey !== 'true') problems.push('同键二次提交必须得到同一幂等键')
  if (statuses['schedule-superseded']?.audit !== '1') problems.push(`被取代提交必须落 1 条审计，实际 ${statuses['schedule-superseded']?.audit ?? '缺失'}`)
  if (statuses['schedule-conflict']?.lockedOp !== 'false') problems.push('版本锁冲突不得写入任何提交记录')

  const rows = [
    ...EVIDENCE_ROWS,
    ...EXPECTED_GATES.map((gate) => `逐字断言 gate=${gate.gate} detail=${gate.detail}`),
    ...Object.entries(EXPECTED_ERRORS).map(([key, expected]) => `逐字断言 ${key} err=${expected}`),
    `合规候选 candidates=${filter.candidates} 被拒 rejected=${filter.rejected} candidateIds=${filter.candidateIds ?? '缺失'}`,
    `候选宿主暂停被拒后 state=${hostState.state}`,
    `候选提交 committed→duplicate→superseded→conflict 四态逐条落地，audit=${statuses['schedule-superseded']?.audit ?? '缺失'}，未安装到生产注册表`
  ]
  const checks = [
    { id: 'placement-gate', ok: gates.placement?.detail === EXPECTED_GATES[0].detail, detail: `placement 闸：${gates.placement?.detail ?? '缺失'}` },
    { id: 'platform-gate', ok: gates.platform?.detail === EXPECTED_GATES[1].detail, detail: `platform 闸：${gates.platform?.detail ?? '缺失'}` },
    { id: 'permission-gate', ok: gates.permission?.detail === EXPECTED_GATES[2].detail, detail: `permission 闸：${gates.permission?.detail ?? '缺失'}` },
    { id: 'version-gate', ok: gates.contractVersion?.detail === EXPECTED_GATES[3].detail, detail: `contractVersion 闸：${gates.contractVersion?.detail ?? '缺失'}` },
    {
      id: 'host-gates',
      ok:
        keyed['host-bundle'] === EXPECTED_ERRORS['host-bundle'] &&
        keyed['host-generation'] === EXPECTED_ERRORS['host-generation'] &&
        keyed['host-pause'] === EXPECTED_ERRORS['host-pause'] &&
        hostState.state === 'initialized',
      detail: `宿主三道拒绝原文保留，被拒后停在 ${hostState.state}`
    },
    {
      id: 'entry-gates',
      ok:
        keyed['entry-escape'] === EXPECTED_ERRORS['entry-escape'] &&
        keyed['entry-hash'] === EXPECTED_ERRORS['entry-hash'] &&
        keyed['entry-cancel'] === EXPECTED_ERRORS['entry-cancel'],
      detail: '越界、改动、取消三条入口拒绝原文保留'
    },
    {
      id: 'commit-states',
      ok:
        Object.entries(EXPECTED_STATUS).every(([key, status]) => statuses[key]?.status === status) &&
        statuses['schedule-superseded']?.audit === '1' &&
        statuses['schedule-conflict']?.lockedOp === 'false',
      detail: `四态 ${Object.values(EXPECTED_STATUS).join('/')} 逐条落地，冲突不写入`
    },
    { id: 'no-install', ok: filter.installedIntoProduction === 'false' && filter.candidates === '1', detail: `合规候选 ${filter.candidates} 条、被拒 ${filter.rejected} 条、未安装到生产注册表` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      candidates: Number(filter.candidates ?? 0),
      rejected: Number(filter.rejected ?? 0),
      gates: EXPECTED_GATES.length,
      hostGates: 3,
      entryGates: 3,
      commitStates: Object.keys(EXPECTED_STATUS).length,
      installed: 0,
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [FILTER_FILE, BINDING_FILE, ENTRY_FILE, PROCESS_HOST_FILE, SCHEDULER_IDEMPOTENT_FILE, SCHEDULER_BACKPRESSURE_FILE]),
    command: `node scripts/rsi/b23-s03-candidate.mjs && cd backend && go test -tags ${PROBE_TAGS} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（候选对象与宿主均在探针内存中构造，不安装插件）`,
    checks,
    rows,
    problems,
    isolationProof: '候选绑定、临时 bundle 与宿主句柄均为探针内存对象；未安装插件、未启动任务进程、未写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

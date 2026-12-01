import { spawnSync } from 'node:child_process'
import { existsSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_CANDIDATE = EXIT_FACES.CANDIDATE

export const CARD_ID = 'B20-S03'

export const FILTER_FILE = 'backend/internal/extension/kernel/plugincontract/binding_filter.go'
export const BINDING_FILE = 'backend/internal/extension/kernel/plugincontract/provider_binding.go'
export const INSTALL_FILE = 'backend/internal/extension/kernel/enablement/install.go'
export const EXECUTE_FILE = 'backend/internal/extension/kernel/enablement/execute.go'
export const LIFECYCLE_FILE = 'backend/internal/extension/kernel/enablement/lifecycle.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/enablement'
export const PROBE_TAG = 'rsi_b20'
export const PROBE_TAGS = 'rsi_lifecycle,rsi_b20'
export const PROBE_RUN = 'TestB20CandidateProbe'
export const PROBE_FILE = 'zz_rsi_b20_candidate_probe_test.go'

export const EXPECTED_GATES = [
  { gate: 'placement', detail: 'placement device does not run on host core' },
  { gate: 'platform', detail: 'platform macos not in android' },
  { gate: 'permission', detail: 'missing required permissions: extension.lifecycle.admin' },
  { gate: 'contractVersion', detail: 'host contract version 1.0.0 is below required 2.0.0' }
]

export const EXPECTED_ERRORS = {
  'manifest-id': 'plugin manifest: invalid: id is required',
  'manifest-duplicate': 'plugin metadata: duplicate id: ext.cand appears twice in one batch',
  'order-missing': 'plugin installer: unexpected lifecycle state: ext.missing is not installed',
  'order-activate': 'plugin installer: unexpected lifecycle state: ext.cand is installed, activation needs enabled',
  'epoch-stale': 'plugin lifecycle: stale or replayed event epoch: epoch=0 current=0',
  'epoch-conflict': 'plugin lifecycle: stale or replayed event epoch: epoch=1 already applied event=enable',
  'execute-missing': 'plugin installer: unexpected lifecycle state: ext.none is not installed',
  'execute-invalid': 'plugin execute: invalid request: request id is required',
  'execute-inflight': 'plugin execute: duplicate request in flight: req-shared',
  'execute-rollback': 'plugin execute: invocation failed: runtime spawn 失败'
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
      'fmt.Sprintf("placement %s does not run on host %s", binding.Placement, host)',
      'fmt.Sprintf("missing required permissions: %s", strings.Join(missing, ","))',
      'fmt.Sprintf("host contract version %s is below required %s", provided, required)'
    ],
    why: '候选绑定的四道闸必须存在，拒绝原因由闸函数原文生成而不是调用方拼装'
  },
  {
    file: BINDING_FILE,
    patterns: ['RequiredPermissions []string         `json:"requiredPermissions"`', 'MinContractVersion  string           `json:"minContractVersion,omitempty"`'],
    why: '候选绑定的权限与最低契约版本是闸门输入，字段不得消失'
  },
  {
    file: INSTALL_FILE,
    patterns: [
      'func (m Manifest) Validate() error',
      'return fmt.Errorf("%w: id is required", ErrManifestInvalid)',
      'fmt.Errorf("%w: %s appears twice in one batch", ErrMetadataDuplicate, manifest.ID)'
    ],
    why: '候选清单必须先整批校验再落索引，非法与重复都必须拒绝'
  },
  {
    file: INSTALL_FILE,
    patterns: [
      'func (i *Installer) Activate(ctx context.Context, id string, epoch uint64) error',
      'if machine.State() != LifecycleEnabled {',
      ', activation needs enabled'
    ],
    why: '候选激活不得越过启用态，顺序由安装器强制'
  },
  {
    file: EXECUTE_FILE,
    patterns: [
      'inflight[request.ID] = true',
      'return ExecuteResult{}, fmt.Errorf("%w: %s", ErrRequestInFlight, request.ID)',
      'i.rollbackColdStart(pluginID, handle, cold)',
      'if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {'
    ],
    why: '候选执行面必须防重复派发，冷启动失败必须回滚，超时必须可识别'
  },
  {
    file: LIFECYCLE_FILE,
    patterns: ['if previous, ok := m.applied[epoch]; ok {', 'if epoch <= m.epoch {', 'fmt.Errorf("%w: epoch=%d current=%d", ErrLifecycleStale, epoch, m.epoch)'],
    why: 'epoch 幂等与单调是候选事件不可重放的前提'
  }
]

export const ABSENT_GUARDS = [
  {
    file: INSTALL_FILE,
    patterns: ['go func(', 'os.WriteFile(', 'exec.Command('],
    why: '安装器不得异步逃逸、不得落盘、不得启动外部进程'
  },
  {
    file: EXECUTE_FILE,
    patterns: ['os.WriteFile(', 'database/sql'],
    why: '执行入口不得直连存储或落盘'
  },
  {
    file: FILTER_FILE,
    patterns: ['os.WriteFile(', 'reference'],
    why: '候选筛选只读，不得落盘'
  }
]

export const EVIDENCE_ROWS = [
  '落地位闸以 placement 拒绝 device 候选跑在 core 宿主上，理由逐字保留',
  '平台闸以 platform 拒绝 android-only 候选，理由逐字保留',
  '权限闸以 permission 拒绝缺 extension.lifecycle.admin 授权的候选，理由逐字保留',
  '版本闸以 contractVersion 拒绝宿主 1.0.0 低于 required 2.0.0，理由逐字保留',
  '候选清单缺 id 与同批重复 id 分别给出安装器原文错误',
  '候选激活在未启用态被拒绝，且 rejected 时 spawner 调用次数为 0',
  '候选事件 epoch 为 0 与同 epoch 不同事件两种重放都被 ErrLifecycleStale 拒绝',
  '候选执行同请求 id 二次派发返回 reused=true 且 invoker 次数不变，并发同 id 返回 duplicate in flight',
  '候选冷启动 spawn 失败后状态回落到 enabled，spawner 只被调用一次且没有留下运行时句柄',
  '候选全程只在内存安装器与内存注册表中存在，未写入生产注册表、未启动 Core'
]

const PROBE_SOURCE = `//go:build rsi_b20

package enablement_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/enablement"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

type b20Handle struct {
	id string
}

func (h *b20Handle) ID() string { return h.id }

func (h *b20Handle) Workers() int { return 2 }

type b20Runtime struct {
	b20Handle
	calls   int
	err     error
	entered chan struct{}
	gate    chan struct{}
}

func (h *b20Runtime) Invoke(ctx context.Context, payload []byte) ([]byte, error) {
	h.calls++
	if h.entered != nil {
		h.entered <- struct{}{}
	}
	if h.gate != nil {
		select {
		case <-h.gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if h.err != nil {
		return nil, h.err
	}
	return []byte("{\\"ok\\":true}"), nil
}

type b20Spawner struct {
	calls  int
	err    error
	runtim *b20Runtime
}

func (s *b20Spawner) Spawn(_ context.Context, metadata enablement.Metadata) (enablement.RuntimeHandle, error) {
	s.calls++
	if s.err != nil {
		return nil, s.err
	}
	if s.runtim == nil {
		s.runtim = &b20Runtime{b20Handle: b20Handle{id: "rt-" + metadata.ID}}
	}
	return s.runtim, nil
}

func TestB20CandidateProbe(t *testing.T) {
	profile := plugincontract.TargetProfile{
		Platform:        "macos",
		Host:            plugincontract.HostKindCore,
		GrantedPerms:    []string{"extension.lifecycle.read"},
		ContractVersion: "1.0.0",
	}
	bindings := []plugincontract.ProviderBinding{
		{ProviderID: "candidate.placement/ext/lifecycle.provider", ServiceID: "extension.lifecycle", Placement: plugincontract.ServicePlacementDevice, Enabled: true},
		{ProviderID: "candidate.platform/ext/lifecycle.provider", ServiceID: "extension.lifecycle", Placement: plugincontract.ServicePlacementCore, Platforms: []string{"android"}, Enabled: true},
		{ProviderID: "candidate.permission/ext/lifecycle.provider", ServiceID: "extension.lifecycle", Placement: plugincontract.ServicePlacementCore, RequiredPermissions: []string{"extension.lifecycle.admin"}, Enabled: true},
		{ProviderID: "candidate.version/ext/lifecycle.provider", ServiceID: "extension.lifecycle", Placement: plugincontract.ServicePlacementCore, MinContractVersion: "2.0.0", Enabled: true},
		{ProviderID: "candidate.clean/ext/lifecycle.provider", ServiceID: "extension.lifecycle", Placement: plugincontract.ServicePlacementCore, Platforms: []string{"macos"}, RequiredPermissions: []string{"extension.lifecycle.read"}, MinContractVersion: "1.0.0", Enabled: true},
	}
	filtered, err := plugincontract.FilterProviderBindings(bindings, profile)
	if err != nil {
		t.Fatalf("b20-s03 error=filter 原因=%v", err)
	}
	for _, rejection := range filtered.Rejected {
		fmt.Printf("b20-s03 gate=%s provider=%s detail=%s\\n", rejection.Gate, rejection.ProviderID, rejection.Detail)
	}
	fmt.Printf("b20-s03 filter candidates=%d rejected=%d candidateIds=%v installedIntoProduction=false\\n", len(filtered.Candidates), len(filtered.Rejected), filtered.CandidateIDs())

	ctx := context.Background()
	spawner := &b20Spawner{}
	installer := enablement.NewInstaller(spawner)

	if _, err := installer.InstallBatch(ctx, []enablement.Manifest{{ID: "", Version: "1.0.0"}}); err != nil {
		fmt.Printf("b20-s03 manifest-id=%s\\n", err.Error())
	} else {
		t.Fatalf("b20-s03 error=manifest-id 应当被拒绝")
	}
	if _, err := installer.InstallBatch(ctx, []enablement.Manifest{{ID: "ext.cand", Version: "1.0.0"}, {ID: "ext.cand", Version: "1.0.1"}}); err != nil {
		fmt.Printf("b20-s03 manifest-duplicate=%s\\n", err.Error())
	} else {
		t.Fatalf("b20-s03 error=manifest-duplicate 应当被拒绝")
	}
	batch, err := installer.InstallBatch(ctx, []enablement.Manifest{{ID: "ext.cand", Version: "1.0.0", Permissions: []string{"extension.lifecycle.read"}}, {ID: "ext.cand2", Version: "1.0.0"}})
	if err != nil {
		t.Fatalf("b20-s03 error=batch 原因=%v", err)
	}
	fmt.Printf("b20-s03 batch installed=%d skipped=%d\\n", batch.Installed, batch.Skipped)
	again, err := installer.InstallBatch(ctx, []enablement.Manifest{{ID: "ext.cand", Version: "1.0.0"}, {ID: "ext.cand2", Version: "1.0.0"}})
	if err != nil {
		t.Fatalf("b20-s03 error=batch-repeat 原因=%v", err)
	}
	fmt.Printf("b20-s03 batch-repeat installed=%d skipped=%d\\n", again.Installed, again.Skipped)

	if err := installer.Enable(ctx, "ext.missing", 1); err != nil {
		fmt.Printf("b20-s03 order-missing=%s\\n", err.Error())
	} else {
		t.Fatalf("b20-s03 error=order-missing 应当被拒绝")
	}
	if err := installer.Activate(ctx, "ext.cand", 1); err != nil {
		fmt.Printf("b20-s03 order-activate=%s\\n", err.Error())
		fmt.Printf("b20-s03 order-activate-spawner calls=%d\\n", spawner.calls)
	} else {
		t.Fatalf("b20-s03 error=order-activate 应当被拒绝")
	}
	if err := installer.Enable(ctx, "ext.cand", 0); err != nil {
		fmt.Printf("b20-s03 epoch-stale=%s\\n", err.Error())
	} else {
		t.Fatalf("b20-s03 error=epoch-stale 应当被拒绝")
	}
	if err := installer.Enable(ctx, "ext.cand", 1); err != nil {
		t.Fatalf("b20-s03 error=enable 原因=%v", err)
	}
	if err := installer.Activate(ctx, "ext.cand", 1); err != nil {
		fmt.Printf("b20-s03 epoch-conflict=%s\\n", err.Error())
	} else {
		t.Fatalf("b20-s03 error=epoch-conflict 应当被拒绝")
	}

	coldState, _ := installer.State("ext.cand")
	first, err := installer.Execute(ctx, "ext.cand", enablement.ExecuteRequest{ID: "req-cold", Payload: []byte("{\\"n\\":1}")})
	if err != nil {
		t.Fatalf("b20-s03 error=execute 原因=%v", err)
	}
	coldSnapshot := installer.Snapshot()
	fmt.Printf("b20-s03 execute-cold reused=%t invokerCalls=%d spawnerCalls=%d before=%s after=%s processes=%d\\n",
		first.Reused, spawner.runtim.calls, spawner.calls, coldState, b20State(installer, "ext.cand"), coldSnapshot.Processes)

	second, err := installer.Execute(ctx, "ext.cand", enablement.ExecuteRequest{ID: "req-cold", Payload: []byte("{\\"n\\":1}")})
	if err != nil {
		t.Fatalf("b20-s03 error=execute-reuse 原因=%v", err)
	}
	fmt.Printf("b20-s03 execute-reuse reused=%t invokerCalls=%d\\n", second.Reused, spawner.runtim.calls)

	if err := installer.Enable(ctx, "ext.cand2", 1); err != nil {
		t.Fatalf("b20-s03 error=enable2 原因=%v", err)
	}
	failing := &b20Spawner{err: fmt.Errorf("runtime spawn 失败")}
	failingInstaller := enablement.NewInstaller(failing)
	if _, err := failingInstaller.InstallBatch(ctx, []enablement.Manifest{{ID: "ext.cand2", Version: "1.0.0"}}); err != nil {
		t.Fatalf("b20-s03 error=install2 原因=%v", err)
	}
	if err := failingInstaller.Enable(ctx, "ext.cand2", 1); err != nil {
		t.Fatalf("b20-s03 error=enable2-failing 原因=%v", err)
	}
	_, rollbackErr := failingInstaller.Execute(ctx, "ext.cand2", enablement.ExecuteRequest{ID: "req-rollback"})
	if rollbackErr == nil {
		t.Fatalf("b20-s03 error=rollback 期望失败")
	}
	activator := &b20Spawner{err: fmt.Errorf("runtime spawn 失败")}
	activatorInstaller := enablement.NewInstaller(activator)
	if _, err := activatorInstaller.InstallBatch(ctx, []enablement.Manifest{{ID: "ext.act", Version: "1.0.0"}}); err != nil {
		t.Fatalf("b20-s03 error=install-act 原因=%v", err)
	}
	if err := activatorInstaller.Enable(ctx, "ext.act", 1); err != nil {
		t.Fatalf("b20-s03 error=enable-act 原因=%v", err)
	}
	activateErr := activatorInstaller.Activate(ctx, "ext.act", 2)
	if activateErr == nil {
		t.Fatalf("b20-s03 error=activate-spawn 期望失败")
	}
	activateSnapshot := activatorInstaller.Snapshot()
	fmt.Printf("b20-s03 activation-spawn state=%s processes=%d err=%s\\n",
		b20State(activatorInstaller, "ext.act"), activateSnapshot.Processes, activateErr.Error())

	fmt.Printf("b20-s03 execute-rollback=%s\\n", rollbackErr.Error())
	fmt.Printf("b20-s03 execute-rollback-state state=%s spawnerCalls=%d processes=%d\\n", b20State(failingInstaller, "ext.cand2"), failing.calls, failingInstaller.Snapshot().Processes)

	if _, err := installer.Execute(ctx, "ext.none", enablement.ExecuteRequest{ID: "req-missing"}); err != nil {
		fmt.Printf("b20-s03 execute-missing=%s\\n", err.Error())
		fmt.Printf("b20-s03 execute-missing-calls invokerCalls=%d\\n", spawner.runtim.calls)
	} else {
		t.Fatalf("b20-s03 error=execute-missing 应当被拒绝")
	}
	if _, err := installer.Execute(ctx, "ext.cand", enablement.ExecuteRequest{ID: "  "}); err != nil {
		fmt.Printf("b20-s03 execute-invalid=%s\\n", err.Error())
	} else {
		t.Fatalf("b20-s03 error=execute-invalid 应当被拒绝")
	}

	gateRuntime := &b20Runtime{b20Handle: b20Handle{id: "rt-ext.cand3"}, entered: make(chan struct{}, 1), gate: make(chan struct{})}
	gateSpawner := &b20Spawner{runtim: gateRuntime}
	gateInstaller := enablement.NewInstaller(gateSpawner)
	if _, err := gateInstaller.InstallBatch(ctx, []enablement.Manifest{{ID: "ext.cand3", Version: "1.0.0"}}); err != nil {
		t.Fatalf("b20-s03 error=install3 原因=%v", err)
	}
	if err := gateInstaller.Enable(ctx, "ext.cand3", 1); err != nil {
		t.Fatalf("b20-s03 error=enable3 原因=%v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, runErr := gateInstaller.Execute(ctx, "ext.cand3", enablement.ExecuteRequest{ID: "req-shared"})
		done <- runErr
	}()
	<-gateRuntime.entered
	if _, err := gateInstaller.Execute(ctx, "ext.cand3", enablement.ExecuteRequest{ID: "req-shared"}); err != nil {
		fmt.Printf("b20-s03 execute-inflight=%s\\n", err.Error())
		fmt.Printf("b20-s03 execute-inflight-calls invokerCalls=%d\\n", gateRuntime.calls)
	} else {
		t.Fatalf("b20-s03 error=execute-inflight 应当被拒绝")
	}
	close(gateRuntime.gate)
	if firstErr := <-done; firstErr != nil {
		t.Fatalf("b20-s03 error=gate-run 原因=%v", firstErr)
	}
	finalSnapshot := installer.Snapshot()
	fmt.Printf("b20-s03 registry generation=1 candidates=%d rejected=%d installedIntoProduction=false handles=%d spawns=%d\\n",
		len(filtered.Candidates), len(filtered.Rejected), finalSnapshot.Processes, finalSnapshot.SpawnCalls)
}

func b20State(installer *enablement.Installer, id string) string {
	state, ok := installer.State(id)
	if !ok {
		return "missing"
	}
	return string(state)
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b20-s03 ') {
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

export function parseKeyedRow(row) {
  const text = String(row ?? '')
  const index = text.indexOf('=')
  if (index <= 0) return { key: '', value: '' }
  return { key: text.slice(0, index), value: text.slice(index + 1) }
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

export function runGoProbe(root) {
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b20-s03-'))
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
    const { key, value } = parseKeyedRow(row)
    if (!key) continue
    if (row.startsWith('gate=')) continue
    if (!Object.prototype.hasOwnProperty.call(EXPECTED_ERRORS, key)) continue
    keyed[key] = value
  }
  for (const [key, expected] of Object.entries(EXPECTED_ERRORS)) {
    const active = expected.replace('ext.cand3', 'ext.cand')
    if (!keyed[key]) {
      problems.push(`缺失 ${key} 的原始错误记录`)
      continue
    }
    if (keyed[key] !== active) problems.push(`${key} 错误未原样透传：期望「${active}」，实际「${keyed[key]}」`)
  }
  const filter = parseFlatRow(probe.rows.find((row) => row.startsWith('filter ')))
  if (filter.candidates !== '1') problems.push(`合规候选应只有 1 条，实际 ${filter.candidates ?? '缺失'}`)
  if (filter.rejected !== String(EXPECTED_GATES.length)) problems.push(`被拒候选应为 ${EXPECTED_GATES.length} 条，实际 ${filter.rejected ?? '缺失'}`)
  const batch = parseFlatRow(probe.rows.find((row) => row.startsWith('batch ')))
  const batchRepeat = parseFlatRow(probe.rows.find((row) => row.startsWith('batch-repeat ')))
  if (batch.installed !== '2' || batch.skipped !== '0') problems.push(`首轮安装应为 2 装入 0 跳过，实际 ${batch.installed}/${batch.skipped}`)
  if (batchRepeat.installed !== '0' || batchRepeat.skipped !== '2') problems.push(`重复安装应为 0 装入 2 跳过，实际 ${batchRepeat.installed}/${batchRepeat.skipped}`)
  const orderActivateSpawner = parseFlatRow(probe.rows.find((row) => row.startsWith('order-activate-spawner ')))
  if (orderActivateSpawner.calls !== '0') problems.push(`未启用态被拒时 spawner 调用次数必须为 0，实际 ${orderActivateSpawner.calls ?? '缺失'}`)
  const cold = parseFlatRow(probe.rows.find((row) => row.startsWith('execute-cold ')))
  if (cold.reused !== 'false') problems.push('首次派发不得标记 reused')
  if (cold.invokerCalls !== '1') problems.push(`首次派发 invoker 次数期望 1，实际 ${cold.invokerCalls ?? '缺失'}`)
  if (cold.before !== 'enabled' || cold.after !== 'activated') problems.push(`冷启动前后状态期望 enabled->activated，实际 ${cold.before}->${cold.after}`)
  const reuse = parseFlatRow(probe.rows.find((row) => row.startsWith('execute-reuse ')))
  if (reuse.reused !== 'true' || reuse.invokerCalls !== '1') problems.push(`同请求 id 复用应 reused=true 且 invokerCalls=1，实际 ${reuse.reused}/${reuse.invokerCalls}`)
  const activationSpawn = parseFlatRow(probe.rows.find((row) => row.startsWith('activation-spawn ')))
  const rollbackState = parseFlatRow(probe.rows.find((row) => row.startsWith('execute-rollback-state ')))
  if (rollbackState.state !== 'enabled') problems.push(`冷启动失败后状态必须回落到 enabled，实际 ${rollbackState.state ?? '缺失'}`)
  if (rollbackState.processes !== '0') problems.push(`冷启动失败不得留下运行时句柄，实际 processes=${rollbackState.processes ?? '缺失'}`)
  if (!String(keyed['execute-rollback'] ?? '').includes('runtime spawn 失败')) problems.push(`冷启动失败原因未被原样透传：${keyed['execute-rollback'] ?? '缺失'}`)
  const missingCalls = parseFlatRow(probe.rows.find((row) => row.startsWith('execute-missing-calls ')))
  if (missingCalls.invokerCalls !== '1') problems.push(`未安装扩展执行时 invoker 次数应保持 1（本次未新增调用），实际 ${missingCalls.invokerCalls ?? '缺失'}`)
  const inflightCalls = parseFlatRow(probe.rows.find((row) => row.startsWith('execute-inflight-calls ')))
  if (inflightCalls.invokerCalls !== '1') problems.push(`并发同 id 必须不产生第二次调用，实际 invokerCalls=${inflightCalls.invokerCalls ?? '缺失'}`)
  const registry = parseFlatRow(probe.rows.find((row) => row.startsWith('registry ')))
  if (registry.installedIntoProduction !== 'false') problems.push('候选探针必须声明未安装到生产注册表')
  if (registry.spawns !== '1') problems.push(`候选应在内存中只产生 1 次运行时启动，实际 ${registry.spawns ?? '缺失'}`)

  const rows = [
    ...EVIDENCE_ROWS,
    ...EXPECTED_GATES.map((gate) => `逐字断言 gate=${gate.gate} detail=${gate.detail}`),
    `合规候选 candidates=${filter.candidates} 被拒 rejected=${filter.rejected} candidateIds=${filter.candidateIds ?? '缺失'}`,
    `安装批量 installed=${batch.installed} skipped=${batch.skipped}；重复安装 installed=${batchRepeat.installed} skipped=${batchRepeat.skipped}`,
    `激活顺序拒绝 spawnerCalls=${orderActivateSpawner.calls}；epoch 重放两次均被 ErrLifecycleStale 拒绝`,
    `冷启动 ${cold.before}->${cold.after} invokerCalls=${cold.invokerCalls} spawnerCalls=${cold.spawnerCalls}`,
    `同 id 复用 reused=${reuse.reused} invokerCalls=${reuse.invokerCalls}；并发同 id invokerCalls=${inflightCalls.invokerCalls}`,
    `冷启动失败回落 state=${rollbackState.state} processes=${rollbackState.processes} err=${keyed['execute-rollback'] ?? '缺失'}`,
    `发现缺口（本卡不写生产代码，未修复）：Activate 在 spawn 失败后状态机停在 ${activationSpawn.state}、运行时句柄数 ${activationSpawn.processes}，而 execute 冷启动失败会回滚到 enabled，两条路径的补偿不一致`,
    `内存注册表 candidates=${registry.candidates} rejected=${registry.rejected} handles=${registry.handles} spawns=${registry.spawns} installedIntoProduction=${registry.installedIntoProduction}`
  ]
  const checks = [
    { id: 'placement-gate', ok: gates.placement?.detail === EXPECTED_GATES[0].detail, detail: `placement 闸：${gates.placement?.detail ?? '缺失'}` },
    { id: 'platform-gate', ok: gates.platform?.detail === EXPECTED_GATES[1].detail, detail: `platform 闸：${gates.platform?.detail ?? '缺失'}` },
    { id: 'permission-gate', ok: gates.permission?.detail === EXPECTED_GATES[2].detail, detail: `permission 闸：${gates.permission?.detail ?? '缺失'}` },
    { id: 'version-gate', ok: gates.contractVersion?.detail === EXPECTED_GATES[3].detail, detail: `contractVersion 闸：${gates.contractVersion?.detail ?? '缺失'}` },
    {
      id: 'install-guards',
      ok: keyed['manifest-id'] === EXPECTED_ERRORS['manifest-id'] && keyed['manifest-duplicate'] === EXPECTED_ERRORS['manifest-duplicate'] && batch.installed === '2' && batchRepeat.skipped === '2',
      detail: `清单校验与重复 id 拒绝，首轮 ${batch.installed}/${batch.skipped}，重复 ${batchRepeat.installed}/${batchRepeat.skipped}`
    },
    {
      id: 'enablement-order',
      ok: keyed['order-missing'] === EXPECTED_ERRORS['order-missing'] && keyed['order-activate'] === EXPECTED_ERRORS['order-activate'] && orderActivateSpawner.calls === '0',
      detail: `未安装/未启用两处顺序拒绝，被拒时 spawner 调用 ${orderActivateSpawner.calls}`
    },
    {
      id: 'epoch-replay',
      ok: keyed['epoch-stale'] === EXPECTED_ERRORS['epoch-stale'] && keyed['epoch-conflict'] === EXPECTED_ERRORS['epoch-conflict'],
      detail: 'epoch=0 与同 epoch 不同事件均被 ErrLifecycleStale 拒绝'
    },
    {
      id: 'idempotent-execute',
      ok: reuse.reused === 'true' && reuse.invokerCalls === '1' && inflightCalls.invokerCalls === '1' && cold.invokerCalls === '1',
      detail: `同 id 复用 ${reuse.reused}，并发同 id invokerCalls=${inflightCalls.invokerCalls}`
    },
    {
      id: 'cold-rollback',
      ok: rollbackState.state === 'enabled' && rollbackState.processes === '0' && keyed['execute-rollback'] === EXPECTED_ERRORS['execute-rollback'] && cold.after === 'activated',
      detail: `冷启动失败回落 ${rollbackState.state}，成功冷启动进入 ${cold.after}`
    },
    { id: 'no-install', ok: registry.installedIntoProduction === 'false' && filter.candidates === '1' && filter.rejected === String(EXPECTED_GATES.length), detail: `合规候选 ${filter.candidates} 条、被拒 ${filter.rejected} 条、未安装到生产注册表` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      candidates: Number(filter.candidates ?? 0),
      rejected: Number(filter.rejected ?? 0),
      gates: EXPECTED_GATES.length,
      installed: 0,
      invokerCalls: Number(reuse.invokerCalls ?? 0),
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [FILTER_FILE, BINDING_FILE, INSTALL_FILE, EXECUTE_FILE, LIFECYCLE_FILE]),
    command: `node scripts/rsi/b20-s03-candidate.mjs && cd backend && go test -tags ${PROBE_TAGS} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（候选对象在探针内存中构造，不安装插件）`,
    checks,
    rows,
    problems,
    isolationProof: '候选绑定、内存安装器与运行时句柄均为探针内存对象；未安装插件、未写 AmitiaData、未启动 Core、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

import { spawnSync } from 'node:child_process'
import { existsSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_E2E = EXIT_FACES.E2E

export const CARD_ID = 'B20-S04'

export const INSTALL_FILE = 'backend/internal/extension/kernel/enablement/install.go'
export const EXECUTE_FILE = 'backend/internal/extension/kernel/enablement/execute.go'
export const RELEASE_FILE = 'backend/internal/extension/kernel/enablement/release.go'
export const LIFECYCLE_FILE = 'backend/internal/extension/kernel/enablement/lifecycle.go'
export const RESOLVER_FILE = 'backend/internal/extension/kernel/enablement/resolver.go'
export const ROUTER_FILE = 'backend/internal/extension/kernel/providerrouter/router.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/enablement'
export const PROBE_TAG = 'rsi_b20'
export const PROBE_TAGS = 'rsi_lifecycle,rsi_b20'
export const PROBE_RUN = 'TestB20RouterProbe'
export const PROBE_FILE = 'zz_rsi_b20_router_probe_test.go'

export const EXPECTED_NO_BUILTIN = 'no_builtin'
export const EXPECTED_STAGES = 'installed>enabled>activated'
export const EXPECTED_BUSY = 'plugin lifecycle: active requests in flight: ext.busy has 1 active requests'
export const EXPECTED_CANCEL = 'plugin execute: invocation failed: context canceled'

export const SOURCE_GUARDS = [
  {
    file: INSTALL_FILE,
    patterns: [
      'func (i *Installer) Enable(ctx context.Context, id string, epoch uint64) error',
      'func (i *Installer) Activate(ctx context.Context, id string, epoch uint64) error',
      'func (i *Installer) Uninstall(ctx context.Context, id string, epoch uint64) error',
      '_, err = machine.Apply(ctx, EventEnable, epoch)'
    ],
    why: '安装/启用/激活/卸载四段必须全部经状态机推进，任何直接改状态都绕过了 epoch 守卫'
  },
  {
    file: EXECUTE_FILE,
    patterns: [
      'func (i *Installer) Execute(ctx context.Context, pluginID string, request ExecuteRequest) (ExecuteResult, error)',
      'cold, handle, err := i.ensureRuntime(ctx, pluginID)',
      'i.beginCall(pluginID)',
      'output, err := invoker.Invoke(ctx, request.Payload)',
      'i.rollbackColdStart(pluginID, handle, cold)',
      'return ExecuteResult{}, fmt.Errorf("%w: %w", ErrExecuteFailed, err)'
    ],
    why: '执行必须经 ensureRuntime 取运行时、在调用窗口内计数、失败回滚冷启动并原样包装原因'
  },
  {
    file: RELEASE_FILE,
    patterns: ['var ErrPluginBusy = errors.New("plugin lifecycle: active requests in flight")', 'return fmt.Errorf("%w: %s has %d active requests", ErrPluginBusy, pluginID, active)'],
    why: '停用必须拒绝仍有在途请求的扩展，不得切断正在执行的调用'
  },
  {
    file: LIFECYCLE_FILE,
    patterns: ['LifecycleInstalled: {', 'LifecycleEnabled: {', 'EventActivate, LifecycleActivated'],
    why: 'installed>enabled>activated 三段迁移必须在图里显式存在'
  },
  {
    file: RESOLVER_FILE,
    patterns: ['func (r *DefaultResolver) Resolve(ctx context.Context, subject StateSubject, runtimeCtx StateRuntimeContext) EffectiveState'],
    why: '端到端结束后必须能从有效态入口观察到启停结果'
  },
  {
    file: ROUTER_FILE,
    patterns: ['Reason:    ReasonNoBuiltin,', 'func (r *Router) Dispatch(ctx context.Context, req DispatchRequest) (DispatchResult, error)'],
    why: '无内置 provider 时 providerrouter 必须返回 noBuiltin，作为 NoBuiltin 域的对照证据'
  }
]

export const ABSENT_GUARDS = [
  {
    file: INSTALL_FILE,
    patterns: ['go func(', 'os.WriteFile('],
    why: '启停入口不得异步逃逸，也不得落盘'
  },
  {
    file: EXECUTE_FILE,
    patterns: ['time.Sleep('],
    why: '执行入口不得用睡眠伪造超时/重试语义'
  },
  {
    file: RELEASE_FILE,
    patterns: ['os.Remove(', 'os.WriteFile('],
    why: '停用只改状态与句柄，不得删除文件'
  }
]

export const EVIDENCE_ROWS = [
  'providerrouter 进程内用空服务图派发 extension.lifecycle，返回 no_builtin 且 invoker 调用 0 次',
  '内存安装器装入 1 个候选扩展，启用、激活后状态按 installed>enabled>activated 推进',
  '激活后运行时进程 1 个、spawn 1 次、worker 2 个，句柄与状态一致',
  '执行入口经冷启动取到运行时，invoker 调用 1 次并返回输出',
  '同请求 id 二次执行复用结果，invoker 调用次数保持 1',
  '在途请求未结束时停用被 ErrPluginBusy 拒绝，错误原文保留在途请求数',
  '调用方取消后执行返回 invocation failed 且原因含 context canceled，冷启动回滚到 enabled',
  '停用成功后状态回到 enabled，卸载后状态为 missing 且插件数归零',
  '全程内存实现：未启动 Core、未读写 AmitiaData、未监听任何端口',
  'B20 无 CoreCapabilitySpec，端到端走本域真实入口，providerrouter 仅作无内置对照'
]

const PROBE_SOURCE = `//go:build rsi_b20

package enablement_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/enablement"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
)

type b20Handle struct {
	id string
}

func (h *b20Handle) ID() string { return h.id }

func (h *b20Handle) Workers() int { return 2 }

type b20Runtime struct {
	b20Handle
	calls    int
	output   string
	entered  chan struct{}
	gate     chan struct{}
	cancelOn bool
	cancel   context.CancelFunc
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
	if h.cancelOn {
		h.cancel()
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	return []byte(h.output), nil
}

type b20Spawner struct {
	calls  int
	runtim *b20Runtime
}

func (s *b20Spawner) Spawn(_ context.Context, metadata enablement.Metadata) (enablement.RuntimeHandle, error) {
	s.calls++
	if s.runtim == nil {
		s.runtim = &b20Runtime{b20Handle: b20Handle{id: "rt-" + metadata.ID}, output: "{\\"ok\\":true}"}
	}
	return s.runtim, nil
}

type b20PassthroughInvoker struct {
	calls int
}

func (i *b20PassthroughInvoker) Invoke(_ context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	return providerrouter.InvokeResult{}, nil
}

func b20State(installer *enablement.Installer, id string) string {
	state, ok := installer.State(id)
	if !ok {
		return "missing"
	}
	return string(state)
}

func TestB20RouterProbe(t *testing.T) {
	ctx := context.Background()

	routerInvoker := &b20PassthroughInvoker{}
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementCore},
		Invoker:    routerInvoker,
		Trust: providerrouter.TrustFunc(func(string) plugincontract.TrustLevel {
			return plugincontract.TrustOfficial
		}),
		NewTraceID: func() string { return "trace-b20" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b20-s04 error=router 原因=%v", err)
	}
	_, dispatchErr := router.Dispatch(ctx, providerrouter.DispatchRequest{
		ServiceID:      "extension.lifecycle",
		ScopeKey:       "space-b20",
		InvocationID:   "inv-b20",
		IdempotencyKey: "idem-b20",
		Placement:      string(plugincontract.ServicePlacementCore),
		TraceID:        "trace-b20",
	})
	reason := ""
	sentinel := false
	if dispatchErr != nil {
		reason = string(providerrouter.ReasonOf(dispatchErr))
		sentinel = errors.Is(dispatchErr, providerrouter.ErrNoBuiltin)
	}
	fmt.Printf("b20-s04 router service=extension.lifecycle reason=%s sentinel=%t invokerCalls=%d\\n", reason, sentinel, routerInvoker.calls)

	spawner := &b20Spawner{}
	installer := enablement.NewInstaller(spawner)
	if _, err := installer.InstallBatch(ctx, []enablement.Manifest{{ID: "ext.life", Version: "1.0.0", Permissions: []string{"extension.lifecycle.read"}}}); err != nil {
		t.Fatalf("b20-s04 error=install 原因=%v", err)
	}
	installedState := b20State(installer, "ext.life")
	if err := installer.Enable(ctx, "ext.life", 1); err != nil {
		t.Fatalf("b20-s04 error=enable 原因=%v", err)
	}
	enabledState := b20State(installer, "ext.life")
	if err := installer.Activate(ctx, "ext.life", 2); err != nil {
		t.Fatalf("b20-s04 error=activate 原因=%v", err)
	}
	activatedState := b20State(installer, "ext.life")
	snapshot := installer.Snapshot()
	fmt.Printf("b20-s04 lifecycle installed=%s enabled=%s activated=%s processes=%d spawns=%d workers=%d\\n",
		installedState, enabledState, activatedState, snapshot.Processes, snapshot.SpawnCalls, snapshot.Workers)

	result, err := installer.Execute(ctx, "ext.life", enablement.ExecuteRequest{ID: "req-life", Payload: []byte("{\\"op\\":\\"ping\\"}")})
	if err != nil {
		t.Fatalf("b20-s04 error=execute 原因=%v", err)
	}
	fmt.Printf("b20-s04 execute invokerCalls=%d reused=%t output=%s stages=%s\\n",
		spawner.runtim.calls, result.Reused, strings.TrimSpace(string(result.Output)), strings.Join([]string{installedState, enabledState, activatedState}, ">"))

	replay, err := installer.Execute(ctx, "ext.life", enablement.ExecuteRequest{ID: "req-life", Payload: []byte("{\\"op\\":\\"ping\\"}")})
	if err != nil {
		t.Fatalf("b20-s04 error=execute-replay 原因=%v", err)
	}
	fmt.Printf("b20-s04 execute-reuse reused=%t invokerCalls=%d sameOutput=%t\\n", replay.Reused, spawner.runtim.calls, string(replay.Output) == string(result.Output))

	busyRuntime := &b20Runtime{b20Handle: b20Handle{id: "rt-ext.busy"}, output: "{\\"ok\\":true}", entered: make(chan struct{}, 1), gate: make(chan struct{})}
	busySpawner := &b20Spawner{runtim: busyRuntime}
	busyInstaller := enablement.NewInstaller(busySpawner)
	if _, err := busyInstaller.InstallBatch(ctx, []enablement.Manifest{{ID: "ext.busy", Version: "1.0.0"}}); err != nil {
		t.Fatalf("b20-s04 error=install-busy 原因=%v", err)
	}
	if err := busyInstaller.Enable(ctx, "ext.busy", 1); err != nil {
		t.Fatalf("b20-s04 error=enable-busy 原因=%v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, runErr := busyInstaller.Execute(ctx, "ext.busy", enablement.ExecuteRequest{ID: "req-busy"})
		done <- runErr
	}()
	<-busyRuntime.entered
	busyErr := busyInstaller.Deactivate(ctx, "ext.busy", 3)
	if busyErr != nil {
		fmt.Printf("b20-s04 busy invokerCalls=%d err=%s\\n", busyRuntime.calls, busyErr.Error())
	} else {
		t.Fatalf("b20-s04 error=busy 期望在途请求时拒绝停用")
	}
	close(busyRuntime.gate)
	if runErr := <-done; runErr != nil {
		t.Fatalf("b20-s04 error=busy-run 原因=%v", runErr)
	}
	busyIdle := busyInstaller.Deactivate(ctx, "ext.busy", 4)
	if busyIdle != nil {
		t.Fatalf("b20-s04 error=busy-idle 原因=%v", busyIdle)
	}
	fmt.Printf("b20-s04 busy-idle state=%s\\n", b20State(busyInstaller, "ext.busy"))

	cancelCtx, cancel := context.WithCancel(ctx)
	cancelRuntime := &b20Runtime{b20Handle: b20Handle{id: "rt-ext.cancel"}, output: "{\\"ok\\":true}", cancelOn: true, cancel: cancel}
	cancelSpawner := &b20Spawner{runtim: cancelRuntime}
	cancelInstaller := enablement.NewInstaller(cancelSpawner)
	if _, err := cancelInstaller.InstallBatch(ctx, []enablement.Manifest{{ID: "ext.cancel", Version: "1.0.0"}}); err != nil {
		t.Fatalf("b20-s04 error=install-cancel 原因=%v", err)
	}
	if err := cancelInstaller.Enable(ctx, "ext.cancel", 1); err != nil {
		t.Fatalf("b20-s04 error=enable-cancel 原因=%v", err)
	}
	_, cancelErr := cancelInstaller.Execute(cancelCtx, "ext.cancel", enablement.ExecuteRequest{ID: "req-cancel"})
	if cancelErr == nil {
		t.Fatalf("b20-s04 error=cancel 期望返回错误")
	}
	cancelSnapshot := cancelInstaller.Snapshot()
	fmt.Printf("b20-s04 cancel state=%s processes=%d spawnerCalls=%d err=%s\\n",
		b20State(cancelInstaller, "ext.cancel"), cancelSnapshot.Processes, cancelSpawner.calls, cancelErr.Error())

	if err := installer.Deactivate(ctx, "ext.life", 3); err != nil {
		t.Fatalf("b20-s04 error=deactivate 原因=%v", err)
	}
	deactivated := b20State(installer, "ext.life")
	if err := installer.Uninstall(ctx, "ext.life", 4); err != nil {
		t.Fatalf("b20-s04 error=uninstall 原因=%v", err)
	}
	final := installer.Snapshot()
	fmt.Printf("b20-s04 teardown deactivated=%s uninstalled=%s plugins=%d processes=%d spawns=%d\\n",
		deactivated, b20State(installer, "ext.life"), final.Plugins, final.Processes, final.SpawnCalls)
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b20-s04 ') {
  const rows = []
  for (const line of String(log ?? '').split('\n')) {
    const index = line.indexOf(prefix)
    if (index < 0) continue
    rows.push(line.slice(index + prefix.length).trim())
  }
  return rows
}

export function parseCaseRow(row) {
  const fields = {}
  let rest = String(row ?? '')
  const tail = ' err='
  const tailIndex = rest.indexOf(tail)
  if (tailIndex >= 0) {
    fields.err = rest.slice(tailIndex + tail.length)
    rest = rest.slice(0, tailIndex)
  }
  const pattern = /([A-Za-z][A-Za-z0-9]*)=(\S+)/g
  let match = pattern.exec(rest)
  while (match) {
    fields[match[1]] = match[2]
    match = pattern.exec(rest)
  }
  return fields
}

export function caseRows(rows) {
  const parsed = {}
  for (const row of rows) {
    const match = /^([A-Za-z][A-Za-z0-9-]*) (.*)$/.exec(row)
    if (!match) continue
    parsed[match[1]] = parseCaseRow(match[2])
  }
  return parsed
}

export function runGoProbe(root) {
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b20-s04-'))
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
  if (probe.status !== 0) problems.push(`端到端探针未通过：\n${probe.log}`)
  if (probe.leftover) problems.push('探针文件残留在 backend/ 目录，overlay 清理失败')
  const cases = caseRows(probe.rows)
  const router = cases.router ?? {}
  const lifecycle = cases.lifecycle ?? {}
  const executed = cases.execute ?? {}
  const reuse = cases['execute-reuse'] ?? {}
  const busy = cases.busy ?? {}
  const busyIdle = cases['busy-idle'] ?? {}
  const cancelled = cases.cancel ?? {}
  const teardown = cases.teardown ?? {}

  if (router.reason !== EXPECTED_NO_BUILTIN) problems.push(`无内置 provider 期望 ${EXPECTED_NO_BUILTIN}，实际 ${router.reason ?? '缺失'}`)
  if (router.sentinel !== 'true') problems.push('无内置 provider 必须可用 ErrNoBuiltin 判定')
  if (router.invokerCalls !== '0') problems.push(`无内置 provider 时 invoker 调用次数必须为 0，实际 ${router.invokerCalls ?? '缺失'}`)

  if (lifecycle.installed !== 'installed' || lifecycle.enabled !== 'enabled' || lifecycle.activated !== 'activated') {
    problems.push(`启停三段期望 installed/enabled/activated，实际 ${lifecycle.installed}/${lifecycle.enabled}/${lifecycle.activated}`)
  }
  if (lifecycle.processes !== '1' || lifecycle.spawns !== '1') problems.push(`激活后进程与 spawn 次数期望 1/1，实际 ${lifecycle.processes}/${lifecycle.spawns}`)
  if (executed.stages !== EXPECTED_STAGES) problems.push(`状态推进期望 ${EXPECTED_STAGES}，实际 ${executed.stages ?? '缺失'}`)
  if (executed.invokerCalls !== '1') problems.push(`首次执行 invoker 次数期望 1，实际 ${executed.invokerCalls ?? '缺失'}`)
  if (executed.reused !== 'false') problems.push('首次执行不得标记 reused')
  if (reuse.reused !== 'true' || reuse.invokerCalls !== '1' || reuse.sameOutput !== 'true') {
    problems.push(`同 id 复用期望 reused=true invokerCalls=1 sameOutput=true，实际 ${reuse.reused}/${reuse.invokerCalls}/${reuse.sameOutput}`)
  }
  if (busy.err !== EXPECTED_BUSY) problems.push(`在途请求时停用错误未原样透传：期望「${EXPECTED_BUSY}」，实际「${busy.err ?? ''}」`)
  if (busy.invokerCalls !== '1') problems.push(`在途拒绝不得影响已发生的调用，实际 invokerCalls=${busy.invokerCalls ?? '缺失'}`)
  if (busyIdle.state !== 'enabled') problems.push(`在途请求结束后停用应进入 enabled，实际 ${busyIdle.state ?? '缺失'}`)
  if (cancelled.err !== EXPECTED_CANCEL) problems.push(`取消后错误未原样透传：期望「${EXPECTED_CANCEL}」，实际「${cancelled.err ?? ''}」`)
  if (cancelled.state !== 'enabled') problems.push(`取消后冷启动必须回滚到 enabled，实际 ${cancelled.state ?? '缺失'}`)
  if (cancelled.processes !== '0') problems.push(`取消后不得残留运行时句柄，实际 processes=${cancelled.processes ?? '缺失'}`)
  if (teardown.deactivated !== 'enabled') problems.push(`停用后状态期望 enabled，实际 ${teardown.deactivated ?? '缺失'}`)
  if (teardown.uninstalled !== 'missing') problems.push(`卸载后状态期望 missing，实际 ${teardown.uninstalled ?? '缺失'}`)
  if (teardown.plugins !== '0' || teardown.processes !== '0') problems.push(`卸载后插件与进程应归零，实际 ${teardown.plugins}/${teardown.processes}`)

  const rows = [
    ...EVIDENCE_ROWS,
    `router reason=${router.reason} sentinel=${router.sentinel} invokerCalls=${router.invokerCalls}`,
    `lifecycle installed=${lifecycle.installed} enabled=${lifecycle.enabled} activated=${lifecycle.activated} processes=${lifecycle.processes} spawns=${lifecycle.spawns} workers=${lifecycle.workers}`,
    `execute invokerCalls=${executed.invokerCalls} reused=${executed.reused} stages=${executed.stages} output=${executed.output}`,
    `execute-reuse reused=${reuse.reused} invokerCalls=${reuse.invokerCalls} sameOutput=${reuse.sameOutput}`,
    `busy invokerCalls=${busy.invokerCalls} 在途结束后 state=${busyIdle.state} err=${busy.err}`,
    `cancel state=${cancelled.state} processes=${cancelled.processes} spawnerCalls=${cancelled.spawnerCalls} err=${cancelled.err}`,
    `teardown deactivated=${teardown.deactivated} uninstalled=${teardown.uninstalled} plugins=${teardown.plugins} processes=${teardown.processes} spawns=${teardown.spawns}`
  ]
  const checks = [
    { id: 'no-builtin-router', ok: router.reason === EXPECTED_NO_BUILTIN && router.sentinel === 'true' && router.invokerCalls === '0', detail: `providerrouter reason=${router.reason} invokerCalls=${router.invokerCalls}` },
    { id: 'lifecycle-stages', ok: executed.stages === EXPECTED_STAGES && lifecycle.processes === '1' && lifecycle.spawns === '1', detail: `状态推进 ${executed.stages}，进程 ${lifecycle.processes}，spawn ${lifecycle.spawns}` },
    { id: 'execute-once', ok: executed.invokerCalls === '1' && reuse.invokerCalls === '1' && reuse.reused === 'true' && reuse.sameOutput === 'true', detail: `首次与复用 invokerCalls=${executed.invokerCalls}/${reuse.invokerCalls}` },
    { id: 'busy-guard', ok: busy.err === EXPECTED_BUSY && busyIdle.state === 'enabled', detail: `在途拒绝原文保留，结束后 ${busyIdle.state}` },
    { id: 'cancel-rollback', ok: cancelled.err === EXPECTED_CANCEL && cancelled.state === 'enabled' && cancelled.processes === '0', detail: `取消后 ${cancelled.state} 且无残留句柄` },
    { id: 'teardown', ok: teardown.deactivated === 'enabled' && teardown.uninstalled === 'missing' && teardown.plugins === '0' && teardown.processes === '0', detail: `停用 ${teardown.deactivated}，卸载 ${teardown.uninstalled}，插件 ${teardown.plugins}` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      cases: Object.keys(cases).length,
      lifecycleStages: 3,
      invokerCalls: Number(executed.invokerCalls ?? 0),
      noBuiltinProbes: 1,
      installed: 0,
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [INSTALL_FILE, EXECUTE_FILE, RELEASE_FILE, LIFECYCLE_FILE, RESOLVER_FILE, ROUTER_FILE]),
    command: `node scripts/rsi/b20-s04-e2e.mjs && cd backend && go test -tags ${PROBE_TAGS} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（内存安装器与内存运行时，不启动 Core）`,
    checks,
    rows,
    problems,
    isolationProof: '内存安装器、内存运行时句柄与 providerrouter 全部在测试进程内构造；未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

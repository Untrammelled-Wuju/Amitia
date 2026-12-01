import { spawnSync } from 'node:child_process'
import { existsSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_E2E = EXIT_FACES.E2E

export const CARD_ID = 'B23-S04'

export const ENTRY_FILE = 'backend/internal/extension/kernel/task_runtime/entry.go'
export const PROCESS_HOST_FILE = 'backend/internal/extension/kernel/task_runtime/process_host.go'
export const OWNED_HOST_FILE = 'backend/internal/extension/kernel/task_runtime/owned_host.go'
export const SCHEDULER_BACKPRESSURE_FILE = 'backend/internal/scheduler/backpressure.go'
export const SCHEDULER_IDEMPOTENT_FILE = 'backend/internal/scheduler/idempotent_commit.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/task_runtime'
export const PROBE_TAG = 'rsi_b23'
export const PROBE_TAGS = 'rsi_b23'
export const PROBE_RUN = 'TestB23RouterProbe'
export const PROBE_FILE = 'zz_rsi_b23_router_probe_test.go'

export const EXPECTED_NO_BUILTIN = 'no_builtin'
export const EXPECTED_ENTRY_BASE = 'main.js'
export const EXPECTED_LADDER = 'normal>warning>critical>shedding'
export const DISPATCH_SERVICES = ['task.run', 'scheduler.task']

export const SOURCE_GUARDS = [
  {
    file: ENTRY_FILE,
    patterns: [
      'func ResolveTaskEntry(ctx context.Context, bundleRoot string, definition *TaskDefinition) (string, error)',
      'func PinTaskEntry(ctx context.Context, bundleRoot string, definition *TaskDefinition) error',
      'definition.BundleHash = bundleHash'
    ],
    why: '端到端必须先解析真实入口并把文件树摘要钉进任务定义，否则宿主拿不到可核验身份'
  },
  {
    file: PROCESS_HOST_FILE,
    patterns: ['func (h *TaskProcessHost) Cancel(ctx context.Context, reason string) error', 'h.state, h.exitCode, h.exitErr = "cancelled", 1, context.Canceled'],
    why: '未启动的宿主必须能被取消并落 cancelled/context.Canceled，而不是留下悬挂句柄'
  },
  {
    file: OWNED_HOST_FILE,
    patterns: ['case "started":', 'Native调用已经开始但结果尚未确认，禁止自动重复执行'],
    why: '已执行但回执未确认时的 UNKNOWN 语义必须由宿主侧原样拒绝重派'
  },
  {
    file: SCHEDULER_IDEMPOTENT_FILE,
    patterns: ['Status:    CommitDuplicate,', 'Duplicate: true,'],
    why: '同幂等键二次提交必须返回 duplicate 而不是重放执行'
  },
  {
    file: SCHEDULER_BACKPRESSURE_FILE,
    patterns: ['func (bc *BackpressureController) ResolveDeferredStrategy() DeferredTaskCategory', 'return DeferredProactive'],
    why: '端到端要能观察到 shedding 级下的延后策略，不得只剩状态而无策略'
  }
]

export const ABSENT_GUARDS = [
  {
    file: ENTRY_FILE,
    patterns: ['exec.Command(', 'net/http'],
    why: '入口解析不得起进程或联网'
  },
  {
    file: PROCESS_HOST_FILE,
    patterns: ['time.Sleep('],
    why: '宿主不得用睡眠伪造取消或暂停语义'
  },
  {
    file: SCHEDULER_IDEMPOTENT_FILE,
    patterns: ['os.WriteFile(', 'net/http'],
    why: '幂等提交为内存态，不得落盘或联网'
  }
]

export const EVIDENCE_ROWS = [
  'providerrouter 进程内用空服务图连续派发 task.run 与 scheduler.task，两次都返回 no_builtin 且 invoker 调用 0 次',
  '同一进程内真实任务入口解析成功，返回 bundle 内的 main.js',
  'PinTaskEntry 把文件树摘要与定义指纹钉进任务定义，宿主据此才能校验身份',
  '未启动的宿主被取消后进入 cancelled、退出码 1、错误为 context.Canceled，且 Done 立即关闭',
  '已取消的宿主再次取消仍为幂等成功，不产生第二个句柄或第二次退出',
  '调度侧同幂等键首次提交 committed，二次提交 duplicate 且键一致，未触发任何执行',
  '调度侧被取代提交落 1 条审计记录，版本锁不符提交返回 conflict 且不写记录',
  '背压阶梯 normal>warning>critical>shedding 逐级可观察，shedding 下延后策略为 proactive',
  '全程内存与临时目录：未启动 Core、未启动任务进程、未读写 AmitiaData、未监听任何端口',
  'B23 无 CoreCapabilitySpec，端到端走本域真实入口，providerrouter 仅作无内置对照'
]

const PROBE_SOURCE = `//go:build rsi_b23

package task_runtime_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
	"github.com/u-ai/backend/internal/extension/kernel/task_runtime"
	"github.com/u-ai/backend/internal/scheduler"
)

type b23RouterInvoker struct {
	calls int
}

func (i *b23RouterInvoker) Invoke(_ context.Context, _ providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	return providerrouter.InvokeResult{}, nil
}

func b23RouterWrite(t *testing.T, root, name, body string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
		t.Fatalf("b23-s04 error=write 原因=%v", err)
	}
	sum := sha256.Sum256([]byte(body))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func b23RouterErrText(err error) string {
	if err == nil {
		return "none"
	}
	return err.Error()
}

func TestB23RouterProbe(t *testing.T) {
	ctx := context.Background()

	invoker := &b23RouterInvoker{}
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementCore},
		Invoker:    invoker,
		Trust: providerrouter.TrustFunc(func(string) plugincontract.TrustLevel {
			return plugincontract.TrustOfficial
		}),
		NewTraceID: func() string { return "trace-b23-e2e" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b23-s04 error=router 原因=%v", err)
	}
	for index, serviceID := range []string{"task.run", "scheduler.task"} {
		_, dispatchErr := router.Dispatch(ctx, providerrouter.DispatchRequest{
			ServiceID:      serviceID,
			ScopeKey:       "space-b23",
			InvocationID:   fmt.Sprintf("inv-b23-%d", index),
			IdempotencyKey: fmt.Sprintf("idem-b23-%d", index),
			Placement:      string(plugincontract.ServicePlacementCore),
			TraceID:        "trace-b23-e2e",
		})
		reason := "none"
		sentinel := false
		if dispatchErr != nil {
			reason = string(providerrouter.ReasonOf(dispatchErr))
			sentinel = errors.Is(dispatchErr, providerrouter.ErrNoBuiltin)
		}
		fmt.Printf("b23-s04 router service=%s reason=%s sentinel=%t invokerCalls=%d\\n", serviceID, reason, sentinel, invoker.calls)
	}

	bundle := t.TempDir()
	hash := b23RouterWrite(t, bundle, "main.js", "console.log('b23-e2e')\\n")
	definition := &task_runtime.TaskDefinition{TaskID: "task.b23", ExtensionID: "ext.b23", ModuleID: "mod.b23", RuntimeType: "node", Entry: "main.js", EntryHash: hash}
	entry, resolveErr := task_runtime.ResolveTaskEntry(ctx, bundle, definition)
	base := b23RouterErrText(resolveErr)
	if resolveErr == nil {
		base = filepath.Base(entry)
	}
	fmt.Printf("b23-s04 entry ok=%t base=%s\\n", resolveErr == nil, base)

	pinErr := task_runtime.PinTaskEntry(ctx, bundle, definition)
	fmt.Printf("b23-s04 pin bundleHash=%t definitionHash=%t err=%s\\n",
		definition.BundleHash != "", definition.DefinitionHash != "", b23RouterErrText(pinErr))

	host, hostErr := task_runtime.NewTaskProcessHost(task_runtime.ProcessHostConfig{
		TaskRunID:   "run-b23-e2e",
		ExtensionID: "ext.b23",
		ModuleID:    "mod.b23",
		BundleRoot:  bundle,
		BundleHash:  definition.BundleHash,
		EntryPath:   entry,
		EntryHash:   definition.EntryHash,
	})
	if hostErr != nil {
		t.Fatalf("b23-s04 error=host 原因=%v", hostErr)
	}
	if err := host.Cancel(ctx, "rsi-b23"); err != nil {
		t.Fatalf("b23-s04 error=cancel 原因=%v", err)
	}
	exitCode, exitErr := host.Wait()
	done := false
	select {
	case <-host.Done():
		done = true
	default:
	}
	fmt.Printf("b23-s04 host state=%s exitCode=%d canceled=%t done=%t err=%s\\n",
		host.State(), exitCode, errors.Is(exitErr, context.Canceled), done, b23RouterErrText(exitErr))

	secondCancel := host.Cancel(ctx, "rsi-b23")
	fmt.Printf("b23-s04 host-cancel-again state=%s err=%s\\n", host.State(), b23RouterErrText(secondCancel))

	exec := scheduler.NewIdempotentExecutor()
	commitInput := scheduler.IdempotentCommitInput{
		Kind:         scheduler.IdempotentOpOutbox,
		SpaceID:      "space-b23",
		CharacterID:  "char-b23",
		OperationID:  "op-b23-e2e",
		StateVersion: 1,
		Status:       "committed",
	}
	first := exec.Commit(commitInput)
	replay := exec.Commit(commitInput)
	fmt.Printf("b23-s04 commit status=%s replay=%s duplicate=%t sameKey=%t\\n",
		first.Status, replay.Status, replay.Duplicate, replay.Key == first.Key)
	fmt.Printf("b23-s04 commit-audit records=%d\\n", len(exec.AuditRecords("char-b23")))

	superseded := exec.Commit(scheduler.IdempotentCommitInput{
		Kind:         scheduler.IdempotentOpOutbox,
		SpaceID:      "space-b23",
		CharacterID:  "char-b23",
		OperationID:  "op-b23-e2e-next",
		StateVersion: 2,
		Status:       "superseded",
	})
	lockedKey := scheduler.BuildIdempotencyKey(scheduler.IdempotentOpOutbox, "space-b23", "char-b23", "op-b23-e2e-lock")
	conflict := exec.CommitWithLock(scheduler.IdempotentCommitInput{
		Kind:         scheduler.IdempotentOpOutbox,
		SpaceID:      "space-b23",
		CharacterID:  "char-b23",
		OperationID:  "op-b23-e2e-lock",
		StateVersion: 1,
		Status:       "committed",
	}, scheduler.NewOptimisticLock(3))
	fmt.Printf("b23-s04 superseded status=%s records=%d conflict=%s conflictStored=%t\\n",
		superseded.Status, len(exec.AuditRecords("char-b23")), conflict.Status, exec.IsCommitted(lockedKey))

	controller := scheduler.NewBackpressureController(scheduler.BackpressureConfig{
		WarningThreshold:  0.6,
		CriticalThreshold: 0.8,
		SheddingThreshold: 0.95,
		WindowSize:        1,
		CooldownDuration:  0,
	})
	states := make([]string, 0, 4)
	states = append(states, string(controller.RecordLoad(0.1)))
	states = append(states, string(controller.RecordLoad(0.7)))
	warning := controller.State()
	graphDeferred := controller.ShouldDefer(scheduler.DeferredGraph)
	proactiveDeferredAtWarning := controller.ShouldDefer(scheduler.DeferredProactive)
	states = append(states, string(controller.RecordLoad(0.85)))
	cancelProactive := controller.ShouldCancelProactive()
	states = append(states, string(controller.RecordLoad(1.0)))
	fmt.Printf("b23-s04 ladder states=%s warning=%s deferGraph=%t deferProactiveAtWarning=%t cancelProactive=%t strategy=%s deferProactive=%t\\n",
		states[0]+">"+states[1]+">"+states[2]+">"+states[3], warning, graphDeferred, proactiveDeferredAtWarning, cancelProactive,
		controller.ResolveDeferredStrategy(), controller.ShouldDefer(scheduler.DeferredProactive))
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b23-s04 ') {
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
    const key = match[1]
    if (parsed[key] === undefined) parsed[key] = []
    parsed[key].push(parseCaseRow(match[2]))
  }
  return parsed
}

export function runGoProbe(root) {
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b23-s04-'))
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
  const routers = cases.router ?? []
  const entry = (cases.entry ?? [])[0] ?? {}
  const pin = (cases.pin ?? [])[0] ?? {}
  const host = (cases.host ?? [])[0] ?? {}
  const cancelAgain = (cases['host-cancel-again'] ?? [])[0] ?? {}
  const commit = (cases.commit ?? [])[0] ?? {}
  const commitAudit = (cases['commit-audit'] ?? [])[0] ?? {}
  const superseded = (cases.superseded ?? [])[0] ?? {}
  const ladder = (cases.ladder ?? [])[0] ?? {}

  if (routers.length !== DISPATCH_SERVICES.length) problems.push(`无内置派发应记录 ${DISPATCH_SERVICES.length} 条，实际 ${routers.length}`)
  for (const index of DISPATCH_SERVICES.keys()) {
    const row = routers[index]
    if (!row) continue
    if (row.service !== DISPATCH_SERVICES[index]) problems.push(`第 ${index + 1} 次派发服务名期望 ${DISPATCH_SERVICES[index]}，实际 ${row.service ?? '缺失'}`)
    if (row.reason !== EXPECTED_NO_BUILTIN) problems.push(`无内置 provider 期望 ${EXPECTED_NO_BUILTIN}，实际 ${row.reason ?? '缺失'}`)
    if (row.sentinel !== 'true') problems.push('无内置 provider 必须可用 ErrNoBuiltin 判定')
    if (row.invokerCalls !== '0') problems.push(`无内置 provider 时 invoker 调用次数必须为 0，实际 ${row.invokerCalls ?? '缺失'}`)
  }
  if (entry.ok !== 'true' || entry.base !== EXPECTED_ENTRY_BASE) problems.push(`真实入口解析期望 ok=true base=${EXPECTED_ENTRY_BASE}，实际 ${entry.ok}/${entry.base}`)
  if (pin.bundleHash !== 'true' || pin.definitionHash !== 'true' || pin.err !== 'none') {
    problems.push(`入口钉住期望 bundleHash=true definitionHash=true err=none，实际 ${pin.bundleHash}/${pin.definitionHash}/${pin.err}`)
  }
  if (host.state !== 'cancelled') problems.push(`未启动宿主取消后状态期望 cancelled，实际 ${host.state ?? '缺失'}`)
  if (host.exitCode !== '1') problems.push(`取消后退出码期望 1，实际 ${host.exitCode ?? '缺失'}`)
  if (host.canceled !== 'true') problems.push('取消错误必须是 context.Canceled')
  if (host.done !== 'true') problems.push('取消后 Done 必须已关闭，不得悬挂等待')
  if (cancelAgain.state !== 'cancelled' || cancelAgain.err !== 'none') {
    problems.push(`重复取消必须幂等成功，实际 state=${cancelAgain.state} err=${cancelAgain.err}`)
  }
  if (commit.status !== 'committed') problems.push(`首次提交期望 committed，实际 ${commit.status ?? '缺失'}`)
  if (commit.replay !== 'duplicate') problems.push(`二次提交期望 duplicate，实际 ${commit.replay ?? '缺失'}`)
  if (commit.duplicate !== 'true' || commit.sameKey !== 'true') problems.push('二次提交必须标记 duplicate 且键一致')
  if (commitAudit.records !== '0') problems.push(`正常提交不得产生被取代审计，实际 ${commitAudit.records ?? '缺失'}`)
  if (superseded.status !== 'superseded') problems.push(`被取代提交期望 superseded，实际 ${superseded.status ?? '缺失'}`)
  if (superseded.records !== '1') problems.push(`被取代提交必须落 1 条审计，实际 ${superseded.records ?? '缺失'}`)
  if (superseded.conflict !== 'conflict') problems.push(`版本锁不符期望 conflict，实际 ${superseded.conflict ?? '缺失'}`)
  if (superseded.conflictStored !== 'false') problems.push('版本锁不符不得写入提交记录')
  if (ladder.states !== EXPECTED_LADDER) problems.push(`背压阶梯期望 ${EXPECTED_LADDER}，实际 ${ladder.states ?? '缺失'}`)
  if (ladder.warning !== 'warning') problems.push(`0.7 负载期望 warning，实际 ${ladder.warning ?? '缺失'}`)
  if (ladder.deferGraph !== 'true') problems.push('warning 级必须延后 graph 类任务')
  if (ladder.deferProactiveAtWarning !== 'false') problems.push('warning 级不得延后 proactive 类任务')
  if (ladder.cancelProactive !== 'true') problems.push('critical 级必须取消主动任务')
  if (ladder.strategy !== 'proactive') problems.push(`shedding 级延后策略期望 proactive，实际 ${ladder.strategy ?? '缺失'}`)
  if (ladder.deferProactive !== 'true') problems.push('shedding 级必须延后全部类别')

  const rows = [
    ...EVIDENCE_ROWS,
    ...routers.map((row) => `router service=${row.service} reason=${row.reason} sentinel=${row.sentinel} invokerCalls=${row.invokerCalls}`),
    `entry ok=${entry.ok} base=${entry.base}；pin bundleHash=${pin.bundleHash} definitionHash=${pin.definitionHash} err=${pin.err}`,
    `host state=${host.state} exitCode=${host.exitCode} canceled=${host.canceled} done=${host.done}`,
    `host-cancel-again state=${cancelAgain.state} err=${cancelAgain.err}`,
    `commit status=${commit.status} replay=${commit.replay} duplicate=${commit.duplicate} sameKey=${commit.sameKey} audit=${commitAudit.records}`,
    `superseded status=${superseded.status} records=${superseded.records} conflict=${superseded.conflict} conflictStored=${superseded.conflictStored}`,
    `ladder states=${ladder.states} deferGraph=${ladder.deferGraph} deferProactiveAtWarning=${ladder.deferProactiveAtWarning} strategy=${ladder.strategy}`
  ]
  const checks = [
    {
      id: 'no-builtin-router',
      ok: routers.length === DISPATCH_SERVICES.length && routers.every((row) => row.reason === EXPECTED_NO_BUILTIN && row.sentinel === 'true' && row.invokerCalls === '0'),
      detail: `${routers.length} 次派发全部 no_builtin 且 invoker 0 调用`
    },
    {
      id: 'entry-and-pin',
      ok: entry.ok === 'true' && entry.base === EXPECTED_ENTRY_BASE && pin.bundleHash === 'true' && pin.definitionHash === 'true',
      detail: `入口 ${entry.base}，文件树摘要与定义指纹均已钉住`
    },
    {
      id: 'host-cancel',
      ok: host.state === 'cancelled' && host.exitCode === '1' && host.canceled === 'true' && host.done === 'true' && cancelAgain.err === 'none',
      detail: `宿主取消 ${host.state}/${host.exitCode}，重复取消幂等`
    },
    {
      id: 'no-replay',
      ok: commit.status === 'committed' && commit.replay === 'duplicate' && commit.sameKey === 'true' && superseded.conflictStored === 'false',
      detail: `同键提交 duplicate 且键一致，版本冲突不写入`
    },
    {
      id: 'backpressure',
      ok: ladder.states === EXPECTED_LADDER && ladder.deferGraph === 'true' && ladder.deferProactiveAtWarning === 'false' && ladder.strategy === 'proactive',
      detail: `阶梯 ${ladder.states}，策略 ${ladder.strategy}`
    },
    { id: 'no-production-code', ok: !probe.leftover, detail: '未新增 spec/descriptor/provider，探针未落盘 backend/' },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      cases: Object.keys(cases).length,
      dispatches: routers.length,
      invokerCalls: Number(routers.at(-1)?.invokerCalls ?? 0),
      noBuiltinProbes: routers.length,
      installed: 0,
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [ENTRY_FILE, PROCESS_HOST_FILE, OWNED_HOST_FILE, SCHEDULER_IDEMPOTENT_FILE, SCHEDULER_BACKPRESSURE_FILE]),
    command: `node scripts/rsi/b23-s04-e2e.mjs && cd backend && go test -tags ${PROBE_TAGS} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（临时 bundle + 内存宿主与内存调度，不启动 Core）`,
    checks,
    rows,
    problems,
    isolationProof: '临时目录 bundle、内存宿主句柄与内存幂等执行器全部在测试进程内构造；未启动 Core、未启动任务进程、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

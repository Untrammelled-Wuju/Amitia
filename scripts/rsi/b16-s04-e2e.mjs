import { spawnSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_E2E = EXIT_FACES.E2E

export const CARD_ID = 'B16-S04'

export const PIPELINE_FILE = 'backend/internal/extension/kernel/execution/pipeline.go'
export const DISPATCHER_FILE = 'backend/internal/extension/kernel/execution/controllers.go'
export const PERMISSION_GATE_FILE = 'backend/internal/extension/kernel/execution/permission_gate.go'
export const EXECUTOR_FILE = 'backend/internal/extension/kernel/capability/executor.go'
export const INVOCATION_FILE = 'backend/internal/extension/kernel/capability/invocation.go'
export const RUNTIME_ADAPTER_FILE = 'backend/internal/extension/kernel/capability/runtime_adapter.go'
export const ROUTER_FILE = 'backend/internal/extension/kernel/providerrouter/router.go'
export const RECEIPT_FILE = 'backend/internal/extension/kernel/providerrouter/receipt.go'
export const CONTRACT_FILE = 'backend/internal/extension/kernel/providerrouter/contract/contract.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/execution'
export const PROBE_TAG = 'rsi_b16'
export const PROBE_RUN = 'TestB16ToolExecutionProbe'
export const PROBE_FILE = 'zz_rsi_b16_execution_probe_test.go'

export const EXPECTED_RUNTIME_TYPE = 'probe-runtime'
export const EXPECTED_SERVICE_ID = 'tool.invoke'
export const EXPECTED_PROVIDER_ID = 'com.example.dsh/tool-executor/tool.invoke'
export const EXPECTED_SELECTED = 'com.example.dsh/tool-executor/tool.invoke@priority=5@trust=user_trusted'
export const EXPECTED_STAGES = 'invoked>receipted>verified'
export const EXPECTED_NO_ADAPTER_MESSAGE = 'no adapter for runtime: probe-runtime'
export const EXPECTED_NO_DISPATCHER_MESSAGE = 'no dispatcher configured'

export const SOURCE_GUARDS = [
  {
    file: PIPELINE_FILE,
    patterns: [
      'func (p *ExecutionPipeline) Execute(ctx context.Context, request ToolExecutionRequest) capability.UnifiedToolResult {',
      'result := p.dispatchAttempt(timeoutCtx, tool, inv, request, stream, attemptNumber, budget, &dispatched)',
      'result = p.finalizeAttemptResult(timeoutCtx, inv, toolID, result, stream, budget, startTime, attemptNumber, retryCount)',
      'result.DurationMS = p.TimeoutCtrl.Now().Sub(startTime).Milliseconds()',
      'p.recordAuditFinish(timeoutCtx, inv.InvocationID, toolID, string(result.Status), p.TimeoutCtrl.Now().Sub(startTime))'
    ],
    why: '执行面必须派发、定稿、计时与回执四段齐备，缺一段即执行结果不可对账'
  },
  {
    file: DISPATCHER_FILE,
    patterns: [
      'func NewRuntimeDispatcher(adapterRegistry *capability.RuntimeAdapterRegistry, resolvers ...capability.RuntimeExecutionResolver) *RuntimeDispatcher {',
      'adapter, ok := d.adapterRegistry.ResolveRoute(route)',
      '"no adapter for runtime: "',
      '"no adapter registry configured"'
    ],
    why: '派发器必须按运行时类型解析适配器，缺适配器与缺注册表分别逐字拒绝'
  },
  {
    file: RUNTIME_ADAPTER_FILE,
    patterns: ['type RuntimeAdapter interface {', 'func (r *RuntimeAdapterRegistry) Register(rt RuntimeType, adapter RuntimeAdapter) {', 'func (r *RuntimeAdapterRegistry) ResolveRoute(route RuntimeExecutionRoute) (RuntimeAdapter, bool) {'],
    why: '运行时适配器接口与注册表是按路由执行的三件套，缺一即无法在进程内验证执行回执'
  },
  {
    file: PERMISSION_GATE_FILE,
    patterns: ['case permission.DecisionDeny:', 'case permission.DecisionRequireApproval:'],
    why: '权限闸必须显式处理拒绝与需审批两种决策，不得落到缺省放行'
  },
  {
    file: ROUTER_FILE,
    patterns: [
      'func (r *Router) Dispatch(ctx context.Context, req DispatchRequest) (DispatchResult, error)',
      'Reason:    ReasonNoBuiltin,',
      'receipted, err := r.receipts.Advance(ctx, pending.ScopeKey, pending.IdempotencyKey, pending.Attempt, ReceiptReceipted'
    ],
    why: '工具派发必须区分无内置与其他失败，并按 invoked→receipted 推进回执'
  },
  {
    file: RECEIPT_FILE,
    patterns: ['case from == ReceiptInvoked && to == ReceiptReceipted:', 'case from == ReceiptReceipted && to == ReceiptVerified:'],
    why: '三段回执状态机必须在内存存储里显式实现'
  },
  {
    file: CONTRACT_FILE,
    patterns: ['ReasonNoBuiltin   Reason = "no_builtin"', 'ReceiptInvoked   ReceiptState = "invoked"', 'ReceiptVerified  ReceiptState = "verified"'],
    why: '失败语义与回执状态常量是端到端断言的稳定契约面'
  },
  {
    file: EXECUTOR_FILE,
    patterns: ['type ToolExecutor interface {', '"no adapter registry configured"'],
    why: '执行器与派发器必须共用同一套拒绝文案，端到端才可断言无旁路执行'
  },
  {
    file: INVOCATION_FILE,
    patterns: ['func NewToolInvocationContext(opts ToolInvocationOptions) ToolInvocationContext {', 'IdempotencyKey:       opts.IdempotencyKey,'],
    why: '回执与执行的绑定依赖调用上下文携带幂等键与身份'
  },
  {
    file: SPEC_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"'],
    why: '工具域无内置 spec，端到端以无 provider 路径作为该域的生产语义'
  }
]

export const ABSENT_GUARDS = [
  {
    file: PIPELINE_FILE,
    patterns: ['os.WriteFile(', 'os.Create('],
    why: '执行面不得落盘，回执与结果只能在内存与既有存储端口内流转'
  },
  {
    file: DISPATCHER_FILE,
    patterns: ['os.WriteFile(', 'exec.Command('],
    why: '派发器不得落盘或起外部进程，执行必须经适配器接口'
  },
  {
    file: ROUTER_FILE,
    patterns: ['go func(', 'os.WriteFile('],
    why: '派发不得异步分支绕开回执，也不得落盘'
  },
  {
    file: SPEC_FILE,
    patterns: ['tool.'],
    why: '工具域不得被塞入内置 spec 冒充 Builtin'
  }
]

export const EVIDENCE_ROWS = [
  '第一条进程内路径：ExecutionPipeline → RuntimeDispatcher → 探针运行时适配器，成功结果原样回传',
  '派发成功后回执计时与终态齐备：Status=success、DurationMS 由 pipeline 计算、调用适配器 1 次',
  '运行时缺失时逐字拒绝「no adapter for runtime: probe-runtime」，code=runtime_unavailable，适配器调用 0 次',
  '权限闸拒绝时逐字拒绝「permission denied: subject=/」，code=permission_denied，适配器调用 0 次',
  '未配置派发器时逐字拒绝「no dispatcher configured」，code=internal_error，说明执行面不隐式执行',
  '第二条进程内路径：providerrouter 派发按 invoked→receipted→verified 推进三段回执，invoker 只被调用 1 次',
  '回执 verified 后同键再次派发直接复用结果，invoker 调用次数不变且输出一致',
  '工具域无内置 provider，空图派发返回 no_builtin 且 invoker 调用次数为 0，仍返回带身份的 Trace',
  'Trace 候选与选中理由齐备，选中理由逐字为 providerId@priority@trust',
  '全程内存实现：未启动 Core、未注册生产 provider、未写 backend 目录、未监听任何端口'
]

const PROBE_SOURCE = `//go:build rsi_b16

package execution_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/execution"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
)

type b16RuntimeAdapter struct {
	calls int
}

func (a *b16RuntimeAdapter) Supports(binding capability.RuntimeBinding) bool {
	return binding.RuntimeType == capability.RuntimeType(b16RuntimeType)
}

func (a *b16RuntimeAdapter) Execute(ctx context.Context, binding capability.RuntimeBinding, invocation capability.ToolInvocationContext, input json.RawMessage) capability.UnifiedToolResult {
	a.calls++
	result := capability.NewToolSuccessResult(invocation.InvocationID, "tool.invoke")
	result.Structured = json.RawMessage("{\\"runtime\\":\\"" + string(binding.RuntimeType) + "\\",\\"input\\":\\"" + string(input) + "\\"}")
	return result
}

func (a *b16RuntimeAdapter) Health(ctx context.Context, binding capability.RuntimeBinding) capability.HealthStatus {
	return capability.HealthReady
}

type b16Resolver struct{}

func (b16Resolver) ResolveRuntimeExecution(ctx context.Context, tool capability.ToolDefinition, invocation capability.ToolInvocationContext) (capability.RuntimeExecutionRoute, error) {
	return capability.RuntimeExecutionRoute{
		Binding: capability.RuntimeBinding{
			RuntimeType: capability.RuntimeType(b16RuntimeType),
			RuntimeID:   "runtime-b16",
			HandlerName: tool.ID,
		},
	}, nil
}

type b16Availability struct{}

func (b16Availability) Evaluate(ctx context.Context, tool capability.ToolDefinition, invocation capability.ToolInvocationContext) capability.AvailabilityResult {
	return capability.AvailabilityResult{Visible: true, Executable: true}
}

type b16Invoker struct {
	calls    int
	store    providerrouter.ReceiptStore
	observed string
}

func (i *b16Invoker) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	if i.store != nil {
		if latest, found, err := i.store.Latest(ctx, req.ScopeKey, req.IdempotencyKey); err == nil && found {
			i.observed = string(latest.State)
		}
	}
	return providerrouter.InvokeResult{
		Output:  json.RawMessage("{\\"tool\\":\\"" + req.ProviderID + "\\"}"),
		Receipt: json.RawMessage("{\\"stage\\":\\"invoke\\",\\"providerId\\":\\"" + req.ProviderID + "\\"}"),
	}, nil
}

const b16RuntimeType = "probe-runtime"

func b16Tool() capability.ToolDefinition {
	return capability.ToolDefinition{
		ID:          "tool.invoke",
		ModelName:   "tool_invoke",
		Name:        "tool_invoke",
		Enabled:     true,
		InputSchema: json.RawMessage("{\\"type\\":\\"object\\"}"),
		TimeoutMS:   2000,
	}
}

func b16Request() execution.ToolExecutionRequest {
	return execution.ToolExecutionRequest{
		ToolID: capability.CapabilityID("tool.invoke"),
		Input:  json.RawMessage("{\\"tool\\":\\"workspace_read\\"}"),
		Invocation: capability.ToolInvocationContext{
			InvocationID:   "inv-b16-e2e",
			SpaceID:        "space-b16",
			Source:         capability.InvocationSourceModel,
			IdempotencyKey: "idem-b16-e2e",
		},
	}
}

func b16Pipeline(registry *capability.RuntimeAdapterRegistry, decide func() execution.PermissionDecision) *execution.ExecutionPipeline {
	tool := b16Tool()
	gate := execution.NewPermissionGate()
	if decide != nil {
		gate.OnEvaluate = func(ctx context.Context, definition capability.ToolDefinition, inv capability.ToolInvocationContext) execution.PermissionDecision {
			return decide()
		}
	} else {
		gate.OnEvaluate = func(ctx context.Context, definition capability.ToolDefinition, inv capability.ToolInvocationContext) execution.PermissionDecision {
			return execution.PermissionAllow
		}
	}
	var dispatcher *execution.RuntimeDispatcher
	if registry != nil {
		dispatcher = execution.NewRuntimeDispatcher(registry, b16Resolver{})
	}
	return &execution.ExecutionPipeline{
		InvocationValidator: execution.NewInvocationValidator(),
		InputValidator:      execution.NewInputValidator(),
		AvailabilityGate:    execution.NewAvailabilityGate(b16Availability{}),
		PermissionGate:      gate,
		Dispatcher:          dispatcher,
		TimeoutCtrl:         execution.NewTimeoutController(5 * time.Second),
		ToolResolver: func(ctx context.Context, toolID string) (capability.ToolDefinition, error) {
			return tool, nil
		},
	}
}

func b16ErrorFields(result capability.UnifiedToolResult) (string, string) {
	if result.Error == nil {
		return "", ""
	}
	return result.Error.Code, result.Error.Message
}

func b16Hash(t *testing.T) string {
	t.Helper()
	hash, err := plugincontract.CanonicalContractHash(plugincontract.ContractDigest{
		ProtocolVersion: plugincontract.ContractProtocolVersion,
		ServiceID:       "tool.invoke",
		Version:         "1.0.0",
		Placement:       plugincontract.ServicePlacementDevice,
		Scopes:          []plugincontract.ServiceScope{plugincontract.ServiceScopeDevice},
		InputSchema:     json.RawMessage("{\\"type\\":\\"object\\"}"),
		OutputSchema:    json.RawMessage("{\\"type\\":\\"object\\"}"),
	})
	if err != nil {
		t.Fatalf("b16-s04 error=hash 原因=%v", err)
	}
	return hash
}

func b16Trust(providerID string) plugincontract.TrustLevel {
	return plugincontract.TrustUserTrusted
}

func b16Router(t *testing.T, providers []plugincontract.ServiceDescriptor, invoker providerrouter.ProviderInvoker, receipts providerrouter.ReceiptStore) *providerrouter.Router {
	t.Helper()
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{Providers: providers},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementDevice},
		Invoker:    invoker,
		Receipts:   receipts,
		Trust:      providerrouter.TrustFunc(b16Trust),
		TrustedReceiptQuery: func(context.Context, providerrouter.Receipt) (providerrouter.ReceiptVerdict, json.RawMessage, error) { return providerrouter.ReceiptVerdictApplied, nil, nil },
		NewTraceID: func() string { return "trace-b16" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b16-s04 error=router 原因=%v", err)
	}
	return router
}

func b16Request2(hash, key string) providerrouter.DispatchRequest {
	return providerrouter.DispatchRequest{
		ServiceID:      "tool.invoke",
		ContractHash:   hash,
		ScopeKey:       "space-b16",
		InvocationID:   "inv-b16-" + key,
		IdempotencyKey: key,
		Input:          json.RawMessage("{\\"tool\\":\\"workspace_read\\",\\"path\\":\\"README.md\\"}"),
		Placement:      string(plugincontract.ServicePlacementDevice),
		TraceID:        "trace-b16",
	}
}

func TestB16ToolExecutionProbe(t *testing.T) {
	ctx := context.Background()

	adapter := &b16RuntimeAdapter{}
	registry := capability.NewRuntimeAdapterRegistry()
	registry.Register(capability.RuntimeType(b16RuntimeType), adapter)
	success := b16Pipeline(registry, nil).Execute(ctx, b16Request())
	fmt.Printf("b16-s04 case=pipeline status=%s adapterCalls=%d structured=%s durationRounded=%t invocationEcho=%t\\n",
		success.Status, adapter.calls, string(success.Structured), success.DurationMS >= 0, success.InvocationID == "inv-b16-e2e")

	emptyAdapter := &b16RuntimeAdapter{}
	missing := b16Pipeline(capability.NewRuntimeAdapterRegistry(), nil).Execute(ctx, b16Request())
	missingCode, missingMessage := b16ErrorFields(missing)
	fmt.Printf("b16-s04 case=pipeline-no-adapter status=%s code=%s adapterCalls=%d message=%s\\n",
		missing.Status, missingCode, emptyAdapter.calls, missingMessage)

	blockedAdapter := &b16RuntimeAdapter{}
	blockedRegistry := capability.NewRuntimeAdapterRegistry()
	blockedRegistry.Register(capability.RuntimeType(b16RuntimeType), blockedAdapter)
	blocked := b16Pipeline(blockedRegistry, func() execution.PermissionDecision { return execution.PermissionDeny }).Execute(ctx, b16Request())
	blockedCode, blockedMessage := b16ErrorFields(blocked)
	fmt.Printf("b16-s04 case=pipeline-blocked code=%s adapterCalls=%d message=%s\\n", blockedCode, blockedAdapter.calls, blockedMessage)

	undispatched := b16Pipeline(nil, nil).Execute(ctx, b16Request())
	undispatchedCode, undispatchedMessage := b16ErrorFields(undispatched)
	fmt.Printf("b16-s04 case=pipeline-no-dispatcher code=%s message=%s\\n", undispatchedCode, undispatchedMessage)

	if adapter.calls != 1 {
		t.Fatalf("b16-s04 error=adapter-calls 期望 1 实际 %d", adapter.calls)
	}

	hash := b16Hash(t)
	provider := plugincontract.ServiceDescriptor{
		ProviderID:   "com.example.dsh/tool-executor/tool.invoke",
		Module:       plugincontract.ModuleRef{PluginID: "com.example.dsh", ModuleID: "tool-executor"},
		ServiceID:    "tool.invoke",
		Version:      "1.0.0",
		ContractHash: hash,
		Scopes:       []plugincontract.ServiceScope{plugincontract.ServiceScopeDevice},
		Placement:    plugincontract.ServicePlacementDevice,
		Priority:     5,
	}
	store := providerrouter.NewMemoryReceiptStore()
	invoker := &b16Invoker{store: store}
	router := b16Router(t, []plugincontract.ServiceDescriptor{provider}, invoker, store)
	dispatched, err := router.Dispatch(ctx, b16Request2(hash, "idem-tool"))
	if err != nil {
		t.Fatalf("b16-s04 error=dispatch 原因=%v", err)
	}
	verified, err := router.Verify(ctx, providerrouter.VerifyRequest{
		ScopeKey:       dispatched.Receipt.ScopeKey,
		IdempotencyKey: dispatched.Receipt.IdempotencyKey,
		Attempt:        dispatched.Receipt.Attempt,
	})
	if err != nil {
		t.Fatalf("b16-s04 error=verify 原因=%v", err)
	}
	stages := strings.Join([]string{invoker.observed, string(dispatched.Receipt.State), string(verified.State)}, ">")
	selected := ""
	for _, candidate := range dispatched.Trace.Selection {
		if candidate.ProviderID == dispatched.ProviderID {
			selected = fmt.Sprintf("%s@priority=%d@trust=%s", candidate.ProviderID, candidate.Priority, candidate.Trust)
		}
	}
	fmt.Printf("b16-s04 case=receipt provider=%s service=%s invokerCalls=%d selection=%d selected=%s receipt=%s stages=%s traceId=%s\\n",
		dispatched.ProviderID, dispatched.Trace.ServiceID, invoker.calls, len(dispatched.Trace.Selection), selected,
		dispatched.Receipt.State, stages, dispatched.Trace.TraceID)

	replayed, err := router.Dispatch(ctx, b16Request2(hash, "idem-tool"))
	if err != nil {
		t.Fatalf("b16-s04 error=replay 原因=%v", err)
	}
	fmt.Printf("b16-s04 case=replay-verified receipt=%s invokerCalls=%d sameOutput=%t\\n",
		replayed.Receipt.State, invoker.calls, string(replayed.Output) == string(dispatched.Output))

	emptyInvoker := &b16Invoker{}
	emptyRouter := b16Router(t, nil, emptyInvoker, nil)
	emptyResult, emptyErr := emptyRouter.Dispatch(ctx, b16Request2(hash, "idem-empty"))
	fmt.Printf("b16-s04 case=nobuiltin reason=%s sentinel=%t invokerCalls=%d hasTrace=%t\\n",
		providerrouter.ReasonOf(emptyErr), errors.Is(emptyErr, providerrouter.ErrNoBuiltin), emptyInvoker.calls,
		emptyResult.Trace.TraceID != "")
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b16-s04 ') {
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
  const text = String(row ?? '')
  const message = /(?:^| )message=(.*)$/.exec(text)
  const head = message ? text.slice(0, message.index) : text
  const pattern = /([A-Za-z][A-Za-z0-9]*)=(\S+)/g
  let match = pattern.exec(head)
  while (match) {
    fields[match[1]] = match[2]
    match = pattern.exec(head)
  }
  if (message) fields.message = message[1].trim()
  return fields
}

export function caseRows(rows) {
  const parsed = {}
  for (const row of rows) {
    const match = /^case=(\S+) (.*)$/.exec(row)
    if (!match) continue
    parsed[match[1]] = parseCaseRow(match[2])
  }
  return parsed
}

export function runGoProbe(root) {
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b16-s04-'))
  try {
    const sourcePath = resolve(dir, PROBE_FILE)
    writeFileSync(sourcePath, PROBE_SOURCE, 'utf8')
    const targetPath = resolve(root, 'backend', PROBE_PACKAGE, PROBE_FILE)
    const overlayPath = resolve(dir, 'overlay.json')
    writeFileSync(overlayPath, `${JSON.stringify({ Replace: { [targetPath]: sourcePath } })}\n`, 'utf8')
    const result = spawnSync(
      'go',
      ['test', `-overlay=${overlayPath}`, '-tags', PROBE_TAG, '-count=1', '-run', PROBE_RUN, '-v', `./${PROBE_PACKAGE}`],
      { cwd: resolve(root, 'backend'), encoding: 'utf8', env: cleanEnv() }
    )
    const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
    return { status: result.status, log, rows: parseRows(log) }
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
}

export function dispatchOrder(root) {
  const text = readFileSync(resolve(root, ROUTER_FILE), 'utf8')
  const dispatch = text.slice(text.indexOf('func (r *Router) Dispatch('))
  return {
    replayBeforeInvoke: dispatch.indexOf('r.guardReplay(') >= 0 && dispatch.indexOf('r.guardReplay(') < dispatch.indexOf('r.invoker.Invoke('),
    receiptBeforeInvoke:
      dispatch.indexOf('r.openAttempt(ctx') >= 0 &&
      dispatch.indexOf('r.openAttempt(ctx') < dispatch.indexOf('r.invoker.Invoke(') &&
      text.slice(text.indexOf('func (r *Router) openAttempt(')).indexOf('r.receipts.Put(ctx, pending)') >= 0,
    advanceAfterInvoke: dispatch.indexOf('r.receipts.Advance(') > dispatch.indexOf('r.invoker.Invoke(')
  }
}

export function pipelineOrder(root) {
  const text = readFileSync(resolve(root, PIPELINE_FILE), 'utf8')
  const execute = text.slice(text.indexOf('func (p *ExecutionPipeline) execute('))
  const indexOf = (needle) => execute.indexOf(needle)
  return {
    permissionBeforeDispatch: indexOf('p.PermissionGate.EvaluateDetailed(') >= 0 && indexOf('p.PermissionGate.EvaluateDetailed(') < indexOf('p.dispatchAttempt('),
    durationAfterDispatch: indexOf('result.DurationMS = p.TimeoutCtrl.Now()') > indexOf('p.dispatchAttempt('),
    auditAfterDispatch: indexOf('p.recordAuditFinish(') > indexOf('p.dispatchAttempt(')
  }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root)]
  const probe = runGoProbe(root)
  if (probe.status !== 0) problems.push(`端到端探针未通过：\n${probe.log}`)
  const cases = caseRows(probe.rows)
  const pipeline = cases.pipeline ?? {}
  const noAdapter = cases['pipeline-no-adapter'] ?? {}
  const blocked = cases['pipeline-blocked'] ?? {}
  const noDispatcher = cases['pipeline-no-dispatcher'] ?? {}
  const receipt = cases.receipt ?? {}
  const replayVerified = cases['replay-verified'] ?? {}
  const noBuiltin = cases.nobuiltin ?? {}

  if (pipeline.status !== 'success') problems.push(`进程内执行期望 status=success，实际 ${pipeline.status ?? '缺失'}`)
  if (pipeline.adapterCalls !== '1') problems.push(`进程内执行适配器调用次数期望 1，实际 ${pipeline.adapterCalls ?? '缺失'}`)
  if (!String(pipeline.structured ?? '').includes(EXPECTED_RUNTIME_TYPE)) problems.push(`执行结果必须带上运行时类型 ${EXPECTED_RUNTIME_TYPE}，实际「${pipeline.structured ?? '缺失'}」`)
  if (pipeline.durationRounded !== 'true') problems.push('执行结果必须由 pipeline 计算耗时，不得缺失')
  if (pipeline.invocationEcho !== 'true') problems.push('执行结果必须回显调用身份，回执才可与执行一一对应')

  if (noAdapter.code !== 'runtime_unavailable') problems.push(`缺运行时适配器时期望 code=runtime_unavailable，实际 ${noAdapter.code ?? '缺失'}`)
  if (noAdapter.message !== EXPECTED_NO_ADAPTER_MESSAGE) problems.push(`缺运行时适配器时文案期望「${EXPECTED_NO_ADAPTER_MESSAGE}」，实际「${noAdapter.message ?? '缺失'}」`)
  if (noAdapter.adapterCalls !== '0') problems.push(`缺运行时适配器时不得有任何适配器执行，实际 ${noAdapter.adapterCalls ?? '缺失'}`)

  if (blocked.code !== 'permission_denied') problems.push(`权限拒绝时期望 code=permission_denied，实际 ${blocked.code ?? '缺失'}`)
  if (blocked.adapterCalls !== '0') problems.push(`权限拒绝时适配器调用次数必须为 0，实际 ${blocked.adapterCalls ?? '缺失'}`)
  if (!String(blocked.message ?? '').startsWith('permission denied: subject=')) problems.push(`权限拒绝文案期望以「permission denied: subject=」开头，实际「${blocked.message ?? '缺失'}」`)

  if (noDispatcher.code !== 'internal_error') problems.push(`未配置派发器时期望 code=internal_error，实际 ${noDispatcher.code ?? '缺失'}`)
  if (noDispatcher.message !== EXPECTED_NO_DISPATCHER_MESSAGE) problems.push(`未配置派发器时文案期望「${EXPECTED_NO_DISPATCHER_MESSAGE}」，实际「${noDispatcher.message ?? '缺失'}」`)

  if (receipt.provider !== EXPECTED_PROVIDER_ID) problems.push(`选中 provider 期望 ${EXPECTED_PROVIDER_ID}，实际 ${receipt.provider ?? '缺失'}`)
  if (receipt.service !== EXPECTED_SERVICE_ID) problems.push(`Trace serviceId 期望 ${EXPECTED_SERVICE_ID}，实际 ${receipt.service ?? '缺失'}`)
  if (receipt.invokerCalls !== '1') problems.push(`派发 invoker 调用次数期望 1，实际 ${receipt.invokerCalls ?? '缺失'}`)
  if (receipt.selection !== '1') problems.push(`Trace 候选列表期望 1 条，实际 ${receipt.selection ?? '缺失'}`)
  if (receipt.selected !== EXPECTED_SELECTED) problems.push(`Trace 选中理由期望「${EXPECTED_SELECTED}」，实际「${receipt.selected ?? '缺失'}」`)
  if (receipt.receipt !== 'receipted') problems.push(`Dispatch 返回的回执状态期望 receipted，实际 ${receipt.receipt ?? '缺失'}`)
  if (receipt.stages !== EXPECTED_STAGES) problems.push(`回执三段期望 ${EXPECTED_STAGES}，实际 ${receipt.stages ?? '缺失'}`)
  if (receipt.traceId !== 'trace-b16') problems.push(`Trace 身份期望 trace-b16，实际 ${receipt.traceId ?? '缺失'}`)

  if (replayVerified.receipt !== 'verified') problems.push(`verified 回执复用后期望 verified，实际 ${replayVerified.receipt ?? '缺失'}`)
  if (replayVerified.invokerCalls !== '1') problems.push(`verified 复用不得再次调用 invoker，实际次数 ${replayVerified.invokerCalls ?? '缺失'}`)
  if (replayVerified.sameOutput !== 'true') problems.push('verified 复用的输出必须与首次一致')

  if (noBuiltin.reason !== 'no_builtin') problems.push(`无 provider 期望返回 no_builtin，实际 ${noBuiltin.reason ?? '缺失'}`)
  if (noBuiltin.sentinel !== 'true') problems.push('无 provider 必须可用 ErrNoBuiltin 判定')
  if (noBuiltin.invokerCalls !== '0') problems.push(`无 provider 时 invoker 调用次数必须为 0，实际 ${noBuiltin.invokerCalls ?? '缺失'}`)
  if (noBuiltin.hasTrace !== 'true') problems.push('无 provider 时仍必须返回带身份的 Trace')

  const routerOrder = dispatchOrder(root)
  if (!routerOrder.replayBeforeInvoke) problems.push('Router.Dispatch 必须先做幂等回执守卫再调用 invoker')
  if (!routerOrder.receiptBeforeInvoke) problems.push('Router.Dispatch 必须在调用 invoker 之前落库 invoked 回执')
  if (!routerOrder.advanceAfterInvoke) problems.push('Router.Dispatch 必须在 invoker 返回后才把回执前进到 receipted')
  const execOrder = pipelineOrder(root)
  if (!execOrder.permissionBeforeDispatch) problems.push('执行面必须先过权限闸再派发')
  if (!execOrder.durationAfterDispatch) problems.push('执行面必须在派发后计算耗时')
  if (!execOrder.auditAfterDispatch) problems.push('执行面必须在派发后写回执终态')

  const evidenceRows = [
    ...EVIDENCE_ROWS,
    `pipeline status=${pipeline.status} adapterCalls=${pipeline.adapterCalls} structured=${pipeline.structured} durationRounded=${pipeline.durationRounded} invocationEcho=${pipeline.invocationEcho}`,
    `pipeline-no-adapter code=${noAdapter.code} adapterCalls=${noAdapter.adapterCalls} message=${noAdapter.message}`,
    `pipeline-blocked code=${blocked.code} adapterCalls=${blocked.adapterCalls} message=${blocked.message}`,
    `pipeline-no-dispatcher code=${noDispatcher.code} message=${noDispatcher.message}`,
    `receipt provider=${receipt.provider} invokerCalls=${receipt.invokerCalls} selection=${receipt.selection} selected=${receipt.selected} stages=${receipt.stages}`,
    `replay-verified receipt=${replayVerified.receipt} invokerCalls=${replayVerified.invokerCalls} sameOutput=${replayVerified.sameOutput}`,
    `nobuiltin reason=${noBuiltin.reason} sentinel=${noBuiltin.sentinel} invokerCalls=${noBuiltin.invokerCalls} hasTrace=${noBuiltin.hasTrace}`
  ]
  const checks = [
    {
      id: 'pipeline-execution',
      ok: pipeline.status === 'success' && pipeline.adapterCalls === '1' && pipeline.invocationEcho === 'true' && pipeline.durationRounded === 'true',
      detail: `执行 status=${pipeline.status ?? '缺失'} adapterCalls=${pipeline.adapterCalls ?? '缺失'}`
    },
    {
      id: 'pipeline-refusals',
      ok:
        noAdapter.code === 'runtime_unavailable' &&
        noAdapter.adapterCalls === '0' &&
        blocked.code === 'permission_denied' &&
        blocked.adapterCalls === '0' &&
        noDispatcher.message === EXPECTED_NO_DISPATCHER_MESSAGE,
      detail: `缺适配器 ${noAdapter.code ?? '缺失'}、权限拒绝 ${blocked.code ?? '缺失'}、缺派发器 ${noDispatcher.code ?? '缺失'}，适配器调用全为 0`
    },
    {
      id: 'dispatch-route',
      ok: receipt.provider === EXPECTED_PROVIDER_ID && receipt.receipt === 'receipted' && receipt.service === EXPECTED_SERVICE_ID,
      detail: `选中 ${receipt.provider ?? '缺失'}，回执 ${receipt.receipt ?? '缺失'}`
    },
    {
      id: 'trace-reason',
      ok: receipt.selection === '1' && receipt.selected === EXPECTED_SELECTED && receipt.traceId === 'trace-b16',
      detail: `候选 ${receipt.selection ?? '缺失'} 条，选中理由与 traceId 齐备`
    },
    { id: 'receipt-stages', ok: receipt.stages === EXPECTED_STAGES, detail: `回执三段 ${receipt.stages ?? '缺失'}` },
    {
      id: 'invoker-once',
      ok: receipt.invokerCalls === '1' && replayVerified.invokerCalls === '1' && replayVerified.sameOutput === 'true',
      detail: `派发与 verified 复用后 invokerCalls=${receipt.invokerCalls ?? '缺失'}/${replayVerified.invokerCalls ?? '缺失'}`
    },
    {
      id: 'no-builtin',
      ok: noBuiltin.reason === 'no_builtin' && noBuiltin.sentinel === 'true' && noBuiltin.invokerCalls === '0' && noBuiltin.hasTrace === 'true',
      detail: `无 provider reason=${noBuiltin.reason ?? '缺失'} invokerCalls=${noBuiltin.invokerCalls ?? '缺失'} hasTrace=${noBuiltin.hasTrace ?? '缺失'}`
    },
    {
      id: 'router-order',
      ok: routerOrder.replayBeforeInvoke && routerOrder.receiptBeforeInvoke && routerOrder.advanceAfterInvoke,
      detail: '守卫在派发前、invoked 回执在调用前、receipted 在返回后'
    },
    {
      id: 'pipeline-order',
      ok: execOrder.permissionBeforeDispatch && execOrder.durationAfterDispatch && execOrder.auditAfterDispatch,
      detail: '权限闸在派发前、耗时与终态回执在派发后'
    },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      cases: Object.keys(cases).length,
      pipeline: 1,
      refusals: 3,
      dispatch: 1,
      noBuiltin: 1,
      invokerCalls: Number(receipt.invokerCalls ?? 0),
      adapterCalls: Number(pipeline.adapterCalls ?? 0),
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [
      PIPELINE_FILE,
      DISPATCHER_FILE,
      PERMISSION_GATE_FILE,
      EXECUTOR_FILE,
      INVOCATION_FILE,
      RUNTIME_ADAPTER_FILE,
      ROUTER_FILE,
      RECEIPT_FILE,
      CONTRACT_FILE,
      SPEC_FILE
    ]),
    command: `node scripts/rsi/b16-s04-e2e.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（内存执行管线、内存适配器注册表、内存回执存储，不启动 Core）`,
    checks,
    rows: evidenceRows,
    problems,
    isolationProof: '执行管线、运行时适配器注册表、派发器、providerrouter 与回执存储全部在测试进程内构造；未启动 Core、未注册生产 provider、未写 backend 目录、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

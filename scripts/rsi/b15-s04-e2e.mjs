import { spawnSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_E2E = EXIT_FACES.E2E

export const CARD_ID = 'B15-S04'

export const REGISTRY_FILE = 'backend/internal/extension/kernel/capability/registry.go'
export const EXPOSURE_FILE = 'backend/internal/extension/kernel/capability/exposure.go'
export const ROUTER_FILE = 'backend/internal/extension/kernel/providerrouter/router.go'
export const RECEIPT_FILE = 'backend/internal/extension/kernel/providerrouter/receipt.go'
export const CONTRACT_FILE = 'backend/internal/extension/kernel/providerrouter/contract/contract.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/capability'
export const PROBE_TAG = 'rsi_b15'
export const PROBE_RUN = 'TestB15ToolRouteProbe'
export const PROBE_FILE = 'zz_rsi_b15_router_probe_test.go'

export const EXPECTED_SERVICE_ID = 'tool.invoke'
export const EXPECTED_PROVIDER_ID = 'com.example.dsh/tool-provider/tool.invoke'
export const EXPECTED_SELECTED = 'com.example.dsh/tool-provider/tool.invoke@priority=5@trust=user_trusted'
export const EXPECTED_STAGES = 'invoked>receipted>verified'
export const EXPECTED_VIEWS = 2

export const SOURCE_GUARDS = [
  {
    file: REGISTRY_FILE,
    patterns: ['func (r *ToolRegistry) List(ctx context.Context, filter ToolFilter) []ToolDefinition {', 'sort.Slice(result, func(i, j int) bool {'],
    why: '模型工具视图必须来自注册表的确定性排序列表，否则暴露顺序不可复现'
  },
  {
    file: EXPOSURE_FILE,
    patterns: [
      'func (m *ToolExposureManager) GetModelToolsForTask(',
      'func (m *ToolExposureManager) SelectDefinitionsForTask(',
      'func (m *ToolExposureManager) SelectForTask('
    ],
    why: '有界暴露入口必须齐备（R00A-12 后内部排除/可用性/预算下沉 TaskSelector 与 detail_budget）'
  },
  {
    file: EXPOSURE_FILE,
    patterns: ['if m.taskSelector == nil {', 'ErrTaskSelectorInvalid'],
    why: '无任务选择器时必须 fail-closed，不得清空或全量暴露可选工具'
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
    file: SPEC_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"'],
    why: '工具域无内置 spec，端到端以无 provider 路径作为该域的生产语义'
  }
]

export const ABSENT_GUARDS = [
  {
    file: REGISTRY_FILE,
    patterns: ['os.WriteFile(', 'exec.Command(', 'database/sql'],
    why: '工具注册表不得落盘、起进程或直连存储'
  },
  {
    file: EXPOSURE_FILE,
    patterns: ['os.WriteFile(', 'exec.Command('],
    why: '工具暴露面只读，不得落盘或起外部进程'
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
  '工具注册表按 ID 确定性排序输出，模型工具视图顺序可复现',
  'internal 工具在暴露时被显式排除，不进入模型工具视图',
  '可用性求值判为不可见的工具被跳过，可见工具按预算计入',
  '预算为 1 时所有工具被裁剪，预算为 0 时不做裁剪',
  '无任务选择器时 fail-closed，不返回任何工具定义也不全量暴露',
  '工具域无内置 provider，空图派发返回 no_builtin 且 invoker 调用次数为 0',
  '图内注入 1 个工具 provider 时派发成功，Trace 候选与选中理由齐备',
  '回执三段式 invoked>receipted>verified 全部在内存存储内推进，invoker 只被调用 1 次',
  '回执 verified 后同键再次派发直接复用结果，invoker 调用次数不变',
  '全程内存实现：未启动 Core、未注册生产 provider、未读写 AmitiaData、未监听任何端口'
]

const PROBE_SOURCE = `//go:build rsi_b15

package capability_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
)

type b15Availability struct {
	hidden string
}

func (e b15Availability) Evaluate(ctx context.Context, tool capability.ToolDefinition, invocation capability.ToolInvocationContext) capability.AvailabilityResult {
	if strings.Contains(tool.ID, e.hidden) {
		return capability.AvailabilityResult{Visible: false, Executable: false, Reasons: []capability.AvailabilityReason{capability.ReasonPermissionMissing}}
	}
	return capability.AvailabilityResult{Visible: true, Executable: true}
}

type b15Invoker struct {
	calls    int
	store    providerrouter.ReceiptStore
	observed string
}

func (i *b15Invoker) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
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

func b15Tool(id, modelName string, source capability.ToolSource, extensionID string, internal bool, keywords ...string) capability.ToolDefinition {
	definition := capability.ToolDefinition{
		ID:          id,
		ModelName:   modelName,
		Source:      source,
		ExtensionID: extensionID,
		Name:        modelName,
		Enabled:     true,
		Internal:    internal,
		InputSchema: json.RawMessage("{\\"type\\":\\"object\\",\\"properties\\":{\\"path\\":{\\"type\\":\\"string\\"}}}"),
	}
	if len(keywords) > 0 {
		definition.Metadata = map[string]any{"keywords": keywords}
	}
	return definition
}

func b15Hash(t *testing.T) string {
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
		t.Fatalf("b15-s04 error=hash 原因=%v", err)
	}
	return hash
}

func b15Trust(providerID string) plugincontract.TrustLevel {
	if strings.HasPrefix(providerID, "builtin.") {
		return plugincontract.TrustOfficial
	}
	return plugincontract.TrustUserTrusted
}

func b15Router(t *testing.T, providers []plugincontract.ServiceDescriptor, invoker providerrouter.ProviderInvoker, receipts providerrouter.ReceiptStore) *providerrouter.Router {
	t.Helper()
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{Providers: providers},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementDevice},
		Invoker:    invoker,
		Receipts:   receipts,
		Trust:      providerrouter.TrustFunc(b15Trust),
		TrustedReceiptQuery: func(context.Context, providerrouter.Receipt) (providerrouter.ReceiptVerdict, json.RawMessage, error) { return providerrouter.ReceiptVerdictApplied, nil, nil },
		NewTraceID: func() string { return "trace-b15" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b15-s04 error=router 原因=%v", err)
	}
	return router
}

func b15Request(hash, key string) providerrouter.DispatchRequest {
	return providerrouter.DispatchRequest{
		ServiceID:      "tool.invoke",
		ContractHash:   hash,
		ScopeKey:       "space-b15",
		InvocationID:   "inv-b15-" + key,
		IdempotencyKey: key,
		Input:          json.RawMessage("{\\"tool\\":\\"workspace_read\\",\\"path\\":\\"README.md\\"}"),
		Placement:      string(plugincontract.ServicePlacementDevice),
		TraceID:        "trace-b15",
	}
}

func TestB15ToolRouteProbe(t *testing.T) {
	ctx := context.Background()
	registry := capability.NewToolRegistry()
	definitions := []capability.ToolDefinition{
		b15Tool(capability.BuildToolID(capability.ToolSourceBuiltin, "system", "web_fetch"), "web_fetch", capability.ToolSourceBuiltin, "", false, "抓取"),
		b15Tool(capability.BuildToolID(capability.ToolSourceBuiltin, "system", "workspace_read"), "workspace_read", capability.ToolSourceBuiltin, "", false, "读取"),
		b15Tool(capability.BuildToolID(capability.ToolSourceInternal, "system", "health_probe"), "health_probe", capability.ToolSourceInternal, "", true),
		b15Tool(capability.BuildToolID(capability.ToolSourcePlugin, "acme", "echo"), "echo", capability.ToolSourcePlugin, "com.example.dsh", false),
	}
	for _, definition := range definitions {
		if err := registry.Register(ctx, definition); err != nil {
			t.Fatalf("b15-s04 error=register 原因=%v", err)
		}
	}
	selector := capability.NewTaskSelector(registry, b15Availability{hidden: "echo"})
	exposure := capability.NewToolExposureManager(registry, b15Availability{hidden: "echo"})
	exposure.WithTaskSelector(selector)
	session := capability.ToolInvocationContext{InvocationID: "inv-b15-exposure", SpaceID: "space-b15"}
	views, viewsErr := exposure.GetModelToolsForTask(ctx, session, "读取或抓取文件", 0, 8)
	if viewsErr != nil {
		t.Fatalf("b15-s04 error=views 原因=%v", viewsErr)
	}
	names := make([]string, 0, len(views))
	hidden := true
	internal := false
	for _, view := range views {
		names = append(names, view.Name)
		if view.Name == "echo" {
			hidden = false
		}
		if view.Name == "health_probe" {
			internal = true
		}
	}
	budgetViews, budgetErr := exposure.GetModelToolsForTask(ctx, session, "读取或抓取文件", 1, 8)
	if budgetErr != nil {
		t.Fatalf("b15-s04 error=budget 原因=%v", budgetErr)
	}
	noSelectorDefs, noSelectorErr := capability.NewToolExposureManager(registry, b15Availability{hidden: "echo"}).SelectDefinitionsForTask(ctx, session, "读取或抓取文件", 0, 8)
	if noSelectorErr == nil || noSelectorDefs != nil {
		t.Fatalf("b15-s04 error=nil-selector 原因=无选择器必须 fail-closed，实际 defs=%v err=%v", noSelectorDefs, noSelectorErr)
	}
	fmt.Printf("b15-s04 case=exposure views=%d names=%s hiddenExcluded=%t internalExcluded=%t budgetViews=%d nilSelectorFailClosed=true\\n",
		len(views), strings.Join(names, ","), hidden, !internal, len(budgetViews))

	hash := b15Hash(t)
	provider := plugincontract.ServiceDescriptor{
		ProviderID:   "com.example.dsh/tool-provider/tool.invoke",
		Module:       plugincontract.ModuleRef{PluginID: "com.example.dsh", ModuleID: "tool-provider"},
		ServiceID:    "tool.invoke",
		Version:      "1.0.0",
		ContractHash: hash,
		Scopes:       []plugincontract.ServiceScope{plugincontract.ServiceScopeDevice},
		Placement:    plugincontract.ServicePlacementDevice,
		Priority:     5,
	}
	store := providerrouter.NewMemoryReceiptStore()
	invoker := &b15Invoker{store: store}
	router := b15Router(t, []plugincontract.ServiceDescriptor{provider}, invoker, store)
	dispatched, err := router.Dispatch(ctx, b15Request(hash, "idem-tool"))
	if err != nil {
		t.Fatalf("b15-s04 error=dispatch 原因=%v", err)
	}
	verified, err := router.Verify(ctx, providerrouter.VerifyRequest{
		ScopeKey:       dispatched.Receipt.ScopeKey,
		IdempotencyKey: dispatched.Receipt.IdempotencyKey,
		Attempt:        dispatched.Receipt.Attempt,
	})
	if err != nil {
		t.Fatalf("b15-s04 error=verify 原因=%v", err)
	}
	stages := strings.Join([]string{invoker.observed, string(dispatched.Receipt.State), string(verified.State)}, ">")
	selected := ""
	for _, candidate := range dispatched.Trace.Selection {
		if candidate.ProviderID == dispatched.ProviderID {
			selected = fmt.Sprintf("%s@priority=%d@trust=%s", candidate.ProviderID, candidate.Priority, candidate.Trust)
		}
	}
	fmt.Printf("b15-s04 case=dispatch provider=%s service=%s invokerCalls=%d selection=%d selected=%s receipt=%s stages=%s traceId=%s\\n",
		dispatched.ProviderID, dispatched.Trace.ServiceID, invoker.calls, len(dispatched.Trace.Selection), selected,
		dispatched.Receipt.State, stages, dispatched.Trace.TraceID)

	replayed, err := router.Dispatch(ctx, b15Request(hash, "idem-tool"))
	if err != nil {
		t.Fatalf("b15-s04 error=replay 原因=%v", err)
	}
	fmt.Printf("b15-s04 case=replay-verified receipt=%s invokerCalls=%d sameOutput=%t\\n",
		replayed.Receipt.State, invoker.calls, string(replayed.Output) == string(dispatched.Output))

	emptyInvoker := &b15Invoker{}
	emptyRouter := b15Router(t, nil, emptyInvoker, nil)
	emptyResult, emptyErr := emptyRouter.Dispatch(ctx, b15Request(hash, "idem-empty"))
	fmt.Printf("b15-s04 case=nobuiltin reason=%s sentinel=%t invokerCalls=%d hasTrace=%t\\n",
		providerrouter.ReasonOf(emptyErr), errors.Is(emptyErr, providerrouter.ErrNoBuiltin), emptyInvoker.calls,
		emptyResult.Trace.TraceID != "")
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b15-s04 ') {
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
  const rest = String(row ?? '')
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
    const match = /^case=(\S+) (.*)$/.exec(row)
    if (!match) continue
    parsed[match[1]] = parseCaseRow(match[2])
  }
  return parsed
}

export function runGoProbe(root) {
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b15-s04-'))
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

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root)]
  const probe = runGoProbe(root)
  if (probe.status !== 0) problems.push(`端到端探针未通过：\n${probe.log}`)
  const cases = caseRows(probe.rows)
  const exposure = cases.exposure ?? {}
  const dispatch = cases.dispatch ?? {}
  const replayVerified = cases['replay-verified'] ?? {}
  const noBuiltin = cases.nobuiltin ?? {}

  if (exposure.views !== String(EXPECTED_VIEWS)) problems.push(`模型工具视图期望 ${EXPECTED_VIEWS} 条，实际 ${exposure.views ?? '缺失'}`)
  if (exposure.names !== 'web_fetch,workspace_read') problems.push(`模型工具视图顺序期望 web_fetch,workspace_read，实际 ${exposure.names ?? '缺失'}`)
  if (exposure.internalExcluded !== 'true') problems.push('internal 工具必须被排除出模型工具视图')
  if (exposure.hiddenExcluded !== 'true') problems.push('可用性判为不可见的工具必须被排除出模型工具视图')
  if (exposure.budgetViews !== '0') problems.push(`预算为 1 时所有工具都应被裁剪，实际 ${exposure.budgetViews ?? '缺失'}`)

  if (dispatch.provider !== EXPECTED_PROVIDER_ID) problems.push(`选中 provider 期望 ${EXPECTED_PROVIDER_ID}，实际 ${dispatch.provider ?? '缺失'}`)
  if (dispatch.service !== EXPECTED_SERVICE_ID) problems.push(`Trace serviceId 期望 ${EXPECTED_SERVICE_ID}，实际 ${dispatch.service ?? '缺失'}`)
  if (dispatch.invokerCalls !== '1') problems.push(`派发 invoker 调用次数期望 1，实际 ${dispatch.invokerCalls ?? '缺失'}`)
  if (dispatch.selection !== '1') problems.push(`Trace 候选列表期望 1 条，实际 ${dispatch.selection ?? '缺失'}`)
  if (dispatch.selected !== EXPECTED_SELECTED) problems.push(`Trace 选中理由期望「${EXPECTED_SELECTED}」，实际「${dispatch.selected ?? '缺失'}」`)
  if (dispatch.receipt !== 'receipted') problems.push(`Dispatch 返回的回执状态期望 receipted，实际 ${dispatch.receipt ?? '缺失'}`)
  if (dispatch.stages !== EXPECTED_STAGES) problems.push(`回执三段期望 ${EXPECTED_STAGES}，实际 ${dispatch.stages ?? '缺失'}`)
  if (dispatch.traceId !== 'trace-b15') problems.push(`Trace 身份期望 trace-b15，实际 ${dispatch.traceId ?? '缺失'}`)
  if (replayVerified.receipt !== 'verified') problems.push(`verified 回执复用后期望 verified，实际 ${replayVerified.receipt ?? '缺失'}`)
  if (replayVerified.invokerCalls !== '1') problems.push(`verified 复用不得再次调用 invoker，实际次数 ${replayVerified.invokerCalls ?? '缺失'}`)
  if (replayVerified.sameOutput !== 'true') problems.push('verified 复用的输出必须与首次一致')
  if (noBuiltin.reason !== 'no_builtin') problems.push(`无 provider 期望返回 no_builtin，实际 ${noBuiltin.reason ?? '缺失'}`)
  if (noBuiltin.sentinel !== 'true') problems.push('无 provider 必须可用 ErrNoBuiltin 判定')
  if (noBuiltin.invokerCalls !== '0') problems.push(`无 provider 时 invoker 调用次数必须为 0，实际 ${noBuiltin.invokerCalls ?? '缺失'}`)
  if (noBuiltin.hasTrace !== 'true') problems.push('无 provider 时仍必须返回带身份的 Trace')

  const order = dispatchOrder(root)
  if (!order.replayBeforeInvoke) problems.push('Dispatch 必须先做幂等回执守卫再调用 invoker')
  if (!order.receiptBeforeInvoke) problems.push('Dispatch 必须在调用 invoker 之前落库 invoked 回执')
  if (!order.advanceAfterInvoke) problems.push('Dispatch 必须在 invoker 返回后才把回执前进到 receipted')

  const evidenceRows = [
    ...EVIDENCE_ROWS,
    `exposure views=${exposure.views} names=${exposure.names} internalExcluded=${exposure.internalExcluded} hiddenExcluded=${exposure.hiddenExcluded}`,
    `exposure budgetViews=${exposure.budgetViews} nilSelector=fail-closed（预算 0 不裁剪、预算 1 全裁剪）`,
    `dispatch provider=${dispatch.provider} invokerCalls=${dispatch.invokerCalls} selection=${dispatch.selection} selected=${dispatch.selected} stages=${dispatch.stages}`,
    `replay-verified receipt=${replayVerified.receipt} invokerCalls=${replayVerified.invokerCalls} sameOutput=${replayVerified.sameOutput}`,
    `nobuiltin reason=${noBuiltin.reason} sentinel=${noBuiltin.sentinel} invokerCalls=${noBuiltin.invokerCalls} hasTrace=${noBuiltin.hasTrace}`
  ]
  const checks = [
    {
      id: 'exposure-selection',
      ok: exposure.views === String(EXPECTED_VIEWS) && exposure.names === 'web_fetch,workspace_read' && exposure.internalExcluded === 'true' && exposure.hiddenExcluded === 'true',
      detail: `视图 ${exposure.views} 条（${exposure.names ?? '缺失'}），internal 与不可见工具均被排除`
    },
    {
      id: 'exposure-budget',
      ok: exposure.budgetViews === '0',
      detail: `预算 1 时 ${exposure.budgetViews} 条，无选择器 fail-closed`
    },
    {
      id: 'dispatch-route',
      ok: dispatch.provider === EXPECTED_PROVIDER_ID && dispatch.receipt === 'receipted' && dispatch.service === EXPECTED_SERVICE_ID,
      detail: `选中 ${dispatch.provider ?? '缺失'}，回执 ${dispatch.receipt ?? '缺失'}`
    },
    {
      id: 'trace-reason',
      ok: dispatch.selection === '1' && dispatch.selected === EXPECTED_SELECTED && dispatch.traceId === 'trace-b15',
      detail: `候选 ${dispatch.selection} 条，选中理由与 traceId 齐备`
    },
    { id: 'receipt-stages', ok: dispatch.stages === EXPECTED_STAGES, detail: `回执三段 ${dispatch.stages ?? '缺失'}` },
    {
      id: 'invoker-once',
      ok: dispatch.invokerCalls === '1' && replayVerified.invokerCalls === '1' && replayVerified.sameOutput === 'true',
      detail: `派发与 verified 复用后 invokerCalls=${dispatch.invokerCalls}/${replayVerified.invokerCalls}`
    },
    {
      id: 'no-builtin',
      ok: noBuiltin.reason === 'no_builtin' && noBuiltin.sentinel === 'true' && noBuiltin.invokerCalls === '0' && noBuiltin.hasTrace === 'true',
      detail: `无 provider reason=${noBuiltin.reason ?? '缺失'} invokerCalls=${noBuiltin.invokerCalls ?? '缺失'} hasTrace=${noBuiltin.hasTrace ?? '缺失'}`
    },
    { id: 'dispatch-order', ok: order.replayBeforeInvoke && order.receiptBeforeInvoke && order.advanceAfterInvoke, detail: '守卫在派发前、invoked 回执在调用前、receipted 在返回后' },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      cases: Object.keys(cases).length,
      views: Number(exposure.views ?? 0),
      dispatch: 1,
      noBuiltin: 1,
      invokerCalls: Number(dispatch.invokerCalls ?? 0),
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [REGISTRY_FILE, EXPOSURE_FILE, ROUTER_FILE, RECEIPT_FILE, CONTRACT_FILE, SPEC_FILE]),
    command: `node scripts/rsi/b15-s04-e2e.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（内存工具注册表、内存 provider 与内存回执存储，不启动 Core）`,
    checks,
    rows: evidenceRows,
    problems,
    isolationProof: '工具注册表、可用性求值、暴露面、providerrouter 与回执存储全部在测试进程内构造；未启动 Core、未注册生产 provider、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

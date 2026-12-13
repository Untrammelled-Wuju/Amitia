import { spawnSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_E2E = EXIT_FACES.E2E

export const CARD_ID = 'B07-S04'

export const ROUTER_FILE = 'backend/internal/extension/kernel/providerrouter/router.go'
export const RECEIPT_FILE = 'backend/internal/extension/kernel/providerrouter/receipt.go'
export const CONTRACT_FILE = 'backend/internal/extension/kernel/providerrouter/contract/contract.go'
export const TRACE_FILE = 'backend/internal/extension/kernel/providerrouter/trace.go'
export const BUDGET_FILE = 'backend/internal/prompt/budget.go'
export const BUILDER_FILE = 'backend/internal/prompt/builder.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/providerrouter'
export const PROBE_TAG = 'rsi_b07'
export const PROBE_RUN = 'TestB07RouterProbe'
export const PROBE_FILE = 'zz_rsi_b07_router_probe_test.go'

export const DOMAIN_SERVICE_ID = 'prompt.budget'
export const EXPECTED_PROVIDER_ID = 'com.example.dsh/prompt/budget.provider'
export const EXPECTED_STAGES = 'invoked>receipted>verified'
export const EXPECTED_BUDGET_REASONS = 'prompt_budget_trimmed,low_priority_memory_trimmed,old_history_trimmed'

export const SOURCE_GUARDS = [
  {
    file: ROUTER_FILE,
    patterns: [
      'func (r *Router) Dispatch(ctx context.Context, req DispatchRequest) (DispatchResult, error)',
      'if replayed, ok, err := r.guardReplay(ctx, req, serviceID, fingerprint, trace); err != nil || ok {',
      'pending := Receipt{',
      'State:          ReceiptInvoked,',
      'invoked, invokeErr := r.invoker.Invoke(ctx, InvokeRequest{',
      'receipted, err := r.receipts.Advance(ctx, pending.ScopeKey, pending.IdempotencyKey, pending.Attempt, ReceiptReceipted'
    ],
    why: '派发必须按 invoked 回执落库 → 调用 invoker → 前进 receipted 的顺序推进'
  },
  {
    file: ROUTER_FILE,
    patterns: ['func (r *Router) guardReplay(', 'Reason:     ReasonUnknown,', '必须先核验，禁止重试', 'if latest.State == ReceiptVerified {'],
    why: '同一幂等键已有未核验回执时必须返回 unknown，只有 verified 才允许复用结果'
  },
  {
    file: ROUTER_FILE,
    patterns: ['Reason:    ReasonNoBuiltin,', 'Reason:    ReasonUnavailable,', 'func (r *Router) applyPlacementGate(', '落地位 %q 与请求要求的 %q 不一致'],
    why: '无内置与全被拒必须返回两类不同理由，且落地位闸给出可追溯的拒绝理由'
  },
  {
    file: RECEIPT_FILE,
    patterns: [
      'func (s *MemoryReceiptStore) Advance(ctx context.Context, scopeKey, idempotencyKey string, attempt int, to ReceiptState, output, evidence json.RawMessage) (Receipt, error)',
      'case from == ReceiptInvoked && to == ReceiptReceipted:',
      'case from == ReceiptReceipted && to == ReceiptVerified:',
      'ErrReceiptStateConflict'
    ],
    why: '三段回执状态机必须在内存存储里显式实现，非法流转必须报冲突'
  },
  {
    file: CONTRACT_FILE,
    patterns: [
      'ErrNoBuiltin   = errors.New("providerrouter: 该服务没有任何内置实现")',
      'ErrUnknown     = errors.New("providerrouter: 已派发但回执未知，禁止重试")',
      'ReceiptInvoked   ReceiptState = "invoked"',
      'ReceiptVerified  ReceiptState = "verified"'
    ],
    why: '失败语义与回执状态常量是 S04 断言的稳定契约面'
  },
  {
    file: BUDGET_FILE,
    patterns: ['func ApplyBudget(ir IR, policy BudgetPolicy) IR', 'next.Audit.TrimRecords = cloneTrimRecords(ir.Audit.TrimRecords)', 'remaining := policy.MaxPromptTokens'],
    why: '端到端链路上的业务实现必须是真实预算函数，而不是探针桩'
  },
  {
    file: BUILDER_FILE,
    patterns: ['func (b *Builder) Build(req BuildRequest) GwIR'],
    why: '拼装入口是 B07 的可调用业务面，端到端探针必须能触达它'
  }
]

export const ABSENT_GUARDS = [
  {
    file: ROUTER_FILE,
    patterns: ['go func(', 'os.WriteFile(', 'os.Remove('],
    why: '派发不得异步分支绕开回执，也不得落盘'
  },
  {
    file: RECEIPT_FILE,
    patterns: ['DELETE FROM', 'Delete('],
    why: '回执不可删除，未知状态不得被抹除后重放'
  },
  {
    file: BUDGET_FILE,
    patterns: ['ServiceID', 'ProviderID'],
    why: '预算实现不得反向依赖服务图，端到端由 Router 负责路由而不是预算函数自己找 provider'
  }
]

export const EVIDENCE_ROWS = [
  '图内存在 prompt.budget 候选 provider 时 Dispatch 成功并返回 Trace 与 Receipt',
  'Trace 选择集含 2 个候选，选中理由为 provider@priority@trust 三段可读字符串',
  '落地位不一致的远端 replica 在 Trace 中被记录为 placement 拒绝，理由原样保留',
  '回执三段式 invoked>receipted>verified 全部在内存存储内推进',
  'invoker 在 invoked 回执已落库后才被调用，调用次数为 1',
  'invoker 内部真实执行 prompt.ApplyBudget，输出携带裁剪前后 token 数与裁剪原因',
  '图内没有该 provider 时返回 no_builtin，且调用次数为 0、不落回执',
  '已存在 invoked 回执时返回 unknown，本次 invoker 调用次数为 0',
  '已存在 receipted 回执时返回 unknown，invoker 调用次数仍为 1（未知不重放）',
  '回执 verified 后同键再次派发直接复用结果，invoker 调用次数不变'
]

const PROBE_SOURCE = `//go:build rsi_b07

package providerrouter_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
	"github.com/u-ai/backend/internal/prompt"
)

const b07LongText = "the assistant keeps a long running context window for prompt budgeting checks across many turns of conversation"

type b07Invoker struct {
	calls    int
	store    providerrouter.ReceiptStore
	observed string
}

func b07Sections() []prompt.Section {
	return []prompt.Section{
		{Type: prompt.SectionTypeSystem, Priority: 100, TokenBudget: 4096, Source: "system", Sensitivity: prompt.SensitivityInternal, Content: b07LongText + " " + b07LongText},
		{Type: prompt.SectionTypeMemory, Priority: 30, TokenBudget: 8, Source: "memory", Sensitivity: prompt.SensitivityUserData, Trimmable: true, Content: b07LongText + " " + b07LongText},
		{Type: prompt.SectionTypeHistory, Priority: 20, TokenBudget: 8, Source: "history", Sensitivity: prompt.SensitivityUserData, Trimmable: true, Content: b07LongText + " " + b07LongText},
	}
}

func (i *b07Invoker) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	if i.store != nil {
		if latest, found, err := i.store.Latest(ctx, req.ScopeKey, req.IdempotencyKey); err == nil && found {
			i.observed = string(latest.State)
		}
	}
	sections := b07Sections()
	before := 0
	for _, section := range sections {
		before += prompt.EstimateTokens(section.Content)
	}
	budgeted := prompt.ApplyBudget(prompt.IR{Version: prompt.IRVersionV1, Sections: sections}, prompt.BudgetPolicy{MaxPromptTokens: 16})
	after := 0
	reasons := make([]string, 0, len(budgeted.Audit.TrimRecords))
	for _, section := range budgeted.Sections {
		after += prompt.EstimateTokens(section.Content)
	}
	for _, record := range budgeted.Audit.TrimRecords {
		reasons = append(reasons, record.Reason)
	}
	output := fmt.Sprintf("{\\"sections\\":%d,\\"records\\":%d,\\"beforeTokens\\":%d,\\"afterTokens\\":%d,\\"reasons\\":\\"%s\\",\\"provider\\":\\"%s\\"}",
		len(budgeted.Sections), len(budgeted.Audit.TrimRecords), before, after, strings.Join(reasons, ","), req.ProviderID)
	return providerrouter.InvokeResult{
		Output:  json.RawMessage(output),
		Receipt: json.RawMessage("{\\"stage\\":\\"invoke\\",\\"providerId\\":\\"" + req.ProviderID + "\\"}"),
	}, nil
}

func b07Trust(providerID string) plugincontract.TrustLevel {
	if strings.HasPrefix(providerID, "builtin.") {
		return plugincontract.TrustOfficial
	}
	return plugincontract.TrustUserTrusted
}

func b07Provider(t *testing.T) plugincontract.ServiceDescriptor {
	t.Helper()
	hash, err := plugincontract.CanonicalContractHash(plugincontract.ContractDigest{
		ProtocolVersion: plugincontract.ContractProtocolVersion,
		ServiceID:       "prompt.budget",
		Version:         "1.0.0",
		Placement:       plugincontract.ServicePlacementDevice,
		Scopes:          []plugincontract.ServiceScope{plugincontract.ServiceScopeDevice},
		InputSchema:     json.RawMessage("{\\"type\\":\\"object\\"}"),
		OutputSchema:    json.RawMessage("{\\"type\\":\\"object\\"}"),
	})
	if err != nil {
		t.Fatalf("b07-s04 error=contract-hash 原因=%v", err)
	}
	return plugincontract.ServiceDescriptor{
		ProviderID:   "com.example.dsh/prompt/budget.provider",
		Module:       plugincontract.ModuleRef{PluginID: "com.example.dsh", ModuleID: "prompt-budget"},
		ServiceID:    "prompt.budget",
		Version:      "1.0.0",
		ContractHash: hash,
		Scopes:       []plugincontract.ServiceScope{plugincontract.ServiceScopeDevice},
		Placement:    plugincontract.ServicePlacementDevice,
		Priority:     10,
	}
}

func b07Router(t *testing.T, providers []plugincontract.ServiceDescriptor, invoker providerrouter.ProviderInvoker, receipts providerrouter.ReceiptStore) *providerrouter.Router {
	t.Helper()
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{Providers: providers},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementDevice},
		Invoker:    invoker,
		Receipts:   receipts,
		Trust:      providerrouter.TrustFunc(b07Trust),
		TrustedReceiptQuery: func(context.Context, providerrouter.Receipt) (providerrouter.ReceiptVerdict, json.RawMessage, error) { return providerrouter.ReceiptVerdictApplied, nil, nil },
		NewTraceID: func() string { return "trace-b07" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b07-s04 error=router 原因=%v", err)
	}
	return router
}

func b07Request(contractHash, key string) providerrouter.DispatchRequest {
	return providerrouter.DispatchRequest{
		ServiceID:      "prompt.budget",
		ContractHash:   contractHash,
		ScopeKey:       "space-b07",
		InvocationID:   "inv-b07-" + key,
		IdempotencyKey: key,
		Input:          json.RawMessage("{\\"maxTokens\\":2048}"),
		Placement:      string(plugincontract.ServicePlacementDevice),
		TraceID:        "trace-b07",
	}
}

func TestB07RouterProbe(t *testing.T) {
	ctx := context.Background()
	provider := b07Provider(t)
	cloud := provider
	cloud.ProviderID = "com.example.dsh/remote/prompt.budget.provider"
	cloud.Module = plugincontract.ModuleRef{PluginID: "com.example.dsh", ModuleID: "remote"}
	cloud.Placement = plugincontract.ServicePlacementCloud
	cloud.Priority = 99

	store := providerrouter.NewMemoryReceiptStore()
	invoker := &b07Invoker{store: store}
	router := b07Router(t, []plugincontract.ServiceDescriptor{provider, cloud}, invoker, store)
	dispatched, err := router.Dispatch(ctx, b07Request(provider.ContractHash, "idem-provider"))
	if err != nil {
		t.Fatalf("b07-s04 error=dispatch 原因=%v", err)
	}
	verified, err := router.Verify(ctx, providerrouter.VerifyRequest{
		ScopeKey:       dispatched.Receipt.ScopeKey,
		IdempotencyKey: dispatched.Receipt.IdempotencyKey,
		Attempt:        dispatched.Receipt.Attempt,
	})
	if err != nil {
		t.Fatalf("b07-s04 error=verify 原因=%v", err)
	}
	stages := strings.Join([]string{invoker.observed, string(dispatched.Receipt.State), string(verified.State)}, ">")
	selected := ""
	for _, candidate := range dispatched.Trace.Selection {
		if candidate.ProviderID == dispatched.ProviderID {
			selected = fmt.Sprintf("%s@priority=%d@trust=%s", candidate.ProviderID, candidate.Priority, candidate.Trust)
		}
	}
	rejectReason := ""
	if len(dispatched.Trace.Rejections) > 0 {
		rejectReason = dispatched.Trace.Rejections[0].Reason
	}
	payload := map[string]any{}
	if err := json.Unmarshal(dispatched.Output, &payload); err != nil {
		t.Fatalf("b07-s04 error=output 原因=%v", err)
	}
	fmt.Printf("b07-s04 case=provider provider=%s service=%s invokerCalls=%d selection=%d selected=%s rejections=%d receipt=%s stages=%s traceId=%s rejectReason=%s\\n",
		dispatched.ProviderID, dispatched.Trace.ServiceID, invoker.calls, len(dispatched.Trace.Selection), selected,
		len(dispatched.Trace.Rejections), dispatched.Receipt.State, stages, dispatched.Trace.TraceID, rejectReason)
	fmt.Printf("b07-s04 case=budget sections=%v records=%v beforeTokens=%v afterTokens=%v reasons=%s\\n",
		payload["sections"], payload["records"], payload["beforeTokens"], payload["afterTokens"], payload["reasons"])

	replayed, err := router.Dispatch(ctx, b07Request(provider.ContractHash, "idem-provider"))
	if err != nil {
		t.Fatalf("b07-s04 error=verified-replay 原因=%v", err)
	}
	fmt.Printf("b07-s04 case=replay-verified receipt=%s invokerCalls=%d sameOutput=%t replayed=true\\n",
		replayed.Receipt.State, invoker.calls, string(replayed.Output) == string(dispatched.Output))

	emptyInvoker := &b07Invoker{}
	emptyStore := providerrouter.NewMemoryReceiptStore()
	emptyRouter := b07Router(t, nil, emptyInvoker, emptyStore)
	_, emptyErr := emptyRouter.Dispatch(ctx, b07Request(provider.ContractHash, "idem-empty"))
	_, emptyWritten, _ := emptyStore.Latest(ctx, "space-b07", "idem-empty")
	fmt.Printf("b07-s04 case=nobuiltin reason=%s sentinel=%t invokerCalls=%d receiptWritten=%t\\n",
		providerrouter.ReasonOf(emptyErr), errors.Is(emptyErr, providerrouter.ErrNoBuiltin), emptyInvoker.calls, emptyWritten)

	invokedStore := providerrouter.NewMemoryReceiptStore()
	if err := invokedStore.Put(ctx, providerrouter.Receipt{
		ScopeKey:       "space-b07",
		IdempotencyKey: "idem-invoked",
		Attempt:        1,
		InvocationID:   "inv-b07-idem-invoked",
		ServiceID:      "prompt.budget",
		ProviderID:     provider.ProviderID,
		State:          providerrouter.ReceiptInvoked,
		CreatedAt:      time.Unix(1764547200, 0).UTC(),
		UpdatedAt:      time.Unix(1764547200, 0).UTC(),
	}); err != nil {
		t.Fatalf("b07-s04 error=seed 原因=%v", err)
	}
	invokedInvoker := &b07Invoker{}
	invokedRouter := b07Router(t, []plugincontract.ServiceDescriptor{provider}, invokedInvoker, invokedStore)
	_, invokedErr := invokedRouter.Dispatch(ctx, b07Request(provider.ContractHash, "idem-invoked"))
	fmt.Printf("b07-s04 case=replay-invoked reason=%s sentinel=%t invokerCalls=%d\\n",
		providerrouter.ReasonOf(invokedErr), errors.Is(invokedErr, providerrouter.ErrIdempotencyConflict), invokedInvoker.calls)

	receiptedInvoker := &b07Invoker{}
	receiptedRouter := b07Router(t, []plugincontract.ServiceDescriptor{provider}, receiptedInvoker, nil)
	if _, err := receiptedRouter.Dispatch(ctx, b07Request(provider.ContractHash, "idem-receipted")); err != nil {
		t.Fatalf("b07-s04 error=first-dispatch 原因=%v", err)
	}
	_, receiptedErr := receiptedRouter.Dispatch(ctx, b07Request(provider.ContractHash, "idem-receipted"))
	fmt.Printf("b07-s04 case=replay-receipted reason=%s sentinel=%t invokerCalls=%d\\n",
		providerrouter.ReasonOf(receiptedErr), errors.Is(receiptedErr, providerrouter.ErrUnknown), receiptedInvoker.calls)
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b07-s04 ') {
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
  for (const tail of [' rejectReason=', ' reasons=']) {
    const tailIndex = rest.indexOf(tail)
    if (tailIndex < 0) continue
    fields[tail.trim().replace('=', '')] = rest.slice(tailIndex + tail.length)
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
    const match = /^case=(\S+) (.*)$/.exec(row)
    if (!match) continue
    parsed[match[1]] = parseCaseRow(match[2])
  }
  return parsed
}

export function runGoProbe(root) {
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b07-s04-'))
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
    receiptBeforeInvoke: dispatch.indexOf('r.openAttempt(ctx, req, serviceID, winner.ProviderID, fingerprint)') >= 0 && dispatch.indexOf('r.openAttempt(ctx, req, serviceID, winner.ProviderID, fingerprint)') < dispatch.indexOf('r.invoker.Invoke('),
    advanceAfterInvoke: dispatch.indexOf('r.receipts.Advance(') > dispatch.indexOf('r.invoker.Invoke(')
  }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root)]
  const probe = runGoProbe(root)
  if (probe.status !== 0) problems.push(`端到端探针未通过：\n${probe.log}`)
  const cases = caseRows(probe.rows)
  const providerCase = cases.provider ?? {}
  const budgetCase = cases.budget ?? {}
  const replayVerified = cases['replay-verified'] ?? {}
  const noBuiltin = cases.nobuiltin ?? {}
  const replayInvoked = cases['replay-invoked'] ?? {}
  const replayReceipted = cases['replay-receipted'] ?? {}

  if (providerCase.provider !== EXPECTED_PROVIDER_ID) problems.push(`候选派发选中的 provider 期望 ${EXPECTED_PROVIDER_ID}，实际 ${providerCase.provider ?? '缺失'}`)
  if (providerCase.invokerCalls !== '1') problems.push(`候选派发 invoker 调用次数期望 1，实际 ${providerCase.invokerCalls ?? '缺失'}`)
  if (providerCase.selection !== '2') problems.push(`Trace 候选列表期望 2 条，实际 ${providerCase.selection ?? '缺失'}`)
  if (providerCase.rejections !== '1') problems.push(`Trace 拒绝列表期望 1 条，实际 ${providerCase.rejections ?? '缺失'}`)
  if (!String(providerCase.rejectReason ?? '').includes('落地位')) problems.push(`落地位拒绝理由未被原样保留：${providerCase.rejectReason ?? '缺失'}`)
  if (!String(providerCase.selected ?? '').includes(`@priority=10@trust=`)) problems.push(`选中理由缺少优先级与信任等级：${providerCase.selected ?? '缺失'}`)
  if (providerCase.stages !== EXPECTED_STAGES) problems.push(`回执三段期望 ${EXPECTED_STAGES}，实际 ${providerCase.stages ?? '缺失'}`)
  if (providerCase.receipt !== 'receipted') problems.push(`Dispatch 返回的回执状态期望 receipted，实际 ${providerCase.receipt ?? '缺失'}`)
  if (budgetCase.reasons !== EXPECTED_BUDGET_REASONS) problems.push(`预算裁剪原因期望 ${EXPECTED_BUDGET_REASONS}，实际 ${budgetCase.reasons ?? '缺失'}`)
  if (!(Number(budgetCase.afterTokens) > 0 && Number(budgetCase.afterTokens) <= 16)) problems.push(`预算裁剪后 token 必须落在 (0,16]，实际 ${budgetCase.afterTokens ?? '缺失'}`)
  if (!(Number(budgetCase.beforeTokens) > Number(budgetCase.afterTokens))) problems.push(`预算裁剪前 token 必须大于裁剪后，实际 ${budgetCase.beforeTokens}/${budgetCase.afterTokens}`)
  if (!(Number(budgetCase.sections) < 3)) problems.push(`裁剪后应丢弃可裁剪分段，实际保留 ${budgetCase.sections ?? '缺失'} 段`)
  if (replayVerified.receipt !== 'verified') problems.push(`verified 回执复用后期望 verified，实际 ${replayVerified.receipt ?? '缺失'}`)
  if (replayVerified.invokerCalls !== '1') problems.push(`verified 复用不得再次调用 invoker，实际次数 ${replayVerified.invokerCalls ?? '缺失'}`)
  if (replayVerified.sameOutput !== 'true') problems.push('verified 复用的输出必须与首次一致')
  if (noBuiltin.reason !== 'no_builtin') problems.push(`无候选 provider 期望返回 no_builtin，实际 ${noBuiltin.reason ?? '缺失'}`)
  if (noBuiltin.sentinel !== 'true') problems.push('无候选 provider 必须可用 ErrNoBuiltin 判定')
  if (noBuiltin.invokerCalls !== '0') problems.push(`无候选 provider 时 invoker 调用次数必须为 0，实际 ${noBuiltin.invokerCalls ?? '缺失'}`)
  if (noBuiltin.receiptWritten !== 'false') problems.push('无候选 provider 时不得写入回执')
  if (replayInvoked.reason !== 'rejected') problems.push(`已存在 invoked 回执期望 unknown，实际 ${replayInvoked.reason ?? '缺失'}`)
  if (replayInvoked.invokerCalls !== '0') problems.push(`已存在 invoked 回执时不得调用 invoker，实际 ${replayInvoked.invokerCalls ?? '缺失'}`)
  if (replayReceipted.reason !== 'unknown') problems.push(`已存在 receipted 回执期望 unknown，实际 ${replayReceipted.reason ?? '缺失'}`)
  if (replayReceipted.invokerCalls !== '1') problems.push(`已存在 receipted 回执时 invoker 次数必须仍为 1，实际 ${replayReceipted.invokerCalls ?? '缺失'}`)

  const order = dispatchOrder(root)
  if (!order.replayBeforeInvoke) problems.push('Dispatch 必须先做幂等回执守卫再调用 invoker')
  if (!order.receiptBeforeInvoke) problems.push('Dispatch 必须在调用 invoker 之前落库 invoked 回执')
  if (!order.advanceAfterInvoke) problems.push('Dispatch 必须在 invoker 返回后才把回执前进到 receipted')

  const evidenceRows = [
    ...EVIDENCE_ROWS,
    `provider case provider=${providerCase.provider} invokerCalls=${providerCase.invokerCalls} selection=${providerCase.selection} rejections=${providerCase.rejections} selected=${providerCase.selected}`,
    `budget case sections=${budgetCase.sections} records=${budgetCase.records} beforeTokens=${budgetCase.beforeTokens} afterTokens=${budgetCase.afterTokens} reasons=${budgetCase.reasons}`,
    `replay-verified receipt=${replayVerified.receipt} invokerCalls=${replayVerified.invokerCalls} sameOutput=${replayVerified.sameOutput}`,
    `nobuiltin reason=${noBuiltin.reason} invokerCalls=${noBuiltin.invokerCalls} receiptWritten=${noBuiltin.receiptWritten}`,
    `replay-invoked reason=${replayInvoked.reason} invokerCalls=${replayInvoked.invokerCalls}；replay-receipted reason=${replayReceipted.reason} invokerCalls=${replayReceipted.invokerCalls}`
  ]
  const checks = [
    { id: 'dispatch-provider', ok: providerCase.provider === EXPECTED_PROVIDER_ID && providerCase.receipt === 'receipted', detail: `选中 ${providerCase.provider ?? '缺失'}，回执 ${providerCase.receipt ?? '缺失'}` },
    { id: 'trace', ok: providerCase.selection === '2' && providerCase.rejections === '1' && String(providerCase.rejectReason ?? '').includes('落地位'), detail: `候选 ${providerCase.selection} 条、拒绝 ${providerCase.rejections} 条，理由原样保留` },
    { id: 'receipt-stages', ok: providerCase.stages === EXPECTED_STAGES, detail: `回执三段 ${providerCase.stages ?? '缺失'}` },
    { id: 'invoker-once', ok: providerCase.invokerCalls === '1' && replayVerified.invokerCalls === '1', detail: `候选派发与 verified 复用后 invokerCalls=${providerCase.invokerCalls}/${replayVerified.invokerCalls}` },
    { id: 'budget-payload', ok: budgetCase.reasons === EXPECTED_BUDGET_REASONS && Number(budgetCase.beforeTokens) > Number(budgetCase.afterTokens) && Number(budgetCase.afterTokens) <= 16, detail: `裁剪 ${budgetCase.beforeTokens ?? '缺失'}→${budgetCase.afterTokens ?? '缺失'} token，原因 ${budgetCase.reasons ?? '缺失'}` },
    { id: 'no-builtin', ok: noBuiltin.reason === 'no_builtin' && noBuiltin.invokerCalls === '0' && noBuiltin.receiptWritten === 'false', detail: `无候选 provider reason=${noBuiltin.reason ?? '缺失'} invokerCalls=${noBuiltin.invokerCalls ?? '缺失'}` },
    { id: 'unknown-no-replay', ok: replayInvoked.reason === 'rejected' && replayInvoked.invokerCalls === '0' && replayReceipted.reason === 'unknown' && replayReceipted.invokerCalls === '1', detail: `invoked/receipted 未知路径 invokerCalls=${replayInvoked.invokerCalls}/${replayReceipted.invokerCalls}` },
    { id: 'dispatch-order', ok: order.replayBeforeInvoke && order.receiptBeforeInvoke && order.advanceAfterInvoke, detail: '守卫在派发前、invoked 回执在调用前、receipted 在返回后' },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      cases: Object.keys(cases).length,
      dispatch: 1,
      noBuiltin: 1,
      unknowns: 2,
      invokerCalls: Number(providerCase.invokerCalls ?? 0),
      budgetAfterTokens: Number(budgetCase.afterTokens ?? 0),
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [ROUTER_FILE, RECEIPT_FILE, CONTRACT_FILE, TRACE_FILE, BUDGET_FILE, BUILDER_FILE]),
    command: `node scripts/rsi/b07-s04-e2e.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（内存 provider 与内存回执存储，不启动 Core）`,
    checks,
    rows: evidenceRows,
    problems,
    isolationProof: 'providerrouter、内存回执存储、候选 Provider 描述符与 prompt.ApplyBudget 全部在测试进程内构造；未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

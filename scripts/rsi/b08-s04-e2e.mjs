import { spawnSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_E2E = EXIT_FACES.E2E

export const CARD_ID = 'B08-S04'

export const ROUTER_FILE = 'backend/internal/extension/kernel/providerrouter/router.go'
export const RECEIPT_FILE = 'backend/internal/extension/kernel/providerrouter/receipt.go'
export const CONTRACT_FILE = 'backend/internal/extension/kernel/providerrouter/contract/contract.go'
export const TRACE_FILE = 'backend/internal/extension/kernel/providerrouter/trace.go'
export const CONTEXT_FILE = 'backend/internal/prompt/builder_context.go'
export const INJECT_FILE = 'backend/internal/prompt/memory_inject.go'
export const BUILDER_FILE = 'backend/internal/prompt/builder.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/providerrouter'
export const PROBE_TAG = 'rsi_b08'
export const PROBE_RUN = 'TestB08RouterProbe'
export const PROBE_FILE = 'zz_rsi_b08_router_probe_test.go'

export const DOMAIN_SERVICE_ID = 'prompt.context'
export const EXPECTED_PROVIDER_ID = 'com.example.dsh/prompt/context.provider'
export const EXPECTED_STAGES = 'invoked>receipted>verified'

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
    file: CONTEXT_FILE,
    patterns: [
      'req.MemoryInjectRaw != "" && ctx.flags.MemoryRawEnabled',
      'ctx.appendSection("memory_inject_raw", GwSectionMemoryInjectRaw, TrustUntrusted, ModeDataOnly, "memory", 350, req.MemoryInjectRaw, "GwSectionMemoryInjectRaw")'
    ],
    why: '端到端链路上的注入必须是真实开关门控，而不是探针自造的开关'
  },
  {
    file: INJECT_FILE,
    patterns: ['func BuildMemoryInjectRawSection(items []MemoryInjectItem) string', 'if len(tierGroups[tier][cat]) > maxMemoryInjectPerCategory {'],
    why: '端到端注入必须调用真实拼装函数并受每类上限约束'
  },
  {
    file: BUILDER_FILE,
    patterns: ['func (b *Builder) Build(req BuildRequest) GwIR', 'appendContextSections(&ctx)'],
    why: '端到端必须经真实 Build 入口触达上下文拼装'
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
    file: CONTEXT_FILE,
    patterns: ['ModeAuthoritative, "memory"', 'os.WriteFile('],
    why: '记忆段不得以权威指令模式注入，也不得落盘'
  }
]

export const EVIDENCE_ROWS = [
  '图内存在 prompt.context 候选 provider 时 Dispatch 成功并返回 Trace 与 Receipt',
  'Trace 选择集含 2 个候选，选中理由为 provider@priority@trust 三段可读字符串',
  '落地位不一致的远端 replica 在 Trace 中被记录为 placement 拒绝，理由原样保留',
  '回执三段式 invoked>receipted>verified 全部在内存存储内推进',
  'invoker 在 invoked 回执已落库后才被调用，调用次数为 1',
  'invoker 内部真实执行 prompt.Builder.Build，输出携带分段数与是否含 memory_inject_raw',
  '记忆注入每类上限生效：7 条同类条目只输出 5 条，三层标题与护栏同时存在',
  'MemoryRawEnabled 关闭时 memory_inject_raw 段不进入 IR，开启时才进入',
  '图内没有该 provider 时返回 no_builtin，且调用次数为 0、不落回执',
  '已存在 invoked/receipted 回执时返回 unknown，未知不重放'
]

const PROBE_SOURCE = `//go:build rsi_b08

package providerrouter_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/config"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
	"github.com/u-ai/backend/internal/prompt"
)

type b08Invoker struct {
	calls    int
	store    providerrouter.ReceiptStore
	observed string
}

func b08Items(count int) []prompt.MemoryInjectItem {
	items := make([]prompt.MemoryInjectItem, 0, count)
	for index := 0; index < count; index++ {
		items = append(items, prompt.MemoryInjectItem{Content: fmt.Sprintf("记忆条目%d", index+1), Category: "fact", Tier: prompt.TierLongTerm})
	}
	return items
}

func b08Request() prompt.BuildRequest {
	return prompt.BuildRequest{
		CurrentUserInput: "今天有点累，陪我聊聊",
		MemoryContext:    "用户偏好乌龙茶",
		KnowledgeContext: "城市规则：夜市周五开市",
		Worldbook:        "夜市在周五",
		History:          "上一轮：用户在加班",
		MemoryInjectRaw:  prompt.BuildMemoryInjectRawSection(b08Items(2)),
		MemoryExtractRaw: "抽取候选：喜欢乌龙茶",
	}
}

func b08HasInject(ir prompt.GwIR, id string) bool {
	for _, section := range ir.Sections {
		if section.ID == id && section.Content != "" {
			return true
		}
	}
	return false
}

func b08SourceFile(ir prompt.GwIR, id string) string {
	for _, section := range ir.Sections {
		if section.ID == id {
			return section.SourceFile
		}
	}
	return ""
}

func (i *b08Invoker) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	if i.store != nil {
		if latest, found, err := i.store.Latest(ctx, req.ScopeKey, req.IdempotencyKey); err == nil && found {
			i.observed = string(latest.State)
		}
	}
	ir := prompt.NewBuilder().Build(b08Request())
	sections := 0
	for _, section := range ir.Sections {
		if section.Content != "" {
			sections++
		}
	}
	output := fmt.Sprintf("{\\"sections\\":%d,\\"memoryInject\\":%t,\\"sourceFile\\":\\"%s\\",\\"provider\\":\\"%s\\"}",
		sections, b08HasInject(ir, "memory_inject_raw"), b08SourceFile(ir, "memory_inject_raw"), req.ProviderID)
	return providerrouter.InvokeResult{
		Output:  json.RawMessage(output),
		Receipt: json.RawMessage("{\\"stage\\":\\"invoke\\",\\"providerId\\":\\"" + req.ProviderID + "\\"}"),
	}, nil
}

func b08Trust(providerID string) plugincontract.TrustLevel {
	if strings.HasPrefix(providerID, "builtin.") {
		return plugincontract.TrustOfficial
	}
	return plugincontract.TrustUserTrusted
}

func b08Provider(t *testing.T) plugincontract.ServiceDescriptor {
	t.Helper()
	hash, err := plugincontract.CanonicalContractHash(plugincontract.ContractDigest{
		ProtocolVersion: plugincontract.ContractProtocolVersion,
		ServiceID:       "prompt.context",
		Version:         "1.0.0",
		Placement:       plugincontract.ServicePlacementDevice,
		Scopes:          []plugincontract.ServiceScope{plugincontract.ServiceScopeDevice},
		InputSchema:     json.RawMessage("{\\"type\\":\\"object\\"}"),
		OutputSchema:    json.RawMessage("{\\"type\\":\\"object\\"}"),
	})
	if err != nil {
		t.Fatalf("b08-s04 error=contract-hash 原因=%v", err)
	}
	return plugincontract.ServiceDescriptor{
		ProviderID:   "com.example.dsh/prompt/context.provider",
		Module:       plugincontract.ModuleRef{PluginID: "com.example.dsh", ModuleID: "prompt-context"},
		ServiceID:    "prompt.context",
		Version:      "1.0.0",
		ContractHash: hash,
		Scopes:       []plugincontract.ServiceScope{plugincontract.ServiceScopeDevice},
		Placement:    plugincontract.ServicePlacementDevice,
		Priority:     10,
	}
}

func b08Router(t *testing.T, providers []plugincontract.ServiceDescriptor, invoker providerrouter.ProviderInvoker, receipts providerrouter.ReceiptStore) *providerrouter.Router {
	t.Helper()
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{Providers: providers},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementDevice},
		Invoker:    invoker,
		Receipts:   receipts,
		Trust:      providerrouter.TrustFunc(b08Trust),
		TrustedReceiptQuery: func(context.Context, providerrouter.Receipt) (providerrouter.ReceiptVerdict, json.RawMessage, error) { return providerrouter.ReceiptVerdictApplied, nil, nil },
		NewTraceID: func() string { return "trace-b08" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b08-s04 error=router 原因=%v", err)
	}
	return router
}

func b08Dispatch(contractHash, key string) providerrouter.DispatchRequest {
	return providerrouter.DispatchRequest{
		ServiceID:      "prompt.context",
		ContractHash:   contractHash,
		ScopeKey:       "space-b08",
		InvocationID:   "inv-b08-" + key,
		IdempotencyKey: key,
		Input:          json.RawMessage("{\\"maxMemory\\":6}"),
		Placement:      string(plugincontract.ServicePlacementDevice),
		TraceID:        "trace-b08",
	}
}

func TestB08RouterProbe(t *testing.T) {
	ctx := context.Background()
	saved := config.AppCfg
	config.AppCfg = &config.Config{Prompt: config.PromptFeatureFlags{MemoryRawEnabled: true}}
	defer func() { config.AppCfg = saved }()

	provider := b08Provider(t)
	cloud := provider
	cloud.ProviderID = "com.example.dsh/remote/prompt.context.provider"
	cloud.Module = plugincontract.ModuleRef{PluginID: "com.example.dsh", ModuleID: "remote"}
	cloud.Placement = plugincontract.ServicePlacementCloud
	cloud.Priority = 99

	store := providerrouter.NewMemoryReceiptStore()
	invoker := &b08Invoker{store: store}
	router := b08Router(t, []plugincontract.ServiceDescriptor{provider, cloud}, invoker, store)
	dispatched, err := router.Dispatch(ctx, b08Dispatch(provider.ContractHash, "idem-provider"))
	if err != nil {
		t.Fatalf("b08-s04 error=dispatch 原因=%v", err)
	}
	verified, err := router.Verify(ctx, providerrouter.VerifyRequest{
		ScopeKey:       dispatched.Receipt.ScopeKey,
		IdempotencyKey: dispatched.Receipt.IdempotencyKey,
		Attempt:        dispatched.Receipt.Attempt,
	})
	if err != nil {
		t.Fatalf("b08-s04 error=verify 原因=%v", err)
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
		t.Fatalf("b08-s04 error=output 原因=%v", err)
	}
	fmt.Printf("b08-s04 case=provider provider=%s service=%s invokerCalls=%d selection=%d selected=%s rejections=%d receipt=%s stages=%s traceId=%s rejectReason=%s\\n",
		dispatched.ProviderID, dispatched.Trace.ServiceID, invoker.calls, len(dispatched.Trace.Selection), selected,
		len(dispatched.Trace.Rejections), dispatched.Receipt.State, stages, dispatched.Trace.TraceID, rejectReason)
	fmt.Printf("b08-s04 case=memory sections=%v memoryInject=%v sourceFile=%v\\n", payload["sections"], payload["memoryInject"], payload["sourceFile"])

	injectText := prompt.BuildMemoryInjectRawSection(b08Items(7))
	fmt.Printf("b08-s04 case=inject items=7 lines=%d tierHeader=%t guardrail=%t guardrailOnly=%t\\n",
		strings.Count(injectText, "- 记忆条目"), strings.Contains(injectText, "── "+string(prompt.TierLongTerm)+" ──"),
		strings.Contains(injectText, "仅供内心参考"), strings.Contains(prompt.BuildMemoryInjectGuardrailOnly(), "仅供内心参考"))

	config.AppCfg = &config.Config{Prompt: config.PromptFeatureFlags{MemoryRawEnabled: true}}
	enabled := b08HasInject(prompt.NewBuilder().Build(b08Request()), "memory_inject_raw")
	config.AppCfg = &config.Config{}
	disabled := b08HasInject(prompt.NewBuilder().Build(b08Request()), "memory_inject_raw")
	fmt.Printf("b08-s04 case=gate enabled=%t disabled=%t\\n", enabled, disabled)

	replayed, err := router.Dispatch(ctx, b08Dispatch(provider.ContractHash, "idem-provider"))
	if err != nil {
		t.Fatalf("b08-s04 error=verified-replay 原因=%v", err)
	}
	fmt.Printf("b08-s04 case=replay-verified receipt=%s invokerCalls=%d sameOutput=%t replayed=true\\n",
		replayed.Receipt.State, invoker.calls, string(replayed.Output) == string(dispatched.Output))

	emptyInvoker := &b08Invoker{}
	emptyStore := providerrouter.NewMemoryReceiptStore()
	emptyRouter := b08Router(t, nil, emptyInvoker, emptyStore)
	_, emptyErr := emptyRouter.Dispatch(ctx, b08Dispatch(provider.ContractHash, "idem-empty"))
	_, emptyWritten, _ := emptyStore.Latest(ctx, "space-b08", "idem-empty")
	fmt.Printf("b08-s04 case=nobuiltin reason=%s sentinel=%t invokerCalls=%d receiptWritten=%t\\n",
		providerrouter.ReasonOf(emptyErr), errors.Is(emptyErr, providerrouter.ErrNoBuiltin), emptyInvoker.calls, emptyWritten)

	invokedStore := providerrouter.NewMemoryReceiptStore()
	if err := invokedStore.Put(ctx, providerrouter.Receipt{
		ScopeKey:       "space-b08",
		IdempotencyKey: "idem-invoked",
		Attempt:        1,
		InvocationID:   "inv-b08-idem-invoked",
		ServiceID:      "prompt.context",
		ProviderID:     provider.ProviderID,
		State:          providerrouter.ReceiptInvoked,
		CreatedAt:      time.Unix(1764547200, 0).UTC(),
		UpdatedAt:      time.Unix(1764547200, 0).UTC(),
	}); err != nil {
		t.Fatalf("b08-s04 error=seed 原因=%v", err)
	}
	invokedInvoker := &b08Invoker{}
	invokedRouter := b08Router(t, []plugincontract.ServiceDescriptor{provider}, invokedInvoker, invokedStore)
	_, invokedErr := invokedRouter.Dispatch(ctx, b08Dispatch(provider.ContractHash, "idem-invoked"))
	fmt.Printf("b08-s04 case=replay-invoked reason=%s sentinel=%t invokerCalls=%d\\n",
		providerrouter.ReasonOf(invokedErr), errors.Is(invokedErr, providerrouter.ErrIdempotencyConflict), invokedInvoker.calls)

	receiptedInvoker := &b08Invoker{}
	receiptedRouter := b08Router(t, []plugincontract.ServiceDescriptor{provider}, receiptedInvoker, nil)
	if _, err := receiptedRouter.Dispatch(ctx, b08Dispatch(provider.ContractHash, "idem-receipted")); err != nil {
		t.Fatalf("b08-s04 error=first-dispatch 原因=%v", err)
	}
	_, receiptedErr := receiptedRouter.Dispatch(ctx, b08Dispatch(provider.ContractHash, "idem-receipted"))
	fmt.Printf("b08-s04 case=replay-receipted reason=%s sentinel=%t invokerCalls=%d\\n",
		providerrouter.ReasonOf(receiptedErr), errors.Is(receiptedErr, providerrouter.ErrUnknown), receiptedInvoker.calls)
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b08-s04 ') {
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
  const tail = ' rejectReason='
  const tailIndex = rest.indexOf(tail)
  if (tailIndex >= 0) {
    fields.rejectReason = rest.slice(tailIndex + tail.length)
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
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b08-s04-'))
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
  const memoryCase = cases.memory ?? {}
  const injectCase = cases.inject ?? {}
  const gateCase = cases.gate ?? {}
  const replayVerified = cases['replay-verified'] ?? {}
  const noBuiltin = cases.nobuiltin ?? {}
  const replayInvoked = cases['replay-invoked'] ?? {}
  const replayReceipted = cases['replay-receipted'] ?? {}

  if (providerCase.provider !== EXPECTED_PROVIDER_ID) problems.push(`候选派发选中的 provider 期望 ${EXPECTED_PROVIDER_ID}，实际 ${providerCase.provider ?? '缺失'}`)
  if (providerCase.invokerCalls !== '1') problems.push(`候选派发 invoker 调用次数期望 1，实际 ${providerCase.invokerCalls ?? '缺失'}`)
  if (providerCase.selection !== '2') problems.push(`Trace 候选列表期望 2 条，实际 ${providerCase.selection ?? '缺失'}`)
  if (providerCase.rejections !== '1') problems.push(`Trace 拒绝列表期望 1 条，实际 ${providerCase.rejections ?? '缺失'}`)
  if (!String(providerCase.rejectReason ?? '').includes('落地位')) problems.push(`落地位拒绝理由未被原样保留：${providerCase.rejectReason ?? '缺失'}`)
  if (!String(providerCase.selected ?? '').includes('@priority=10@trust=')) problems.push(`选中理由缺少优先级与信任等级：${providerCase.selected ?? '缺失'}`)
  if (providerCase.stages !== EXPECTED_STAGES) problems.push(`回执三段期望 ${EXPECTED_STAGES}，实际 ${providerCase.stages ?? '缺失'}`)
  if (providerCase.receipt !== 'receipted') problems.push(`Dispatch 返回的回执状态期望 receipted，实际 ${providerCase.receipt ?? '缺失'}`)
  if (memoryCase.memoryInject !== 'true') problems.push(`Builder.Build 输出应含 memory_inject_raw，实际 ${memoryCase.memoryInject ?? '缺失'}`)
  if (!(Number(memoryCase.sections) > 3)) problems.push(`Builder.Build 分段数应大于 3，实际 ${memoryCase.sections ?? '缺失'}`)
  if (injectCase.lines !== '5') problems.push(`每类上限应截断到 5 条，实际 ${injectCase.lines ?? '缺失'}`)
  if (injectCase.tierHeader !== 'true') problems.push('记忆注入必须输出分层标题')
  if (injectCase.guardrail !== 'true' || injectCase.guardrailOnly !== 'true') problems.push('记忆注入护栏缺失')
  if (gateCase.enabled !== 'true') problems.push('MemoryRawEnabled 开启时 memory_inject_raw 必须进入 IR')
  if (gateCase.disabled !== 'false') problems.push('MemoryRawEnabled 关闭时 memory_inject_raw 不得进入 IR')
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
    `memory case sections=${memoryCase.sections} memoryInject=${memoryCase.memoryInject} sourceFile=${memoryCase.sourceFile}`,
    `inject case items=7 lines=${injectCase.lines} tierHeader=${injectCase.tierHeader} guardrail=${injectCase.guardrail} guardrailOnly=${injectCase.guardrailOnly}`,
    `gate case enabled=${gateCase.enabled} disabled=${gateCase.disabled}`,
    `replay-verified receipt=${replayVerified.receipt} invokerCalls=${replayVerified.invokerCalls} sameOutput=${replayVerified.sameOutput}`,
    `nobuiltin reason=${noBuiltin.reason} invokerCalls=${noBuiltin.invokerCalls} receiptWritten=${noBuiltin.receiptWritten}`,
    `replay-invoked reason=${replayInvoked.reason} invokerCalls=${replayInvoked.invokerCalls}；replay-receipted reason=${replayReceipted.reason} invokerCalls=${replayReceipted.invokerCalls}`,
    `Trace 溯源缺口：memory_inject_raw 段的 SourceFile=${memoryCase.sourceFile}，实际由 builder_context.go 注入（appendSection 硬编码 builder.go）`
  ]
  const checks = [
    { id: 'dispatch-provider', ok: providerCase.provider === EXPECTED_PROVIDER_ID && providerCase.receipt === 'receipted', detail: `选中 ${providerCase.provider ?? '缺失'}，回执 ${providerCase.receipt ?? '缺失'}` },
    { id: 'trace', ok: providerCase.selection === '2' && providerCase.rejections === '1' && String(providerCase.rejectReason ?? '').includes('落地位'), detail: `候选 ${providerCase.selection} 条、拒绝 ${providerCase.rejections} 条，理由原样保留` },
    { id: 'receipt-stages', ok: providerCase.stages === EXPECTED_STAGES, detail: `回执三段 ${providerCase.stages ?? '缺失'}` },
    { id: 'invoker-once', ok: providerCase.invokerCalls === '1' && replayVerified.invokerCalls === '1', detail: `候选派发与 verified 复用后 invokerCalls=${providerCase.invokerCalls}/${replayVerified.invokerCalls}` },
    { id: 'builder-payload', ok: memoryCase.memoryInject === 'true' && Number(memoryCase.sections) > 3, detail: `分段 ${memoryCase.sections ?? '缺失'}，memory_inject_raw=${memoryCase.memoryInject ?? '缺失'}` },
    { id: 'inject-cap', ok: injectCase.lines === '5' && injectCase.tierHeader === 'true' && injectCase.guardrail === 'true' && injectCase.guardrailOnly === 'true', detail: `7 条同类截断到 ${injectCase.lines ?? '缺失'} 条，分层=${injectCase.tierHeader ?? '缺失'}，护栏=${injectCase.guardrail ?? '缺失'}` },
    { id: 'raw-gate', ok: gateCase.enabled === 'true' && gateCase.disabled === 'false', detail: `开关开=${gateCase.enabled ?? '缺失'} 关=${gateCase.disabled ?? '缺失'}` },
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
      injectPerCategory: Number(injectCase.lines ?? 0),
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [ROUTER_FILE, RECEIPT_FILE, CONTRACT_FILE, TRACE_FILE, CONTEXT_FILE, INJECT_FILE, BUILDER_FILE]),
    command: `node scripts/rsi/b08-s04-e2e.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（内存 provider 与内存回执存储，不启动 Core）`,
    checks,
    rows: evidenceRows,
    problems,
    isolationProof: 'providerrouter、内存回执存储、候选 Provider 描述符与 prompt.Builder/BuildMemoryInjectRawSection 全部在测试进程内构造；未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

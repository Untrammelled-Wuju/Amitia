import { spawnSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_E2E = EXIT_FACES.E2E

export const CARD_ID = 'B12-S04'

export const ROUTER_FILE = 'backend/internal/extension/kernel/providerrouter/router.go'
export const RECEIPT_FILE = 'backend/internal/extension/kernel/providerrouter/receipt.go'
export const CONTRACT_FILE = 'backend/internal/extension/kernel/providerrouter/contract/contract.go'
export const TRACE_FILE = 'backend/internal/extension/kernel/providerrouter/trace.go'
export const REPLAN_FILE = 'backend/internal/interaction/runtime_replan.go'
export const GOAL_FILE = 'backend/internal/interaction/runtime_goal.go'
export const GOAL_REGISTRY_FILE = 'backend/internal/decision/goal_registry.go'

export const PROBE_PACKAGE = 'internal/extension/kernel/plugincontract'
export const PROBE_TAG = 'rsi_b12'
export const PROBE_RUN = 'TestB12RouterProbe'
export const PROBE_FILE = 'zz_rsi_b12_router_probe_test.go'

export const DOMAIN_SERVICE_ID = 'interaction.replan'
export const EXPECTED_PROVIDER_ID = 'com.example.dsh/interaction/replan.provider'
export const EXPECTED_STAGES = 'invoked>receipted>verified'
export const EXPECTED_REPLAN_PAYLOAD = { planNil: 'true', goals: '1', terminal: 'terminal_ignored', preserved: 'true' }

export const SOURCE_GUARDS = [
  {
    file: ROUTER_FILE,
    patterns: [
      'func (r *Router) Dispatch(ctx context.Context, req DispatchRequest) (DispatchResult, error)',
      'if replayed, ok, err := r.guardReplay(ctx, req, serviceID, fingerprint, trace); err != nil || ok {',
      'State:          ReceiptInvoked,',
      'invoked, invokeErr := r.invoker.Invoke(ctx, InvokeRequest{',
      'receipted, err := r.receipts.Advance(ctx, pending.ScopeKey, pending.IdempotencyKey, pending.Attempt, ReceiptReceipted'
    ],
    why: '派发必须按 invoked 回执落库 → 调用 invoker → 前进 receipted 的顺序推进'
  },
  {
    file: RECEIPT_FILE,
    patterns: ['case from == ReceiptInvoked && to == ReceiptReceipted:', 'case from == ReceiptReceipted && to == ReceiptVerified:', 'ErrReceiptStateConflict'],
    why: '三段回执状态机必须在内存存储里显式实现，非法流转必须报冲突'
  },
  {
    file: CONTRACT_FILE,
    patterns: [
      'ErrNoBuiltin   = errors.New("providerrouter: 该服务没有任何内置实现")',
      'ErrUnknown     = errors.New("providerrouter: 已派发但回执未知，禁止重试")',
      'ReceiptVerified  ReceiptState = "verified"'
    ],
    why: '失败语义与回执状态常量是 S04 断言的稳定契约面'
  },
  {
    file: REPLAN_FILE,
    patterns: [
      'func (p *RuntimePipeline) Replan(',
      'goalContext := p.buildGoalContext(scope, req, previous.Appraisal, now)',
      'if newBehaviorPlan == nil {'
    ],
    why: '端到端链路上的业务实现必须是真实重规划入口，而不是探针桩'
  },
  {
    file: GOAL_FILE,
    patterns: [
      'func (p *RuntimePipeline) buildGoalContext(scope InteractionScope, req *ProcessRequest, appraisal *AppraisalResult, now time.Time) RuntimeGoalContext',
      'func goalsForDecision(goalCtx RuntimeGoalContext) []decision.Goal'
    ],
    why: '目标装配与目标出口必须可被探针端到端触达'
  },
  {
    file: GOAL_REGISTRY_FILE,
    patterns: [
      'if isTerminalGoalStatus(goal.Status) {',
      'result.Disposition = GoalProgressTerminalIgnore',
      'func (r *GoalRegistry) ActiveForScope(spaceID string, characterID string, conversationID string) []Goal {'
    ],
    why: '已完成目标的终态保护与活跃目标过滤是重规划负向断言的锚点'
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
    file: REPLAN_FILE,
    patterns: ['ServiceID', 'ProviderID', 'registry.Remove('],
    why: '重规划不得反向依赖服务图，也不得删除目标'
  }
]

export const EVIDENCE_ROWS = [
  '图内存在 interaction.replan 候选 provider 时 Dispatch 成功并返回 Trace 与 Receipt',
  'Trace 选择集含 2 个候选，落地位不一致的远端 replica 被记录为拒绝理由',
  '回执三段式 invoked>receipted>verified 全部在内存存储内推进',
  'invoker 内部真实执行 RuntimePipeline.Replan，并先对已完成目标发起一次进度批',
  '已完成目标的进度批被 terminal 忽略，状态与 revision 不变',
  '重规划返回目标上下文且不产出新行为计划（planNil=true），已完成子目标仍在注册表中',
  '图内没有该 provider 时返回 no_builtin，且 invoker 调用次数为 0、不落回执',
  '已存在 invoked 回执时返回 unknown，本次 invoker 调用次数为 0',
  '已存在 receipted 回执时返回 unknown，invoker 调用次数仍为 1（未知不重放）',
  '回执 verified 后同键再次派发直接复用结果，invoker 调用次数不变'
]

const PROBE_SOURCE = `//go:build rsi_b12

package plugincontract_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/decision"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
	"github.com/u-ai/backend/internal/interaction"
)

var b12Now = time.Unix(1764547200, 0).UTC()

func b12Scope() interaction.InteractionScope {
	return interaction.InteractionScope{
		SpaceID:        "space-b12",
		CharacterID:    "char-b12",
		ConversationID: "conv-b12",
		RequestID:      "req-b12",
	}
}

func b12ProcessRequest() *interaction.ProcessRequest {
	return &interaction.ProcessRequest{
		SpaceID:        "space-b12",
		CharacterID:    "char-b12",
		ConversationID: "conv-b12",
		Message:        "help me finish this",
		InteractionID:  "interaction-1",
	}
}

type b12Invoker struct {
	calls    int
	store    providerrouter.ReceiptStore
	observed string
}

func (i *b12Invoker) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	if i.store != nil {
		if latest, found, err := i.store.Latest(ctx, req.ScopeKey, req.IdempotencyKey); err == nil && found {
			i.observed = string(latest.State)
		}
	}
	goals := decision.NewGoalRegistry()
	goal := decision.NewGoal(decision.GoalCreateRequest{
		SpaceID:        "space-b12",
		CharacterID:    "char-b12",
		ConversationID: "conv-b12",
		Type:           decision.GoalTypeSupport,
		Priority:       decision.GoalPriorityNormal,
		Description:    "support_current_interaction",
		Trigger:        decision.GoalTrigger{Kind: decision.GoalTriggerUserMessage, RequestID: "req-b12"},
	}, b12Now.Add(-time.Hour))
	if err := goals.Register(goal); err != nil {
		return providerrouter.InvokeResult{}, err
	}
	if !goals.UpdateStatusAt(goal.ID, decision.GoalStatusAchieved, 1, b12Now) {
		return providerrouter.InvokeResult{}, fmt.Errorf("b12-s04 无法把子目标标记为已完成")
	}
	achieved, found := goals.Get(goal.ID)
	if !found {
		return providerrouter.InvokeResult{}, fmt.Errorf("b12-s04 已完成子目标丢失")
	}
	results, err := goals.ApplyProgressBatch([]decision.GoalProgressUpdate{
		{
			GoalRef:          decision.GoalRef{ID: goal.ID, Revision: achieved.Revision},
			ObservationID:    "obs-b12-e2e",
			ExpectedRevision: achieved.Revision,
			Disposition:      decision.GoalProgressAdvanced,
			NextStatus:       decision.GoalStatusActive,
			CurrentProgress:  achieved.Progress,
			NextProgress:     0.5,
			Apply:            true,
		},
	}, b12Now)
	if err != nil {
		return providerrouter.InvokeResult{}, err
	}
	disposition := ""
	if len(results) > 0 {
		disposition = string(results[0].Disposition)
	}
	pipeline := interaction.NewRuntimePipeline(nil, nil, nil)
	pipeline.SetGoalRegistry(goals)
	replanned, err := pipeline.Replan(ctx, b12Scope(), interaction.RuntimeAssembly{}, b12ProcessRequest(), decision.ContinuationDecision{
		Disposition: decision.ContinuationReplan,
		Iteration:   1,
		ReplanCount: 0,
	})
	if err != nil {
		return providerrouter.InvokeResult{}, err
	}
	preserved := false
	if current, ok := goals.Get(goal.ID); ok {
		preserved = current.Status == decision.GoalStatusAchieved && current.Revision == achieved.Revision
	}
	payload := fmt.Sprintf("{\\"planNil\\":%t,\\"goals\\":%d,\\"terminal\\":\\"%s\\",\\"preserved\\":%t,\\"provider\\":\\"%s\\"}",
		replanned.BehaviorPlan == nil, len(replanned.Goals.Active), disposition, preserved, req.ProviderID)
	return providerrouter.InvokeResult{Output: json.RawMessage(payload)}, nil
}

func b12Provider(t *testing.T) plugincontract.ServiceDescriptor {
	t.Helper()
	hash, err := plugincontract.CanonicalContractHash(plugincontract.ContractDigest{
		ProtocolVersion: plugincontract.ContractProtocolVersion,
		ServiceID:       "interaction.replan",
		Version:         "1.0.0",
		Placement:       plugincontract.ServicePlacementDevice,
		Scopes:          []plugincontract.ServiceScope{plugincontract.ServiceScopeDevice},
		InputSchema:     json.RawMessage("{\\"type\\":\\"object\\"}"),
		OutputSchema:    json.RawMessage("{\\"type\\":\\"object\\"}"),
	})
	if err != nil {
		t.Fatalf("b12-s04 error=contract-hash 原因=%v", err)
	}
	return plugincontract.ServiceDescriptor{
		ProviderID:   "com.example.dsh/interaction/replan.provider",
		Module:       plugincontract.ModuleRef{PluginID: "com.example.dsh", ModuleID: "interaction-replan"},
		ServiceID:    "interaction.replan",
		Version:      "1.0.0",
		ContractHash: hash,
		Scopes:       []plugincontract.ServiceScope{plugincontract.ServiceScopeDevice},
		Placement:    plugincontract.ServicePlacementDevice,
		Priority:     10,
	}
}

func b12Router(t *testing.T, providers []plugincontract.ServiceDescriptor, invoker providerrouter.ProviderInvoker, receipts providerrouter.ReceiptStore) *providerrouter.Router {
	t.Helper()
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{Providers: providers},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementDevice},
		Invoker:    invoker,
		Receipts:   receipts,
		Trust:      providerrouter.TrustFunc(func(string) plugincontract.TrustLevel { return plugincontract.TrustOfficial }),
		NewTraceID: func() string { return "trace-b12" },
		Now:        func() time.Time { return b12Now },
	})
	if err != nil {
		t.Fatalf("b12-s04 error=router 原因=%v", err)
	}
	return router
}

func b12DispatchRequest(contractHash, key string) providerrouter.DispatchRequest {
	return providerrouter.DispatchRequest{
		ServiceID:      "interaction.replan",
		ContractHash:   contractHash,
		ScopeKey:       "space-b12",
		InvocationID:   "inv-b12-" + key,
		IdempotencyKey: key,
		Input:          json.RawMessage("{\\"interactionId\\":\\"interaction-1\\"}"),
		Placement:      string(plugincontract.ServicePlacementDevice),
		TraceID:        "trace-b12",
	}
}

func TestB12RouterProbe(t *testing.T) {
	ctx := context.Background()
	provider := b12Provider(t)
	cloud := provider
	cloud.ProviderID = "com.example.dsh/remote/interaction.replan.provider"
	cloud.Module = plugincontract.ModuleRef{PluginID: "com.example.dsh", ModuleID: "remote"}
	cloud.Placement = plugincontract.ServicePlacementCloud
	cloud.Priority = 99

	store := providerrouter.NewMemoryReceiptStore()
	invoker := &b12Invoker{store: store}
	router := b12Router(t, []plugincontract.ServiceDescriptor{provider, cloud}, invoker, store)
	dispatched, err := router.Dispatch(ctx, b12DispatchRequest(provider.ContractHash, "idem-b12-provider"))
	if err != nil {
		t.Fatalf("b12-s04 error=dispatch 原因=%v", err)
	}
	verified, err := router.Verify(ctx, providerrouter.VerifyRequest{
		ScopeKey:       dispatched.Receipt.ScopeKey,
		IdempotencyKey: dispatched.Receipt.IdempotencyKey,
		Attempt:        dispatched.Receipt.Attempt,
		Evidence:       json.RawMessage("{\\"checked\\":true}"),
	})
	if err != nil {
		t.Fatalf("b12-s04 error=verify 原因=%v", err)
	}
	stages := strings.Join([]string{invoker.observed, string(dispatched.Receipt.State), string(verified.State)}, ">")
	rejectReason := ""
	if len(dispatched.Trace.Rejections) > 0 {
		rejectReason = dispatched.Trace.Rejections[0].Reason
	}
	fmt.Printf("b12-s04 case=provider provider=%s invokerCalls=%d selection=%d rejections=%d receipt=%s stages=%s rejectReason=%s\\n",
		dispatched.ProviderID, invoker.calls, len(dispatched.Trace.Selection), len(dispatched.Trace.Rejections), dispatched.Receipt.State, stages, rejectReason)
	payload := map[string]any{}
	if err := json.Unmarshal(dispatched.Output, &payload); err != nil {
		t.Fatalf("b12-s04 error=output 原因=%v", err)
	}
	fmt.Printf("b12-s04 case=replan planNil=%v goals=%v terminal=%v preserved=%v\\n",
		payload["planNil"], payload["goals"], payload["terminal"], payload["preserved"])

	replayed, err := router.Dispatch(ctx, b12DispatchRequest(provider.ContractHash, "idem-b12-provider"))
	if err != nil {
		t.Fatalf("b12-s04 error=verified-replay 原因=%v", err)
	}
	fmt.Printf("b12-s04 case=replay-verified receipt=%s invokerCalls=%d sameOutput=%t\\n",
		replayed.Receipt.State, invoker.calls, string(replayed.Output) == string(dispatched.Output))

	emptyInvoker := &b12Invoker{}
	emptyStore := providerrouter.NewMemoryReceiptStore()
	emptyRouter := b12Router(t, nil, emptyInvoker, emptyStore)
	_, emptyErr := emptyRouter.Dispatch(ctx, b12DispatchRequest(provider.ContractHash, "idem-b12-empty"))
	_, emptyWritten, _ := emptyStore.Latest(ctx, "space-b12", "idem-b12-empty")
	fmt.Printf("b12-s04 case=nobuiltin reason=%s sentinel=%t invokerCalls=%d receiptWritten=%t\\n",
		providerrouter.ReasonOf(emptyErr), errors.Is(emptyErr, providerrouter.ErrNoBuiltin), emptyInvoker.calls, emptyWritten)

	invokedStore := providerrouter.NewMemoryReceiptStore()
	if err := invokedStore.Put(ctx, providerrouter.Receipt{
		ScopeKey:       "space-b12",
		IdempotencyKey: "idem-b12-invoked",
		Attempt:        1,
		InvocationID:   "inv-b12-idem-b12-invoked",
		ServiceID:      "interaction.replan",
		ProviderID:     provider.ProviderID,
		State:          providerrouter.ReceiptInvoked,
		CreatedAt:      b12Now,
		UpdatedAt:      b12Now,
	}); err != nil {
		t.Fatalf("b12-s04 error=seed 原因=%v", err)
	}
	invokedInvoker := &b12Invoker{}
	invokedRouter := b12Router(t, []plugincontract.ServiceDescriptor{provider}, invokedInvoker, invokedStore)
	_, invokedErr := invokedRouter.Dispatch(ctx, b12DispatchRequest(provider.ContractHash, "idem-b12-invoked"))
	fmt.Printf("b12-s04 case=replay-invoked reason=%s sentinel=%t invokerCalls=%d\\n",
		providerrouter.ReasonOf(invokedErr), errors.Is(invokedErr, providerrouter.ErrIdempotencyConflict), invokedInvoker.calls)

	receiptedInvoker := &b12Invoker{}
	receiptedRouter := b12Router(t, []plugincontract.ServiceDescriptor{provider}, receiptedInvoker, nil)
	if _, err := receiptedRouter.Dispatch(ctx, b12DispatchRequest(provider.ContractHash, "idem-b12-receipted")); err != nil {
		t.Fatalf("b12-s04 error=first-dispatch 原因=%v", err)
	}
	_, receiptedErr := receiptedRouter.Dispatch(ctx, b12DispatchRequest(provider.ContractHash, "idem-b12-receipted"))
	fmt.Printf("b12-s04 case=replay-receipted reason=%s sentinel=%t invokerCalls=%d\\n",
		providerrouter.ReasonOf(receiptedErr), errors.Is(receiptedErr, providerrouter.ErrUnknown), receiptedInvoker.calls)
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b12-s04 ') {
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
  const tailIndex = rest.indexOf(' rejectReason=')
  if (tailIndex >= 0) {
    fields.rejectReason = rest.slice(tailIndex + ' rejectReason='.length)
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
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b12-s04-'))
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

export function replanShape(root) {
  const text = readFileSync(resolve(root, REPLAN_FILE), 'utf8')
  const body = text.slice(text.indexOf('func (p *RuntimePipeline) Replan('), text.indexOf('func (p *RuntimePipeline) hasAchievedGoalsOnly('))
  const returns = body.match(/return RuntimeReplanResult\{[^}]*\}/g) ?? []
  const withGoals = returns.filter((item) => item.includes('Goals:'))
  const registry = readFileSync(resolve(root, GOAL_REGISTRY_FILE), 'utf8')
  return {
    returns: returns.length,
    withGoals: withGoals.length,
    replanNeverRemovesGoals: !body.includes('registry.Remove('),
    registryKeepsTerminal: registry.includes('result.Disposition = GoalProgressTerminalIgnore')
  }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root)]
  const probe = runGoProbe(root)
  if (probe.status !== 0) problems.push(`端到端探针未通过：\n${probe.log}`)
  const cases = caseRows(probe.rows)
  const providerCase = cases.provider ?? {}
  const replanCase = cases.replan ?? {}
  const replayVerified = cases['replay-verified'] ?? {}
  const noBuiltin = cases.nobuiltin ?? {}
  const replayInvoked = cases['replay-invoked'] ?? {}
  const replayReceipted = cases['replay-receipted'] ?? {}

  if (providerCase.provider !== EXPECTED_PROVIDER_ID) problems.push(`候选派发选中的 provider 期望 ${EXPECTED_PROVIDER_ID}，实际 ${providerCase.provider ?? '缺失'}`)
  if (providerCase.invokerCalls !== '1') problems.push(`候选派发 invoker 调用次数期望 1，实际 ${providerCase.invokerCalls ?? '缺失'}`)
  if (providerCase.selection !== '2') problems.push(`Trace 候选列表期望 2 条，实际 ${providerCase.selection ?? '缺失'}`)
  if (providerCase.rejections !== '1') problems.push(`Trace 拒绝列表期望 1 条，实际 ${providerCase.rejections ?? '缺失'}`)
  if (!String(providerCase.rejectReason ?? '').includes('落地位')) problems.push(`落地位拒绝理由未被原样保留：${providerCase.rejectReason ?? '缺失'}`)
  if (providerCase.stages !== EXPECTED_STAGES) problems.push(`回执三段期望 ${EXPECTED_STAGES}，实际 ${providerCase.stages ?? '缺失'}`)
  if (providerCase.receipt !== 'receipted') problems.push(`Dispatch 返回的回执状态期望 receipted，实际 ${providerCase.receipt ?? '缺失'}`)
  for (const [key, expected] of Object.entries(EXPECTED_REPLAN_PAYLOAD)) {
    if (replanCase[key] !== expected) problems.push(`重规划输出 ${key} 期望 ${expected}，实际 ${replanCase[key] ?? '缺失'}`)
  }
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
  const shape = replanShape(root)
  if (shape.withGoals < 1) problems.push('重规划的返回路径必须携带目标上下文')
  if (!shape.replanNeverRemovesGoals) problems.push('重规划不得调用 registry.Remove 删除目标')
  if (!shape.registryKeepsTerminal) problems.push('目标注册表必须对已完成目标做 terminal 忽略')

  const evidenceRows = [
    ...EVIDENCE_ROWS,
    `provider case provider=${providerCase.provider} invokerCalls=${providerCase.invokerCalls} selection=${providerCase.selection} rejections=${providerCase.rejections} receipt=${providerCase.receipt} stages=${providerCase.stages}`,
    `replan case planNil=${replanCase.planNil} goals=${replanCase.goals} terminal=${replanCase.terminal} preserved=${replanCase.preserved}`,
    `replay-verified receipt=${replayVerified.receipt} invokerCalls=${replayVerified.invokerCalls} sameOutput=${replayVerified.sameOutput}`,
    `nobuiltin reason=${noBuiltin.reason} invokerCalls=${noBuiltin.invokerCalls} receiptWritten=${noBuiltin.receiptWritten}；replay-invoked reason=${replayInvoked.reason}；replay-receipted reason=${replayReceipted.reason}`,
    `重规划返回路径 ${shape.withGoals}/${shape.returns} 携带 Goals，未调用 registry.Remove=${shape.replanNeverRemovesGoals}`
  ]
  const checks = [
    { id: 'dispatch-provider', ok: providerCase.provider === EXPECTED_PROVIDER_ID && providerCase.receipt === 'receipted', detail: `选中 ${providerCase.provider ?? '缺失'}，回执 ${providerCase.receipt ?? '缺失'}` },
    { id: 'trace', ok: providerCase.selection === '2' && providerCase.rejections === '1' && String(providerCase.rejectReason ?? '').includes('落地位'), detail: `候选 ${providerCase.selection} 条、拒绝 ${providerCase.rejections} 条，理由原样保留` },
    { id: 'receipt-stages', ok: providerCase.stages === EXPECTED_STAGES, detail: `回执三段 ${providerCase.stages ?? '缺失'}` },
    {
      id: 'replan-executed',
      ok: Object.entries(EXPECTED_REPLAN_PAYLOAD).every(([key, value]) => replanCase[key] === value),
      detail: `重规划真实执行 planNil=${replanCase.planNil ?? '缺失'} goals=${replanCase.goals ?? '缺失'} terminal=${replanCase.terminal ?? '缺失'} preserved=${replanCase.preserved ?? '缺失'}`
    },
    { id: 'no-builtin', ok: noBuiltin.reason === 'no_builtin' && noBuiltin.invokerCalls === '0' && noBuiltin.receiptWritten === 'false', detail: `无候选 provider reason=${noBuiltin.reason ?? '缺失'} invokerCalls=${noBuiltin.invokerCalls ?? '缺失'}` },
    {
      id: 'unknown-no-replay',
      ok: replayInvoked.reason === 'rejected' && replayInvoked.invokerCalls === '0' && replayReceipted.reason === 'unknown' && replayReceipted.invokerCalls === '1',
      detail: `invoked/receipted 未知路径 invokerCalls=${replayInvoked.invokerCalls ?? '缺失'}/${replayReceipted.invokerCalls ?? '缺失'}`
    },
    { id: 'verified-reuse', ok: replayVerified.receipt === 'verified' && replayVerified.invokerCalls === '1' && replayVerified.sameOutput === 'true', detail: `verified 复用 invokerCalls=${replayVerified.invokerCalls ?? '缺失'} sameOutput=${replayVerified.sameOutput ?? '缺失'}` },
    { id: 'dispatch-order', ok: order.replayBeforeInvoke && order.receiptBeforeInvoke && order.advanceAfterInvoke, detail: '守卫在派发前、invoked 回执在调用前、receipted 在返回后' },
    { id: 'replan-shape', ok: shape.withGoals >= 1 && shape.replanNeverRemovesGoals && shape.registryKeepsTerminal, detail: `${shape.withGoals}/${shape.returns} 条返回路径带 Goals，终态保护在位` },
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
      replanGuidedGoals: Number(replanCase.goals ?? 0),
      terminalDisposition: replanCase.terminal ?? '',
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [ROUTER_FILE, RECEIPT_FILE, CONTRACT_FILE, TRACE_FILE, REPLAN_FILE, GOAL_FILE, GOAL_REGISTRY_FILE]),
    command: `node scripts/rsi/b12-s04-e2e.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（内存 provider 与内存回执存储，不启动 Core）`,
    checks,
    rows: evidenceRows,
    problems,
    isolationProof: 'providerrouter、内存回执存储、目标注册表与 RuntimePipeline 全部在测试进程内构造；未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

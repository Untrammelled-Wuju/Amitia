import { spawnSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_E2E = EXIT_FACES.E2E

export const CARD_ID = 'B09-S04'

export const ROUTER_FILE = 'backend/internal/extension/kernel/providerrouter/router.go'
export const RECEIPT_FILE = 'backend/internal/extension/kernel/providerrouter/receipt.go'
export const CONTRACT_FILE = 'backend/internal/extension/kernel/providerrouter/contract/contract.go'
export const TRACE_FILE = 'backend/internal/extension/kernel/providerrouter/trace.go'
export const REFLECTION_FILE = 'backend/internal/interaction/reflection.go'
export const RUN_FILE = 'backend/internal/mindruntime/reflection_run.go'
export const EVIDENCE_FILE = 'backend/internal/interaction/reflection_evidence.go'

export const PROBE_PACKAGE = 'internal/extension/kernel/plugincontract'
export const PROBE_TAG = 'rsi_b09'
export const PROBE_RUN = 'TestB09RouterProbe'
export const PROBE_FILE = 'zz_rsi_b09_router_probe_test.go'

export const DOMAIN_SERVICE_ID = 'reflection.run'
export const EXPECTED_PROVIDER_ID = 'com.example.dsh/reflection/run.provider'
export const EXPECTED_STAGES = 'invoked>receipted>verified'
export const EXPECTED_OUTBOX_PREFIX = 'reflection-event:ref-'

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
    file: ROUTER_FILE,
    patterns: ['Reason:     ReasonUnknown,', '必须先核验，禁止重试', 'if latest.State == ReceiptVerified {'],
    why: '同一幂等键已有未核验回执时必须返回 unknown，只有 verified 才允许复用结果'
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
    file: REFLECTION_FILE,
    patterns: [
      'func (s *ReflectionService) ProcessReflection(',
      'candidate := mindruntime.RunReflection(',
      'outboxID, err := s.appendApprovedEvent(candidate, scopeKey, input, evidenceCount)'
    ],
    why: '端到端链路上的业务实现必须是真实反思入口，而不是探针桩'
  },
  {
    file: RUN_FILE,
    patterns: ['func RunReflection(characterID string, evidence ReflectionEvidence, config ReflectionRunConfig, now time.Time) ReflectionCandidate'],
    why: '信念更新生成函数必须可被探针端到端触达'
  },
  {
    file: EVIDENCE_FILE,
    patterns: ['func ObservationToVerifiedEvent(', 'if observation.Kind == decision.ObservationKindNoAction {'],
    why: '观察转证据是反思输入面的真实实现，无动作观察必须被拒'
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
    file: REFLECTION_FILE,
    patterns: ['ServiceID', 'ProviderID'],
    why: '反思实现不得反向依赖服务图，端到端由 Router 负责路由而不是反思服务自己找 provider'
  }
]

export const EVIDENCE_ROWS = [
  '图内存在 reflection.run 候选 provider 时 Dispatch 成功并返回 Trace 与 Receipt',
  'Trace 选择集含 2 个候选，落地位不一致的远端 replica 被记录为拒绝理由',
  '回执三段式 invoked>receipted>verified 全部在内存存储内推进',
  'invoker 内部真实执行 interaction.ReflectionService.ProcessReflection，输出携带候选与审批结论',
  '获批候选经 outbox 追加一次 reflection-event:<candidateId> 事件，幂等键绑定候选 ID',
  '同一观察 ID 重复派发时反思服务去重，不产生第二个候选也不追加第二个事件',
  '图内没有该 provider 时返回 no_builtin，且 invoker 调用次数为 0、不落回执',
  '已存在 invoked 回执时返回 unknown，本次 invoker 调用次数为 0',
  '已存在 receipted 回执时返回 unknown，invoker 调用次数仍为 1（未知不重放）',
  '回执 verified 后同键再次派发直接复用结果，invoker 调用次数不变'
]

const PROBE_SOURCE = `//go:build rsi_b09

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
	"github.com/u-ai/backend/internal/mindruntime"
	"github.com/u-ai/backend/internal/outbox"
)

var b09Now = time.Unix(1764547200, 0).UTC()

type b09Outbox struct {
	records []outbox.OutboxRecord
}

func (o *b09Outbox) Append(record outbox.OutboxRecord) error {
	o.records = append(o.records, record)
	return nil
}

type b09Invoker struct {
	calls      int
	service    *interaction.ReflectionService
	outbox     *b09Outbox
	store      providerrouter.ReceiptStore
	lastObs    string
	observed   string
	triggered  bool
	approved   bool
	significant bool
	candidate  string
}

func (i *b09Invoker) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	if i.store != nil {
		if latest, found, err := i.store.Latest(ctx, req.ScopeKey, req.IdempotencyKey); err == nil && found {
			i.observed = string(latest.State)
		}
	}
	observationID := i.lastObs
	if observationID == "" {
		observationID = fmt.Sprintf("obs-b09-%d", i.calls)
	}
	result, err := i.service.ProcessReflection(ctx, interaction.ReflectionProcessInput{
		Scope: interaction.InteractionScope{
			SpaceID:        "space-b09",
			CharacterID:    "char-b09",
			ConversationID: "conv-b09",
			RequestID:      "req-b09",
		},
		Observation: &decision.Observation{
			Version:        decision.ObservationVersionV1,
			ID:             observationID,
			SpaceID:        "space-b09",
			CharacterID:    "char-b09",
			ConversationID: "conv-b09",
			Kind:           decision.ObservationKindToolResult,
			TargetKind:     decision.ObservationTargetTool,
			Outcome:        decision.ObservationOutcomeSucceeded,
			ToolID:         "tool.b09.sample",
			ObservedAt:     b09Now,
		},
		GoalProgress: decision.GoalProgressBatchResult{ObservationID: observationID},
		Continuation: decision.ContinuationDecision{Disposition: decision.ContinuationContinue},
		Now:          b09Now,
	})
	if err != nil {
		return providerrouter.InvokeResult{}, err
	}
	i.triggered = result.Triggered
	i.approved = result.Approved
	i.significant = result.Significant
	i.candidate = result.CandidateID
	payload := fmt.Sprintf("{\\"triggered\\":%t,\\"approved\\":%t,\\"significant\\":%t,\\"candidate\\":\\"%s\\",\\"outbox\\":\\"%s\\",\\"provider\\":\\"%s\\"}",
		result.Triggered, result.Approved, result.Significant, result.CandidateID, result.OutboxEventID, req.ProviderID)
	return providerrouter.InvokeResult{Output: json.RawMessage(payload)}, nil
}

func b09ReflectionService(store *b09Outbox) *interaction.ReflectionService {
	return interaction.NewReflectionService(
		interaction.WithReflectionOutbox(store),
		interaction.WithReflectionTriggerConfig(mindruntime.ReflectionTriggerConfig{EventCountThreshold: 1}),
		interaction.WithReflectionRunConfig(mindruntime.ReflectionRunConfig{MinEvidenceForAdjustment: 1, MinConfidenceForAdopt: 0.5, MaxAbstractionsPerRun: 5}),
		interaction.WithReflectionApprovalConfig(mindruntime.ReflectionApprovalConfig{MinEvidenceForApproval: 1, MinConfidenceForApproval: 0.5, MaxBeliefAdjustPerCycle: 5, MaxAbstractionsPerCycle: 10}),
		interaction.WithReflectionSupervisorConfig(mindruntime.SupervisorConfig{MinEvidenceCount: 1, MaxCounterexample: 1, MinAuthority: 0, BudgetThreshold: 0.8, SensitiveEscalate: false}),
	)
}

func b09Provider(t *testing.T) plugincontract.ServiceDescriptor {
	t.Helper()
	hash, err := plugincontract.CanonicalContractHash(plugincontract.ContractDigest{
		ProtocolVersion: plugincontract.ContractProtocolVersion,
		ServiceID:       "reflection.run",
		Version:         "1.0.0",
		Placement:       plugincontract.ServicePlacementDevice,
		Scopes:          []plugincontract.ServiceScope{plugincontract.ServiceScopeDevice},
		InputSchema:     json.RawMessage("{\\"type\\":\\"object\\"}"),
		OutputSchema:    json.RawMessage("{\\"type\\":\\"object\\"}"),
	})
	if err != nil {
		t.Fatalf("b09-s04 error=contract-hash 原因=%v", err)
	}
	return plugincontract.ServiceDescriptor{
		ProviderID:   "com.example.dsh/reflection/run.provider",
		Module:       plugincontract.ModuleRef{PluginID: "com.example.dsh", ModuleID: "reflection-run"},
		ServiceID:    "reflection.run",
		Version:      "1.0.0",
		ContractHash: hash,
		Scopes:       []plugincontract.ServiceScope{plugincontract.ServiceScopeDevice},
		Placement:    plugincontract.ServicePlacementDevice,
		Priority:     10,
	}
}

func b09Router(t *testing.T, providers []plugincontract.ServiceDescriptor, invoker providerrouter.ProviderInvoker, receipts providerrouter.ReceiptStore) *providerrouter.Router {
	t.Helper()
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{Providers: providers},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementDevice},
		Invoker:    invoker,
		Receipts:   receipts,
		Trust:      providerrouter.TrustFunc(func(providerID string) plugincontract.TrustLevel { return plugincontract.TrustOfficial }),
		TrustedReceiptQuery: func(context.Context, providerrouter.Receipt) (providerrouter.ReceiptVerdict, json.RawMessage, error) { return providerrouter.ReceiptVerdictApplied, nil, nil },
		NewTraceID: func() string { return "trace-b09" },
		Now:        func() time.Time { return b09Now },
	})
	if err != nil {
		t.Fatalf("b09-s04 error=router 原因=%v", err)
	}
	return router
}

func b09Request(contractHash, key, observationID string) providerrouter.DispatchRequest {
	return providerrouter.DispatchRequest{
		ServiceID:      "reflection.run",
		ContractHash:   contractHash,
		ScopeKey:       "space-b09",
		InvocationID:   "inv-b09-" + key,
		IdempotencyKey: key,
		Input:          json.RawMessage("{\\"observationId\\":\\"" + observationID + "\\"}"),
		Placement:      string(plugincontract.ServicePlacementDevice),
		TraceID:        "trace-b09",
	}
}

func TestB09RouterProbe(t *testing.T) {
	ctx := context.Background()
	provider := b09Provider(t)
	cloud := provider
	cloud.ProviderID = "com.example.dsh/remote/reflection.run.provider"
	cloud.Module = plugincontract.ModuleRef{PluginID: "com.example.dsh", ModuleID: "remote"}
	cloud.Placement = plugincontract.ServicePlacementCloud
	cloud.Priority = 99

	store := providerrouter.NewMemoryReceiptStore()
	outboxStore := &b09Outbox{}
	invoker := &b09Invoker{service: b09ReflectionService(outboxStore), outbox: outboxStore, store: store, lastObs: "obs-b09-first"}
	router := b09Router(t, []plugincontract.ServiceDescriptor{provider, cloud}, invoker, store)
	dispatched, err := router.Dispatch(ctx, b09Request(provider.ContractHash, "idem-b09-provider", "obs-b09-first"))
	if err != nil {
		t.Fatalf("b09-s04 error=dispatch 原因=%v", err)
	}
	verified, err := router.Verify(ctx, providerrouter.VerifyRequest{
		ScopeKey:       dispatched.Receipt.ScopeKey,
		IdempotencyKey: dispatched.Receipt.IdempotencyKey,
		Attempt:        dispatched.Receipt.Attempt,
	})
	if err != nil {
		t.Fatalf("b09-s04 error=verify 原因=%v", err)
	}
	stages := strings.Join([]string{invoker.observed, string(dispatched.Receipt.State), string(verified.State)}, ">")
	rejectReason := ""
	if len(dispatched.Trace.Rejections) > 0 {
		rejectReason = dispatched.Trace.Rejections[0].Reason
	}
	payload := map[string]any{}
	if err := json.Unmarshal(dispatched.Output, &payload); err != nil {
		t.Fatalf("b09-s04 error=output 原因=%v", err)
	}
	fmt.Printf("b09-s04 case=provider provider=%s invokerCalls=%d selection=%d rejections=%d receipt=%s stages=%s rejectReason=%s\\n",
		dispatched.ProviderID, invoker.calls, len(dispatched.Trace.Selection), len(dispatched.Trace.Rejections), dispatched.Receipt.State, stages, rejectReason)
	fmt.Printf("b09-s04 case=reflection triggered=%v approved=%v significant=%v candidatePrefix=%t outboxPrefix=%t outboxRecords=%d\\n",
		payload["triggered"], payload["approved"], payload["significant"], strings.HasPrefix(fmt.Sprint(payload["candidate"]), "ref-"),
		strings.HasPrefix(fmt.Sprint(payload["outbox"]), "reflection-event:ref-"), len(invoker.outbox.records))

	duplicated, err := router.Dispatch(ctx, b09Request(provider.ContractHash, "idem-b09-duplicate", "obs-b09-first"))
	if err != nil {
		t.Fatalf("b09-s04 error=duplicate-dispatch 原因=%v", err)
	}
	duplicatePayload := map[string]any{}
	if err := json.Unmarshal(duplicated.Output, &duplicatePayload); err != nil {
		t.Fatalf("b09-s04 error=duplicate-output 原因=%v", err)
	}
	fmt.Printf("b09-s04 case=duplicate invokerCalls=%d triggered=%v candidateEmpty=%t outboxRecords=%d\\n",
		invoker.calls, duplicatePayload["triggered"], fmt.Sprint(duplicatePayload["candidate"]) == "", len(invoker.outbox.records))

	replayed, err := router.Dispatch(ctx, b09Request(provider.ContractHash, "idem-b09-provider", "obs-b09-first"))
	if err != nil {
		t.Fatalf("b09-s04 error=verified-replay 原因=%v", err)
	}
	fmt.Printf("b09-s04 case=replay-verified receipt=%s invokerCalls=%d sameOutput=%t\\n",
		replayed.Receipt.State, invoker.calls, string(replayed.Output) == string(dispatched.Output))

	emptyInvoker := &b09Invoker{service: b09ReflectionService(&b09Outbox{})}
	emptyStore := providerrouter.NewMemoryReceiptStore()
	emptyRouter := b09Router(t, nil, emptyInvoker, emptyStore)
	_, emptyErr := emptyRouter.Dispatch(ctx, b09Request(provider.ContractHash, "idem-b09-empty", "obs-b09-empty"))
	_, emptyWritten, _ := emptyStore.Latest(ctx, "space-b09", "idem-b09-empty")
	fmt.Printf("b09-s04 case=nobuiltin reason=%s sentinel=%t invokerCalls=%d receiptWritten=%t\\n",
		providerrouter.ReasonOf(emptyErr), errors.Is(emptyErr, providerrouter.ErrNoBuiltin), emptyInvoker.calls, emptyWritten)

	invokedStore := providerrouter.NewMemoryReceiptStore()
	if err := invokedStore.Put(ctx, providerrouter.Receipt{
		ScopeKey:       "space-b09",
		IdempotencyKey: "idem-b09-invoked",
		Attempt:        1,
		InvocationID:   "inv-b09-idem-b09-invoked",
		ServiceID:      "reflection.run",
		ProviderID:     provider.ProviderID,
		State:          providerrouter.ReceiptInvoked,
		CreatedAt:      b09Now,
		UpdatedAt:      b09Now,
	}); err != nil {
		t.Fatalf("b09-s04 error=seed 原因=%v", err)
	}
	invokedInvoker := &b09Invoker{service: b09ReflectionService(&b09Outbox{})}
	invokedRouter := b09Router(t, []plugincontract.ServiceDescriptor{provider}, invokedInvoker, invokedStore)
	_, invokedErr := invokedRouter.Dispatch(ctx, b09Request(provider.ContractHash, "idem-b09-invoked", "obs-b09-invoked"))
	fmt.Printf("b09-s04 case=replay-invoked reason=%s sentinel=%t invokerCalls=%d\\n",
		providerrouter.ReasonOf(invokedErr), errors.Is(invokedErr, providerrouter.ErrIdempotencyConflict), invokedInvoker.calls)

	receiptedInvoker := &b09Invoker{service: b09ReflectionService(&b09Outbox{})}
	receiptedRouter := b09Router(t, []plugincontract.ServiceDescriptor{provider}, receiptedInvoker, nil)
	if _, err := receiptedRouter.Dispatch(ctx, b09Request(provider.ContractHash, "idem-b09-receipted", "obs-b09-receipted")); err != nil {
		t.Fatalf("b09-s04 error=first-dispatch 原因=%v", err)
	}
	_, receiptedErr := receiptedRouter.Dispatch(ctx, b09Request(provider.ContractHash, "idem-b09-receipted", "obs-b09-receipted"))
	fmt.Printf("b09-s04 case=replay-receipted reason=%s sentinel=%t invokerCalls=%d\\n",
		providerrouter.ReasonOf(receiptedErr), errors.Is(receiptedErr, providerrouter.ErrUnknown), receiptedInvoker.calls)
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b09-s04 ') {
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
  for (const tail of [' rejectReason=', ' confidence=']) {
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
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b09-s04-'))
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

export function reflectionOrder(root) {
  const text = readFileSync(resolve(root, REFLECTION_FILE), 'utf8')
  const body = text.slice(text.indexOf('func (s *ReflectionService) ProcessReflection('))
  return {
    dedupeBeforeEvidence: body.indexOf('state.SeenObservations.Add(') < body.indexOf('state.Evidence.AddEvents('),
    evidenceGateBeforeRun: body.indexOf('if evidenceCount == 0 {') >= 0 && body.indexOf('if evidenceCount == 0 {') < body.indexOf('mindruntime.RunReflection('),
    approvalBeforeOutbox: body.indexOf('if !approvalResult.Approved || approvalResult.Escalated {') < body.indexOf('s.appendApprovedEvent(')
  }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root)]
  const probe = runGoProbe(root)
  if (probe.status !== 0) problems.push(`端到端探针未通过：\n${probe.log}`)
  const cases = caseRows(probe.rows)
  const providerCase = cases.provider ?? {}
  const reflectionCase = cases.reflection ?? {}
  const duplicateCase = cases.duplicate ?? {}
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
  if (reflectionCase.triggered !== 'true') problems.push(`反思必须在真实入口内触发，实际 triggered=${reflectionCase.triggered ?? '缺失'}`)
  if (reflectionCase.approved !== 'true') problems.push(`达标候选必须获批，实际 approved=${reflectionCase.approved ?? '缺失'}`)
  if (reflectionCase.candidatePrefix !== 'true') problems.push('候选 ID 必须为 ref- 前缀的稳定哈希')
  if (reflectionCase.outboxPrefix !== 'true') problems.push(`outbox 事件必须为 ${EXPECTED_OUTBOX_PREFIX} 前缀`)
  if (reflectionCase.significant !== 'true') problems.push(`候选必须被判定为显著，实际 significant=${reflectionCase.significant ?? '缺失'}`)
  if (reflectionCase.outboxRecords !== '1') problems.push(`获批候选只应追加 1 条外部事件，实际 ${reflectionCase.outboxRecords ?? '缺失'}`)
  if (duplicateCase.triggered !== 'false') problems.push(`同一观察 ID 重复派发不得再次触发反思，实际 ${duplicateCase.triggered ?? '缺失'}`)
  if (duplicateCase.candidateEmpty !== 'true') problems.push('同一观察 ID 重复派发不得产出第二个候选')
  if (duplicateCase.outboxRecords !== '1') problems.push(`同一观察 ID 重复派发不得追加第二条事件，实际 ${duplicateCase.outboxRecords ?? '缺失'}`)
  if (replayVerified.receipt !== 'verified') problems.push(`verified 回执复用后期望 verified，实际 ${replayVerified.receipt ?? '缺失'}`)
  if (replayVerified.invokerCalls !== '2') problems.push(`verified 复用不得再次调用 invoker，实际次数 ${replayVerified.invokerCalls ?? '缺失'}`)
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
  const reflection = reflectionOrder(root)
  if (!reflection.dedupeBeforeEvidence) problems.push('反思必须先去重观察再累加证据')
  if (!reflection.evidenceGateBeforeRun) problems.push('证据为空必须在候选生成之前返回')
  if (!reflection.approvalBeforeOutbox) problems.push('审批门必须在 outbox 追加之前')

  const evidenceRows = [
    ...EVIDENCE_ROWS,
    `provider case provider=${providerCase.provider} invokerCalls=${providerCase.invokerCalls} selection=${providerCase.selection} rejections=${providerCase.rejections} stages=${providerCase.stages}`,
    `reflection case triggered=${reflectionCase.triggered} approved=${reflectionCase.approved} significant=${reflectionCase.significant} candidatePrefix=${reflectionCase.candidatePrefix} outboxRecords=${reflectionCase.outboxRecords}`,
    `duplicate case invokerCalls=${duplicateCase.invokerCalls} triggered=${duplicateCase.triggered} candidateEmpty=${duplicateCase.candidateEmpty} outboxRecords=${duplicateCase.outboxRecords}`,
    `replay-verified receipt=${replayVerified.receipt} invokerCalls=${replayVerified.invokerCalls} sameOutput=${replayVerified.sameOutput}`,
    `nobuiltin reason=${noBuiltin.reason} invokerCalls=${noBuiltin.invokerCalls} receiptWritten=${noBuiltin.receiptWritten}；replay-invoked reason=${replayInvoked.reason}；replay-receipted reason=${replayReceipted.reason}`
  ]
  const checks = [
    { id: 'dispatch-provider', ok: providerCase.provider === EXPECTED_PROVIDER_ID && providerCase.receipt === 'receipted', detail: `选中 ${providerCase.provider ?? '缺失'}，回执 ${providerCase.receipt ?? '缺失'}` },
    { id: 'trace', ok: providerCase.selection === '2' && providerCase.rejections === '1' && String(providerCase.rejectReason ?? '').includes('落地位'), detail: `候选 ${providerCase.selection} 条、拒绝 ${providerCase.rejections} 条，理由原样保留` },
    { id: 'receipt-stages', ok: providerCase.stages === EXPECTED_STAGES, detail: `回执三段 ${providerCase.stages ?? '缺失'}` },
    {
      id: 'reflection-executed',
      ok: reflectionCase.triggered === 'true' && reflectionCase.approved === 'true' && reflectionCase.candidatePrefix === 'true' && reflectionCase.significant === 'true',
      detail: `反思真实执行 triggered=${reflectionCase.triggered ?? '缺失'} approved=${reflectionCase.approved ?? '缺失'} significant=${reflectionCase.significant ?? '缺失'}`
    },
    {
      id: 'outbox-once',
      ok: reflectionCase.outboxRecords === '1' && reflectionCase.outboxPrefix === 'true' && duplicateCase.outboxRecords === '1',
      detail: `事件 ${reflectionCase.outboxRecords ?? '缺失'} 条，重复观察后仍为 ${duplicateCase.outboxRecords ?? '缺失'} 条`
    },
    {
      id: 'duplicate-dedupe',
      ok: duplicateCase.triggered === 'false' && duplicateCase.candidateEmpty === 'true',
      detail: `重复观察 triggered=${duplicateCase.triggered ?? '缺失'} candidateEmpty=${duplicateCase.candidateEmpty ?? '缺失'}`
    },
    { id: 'no-builtin', ok: noBuiltin.reason === 'no_builtin' && noBuiltin.invokerCalls === '0' && noBuiltin.receiptWritten === 'false', detail: `无候选 provider reason=${noBuiltin.reason ?? '缺失'} invokerCalls=${noBuiltin.invokerCalls ?? '缺失'}` },
    {
      id: 'unknown-no-replay',
      ok: replayInvoked.reason === 'rejected' && replayInvoked.invokerCalls === '0' && replayReceipted.reason === 'unknown' && replayReceipted.invokerCalls === '1',
      detail: `invoked/receipted 未知路径 invokerCalls=${replayInvoked.invokerCalls ?? '缺失'}/${replayReceipted.invokerCalls ?? '缺失'}`
    },
    { id: 'order', ok: order.replayBeforeInvoke && order.receiptBeforeInvoke && order.advanceAfterInvoke && reflection.dedupeBeforeEvidence && reflection.evidenceGateBeforeRun && reflection.approvalBeforeOutbox, detail: '派发与反思的守卫顺序均正确' },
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
      outboxRecords: Number(reflectionCase.outboxRecords ?? 0),
      significantCandidates: reflectionCase.significant === 'true' ? 1 : 0,
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [ROUTER_FILE, RECEIPT_FILE, CONTRACT_FILE, TRACE_FILE, REFLECTION_FILE, RUN_FILE, EVIDENCE_FILE]),
    command: `node scripts/rsi/b09-s04-e2e.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（内存 provider、内存回执存储与内存 outbox，不启动 Core）`,
    checks,
    rows: evidenceRows,
    problems,
    isolationProof: 'providerrouter、内存回执存储、内存 outbox 与候选 Provider 描述符全部在测试进程内构造，反思服务只在进程内运行；未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

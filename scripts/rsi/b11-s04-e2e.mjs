import { spawnSync } from 'node:child_process'
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_E2E = EXIT_FACES.E2E

export const CARD_ID = 'B11-S04'

export const ROUTER_FILE = 'backend/internal/extension/kernel/providerrouter/router.go'
export const RECEIPT_FILE = 'backend/internal/extension/kernel/providerrouter/receipt.go'
export const CONTRACT_FILE = 'backend/internal/extension/kernel/providerrouter/contract/contract.go'
export const TRACE_FILE = 'backend/internal/extension/kernel/providerrouter/trace.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const RELATIONSHIP_UPDATE_FILE = 'backend/internal/relationship/engine_update.go'
export const PSYCHE_PLUGIN_RUNTIME_FILE = 'plugins-code/psyche/src/runtime/index.mjs'
export const PERSONALITY_COMPILER_FILE = 'backend/internal/personality/compiler.go'
export const RETIRED_PSYCHE_ROOT_FILES = [
  'backend/internal/psyche/compiler.go',
  'backend/internal/psyche/runtime.go',
  'backend/internal/psyche/model.go'
]
export const PROBE_PACKAGE = 'internal/extension/kernel/providerrouter'
export const PROBE_TAG = 'rsi_b11'
export const PROBE_RUN = 'TestB11RouterProbe'
export const PROBE_FILE = 'zz_rsi_b11_router_probe_test.go'

export const DOMAIN_SERVICE_ID = 'emotion.state'
export const EXPECTED_PROVIDER_ID = 'com.example.dsh/candidate/emotion.state.provider'
export const EXPECTED_REJECTED_PROVIDER_ID = 'com.example.dsh/remote/emotion.state.provider'
export const EXPECTED_STAGES = 'invoked>receipted>verified'
export const EXPECTED_REJECT_REASON = '落地位 "cloud" 与请求要求的 "device" 不一致'
export const EXPECTED_TRACE_ID = 'trace-b11'
export const EXPECTED_CASE_COUNT = 3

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
    patterns: ['Reason:    ReasonNoBuiltin,', 'func (r *Router) applyPlacementGate(', '落地位 %q 与请求要求的 %q 不一致'],
    why: '无内置实现必须返回 noBuiltin，且落地位闸给出可追溯的拒绝理由'
  },
  {
    file: RECEIPT_FILE,
    patterns: [
      'func (s *MemoryReceiptStore) Advance(ctx context.Context, scopeKey, idempotencyKey string, attempt int, to ReceiptState, output, evidence json.RawMessage) (Receipt, error)',
      'case from == ReceiptInvoked && to == ReceiptReceipted:',
      'case from == ReceiptReceipted && to == ReceiptVerified:',
      'ErrReceiptStateConflict'
    ],
    why: '三段回执状态机必须在内存存储里显式实现'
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
    file: TRACE_FILE,
    patterns: ['type Trace = contract.Trace', 'func traceWithSelection(trace Trace, candidates []Candidate) Trace', 'func ValidateTrace(trace Trace) error'],
    why: 'Trace 必须携带候选列表与身份三元组'
  },
  {
    file: RELATIONSHIP_UPDATE_FILE,
    patterns: ['func UpdateRelationship(input UpdateInput) UpdateResult {'],
    why: '关系演化核心保留在 internal/relationship，不越权写盘'
  },
  {
    file: SPEC_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"'],
    why: '情绪与关系状态域没有 CoreCapabilitySpec，S04 只借通用派发面而不伪造内置身份'
  },
  {
    file: PERSONALITY_COMPILER_FILE,
    patterns: ['func CompilePersonalityTemplate(name, presetID, gender string) string {'],
    why: 'psyche 根包删除后，人格编译入口保留在 internal/personality/compiler.go'
  },
  {
    file: PSYCHE_PLUGIN_RUNTIME_FILE,
    patterns: ['function advance(state, appraisal, at) {'],
    why: '心理状态演化由 plugins-code/psyche 插件运行时提供'
  }
]

export const ABSENT_GUARDS = [
  {
    file: ROUTER_FILE,
    patterns: ['go func(', 'os.WriteFile(', 'os.Remove('],
    why: '派发不得异步绕开回执，也不得落盘'
  },
  {
    file: RECEIPT_FILE,
    patterns: ['DELETE FROM', 'Delete('],
    why: '回执不可删除，未知状态不得被抹除后重放'
  },
  {
    file: SPEC_FILE,
    patterns: ['"emotion.state"', '"relationship.state"'],
    why: '情绪与关系域没有内置声明，任何 ServiceID 出现都意味着内置被伪造'
  },
  {
    file: PERSONALITY_COMPILER_FILE,
    patterns: ['os.WriteFile(', 'os.Remove('],
    why: '人格编译为纯计算，不得落盘'
  }
]

export const EVIDENCE_ROWS = [
  '图内存在 emotion.state provider 时 Dispatch 成功并返回 Trace 与 Receipt',
  'Trace 选择集含 2 个候选，选中理由为 provider@priority=10@trust=user_trusted',
  '落地位不一致的 cloud replica 在 Trace 中被记录为 placement 拒绝，理由原样保留',
  '回执三段式 invoked>receipted>verified 全部在内存存储内推进',
  'invoker 在 invoked 回执已落库后才被调用，调用次数为 1',
  '未核验（receipted/invoked）回执同键重放时返回 reason=unknown 与 ErrUnknown，invoker 不再被调用',
  '回执 verified 后同键再次派发直接复用结果，invoker 调用次数不变',
  '图内没有 emotion.state provider 时返回 no_builtin，且 invoker 调用次数为 0',
  '派发顺序保证幂等守卫在调用前、invoked 回执在调用前、receipted 在返回后',
  '全程内存实现：未启动 Core、未读写 AmitiaData、未修改任何情绪或关系数据'
]

const PROBE_SOURCE = `//go:build rsi_b11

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
)

type b11Invoker struct {
	calls    int
	store    providerrouter.ReceiptStore
	observed string
}

func (i *b11Invoker) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	if i.store != nil {
		if latest, found, err := i.store.Latest(ctx, req.ScopeKey, req.IdempotencyKey); err == nil && found {
			i.observed = string(latest.State)
		}
	}
	return providerrouter.InvokeResult{
		Output:  json.RawMessage("{\\"valence\\":0.42,\\"provider\\":\\"" + req.ProviderID + "\\"}"),
		Receipt: json.RawMessage("{\\"stage\\":\\"invoke\\",\\"providerId\\":\\"" + req.ProviderID + "\\"}"),
	}, nil
}

func b11Trust(providerID string) plugincontract.TrustLevel {
	if strings.HasPrefix(providerID, "builtin.") {
		return plugincontract.TrustOfficial
	}
	return plugincontract.TrustUserTrusted
}

func b11Provider(id, moduleID string, placement plugincontract.ServicePlacement, priority int) plugincontract.ServiceDescriptor {
	return plugincontract.ServiceDescriptor{
		ProviderID: id,
		Module:     plugincontract.ModuleRef{PluginID: "com.example.dsh", ModuleID: moduleID},
		ServiceID:  "emotion.state",
		Version:    "1.0.0",
		Scopes:     []plugincontract.ServiceScope{plugincontract.ServiceScopeDevice, plugincontract.ServiceScopeConversation},
		Placement:  placement,
		Priority:   priority,
	}
}

func b11Router(t *testing.T, providers []plugincontract.ServiceDescriptor, invoker providerrouter.ProviderInvoker, receipts providerrouter.ReceiptStore) *providerrouter.Router {
	t.Helper()
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{Providers: providers},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementDevice},
		Invoker:    invoker,
		Receipts:   receipts,
		Trust:      providerrouter.TrustFunc(b11Trust),
		TrustedReceiptQuery: func(context.Context, providerrouter.Receipt) (providerrouter.ReceiptVerdict, json.RawMessage, error) { return providerrouter.ReceiptVerdictApplied, nil, nil },
		NewTraceID: func() string { return "trace-b11" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b11-s04 error=router 原因=%v", err)
	}
	return router
}

func b11Request(key string) providerrouter.DispatchRequest {
	return providerrouter.DispatchRequest{
		ServiceID:      "emotion.state",
		ScopeKey:       "space-b11",
		InvocationID:   "inv-b11-" + key,
		IdempotencyKey: key,
		Input:          json.RawMessage("{\\"roleId\\":\\"alpha\\"}"),
		Placement:      string(plugincontract.ServicePlacementDevice),
		TraceID:        "trace-b11",
	}
}

func TestB11RouterProbe(t *testing.T) {
	ctx := context.Background()
	device := b11Provider("com.example.dsh/candidate/emotion.state.provider", "candidate", plugincontract.ServicePlacementDevice, 10)
	cloud := b11Provider("com.example.dsh/remote/emotion.state.provider", "remote", plugincontract.ServicePlacementCloud, 99)

	store := providerrouter.NewMemoryReceiptStore()
	invoker := &b11Invoker{store: store}
	router := b11Router(t, []plugincontract.ServiceDescriptor{device, cloud}, invoker, store)
	dispatched, err := router.Dispatch(ctx, b11Request("idem-emo"))
	if err != nil {
		t.Fatalf("b11-s04 error=dispatch 原因=%v", err)
	}
	verified, err := router.Verify(ctx, providerrouter.VerifyRequest{
		ScopeKey:       dispatched.Receipt.ScopeKey,
		IdempotencyKey: dispatched.Receipt.IdempotencyKey,
		Attempt:        dispatched.Receipt.Attempt,
	})
	if err != nil {
		t.Fatalf("b11-s04 error=verify 原因=%v", err)
	}
	replayed, err := router.Dispatch(ctx, b11Request("idem-emo"))
	if err != nil {
		t.Fatalf("b11-s04 error=verified-replay 原因=%v", err)
	}
	stages := strings.Join([]string{invoker.observed, string(dispatched.Receipt.State), string(verified.State)}, ">")
	selected := ""
	for _, candidate := range dispatched.Trace.Selection {
		if candidate.ProviderID == dispatched.ProviderID {
			selected = fmt.Sprintf("%s@priority=%d@trust=%s", candidate.ProviderID, candidate.Priority, candidate.Trust)
		}
	}
	rejectedBy, rejectReason := "", ""
	if len(dispatched.Trace.Rejections) > 0 {
		rejectedBy = dispatched.Trace.Rejections[0].ProviderID
		rejectReason = dispatched.Trace.Rejections[0].Reason
	}
	fmt.Printf("b11-s04 case=routed provider=%s service=%s receipt=%s traceId=%s invokerCalls=%d observedAtInvoke=%s selection=%d rejections=%d stages=%s selected=%s replayReceipt=%s replayInvokerCalls=%d sameOutput=%t rejectedBy=%s rejectReason=%s\\n",
		dispatched.ProviderID, dispatched.Trace.ServiceID, dispatched.Receipt.State, dispatched.Trace.TraceID, invoker.calls, invoker.observed, len(dispatched.Trace.Selection), len(dispatched.Trace.Rejections), stages, selected, replayed.Receipt.State, invoker.calls, string(replayed.Output) == string(dispatched.Output), rejectedBy, rejectReason)

	unknownStore := providerrouter.NewMemoryReceiptStore()
	unknownInvoker := &b11Invoker{store: unknownStore}
	unknownRouter := b11Router(t, []plugincontract.ServiceDescriptor{device}, unknownInvoker, unknownStore)
	if _, err := unknownRouter.Dispatch(ctx, b11Request("idem-unknown")); err != nil {
		t.Fatalf("b11-s04 error=first-dispatch 原因=%v", err)
	}
	callsBeforeReplay := unknownInvoker.calls
	_, unknownErr := unknownRouter.Dispatch(ctx, b11Request("idem-unknown"))
	fmt.Printf("b11-s04 case=unknown reason=%s sentinel=%t invokerCallsBefore=%d invokerCallsAfter=%d\\n", providerrouter.ReasonOf(unknownErr), errors.Is(unknownErr, providerrouter.ErrUnknown), callsBeforeReplay, unknownInvoker.calls)

	emptyInvoker := &b11Invoker{}
	emptyRouter := b11Router(t, nil, emptyInvoker, nil)
	_, noBuiltinErr := emptyRouter.Dispatch(ctx, b11Request("idem-empty"))
	fmt.Printf("b11-s04 case=nobuiltin reason=%s sentinel=%t invokerCalls=%d\\n", providerrouter.ReasonOf(noBuiltinErr), errors.Is(noBuiltinErr, providerrouter.ErrNoBuiltin), emptyInvoker.calls)
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function retiredPsycheRootProblems(root) {
  const problems = []
  for (const file of RETIRED_PSYCHE_ROOT_FILES) {
    if (existsSync(resolve(root, file))) problems.push(`${file} 应按 psyche 迁移删除，不得复活`)
  }
  return problems
}

export function parseRows(log, prefix = 'b11-s04 ') {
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
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b11-s04-'))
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
  const problems = [...validateSource(root), ...retiredPsycheRootProblems(root)]
  const probe = runGoProbe(root)
  if (probe.status !== 0) problems.push(`端到端探针未通过：\n${probe.log}`)
  const cases = caseRows(probe.rows)
  const routed = cases.routed ?? {}
  const unknown = cases.unknown ?? {}
  const noBuiltin = cases.nobuiltin ?? {}

  if (Object.keys(cases).length !== EXPECTED_CASE_COUNT) problems.push(`端到端路径期望 ${EXPECTED_CASE_COUNT} 条`)
  if (routed.provider !== EXPECTED_PROVIDER_ID) problems.push(`选中的 provider 期望 ${EXPECTED_PROVIDER_ID}`)
  if (routed.service !== DOMAIN_SERVICE_ID) problems.push(`Trace ServiceID 期望 ${DOMAIN_SERVICE_ID}`)
  if (routed.invokerCalls !== '1' || routed.replayInvokerCalls !== '1') problems.push('invoker 调用次数异常')
  if (routed.observedAtInvoke !== 'invoked') problems.push('invoker 执行时回执未处于 invoked')
  if (routed.selection !== '2' || routed.rejections !== '1' || routed.rejectedBy !== EXPECTED_REJECTED_PROVIDER_ID) problems.push('Trace 候选/拒绝数异常')
  if (routed.rejectReason !== EXPECTED_REJECT_REASON) problems.push('落地位拒绝理由未被原样保留')
  if (!String(routed.selected ?? '').includes('@priority=10@trust=user_trusted')) problems.push('Trace 选中理由不完整')
  if (routed.stages !== EXPECTED_STAGES || routed.receipt !== 'receipted' || routed.traceId !== EXPECTED_TRACE_ID || routed.replayReceipt !== 'verified' || routed.sameOutput !== 'true') {
    problems.push('回执状态推进或 verified 复用异常')
  }
  if (unknown.reason !== 'unknown' || unknown.sentinel !== 'true' || unknown.invokerCallsBefore !== '1' || unknown.invokerCallsAfter !== '1') {
    problems.push('unknown 重放阻断异常')
  }
  if (noBuiltin.reason !== 'no_builtin' || noBuiltin.sentinel !== 'true' || noBuiltin.invokerCalls !== '0') {
    problems.push('无内置路径异常')
  }

  const order = dispatchOrder(root)
  if (!order.replayBeforeInvoke || !order.receiptBeforeInvoke || !order.advanceAfterInvoke) {
    problems.push('Dispatch 派发顺序不符合守卫要求')
  }

  const evidenceRows = [
    ...EVIDENCE_ROWS,
    `routed provider=${routed.provider} invokerCalls=${routed.invokerCalls} selection=${routed.selection} rejections=${routed.rejections} stages=${routed.stages}`,
    `routed selected=${routed.selected} rejectedBy=${routed.rejectedBy} rejectReason=${routed.rejectReason}`,
    `replay-verified receipt=${routed.replayReceipt} replayInvokerCalls=${routed.replayInvokerCalls} sameOutput=${routed.sameOutput}`,
    `replay-unknown reason=${unknown.reason} sentinel=${unknown.sentinel} invokerCalls=${unknown.invokerCallsBefore}->${unknown.invokerCallsAfter}`,
    `nobuiltin reason=${noBuiltin.reason} sentinel=${noBuiltin.sentinel} invokerCalls=${noBuiltin.invokerCalls}`
  ]
  const checks = [
    { id: 'dispatch-routed', ok: routed.provider === EXPECTED_PROVIDER_ID && routed.receipt === 'receipted' && routed.service === DOMAIN_SERVICE_ID, detail: `选中 ${routed.provider ?? '缺失'}` },
    { id: 'trace', ok: routed.selection === '2' && routed.rejections === '1' && routed.rejectReason === EXPECTED_REJECT_REASON && String(routed.selected ?? '').includes('@priority=10@trust=user_trusted'), detail: `候选 ${routed.selection} 条、拒绝 ${routed.rejections} 条` },
    { id: 'receipt-stages', ok: routed.stages === EXPECTED_STAGES, detail: `回执三段 ${routed.stages ?? '缺失'}` },
    { id: 'invoker-once', ok: routed.invokerCalls === '1' && routed.replayInvokerCalls === '1' && routed.sameOutput === 'true', detail: '首次派发 1 次 + verified 复用 0 次' },
    { id: 'unknown-no-replay', ok: unknown.reason === 'unknown' && unknown.sentinel === 'true' && unknown.invokerCallsBefore === '1' && unknown.invokerCallsAfter === '1', detail: `未核验重放阻断 reason=${unknown.reason}` },
    { id: 'no-builtin', ok: noBuiltin.reason === 'no_builtin' && noBuiltin.sentinel === 'true' && noBuiltin.invokerCalls === '0', detail: `无内置 reason=${noBuiltin.reason}` },
    { id: 'dispatch-order', ok: order.replayBeforeInvoke && order.receiptBeforeInvoke && order.advanceAfterInvoke, detail: '守卫在派发前、invoked 回执在调用前、receipted 在返回后' },
    { id: 'three-cases', ok: Object.keys(cases).length === EXPECTED_CASE_COUNT, detail: `进程内路径 ${Object.keys(cases).length} 条` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: { cases: Object.keys(cases).length, dispatch: 1, unknownBlocked: 1, noBuiltin: 1, invokerCalls: Number(routed.invokerCalls ?? 0), replayInvokerCalls: Number(routed.replayInvokerCalls ?? 0), builtinDeclaration: 'NoBuiltin' },
    sourceHash: sourceHash(root, [ROUTER_FILE, RECEIPT_FILE, CONTRACT_FILE, TRACE_FILE, SPEC_FILE, RELATIONSHIP_UPDATE_FILE, PERSONALITY_COMPILER_FILE, PSYCHE_PLUGIN_RUNTIME_FILE]),
    command: `node scripts/rsi/b11-s04-e2e.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（内存 provider 与内存回执存储，不启动 Core）`,
    checks,
    rows: evidenceRows,
    problems,
    isolationProof: 'providerrouter、内存回执存储与 invoker 全部在测试进程内构造；未启动 Core、未读写 AmitiaData'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

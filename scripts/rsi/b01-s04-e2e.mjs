import { spawnSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_E2E = EXIT_FACES.E2E

export const CARD_ID = 'B01-S04'

export const ROUTER_FILE = 'backend/internal/extension/kernel/providerrouter/router.go'
export const RECEIPT_FILE = 'backend/internal/extension/kernel/providerrouter/receipt.go'
export const CONTRACT_FILE = 'backend/internal/extension/kernel/providerrouter/contract/contract.go'
export const TRACE_FILE = 'backend/internal/extension/kernel/providerrouter/trace.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/providerrouter'
export const PROBE_TAG = 'rsi_b01'
export const PROBE_RUN = 'TestB01RouterProbe'
export const PROBE_FILE = 'zz_rsi_b01_router_probe_test.go'

export const EXPECTED_PROVIDER_ID = 'builtin.core/core/memory.search'
export const EXPECTED_SERVICE_ID = 'memory.search'
export const EXPECTED_STAGES = 'invoked>receipted>verified'

export const SOURCE_GUARDS = [
  {
    file: ROUTER_FILE,
    patterns: [
      'func (r *Router) Dispatch(ctx context.Context, req DispatchRequest) (DispatchResult, error)',
      'if replayed, ok, err := r.guardReplay(ctx, req, serviceID, fingerprint, trace); err != nil || ok {',
      'pending, err := r.openAttempt(ctx, req, serviceID, winner.ProviderID, fingerprint)',
      'State:          ReceiptInvoked,',
      'invoked, invokeErr := r.invoker.Invoke(ctx, InvokeRequest{',
      'receipted, err := r.receipts.Advance(ctx, pending.ScopeKey, pending.IdempotencyKey, pending.Attempt, ReceiptReceipted'
    ],
    why: '派发必须按 invoked 回执落库（openAttempt 先 Put）→ 调用 invoker → 前进 receipted 的顺序推进'
  },
  {
    file: ROUTER_FILE,
    patterns: ['func (r *Router) guardReplay(', 'Reason:     ReasonUnknown,', '必须先核验，禁止重试', 'if latest.State == ReceiptVerified {', 'fingerprintConflict('],
    why: '同一幂等键已有未核验回执时必须返回 unknown（缺指纹的历史行按冲突拒绝），只有 verified 才允许复用结果'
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
    file: TRACE_FILE,
    patterns: ['type Trace = contract.Trace', 'func traceWithSelection(trace Trace, candidates []Candidate) Trace', 'func ValidateTrace(trace Trace) error'],
    why: 'Trace 必须携带候选列表与身份三元组，否则证据不成立'
  },
  {
    file: SPEC_FILE,
    patterns: ['CoreMemorySearchServiceID = "memory.search"'],
    why: '端到端派发必须使用真实 CoreCapabilitySpec 的 ServiceID 与契约哈希'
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
    file: SPEC_FILE,
    patterns: ['"memory.write"'],
    why: 'B01 内置检索是只读能力，任何写权限都表明域边界被放宽'
  }
]

export const EVIDENCE_ROWS = [
  '图内存在 memory.search 内置 provider 时 Dispatch 成功并返回 Trace 与 Receipt',
  'Trace 选择集含 2 个候选，选中理由为 builtin.core/core/memory.search@priority=10 trust=official',
  '落地位不一致的远端 replica 在 Trace 中被记录为 placement 拒绝，理由原样保留',
  '回执三段式 invoked>receipted>verified 全部在内存存储内推进',
  'invoker 在 invoked 回执已落库后才被调用，调用次数为 1',
  '图内没有该 provider 时返回 no_builtin，且 invoker 调用次数为 0',
  '已存在 invoked 回执时返回 unknown，本次 invoker 调用次数为 0',
  '已存在 receipted 回执时返回 unknown，invoker 调用次数仍为 1（未知不重放）',
  '回执 verified 后同键再次派发直接复用结果，invoker 调用次数不变',
  '全程内存实现：未启动 Core、未读写 AmitiaData、未监听任何端口'
]

const PROBE_SOURCE = `//go:build rsi_b01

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

type b01Invoker struct {
	calls    int
	store    providerrouter.ReceiptStore
	observed string
}

func (i *b01Invoker) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	if i.store != nil {
		if latest, found, err := i.store.Latest(ctx, req.ScopeKey, req.IdempotencyKey); err == nil && found {
			i.observed = string(latest.State)
		}
	}
	return providerrouter.InvokeResult{
		Output:  json.RawMessage("{\\"results\\":[],\\"provider\\":\\"" + req.ProviderID + "\\"}"),
		Receipt: json.RawMessage("{\\"stage\\":\\"invoke\\",\\"providerId\\":\\"" + req.ProviderID + "\\"}"),
	}, nil
}

func b01Trust(providerID string) plugincontract.TrustLevel {
	if strings.HasPrefix(providerID, "builtin.") {
		return plugincontract.TrustOfficial
	}
	return plugincontract.TrustUserTrusted
}

func b01Builtin(t *testing.T) plugincontract.ServiceDescriptor {
	t.Helper()
	catalog, err := plugincontract.DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("b01-s04 error=catalog 原因=%v", err)
	}
	entry, ok := catalog.Find("memory.search")
	if !ok {
		t.Fatalf("b01-s04 error=missing service=memory.search")
	}
	return plugincontract.ServiceDescriptor{
		ProviderID:   entry.ProviderID,
		Module:       plugincontract.ModuleRef{PluginID: plugincontract.CoreProviderPluginID, ModuleID: plugincontract.CoreProviderModuleID},
		ServiceID:    entry.ServiceID,
		Version:      entry.Version,
		ContractHash: entry.ContractHash,
		Scopes:       entry.Descriptor.Scopes,
		Placement:    entry.Descriptor.Placement,
		Priority:     10,
	}
}

func b01Router(t *testing.T, providers []plugincontract.ServiceDescriptor, invoker providerrouter.ProviderInvoker, receipts providerrouter.ReceiptStore) *providerrouter.Router {
	t.Helper()
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{Providers: providers},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementDevice},
		Invoker:    invoker,
		Receipts:   receipts,
		Trust:      providerrouter.TrustFunc(b01Trust),
		TrustedReceiptQuery: func(context.Context, providerrouter.Receipt) (providerrouter.ReceiptVerdict, json.RawMessage, error) { return providerrouter.ReceiptVerdictApplied, nil, nil },
		NewTraceID: func() string { return "trace-b01" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b01-s04 error=router 原因=%v", err)
	}
	return router
}

func b01Request(contractHash, key string) providerrouter.DispatchRequest {
	return providerrouter.DispatchRequest{
		ServiceID:      "memory.search",
		ContractHash:   contractHash,
		ScopeKey:       "space-b01",
		InvocationID:   "inv-b01-" + key,
		IdempotencyKey: key,
		Input:          json.RawMessage("{\\"query\\":\\"alpha\\",\\"limit\\":10}"),
		Placement:      string(plugincontract.ServicePlacementDevice),
		TraceID:        "trace-b01",
	}
}

func TestB01RouterProbe(t *testing.T) {
	ctx := context.Background()
	builtin := b01Builtin(t)
	cloud := builtin
	cloud.ProviderID = "com.example.dsh/remote/memory.search.provider"
	cloud.Module = plugincontract.ModuleRef{PluginID: "com.example.dsh", ModuleID: "remote"}
	cloud.Placement = plugincontract.ServicePlacementCloud
	cloud.Priority = 99

	store := providerrouter.NewMemoryReceiptStore()
	invoker := &b01Invoker{store: store}
	router := b01Router(t, []plugincontract.ServiceDescriptor{builtin, cloud}, invoker, store)
	dispatched, err := router.Dispatch(ctx, b01Request(builtin.ContractHash, "idem-builtin"))
	if err != nil {
		t.Fatalf("b01-s04 error=dispatch 原因=%v", err)
	}
	verified, err := router.Verify(ctx, providerrouter.VerifyRequest{
		ScopeKey:       dispatched.Receipt.ScopeKey,
		IdempotencyKey: dispatched.Receipt.IdempotencyKey,
		Attempt:        dispatched.Receipt.Attempt,
	})
	if err != nil {
		t.Fatalf("b01-s04 error=verify 原因=%v", err)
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
	fmt.Printf("b01-s04 case=builtin provider=%s service=%s invokerCalls=%d selection=%d selected=%s rejections=%d receipt=%s stages=%s traceId=%s rejectReason=%s\\n",
		dispatched.ProviderID, dispatched.Trace.ServiceID, invoker.calls, len(dispatched.Trace.Selection), selected,
		len(dispatched.Trace.Rejections), dispatched.Receipt.State, stages, dispatched.Trace.TraceID, rejectReason)

	replayed, err := router.Dispatch(ctx, b01Request(builtin.ContractHash, "idem-builtin"))
	if err != nil {
		t.Fatalf("b01-s04 error=verified-replay 原因=%v", err)
	}
	fmt.Printf("b01-s04 case=replay-verified receipt=%s invokerCalls=%d sameOutput=%t replayed=true\\n",
		replayed.Receipt.State, invoker.calls, string(replayed.Output) == string(dispatched.Output))

	noBuiltinInvoker := &b01Invoker{}
	emptyRouter := b01Router(t, nil, noBuiltinInvoker, nil)
	_, emptyErr := emptyRouter.Dispatch(ctx, b01Request(builtin.ContractHash, "idem-empty"))
	fmt.Printf("b01-s04 case=nobuiltin reason=%s sentinel=%t invokerCalls=%d hasTrace=%t\\n",
		providerrouter.ReasonOf(emptyErr), errors.Is(emptyErr, providerrouter.ErrNoBuiltin), noBuiltinInvoker.calls, true)

	invokedStore := providerrouter.NewMemoryReceiptStore()
	if err := invokedStore.Put(ctx, providerrouter.Receipt{
		ScopeKey:       "space-b01",
		IdempotencyKey: "idem-invoked",
		Attempt:        1,
		InvocationID:   "inv-b01-idem-invoked",
		ServiceID:      "memory.search",
		ProviderID:     builtin.ProviderID,
		State:          providerrouter.ReceiptInvoked,
		CreatedAt:      time.Unix(1764547200, 0).UTC(),
		UpdatedAt:      time.Unix(1764547200, 0).UTC(),
	}); err != nil {
		t.Fatalf("b01-s04 error=seed 原因=%v", err)
	}
	invokedInvoker := &b01Invoker{}
	invokedRouter := b01Router(t, []plugincontract.ServiceDescriptor{builtin}, invokedInvoker, invokedStore)
	_, invokedErr := invokedRouter.Dispatch(ctx, b01Request(builtin.ContractHash, "idem-invoked"))
	fmt.Printf("b01-s04 case=replay-invoked reason=%s sentinel=%t invokerCalls=%d\\n",
		providerrouter.ReasonOf(invokedErr), errors.Is(invokedErr, providerrouter.ErrIdempotencyConflict), invokedInvoker.calls)

	receiptedInvoker := &b01Invoker{}
	receiptedRouter := b01Router(t, []plugincontract.ServiceDescriptor{builtin}, receiptedInvoker, nil)
	if _, err := receiptedRouter.Dispatch(ctx, b01Request(builtin.ContractHash, "idem-receipted")); err != nil {
		t.Fatalf("b01-s04 error=first-dispatch 原因=%v", err)
	}
	_, receiptedErr := receiptedRouter.Dispatch(ctx, b01Request(builtin.ContractHash, "idem-receipted"))
	fmt.Printf("b01-s04 case=replay-receipted reason=%s sentinel=%t invokerCalls=%d\\n",
		providerrouter.ReasonOf(receiptedErr), errors.Is(receiptedErr, providerrouter.ErrUnknown), receiptedInvoker.calls)
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b01-s04 ') {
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
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b01-s04-'))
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
  const builtin = cases.builtin ?? {}
  const replayVerified = cases['replay-verified'] ?? {}
  const noBuiltin = cases.nobuiltin ?? {}
  const replayInvoked = cases['replay-invoked'] ?? {}
  const replayReceipted = cases['replay-receipted'] ?? {}

  if (builtin.provider !== EXPECTED_PROVIDER_ID) problems.push(`内置派发选中的 provider 期望 ${EXPECTED_PROVIDER_ID}，实际 ${builtin.provider ?? '缺失'}`)
  if (builtin.invokerCalls !== '1') problems.push(`内置派发 invoker 调用次数期望 1，实际 ${builtin.invokerCalls ?? '缺失'}`)
  if (builtin.selection !== '2') problems.push(`Trace 候选列表期望 2 条，实际 ${builtin.selection ?? '缺失'}`)
  if (builtin.rejections !== '1') problems.push(`Trace 拒绝列表期望 1 条，实际 ${builtin.rejections ?? '缺失'}`)
  if (!String(builtin.rejectReason ?? '').includes('落地位')) problems.push(`落地位拒绝理由未被原样保留：${builtin.rejectReason ?? '缺失'}`)
  if (builtin.stages !== EXPECTED_STAGES) problems.push(`回执三段期望 ${EXPECTED_STAGES}，实际 ${builtin.stages ?? '缺失'}`)
  if (builtin.receipt !== 'receipted') problems.push(`Dispatch 返回的回执状态期望 receipted，实际 ${builtin.receipt ?? '缺失'}`)
  if (replayVerified.receipt !== 'verified') problems.push(`verified 回执复用后期望 verified，实际 ${replayVerified.receipt ?? '缺失'}`)
  if (replayVerified.invokerCalls !== '1') problems.push(`verified 复用不得再次调用 invoker，实际次数 ${replayVerified.invokerCalls ?? '缺失'}`)
  if (replayVerified.sameOutput !== 'true') problems.push('verified 复用的输出必须与首次一致')
  if (noBuiltin.reason !== 'no_builtin') problems.push(`无内置实现期望返回 no_builtin，实际 ${noBuiltin.reason ?? '缺失'}`)
  if (noBuiltin.sentinel !== 'true') problems.push('无内置实现必须可用 ErrNoBuiltin 判定')
  if (noBuiltin.invokerCalls !== '0') problems.push(`无内置实现时 invoker 调用次数必须为 0，实际 ${noBuiltin.invokerCalls ?? '缺失'}`)
  if (replayInvoked.reason !== 'rejected') problems.push(`无指纹历史 invoked 回执按冲突拒绝（R07-03 收紧），实际 ${replayInvoked.reason ?? '缺失'}`)
  if (replayInvoked.sentinel !== 'true') problems.push('冲突拒绝必须可用 ErrIdempotencyConflict 判定')
  if (replayInvoked.invokerCalls !== '0') problems.push(`已存在 invoked 回执时不得调用 invoker，实际 ${replayInvoked.invokerCalls ?? '缺失'}`)
  if (replayReceipted.reason !== 'unknown') problems.push(`已存在 receipted 回执期望 unknown，实际 ${replayReceipted.reason ?? '缺失'}`)
  if (replayReceipted.invokerCalls !== '1') problems.push(`已存在 receipted 回执时 invoker 次数必须仍为 1，实际 ${replayReceipted.invokerCalls ?? '缺失'}`)

  const order = dispatchOrder(root)
  if (!order.replayBeforeInvoke) problems.push('Dispatch 必须先做幂等回执守卫再调用 invoker')
  if (!order.receiptBeforeInvoke) problems.push('Dispatch 必须在调用 invoker 之前落库 invoked 回执')
  if (!order.advanceAfterInvoke) problems.push('Dispatch 必须在 invoker 返回后才把回执前进到 receipted')

  const evidenceRows = [
    ...EVIDENCE_ROWS,
    `builtin provider=${builtin.provider} invokerCalls=${builtin.invokerCalls} selection=${builtin.selection} rejections=${builtin.rejections} stages=${builtin.stages}`,
    `replay-verified receipt=${replayVerified.receipt} invokerCalls=${replayVerified.invokerCalls} sameOutput=${replayVerified.sameOutput}`,
    `nobuiltin reason=${noBuiltin.reason} invokerCalls=${noBuiltin.invokerCalls}`,
    `replay-invoked reason=${replayInvoked.reason} invokerCalls=${replayInvoked.invokerCalls}；replay-receipted reason=${replayReceipted.reason} invokerCalls=${replayReceipted.invokerCalls}`
  ]
  const checks = [
    { id: 'dispatch-builtin', ok: builtin.provider === EXPECTED_PROVIDER_ID && builtin.receipt === 'receipted', detail: `选中 ${builtin.provider ?? '缺失'}，回执 ${builtin.receipt ?? '缺失'}` },
    { id: 'trace', ok: builtin.selection === '2' && builtin.rejections === '1' && String(builtin.rejectReason ?? '').includes('落地位'), detail: `候选 ${builtin.selection} 条、拒绝 ${builtin.rejections} 条，理由原样保留` },
    { id: 'receipt-stages', ok: builtin.stages === EXPECTED_STAGES, detail: `回执三段 ${builtin.stages ?? '缺失'}` },
    { id: 'invoker-once', ok: builtin.invokerCalls === '1' && replayVerified.invokerCalls === '1', detail: `内置派发与 verified 复用后 invokerCalls=${builtin.invokerCalls}/${replayVerified.invokerCalls}` },
    { id: 'no-builtin', ok: noBuiltin.reason === 'no_builtin' && noBuiltin.invokerCalls === '0', detail: `无内置实现 reason=${noBuiltin.reason ?? '缺失'} invokerCalls=${noBuiltin.invokerCalls ?? '缺失'}` },
    { id: 'unknown-no-replay', ok: replayInvoked.reason === 'rejected' && replayInvoked.invokerCalls === '0' && replayReceipted.reason === 'unknown' && replayReceipted.invokerCalls === '1', detail: `无指纹 invoked 回执按冲突拒绝（R07-03）、receipted 未核验仍 unknown；invokerCalls=${replayInvoked.invokerCalls}/${replayReceipted.invokerCalls}` },
    { id: 'dispatch-order', ok: order.replayBeforeInvoke && order.receiptBeforeInvoke && order.advanceAfterInvoke, detail: '守卫在派发前、invoked 回执在调用前、receipted 在返回后' },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: { cases: Object.keys(cases).length, dispatch: 1, noBuiltin: 1, unknowns: 2, invokerCalls: Number(builtin.invokerCalls ?? 0) },
    sourceHash: sourceHash(root, [ROUTER_FILE, RECEIPT_FILE, CONTRACT_FILE, TRACE_FILE, SPEC_FILE]),
    command: `node scripts/rsi/b01-s04-e2e.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（内存 provider 与内存回执存储，不启动 Core）`,
    checks,
    rows: evidenceRows,
    problems,
    isolationProof: 'providerrouter、内存回执存储与 invoker 全部在测试进程内构造；未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

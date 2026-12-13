import { spawnSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_E2E = EXIT_FACES.E2E

export const CARD_ID = 'B06-S04'

export const ROUTER_FILE = 'backend/internal/extension/kernel/providerrouter/router.go'
export const RECEIPT_FILE = 'backend/internal/extension/kernel/providerrouter/receipt.go'
export const CONTRACT_FILE = 'backend/internal/extension/kernel/providerrouter/contract/contract.go'
export const TRACE_FILE = 'backend/internal/extension/kernel/providerrouter/trace.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const WORLDBOOK_FILE = 'backend/internal/devicemesh/business/worldbook.go'
export const KNOWLEDGE_READER_FILE = 'backend/internal/knowledge/reader.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/providerrouter'
export const PROBE_TAG = 'rsi_b06'
export const PROBE_RUN = 'TestB06RouterProbe'
export const PROBE_FILE = 'zz_rsi_b06_router_probe_test.go'

export const DOMAIN_SERVICE_ID = 'knowledge.search'
export const EXPECTED_PROVIDER_ID = 'com.example.dsh/candidate/knowledge.search.provider'
export const EXPECTED_REJECTED_PROVIDER_ID = 'com.example.dsh/remote/knowledge.search.provider'
export const EXPECTED_STAGES = 'invoked>receipted>verified'
export const EXPECTED_REJECT_REASON = '落地位 "cloud" 与请求要求的 "device" 不一致'
export const EXPECTED_TRACE_ID = 'trace-b06'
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
    why: 'Trace 必须携带候选列表与身份三元组'
  },
  {
    file: WORLDBOOK_FILE,
    patterns: ['receiptID := "worldbook/" + input.RequestID', 'Kind: "worldbook", ID: rule.ID, RoleID: storageRole'],
    why: '世界书写入入口具备 worldbook/<requestId> 幂等检查点与 CAS 版本约束'
  },
  {
    file: SPEC_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"'],
    why: '世界书与知识库域没有 CoreCapabilitySpec，S04 只借通用派发面而不伪造内置身份'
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
    patterns: ['"knowledge.search"', '"worldbook.match"'],
    why: '世界书与知识库域没有内置声明，任何 ServiceID 出现都意味着内置被伪造'
  },
  {
    file: KNOWLEDGE_READER_FILE,
    patterns: ['os.Open(', 'os.WriteFile('],
    why: '知识库原文阅读器只读解析单元，不得读写本地文件'
  }
]

export const EVIDENCE_ROWS = [
  '图内存在 knowledge.search provider 时 Dispatch 成功并返回 Trace 与 Receipt',
  'Trace 选择集含 2 个候选，选中理由为 provider@priority=10@trust=user_trusted',
  '落地位不一致的 cloud replica 在 Trace 中被记录为 placement 拒绝，理由原样保留',
  '回执三段式 invoked>receipted>verified 全部在内存存储内推进',
  'invoker 在 invoked 回执已落库后才被调用，调用次数为 1',
  '未核验（receipted/invoked）回执同键重放时返回 reason=unknown 与 ErrUnknown，invoker 不再被调用',
  '回执 verified 后同键再次派发直接复用结果，invoker 调用次数不变',
  '图内没有 knowledge.search provider 时返回 no_builtin，且 invoker 调用次数为 0',
  '派发顺序保证幂等守卫在调用前、invoked 回执在调用前、receipted 在返回后',
  '全程内存实现：未启动 Core、未读写 AmitiaData、未监听任何端口'
]

const PROBE_SOURCE = `//go:build rsi_b06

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

type b06Invoker struct {
	calls    int
	store    providerrouter.ReceiptStore
	observed string
}

func (i *b06Invoker) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	if i.store != nil {
		if latest, found, err := i.store.Latest(ctx, req.ScopeKey, req.IdempotencyKey); err == nil && found {
			i.observed = string(latest.State)
		}
	}
	return providerrouter.InvokeResult{
		Output:  json.RawMessage("{\\"query\\":\\"worldbook\\",\\"provider\\":\\"" + req.ProviderID + "\\"}"),
		Receipt: json.RawMessage("{\\"stage\\":\\"invoke\\",\\"providerId\\":\\"" + req.ProviderID + "\\"}"),
	}, nil
}

func b06Trust(providerID string) plugincontract.TrustLevel {
	if strings.HasPrefix(providerID, "builtin.") {
		return plugincontract.TrustOfficial
	}
	return plugincontract.TrustUserTrusted
}

func b06Provider(id, moduleID string, placement plugincontract.ServicePlacement, priority int) plugincontract.ServiceDescriptor {
	return plugincontract.ServiceDescriptor{
		ProviderID: id,
		Module:     plugincontract.ModuleRef{PluginID: "com.example.dsh", ModuleID: moduleID},
		ServiceID:  "knowledge.search",
		Version:    "1.0.0",
		Scopes:     []plugincontract.ServiceScope{plugincontract.ServiceScopeDevice, plugincontract.ServiceScopeConversation},
		Placement:  placement,
		Priority:   priority,
	}
}

func b06Router(t *testing.T, providers []plugincontract.ServiceDescriptor, invoker providerrouter.ProviderInvoker, receipts providerrouter.ReceiptStore) *providerrouter.Router {
	t.Helper()
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{Providers: providers},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementDevice},
		Invoker:    invoker,
		Receipts:   receipts,
		Trust:      providerrouter.TrustFunc(b06Trust),
		TrustedReceiptQuery: func(context.Context, providerrouter.Receipt) (providerrouter.ReceiptVerdict, json.RawMessage, error) { return providerrouter.ReceiptVerdictApplied, nil, nil },
		NewTraceID: func() string { return "trace-b06" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b06-s04 error=router 原因=%v", err)
	}
	return router
}

func b06Request(key string) providerrouter.DispatchRequest {
	return providerrouter.DispatchRequest{
		ServiceID:      "knowledge.search",
		ScopeKey:       "space-b06",
		InvocationID:   "inv-b06-" + key,
		IdempotencyKey: key,
		Input:          json.RawMessage("{\\"query\\":\\"worldbook\\",\\"limit\\":8}"),
		Placement:      string(plugincontract.ServicePlacementDevice),
		TraceID:        "trace-b06",
	}
}

func TestB06RouterProbe(t *testing.T) {
	ctx := context.Background()
	device := b06Provider("com.example.dsh/candidate/knowledge.search.provider", "candidate", plugincontract.ServicePlacementDevice, 10)
	cloud := b06Provider("com.example.dsh/remote/knowledge.search.provider", "remote", plugincontract.ServicePlacementCloud, 99)

	store := providerrouter.NewMemoryReceiptStore()
	invoker := &b06Invoker{store: store}
	router := b06Router(t, []plugincontract.ServiceDescriptor{device, cloud}, invoker, store)
	dispatched, err := router.Dispatch(ctx, b06Request("idem-search"))
	if err != nil {
		t.Fatalf("b06-s04 error=dispatch 原因=%v", err)
	}
	verified, err := router.Verify(ctx, providerrouter.VerifyRequest{
		ScopeKey:       dispatched.Receipt.ScopeKey,
		IdempotencyKey: dispatched.Receipt.IdempotencyKey,
		Attempt:        dispatched.Receipt.Attempt,
	})
	if err != nil {
		t.Fatalf("b06-s04 error=verify 原因=%v", err)
	}
	stages := strings.Join([]string{invoker.observed, string(dispatched.Receipt.State), string(verified.State)}, ">")
	selected := ""
	for _, candidate := range dispatched.Trace.Selection {
		if candidate.ProviderID == dispatched.ProviderID {
			selected = fmt.Sprintf("%s@priority=%d@trust=%s", candidate.ProviderID, candidate.Priority, candidate.Trust)
		}
	}
	rejectReason := ""
	rejectedBy := ""
	if len(dispatched.Trace.Rejections) > 0 {
		rejectReason = dispatched.Trace.Rejections[0].Reason
		rejectedBy = dispatched.Trace.Rejections[0].ProviderID
	}
	callsAfterDispatch := invoker.calls
	replayed, err := router.Dispatch(ctx, b06Request("idem-search"))
	if err != nil {
		t.Fatalf("b06-s04 error=verified-replay 原因=%v", err)
	}
	fmt.Printf("b06-s04 case=routed provider=%s service=%s invokerCalls=%d selection=%d selected=%s rejections=%d rejectedBy=%s receipt=%s stages=%s traceId=%s replayReceipt=%s replayInvokerCalls=%d sameOutput=%t rejectReason=%s\\n",
		dispatched.ProviderID, dispatched.Trace.ServiceID, callsAfterDispatch, len(dispatched.Trace.Selection), selected,
		len(dispatched.Trace.Rejections), rejectedBy, dispatched.Receipt.State, stages, dispatched.Trace.TraceID,
		replayed.Receipt.State, invoker.calls, string(replayed.Output) == string(dispatched.Output), rejectReason)

	unverifiedStore := providerrouter.NewMemoryReceiptStore()
	unverifiedInvoker := &b06Invoker{store: unverifiedStore}
	unverifiedRouter := b06Router(t, []plugincontract.ServiceDescriptor{device}, unverifiedInvoker, unverifiedStore)
	if _, err := unverifiedRouter.Dispatch(ctx, b06Request("idem-unverified")); err != nil {
		t.Fatalf("b06-s04 error=first-unverified 原因=%v", err)
	}
	callsBeforeUnknown := unverifiedInvoker.calls
	_, unknownErr := unverifiedRouter.Dispatch(ctx, b06Request("idem-unverified"))
	fmt.Printf("b06-s04 case=unknown reason=%s sentinel=%t invokerCallsBefore=%d invokerCallsAfter=%d\\n",
		providerrouter.ReasonOf(unknownErr), errors.Is(unknownErr, providerrouter.ErrUnknown), callsBeforeUnknown, unverifiedInvoker.calls)

	emptyInvoker := &b06Invoker{}
	emptyRouter := b06Router(t, nil, emptyInvoker, nil)
	_, emptyErr := emptyRouter.Dispatch(ctx, b06Request("idem-empty"))
	fmt.Printf("b06-s04 case=nobuiltin reason=%s sentinel=%t invokerCalls=%d\\n",
		providerrouter.ReasonOf(emptyErr), errors.Is(emptyErr, providerrouter.ErrNoBuiltin), emptyInvoker.calls)
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b06-s04 ') {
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
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b06-s04-'))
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
  const routed = cases.routed ?? {}
  const unknown = cases.unknown ?? {}
  const noBuiltin = cases.nobuiltin ?? {}

  if (Object.keys(cases).length !== EXPECTED_CASE_COUNT) problems.push(`端到端路径期望 ${EXPECTED_CASE_COUNT} 条，实际 ${Object.keys(cases).length} 条`)
  if (routed.provider !== EXPECTED_PROVIDER_ID) problems.push(`选中的 provider 期望 ${EXPECTED_PROVIDER_ID}，实际 ${routed.provider ?? '缺失'}`)
  if (routed.service !== DOMAIN_SERVICE_ID) problems.push(`Trace ServiceID 期望 ${DOMAIN_SERVICE_ID}，实际 ${routed.service ?? '缺失'}`)
  if (routed.invokerCalls !== '1') problems.push(`首次派发 invoker 调用次数期望 1，实际 ${routed.invokerCalls ?? '缺失'}`)
  if (routed.replayInvokerCalls !== '1') problems.push(`verified 复用后累计调用次数期望 1，实际 ${routed.replayInvokerCalls ?? '缺失'}`)
  if (routed.selection !== '2') problems.push(`Trace 候选列表期望 2 条，实际 ${routed.selection ?? '缺失'}`)
  if (routed.rejections !== '1') problems.push(`Trace 拒绝列表期望 1 条，实际 ${routed.rejections ?? '缺失'}`)
  if (routed.rejectedBy !== EXPECTED_REJECTED_PROVIDER_ID) problems.push(`被拒候选期望 ${EXPECTED_REJECTED_PROVIDER_ID}，实际 ${routed.rejectedBy ?? '缺失'}`)
  if (routed.rejectReason !== EXPECTED_REJECT_REASON) problems.push(`落地位拒绝理由不符：期望「${EXPECTED_REJECT_REASON}」，实际「${routed.rejectReason ?? '缺失'}」`)
  if (!String(routed.selected ?? '').includes('@priority=10@trust=user_trusted')) problems.push(`Trace 选中理由不完整：${routed.selected ?? '缺失'}`)
  if (routed.stages !== EXPECTED_STAGES) problems.push(`回执三段期望 ${EXPECTED_STAGES}，实际 ${routed.stages ?? '缺失'}`)
  if (routed.receipt !== 'receipted') problems.push(`Dispatch 返回状态期望 receipted，实际 ${routed.receipt ?? '缺失'}`)
  if (routed.traceId !== EXPECTED_TRACE_ID) problems.push(`TraceID 期望 ${EXPECTED_TRACE_ID}，实际 ${routed.traceId ?? '缺失'}`)
  if (routed.replayReceipt !== 'verified') problems.push(`verified 复用后期望 verified，实际 ${routed.replayReceipt ?? '缺失'}`)
  if (routed.sameOutput !== 'true') problems.push('verified 复用的输出必须与首次一致')
  if (unknown.reason !== 'unknown' || unknown.sentinel !== 'true') problems.push(`未核验重放期望 reason=unknown 与 ErrUnknown，实际 ${unknown.reason ?? '缺失'}/${unknown.sentinel ?? '缺失'}`)
  if (unknown.invokerCallsBefore !== '1' || unknown.invokerCallsAfter !== '1') problems.push(`unknown 重放不得二次调用 invoker，实际 ${unknown.invokerCallsBefore}->${unknown.invokerCallsAfter}`)
  if (noBuiltin.reason !== 'no_builtin' || noBuiltin.sentinel !== 'true' || noBuiltin.invokerCalls !== '0') {
    problems.push(`无内置期望 reason=no_builtin/sentinel=true/invokerCalls=0，实际 ${noBuiltin.reason ?? '缺失'}`)
  }

  const order = dispatchOrder(root)
  if (!order.replayBeforeInvoke) problems.push('Dispatch 必须先做幂等回执守卫再调用 invoker')
  if (!order.receiptBeforeInvoke) problems.push('Dispatch 必须在调用 invoker 之前落库 invoked 回执')
  if (!order.advanceAfterInvoke) problems.push('Dispatch 必须在 invoker 返回后才把回执前进到 receipted')

  const evidenceRows = [
    ...EVIDENCE_ROWS,
    `routed provider=${routed.provider} invokerCalls=${routed.invokerCalls} selection=${routed.selection} rejections=${routed.rejections} stages=${routed.stages}`,
    `routed selected=${routed.selected} rejectedBy=${routed.rejectedBy} rejectReason=${routed.rejectReason}`,
    `replay-verified receipt=${routed.replayReceipt} replayInvokerCalls=${routed.replayInvokerCalls} sameOutput=${routed.sameOutput}`,
    `replay-unknown reason=${unknown.reason} sentinel=${unknown.sentinel} invokerCalls=${unknown.invokerCallsBefore}->${unknown.invokerCallsAfter}`,
    `nobuiltin reason=${noBuiltin.reason} sentinel=${noBuiltin.sentinel} invokerCalls=${noBuiltin.invokerCalls}`
  ]
  const checks = [
    { id: 'dispatch-routed', ok: routed.provider === EXPECTED_PROVIDER_ID && routed.receipt === 'receipted' && routed.service === DOMAIN_SERVICE_ID, detail: `选中 ${routed.provider ?? '缺失'}，回执 ${routed.receipt ?? '缺失'}` },
    { id: 'trace', ok: routed.selection === '2' && routed.rejections === '1' && routed.rejectReason === EXPECTED_REJECT_REASON && String(routed.selected ?? '').includes('@priority=10@trust=user_trusted'), detail: `候选 ${routed.selection} 条、拒绝 ${routed.rejections} 条，拒绝理由原样保留` },
    { id: 'receipt-stages', ok: routed.stages === EXPECTED_STAGES, detail: `回执三段 ${routed.stages ?? '缺失'}` },
    { id: 'invoker-once', ok: routed.invokerCalls === '1' && routed.replayInvokerCalls === '1' && routed.sameOutput === 'true', detail: `首次派发 1 次 + verified 复用 0 次` },
    { id: 'unknown-no-replay', ok: unknown.reason === 'unknown' && unknown.sentinel === 'true' && unknown.invokerCallsBefore === '1' && unknown.invokerCallsAfter === '1', detail: `未核验重放阻断 reason=${unknown.reason} invokerCalls=${unknown.invokerCallsBefore}->${unknown.invokerCallsAfter}` },
    { id: 'no-builtin', ok: noBuiltin.reason === 'no_builtin' && noBuiltin.sentinel === 'true' && noBuiltin.invokerCalls === '0', detail: `无内置 reason=${noBuiltin.reason} invokerCalls=${noBuiltin.invokerCalls}` },
    { id: 'dispatch-order', ok: order.replayBeforeInvoke && order.receiptBeforeInvoke && order.advanceAfterInvoke, detail: '守卫在派发前、invoked 回执在调用前、receipted 在返回后' },
    { id: 'three-cases', ok: Object.keys(cases).length === EXPECTED_CASE_COUNT, detail: `进程内路径 ${Object.keys(cases).length} 条（routed / unknown / nobuiltin）` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: { cases: Object.keys(cases).length, dispatch: 1, unknownBlocked: 1, noBuiltin: 1, invokerCalls: Number(routed.invokerCalls ?? 0), replayInvokerCalls: Number(routed.replayInvokerCalls ?? 0), builtinDeclaration: 'NoBuiltin' },
    sourceHash: sourceHash(root, [ROUTER_FILE, RECEIPT_FILE, CONTRACT_FILE, TRACE_FILE, SPEC_FILE, WORLDBOOK_FILE, KNOWLEDGE_READER_FILE]),
    command: `node scripts/rsi/b06-s04-e2e.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（内存 provider 与内存回执存储，不启动 Core）`,
    checks,
    rows: evidenceRows,
    problems,
    isolationProof: 'providerrouter、内存回执存储与 invoker 全部在测试进程内构造；未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

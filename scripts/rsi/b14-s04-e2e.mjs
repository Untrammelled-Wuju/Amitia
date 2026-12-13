import { spawnSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_E2E = EXIT_FACES.E2E

export const CARD_ID = 'B14-S04'

export const ROUTER_FILE = 'backend/internal/extension/kernel/providerrouter/router.go'
export const RECEIPT_FILE = 'backend/internal/extension/kernel/providerrouter/receipt.go'
export const CONTRACT_FILE = 'backend/internal/extension/kernel/providerrouter/contract/contract.go'
export const TRACE_FILE = 'backend/internal/extension/kernel/providerrouter/trace.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/providerrouter'
export const PROBE_TAG = 'rsi_b14'
export const PROBE_RUN = 'TestB14RouterProbe'
export const PROBE_FILE = 'zz_rsi_b14_router_probe_test.go'

export const EXPECTED_SERVICE_ID = 'agent.route'
export const EXPECTED_PROVIDER_ID = 'com.example.dsh/primary/agent.route'
export const EXPECTED_SELECTED = 'com.example.dsh/primary/agent.route@priority=10@trust=user_trusted'
export const EXPECTED_STAGES = 'invoked>receipted>verified'
export const EXPECTED_REJECT_GATE = 'placement'
export const EXPECTED_REJECT_REASON = '落地位 "cloud" 与请求要求的 "device" 不一致'

export const SOURCE_GUARDS = [
  {
    file: ROUTER_FILE,
    patterns: [
      'func (r *Router) Dispatch(ctx context.Context, req DispatchRequest) (DispatchResult, error)',
      'candidates, err := r.candidatesFor(ctx, serviceID, strings.TrimSpace(req.ContractHash))',
      'survivors, rejections := r.applyPlacementGate(candidates, strings.TrimSpace(req.Placement))',
      'trace = traceWithSelection(trace, ordered)',
      'if replayed, ok, err := r.guardReplay(ctx, req, serviceID, fingerprint, trace); err != nil || ok {',
      'receipted, err := r.receipts.Advance(ctx, pending.ScopeKey, pending.IdempotencyKey, pending.Attempt, ReceiptReceipted'
    ],
    why: '派发必须按 候选解析 → 落地位闸 → 选择集 → 幂等守卫 → invoked 回执 → invoker → receipted 的顺序推进'
  },
  {
    file: ROUTER_FILE,
    patterns: [
      'Reason:    ReasonNoBuiltin,',
      'Reason:    ReasonUnavailable,',
      'Cause:     fmt.Errorf("服务 %q 在契约哈希 %q 下没有任何可用提供者", serviceID, req.ContractHash)'
    ],
    why: '无提供者与全部被落地位闸拒绝必须给出两种可区分的失败语义'
  },
  {
    file: ROUTER_FILE,
    patterns: ['func (r *Router) applyPlacementGate(', 'Reason:     fmt.Sprintf("落地位 %q 与请求要求的 %q 不一致", provider.Placement, required)'],
    why: '落地位拒绝理由必须由闸函数原文生成，证据才可追溯'
  },
  {
    file: RECEIPT_FILE,
    patterns: [
      'case from == ReceiptInvoked && to == ReceiptReceipted:',
      'case from == ReceiptReceipted && to == ReceiptVerified:',
      'ErrReceiptStateConflict'
    ],
    why: '三段回执状态机必须在内存存储里显式实现，非法流转必须报冲突'
  },
  {
    file: TRACE_FILE,
    patterns: ['type Trace = contract.Trace', 'func traceWithSelection(trace Trace, candidates []Candidate) Trace', 'func ValidateTrace(trace Trace) error'],
    why: 'Trace 必须携带候选列表与身份三元组，否则证据不成立'
  },
  {
    file: CONTRACT_FILE,
    patterns: ['ReasonNoBuiltin   Reason = "no_builtin"', 'ReasonUnavailable Reason = "unavailable"', 'ReceiptInvoked   ReceiptState = "invoked"', 'ReceiptVerified  ReceiptState = "verified"'],
    why: '失败语义与回执状态常量是 S04 断言的稳定契约面'
  },
  {
    file: SPEC_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"'],
    why: 'Agent 路由域无内置 spec，S04 的「无 provider」路径就是该域的生产语义'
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
    patterns: ['agent.'],
    why: 'Agent 路由不得被塞入内置 spec 冒充 Builtin'
  }
]

export const EVIDENCE_ROWS = [
  'Agent 路由域无内置 provider，空图派发返回 no_builtin 且 invoker 调用次数为 0',
  '图内注入 2 个候选 provider 时派发成功，Trace 选择集含 2 条候选并给出选中理由',
  '落地位为 cloud 的 replica 在 Trace 中被记录为 placement 拒绝，理由原样保留',
  '回执三段式 invoked>receipted>verified 全部在内存存储内推进',
  'invoker 在 invoked 回执已落库后才被调用，调用次数为 1',
  '全部候选被落地位闸拒绝时返回 unavailable，与 no_builtin 明确区分',
  '回执 verified 后同键再次派发直接复用结果，invoker 调用次数不变',
  '派发顺序保证幂等守卫在派发前、invoked 回执在调用前、receipted 在返回后',
  '候选 provider 的契约哈希由 CanonicalContractHash 现场解算，未硬编码伪造',
  '全程内存实现：未启动 Core、未注册生产 provider、未读写 AmitiaData、未监听任何端口'
]

const PROBE_SOURCE = `//go:build rsi_b14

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

type b14Invoker struct {
	calls    int
	store    providerrouter.ReceiptStore
	observed string
}

func (i *b14Invoker) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	if i.store != nil {
		if latest, found, err := i.store.Latest(ctx, req.ScopeKey, req.IdempotencyKey); err == nil && found {
			i.observed = string(latest.State)
		}
	}
	return providerrouter.InvokeResult{
		Output:  json.RawMessage("{\\"routed\\":\\"" + req.ProviderID + "\\"}"),
		Receipt: json.RawMessage("{\\"stage\\":\\"invoke\\",\\"providerId\\":\\"" + req.ProviderID + "\\"}"),
	}, nil
}

func b14Trust(providerID string) plugincontract.TrustLevel {
	if strings.HasPrefix(providerID, "builtin.") {
		return plugincontract.TrustOfficial
	}
	return plugincontract.TrustUserTrusted
}

func b14Hash(t *testing.T) string {
	t.Helper()
	hash, err := plugincontract.CanonicalContractHash(plugincontract.ContractDigest{
		ProtocolVersion: plugincontract.ContractProtocolVersion,
		ServiceID:       "agent.route",
		Version:         "1.0.0",
		Placement:       plugincontract.ServicePlacementDevice,
		Scopes:          []plugincontract.ServiceScope{plugincontract.ServiceScopeDevice},
		InputSchema:     json.RawMessage("{\\"type\\":\\"object\\"}"),
		OutputSchema:    json.RawMessage("{\\"type\\":\\"object\\"}"),
	})
	if err != nil {
		t.Fatalf("b14-s04 error=hash 原因=%v", err)
	}
	return hash
}

func b14Provider(providerID, moduleID string, placement plugincontract.ServicePlacement, priority int, hash string) plugincontract.ServiceDescriptor {
	return plugincontract.ServiceDescriptor{
		ProviderID:   providerID,
		Module:       plugincontract.ModuleRef{PluginID: "com.example.dsh", ModuleID: moduleID},
		ServiceID:    "agent.route",
		Version:      "1.0.0",
		ContractHash: hash,
		Scopes:       []plugincontract.ServiceScope{plugincontract.ServiceScopeDevice},
		Placement:    placement,
		Priority:     priority,
	}
}

func b14Router(t *testing.T, providers []plugincontract.ServiceDescriptor, invoker providerrouter.ProviderInvoker, receipts providerrouter.ReceiptStore) *providerrouter.Router {
	t.Helper()
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{Providers: providers},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementDevice},
		Invoker:    invoker,
		Receipts:   receipts,
		Trust:      providerrouter.TrustFunc(b14Trust),
		TrustedReceiptQuery: func(context.Context, providerrouter.Receipt) (providerrouter.ReceiptVerdict, json.RawMessage, error) { return providerrouter.ReceiptVerdictApplied, nil, nil },
		NewTraceID: func() string { return "trace-b14" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b14-s04 error=router 原因=%v", err)
	}
	return router
}

func b14Request(hash, key string) providerrouter.DispatchRequest {
	return providerrouter.DispatchRequest{
		ServiceID:      "agent.route",
		ContractHash:   hash,
		ScopeKey:       "space-b14",
		InvocationID:   "inv-b14-" + key,
		IdempotencyKey: key,
		Input:          json.RawMessage("{\\"task\\":\\"open settings\\",\\"target\\":\\"android_ui\\"}"),
		Placement:      string(plugincontract.ServicePlacementDevice),
		TraceID:        "trace-b14",
	}
}

func TestB14RouterProbe(t *testing.T) {
	ctx := context.Background()
	hash := b14Hash(t)
	primary := b14Provider("com.example.dsh/primary/agent.route", "agent-route", plugincontract.ServicePlacementDevice, 10, hash)
	replica := b14Provider("com.example.dsh/replica/agent.route", "agent-route-replica", plugincontract.ServicePlacementCloud, 99, hash)

	store := providerrouter.NewMemoryReceiptStore()
	invoker := &b14Invoker{store: store}
	router := b14Router(t, []plugincontract.ServiceDescriptor{primary, replica}, invoker, store)
	dispatched, err := router.Dispatch(ctx, b14Request(hash, "idem-route"))
	if err != nil {
		t.Fatalf("b14-s04 error=dispatch 原因=%v", err)
	}
	verified, err := router.Verify(ctx, providerrouter.VerifyRequest{
		ScopeKey:       dispatched.Receipt.ScopeKey,
		IdempotencyKey: dispatched.Receipt.IdempotencyKey,
		Attempt:        dispatched.Receipt.Attempt,
	})
	if err != nil {
		t.Fatalf("b14-s04 error=verify 原因=%v", err)
	}
	stages := strings.Join([]string{invoker.observed, string(dispatched.Receipt.State), string(verified.State)}, ">")
	selected := ""
	for _, candidate := range dispatched.Trace.Selection {
		if candidate.ProviderID == dispatched.ProviderID {
			selected = fmt.Sprintf("%s@priority=%d@trust=%s", candidate.ProviderID, candidate.Priority, candidate.Trust)
		}
	}
	rejectGate := ""
	rejectReason := ""
	if len(dispatched.Trace.Rejections) > 0 {
		rejectGate = dispatched.Trace.Rejections[0].Gate
		rejectReason = dispatched.Trace.Rejections[0].Reason
	}
	fmt.Printf("b14-s04 case=dispatch provider=%s service=%s invokerCalls=%d selection=%d selected=%s rejections=%d receipt=%s stages=%s traceId=%s rejectGate=%s rejectReason=%s\\n",
		dispatched.ProviderID, dispatched.Trace.ServiceID, invoker.calls, len(dispatched.Trace.Selection), selected,
		len(dispatched.Trace.Rejections), dispatched.Receipt.State, stages, dispatched.Trace.TraceID, rejectGate, rejectReason)

	replayed, err := router.Dispatch(ctx, b14Request(hash, "idem-route"))
	if err != nil {
		t.Fatalf("b14-s04 error=verified-replay 原因=%v", err)
	}
	fmt.Printf("b14-s04 case=replay-verified receipt=%s invokerCalls=%d sameOutput=%t\\n",
		replayed.Receipt.State, invoker.calls, string(replayed.Output) == string(dispatched.Output))

	emptyInvoker := &b14Invoker{}
	emptyRouter := b14Router(t, nil, emptyInvoker, nil)
	emptyResult, emptyErr := emptyRouter.Dispatch(ctx, b14Request(hash, "idem-empty"))
	fmt.Printf("b14-s04 case=nobuiltin reason=%s sentinel=%t invokerCalls=%d hasTrace=%t traceService=%s\\n",
		providerrouter.ReasonOf(emptyErr), errors.Is(emptyErr, providerrouter.ErrNoBuiltin), emptyInvoker.calls,
		emptyResult.Trace.TraceID != "", emptyResult.Trace.ServiceID)

	unavailableInvoker := &b14Invoker{}
	unavailableRouter := b14Router(t, []plugincontract.ServiceDescriptor{replica}, unavailableInvoker, nil)
	unavailableResult, unavailableErr := unavailableRouter.Dispatch(ctx, b14Request(hash, "idem-unavailable"))
	unavailableGate := ""
	if len(unavailableResult.Trace.Rejections) > 0 {
		unavailableGate = unavailableResult.Trace.Rejections[0].Gate
	}
	fmt.Printf("b14-s04 case=unavailable reason=%s invokerCalls=%d rejections=%d rejectGate=%s\\n",
		providerrouter.ReasonOf(unavailableErr), unavailableInvoker.calls, len(unavailableResult.Trace.Rejections), unavailableGate)
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b14-s04 ') {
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
  for (const key of ['rejectReason']) {
    const tail = ` ${key}=`
    const tailIndex = rest.indexOf(tail)
    if (tailIndex < 0) continue
    fields[key] = rest.slice(tailIndex + tail.length)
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
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b14-s04-'))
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
  const dispatch = cases.dispatch ?? {}
  const replayVerified = cases['replay-verified'] ?? {}
  const noBuiltin = cases.nobuiltin ?? {}
  const unavailable = cases.unavailable ?? {}

  if (dispatch.provider !== EXPECTED_PROVIDER_ID) problems.push(`选中 provider 期望 ${EXPECTED_PROVIDER_ID}，实际 ${dispatch.provider ?? '缺失'}`)
  if (dispatch.service !== EXPECTED_SERVICE_ID) problems.push(`Trace serviceId 期望 ${EXPECTED_SERVICE_ID}，实际 ${dispatch.service ?? '缺失'}`)
  if (dispatch.invokerCalls !== '1') problems.push(`派发 invoker 调用次数期望 1，实际 ${dispatch.invokerCalls ?? '缺失'}`)
  if (dispatch.selection !== '2') problems.push(`Trace 候选列表期望 2 条，实际 ${dispatch.selection ?? '缺失'}`)
  if (dispatch.selected !== EXPECTED_SELECTED) problems.push(`Trace 选中理由期望「${EXPECTED_SELECTED}」，实际「${dispatch.selected ?? '缺失'}」`)
  if (dispatch.rejections !== '1') problems.push(`Trace 拒绝列表期望 1 条，实际 ${dispatch.rejections ?? '缺失'}`)
  if (dispatch.rejectGate !== EXPECTED_REJECT_GATE) problems.push(`拒绝闸期望 ${EXPECTED_REJECT_GATE}，实际 ${dispatch.rejectGate ?? '缺失'}`)
  if (dispatch.rejectReason !== EXPECTED_REJECT_REASON) problems.push(`落地位拒绝理由未被原样保留：期望「${EXPECTED_REJECT_REASON}」，实际「${dispatch.rejectReason ?? '缺失'}」`)
  if (dispatch.stages !== EXPECTED_STAGES) problems.push(`回执三段期望 ${EXPECTED_STAGES}，实际 ${dispatch.stages ?? '缺失'}`)
  if (dispatch.receipt !== 'receipted') problems.push(`Dispatch 返回的回执状态期望 receipted，实际 ${dispatch.receipt ?? '缺失'}`)
  if (dispatch.traceId !== 'trace-b14') problems.push(`Trace 身份期望 trace-b14，实际 ${dispatch.traceId ?? '缺失'}`)
  if (replayVerified.receipt !== 'verified') problems.push(`verified 回执复用后期望 verified，实际 ${replayVerified.receipt ?? '缺失'}`)
  if (replayVerified.invokerCalls !== '1') problems.push(`verified 复用不得再次调用 invoker，实际次数 ${replayVerified.invokerCalls ?? '缺失'}`)
  if (replayVerified.sameOutput !== 'true') problems.push('verified 复用的输出必须与首次一致')
  if (noBuiltin.reason !== 'no_builtin') problems.push(`无 provider 期望返回 no_builtin，实际 ${noBuiltin.reason ?? '缺失'}`)
  if (noBuiltin.sentinel !== 'true') problems.push('无 provider 必须可用 ErrNoBuiltin 判定')
  if (noBuiltin.invokerCalls !== '0') problems.push(`无 provider 时 invoker 调用次数必须为 0，实际 ${noBuiltin.invokerCalls ?? '缺失'}`)
  if (noBuiltin.hasTrace !== 'true') problems.push('无 provider 时仍必须返回带身份的 Trace')
  if (noBuiltin.traceService !== EXPECTED_SERVICE_ID) problems.push(`无 provider 的 Trace serviceId 期望 ${EXPECTED_SERVICE_ID}，实际 ${noBuiltin.traceService ?? '缺失'}`)
  if (unavailable.reason !== 'unavailable') problems.push(`全部候选被落地位闸拒绝期望 unavailable，实际 ${unavailable.reason ?? '缺失'}`)
  if (unavailable.invokerCalls !== '0') problems.push(`unavailable 时不得调用 invoker，实际 ${unavailable.invokerCalls ?? '缺失'}`)
  if (unavailable.rejections !== '1' || unavailable.rejectGate !== EXPECTED_REJECT_GATE) {
    problems.push(`unavailable 路径必须留下 1 条 placement 拒绝，实际 ${unavailable.rejections ?? '缺失'}/${unavailable.rejectGate ?? '缺失'}`)
  }

  const order = dispatchOrder(root)
  if (!order.replayBeforeInvoke) problems.push('Dispatch 必须先做幂等回执守卫再调用 invoker')
  if (!order.receiptBeforeInvoke) problems.push('Dispatch 必须在调用 invoker 之前落库 invoked 回执')
  if (!order.advanceAfterInvoke) problems.push('Dispatch 必须在 invoker 返回后才把回执前进到 receipted')

  const evidenceRows = [
    ...EVIDENCE_ROWS,
    `dispatch provider=${dispatch.provider} invokerCalls=${dispatch.invokerCalls} selection=${dispatch.selection} rejections=${dispatch.rejections} stages=${dispatch.stages}`,
    `dispatch 选中理由=${dispatch.selected}；拒绝闸=${dispatch.rejectGate}；拒绝理由=${dispatch.rejectReason}`,
    `replay-verified receipt=${replayVerified.receipt} invokerCalls=${replayVerified.invokerCalls} sameOutput=${replayVerified.sameOutput}`,
    `nobuiltin reason=${noBuiltin.reason} sentinel=${noBuiltin.sentinel} invokerCalls=${noBuiltin.invokerCalls} hasTrace=${noBuiltin.hasTrace}`,
    `unavailable reason=${unavailable.reason} invokerCalls=${unavailable.invokerCalls} rejections=${unavailable.rejections} rejectGate=${unavailable.rejectGate}`
  ]
  const checks = [
    {
      id: 'dispatch-route',
      ok: dispatch.provider === EXPECTED_PROVIDER_ID && dispatch.receipt === 'receipted' && dispatch.service === EXPECTED_SERVICE_ID,
      detail: `选中 ${dispatch.provider ?? '缺失'}，回执 ${dispatch.receipt ?? '缺失'}`
    },
    {
      id: 'trace-reason',
      ok: dispatch.selection === '2' && dispatch.selected === EXPECTED_SELECTED && dispatch.rejectGate === EXPECTED_REJECT_GATE && dispatch.rejectReason === EXPECTED_REJECT_REASON,
      detail: `候选 ${dispatch.selection} 条、选中理由与落地位拒绝理由逐字保留`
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
    {
      id: 'unavailable-distinct',
      ok: unavailable.reason === 'unavailable' && unavailable.invokerCalls === '0' && unavailable.rejections === '1',
      detail: `全部落地位拒绝 reason=${unavailable.reason ?? '缺失'} rejections=${unavailable.rejections ?? '缺失'}`
    },
    { id: 'dispatch-order', ok: order.replayBeforeInvoke && order.receiptBeforeInvoke && order.advanceAfterInvoke, detail: '守卫在派发前、invoked 回执在调用前、receipted 在返回后' },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      cases: Object.keys(cases).length,
      dispatch: 1,
      noBuiltin: 1,
      unavailable: 1,
      invokerCalls: Number(dispatch.invokerCalls ?? 0),
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [ROUTER_FILE, RECEIPT_FILE, CONTRACT_FILE, TRACE_FILE, SPEC_FILE]),
    command: `node scripts/rsi/b14-s04-e2e.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（内存 provider 与内存回执存储，不启动 Core）`,
    checks,
    rows: evidenceRows,
    problems,
    isolationProof: 'providerrouter、内存回执存储与 invoker 全部在测试进程内构造；未启动 Core、未注册生产 provider、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

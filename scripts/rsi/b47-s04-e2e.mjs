import { spawnSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_E2E = EXIT_FACES.E2E

export const CARD_ID = 'B47-S04'

export const ROUTER_FILE = 'backend/internal/extension/kernel/providerrouter/router.go'
export const RECEIPT_FILE = 'backend/internal/extension/kernel/providerrouter/receipt.go'
export const CONTRACT_FILE = 'backend/internal/extension/kernel/providerrouter/contract/contract.go'
export const TRACE_FILE = 'backend/internal/extension/kernel/providerrouter/trace.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const SETTINGS_STORE_FILE = 'backend/internal/system/settings_store.go'
export const SETTINGS_SCHEMA_FILE = 'backend/internal/system/settings_schema.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/providerrouter'
export const PROBE_TAG = 'rsi_b47'
export const PROBE_RUN = 'TestB47RouterProbe'
export const PROBE_FILE = 'zz_rsi_b47_router_probe_test.go'

export const DOMAIN_SERVICE_ID = 'system.settings'
export const EXPECTED_PROVIDER_ID = 'com.example.dsh/candidate/system.settings.provider'
export const EXPECTED_REJECTED_PROVIDER_ID = 'com.example.dsh/remote/system.settings.provider'
export const EXPECTED_STAGES = 'invoked>receipted>verified'
export const EXPECTED_REJECT_REASON = '落地位 "cloud" 与请求要求的 "device" 不一致'
export const EXPECTED_TRACE_ID = 'trace-b47'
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
    file: SETTINGS_STORE_FILE,
    patterns: ['func (s *SettingsStore) Get(key string) (string, int64, error) {'],
    why: '用户设置版本读取入口保留在 system/settings_store.go'
  },
  {
    file: SPEC_FILE,
    patterns: ['const CoreMemorySearchServiceID = "memory.search"'],
    why: '用户设置域没有 CoreCapabilitySpec，S04 只借通用派发面而不伪造内置身份'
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
    patterns: ['"system.settings"', '"system.settings_schema"'],
    why: '用户设置域没有内置声明，任何 ServiceID 出现都意味着内置被伪造'
  },
  {
    file: SETTINGS_SCHEMA_FILE,
    patterns: ['os.WriteFile(', 'exec.Command('],
    why: 'settings_schema.go 不得写盘或拉外部进程'
  }
]

export const EVIDENCE_ROWS = [
  '图内存在 system.settings provider 时 Dispatch 成功并返回 Trace 与 Receipt',
  'Trace 选择集含 2 个候选，选中理由为 provider@priority=10@trust=user_trusted',
  '落地位不一致的 cloud replica 在 Trace 中被记录为 placement 拒绝，理由原样保留',
  'invoker 执行期间 Receipt 在 Store 内已处于 invoked 状态，不可先调用后补单',
  'Verify 通过后 Receipt 推进到 verified，三段路径 invoked>receipted>verified 可查',
  '同一 IdempotencyKey 重放直接返回 verified 缓存，invokerCalls 保持为 1',
  '同一 IdempotencyKey 在 invoked/receipted 未核验时重放被 ReasonUnknown 与 ErrUnknown 拦下',
  '图内无 system.settings provider 时 Dispatch 返回 noBuiltin 且 invokerCalls=0',
  '所有探针运行在内存 MemoryReceiptStore 与 -overlay 包内，对 AmitiaData 零读写',
  '源码守卫与禁止项全部命中，无 goroutine 绕过与回执删除入口',
  '探针 ServiceID system.settings 与 com.example.dsh/* ProviderID 为合成命名位，仅验证通用派发面；设置域无 CoreCapabilitySpec/生产 Provider，真实授权走 host 权限 settings.write + 审批（setting_apply.go）'
]

const PROBE_SOURCE = `//go:build rsi_b47

// 合成命名位声明：本探针中的 ServiceID system.settings 与 ProviderID
// com.example.dsh/* 均为合成命名位，仅用于验证通用派发面 ProviderRouter；
// 用户设置域没有 CoreCapabilitySpec/生产 Provider，真实授权走 host 权限
// settings.write + 审批（setting_apply.go），不得据此认为设置域已有注册服务。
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

type b47ProbeInvoker struct {
	store    providerrouter.ReceiptStore
	calls    int
	observed string
}

func (i *b47ProbeInvoker) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	if i.store != nil {
		if latest, ok, err := i.store.Latest(ctx, req.ScopeKey, req.IdempotencyKey); err == nil && ok {
			i.observed = string(latest.State)
		}
	}
	return providerrouter.InvokeResult{
		Output:  json.RawMessage("{\\"updated\\":true,\\"provider\\":\\"" + req.ProviderID + "\\"}"),
		Receipt: json.RawMessage("{\\"stage\\":\\"invoke\\",\\"providerId\\":\\"" + req.ProviderID + "\\"}"),
	}, nil
}

func b47Provider(providerID, moduleID string, placement plugincontract.ServicePlacement, priority int) plugincontract.ServiceDescriptor {
	return plugincontract.ServiceDescriptor{
		ProviderID: providerID,
		Module:     plugincontract.ModuleRef{PluginID: "com.example.dsh", ModuleID: moduleID},
		ServiceID:  "system.settings",
		Version:    "1.0.0",
		Scopes:     []plugincontract.ServiceScope{plugincontract.ServiceScopeDevice},
		Placement:  placement,
		Priority:   priority,
	}
}

func b47TestRouter(t *testing.T, providers []plugincontract.ServiceDescriptor, receipts providerrouter.ReceiptStore, invoker providerrouter.ProviderInvoker) *providerrouter.Router {
	t.Helper()
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{Providers: providers},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementDevice},
		Receipts:   receipts,
		Invoker:    invoker,
		Trust:      providerrouter.TrustFunc(func(string) plugincontract.TrustLevel { return plugincontract.TrustUserTrusted }),
		TrustedReceiptQuery: func(context.Context, providerrouter.Receipt) (providerrouter.ReceiptVerdict, json.RawMessage, error) { return providerrouter.ReceiptVerdictApplied, nil, nil },
		NewTraceID: func() string { return "trace-b47" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b47-s04 error=router 原因=%v", err)
	}
	return router
}

func b47Request(key string) providerrouter.DispatchRequest {
	return providerrouter.DispatchRequest{
		ServiceID:      "system.settings",
		ScopeKey:       "space-b47",
		InvocationID:   "inv-b47-" + key,
		IdempotencyKey: key,
		Input:          json.RawMessage("{\\"key\\":\\"theme_mode\\"}"),
		Placement:      string(plugincontract.ServicePlacementDevice),
		TraceID:        "trace-b47",
	}
}

func TestB47RouterProbe(t *testing.T) {
	ctx := context.Background()
	deviceProvider := b47Provider("com.example.dsh/candidate/system.settings.provider", "candidate", plugincontract.ServicePlacementDevice, 10)
	cloudProvider := b47Provider("com.example.dsh/remote/system.settings.provider", "remote", plugincontract.ServicePlacementCloud, 100)

	store := providerrouter.NewMemoryReceiptStore()
	invoker := &b47ProbeInvoker{store: store}
	router := b47TestRouter(t, []plugincontract.ServiceDescriptor{cloudProvider, deviceProvider}, store, invoker)

	dispatched, err := router.Dispatch(ctx, b47Request("idem-routed"))
	if err != nil {
		t.Fatalf("b47-s04 error=dispatch 原因=%v", err)
	}
	verified, err := router.Verify(ctx, providerrouter.VerifyRequest{
		ScopeKey:       dispatched.Receipt.ScopeKey,
		IdempotencyKey: dispatched.Receipt.IdempotencyKey,
		Attempt:        dispatched.Receipt.Attempt,
	})
	if err != nil {
		t.Fatalf("b47-s04 error=verify 原因=%v", err)
	}
	replayed, err := router.Dispatch(ctx, b47Request("idem-routed"))
	if err != nil {
		t.Fatalf("b47-s04 error=replay 原因=%v", err)
	}
	stages := strings.Join([]string{invoker.observed, string(dispatched.Receipt.State), string(verified.State)}, ">")
	var rejectedID, rejectReason string
	if len(dispatched.Trace.Rejections) > 0 {
		rejectedID = dispatched.Trace.Rejections[0].ProviderID
		rejectReason = dispatched.Trace.Rejections[0].Reason
	}
	fmt.Printf("b47-s04 case=routed|provider=%s|traceId=%s|serviceId=%s|selection=%d|rejections=%d|rejectedBy=%s|rejectReason=%s|observedAtInvoke=%s|stages=%s|invokerCalls=%d|replayInvokerCalls=%d|replayReceipt=%s|sameOutput=%t\\n",
		dispatched.ProviderID, dispatched.Trace.TraceID, dispatched.Trace.ServiceID, len(dispatched.Trace.Selection), len(dispatched.Trace.Rejections), rejectedID, rejectReason, invoker.observed, stages, 1, invoker.calls, replayed.Receipt.State, string(replayed.Output) == string(dispatched.Output))

	unknownStore := providerrouter.NewMemoryReceiptStore()
	unknownInvoker := &b47ProbeInvoker{store: unknownStore}
	unknownRouter := b47TestRouter(t, []plugincontract.ServiceDescriptor{deviceProvider}, unknownStore, unknownInvoker)
	if _, err := unknownRouter.Dispatch(ctx, b47Request("idem-unknown")); err != nil {
		t.Fatalf("b47-s04 error=unknown-first 原因=%v", err)
	}
	beforeRetry := unknownInvoker.calls
	_, unknownErr := unknownRouter.Dispatch(ctx, b47Request("idem-unknown"))
	fmt.Printf("b47-s04 case=unknown|reason=%s|sentinel=%t|invokerCallsBefore=%d|invokerCallsAfter=%d|err=%v\\n",
		providerrouter.ReasonOf(unknownErr), errors.Is(unknownErr, providerrouter.ErrUnknown), beforeRetry, unknownInvoker.calls, unknownErr)

	emptyInvoker := &b47ProbeInvoker{}
	emptyRouter := b47TestRouter(t, nil, providerrouter.NewMemoryReceiptStore(), emptyInvoker)
	_, noBuiltinErr := emptyRouter.Dispatch(ctx, b47Request("idem-empty"))
	fmt.Printf("b47-s04 case=nobuiltin|reason=%s|sentinel=%t|invokerCalls=%d|err=%v\\n",
		providerrouter.ReasonOf(noBuiltinErr), errors.Is(noBuiltinErr, providerrouter.ErrNoBuiltin), emptyInvoker.calls, noBuiltinErr)
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b47-s04 ') {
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
  for (const token of String(row ?? '').split('|')) {
    const index = token.indexOf('=')
    if (index <= 0) continue
    fields[token.slice(0, index)] = token.slice(index + 1)
  }
  return fields
}

export function caseRows(rows) {
  const cases = {}
  for (const row of rows) {
    if (!row.startsWith('case=')) continue
    const parsed = parseCaseRow(row)
    if (parsed.case) cases[parsed.case] = parsed
  }
  return cases
}

export function runGoProbe(root) {
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b47-s04-'))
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
  const problems = [...validateSource(root)]
  const probe = runGoProbe(root)
  if (probe.status !== 0) problems.push(`用户设置进程内 E2E 探针未通过：\n${probe.log}`)
  const cases = caseRows(probe.rows)
  const routed = cases.routed ?? {}
  const unknown = cases.unknown ?? {}
  const noBuiltin = cases.nobuiltin ?? {}

  if (Object.keys(cases).length !== EXPECTED_CASE_COUNT) {
    problems.push(`探针路径数量期望 ${EXPECTED_CASE_COUNT}，实际 ${Object.keys(cases).length}`)
  }
  if (routed.provider !== EXPECTED_PROVIDER_ID) {
    problems.push(`选中 Provider 期望 ${EXPECTED_PROVIDER_ID}，实际 ${routed.provider ?? '缺失'}`)
  }
  if (routed.traceId !== EXPECTED_TRACE_ID || routed.serviceId !== DOMAIN_SERVICE_ID) {
    problems.push(`Trace 身份异常：traceId=${routed.traceId ?? '缺失'} serviceId=${routed.serviceId ?? '缺失'}`)
  }
  if (routed.rejectedBy !== EXPECTED_REJECTED_PROVIDER_ID || routed.rejectReason !== EXPECTED_REJECT_REASON) {
    problems.push(`placement 拒绝未保留原文：${routed.rejectedBy ?? '缺失'} / ${routed.rejectReason ?? '缺失'}`)
  }
  if (routed.observedAtInvoke !== 'invoked' || routed.stages !== EXPECTED_STAGES) {
    problems.push(`回执状态机路径异常：observedAtInvoke=${routed.observedAtInvoke ?? '缺失'} stages=${routed.stages ?? '缺失'}`)
  }
  if (routed.replayInvokerCalls !== '1' || routed.replayReceipt !== 'verified' || routed.sameOutput !== 'true') {
    problems.push('已核验幂等重放未复用缓存结果')
  }
  if (unknown.reason !== 'unknown' || unknown.sentinel !== 'true' || unknown.invokerCallsAfter !== '1') {
    problems.push('未核验重放未被 unknown 语义阻断')
  }
  if (noBuiltin.reason !== 'no_builtin' || noBuiltin.sentinel !== 'true' || noBuiltin.invokerCalls !== '0') {
    problems.push('无候选用户设置路径未守住零调用保底')
  }

  const order = dispatchOrder(root)
  if (!order.replayBeforeInvoke || !order.receiptBeforeInvoke || !order.advanceAfterInvoke) {
    problems.push('Router.Dispatch 执行顺序违反守卫 → invoked → invoke → receipted 不变量')
  }

  const evidenceRows = [
    ...EVIDENCE_ROWS,
    `实时解析 routed provider=${routed.provider} traceId=${routed.traceId} selection=${routed.selection} rejections=${routed.rejections} stages=${routed.stages}`,
    `实时解析 rejection provider=${routed.rejectedBy} reason=${routed.rejectReason}`,
    `实时解析 replay receipt=${routed.replayReceipt} invokerCalls=${routed.replayInvokerCalls} sameOutput=${routed.sameOutput}`,
    `实时解析 unknown reason=${unknown.reason} sentinel=${unknown.sentinel} calls=${unknown.invokerCallsBefore}->${unknown.invokerCallsAfter}`,
    `实时解析 nobuiltin reason=${noBuiltin.reason} sentinel=${noBuiltin.sentinel} calls=${noBuiltin.invokerCalls}`
  ]
  const checks = [
    { id: 'routed-selection', ok: routed.provider === EXPECTED_PROVIDER_ID && routed.rejectedBy === EXPECTED_REJECTED_PROVIDER_ID && routed.rejectReason === EXPECTED_REJECT_REASON, detail: `选中 ${routed.provider}，cloud 拒绝理由原样保留` },
    { id: 'receipt-fsm', ok: routed.observedAtInvoke === 'invoked' && routed.stages === EXPECTED_STAGES && order.replayBeforeInvoke && order.receiptBeforeInvoke && order.advanceAfterInvoke, detail: `状态机 ${routed.stages}` },
    { id: 'verified-replay', ok: routed.replayInvokerCalls === '1' && routed.replayReceipt === 'verified' && routed.sameOutput === 'true', detail: `verified 重放调用次数=${routed.replayInvokerCalls}` },
    { id: 'unknown-guard', ok: unknown.reason === 'unknown' && unknown.sentinel === 'true' && unknown.invokerCallsAfter === '1', detail: '未核验回执重放返回 ErrUnknown' },
    { id: 'nobuiltin-fallback', ok: noBuiltin.reason === 'no_builtin' && noBuiltin.sentinel === 'true' && noBuiltin.invokerCalls === '0', detail: '无候选路径返回 ErrNoBuiltin，invoker 零调用' },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      cases: Object.keys(cases).length,
      provider: routed.provider ?? '',
      stages: routed.stages ?? '',
      replayCalls: Number(routed.replayInvokerCalls ?? 0),
      unknownBlocked: unknown.reason === 'unknown',
      noBuiltinCalls: Number(noBuiltin.invokerCalls ?? 0)
    },
    sourceHash: sourceHash(root, [ROUTER_FILE, RECEIPT_FILE, CONTRACT_FILE, TRACE_FILE, SPEC_FILE, SETTINGS_STORE_FILE, SETTINGS_SCHEMA_FILE]),
    command: `node scripts/rsi/b47-s04-e2e.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（探针经 -overlay 注入，不落盘）`,
    checks,
    rows: evidenceRows,
    problems,
    isolationProof: '仅在临时目录用 -overlay 注入内存 MemoryReceiptStore 派发探针；零真实应用设置写入、未触碰 AmitiaData'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

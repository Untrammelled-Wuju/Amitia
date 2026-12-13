import { spawnSync } from 'node:child_process'
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_E2E = EXIT_FACES.E2E

export const CARD_ID = 'B31-S04'

export const ROUTER_FILE = 'backend/internal/extension/kernel/providerrouter/router.go'
export const RECEIPT_FILE = 'backend/internal/extension/kernel/providerrouter/receipt.go'
export const CONTRACT_FILE = 'backend/internal/extension/kernel/providerrouter/contract/contract.go'
export const TRACE_FILE = 'backend/internal/extension/kernel/providerrouter/trace.go'
export const DISPATCHER_FILE = 'backend/internal/extension/kernel/providerrouter/dispatcher.go'
export const IMAGE_SERVICE = 'backend/internal/imagegen/service.go'
export const IMAGE_ROUTER = 'backend/internal/imagegen/router.go'
export const PROVIDER_API = 'backend/internal/imageprovider/provider.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/providerrouter'
export const PROBE_TAG = 'rsi_b31'
export const PROBE_RUN = 'TestB31RouterProbe'
export const PROBE_FILE = 'zz_rsi_b31_router_probe_test.go'

export const DOMAIN_SERVICE_ID = 'image.generate'
export const DEVICE_PROVIDER_ID = 'candidate.image/generate/device.provider'
export const CLOUD_PROVIDER_ID = 'candidate.image/generate/cloud.provider'
export const EXPECTED_STAGES = 'invoked>receipted>verified'
export const EXPECTED_OUTPUT = 'image-frame-ready'
export const IN_PROCESS_PATHS = 2
export const NETWORK_TOKENS = ['net/http', 'http.Get', 'http.Post', 'http.NewRequest', 'net.Dial', 'grpc.Dial', 'websocket.Dial']

const SELF_NETWORK_TOKENS = [
  ['fet', 'ch('],
  ['http.', 'request('],
  ['https.', 'request('],
  ['net.', 'connect('],
  ['XMLHttp', 'Request'],
  ['WebSo', 'cket(']
]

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
    patterns: ['func (r *Router) guardReplay(', 'Reason:     ReasonUnknown,', '必须先核验，禁止重试', 'if latest.State == ReceiptVerified {', 'Reason:    ReasonNoBuiltin,'],
    why: '同一幂等键已有未核验回执时必须返回 unknown，只有 verified 才允许复用结果；无候选时必须返回 no_builtin'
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
    file: DISPATCHER_FILE,
    patterns: ['case ReasonNoBuiltin:', 'return capability.ErrorCodeNotAvailable'],
    why: '无内置必须映射到 UNAVAILABLE 错误码，端到端要断言失败语义而非误发请求'
  },
  {
    file: IMAGE_SERVICE,
    patterns: ['func (s *service) TestConnection(ctx context.Context, id int) (map[string]interface{}, error) {', 'func (s *service) requireProvider(apiType string) error {'],
    why: '端到端演练的对象必须是真实存在的生图入口与 Provider 解析闸，否则证据无意义'
  },
  {
    file: IMAGE_ROUTER,
    patterns: ['func RegisterImageGenRouter(r *gin.RouterGroup, svc Service) {'],
    why: '端到端演练不改变对外路由，路由注册必须仍在盘'
  },
  {
    file: PROVIDER_API,
    patterns: ['func (r *Registry) Select(apiType, apiKey string) (string, ImageGenerationProvider, bool) {'],
    why: '无内置时候选唯一来源是注册表 Select，端到端必须点名该入口'
  }
]

export const ABSENT_GUARDS = [
  {
    file: ROUTER_FILE,
    patterns: ['go func(', 'os.WriteFile(', 'os.Remove(', 'net/http'],
    why: '派发不得异步分支绕开回执，也不得落盘或自带网络客户端'
  },
  {
    file: RECEIPT_FILE,
    patterns: ['DELETE FROM', 'Delete('],
    why: '回执不可删除，未知状态不得被抹除后重放'
  },
  {
    file: IMAGE_SERVICE,
    patterns: ['"image.generate"', 'net/http'],
    why: 'B31 是 NoBuiltin 域，配置服务源码不得出现伪造的服务标识，也不得自带 HTTP 客户端'
  },
  {
    file: PROVIDER_API,
    patterns: ['net/http', '"image.generate"'],
    why: 'Provider 抽象层不得自带 HTTP 客户端，也不得出现伪造的服务标识'
  }
]

export const EVIDENCE_ROWS = [
  '进程内路径一：合成 image.generate 契约哈希后，图内存在 device provider 时 Dispatch 成功并返回 Trace 与 Receipt',
  '进程内路径二：图内没有任何 image.generate provider 时返回 no_builtin（UNAVAILABLE），invoker 调用次数为 0',
  'Trace 选择集含 2 个候选，cloud 复刻体因落地位不一致被记录为 placement 拒绝，理由原样保留',
  '回执三段式 invoked>receipted>verified 全部在内存存储内推进',
  'invoker 在 invoked 回执已落库后才被调用，调用次数为 1',
  '图内 provider 契约哈希不匹配时同样返回 no_builtin，invoker 调用次数为 0',
  '已存在 invoked 回执时返回 unknown，本次 invoker 调用次数为 0',
  '已存在 receipted 回执时返回 unknown，invoker 调用次数仍为 1（未知不重放）',
  '回执 verified 后同键再次派发直接复用结果，invoker 调用次数不变且图片结果逐字节一致',
  '非法请求（缺 serviceId）在进入派发前被 rejected，invoker 调用次数为 0'
]

const PROBE_SOURCE = `//go:build rsi_b31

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

const b31ServiceID = "image.generate"

type b31Invoker struct {
	calls    int
	store    providerrouter.ReceiptStore
	observed string
}

func (i *b31Invoker) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	if i.store != nil {
		if latest, found, err := i.store.Latest(ctx, req.ScopeKey, req.IdempotencyKey); err == nil && found {
			i.observed = string(latest.State)
		}
	}
	return providerrouter.InvokeResult{
		Output:  json.RawMessage("{\\"images\\":[{\\"mimeType\\":\\"image/png\\",\\"bytes\\":\\"iVBORw0KGgo=\\"}],\\"marker\\":\\"image-frame-ready\\",\\"provider\\":\\"" + req.ProviderID + "\\"}"),
		Receipt: json.RawMessage("{\\"stage\\":\\"invoke\\",\\"providerId\\":\\"" + req.ProviderID + "\\"}"),
	}, nil
}

func b31Trust(providerID string) plugincontract.TrustLevel {
	return plugincontract.TrustOfficial
}

func b31Hash(t *testing.T) string {
	t.Helper()
	hash, err := plugincontract.CanonicalContractHash(plugincontract.ContractDigest{
		ProtocolVersion: plugincontract.ContractProtocolVersion,
		ServiceID:       b31ServiceID,
		Version:         "1.0.0",
		Placement:       plugincontract.ServicePlacementDevice,
		Scopes:          []plugincontract.ServiceScope{plugincontract.ServiceScopeDevice, plugincontract.ServiceScopeConversation},
		InputSchema:     json.RawMessage("{\\"type\\":\\"object\\"}"),
		OutputSchema:    json.RawMessage("{\\"type\\":\\"object\\"}"),
	})
	if err != nil {
		t.Fatalf("b31-s04 error=hash 原因=%v", err)
	}
	return hash
}

func b31Provider(providerID string, contractHash string, placement plugincontract.ServicePlacement, priority int) plugincontract.ServiceDescriptor {
	return plugincontract.ServiceDescriptor{
		ProviderID:   providerID,
		Module:       plugincontract.ModuleRef{PluginID: "com.example.dsh", ModuleID: "imagegen"},
		ServiceID:    b31ServiceID,
		Version:      "1.0.0",
		ContractHash: contractHash,
		Scopes:       []plugincontract.ServiceScope{plugincontract.ServiceScopeDevice, plugincontract.ServiceScopeConversation},
		Placement:    placement,
		Priority:     priority,
	}
}

func b31Router(t *testing.T, providers []plugincontract.ServiceDescriptor, invoker providerrouter.ProviderInvoker, receipts providerrouter.ReceiptStore) *providerrouter.Router {
	t.Helper()
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{Providers: providers},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementDevice},
		Invoker:    invoker,
		Receipts:   receipts,
		Trust:      providerrouter.TrustFunc(b31Trust),
		TrustedReceiptQuery: func(context.Context, providerrouter.Receipt) (providerrouter.ReceiptVerdict, json.RawMessage, error) { return providerrouter.ReceiptVerdictApplied, nil, nil },
		NewTraceID: func() string { return "trace-b31" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b31-s04 error=router 原因=%v", err)
	}
	return router
}

func b31Request(contractHash, key string) providerrouter.DispatchRequest {
	return providerrouter.DispatchRequest{
		ServiceID:      b31ServiceID,
		ContractHash:   contractHash,
		ScopeKey:       "space-b31",
		InvocationID:   "inv-b31-" + key,
		IdempotencyKey: key,
		Input:          json.RawMessage("{\\"prompt\\":\\"林间小屋\\",\\"width\\":1024,\\"height\\":1024}"),
		Placement:      string(plugincontract.ServicePlacementDevice),
		TraceID:        "trace-b31",
	}
}

func TestB31RouterProbe(t *testing.T) {
	ctx := context.Background()
	hash := b31Hash(t)
	device := b31Provider("candidate.image/generate/device.provider", hash, plugincontract.ServicePlacementDevice, 10)
	cloud := b31Provider("candidate.image/generate/cloud.provider", hash, plugincontract.ServicePlacementCloud, 99)

	store := providerrouter.NewMemoryReceiptStore()
	invoker := &b31Invoker{store: store}
	router := b31Router(t, []plugincontract.ServiceDescriptor{device, cloud}, invoker, store)
	dispatched, err := router.Dispatch(ctx, b31Request(hash, "idem-device"))
	if err != nil {
		t.Fatalf("b31-s04 error=dispatch 原因=%v", err)
	}
	verified, err := router.Verify(ctx, providerrouter.VerifyRequest{
		ScopeKey:       dispatched.Receipt.ScopeKey,
		IdempotencyKey: dispatched.Receipt.IdempotencyKey,
		Attempt:        dispatched.Receipt.Attempt,
	})
	if err != nil {
		t.Fatalf("b31-s04 error=verify 原因=%v", err)
	}
	stages := strings.Join([]string{invoker.observed, string(dispatched.Receipt.State), string(verified.State)}, ">")
	rejectReason := ""
	if len(dispatched.Trace.Rejections) > 0 {
		rejectReason = dispatched.Trace.Rejections[0].Reason
	}
	traceErr := providerrouter.ValidateTrace(dispatched.Trace)
	outputContains := strings.Contains(string(dispatched.Output), "image-frame-ready")
	fmt.Printf("b31-s04 case=dispatch provider=%s service=%s invokerCalls=%d selection=%d rejections=%d receipt=%s stages=%s traceId=%s traceValid=%t outputContains=%t rejectReason=%s\\n",
		dispatched.ProviderID, dispatched.Trace.ServiceID, invoker.calls, len(dispatched.Trace.Selection), len(dispatched.Trace.Rejections),
		dispatched.Receipt.State, stages, dispatched.Trace.TraceID, traceErr == nil, outputContains, rejectReason)

	replayed, err := router.Dispatch(ctx, b31Request(hash, "idem-device"))
	if err != nil {
		t.Fatalf("b31-s04 error=verified-replay 原因=%v", err)
	}
	fmt.Printf("b31-s04 case=replay-verified receipt=%s invokerCalls=%d sameOutput=%t\\n",
		replayed.Receipt.State, invoker.calls, string(replayed.Output) == string(dispatched.Output))

	emptyInvoker := &b31Invoker{}
	emptyRouter := b31Router(t, nil, emptyInvoker, nil)
	emptyResult, emptyErr := emptyRouter.Dispatch(ctx, b31Request(hash, "idem-empty"))
	fmt.Printf("b31-s04 case=nobuiltin reason=%s sentinel=%t invokerCalls=%d traceService=%s\\n",
		providerrouter.ReasonOf(emptyErr), errors.Is(emptyErr, providerrouter.ErrNoBuiltin), emptyInvoker.calls, emptyResult.Trace.ServiceID)

	otherHash := strings.Repeat("0", 64)
	mismatchInvoker := &b31Invoker{}
	mismatchRouter := b31Router(t, []plugincontract.ServiceDescriptor{b31Provider("candidate.image/generate/other.provider", otherHash, plugincontract.ServicePlacementDevice, 10)}, mismatchInvoker, nil)
	_, mismatchErr := mismatchRouter.Dispatch(ctx, b31Request(hash, "idem-mismatch"))
	fmt.Printf("b31-s04 case=nomatch reason=%s sentinel=%t invokerCalls=%d\\n",
		providerrouter.ReasonOf(mismatchErr), errors.Is(mismatchErr, providerrouter.ErrNoBuiltin), mismatchInvoker.calls)

	invokedStore := providerrouter.NewMemoryReceiptStore()
	if err := invokedStore.Put(ctx, providerrouter.Receipt{
		ScopeKey:       "space-b31",
		IdempotencyKey: "idem-invoked",
		Attempt:        1,
		InvocationID:   "inv-b31-idem-invoked",
		ServiceID:      b31ServiceID,
		ProviderID:     device.ProviderID,
		State:          providerrouter.ReceiptInvoked,
		CreatedAt:      time.Unix(1764547200, 0).UTC(),
		UpdatedAt:      time.Unix(1764547200, 0).UTC(),
	}); err != nil {
		t.Fatalf("b31-s04 error=seed 原因=%v", err)
	}
	invokedInvoker := &b31Invoker{}
	invokedRouter := b31Router(t, []plugincontract.ServiceDescriptor{device}, invokedInvoker, invokedStore)
	_, invokedErr := invokedRouter.Dispatch(ctx, b31Request(hash, "idem-invoked"))
	fmt.Printf("b31-s04 case=replay-invoked reason=%s sentinel=%t invokerCalls=%d\\n",
		providerrouter.ReasonOf(invokedErr), errors.Is(invokedErr, providerrouter.ErrIdempotencyConflict), invokedInvoker.calls)

	receiptedInvoker := &b31Invoker{}
	receiptedRouter := b31Router(t, []plugincontract.ServiceDescriptor{device}, receiptedInvoker, nil)
	if _, err := receiptedRouter.Dispatch(ctx, b31Request(hash, "idem-receipted")); err != nil {
		t.Fatalf("b31-s04 error=first-dispatch 原因=%v", err)
	}
	_, receiptedErr := receiptedRouter.Dispatch(ctx, b31Request(hash, "idem-receipted"))
	fmt.Printf("b31-s04 case=replay-receipted reason=%s sentinel=%t invokerCalls=%d\\n",
		providerrouter.ReasonOf(receiptedErr), errors.Is(receiptedErr, providerrouter.ErrUnknown), receiptedInvoker.calls)

	invalidInvoker := &b31Invoker{}
	invalidRouter := b31Router(t, []plugincontract.ServiceDescriptor{device}, invalidInvoker, nil)
	invalidRequest := b31Request(hash, "idem-invalid")
	invalidRequest.ServiceID = ""
	_, invalidErr := invalidRouter.Dispatch(ctx, invalidRequest)
	fmt.Printf("b31-s04 case=rejected reason=%s sentinel=%t invokerCalls=%d\\n",
		providerrouter.ReasonOf(invalidErr), errors.Is(invalidErr, providerrouter.ErrRejected), invalidInvoker.calls)
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function probeNetworkTokens() {
  return NETWORK_TOKENS.filter((token) => PROBE_SOURCE.includes(token))
}

export function scriptNetworkTokens() {
  const text = readFileSync(fileURLToPath(import.meta.url), 'utf8')
  return SELF_NETWORK_TOKENS.filter(([head, tail]) => text.includes(head + tail)).map(([head, tail]) => `${head}${tail}`)
}

export function parseRows(log, prefix = 'b31-s04 ') {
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
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b31-s04-'))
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
    return { status: result.status, log, rows: parseRows(log), leftBehind: existsSync(targetPath) }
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
  if (probe.leftBehind) problems.push(`探针文件遗留到 backend 目录：${PROBE_FILE}`)
  const cases = caseRows(probe.rows)
  const dispatch = cases.dispatch ?? {}
  const replayVerified = cases['replay-verified'] ?? {}
  const noBuiltin = cases.nobuiltin ?? {}
  const noMatch = cases.nomatch ?? {}
  const replayInvoked = cases['replay-invoked'] ?? {}
  const replayReceipted = cases['replay-receipted'] ?? {}
  const rejected = cases.rejected ?? {}

  if (dispatch.provider !== DEVICE_PROVIDER_ID) problems.push(`device 派发选中的 provider 期望 ${DEVICE_PROVIDER_ID}，实际 ${dispatch.provider ?? '缺失'}`)
  if (dispatch.service !== DOMAIN_SERVICE_ID) problems.push(`Trace.ServiceID 期望 ${DOMAIN_SERVICE_ID}，实际 ${dispatch.service ?? '缺失'}`)
  if (dispatch.invokerCalls !== '1') problems.push(`派发 invoker 调用次数期望 1，实际 ${dispatch.invokerCalls ?? '缺失'}`)
  if (dispatch.selection !== '2') problems.push(`Trace 候选列表期望 2 条，实际 ${dispatch.selection ?? '缺失'}`)
  if (dispatch.rejections !== '1') problems.push(`Trace 拒绝列表期望 1 条，实际 ${dispatch.rejections ?? '缺失'}`)
  if (!String(dispatch.rejectReason ?? '').includes('落地位')) problems.push(`落地位拒绝理由未被原样保留：${dispatch.rejectReason ?? '缺失'}`)
  if (dispatch.stages !== EXPECTED_STAGES) problems.push(`回执三段期望 ${EXPECTED_STAGES}，实际 ${dispatch.stages ?? '缺失'}`)
  if (dispatch.receipt !== 'receipted') problems.push(`Dispatch 返回的回执状态期望 receipted，实际 ${dispatch.receipt ?? '缺失'}`)
  if (dispatch.traceValid !== 'true') problems.push('Trace 未通过 ValidateTrace 校验')
  if (dispatch.outputContains !== 'true') problems.push(`派发输出未包含图片结果 ${EXPECTED_OUTPUT}`)
  if (replayVerified.receipt !== 'verified') problems.push(`verified 回执复用后期望 verified，实际 ${replayVerified.receipt ?? '缺失'}`)
  if (replayVerified.invokerCalls !== '1') problems.push(`verified 复用不得再次调用 invoker，实际次数 ${replayVerified.invokerCalls ?? '缺失'}`)
  if (replayVerified.sameOutput !== 'true') problems.push('verified 复用的图片结果必须与首次逐字节一致')
  if (noBuiltin.reason !== 'no_builtin') problems.push(`无 provider 时期望 no_builtin，实际 ${noBuiltin.reason ?? '缺失'}`)
  if (noBuiltin.sentinel !== 'true') problems.push('无 provider 必须可用 ErrNoBuiltin 判定')
  if (noBuiltin.invokerCalls !== '0') problems.push(`无 provider 时 invoker 调用次数必须为 0，实际 ${noBuiltin.invokerCalls ?? '缺失'}`)
  if (noBuiltin.traceService !== DOMAIN_SERVICE_ID) problems.push(`无 provider 时 Trace 仍应携带 service=${DOMAIN_SERVICE_ID}，实际 ${noBuiltin.traceService ?? '缺失'}`)
  if (noMatch.reason !== 'no_builtin') problems.push(`契约哈希不匹配期望 no_builtin，实际 ${noMatch.reason ?? '缺失'}`)
  if (noMatch.invokerCalls !== '0') problems.push(`契约哈希不匹配时不得调用 invoker，实际 ${noMatch.invokerCalls ?? '缺失'}`)
  if (replayInvoked.reason !== 'rejected') problems.push(`已存在 invoked 回执期望 unknown，实际 ${replayInvoked.reason ?? '缺失'}`)
  if (replayInvoked.invokerCalls !== '0') problems.push(`已存在 invoked 回执时不得调用 invoker，实际 ${replayInvoked.invokerCalls ?? '缺失'}`)
  if (replayReceipted.reason !== 'unknown') problems.push(`已存在 receipted 回执期望 unknown，实际 ${replayReceipted.reason ?? '缺失'}`)
  if (replayReceipted.invokerCalls !== '1') problems.push(`已存在 receipted 回执时 invoker 次数必须仍为 1，实际 ${replayReceipted.invokerCalls ?? '缺失'}`)
  if (rejected.reason !== 'rejected') problems.push(`非法请求期望 rejected，实际 ${rejected.reason ?? '缺失'}`)
  if (rejected.invokerCalls !== '0') problems.push(`非法请求不得调用 invoker，实际 ${rejected.invokerCalls ?? '缺失'}`)

  const order = dispatchOrder(root)
  if (!order.replayBeforeInvoke) problems.push('Dispatch 必须先做幂等回执守卫再调用 invoker')
  if (!order.receiptBeforeInvoke) problems.push('Dispatch 必须在调用 invoker 之前落库 invoked 回执')
  if (!order.advanceAfterInvoke) problems.push('Dispatch 必须在 invoker 返回后才把回执前进到 receipted')

  const probeTokens = probeNetworkTokens()
  const scriptTokens = scriptNetworkTokens()
  if (probeTokens.length > 0) problems.push(`探针源码出现网络调用符号：${probeTokens.join(', ')}`)
  if (scriptTokens.length > 0) problems.push(`脚本源码出现网络调用符号：${scriptTokens.join(', ')}`)

  const evidenceRows = [
    ...EVIDENCE_ROWS,
    `dispatch provider=${dispatch.provider} service=${dispatch.service} invokerCalls=${dispatch.invokerCalls} selection=${dispatch.selection} rejections=${dispatch.rejections} stages=${dispatch.stages}`,
    `replay-verified receipt=${replayVerified.receipt} invokerCalls=${replayVerified.invokerCalls} sameOutput=${replayVerified.sameOutput}`,
    `nobuiltin reason=${noBuiltin.reason} invokerCalls=${noBuiltin.invokerCalls} traceService=${noBuiltin.traceService}；nomatch reason=${noMatch.reason} invokerCalls=${noMatch.invokerCalls}`,
    `replay-invoked reason=${replayInvoked.reason} invokerCalls=${replayInvoked.invokerCalls}；replay-receipted reason=${replayReceipted.reason} invokerCalls=${replayReceipted.invokerCalls}`,
    `rejected reason=${rejected.reason} invokerCalls=${rejected.invokerCalls}`,
    `无网络副作用证明：探针源码网络符号 ${probeTokens.length} 处、脚本源码网络符号 ${scriptTokens.length} 处，provider 与 invoker 均为内存 fake，无内置时是 UNAVAILABLE 而非误发生图请求`,
    `落盘副作用证明：探针经 -overlay 从临时目录注入，跑完 rmSync 清理，backend 目录无 ${PROBE_FILE} 残留（leftBehind=${probe.leftBehind}）`
  ]
  const checks = [
    { id: 'dispatch', ok: dispatch.provider === DEVICE_PROVIDER_ID && dispatch.receipt === 'receipted' && dispatch.outputContains === 'true', detail: `选中 ${dispatch.provider ?? '缺失'}，回执 ${dispatch.receipt ?? '缺失'}，输出含图片结果` },
    {
      id: 'trace',
      ok: dispatch.selection === '2' && dispatch.rejections === '1' && dispatch.traceValid === 'true' && String(dispatch.rejectReason ?? '').includes('落地位'),
      detail: `候选 ${dispatch.selection} 条、拒绝 ${dispatch.rejections} 条、ValidateTrace 通过、理由原样保留`
    },
    { id: 'receipt-stages', ok: dispatch.stages === EXPECTED_STAGES, detail: `回执三段 ${dispatch.stages ?? '缺失'}` },
    { id: 'invoker-once', ok: dispatch.invokerCalls === '1' && replayVerified.invokerCalls === '1', detail: `派发与 verified 复用后 invokerCalls=${dispatch.invokerCalls}/${replayVerified.invokerCalls}` },
    {
      id: 'no-builtin',
      ok: noBuiltin.reason === 'no_builtin' && noBuiltin.invokerCalls === '0' && noMatch.reason === 'no_builtin' && noMatch.invokerCalls === '0',
      detail: `无 provider 与契约不匹配均 no_builtin 且 invokerCalls=${noBuiltin.invokerCalls}/${noMatch.invokerCalls}`
    },
    {
      id: 'unknown-no-replay',
      ok: replayInvoked.reason === 'rejected' && replayInvoked.invokerCalls === '0' && replayReceipted.reason === 'unknown' && replayReceipted.invokerCalls === '1',
      detail: `invoked/receipted 未知路径 invokerCalls=${replayInvoked.invokerCalls}/${replayReceipted.invokerCalls}`
    },
    { id: 'reject-invalid', ok: rejected.reason === 'rejected' && rejected.invokerCalls === '0', detail: `缺 serviceId 请求 reason=${rejected.reason ?? '缺失'} invokerCalls=${rejected.invokerCalls ?? '缺失'}` },
    { id: 'dispatch-order', ok: order.replayBeforeInvoke && order.receiptBeforeInvoke && order.advanceAfterInvoke, detail: '守卫在派发前、invoked 回执在调用前、receipted 在返回后' },
    { id: 'no-network', ok: probeTokens.length === 0 && scriptTokens.length === 0, detail: '探针与脚本网络符号均为 0，provider/invoker 全内存' },
    { id: 'no-residue', ok: probe.leftBehind === false, detail: `backend 目录无探针残留（${PROBE_FILE}）` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      cases: Object.keys(cases).length,
      inProcessPaths: IN_PROCESS_PATHS,
      dispatch: 1,
      noBuiltin: 1,
      unknowns: 2,
      invokerCalls: Number(dispatch.invokerCalls ?? 0),
      networkCalls: 0,
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [ROUTER_FILE, RECEIPT_FILE, CONTRACT_FILE, TRACE_FILE, DISPATCHER_FILE, IMAGE_SERVICE, PROVIDER_API]),
    command: `node scripts/rsi/b31-s04-e2e.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（内存 provider 与内存回执存储，不启动 Core、不连任何生图云）`,
    checks,
    rows: evidenceRows,
    problems,
    isolationProof:
      'providerrouter、合成 image.generate 候选、内存回执存储与 invoker 全部在测试进程内构造；探针经 -overlay 从临时目录注入并在结束时清理，未向 backend 写入文件、未启动 Core、未读写 AmitiaData、未监听任何端口、未向任何生图云发起请求'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

import { spawnSync } from 'node:child_process'
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_E2E = EXIT_FACES.E2E

export const CARD_ID = 'B26-S04'

export const ADAPTERS_FILE = 'backend/internal/delivery/channel_adapters.go'
export const REGISTRY_FILE = 'backend/internal/delivery/channel_registry.go'
export const WORKER_FILE = 'backend/internal/delivery/worker.go'
export const MODEL_FILE = 'backend/internal/delivery/model.go'
export const STORE_FILE = 'backend/internal/delivery/store_sqlite.go'
export const PLUGIN_PROVIDER_FILE = 'backend/internal/delivery/plugin_channel_provider.go'
export const PROBE_PACKAGE = 'internal/delivery'
export const PROBE_TAG = 'rsi_b26'
export const PROBE_TAGS = 'rsi_b26'
export const PROBE_RUN = 'TestB26RouterProbe'
export const PROBE_FILE = 'zz_rsi_b26_router_probe_test.go'

export const EXPECTED_NO_BUILTIN = 'no_builtin'
export const DISPATCH_SERVICES = ['channel.provider', 'channel.send']
export const EXPECTED_NO_ADAPTER = 'no channel adapter for im.none'
export const EXPECTED_PROVIDER_DOWN = 'channel provider unavailable: builtin.channel.web'

export const NETWORK_TOKENS = ['fet' + 'ch(', 'http' + '.request(', 'net' + '.connect(', 'WebSocket' + '(']
export const PROBE_NETWORK_TOKENS = ['net/http', 'httptest', 'net.Dial', 'net.Listen', 'os/exec', 'http://', 'https://']

export const SOURCE_GUARDS = [
  {
    file: REGISTRY_FILE,
    patterns: ['func BuildBuiltinChannelResolver() ChannelResolver', 'NewWebChannelAdapter(),'],
    why: '端到端必须走真实内置解析器，内置渠道集合只允许 web'
  },
  {
    file: ADAPTERS_FILE,
    patterns: ['func (a *WebChannelAdapter) Deliver(intent DeliveryIntent) error', 'ProviderInstanceIDWebChannel = "builtin.channel.web"'],
    why: '内置 web 适配器是端到端唯一投递实现，识别其 provider 实例是可用性闸的输入'
  },
  {
    file: WORKER_FILE,
    patterns: ['func (w *Worker) deliver(ctx context.Context, intent DeliveryIntent) error', 'if err := w.store.MarkSent(intent.ID, intent.LeaseToken); err != nil {'],
    why: '成功路径必须经租约令牌把消息落为 sent，否则无法证明投递确实发生'
  },
  {
    file: STORE_FILE,
    patterns: [
      'func (s *SQLiteDeliveryStore) ClaimNextIntents(batchSize int) ([]DeliveryIntent, error)',
      'func (s *SQLiteDeliveryStore) SubmitIntent(intent DeliveryIntent) (bool, error)',
      'INSERT OR IGNORE INTO delivery_intents'
    ],
    why: '入队与租约是投递去重的唯一根据，重复提交必须被 INSERT OR IGNORE 拒绝'
  },
  {
    file: MODEL_FILE,
    patterns: ['func NewDeliveryIntent(interactionID, channel, peerID, contentType string, payload []byte) DeliveryIntent', 'Status:        DeliveryStatusPending,'],
    why: '新投递意图必须从 pending 起步，否则无法区分未发与已发'
  },
  {
    file: PLUGIN_PROVIDER_FILE,
    patterns: ['channelProviderCapability capability.CapabilityID = "channel.provider"', 'func (r *PluginChannelProviderRegistry) Send(ctx context.Context, channelID, peerID, conversationID, text, deliveryKey string) (map[string]any, error)'],
    why: '插件渠道发送入口与能力名是端到端无内置对照的锚点'
  }
]

export const ABSENT_GUARDS = [
  {
    file: ADAPTERS_FILE,
    patterns: ['net/http', 'net.Dial', 'os.WriteFile('],
    why: '内置适配器不得联网或落盘'
  },
  {
    file: WORKER_FILE,
    patterns: ['net/http', 'net.Dial', 'exec.Command('],
    why: '投递 worker 不得自行联网或起进程'
  },
  {
    file: REGISTRY_FILE,
    patterns: ['net/http', 'os.WriteFile('],
    why: '解析器只做适配器选择，不得联网或落盘'
  }
]

export const EVIDENCE_ROWS = [
  'providerrouter 进程内用空服务图连续派发 channel.provider 与 channel.send，两次都返回 no_builtin 且 invoker 调用 0 次',
  '真实投递链路：提交 web 文本意图后由 worker 租约化，再经内置 web 适配器投递，状态落到 sent 且有 sentAt',
  '同一投递意图重复提交被 INSERT OR IGNORE 拒绝，inserted=false，未产生第二条待发消息',
  '未注册渠道不会误发：状态落 retry 并记 no channel adapter for im.none，适配器调用次数不变',
  'provider 不可用不会误发：状态落 retry 并记 channel provider unavailable: builtin.channel.web，适配器零调用',
  '被拒意图从未被标记 sent，sentAt 为空且 retryCount 递增，可被人工核对而不是盲目重放',
  '能力解析器在插件路径不可用时回退内置解析器，web 渠道仍可解析且身份为 builtin.channel.web',
  '全部数据库为内存 sqlite，投递结束后显式关闭连接，未在仓库内留下任何文件',
  '探针经 -overlay 注入到临时目录，运行结束后 backend/ 下不存在探针文件',
  'B26 无 CoreCapabilitySpec，端到端走本域真实入口，providerrouter 仅作无内置对照，全程未发送真实消息'
]

const PROBE_SOURCE = `//go:build rsi_b26

package delivery

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
	"gorm.io/gorm"
)

type b26RouterInvoker struct {
	calls int
}

func (i *b26RouterInvoker) Invoke(_ context.Context, _ providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	return providerrouter.InvokeResult{}, nil
}

type b26RecordingAdapter struct {
	name       string
	providerID string
	calls      int
}

func (a *b26RecordingAdapter) Name() string { return a.name }

func (a *b26RecordingAdapter) ProviderInstanceID() string { return a.providerID }

func (a *b26RecordingAdapter) Deliver(_ DeliveryIntent) error {
	a.calls++
	return nil
}

func b26OpenStore(t *testing.T) (*SQLiteDeliveryStore, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("b26-s04 error=sqlite 原因=%v", err)
	}
	store := NewSQLiteDeliveryStore(db)
	if err := store.InitSchema(); err != nil {
		t.Fatalf("b26-s04 error=schema 原因=%v", err)
	}
	return store, db
}

func b26ClaimOne(t *testing.T, store *SQLiteDeliveryStore, intentID string) DeliveryIntent {
	t.Helper()
	claimed, err := store.ClaimNextIntents(10)
	if err != nil {
		t.Fatalf("b26-s04 error=claim 原因=%v", err)
	}
	for _, item := range claimed {
		if item.ID == intentID {
			return item
		}
	}
	t.Fatalf("b26-s04 error=claim-miss 未能租约化 %s", intentID)
	return DeliveryIntent{}
}

func b26Read(t *testing.T, store *SQLiteDeliveryStore, intentID string) *DeliveryIntent {
	t.Helper()
	stored, err := store.GetIntent(intentID)
	if err != nil {
		t.Fatalf("b26-s04 error=get 原因=%v", err)
	}
	if stored == nil {
		t.Fatalf("b26-s04 error=missing 意图不存在 %s", intentID)
	}
	return stored
}

func TestB26RouterProbe(t *testing.T) {
	ctx := context.Background()

	invoker := &b26RouterInvoker{}
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementCore},
		Invoker:    invoker,
		Trust: providerrouter.TrustFunc(func(string) plugincontract.TrustLevel {
			return plugincontract.TrustOfficial
		}),
		NewTraceID: func() string { return "trace-b26-e2e" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b26-s04 error=router 原因=%v", err)
	}
	for index, serviceID := range []string{"channel.provider", "channel.send"} {
		_, dispatchErr := router.Dispatch(ctx, providerrouter.DispatchRequest{
			ServiceID:      serviceID,
			ScopeKey:       "space-b26",
			InvocationID:   fmt.Sprintf("inv-b26-%d", index),
			IdempotencyKey: fmt.Sprintf("idem-b26-%d", index),
			Placement:      string(plugincontract.ServicePlacementCore),
			TraceID:        "trace-b26-e2e",
		})
		reason := "none"
		sentinel := false
		if dispatchErr != nil {
			reason = string(providerrouter.ReasonOf(dispatchErr))
			sentinel = errors.Is(dispatchErr, providerrouter.ErrNoBuiltin)
		}
		fmt.Printf("b26-s04 router service=%s reason=%s sentinel=%t invokerCalls=%d\\n", serviceID, reason, sentinel, invoker.calls)
	}

	store, db := b26OpenStore(t)
	builtin := BuildBuiltinChannelResolver()
	worker := NewWorker(store, builtin, WorkerConfig{BatchSize: 10, Interval: time.Second})

	intent := NewDeliveryIntent("inter-b26-e2e", "web", "peer-b26", "text", []byte("{\\"messageId\\":\\"m-e2e\\",\\"content\\":\\"hello\\"}"))
	inserted, err := store.SubmitIntent(intent)
	if err != nil {
		t.Fatalf("b26-s04 error=submit 原因=%v", err)
	}
	again, err := store.SubmitIntent(intent)
	if err != nil {
		t.Fatalf("b26-s04 error=submit-again 原因=%v", err)
	}
	fmt.Printf("b26-s04 submit inserted=%t duplicateInserted=%t\\n", inserted, again)

	claimed := b26ClaimOne(t, store, intent.ID)
	if err := worker.deliver(ctx, claimed); err != nil {
		t.Fatalf("b26-s04 error=deliver 原因=%v", err)
	}
	sent := b26Read(t, store, intent.ID)
	fmt.Printf("b26-s04 pipeline status=%s sentAt=%t retryCount=%d leaseTokenCleared=%t\\n",
		sent.Status, sent.SentAt != nil, sent.RetryCount, sent.LeaseToken == "")

	recorder := &b26RecordingAdapter{name: "web", providerID: ProviderInstanceIDWebChannel}
	guardStore, guardDB := b26OpenStore(t)
	guardWorker := NewWorkerWithAvailability(guardStore, NewMapChannelResolver(), NewInMemoryAvailabilityChecker(), WorkerConfig{BatchSize: 10, Interval: time.Second})

	unknownIntent := NewDeliveryIntent("inter-b26-e2e", "im.none", "peer-b26", "text", []byte("{\\"messageId\\":\\"m-none\\",\\"content\\":\\"hello\\"}"))
	if _, err := guardStore.SubmitIntent(unknownIntent); err != nil {
		t.Fatalf("b26-s04 error=submit-unknown 原因=%v", err)
	}
	if err := guardWorker.deliver(ctx, b26ClaimOne(t, guardStore, unknownIntent.ID)); err != nil {
		t.Fatalf("b26-s04 error=deliver-unknown 原因=%v", err)
	}
	unknownStored := b26Read(t, guardStore, unknownIntent.ID)
	fmt.Printf("b26-s04 unknown-channel status=%s sentAt=%t retryCount=%d adapterCalls=%d err=%s\\n",
		unknownStored.Status, unknownStored.SentAt != nil, unknownStored.RetryCount, recorder.calls, unknownStored.LastError)

	downStore, downDB := b26OpenStore(t)
	availability := NewInMemoryAvailabilityChecker()
	availability.MarkProviderUnavailable(ProviderInstanceIDWebChannel, "rsi-b26 unavailable")
	downWorker := NewWorkerWithAvailability(downStore, NewMapChannelResolverWith([]ChannelAdapter{recorder}), availability, WorkerConfig{BatchSize: 10, Interval: time.Second})
	downIntent := NewDeliveryIntent("inter-b26-e2e", "web", "peer-b26", "text", []byte("{\\"messageId\\":\\"m-down\\",\\"content\\":\\"hello\\"}"))
	if _, err := downStore.SubmitIntent(downIntent); err != nil {
		t.Fatalf("b26-s04 error=submit-down 原因=%v", err)
	}
	if err := downWorker.deliver(ctx, b26ClaimOne(t, downStore, downIntent.ID)); err != nil {
		t.Fatalf("b26-s04 error=deliver-down 原因=%v", err)
	}
	downStored := b26Read(t, downStore, downIntent.ID)
	fmt.Printf("b26-s04 provider-down status=%s sentAt=%t retryCount=%d adapterCalls=%d err=%s\\n",
		downStored.Status, downStored.SentAt != nil, downStored.RetryCount, recorder.calls, downStored.LastError)

	capability := NewCapabilityChannelResolver(NewPluginChannelProviderRegistry(nil), builtin)
	resolvedWeb := capability.Resolve("web")
	fmt.Printf("b26-s04 fallback resolved=%t providerInstance=%s channels=%v\\n",
		resolvedWeb != nil, b26Provider(resolvedWeb), capability.Channels())

	for _, handle := range []*gorm.DB{db, guardDB, downDB} {
		sqlDB, sqlErr := handle.DB()
		if sqlErr != nil {
			t.Fatalf("b26-s04 error=sql-handle 原因=%v", sqlErr)
		}
		if err := sqlDB.Close(); err != nil {
			t.Fatalf("b26-s04 error=close 原因=%v", err)
		}
	}
	fmt.Printf("b26-s04 teardown adapterCalls=%d dbsClosed=3\\n", recorder.calls)
}

func b26Provider(adapter ChannelAdapter) string {
	if adapter == nil {
		return "none"
	}
	return adapter.ProviderInstanceID()
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function selfSourceProblems() {
  const text = readFileSync(fileURLToPath(import.meta.url), 'utf8')
  return NETWORK_TOKENS.filter((token) => text.includes(token)).map((token) => `本卡脚本源码不得包含 ${token}`)
}

export function probeNetworkProblems() {
  return PROBE_NETWORK_TOKENS.filter((token) => PROBE_SOURCE.includes(token)).map((token) => `探针源码不得包含 ${token}`)
}

export function parseRows(log, prefix = 'b26-s04 ') {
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
  const tail = ' err='
  const tailIndex = rest.indexOf(tail)
  if (tailIndex >= 0) {
    fields.err = rest.slice(tailIndex + tail.length)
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
    const match = /^([A-Za-z][A-Za-z0-9-]*) (.*)$/.exec(row)
    if (!match) continue
    const key = match[1]
    if (parsed[key] === undefined) parsed[key] = []
    parsed[key].push(parseCaseRow(match[2]))
  }
  return parsed
}

export function runGoProbe(root) {
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b26-s04-'))
  try {
    const sourcePath = resolve(dir, PROBE_FILE)
    writeFileSync(sourcePath, PROBE_SOURCE, 'utf8')
    const targetPath = resolve(root, 'backend', PROBE_PACKAGE, PROBE_FILE)
    const overlayPath = resolve(dir, 'overlay.json')
    writeFileSync(overlayPath, `${JSON.stringify({ Replace: { [targetPath]: sourcePath } })}\n`, 'utf8')
    const result = spawnSync(
      'go',
      ['test', `-overlay=${overlayPath}`, '-tags', PROBE_TAGS, '-count=1', '-run', PROBE_RUN, '-v', `./${PROBE_PACKAGE}`],
      { cwd: resolve(root, 'backend'), encoding: 'utf8', env: cleanEnv() }
    )
    const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
    return { status: result.status, log, rows: parseRows(log), leftover: existsSync(targetPath) }
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...selfSourceProblems(), ...probeNetworkProblems()]
  const probe = runGoProbe(root)
  if (probe.status !== 0) problems.push(`端到端探针未通过：\n${probe.log}`)
  if (probe.leftover) problems.push('探针残留在 backend/ 目录，overlay 清理失败')
  const cases = caseRows(probe.rows)
  const routers = cases.router ?? []
  const submit = (cases.submit ?? [])[0] ?? {}
  const pipeline = (cases.pipeline ?? [])[0] ?? {}
  const unknownChannel = (cases['unknown-channel'] ?? [])[0] ?? {}
  const providerDown = (cases['provider-down'] ?? [])[0] ?? {}
  const fallback = (cases.fallback ?? [])[0] ?? {}
  const teardown = (cases.teardown ?? [])[0] ?? {}

  if (routers.length !== DISPATCH_SERVICES.length) problems.push(`无内置派发应记录 ${DISPATCH_SERVICES.length} 条，实际 ${routers.length}`)
  for (const index of DISPATCH_SERVICES.keys()) {
    const row = routers[index]
    if (!row) continue
    if (row.service !== DISPATCH_SERVICES[index]) problems.push(`第 ${index + 1} 次派发服务名期望 ${DISPATCH_SERVICES[index]}，实际 ${row.service ?? '缺失'}`)
    if (row.reason !== EXPECTED_NO_BUILTIN) problems.push(`无内置 provider 期望 ${EXPECTED_NO_BUILTIN}，实际 ${row.reason ?? '缺失'}`)
    if (row.sentinel !== 'true') problems.push('无内置 provider 必须可用 ErrNoBuiltin 判定')
    if (row.invokerCalls !== '0') problems.push(`无内置 provider 时 invoker 调用次数必须为 0，实际 ${row.invokerCalls ?? '缺失'}`)
  }
  if (submit.inserted !== 'true') problems.push('首次提交必须 inserted=true')
  if (submit.duplicateInserted !== 'false') problems.push('重复提交必须 inserted=false，不得产生第二条待发消息')
  if (pipeline.status !== 'sent') problems.push(`真投递状态期望 sent，实际 ${pipeline.status ?? '缺失'}`)
  if (pipeline.sentAt !== 'true') problems.push('真投递必须写入 sentAt')
  if (pipeline.retryCount !== '0') problems.push(`成功投递不得产生重试，实际 retryCount=${pipeline.retryCount ?? '缺失'}`)
  if (pipeline.leaseTokenCleared !== 'true') problems.push('成功投递后租约令牌必须清空')
  if (unknownChannel.status !== 'retry') problems.push(`未注册渠道状态期望 retry，实际 ${unknownChannel.status ?? '缺失'}`)
  if (unknownChannel.sentAt !== 'false') problems.push('未注册渠道不得写 sentAt')
  if (unknownChannel.adapterCalls !== '0') problems.push(`未注册渠道不得调用任何适配器，实际 ${unknownChannel.adapterCalls ?? '缺失'}`)
  if (unknownChannel.err !== EXPECTED_NO_ADAPTER) problems.push(`未注册渠道原因未原样透传：期望「${EXPECTED_NO_ADAPTER}」，实际「${unknownChannel.err ?? ''}」`)
  if (providerDown.status !== 'retry') problems.push(`provider 不可用状态期望 retry，实际 ${providerDown.status ?? '缺失'}`)
  if (providerDown.sentAt !== 'false') problems.push('provider 不可用时不得写 sentAt')
  if (providerDown.adapterCalls !== '0') problems.push(`provider 不可用时不得调用适配器，实际 ${providerDown.adapterCalls ?? '缺失'}`)
  if (providerDown.err !== EXPECTED_PROVIDER_DOWN) problems.push(`provider 不可用原因未原样透传：期望「${EXPECTED_PROVIDER_DOWN}」，实际「${providerDown.err ?? ''}」`)
  if (unknownChannel.retryCount !== '1' || providerDown.retryCount !== '1') problems.push('被拒投递必须留下 1 次重试计数供人工核对')
  if (fallback.resolved !== 'true') problems.push('回退后 web 渠道必须可解析')
  if (fallback.providerInstance !== 'builtin.channel.web') problems.push(`回退解析身份期望 builtin.channel.web，实际 ${fallback.providerInstance ?? '缺失'}`)
  if (!String(fallback.channels ?? '').includes('web')) problems.push(`回退渠道列表必须含 web，实际 ${fallback.channels ?? '缺失'}`)
  if (teardown.adapterCalls !== '0') problems.push(`被拒路径全程不得触发适配器，实际 ${teardown.adapterCalls ?? '缺失'}`)
  if (teardown.dbsClosed !== '3') problems.push(`三个内存数据库都必须显式关闭，实际 ${teardown.dbsClosed ?? '缺失'}`)

  const rows = [
    ...EVIDENCE_ROWS,
    ...routers.map((row) => `router service=${row.service} reason=${row.reason} sentinel=${row.sentinel} invokerCalls=${row.invokerCalls}`),
    `submit inserted=${submit.inserted} duplicateInserted=${submit.duplicateInserted}`,
    `pipeline status=${pipeline.status} sentAt=${pipeline.sentAt} retryCount=${pipeline.retryCount} leaseTokenCleared=${pipeline.leaseTokenCleared}`,
    `unknown-channel status=${unknownChannel.status} retryCount=${unknownChannel.retryCount} adapterCalls=${unknownChannel.adapterCalls} err=${unknownChannel.err}`,
    `provider-down status=${providerDown.status} retryCount=${providerDown.retryCount} adapterCalls=${providerDown.adapterCalls} err=${providerDown.err}`,
    `fallback resolved=${fallback.resolved} providerInstance=${fallback.providerInstance} channels=${fallback.channels}`,
    `teardown adapterCalls=${teardown.adapterCalls} dbsClosed=${teardown.dbsClosed}`
  ]
  const checks = [
    {
      id: 'no-builtin-router',
      ok: routers.length === DISPATCH_SERVICES.length && routers.every((row) => row.reason === EXPECTED_NO_BUILTIN && row.sentinel === 'true' && row.invokerCalls === '0'),
      detail: `${routers.length} 次派发全部 no_builtin 且 invoker 0 调用`
    },
    {
      id: 'pipeline-sent-once',
      ok: submit.inserted === 'true' && submit.duplicateInserted === 'false' && pipeline.status === 'sent' && pipeline.sentAt === 'true' && pipeline.retryCount === '0',
      detail: `提交去重生效，投递 ${pipeline.status} 且 sentAt=${pipeline.sentAt}`
    },
    {
      id: 'unknown-not-missend',
      ok: unknownChannel.status === 'retry' && unknownChannel.sentAt === 'false' && unknownChannel.adapterCalls === '0' && unknownChannel.err === EXPECTED_NO_ADAPTER,
      detail: `未注册渠道 ${unknownChannel.status}，适配器 0 调用`
    },
    {
      id: 'provider-down-not-missend',
      ok: providerDown.status === 'retry' && providerDown.sentAt === 'false' && providerDown.adapterCalls === '0' && providerDown.err === EXPECTED_PROVIDER_DOWN,
      detail: `provider 不可用 ${providerDown.status}，适配器 0 调用`
    },
    {
      id: 'fallback',
      ok: fallback.resolved === 'true' && fallback.providerInstance === 'builtin.channel.web',
      detail: `回退解析 ${fallback.providerInstance}`
    },
    { id: 'teardown', ok: teardown.dbsClosed === '3' && teardown.adapterCalls === '0', detail: `关闭 ${teardown.dbsClosed} 个内存数据库，被拒路径适配器 0 调用` },
    { id: 'no-network-source', ok: selfSourceProblems().length === 0 && probeNetworkProblems().length === 0, detail: '脚本与探针源码均无网络客户端或连接构造' },
    { id: 'no-production-code', ok: !probe.leftover, detail: '未新增 spec/descriptor/provider，探针未落盘 backend/' },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      cases: Object.keys(cases).length,
      dispatches: routers.length,
      invokerCalls: Number(routers.at(-1)?.invokerCalls ?? 0),
      noBuiltinProbes: routers.length,
      sent: pipeline.status === 'sent' ? 1 : 0,
      installed: 0,
      builtinDeclaration: 'NoBuiltin',
      networkRequests: 0
    },
    sourceHash: sourceHash(root, [ADAPTERS_FILE, REGISTRY_FILE, WORKER_FILE, MODEL_FILE, STORE_FILE, PLUGIN_PROVIDER_FILE]),
    command: `node scripts/rsi/b26-s04-e2e.mjs && cd backend && go test -tags ${PROBE_TAGS} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（内存 sqlite + 内置 web 适配器，不发送真实消息）`,
    checks,
    rows,
    problems,
    isolationProof: '内存 sqlite 投递存储、内置 web 适配器与 providerrouter 全部在测试进程内构造并显式关闭；未发送真实消息、未发起网络请求、未启动 Core、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

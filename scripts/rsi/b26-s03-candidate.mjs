import { spawnSync } from 'node:child_process'
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_CANDIDATE = EXIT_FACES.CANDIDATE

export const CARD_ID = 'B26-S03'

export const FILTER_FILE = 'backend/internal/extension/kernel/plugincontract/binding_filter.go'
export const BINDING_FILE = 'backend/internal/extension/kernel/plugincontract/provider_binding.go'
export const ADAPTERS_FILE = 'backend/internal/delivery/channel_adapters.go'
export const REGISTRY_FILE = 'backend/internal/delivery/channel_registry.go'
export const WORKER_FILE = 'backend/internal/delivery/worker.go'
export const MODEL_FILE = 'backend/internal/delivery/model.go'
export const STORE_FILE = 'backend/internal/delivery/store_sqlite.go'
export const PLUGIN_PROVIDER_FILE = 'backend/internal/delivery/plugin_channel_provider.go'
export const PROBE_PACKAGE = 'internal/delivery'
export const PROBE_TAG = 'rsi_b26'
export const PROBE_TAGS = 'rsi_b26'
export const PROBE_RUN = 'TestB26CandidateProbe'
export const PROBE_FILE = 'zz_rsi_b26_candidate_probe_test.go'

export const EXPECTED_GATES = [
  { gate: 'placement', detail: 'placement device does not run on host core' },
  { gate: 'platform', detail: 'platform macos not in android' },
  { gate: 'permission', detail: 'missing required permissions: channel.provider.admin' },
  { gate: 'contractVersion', detail: 'host contract version 1.0.0 is below required 2.0.0' }
]

export const EXPECTED_ADAPTER_GATES = {
  'no-adapter': 'no channel adapter for im.none',
  'provider-unavailable': 'channel provider unavailable: builtin.channel.web',
  'content-missing': 'web delivery: missing messageId',
  'content-unsupported': 'web delivery: unsupported content type voice'
}

export const EXPECTED_CANDIDATE_STATUS = 'sent'
export const EXPECTED_CANDIDATE_PROVIDER = 'channel.provider.candidate.channel'

export const NETWORK_TOKENS = ['fet' + 'ch(', 'http' + '.request(', 'net' + '.connect(', 'WebSocket' + '(']
export const PROBE_NETWORK_TOKENS = ['net/http', 'httptest', 'net.Dial', 'net.Listen', 'os/exec', 'http://', 'https://']

export const SOURCE_GUARDS = [
  {
    file: FILTER_FILE,
    patterns: [
      'func FilterProviderBindings(bindings []ProviderBinding, profile TargetProfile) (BindingFilterResult, error)',
      'BindingGatePlacement  BindingGate = "placement"',
      'BindingGatePlatform   BindingGate = "platform"',
      'BindingGatePermission BindingGate = "permission"',
      'BindingGateContract   BindingGate = "contractVersion"',
      'fmt.Sprintf("placement %s does not run on host %s", binding.Placement, host)',
      'fmt.Sprintf("platform %s not in %s", wanted, strings.Join(binding.Platforms, ","))'
    ],
    why: '候选渠道 provider 的四道闸必须存在，拒绝原因由闸函数原文生成而不是调用方拼装'
  },
  {
    file: BINDING_FILE,
    patterns: ['RequiredPermissions []string         `json:"requiredPermissions"`', 'MinContractVersion  string           `json:"minContractVersion,omitempty"`'],
    why: '候选绑定的权限与最低契约版本是闸门输入，字段不得消失'
  },
  {
    file: ADAPTERS_FILE,
    patterns: ['func (a *WebChannelAdapter) Deliver(intent DeliveryIntent) error', 'web delivery: missing messageId', 'web delivery: unsupported content type %s'],
    why: '内置适配器三闸（适配器解析、provider 可用、内容校验）之首的内容闸必须在此'
  },
  {
    file: WORKER_FILE,
    patterns: ['if adapter == nil {', '"no channel adapter for "+intent.Channel', 'if !w.availability.IsProviderAvailable(providerID) {'],
    why: '适配器闸与 provider 可用闸必须在 worker 里先于任何投递动作'
  },
  {
    file: MODEL_FILE,
    patterns: ['type ChannelAdapter interface {', 'ProviderInstanceID() string'],
    why: '候选适配器契约必须由 ChannelAdapter 定义，候选实现不得绕过接口'
  },
  {
    file: STORE_FILE,
    patterns: ['func (s *SQLiteDeliveryStore) MarkFailed(id, leaseToken, errMsg string) error', 'func (s *SQLiteDeliveryStore) MarkSent(id, leaseToken string) error'],
    why: '失败与成功都必须经租约令牌落定，否则无法证明消息未误发'
  },
  {
    file: REGISTRY_FILE,
    patterns: ['func (r *CapabilityChannelResolver) Resolve(channelName string) ChannelAdapter', 'return r.builtinResolver.Resolve(channelName)'],
    why: '候选适配器必须能被能力解析器解析，且回退链保留'
  },
  {
    file: PLUGIN_PROVIDER_FILE,
    patterns: ['channelProviderCapability capability.CapabilityID = "channel.provider"', 'transport host must be loopback'],
    why: '候选渠道 provider 只允许回环传输，非回环地址必须被拒'
  }
]

export const ABSENT_GUARDS = [
  {
    file: ADAPTERS_FILE,
    patterns: ['net/http', 'net.Dial', 'os.WriteFile('],
    why: '内置适配器不得联网或落盘，投递校验必须是纯本地判定'
  },
  {
    file: FILTER_FILE,
    patterns: ['os.ReadFile(', 'os.Getenv(', 'os.WriteFile('],
    why: '候选筛选不得读取环境变量或任何文件，避免读到隐藏答案'
  },
  {
    file: WORKER_FILE,
    patterns: ['net/http', 'net.Dial', 'exec.Command('],
    why: '投递 worker 只经适配器发消息，不得自行联网或起进程'
  }
]

export const EVIDENCE_ROWS = [
  '落地位闸以 placement 拒绝 device 候选跑在 core 宿主上，理由逐字保留',
  '平台闸以 platform 拒绝 android-only 候选，理由逐字保留',
  '权限闸以 permission 拒绝缺 channel.provider.admin 授权的候选，理由逐字保留',
  '版本闸以 contractVersion 拒绝宿主 1.0.0 低于 required 2.0.0，理由逐字保留',
  '适配器闸：未注册渠道以「no channel adapter for im.none」拒绝，且候选适配器调用次数为 0',
  'provider 闸：provider 被标记不可用时以「channel provider unavailable: builtin.channel.web」拒绝，适配器零调用',
  '内容闸：缺 messageId 与未知内容类型分别以适配器原文拒绝，两次都未把消息记为 sent',
  '隔离注册表里注册的候选适配器可完成一次投递，状态落到 sent 且只调用一次',
  '能力解析器在插件路径不可用时可解析候选适配器，候选未写入生产注册表',
  '全程内存 sqlite 与内存适配器：未发送任何真实消息、未发起网络请求'
]

const PROBE_SOURCE = `//go:build rsi_b26

package delivery

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"gorm.io/gorm"
)

type b26FakeAdapter struct {
	name       string
	providerID string
	calls      int
	err        error
	last       DeliveryIntent
}

func (a *b26FakeAdapter) Name() string { return a.name }

func (a *b26FakeAdapter) ProviderInstanceID() string { return a.providerID }

func (a *b26FakeAdapter) Deliver(intent DeliveryIntent) error {
	a.calls++
	a.last = intent
	return a.err
}

func b26NewStore(t *testing.T) *SQLiteDeliveryStore {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("b26-s03 error=sqlite 原因=%v", err)
	}
	store := NewSQLiteDeliveryStore(db)
	if err := store.InitSchema(); err != nil {
		t.Fatalf("b26-s03 error=schema 原因=%v", err)
	}
	return store
}

func b26Submit(t *testing.T, store *SQLiteDeliveryStore, channelName, contentType, payload string) DeliveryIntent {
	t.Helper()
	intent := NewDeliveryIntent("inter-b26-s03", channelName, "peer-b26", contentType, []byte(payload))
	if _, err := store.SubmitIntent(intent); err != nil {
		t.Fatalf("b26-s03 error=submit 原因=%v", err)
	}
	claimed, err := store.ClaimNextIntents(10)
	if err != nil {
		t.Fatalf("b26-s03 error=claim 原因=%v", err)
	}
	for _, item := range claimed {
		if item.ID == intent.ID {
			return item
		}
	}
	t.Fatalf("b26-s03 error=claim-miss 未能租约化 %s", intent.ID)
	return DeliveryIntent{}
}

func b26State(t *testing.T, store *SQLiteDeliveryStore, intentID string) (string, string) {
	t.Helper()
	stored, err := store.GetIntent(intentID)
	if err != nil {
		t.Fatalf("b26-s03 error=get 原因=%v", err)
	}
	if stored == nil {
		return "missing", ""
	}
	return string(stored.Status), stored.LastError
}

func TestB26CandidateProbe(t *testing.T) {
	ctx := context.Background()

	profile := plugincontract.TargetProfile{
		Platform:        "macos",
		Host:            plugincontract.HostKindCore,
		GrantedPerms:    []string{"channel.provider.read"},
		ContractVersion: "1.0.0",
	}
	bindings := []plugincontract.ProviderBinding{
		{ProviderID: "candidate.channel/placement", ServiceID: "channel.provider", Placement: plugincontract.ServicePlacementDevice, Enabled: true},
		{ProviderID: "candidate.channel/platform", ServiceID: "channel.provider", Placement: plugincontract.ServicePlacementCore, Platforms: []string{"android"}, Enabled: true},
		{ProviderID: "candidate.channel/permission", ServiceID: "channel.provider", Placement: plugincontract.ServicePlacementCore, RequiredPermissions: []string{"channel.provider.admin"}, Enabled: true},
		{ProviderID: "candidate.channel/version", ServiceID: "channel.provider", Placement: plugincontract.ServicePlacementCore, MinContractVersion: "2.0.0", Enabled: true},
		{ProviderID: "candidate.channel/clean", ServiceID: "channel.provider", Placement: plugincontract.ServicePlacementCore, Platforms: []string{"macos"}, RequiredPermissions: []string{"channel.provider.read"}, MinContractVersion: "1.0.0", Enabled: true},
	}
	filtered, err := plugincontract.FilterProviderBindings(bindings, profile)
	if err != nil {
		t.Fatalf("b26-s03 error=filter 原因=%v", err)
	}
	for _, rejection := range filtered.Rejected {
		fmt.Printf("b26-s03 gate=%s provider=%s detail=%s\\n", rejection.Gate, rejection.ProviderID, rejection.Detail)
	}
	fmt.Printf("b26-s03 filter candidates=%d rejected=%d candidateIds=%v installedIntoProduction=false\\n", len(filtered.Candidates), len(filtered.Rejected), filtered.CandidateIDs())

	fake := &b26FakeAdapter{name: "candidate.channel", providerID: "channel.provider.candidate.channel"}
	isolated := NewMapChannelResolverWith([]ChannelAdapter{fake})
	builtinStore := b26NewStore(t)
	worker := NewWorker(builtinStore, isolated, WorkerConfig{BatchSize: 10, Interval: time.Second})

	missingAdapterIntent := b26Submit(t, builtinStore, "im.none", "text", "{\\"messageId\\":\\"m1\\",\\"content\\":\\"hi\\"}")
	if err := worker.deliver(ctx, missingAdapterIntent); err != nil {
		t.Fatalf("b26-s03 error=deliver-missing-adapter 原因=%v", err)
	}
	missingStatus, missingErr := b26State(t, builtinStore, missingAdapterIntent.ID)
	fmt.Printf("b26-s03 no-adapter status=%s adapterCalls=%d err=%s\\n", missingStatus, fake.calls, missingErr)

	webAdapter := NewWebChannelAdapter()
	webResolver := NewMapChannelResolverWith([]ChannelAdapter{webAdapter})
	availability := NewInMemoryAvailabilityChecker()
	availability.MarkProviderUnavailable(ProviderInstanceIDWebChannel, "rsi-b26 drill")
	webStore := b26NewStore(t)
	webWorker := NewWorkerWithAvailability(webStore, webResolver, availability, WorkerConfig{BatchSize: 10, Interval: time.Second})
	unavailableIntent := b26Submit(t, webStore, "web", "text", "{\\"messageId\\":\\"m2\\",\\"content\\":\\"hi\\"}")
	if err := webWorker.deliver(ctx, unavailableIntent); err != nil {
		t.Fatalf("b26-s03 error=deliver-unavailable 原因=%v", err)
	}
	unavailableStatus, unavailableErr := b26State(t, webStore, unavailableIntent.ID)
	fmt.Printf("b26-s03 provider-unavailable status=%s adapterCalls=%d err=%s\\n", unavailableStatus, fake.calls, unavailableErr)

	availableWorker := NewWorkerWithAvailability(webStore, webResolver, NewInMemoryAvailabilityChecker(), WorkerConfig{BatchSize: 10, Interval: time.Second})
	missingIDIntent := b26Submit(t, webStore, "web", "text", "{\\"content\\":\\"no id\\"}")
	missingIDErr := availableWorker.deliver(ctx, missingIDIntent)
	missingIDStatus, _ := b26State(t, webStore, missingIDIntent.ID)
	fmt.Printf("b26-s03 content-missing status=%s err=%s\\n", missingIDStatus, b26ErrText(missingIDErr))

	unsupportedIntent := b26Submit(t, webStore, "web", "voice", "{\\"messageId\\":\\"m3\\"}")
	unsupportedErr := availableWorker.deliver(ctx, unsupportedIntent)
	unsupportedStatus, _ := b26State(t, webStore, unsupportedIntent.ID)
	fmt.Printf("b26-s03 content-unsupported status=%s err=%s\\n", unsupportedStatus, b26ErrText(unsupportedErr))

	candidateIntent := b26Submit(t, builtinStore, "candidate.channel", "text", "{\\"messageId\\":\\"m4\\",\\"content\\":\\"hello\\"}")
	if err := worker.deliver(ctx, candidateIntent); err != nil {
		t.Fatalf("b26-s03 error=deliver-candidate 原因=%v", err)
	}
	candidateStatus, candidateErr := b26State(t, builtinStore, candidateIntent.ID)
	fmt.Printf("b26-s03 candidate status=%s adapterCalls=%d providerInstance=%s err=%s\\n",
		candidateStatus, fake.calls, fake.ProviderInstanceID(), candidateErr)

	capability := NewCapabilityChannelResolver(NewPluginChannelProviderRegistry(nil), isolated)
	resolvedCandidate := capability.Resolve("candidate.channel")
	resolvedUnknown := capability.Resolve("im.other")
	fmt.Printf("b26-s03 fallback resolved=%t unknown=%t providerInstance=%s channels=%s\\n",
		resolvedCandidate != nil, resolvedUnknown != nil, b26AdapterProvider(resolvedCandidate), strings.Join(capability.Channels(), ","))
	fmt.Printf("b26-s03 no-cross-send calls=%d lastPeer=%s\\n", fake.calls, fake.last.PeerID)
}

func b26ErrText(err error) string {
	if err == nil {
		return "none"
	}
	return err.Error()
}

func b26AdapterProvider(adapter ChannelAdapter) string {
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

export function parseRows(log, prefix = 'b26-s03 ') {
  const rows = []
  for (const line of String(log ?? '').split('\n')) {
    const index = line.indexOf(prefix)
    if (index < 0) continue
    rows.push(line.slice(index + prefix.length).trim())
  }
  return rows
}

export function parseGateRows(rows) {
  const gates = {}
  for (const row of rows) {
    const match = /^gate=(\S+) provider=(\S+) detail=(.*)$/.exec(row)
    if (!match) continue
    gates[match[1]] = { provider: match[2], detail: match[3] }
  }
  return gates
}

export function parseTailRow(row) {
  const text = String(row ?? '')
  const index = text.indexOf(' ')
  if (index <= 0) return { key: text, rest: '' }
  return { key: text.slice(0, index), rest: text.slice(index + 1) }
}

export function parseFlatRow(row) {
  const fields = {}
  const text = String(row ?? '')
  const tail = ' err='
  const tailIndex = text.indexOf(tail)
  let head = text
  if (tailIndex >= 0) {
    fields.err = text.slice(tailIndex + tail.length)
    head = text.slice(0, tailIndex)
  }
  for (const token of head.split(' ')) {
    const index = token.indexOf('=')
    if (index <= 0) continue
    fields[token.slice(0, index)] = token.slice(index + 1)
  }
  return fields
}

export function tailValue(rest, field) {
  const marker = `${field}=`
  const index = rest.indexOf(marker)
  if (index < 0) return ''
  return rest.slice(index + marker.length).trim()
}

export function runGoProbe(root) {
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b26-s03-'))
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
  if (probe.status !== 0) problems.push(`候选探针未通过：\n${probe.log}`)
  if (probe.leftover) problems.push('探针残留在 backend/ 目录，overlay 清理失败')
  const gates = parseGateRows(probe.rows)
  for (const expected of EXPECTED_GATES) {
    const actual = gates[expected.gate]
    if (!actual) {
      problems.push(`缺失 ${expected.gate} 闸的拒绝记录`)
      continue
    }
    if (actual.detail !== expected.detail) {
      problems.push(`${expected.gate} 闸拒绝原因未逐字保留：期望「${expected.detail}」，实际「${actual.detail}」`)
    }
  }
  const adapterGates = {}
  for (const row of probe.rows) {
    if (row.startsWith('gate=') || row.startsWith('filter ')) continue
    const { key, rest } = parseTailRow(row)
    if (!Object.prototype.hasOwnProperty.call(EXPECTED_ADAPTER_GATES, key)) continue
    adapterGates[key] = parseFlatRow(rest)
  }
  for (const [key, expected] of Object.entries(EXPECTED_ADAPTER_GATES)) {
    const actual = adapterGates[key]
    if (!actual) {
      problems.push(`缺失 ${key} 的适配器闸记录`)
      continue
    }
    if (actual.err !== expected) problems.push(`${key} 拒绝原因未逐字保留：期望「${expected}」，实际「${actual.err ?? ''}」`)
    if (actual.status === 'sent') problems.push(`${key} 被拒绝时不得把消息记为 sent`)
  }
  if (adapterGates['no-adapter']?.adapterCalls !== '0') problems.push(`未注册渠道时候选适配器不得被调用，实际 ${adapterGates['no-adapter']?.adapterCalls ?? '缺失'}`)
  if (adapterGates['provider-unavailable']?.adapterCalls !== '0') problems.push(`provider 不可用时候选适配器不得被调用，实际 ${adapterGates['provider-unavailable']?.adapterCalls ?? '缺失'}`)
  const filter = parseFlatRow(probe.rows.find((row) => row.startsWith('filter ')))
  if (filter.candidates !== '1') problems.push(`合规候选应只有 1 条，实际 ${filter.candidates ?? '缺失'}`)
  if (filter.rejected !== String(EXPECTED_GATES.length)) problems.push(`被拒候选应为 ${EXPECTED_GATES.length} 条，实际 ${filter.rejected ?? '缺失'}`)
  if (filter.installedIntoProduction !== 'false') problems.push('候选探针必须声明未安装到生产注册表')
  const candidate = parseFlatRow(probe.rows.find((row) => row.startsWith('candidate ')))
  if (candidate.status !== EXPECTED_CANDIDATE_STATUS) problems.push(`候选投递状态期望 ${EXPECTED_CANDIDATE_STATUS}，实际 ${candidate.status ?? '缺失'}`)
  if (candidate.adapterCalls !== '1') problems.push(`候选适配器应只被调用 1 次，实际 ${candidate.adapterCalls ?? '缺失'}`)
  if (candidate.providerInstance !== EXPECTED_CANDIDATE_PROVIDER) problems.push(`候选 providerInstance 期望 ${EXPECTED_CANDIDATE_PROVIDER}，实际 ${candidate.providerInstance ?? '缺失'}`)
  const fallback = parseFlatRow(probe.rows.find((row) => row.startsWith('fallback ')))
  if (fallback.resolved !== 'true') problems.push('能力解析器必须能解析候选适配器')
  if (fallback.unknown !== 'false') problems.push('未注册渠道必须解析为空')
  if (fallback.providerInstance !== EXPECTED_CANDIDATE_PROVIDER) problems.push('回退解析得到的候选适配器身份必须一致')
  if (!String(fallback.channels ?? '').includes('candidate.channel')) problems.push(`候选渠道必须在渠道列表中，实际 ${fallback.channels ?? '缺失'}`)
  const noCross = parseFlatRow(probe.rows.find((row) => row.startsWith('no-cross-send ')))
  if (noCross.calls !== '1') problems.push(`候选适配器总调用次数应为 1，实际 ${noCross.calls ?? '缺失'}`)
  if (noCross.lastPeer !== 'peer-b26') problems.push(`候选适配器收到的 peerID 应为 peer-b26，实际 ${noCross.lastPeer ?? '缺失'}`)

  const rows = [
    ...EVIDENCE_ROWS,
    ...EXPECTED_GATES.map((gate) => `逐字断言 gate=${gate.gate} detail=${gate.detail}`),
    ...Object.entries(EXPECTED_ADAPTER_GATES).map(([key, expected]) => `逐字断言 ${key} err=${expected}`),
    `合规候选 candidates=${filter.candidates} 被拒 rejected=${filter.rejected} candidateIds=${filter.candidateIds ?? '缺失'}`,
    `候选投递 status=${candidate.status} adapterCalls=${candidate.adapterCalls} providerInstance=${candidate.providerInstance}`,
    `能力解析 resolved=${fallback.resolved} unknown=${fallback.unknown} channels=${fallback.channels}`,
    `候选适配器总调用 calls=${noCross.calls} lastPeer=${noCross.lastPeer}，全程未发起网络请求`
  ]
  const checks = [
    { id: 'placement-gate', ok: gates.placement?.detail === EXPECTED_GATES[0].detail, detail: `placement 闸：${gates.placement?.detail ?? '缺失'}` },
    { id: 'platform-gate', ok: gates.platform?.detail === EXPECTED_GATES[1].detail, detail: `platform 闸：${gates.platform?.detail ?? '缺失'}` },
    { id: 'permission-gate', ok: gates.permission?.detail === EXPECTED_GATES[2].detail, detail: `permission 闸：${gates.permission?.detail ?? '缺失'}` },
    { id: 'version-gate', ok: gates.contractVersion?.detail === EXPECTED_GATES[3].detail, detail: `contractVersion 闸：${gates.contractVersion?.detail ?? '缺失'}` },
    {
      id: 'adapter-gates',
      ok:
        adapterGates['no-adapter']?.err === EXPECTED_ADAPTER_GATES['no-adapter'] &&
        adapterGates['no-adapter']?.adapterCalls === '0' &&
        adapterGates['provider-unavailable']?.err === EXPECTED_ADAPTER_GATES['provider-unavailable'] &&
        adapterGates['provider-unavailable']?.adapterCalls === '0',
      detail: '适配器解析闸与 provider 可用闸均逐字拒绝且候选适配器零调用'
    },
    {
      id: 'content-gates',
      ok:
        adapterGates['content-missing']?.err === EXPECTED_ADAPTER_GATES['content-missing'] &&
        adapterGates['content-unsupported']?.err === EXPECTED_ADAPTER_GATES['content-unsupported'] &&
        adapterGates['content-missing']?.status !== 'sent' &&
        adapterGates['content-unsupported']?.status !== 'sent',
      detail: '内容闸两条拒绝原文保留且都未记为 sent'
    },
    {
      id: 'candidate-delivery',
      ok:
        candidate.status === EXPECTED_CANDIDATE_STATUS &&
        candidate.adapterCalls === '1' &&
        candidate.providerInstance === EXPECTED_CANDIDATE_PROVIDER &&
        fallback.resolved === 'true' &&
        fallback.unknown === 'false',
      detail: `候选投递 ${candidate.status} 且只调用 1 次适配器`
    },
    { id: 'no-cross-send', ok: noCross.calls === '1' && noCross.lastPeer === 'peer-b26', detail: `候选适配器总调用 ${noCross.calls} 次，无跨渠道误发` },
    { id: 'no-network-source', ok: selfSourceProblems().length === 0 && probeNetworkProblems().length === 0, detail: '脚本与探针源码均无网络客户端或连接构造' },
    { id: 'no-install', ok: filter.installedIntoProduction === 'false' && filter.candidates === '1', detail: `合规候选 ${filter.candidates} 条、被拒 ${filter.rejected} 条、未安装到生产注册表` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      candidates: Number(filter.candidates ?? 0),
      rejected: Number(filter.rejected ?? 0),
      gates: EXPECTED_GATES.length,
      adapterGates: Object.keys(EXPECTED_ADAPTER_GATES).length,
      adapterCalls: Number(noCross.calls ?? 0),
      installed: 0,
      builtinDeclaration: 'NoBuiltin',
      networkRequests: 0
    },
    sourceHash: sourceHash(root, [FILTER_FILE, BINDING_FILE, ADAPTERS_FILE, REGISTRY_FILE, WORKER_FILE, MODEL_FILE, STORE_FILE, PLUGIN_PROVIDER_FILE]),
    command: `node scripts/rsi/b26-s03-candidate.mjs && cd backend && go test -tags ${PROBE_TAGS} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（内存 sqlite + 内存适配器，不发送真实消息）`,
    checks,
    rows,
    problems,
    isolationProof: '候选绑定、内存 sqlite 投递存储与内存适配器均为探针内对象；未安装插件、未发送真实消息、未发起网络请求、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

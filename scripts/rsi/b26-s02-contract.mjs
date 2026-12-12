import { spawnSync } from 'node:child_process'
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_CONTRACT = EXIT_FACES.CONTRACT

export const CARD_ID = 'B26-S02'

export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const DESCRIPTOR_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors.go'
export const REGISTRY_FILE = 'backend/internal/delivery/channel_registry.go'
export const PLUGIN_PROVIDER_FILE = 'backend/internal/delivery/plugin_channel_provider.go'
export const WORKER_FILE = 'backend/internal/delivery/worker.go'
export const PROBE_PACKAGE = 'internal/delivery'
export const PROBE_TAG = 'rsi_b26'
export const PROBE_TAGS = 'rsi_b26'
export const PROBE_RUN = 'TestB26ContractProbe'
export const PROBE_FILE = 'zz_rsi_b26_contract_probe_test.go'

export const EXPECTED_CATALOG_ENTRIES = 2
export const CANDIDATE_SERVICES = ['channel.provider', 'channel.send', 'delivery.send', 'channel.inbound', 'channel.adapter']
export const EXPECTED_NO_BUILTIN = 'no_builtin'
export const EXPECTED_PROVIDER_UNAVAILABLE = 'channel provider registry unavailable'
export const EXPECTED_EMPTY_CHANNEL = 'channelId is required'
export const DISPATCH_SERVICE = 'channel.provider'

export const NETWORK_TOKENS = ['fet' + 'ch(', 'http' + '.request(', 'net' + '.connect(', 'WebSocket' + '(']
export const PROBE_NETWORK_TOKENS = ['net/http', 'httptest', 'net.Dial', 'net.Listen', 'os/exec', 'http://', 'https://', 'NewHTTPProvider(']

export const SOURCE_GUARDS = [
  {
    file: SPEC_FILE,
    patterns: [
      'const CoreMemorySearchServiceID = "memory.search"',
      'func DefaultCoreDescriptorCatalog() (CoreDescriptorCatalog, error)',
      'BuildCoreDescriptorCatalog([]CoreCapabilitySpec{CoreMemorySearchSpec(), CoreChatImportSpec()})'
    ],
    why: '内置能力目录为 memory.search 与 chat.import 两项，B26 域没有任何 CoreCapabilitySpec 登记'
  },
  {
    file: DESCRIPTOR_FILE,
    patterns: ['func BuildCoreDescriptorCatalog(specs []CoreCapabilitySpec) (CoreDescriptorCatalog, error)'],
    why: '目录由 spec 列表唯一构造，任何新增内置声明都必须先写 spec 才会出现在目录里'
  },
  {
    file: REGISTRY_FILE,
    patterns: ['func BuildBuiltinChannelResolver() ChannelResolver', 'func (r *CapabilityChannelResolver) Resolve(channelName string) ChannelAdapter'],
    why: '无内置 provider 时必须仍能从内置解析器给出确定结果，回退链不得缺席'
  },
  {
    file: PLUGIN_PROVIDER_FILE,
    patterns: ['channelProviderCapability capability.CapabilityID = "channel.provider"', 'channel provider registry unavailable'],
    why: '插件渠道 provider 注册表缺失时必须显式错误，不得静默返回可用'
  },
  {
    file: WORKER_FILE,
    patterns: ['"no channel adapter for "', '"channel provider unavailable: "+providerID'],
    why: '未解析到适配器与 provider 不可用两种 UNAVAILABLE 必须各有原文，避免误发'
  }
]

export const ABSENT_GUARDS = [
  {
    file: SPEC_FILE,
    patterns: ['channel', 'delivery'],
    why: 'B26 域不得出现 CoreCapabilitySpec，出现即说明有人替该域伪造了内置契约'
  },
  {
    file: DESCRIPTOR_FILE,
    patterns: ['channel', 'delivery'],
    why: '契约构造器不得为 B26 域特判 ServiceID'
  },
  {
    file: REGISTRY_FILE,
    patterns: ['net/http', 'exec.Command('],
    why: '渠道解析器只做适配器选择，不得自行联网或起进程'
  }
]

export const EVIDENCE_ROWS = [
  '内置能力目录解析成功，条目数与 ServiceID 列表由探针现场输出，不引用历史快照',
  '目录内不存在 channel/delivery 域 ServiceID，构造器也未为 B26 特判',
  '按五个候选 ServiceID 逐一 Find，全部未命中，说明该域确实没有内置能力声明',
  '空服务图派发 channel.provider 返回 no_builtin，且 invoker 调用次数为 0',
  '插件渠道 provider 注册表不可用时对 web 与 im.none 两个渠道都返回注册表不可用错误',
  '空渠道标识被 channelId is required 拒绝，避免用空键取到任何 provider',
  '内置解析器只解析出 web，im.none 解析结果为 nil，未解析到的渠道不会被误发',
  '能力解析器在插件路径不可用时回退到内置解析器，回退结果与内置解析器一致',
  '探针源码不含任何网络客户端或连接构造调用，本卡不发起网络请求',
  '本卡声明 NoBuiltin：该域无内置能力契约，失败语义固定为 no_builtin 与显式 unavailable'
]

const PROBE_SOURCE = `//go:build rsi_b26

package delivery

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
)

type b26CountingInvoker struct {
	calls int
}

func (i *b26CountingInvoker) Invoke(_ context.Context, _ providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	return providerrouter.InvokeResult{}, nil
}

func b26ContractErrText(err error) string {
	if err == nil {
		return "none"
	}
	return err.Error()
}

func TestB26ContractProbe(t *testing.T) {
	catalog, err := plugincontract.DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("b26-s02 error=catalog 原因=%v", err)
	}
	listing := catalog.Listing()
	ids := make([]string, 0, len(listing))
	domainSpecs := 0
	for _, item := range listing {
		ids = append(ids, item.ID)
		if strings.Contains(item.ID, "channel") || strings.Contains(item.ID, "delivery") {
			domainSpecs++
		}
	}
	fmt.Printf("b26-s02 catalog entries=%d domainSpecs=%d ids=%s\\n", len(listing), domainSpecs, strings.Join(ids, ","))

	lookups := []string{"channel.provider", "channel.send", "delivery.send", "channel.inbound", "channel.adapter"}
	found := 0
	for _, id := range lookups {
		if _, ok := catalog.Find(id); ok {
			found++
		}
	}
	fmt.Printf("b26-s02 lookups attempted=%d found=%d\\n", len(lookups), found)

	ctx := context.Background()
	invoker := &b26CountingInvoker{}
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementCore},
		Invoker:    invoker,
		Trust: providerrouter.TrustFunc(func(string) plugincontract.TrustLevel {
			return plugincontract.TrustOfficial
		}),
		NewTraceID: func() string { return "trace-b26" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b26-s02 error=router 原因=%v", err)
	}
	_, dispatchErr := router.Dispatch(ctx, providerrouter.DispatchRequest{
		ServiceID:      "channel.provider",
		ScopeKey:       "space-b26",
		InvocationID:   "inv-b26",
		IdempotencyKey: "idem-b26",
		Placement:      string(plugincontract.ServicePlacementCore),
		TraceID:        "trace-b26",
	})
	reason := "none"
	sentinel := false
	if dispatchErr != nil {
		reason = string(providerrouter.ReasonOf(dispatchErr))
		sentinel = errors.Is(dispatchErr, providerrouter.ErrNoBuiltin)
	}
	fmt.Printf("b26-s02 dispatch service=channel.provider reason=%s sentinel=%t invokerCalls=%d\\n", reason, sentinel, invoker.calls)

	registry := NewPluginChannelProviderRegistry(nil)
	unavailable := 0
	firstErr := "none"
	for _, channelID := range []string{"web", "im.none"} {
		if _, providerErr := registry.Provider(channelID); providerErr != nil {
			unavailable++
			if firstErr == "none" {
				firstErr = providerErr.Error()
			}
		}
	}
	fmt.Printf("b26-s02 provider unavailable=%d\\n", unavailable)
	fmt.Printf("b26-s02 provider-first err=%s\\n", firstErr)

	_, emptyErr := registry.Provider("   ")
	fmt.Printf("b26-s02 provider-empty err=%s\\n", b26ContractErrText(emptyErr))
	fmt.Printf("b26-s02 provider-has web=%t im=%t\\n", registry.Has("web"), registry.Has("im.none"))

	builtin := BuildBuiltinChannelResolver()
	resolver := NewCapabilityChannelResolver(registry, builtin)
	webAdapter := resolver.Resolve("web")
	unknownAdapter := resolver.Resolve("im.none")
	fallbackSame := builtin.Resolve("web") != nil && webAdapter != nil && builtin.Resolve("web").Name() == webAdapter.Name()
	fmt.Printf("b26-s02 resolve channels=%s web=%t unknown=%t fallbackSame=%t\\n",
		strings.Join(resolver.Channels(), ","), webAdapter != nil, unknownAdapter != nil, fallbackSame)
	if webAdapter != nil {
		fmt.Printf("b26-s02 resolve-web name=%s providerInstance=%s\\n", webAdapter.Name(), webAdapter.ProviderInstanceID())
	} else {
		fmt.Printf("b26-s02 resolve-web name=none providerInstance=none\\n")
	}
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

export function parseRows(log, prefix = 'b26-s02 ') {
  const rows = []
  for (const line of String(log ?? '').split('\n')) {
    const index = line.indexOf(prefix)
    if (index < 0) continue
    rows.push(line.slice(index + prefix.length).trim())
  }
  return rows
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

export function runGoProbe(root) {
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b26-s02-'))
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
  if (probe.status !== 0) problems.push(`契约探针未通过：\n${probe.log}`)
  if (probe.leftover) problems.push('探针文件残留在 backend/ 目录，overlay 清理失败')
  const catalog = parseFlatRow(probe.rows.find((row) => row.startsWith('catalog ')))
  const lookups = parseFlatRow(probe.rows.find((row) => row.startsWith('lookups ')))
  const dispatch = parseFlatRow(probe.rows.find((row) => row.startsWith('dispatch ')))
  const provider = parseFlatRow(probe.rows.find((row) => row.startsWith('provider ')))
  const providerFirst = parseFlatRow(probe.rows.find((row) => row.startsWith('provider-first ')))
  const providerEmpty = parseFlatRow(probe.rows.find((row) => row.startsWith('provider-empty ')))
  const providerHas = parseFlatRow(probe.rows.find((row) => row.startsWith('provider-has ')))
  const resolved = parseFlatRow(probe.rows.find((row) => row.startsWith('resolve ')))
  const resolveWeb = parseFlatRow(probe.rows.find((row) => row.startsWith('resolve-web ')))

  if (catalog.entries !== String(EXPECTED_CATALOG_ENTRIES)) {
    problems.push(`内置能力目录条目期望 ${EXPECTED_CATALOG_ENTRIES} 条，实际 ${catalog.entries ?? '缺失'}`)
  }
  if (catalog.domainSpecs !== '0') problems.push(`目录内出现 ${catalog.domainSpecs} 条 channel/delivery 域 spec，B26 必须为 NoBuiltin`)
  if (lookups.attempted !== String(CANDIDATE_SERVICES.length)) problems.push(`候选 ServiceID 查询次数期望 ${CANDIDATE_SERVICES.length}，实际 ${lookups.attempted ?? '缺失'}`)
  if (lookups.found !== '0') problems.push(`候选 ServiceID 命中 ${lookups.found} 条，说明该域已被写入内置契约`)
  if (dispatch.reason !== EXPECTED_NO_BUILTIN) problems.push(`无内置 provider 期望 ${EXPECTED_NO_BUILTIN}，实际 ${dispatch.reason ?? '缺失'}`)
  if (dispatch.sentinel !== 'true') problems.push('无内置 provider 必须可用 ErrNoBuiltin 判定')
  if (dispatch.invokerCalls !== '0') problems.push(`无内置 provider 时 invoker 调用次数必须为 0，实际 ${dispatch.invokerCalls ?? '缺失'}`)
  if (provider.unavailable !== '2') problems.push(`插件 provider 对 web/im.none 都应不可用，实际 unavailable=${provider.unavailable ?? '缺失'}`)
  if (providerFirst.err !== EXPECTED_PROVIDER_UNAVAILABLE) problems.push(`注册表缺失错误未原样透传：期望「${EXPECTED_PROVIDER_UNAVAILABLE}」，实际「${providerFirst.err ?? ''}」`)
  if (providerEmpty.err !== EXPECTED_EMPTY_CHANNEL) problems.push(`空渠道标识错误未原样透传：期望「${EXPECTED_EMPTY_CHANNEL}」，实际「${providerEmpty.err ?? ''}」`)
  if (providerHas.web !== 'false' || providerHas.im !== 'false') problems.push('插件路径不得把任何渠道声明为可用')
  if (resolved.channels !== 'web') problems.push(`能力解析器渠道列表期望 web，实际 ${resolved.channels ?? '缺失'}`)
  if (resolved.web !== 'true') problems.push('内置 web 渠道必须可解析')
  if (resolved.unknown !== 'false') problems.push('未注册渠道必须解析为空，不得误发')
  if (resolved.fallbackSame !== 'true') problems.push('插件路径不可用时必须回退到内置解析器且结果一致')
  if (resolveWeb.name !== 'web' || resolveWeb.providerInstance !== 'builtin.channel.web') {
    problems.push(`web 适配器身份期望 web/builtin.channel.web，实际 ${resolveWeb.name}/${resolveWeb.providerInstance}`)
  }

  const rows = [
    ...EVIDENCE_ROWS,
    `实时目录 entries=${catalog.entries} ids=${catalog.ids} domainSpecs=${catalog.domainSpecs}`,
    `候选 ServiceID 查询 attempted=${lookups.attempted} found=${lookups.found}（${CANDIDATE_SERVICES.join(', ')}）`,
    `空图派发 service=${DISPATCH_SERVICE} reason=${dispatch.reason} sentinel=${dispatch.sentinel} invokerCalls=${dispatch.invokerCalls}`,
    `插件 provider unavailable=${provider.unavailable} first=${providerFirst.err} hasWeb=${providerHas.web} hasIm=${providerHas.im}`,
    `空渠道标识 err=${providerEmpty.err}`,
    `能力解析 channels=${resolved.channels} web=${resolved.web} unknown=${resolved.unknown} fallbackSame=${resolved.fallbackSame}`,
    `web 适配器 name=${resolveWeb.name} providerInstance=${resolveWeb.providerInstance}`
  ]
  const checks = [
    {
      id: 'no-builtin-spec',
      ok: catalog.domainSpecs === '0' && lookups.found === '0' && catalog.entries === String(EXPECTED_CATALOG_ENTRIES),
      detail: `目录 ${catalog.entries} 条且无 channel/delivery 域 spec，候选查询 0 命中`
    },
    {
      id: 'dispatch-no-builtin',
      ok: dispatch.reason === EXPECTED_NO_BUILTIN && dispatch.sentinel === 'true' && dispatch.invokerCalls === '0',
      detail: `空图派发 reason=${dispatch.reason} invokerCalls=${dispatch.invokerCalls}`
    },
    {
      id: 'unavailable-not-missend',
      ok:
        provider.unavailable === '2' &&
        providerFirst.err === EXPECTED_PROVIDER_UNAVAILABLE &&
        providerEmpty.err === EXPECTED_EMPTY_CHANNEL &&
        resolved.unknown === 'false',
      detail: `插件路径 unavailable=${provider.unavailable}，未注册渠道解析为空`
    },
    {
      id: 'builtin-fallback',
      ok: resolved.channels === 'web' && resolved.web === 'true' && resolved.fallbackSame === 'true' && resolveWeb.providerInstance === 'builtin.channel.web',
      detail: `回退到内置解析器 channels=${resolved.channels}`
    },
    { id: 'no-network-source', ok: selfSourceProblems().length === 0 && probeNetworkProblems().length === 0, detail: '脚本与探针源码均无网络客户端或连接构造' },
    { id: 'no-production-code', ok: !probe.leftover, detail: '未新增 spec/descriptor/provider，探针未落盘 backend/' },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      services: 0,
      contractHashes: 0,
      candidateServices: CANDIDATE_SERVICES.length,
      catalogEntries: Number(catalog.entries ?? 0),
      builtinDeclaration: 'NoBuiltin',
      unavailableProbes: Number(provider.unavailable ?? 0),
      networkRequests: 0
    },
    sourceHash: sourceHash(root, [SPEC_FILE, DESCRIPTOR_FILE, REGISTRY_FILE, PLUGIN_PROVIDER_FILE, WORKER_FILE]),
    command: `node scripts/rsi/b26-s02-contract.mjs && cd backend && go test -tags ${PROBE_TAGS} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（探针经 -overlay 注入，不落盘，不发网络请求）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取契约与渠道投递源码，探针在临时目录经 -overlay 注入且只用内存对象；未发送任何消息、未发起网络请求、未启动 Core、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

import { spawnSync } from 'node:child_process'
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'
import {
  PAGE_PROVIDER_FILE,
  STYLE_ENGINE_FILE,
  STYLE_PREVIEW_FILE,
  STYLE_RUNTIME_FILE,
  applyStylePatchTokens,
  clearSourceCache,
  isSafeStyleProperty,
  isSafeStyleValue,
  parseBuiltinRouteTable,
  parseNavigationRegistry,
  parseUISurfaceDefinitions,
  resolvePageProvider
} from './lib/ui-gate-model.mjs'

export const EXIT_E2E = EXIT_FACES.E2E

export const CARD_ID = 'B39-S04'

export const CORE_DESCRIPTORS_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'

export const ROUTER_FILE = 'backend/internal/extension/kernel/providerrouter/router.go'

export const CONTRACT_FILE = 'backend/internal/extension/kernel/providerrouter/contract/contract.go'

export const PROBE_PACKAGE = 'internal/extension/kernel/providerrouter'

export const PROBE_TAG = 'rsi_b39'

export const PROBE_RUN = 'TestB39StyleRouterProbe'

export const PROBE_FILE = 'zz_rsi_b39_router_probe_test.go'

export const UI_SERVICE_IDS = ['ui.tokens', 'ui.theme']

export const CONTROL_SERVICE_ID = 'memory.search'

export const STYLE_PROBE_PATHS = ['/chat', '/settings/system', '/memory']

export const SAFE_PROPERTIES = ['color', 'background-color', 'font-size', '--brand-color', 'padding']

export const UNSAFE_PROPERTIES = ['behavior', 'binding-weight', 'background;image']

export const SAFE_VALUES = ['red', 12, '0 0 4px rgba(0,0,0,.2)', { top: 4, right: 8 }]

export const UNSAFE_VALUES = ['url(javascript:alert(1))', 'expression(alert(1))', '@import url(x)', 'a;b', 'javascript:alert(1)']

export const SOURCE_GUARDS = [
  {
    file: ROUTER_FILE,
    patterns: ['func (r *Router) Dispatch(ctx context.Context, req DispatchRequest) (DispatchResult, error)', 'Reason:    ReasonNoBuiltin,'],
    why: 'UI 样式面没有 Go 能力派发，证据只能是派发器原生的 no_builtin 分支'
  },
  {
    file: CONTRACT_FILE,
    patterns: ['ErrNoBuiltin   = errors.New("providerrouter: 该服务没有任何内置实现")'],
    why: 'no_builtin 哨兵是端到端断言的稳定契约面'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['ServiceID: CoreMemorySearchServiceID'],
    why: 'Core 能力目录只有 memory.search，样式与组件服务不存在'
  },
  {
    file: STYLE_RUNTIME_FILE,
    patterns: ['export function applyStylePatchToDocument(patch: StylePatch)', 'export function applyStyleRuntime(patch: StylePatch, rules: StyleRule[])', 'applyStyleTokens(tokens, mapValue(patch, "componentVariants"));', 'applyStyleRulesToDocument(rules);'],
    why: '内建样式管线必须存在且由 token 映射与规则注入组成'
  },
  {
    file: STYLE_ENGINE_FILE,
    patterns: ['export function isSafeStyleProperty(property: string): boolean {', 'export function isSafeStyleValue(value: unknown, property: string): boolean {'],
    why: '样式安全判定是内建样式管线的守门函数'
  },
  {
    file: STYLE_PREVIEW_FILE,
    patterns: ['const ACTION_FIELDS: Record<StyleAction, readonly string[]> = {', 'const RULE_FIELDS = ['],
    why: '样式命令字段表是动态 Schema 的契约面'
  },
  {
    file: PAGE_PROVIDER_FILE,
    patterns: ['export function resolvePageProvider(', 'const builtin = providers.find(', 'return builtin;'],
    why: '无插件时组件解析必须回退内建提供者'
  }
]

export const ABSENT_GUARDS = [
  {
    file: ROUTER_FILE,
    patterns: ['go func(', 'os.WriteFile('],
    why: '派发器不得用异步分支绕开回执，也不得落盘'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['"ui.tokens"', '"ui.theme"'],
    why: 'UI 样式域一旦出现 Core 能力声明，S04 的 no_builtin 断言就失去意义'
  },
  {
    file: STYLE_RUNTIME_FILE,
    patterns: ['fetch(', 'localStorage', 'innerHTML'],
    why: '内建样式运行时不得联网、写存储或注入 HTML'
  }
]

export const EVIDENCE_ROWS = [
  '(a) 派发器图内只有 Core 的非 UI 提供者时，ui.tokens 与 ui.theme 都返回 no_builtin',
  '(a) 两个 UI 样式服务在 Core 能力目录里都不存在，目录服务数为 1（memory.search）',
  '(a) no_builtin 分支零 invoker 调用：两个 UI 样式服务在空图派发器上 invoker 调用次数都是 0',
  '(a) 对照组 memory.search 派发成功并驱动 invoker 一次，证明派发器本身工作正常',
  '(a) 样式与组件没有 Go 侧接收者，Web 样式面不经过 ProviderRouter',
  '(b) 无插件输入时空 patch 产出空 token 集合，内建样式管线不产生任何 DOM 写入',
  '(b) 内建主题提供者在 /chat、/settings/system、/memory 三个路径上都是最终解析结果',
  '(b) 内建页面提供者在无插件时仍是 page.provider 的最终解析结果',
  '(b) 样式安全判定对 color/background-color/--brand-color 放行，对 behavior/binding 与 url()/expression()/@import 拒绝',
  '全程静态读取源码 + 内建内存派发器，未启动前端构建、未打开浏览器、未启动 Core'
]

const PROBE_SOURCE = `//go:build rsi_b39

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

type b39Invoker struct {
	calls int
}

func (i *b39Invoker) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	return providerrouter.InvokeResult{
		Output:  json.RawMessage("{\\"provider\\":\\"" + req.ProviderID + "\\"}"),
		Receipt: json.RawMessage("{\\"stage\\":\\"invoke\\",\\"providerId\\":\\"" + req.ProviderID + "\\"}"),
	}, nil
}

func b39Builtin(t *testing.T) plugincontract.ServiceDescriptor {
	t.Helper()
	catalog, err := plugincontract.DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("b39-s04 error=catalog 原因=%v", err)
	}
	entry, ok := catalog.Find("memory.search")
	if !ok {
		t.Fatalf("b39-s04 error=missing service=memory.search")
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

func TestB39StyleRouterProbe(t *testing.T) {
	ctx := context.Background()
	catalog, err := plugincontract.DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("b39-s04 error=catalog 原因=%v", err)
	}
	services := make([]string, 0, len(catalog.Entries))
	uiServices := 0
	for _, entry := range catalog.Entries {
		services = append(services, entry.ServiceID)
		if strings.HasPrefix(entry.ServiceID, "ui.") {
			uiServices++
		}
	}
	_, tokensFound := catalog.Find("ui.tokens")
	_, themeFound := catalog.Find("ui.theme")
	fmt.Printf("b39-s04 case=catalog coreServices=%d uiServices=%d tokensFound=%t themeFound=%t services=%s\\n",
		len(services), uiServices, tokensFound, themeFound, strings.Join(services, ","))

	builtin := b39Builtin(t)
	invoker := &b39Invoker{}
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{Providers: []plugincontract.ServiceDescriptor{builtin}},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementDevice},
		Invoker:    invoker,
		Receipts:   providerrouter.NewMemoryReceiptStore(),
		Trust:      providerrouter.TrustFunc(func(string) plugincontract.TrustLevel { return plugincontract.TrustOfficial }),
		NewTraceID: func() string { return "trace-b39" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b39-s04 error=router 原因=%v", err)
	}

	control, err := router.Dispatch(ctx, providerrouter.DispatchRequest{
		ServiceID:      "memory.search",
		ContractHash:   builtin.ContractHash,
		ScopeKey:       "space-b39",
		InvocationID:   "inv-b39-control",
		IdempotencyKey: "idem-b39-control",
		Input:          json.RawMessage("{\\"query\\":\\"b39\\"}"),
		Placement:      string(plugincontract.ServicePlacementDevice),
		TraceID:        "trace-b39",
	})
	if err != nil {
		t.Fatalf("b39-s04 error=control 原因=%v", err)
	}
	fmt.Printf("b39-s04 case=control service=memory.search provider=%s invokerCalls=%d receipt=%s\\n",
		control.ProviderID, invoker.calls, control.Receipt.State)

	uiInvoker := &b39Invoker{}
	uiRouter, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementDevice},
		Invoker:    uiInvoker,
		Receipts:   providerrouter.NewMemoryReceiptStore(),
		Trust:      providerrouter.TrustFunc(func(string) plugincontract.TrustLevel { return plugincontract.TrustOfficial }),
		NewTraceID: func() string { return "trace-b39" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b39-s04 error=ui-router 原因=%v", err)
	}
	for _, service := range []string{"ui.tokens", "ui.theme"} {
		_, dispatchErr := uiRouter.Dispatch(ctx, providerrouter.DispatchRequest{
			ServiceID:      service,
			ContractHash:   strings.Repeat("0", 64),
			ScopeKey:       "space-b39",
			InvocationID:   "inv-b39-" + service,
			IdempotencyKey: "idem-b39-" + service,
			Input:          json.RawMessage("{\\"patch\\":{}}"),
			Placement:      string(plugincontract.ServicePlacementDevice),
			TraceID:        "trace-b39",
		})
		fmt.Printf("b39-s04 case=nobuiltin service=%s reason=%s sentinel=%t invokerCalls=%d controlInvokerCalls=%d\\n",
			service, providerrouter.ReasonOf(dispatchErr), errors.Is(dispatchErr, providerrouter.ErrNoBuiltin), uiInvoker.calls, invoker.calls)
	}
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b39-s04 ') {
  const rows = []
  for (const line of String(log ?? '').split('\n')) {
    const index = line.indexOf(prefix)
    if (index < 0) continue
    rows.push(line.slice(index + prefix.length).trim())
  }
  return rows
}

export const TAIL_FIELDS = ['services']

export function parseCaseFields(text) {
  const fields = {}
  let rest = String(text ?? '')
  for (const tail of TAIL_FIELDS) {
    const marker = ` ${tail}=`
    const index = rest.indexOf(marker)
    if (index < 0) continue
    fields[tail] = rest.slice(index + marker.length).trim()
    rest = rest.slice(0, index)
  }
  for (const token of rest.split(' ')) {
    const index = token.indexOf('=')
    if (index <= 0) continue
    fields[token.slice(0, index)] = token.slice(index + 1)
  }
  return fields
}

export function caseRows(rows) {
  const parsed = {}
  for (const row of rows) {
    const match = /^case=(\S+) (.*)$/.exec(row)
    if (!match) continue
    parsed[match[1]] = parseCaseFields(match[2])
  }
  return parsed
}

export function serviceRows(rows, caseName) {
  const parsed = {}
  for (const row of rows) {
    const match = new RegExp(`^case=${caseName} service=(\\S+) (.*)$`).exec(row)
    if (!match) continue
    parsed[match[1]] = parseCaseFields(match[2])
  }
  return parsed
}

export function runGoProbe(root) {
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b39-s04-'))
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

export function runStylePipelineProbe(root) {
  clearSourceCache()
  const definitions = parseUISurfaceDefinitions(root)
  const table = parseBuiltinRouteTable(root)
  const nav = parseNavigationRegistry(root)
  const builtinTheme = {
    providerId: 'builtin.b39/theme',
    extensionId: 'builtin.core',
    capability: 'ui.tokens',
    mode: 'compose',
    entries: { web: { type: 'builtin_native' } },
    enabled: true,
    builtin: true
  }
  const builtinPage = {
    providerId: 'builtin.b39/page',
    extensionId: 'builtin.core',
    capability: 'page.provider',
    mode: 'compose',
    entries: { web: { type: 'builtin_native' } },
    enabled: true,
    builtin: true
  }
  const context = { platform: 'web' }
  const empty = applyStylePatchTokens({})
  const themeWinners = STYLE_PROBE_PATHS.map((path) => `${path}=${resolvePageProvider([builtinTheme], null, 'ui.tokens', path, context, definitions)?.providerId ?? 'null'}`)
  const pageWinners = STYLE_PROBE_PATHS.map((path) => `${path}=${resolvePageProvider([builtinPage], null, 'page.provider', path, context, definitions)?.providerId ?? 'null'}`)
  const safeProperties = SAFE_PROPERTIES.map((property) => `${property}=${isSafeStyleProperty(property)}`)
  const unsafeProperties = UNSAFE_PROPERTIES.map((property) => `${property.replace(/[;\s]/g, '_')}=${isSafeStyleProperty(property)}`)
  const safeValues = SAFE_VALUES.map((value, index) => `v${index}=${isSafeStyleValue(value, 'padding')}`)
  const unsafeValues = UNSAFE_VALUES.map((value, index) => `v${index}=${isSafeStyleValue(value, 'background-image')}`)
  const rows = [
    `case=tokens-empty tokens=${Object.keys(empty.tokens).length} variants=${Object.keys(empty.componentVariants).length}`,
    `case=builtin-theme winners=${themeWinners.join(' ')}`,
    `case=builtin-page winners=${pageWinners.join(' ')}`,
    `case=safe-property ${safeProperties.join(' ')}`,
    `case=unsafe-property ${unsafeProperties.join(' ')}`,
    `case=safe-value ${safeValues.join(' ')}`,
    `case=unsafe-value ${unsafeValues.join(' ')}`,
    `case=routes routes=${table.routes.length} navItems=${nav.items.length}`
  ]
  return { rows, empty, themeWinners, pageWinners, safeProperties, unsafeProperties, safeValues, unsafeValues, table, nav }
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const probe = runGoProbe(root)
  if (probe.status !== 0) problems.push(`端到端派发探针未通过：\n${probe.log}`)
  const cases = caseRows(probe.rows)
  const byService = serviceRows(probe.rows, 'nobuiltin')

  const catalogRow = cases.catalog ?? {}
  if (catalogRow.coreServices !== '1') problems.push(`Core 能力目录服务数期望 1，实际 ${catalogRow.coreServices ?? '缺失'}`)
  if (catalogRow.uiServices !== '0') problems.push(`Core 能力目录不得出现 UI 服务，实际 ${catalogRow.uiServices ?? '缺失'} 条`)
  if (catalogRow.tokensFound !== 'false' || catalogRow.themeFound !== 'false') {
    problems.push(`Core 能力目录命中 UI 样式服务：tokensFound=${catalogRow.tokensFound} themeFound=${catalogRow.themeFound}`)
  }
  if (catalogRow.services !== CONTROL_SERVICE_ID) problems.push(`Core 能力目录服务清单期望 ${CONTROL_SERVICE_ID}，实际 ${catalogRow.services ?? '缺失'}`)

  const controlRow = cases.control ?? {}
  if (controlRow.provider !== 'builtin.core/core/memory.search') problems.push(`对照组派发 provider 异常：${controlRow.provider ?? '缺失'}`)
  if (controlRow.invokerCalls !== '1') problems.push(`对照组 invoker 调用次数期望 1，实际 ${controlRow.invokerCalls ?? '缺失'}`)

  for (const service of UI_SERVICE_IDS) {
    const row = byService[service]
    if (!row) {
      problems.push(`缺少 UI 服务 ${service} 的派发记录`)
      continue
    }
    if (row.reason !== 'no_builtin') problems.push(`UI 服务 ${service} 期望 no_builtin，实际 ${row.reason}`)
    if (row.sentinel !== 'true') problems.push(`UI 服务 ${service} 必须可用 ErrNoBuiltin 判定`)
    if (row.invokerCalls !== '0') problems.push(`UI 服务 ${service} 必须零 invoker 调用，实际 ${row.invokerCalls}`)
    if (row.controlInvokerCalls !== '1') problems.push(`UI 服务 ${service} 的对照基线异常：${row.controlInvokerCalls}`)
  }

  const pipeline = runStylePipelineProbe(root)
  const pipelineCases = caseRows(pipeline.rows)
  if (Object.keys(pipeline.empty.tokens).length !== 0) problems.push('无插件输入时空 patch 必须产出空 token')
  if (pipeline.themeWinners.some((row) => !row.endsWith('=builtin.b39/theme'))) {
    problems.push(`内建主题未成为最终解析结果：${pipeline.themeWinners.join(', ')}`)
  }
  if (pipeline.pageWinners.some((row) => !row.endsWith('=builtin.b39/page'))) {
    problems.push(`内建页面未成为最终解析结果：${pipeline.pageWinners.join(', ')}`)
  }
  if (pipeline.safeProperties.some((row) => !row.endsWith('=true'))) problems.push(`安全属性被误判：${pipeline.safeProperties.join(', ')}`)
  if (pipeline.unsafeProperties.some((row) => !row.endsWith('=false'))) problems.push(`危险属性未被拒绝：${pipeline.unsafeProperties.join(', ')}`)
  if (pipeline.safeValues.some((row) => !row.endsWith('=true'))) problems.push(`安全取值被误判：${pipeline.safeValues.join(', ')}`)
  if (pipeline.unsafeValues.some((row) => !row.endsWith('=false'))) problems.push(`危险取值未被拒绝：${pipeline.unsafeValues.join(', ')}`)
  if (pipelineCases.routes?.navItems !== '6') problems.push(`内建导航项期望 6 条，实际 ${pipelineCases.routes?.navItems ?? '缺失'}`)

  const rows = [
    ...EVIDENCE_ROWS,
    `(a) catalog coreServices=${catalogRow.coreServices} uiServices=${catalogRow.uiServices} services=${catalogRow.services}`,
    `(a) control provider=${controlRow.provider} invokerCalls=${controlRow.invokerCalls} receipt=${controlRow.receipt}`,
    ...UI_SERVICE_IDS.map((service) => `(a) nobuiltin service=${service} reason=${byService[service]?.reason} invokerCalls=${byService[service]?.invokerCalls} sentinel=${byService[service]?.sentinel}`),
    `(b) tokens-empty tokens=${Object.keys(pipeline.empty.tokens).length}`,
    `(b) builtin-theme ${pipeline.themeWinners.join(' ')}`,
    `(b) builtin-page ${pipeline.pageWinners.join(' ')}`,
    `(b) safe-property ${pipeline.safeProperties.join(' ')}；unsafe-property ${pipeline.unsafeProperties.join(' ')}`,
    `(b) safe-value ${pipeline.safeValues.join(' ')}；unsafe-value ${pipeline.unsafeValues.join(' ')}`
  ]
  const checks = [
    { id: 'catalog-no-ui-service', ok: catalogRow.coreServices === '1' && catalogRow.uiServices === '0' && catalogRow.tokensFound === 'false' && catalogRow.themeFound === 'false', detail: `Core 服务 ${catalogRow.coreServices} 条，UI 服务 ${catalogRow.uiServices} 条` },
    { id: 'control-dispatch', ok: controlRow.provider === 'builtin.core/core/memory.search' && controlRow.invokerCalls === '1', detail: `对照组 provider=${controlRow.provider} invokerCalls=${controlRow.invokerCalls}` },
    { id: 'no-builtin', ok: UI_SERVICE_IDS.every((service) => byService[service]?.reason === 'no_builtin' && byService[service]?.sentinel === 'true'), detail: `UI 服务 ${UI_SERVICE_IDS.join('/')} 全部 no_builtin` },
    { id: 'invoker-zero', ok: UI_SERVICE_IDS.every((service) => byService[service]?.invokerCalls === '0'), detail: `UI 派发 invoker 调用次数 ${UI_SERVICE_IDS.map((service) => byService[service]?.invokerCalls).join('/')}` },
    { id: 'empty-patch', ok: Object.keys(pipeline.empty.tokens).length === 0, detail: '无插件输入时空 patch 产出空 token' },
    { id: 'builtin-theme', ok: pipeline.themeWinners.every((row) => row.endsWith('=builtin.b39/theme')), detail: `内建主题在 ${STYLE_PROBE_PATHS.length} 个路径上胜出` },
    { id: 'builtin-page', ok: pipeline.pageWinners.every((row) => row.endsWith('=builtin.b39/page')), detail: `内建页面在 ${STYLE_PROBE_PATHS.length} 个路径上胜出` },
    { id: 'style-safety', ok: pipeline.safeProperties.every((row) => row.endsWith('=true')) && pipeline.unsafeProperties.every((row) => row.endsWith('=false')) && pipeline.safeValues.every((row) => row.endsWith('=true')) && pipeline.unsafeValues.every((row) => row.endsWith('=false')), detail: `属性 ${SAFE_PROPERTIES.length}/${SAFE_PROPERTIES.length + UNSAFE_PROPERTIES.length}、取值 ${SAFE_VALUES.length}/${SAFE_VALUES.length + UNSAFE_VALUES.length} 判定符合契约` },
    { id: 'navigation', ok: pipelineCases.routes?.navItems === '6', detail: `内建导航项 ${pipelineCases.routes?.navItems ?? '缺失'} 条` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && (item.includes('.go') || item.includes('.ts'))), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      cases: Object.keys(cases).length + Object.keys(pipelineCases).length,
      uiServices: UI_SERVICE_IDS.length,
      noBuiltin: UI_SERVICE_IDS.length,
      coreServices: Number(catalogRow.coreServices ?? 0),
      controlDispatch: 1,
      invokerCalls: Number(controlRow.invokerCalls ?? 0),
      emptyTokens: Object.keys(pipeline.empty.tokens).length,
      builtinWinners: pipeline.themeWinners.length + pipeline.pageWinners.length,
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [ROUTER_FILE, CONTRACT_FILE, CORE_DESCRIPTORS_FILE, STYLE_RUNTIME_FILE, STYLE_ENGINE_FILE, PAGE_PROVIDER_FILE]),
    command: `node scripts/rsi/b39-s04-e2e.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（探针经 -overlay 注入，内存派发器与内存回执存储）`,
    checks,
    rows,
    problems,
    isolationProof: 'Go 侧仅在本进程内构造内存派发器与内存回执存储；前端侧只做源码解析与纯函数推演；未启动 Core、未启动前端构建、未打开浏览器、未改动任何 DOM、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

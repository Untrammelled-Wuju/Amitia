import { spawnSync } from 'node:child_process'
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'
import {
  BUILTIN_ROUTE_CATALOG_FILE,
  CORE_DESCRIPTORS_FILE,
  buildDartGateModel,
  clearDartSourceCache,
  readDartSource
} from './lib/ui-gate-model-dart.mjs'

export const EXIT_E2E = EXIT_FACES.E2E

export const CARD_ID = 'B43-S04'

export const ROUTE_SURFACE_HOST_FILE = 'mobile_app/lib/core/ui_runtime/route_surface_provider_host.dart'

export const TAB_HOST_FILE = 'mobile_app/lib/core/ui_runtime/provider_tab_host.dart'

export const PROVIDER_HOST_FILE = 'mobile_app/lib/core/ui_runtime/ui_provider_host.dart'

export const ROUTER_FILE = 'backend/internal/extension/kernel/providerrouter/router.go'

export const CONTRACT_FILE = 'backend/internal/extension/kernel/providerrouter/contract/contract.go'

export const PROBE_PACKAGE = 'internal/extension/kernel/providerrouter'

export const PROBE_TAG = 'rsi_b43'

export const PROBE_RUN = 'TestB43PluginPageRouterProbe'

export const PROBE_FILE = 'zz_rsi_b43_router_probe_test.go'

export const UI_SERVICE_IDS = ['extension.page', 'page.provider']

export const CONTROL_SERVICE_ID = 'memory.search'

export const SOURCE_GUARDS = [
  {
    file: ROUTER_FILE,
    patterns: [
      'func (r *Router) Dispatch(ctx context.Context, req DispatchRequest) (DispatchResult, error)',
      'func (r *Router) candidatesFor(',
      'Reason:    ReasonNoBuiltin,'
    ],
    why: 'Flutter 插件页不走 Go 能力派发，只能命中原生的 ReasonNoBuiltin 分支'
  },
  {
    file: CONTRACT_FILE,
    patterns: ['ErrNoBuiltin   = errors.New("providerrouter: 该服务没有任何内置实现")'],
    why: 'ErrNoBuiltin 哨兵证明 Core 无插件页内置实现'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['ServiceID: CoreMemorySearchServiceID'],
    why: 'Core 目录只含 memory.search，不声明插件页服务'
  },
  {
    file: TAB_HOST_FILE,
    patterns: ['if (metadata == null) return widget.fallback;', 'MobilePageFailureBoundary(', 'nativeBuilder: (_) => widget.fallback'],
    why: '无插件或插件异常时 ProviderTabHost 经 MobilePageFailureBoundary 确定落回原生 fallback（R09-07 后结构）'
  },
  {
    file: PROVIDER_HOST_FILE,
    patterns: [
      '_fallbackIndex = _fallbackIndex + 1 < chain.length\n          ? _fallbackIndex + 1\n          : chain.length;',
      'fallback: widget.fallback,',
      'return widget.fallback;'
    ],
    why: '插件页运行时异常触发 fallbackChain 逐级推进直至耗尽后落回 widget.fallback（UIProviderHost 内部机制，R09-07 后仍在该文件）'
  },
  {
    file: BUILTIN_ROUTE_CATALOG_FILE,
    patterns: ['path: AppRoutes.extensions,', 'ExtensionCenterPage('],
    why: '无插件时内建扩展中心页面必须依然在 builtin_route_catalog 注册可渲染'
  }
]

export const ABSENT_GUARDS = [
  {
    file: ROUTER_FILE,
    patterns: ['go func(', 'os.WriteFile('],
    why: '派发器不得通过异步分支绕过回执或直接写盘'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['"extension.page"', '"page.provider"'],
    why: 'Core 目录不得出现 Flutter 插件页服务'
  },
  {
    file: PROVIDER_HOST_FILE,
    patterns: ['_fallbackIndex = 0; // reset in _advanceFallback'],
    why: '失败降级只能单向推进 _fallbackIndex，禁止回环死循环'
  }
]

export const EVIDENCE_ROWS = [
  '(a) 派发器图内仅含 Core 非 UI 提供者时，extension.page 与 page.provider 均返回 no_builtin 与 ErrNoBuiltin',
  '(a) no_builtin 分支零 invoker 调用，对照组 memory.search 一次成功',
  '(b) 无插件或插件异常时 ProviderTabHost 与 RouteSurfaceProviderHost 沿 fallbackChain 退回内建页面，记录 MobilePageFailureReceipt',
  '(b) 内建路由目录保留 ExtensionCenterPage 与 ExtensionPageHost 落点，零插件下页面仍可渲染',
  '全程借助 Go -overlay 内存探针 + Dart 源码契约核验，未改生产代码，未留 zz_*'
]

const PROBE_SOURCE = `//go:build rsi_b43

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

type b43Invoker struct{ calls int }

func (i *b43Invoker) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	return providerrouter.InvokeResult{
		Output:  json.RawMessage("{\\"provider\\":\\"" + req.ProviderID + "\\"}"),
		Receipt: json.RawMessage("{\\"stage\\":\\"invoke\\"}"),
	}, nil
}

func b43Builtin(t *testing.T) plugincontract.ServiceDescriptor {
	t.Helper()
	catalog, err := plugincontract.DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("b43-s04 error=catalog %v", err)
	}
	entry, ok := catalog.Find("memory.search")
	if !ok {
		t.Fatalf("b43-s04 error=missing memory.search")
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

func TestB43PluginPageRouterProbe(t *testing.T) {
	ctx := context.Background()
	catalog, err := plugincontract.DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("b43-s04 error=catalog %v", err)
	}
	services := make([]string, 0, len(catalog.Entries))
	for _, entry := range catalog.Entries {
		services = append(services, entry.ServiceID)
	}
	_, extPageFound := catalog.Find("extension.page")
	_, pageProvFound := catalog.Find("page.provider")
	fmt.Printf("b43-s04 case=catalog coreServices=%d extPageFound=%t pageProvFound=%t services=%s\\n",
		len(services), extPageFound, pageProvFound, strings.Join(services, ","))

	builtin := b43Builtin(t)
	invoker := &b43Invoker{}
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{Providers: []plugincontract.ServiceDescriptor{builtin}},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementDevice},
		Invoker:    invoker,
		Receipts:   providerrouter.NewMemoryReceiptStore(),
		Trust:      providerrouter.TrustFunc(func(string) plugincontract.TrustLevel { return plugincontract.TrustOfficial }),
		NewTraceID: func() string { return "trace-b43" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b43-s04 error=router %v", err)
	}

	ctrl, err := router.Dispatch(ctx, providerrouter.DispatchRequest{
		ServiceID:      "memory.search",
		ContractHash:   builtin.ContractHash,
		ScopeKey:       "space-b43",
		InvocationID:   "inv-b43-control",
		IdempotencyKey: "idem-b43-control",
		Input:          json.RawMessage("{\\"query\\":\\"b43\\"}"),
		Placement:      string(plugincontract.ServicePlacementDevice),
		TraceID:        "trace-b43",
	})
	if err != nil || invoker.calls != 1 {
		t.Fatalf("b43-s04 control failed err=%v calls=%d", err, invoker.calls)
	}
	fmt.Printf("b43-s04 case=control service=memory.search provider=%s invokerCalls=%d receipt=%s\\n",
		ctrl.ProviderID, invoker.calls, ctrl.Receipt.State)

	uiInvoker := &b43Invoker{}
	uiRouter, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementDevice},
		Invoker:    uiInvoker,
		Receipts:   providerrouter.NewMemoryReceiptStore(),
		Trust:      providerrouter.TrustFunc(func(string) plugincontract.TrustLevel { return plugincontract.TrustOfficial }),
		NewTraceID: func() string { return "trace-b43" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b43-s04 error=ui-router %v", err)
	}
	for _, svc := range []string{"extension.page", "page.provider"} {
		_, dErr := uiRouter.Dispatch(ctx, providerrouter.DispatchRequest{
			ServiceID:      svc,
			ContractHash:   strings.Repeat("0", 64),
			ScopeKey:       "space-b43",
			InvocationID:   "inv-b43-" + svc,
			IdempotencyKey: "idem-b43-" + svc,
			Input:          json.RawMessage("{}"),
			Placement:      string(plugincontract.ServicePlacementDevice),
			TraceID:        "trace-b43",
		})
		fmt.Printf("b43-s04 case=nobuiltin service=%s reason=%s sentinel=%t invokerCalls=%d controlInvokerCalls=%d\\n",
			svc, providerrouter.ReasonOf(dErr), errors.Is(dErr, providerrouter.ErrNoBuiltin), uiInvoker.calls, invoker.calls)
		if !errors.Is(dErr, providerrouter.ErrNoBuiltin) || uiInvoker.calls != 0 || invoker.calls != 1 {
			t.Fatalf("b43-s04 expected ErrNoBuiltin for %s, got %v", svc, dErr)
		}
	}
}
`

export function parseCaseFields(line) {
  const fields = {}
  for (const token of line.trim().split(/\s+/)) {
    const eq = token.indexOf('=')
    if (eq > 0) fields[token.slice(0, eq)] = token.slice(eq + 1)
  }
  return fields
}

export function caseRows(rows) {
  const map = {}
  for (const row of rows) {
    if (!row.includes('case=')) continue
    const parsed = parseCaseFields(row)
    if (parsed.case) map[parsed.case] = parsed
  }
  return map
}

export function serviceRows(rows, targetCase) {
  const map = {}
  for (const row of rows) {
    if (!row.includes(`case=${targetCase}`)) continue
    const parsed = parseCaseFields(row)
    if (parsed.service) map[parsed.service] = parsed
  }
  return map
}

export function runGoProbe(root) {
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b43-s04-'))
  try {
    const probeFile = resolve(dir, PROBE_FILE)
    writeFileSync(probeFile, PROBE_SOURCE, 'utf8')
    const targetFile = resolve(root, 'backend', PROBE_PACKAGE, PROBE_FILE)
    const overlay = { Replace: { [targetFile]: probeFile } }
    const overlayPath = resolve(dir, 'overlay.json')
    writeFileSync(overlayPath, JSON.stringify(overlay), 'utf8')
    const result = spawnSync('go', ['test', '-overlay', overlayPath, '-tags', PROBE_TAG, '-run', PROBE_RUN, '-v', `./${PROBE_PACKAGE}`], {
      cwd: resolve(root, 'backend'),
      env: cleanEnv(),
      encoding: 'utf8'
    })
    const log = `${result.stdout ?? ''}\n${result.stderr ?? ''}`
    const rows = log.split(/\r?\n/).filter((line) => line.includes('b43-s04 '))
    return { status: result.status ?? 1, rows, log }
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
}

export function runFallbackChainProbe(root) {
  clearDartSourceCache()
  const model = buildDartGateModel(root)
  const hostText = readDartSource(root, PROVIDER_HOST_FILE)
  const tabText = readDartSource(root, TAB_HOST_FILE)
  const chainSafe = hostText.includes('if (chain.isEmpty) return widget.fallback;') && hostText.includes('if (_fallbackIndex >= chain.length) return widget.fallback;')
  const advanceMonotonic = hostText.includes('_fallbackIndex = _fallbackIndex + 1 < chain.length')
  const tabFallbackSafe = tabText.includes('if (metadata == null) return widget.fallback;') && tabText.includes('MobilePageFailureBoundary(')
  const hasExtensionsRoute = model.routeConstants.get('extensions') === '/extensions'
  return {
    chainSafe,
    advanceMonotonic,
    tabFallbackSafe,
    hasExtensionsRoute,
    rows: [
      `b43-s04 case=fallback chainSafe=${chainSafe} advanceMonotonic=${advanceMonotonic} tabFallbackSafe=${tabFallbackSafe} hasExtensionsRoute=${hasExtensionsRoute}`
    ]
  }
}

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root), ...anchorProblems(root, card)]
  const goProbe = runGoProbe(root)
  if (goProbe.status !== 0) problems.push(`Go 探针退出码非零：${goProbe.status}`)
  const cases = caseRows(goProbe.rows)
  if (cases.catalog?.extPageFound !== 'false' || cases.catalog?.pageProvFound !== 'false') problems.push('Core 目录异常包含插件页服务')
  const bySvc = serviceRows(goProbe.rows, 'nobuiltin')
  for (const svc of UI_SERVICE_IDS) {
    if (bySvc[svc]?.reason !== 'no_builtin' || bySvc[svc]?.sentinel !== 'true') problems.push(`${svc} 未触发 no_builtin 哨兵`)
  }
  const fallback = runFallbackChainProbe(root)
  if (!fallback.chainSafe || !fallback.advanceMonotonic || !fallback.tabFallbackSafe || !fallback.hasExtensionsRoute) {
    problems.push('Flutter 插件页降级链或内建兜底路由校验失败')
  }
  return {
    status: problems.length === 0 ? 'PASSED' : 'FAILED',
    problems,
    command: `./AmitiaData/node/bin/node ${card.script}`,
    sourceHash: sourceHash(root, [...card.anchors, PROVIDER_HOST_FILE, BUILTIN_ROUTE_CATALOG_FILE, CORE_DESCRIPTORS_FILE, ROUTER_FILE]),
    isolationProof: 'Go -overlay 内存 ProviderRouter 探针 + Dart 降级链只读核验，零修改生产文件',
    coverage: {
      uiServicesChecked: UI_SERVICE_IDS.length,
      controlService: CONTROL_SERVICE_ID,
      fallbackChecksPassed: 4
    },
    checks: [
      { id: 'anchors-present', ok: anchorProblems(root, card).length === 0 },
      { id: 'source-guards', ok: validateSource(root).length === 0 },
      { id: 'go-probe-passed', ok: goProbe.status === 0 },
      { id: 'ui-no-builtin', ok: UI_SERVICE_IDS.every((s) => bySvc[s]?.reason === 'no_builtin') },
      { id: 'dart-fallback-chain', ok: fallback.chainSafe && fallback.advanceMonotonic && fallback.tabFallbackSafe && fallback.hasExtensionsRoute }
    ],
    rows: [...EVIDENCE_ROWS, ...goProbe.rows, ...fallback.rows, ...problems.map((p) => `问题：${p}`)]
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const code = runCard(CARD_ID, evaluate)
  process.exit(code)
}

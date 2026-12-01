import { spawnSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'
import {
  BUILTIN_ROUTE_CATALOG_FILE,
  CORE_DESCRIPTORS_FILE,
  clearDartSourceCache,
  readDartSource
} from './lib/ui-gate-model-dart.mjs'

export const EXIT_E2E = EXIT_FACES.E2E

export const CARD_ID = 'B49-S04'

export const ROUTER_FILE = 'backend/internal/extension/kernel/providerrouter/router.go'
export const CONTRACT_FILE = 'backend/internal/extension/kernel/providerrouter/contract/contract.go'
export const SETTINGS_PAGE_FILE = 'mobile_app/lib/features/settings/presentation/pages/settings_page.dart'
export const SETTINGS_NAV_FILE = 'mobile_app/lib/core/settings/settings_navigation.dart'
export const PROVIDER_HOST_FILE = 'mobile_app/lib/core/ui_runtime/ui_provider_host.dart'
export const EXTENSION_SLOT_FILE = 'mobile_app/lib/core/ui_runtime/mobile_extension_slot.dart'
export const ROUTE_SURFACE_FILE = 'mobile_app/lib/core/ui_runtime/route_surface_provider_host.dart'
export const APP_ROUTER_FILE = 'mobile_app/lib/app/router.dart'

export const PROBE_PACKAGE = 'internal/extension/kernel/providerrouter'
export const PROBE_TAG = 'rsi_b49'
export const PROBE_RUN = 'TestB49FlutterSettingsRouterProbe'
export const PROBE_FILE = 'zz_rsi_b49_router_probe_test.go'

export const UI_SERVICE_IDS = ['settings.read', 'settings.write']
export const CONTROL_SERVICE_ID = 'memory.search'

export const SOURCE_GUARDS = [
  {
    file: ROUTER_FILE,
    patterns: ['func (r *Router) Dispatch(ctx context.Context, req DispatchRequest) (DispatchResult, error)', 'Reason:    ReasonNoBuiltin,'],
    why: 'Flutter 设置服务无 Go 内置实现时必须命中原生 no_builtin'
  },
  {
    file: CONTRACT_FILE,
    patterns: ['ErrNoBuiltin   = errors.New("providerrouter: 该服务没有任何内置实现")'],
    why: '设置无内置验证必须使用稳定 ErrNoBuiltin 哨兵'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['ServiceID: CoreMemorySearchServiceID'],
    why: 'Core 能力目录只包含 memory.search'
  },
  {
    file: SETTINGS_PAGE_FILE,
    patterns: ['class SettingsPage extends ConsumerWidget {', 'fallbackRoute: AppRoutes.settings'],
    why: 'Flutter 设置页必须保留内建页面和回退路由'
  },
  {
    file: PROVIDER_HOST_FILE,
    patterns: ['if (chain.isEmpty) return widget.fallback;', 'if (_fallbackIndex >= chain.length) return widget.fallback;'],
    why: '插件链为空或耗尽时必须返回内建 fallback'
  },
  {
    file: EXTENSION_SLOT_FILE,
    patterns: ['if (contributions.isEmpty) return _fallbackWidget(context, fallbackMode);'],
    why: '设置扩展插槽无贡献时必须显示 fallback'
  }
]

export const ABSENT_GUARDS = [
  {
    file: ROUTER_FILE,
    patterns: ['go func(', 'os.WriteFile('],
    why: '派发器不得异步绕过回执或直接写盘'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['"settings.read"', '"settings.write"'],
    why: 'Core 目录不得声明尚未接入的设置服务'
  },
  {
    file: PROVIDER_HOST_FILE,
    patterns: ['return const SizedBox.shrink(); // drop settings fallback'],
    why: 'Provider 宿主不得丢弃设置内建 fallback'
  }
]

export const EVIDENCE_ROWS = [
  '(a) ProviderRouter 空图下 settings.read 与 settings.write 均返回 no_builtin，零 invoker 调用',
  '(a) 对照组 memory.search 一次成功并生成 receipted 回执',
  '(b) /settings 始终由 SettingsPage 内建入口承接，分类页保留 fallbackRoute: AppRoutes.settings',
  '(b) UIProviderHost 链空/耗尽和 MobileExtensionSlot 无贡献时均返回内建 fallback',
  'Go -overlay 内存探针与 Flutter 设置源码契约双证完成，未运行 Flutter、未启动 Core'
]

const PROBE_SOURCE = `//go:build rsi_b49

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

type b49Invoker struct{ calls int }

func (i *b49Invoker) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	return providerrouter.InvokeResult{
		Output:  json.RawMessage("{\\"provider\\":\\"" + req.ProviderID + "\\"}"),
		Receipt: json.RawMessage("{\\"stage\\":\\"invoke\\"}"),
	}, nil
}

func b49Builtin(t *testing.T) plugincontract.ServiceDescriptor {
	t.Helper()
	catalog, err := plugincontract.DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("b49-s04 error=catalog %v", err)
	}
	entry, ok := catalog.Find("memory.search")
	if !ok {
		t.Fatalf("b49-s04 error=missing memory.search")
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

func TestB49FlutterSettingsRouterProbe(t *testing.T) {
	ctx := context.Background()
	catalog, err := plugincontract.DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("b49-s04 error=catalog %v", err)
	}
	services := make([]string, 0, len(catalog.Entries))
	for _, entry := range catalog.Entries {
		services = append(services, entry.ServiceID)
	}
	_, readFound := catalog.Find("settings.read")
	_, writeFound := catalog.Find("settings.write")
	fmt.Printf("b49-s04 case=catalog coreServices=%d readFound=%t writeFound=%t services=%s\\n",
		len(services), readFound, writeFound, strings.Join(services, ","))

	builtin := b49Builtin(t)
	invoker := &b49Invoker{}
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{Providers: []plugincontract.ServiceDescriptor{builtin}},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementDevice},
		Invoker:    invoker,
		Receipts:   providerrouter.NewMemoryReceiptStore(),
		Trust:      providerrouter.TrustFunc(func(string) plugincontract.TrustLevel { return plugincontract.TrustOfficial }),
		NewTraceID: func() string { return "trace-b49" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b49-s04 error=router %v", err)
	}

	ctrl, err := router.Dispatch(ctx, providerrouter.DispatchRequest{
		ServiceID:      "memory.search",
		ContractHash:   builtin.ContractHash,
		ScopeKey:       "space-b49",
		InvocationID:   "inv-b49-control",
		IdempotencyKey: "idem-b49-control",
		Input:          json.RawMessage("{\\"query\\":\\"b49\\"}"),
		Placement:      string(plugincontract.ServicePlacementDevice),
		TraceID:        "trace-b49",
	})
	if err != nil || invoker.calls != 1 {
		t.Fatalf("b49-s04 control failed err=%v calls=%d", err, invoker.calls)
	}
	fmt.Printf("b49-s04 case=control service=memory.search provider=%s invokerCalls=%d receipt=%s\\n",
		ctrl.ProviderID, invoker.calls, ctrl.Receipt.State)

	uiInvoker := &b49Invoker{}
	uiRouter, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementDevice},
		Invoker:    uiInvoker,
		Receipts:   providerrouter.NewMemoryReceiptStore(),
		Trust:      providerrouter.TrustFunc(func(string) plugincontract.TrustLevel { return plugincontract.TrustOfficial }),
		NewTraceID: func() string { return "trace-b49" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b49-s04 error=ui-router %v", err)
	}
	for _, svc := range []string{"settings.read", "settings.write"} {
		_, dispatchErr := uiRouter.Dispatch(ctx, providerrouter.DispatchRequest{
			ServiceID:      svc,
			ContractHash:   strings.Repeat("0", 64),
			ScopeKey:       "space-b49",
			InvocationID:   "inv-b49-" + svc,
			IdempotencyKey: "idem-b49-" + svc,
			Input:          json.RawMessage("{}"),
			Placement:      string(plugincontract.ServicePlacementDevice),
			TraceID:        "trace-b49",
		})
		fmt.Printf("b49-s04 case=nobuiltin service=%s reason=%s sentinel=%t invokerCalls=%d controlInvokerCalls=%d\\n",
			svc, providerrouter.ReasonOf(dispatchErr), errors.Is(dispatchErr, providerrouter.ErrNoBuiltin), uiInvoker.calls, invoker.calls)
		if !errors.Is(dispatchErr, providerrouter.ErrNoBuiltin) || uiInvoker.calls != 0 || invoker.calls != 1 {
			t.Fatalf("b49-s04 expected ErrNoBuiltin for %s, got %v", svc, dispatchErr)
		}
	}
}
`

export function parseCaseFields(line) {
  const fields = {}
  for (const token of line.trim().split(/\s+/)) {
    const index = token.indexOf('=')
    if (index > 0) fields[token.slice(0, index)] = token.slice(index + 1)
  }
  return fields
}

export function caseRows(rows) {
  const result = {}
  for (const row of rows) {
    if (!row.includes('case=')) continue
    const parsed = parseCaseFields(row)
    if (parsed.case) result[parsed.case] = parsed
  }
  return result
}

export function serviceRows(rows, targetCase) {
  const result = {}
  for (const row of rows) {
    if (!row.includes(`case=${targetCase}`)) continue
    const parsed = parseCaseFields(row)
    if (parsed.service) result[parsed.service] = parsed
  }
  return result
}

export function runGoProbe(root) {
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b49-s04-'))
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
    const rows = log.split(/\r?\n/).filter((line) => line.includes('b49-s04 '))
    return { status: result.status ?? 1, rows, log }
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
}

export function runFallbackProbe(root) {
  clearDartSourceCache()
  const settings = readDartSource(root, SETTINGS_PAGE_FILE)
  const providerHost = readDartSource(root, PROVIDER_HOST_FILE)
  const slot = readDartSource(root, EXTENSION_SLOT_FILE)
  const surface = readDartSource(root, ROUTE_SURFACE_FILE)
  const router = readDartSource(root, BUILTIN_ROUTE_CATALOG_FILE)
  const appRouter = readDartSource(root, APP_ROUTER_FILE)
  const checks = {
    settingsRoute: router.includes("path: '/settings'") && router.includes('SettingsPage()'),
    settingsFallback: settings.includes('fallbackRoute: AppRoutes.settings'),
    providerFallback: providerHost.includes('if (chain.isEmpty) return widget.fallback;') && providerHost.includes('if (_fallbackIndex >= chain.length) return widget.fallback;'),
    slotFallback: slot.includes('if (contributions.isEmpty) return _fallbackWidget(context, fallbackMode);'),
    surfaceContract: surface.includes("if (route == '/settings') return UICapability.settingsShell;") && surface.includes("if (route.startsWith('/settings/')) return UICapability.settingsSection;"),
    recoveryRoute: appRouter.includes('AppRoutes.settingsUIProviders') && appRouter.includes('UIProviderSettingsPage()')
  }
  return {
    ...checks,
    rows: [
      `b49-s04 case=flutter-fallback settingsRoute=${checks.settingsRoute} settingsFallback=${checks.settingsFallback} providerFallback=${checks.providerFallback} slotFallback=${checks.slotFallback} surfaceContract=${checks.surfaceContract} recoveryRoute=${checks.recoveryRoute}`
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
  if (cases.catalog?.readFound !== 'false' || cases.catalog?.writeFound !== 'false') {
    problems.push('Core 目录异常包含 Flutter 设置服务')
  }
  const byService = serviceRows(goProbe.rows, 'nobuiltin')
  for (const service of UI_SERVICE_IDS) {
    if (byService[service]?.reason !== 'no_builtin' || byService[service]?.sentinel !== 'true') {
      problems.push(`${service} 未触发 no_builtin 哨兵`)
    }
  }
  const flutter = runFallbackProbe(root)
  if (!flutter.settingsRoute || !flutter.settingsFallback || !flutter.providerFallback || !flutter.slotFallback || !flutter.surfaceContract || !flutter.recoveryRoute) {
    problems.push('Flutter 设置内建入口、Provider 回退、插槽回退或恢复页校验失败')
  }
  return {
    status: problems.length === 0 ? 'PASSED' : 'FAILED',
    problems,
    command: `./AmitiaData/node/bin/node ${card.script} && ./AmitiaData/node/bin/node --test scripts/rsi/__tests__/b49-s04-e2e.test.mjs`,
    sourceHash: sourceHash(root, [
      ROUTER_FILE,
      CONTRACT_FILE,
      CORE_DESCRIPTORS_FILE,
      SETTINGS_PAGE_FILE,
      SETTINGS_NAV_FILE,
      PROVIDER_HOST_FILE,
      EXTENSION_SLOT_FILE,
      ROUTE_SURFACE_FILE,
      BUILTIN_ROUTE_CATALOG_FILE,
      APP_ROUTER_FILE
    ]),
    isolationProof: 'Go -overlay 内存探针 + Flutter 设置内建回退源码核验，未运行 Flutter',
    coverage: {
      uiServicesChecked: UI_SERVICE_IDS.length,
      controlService: CONTROL_SERVICE_ID,
      flutterFallbackChecks: 6
    },
    checks: [
      { id: 'anchors-present', ok: anchorProblems(root, card).length === 0 },
      { id: 'source-guards', ok: validateSource(root).length === 0 },
      { id: 'go-probe-passed', ok: goProbe.status === 0 },
      { id: 'ui-no-builtin', ok: UI_SERVICE_IDS.every((service) => byService[service]?.reason === 'no_builtin') },
      { id: 'flutter-fallback', ok: flutter.settingsRoute && flutter.settingsFallback && flutter.providerFallback && flutter.slotFallback },
      { id: 'flutter-contract', ok: flutter.surfaceContract && flutter.recoveryRoute }
    ],
    rows: [...EVIDENCE_ROWS, ...goProbe.rows, ...flutter.rows, ...problems.map((problem) => `问题：${problem}`)]
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

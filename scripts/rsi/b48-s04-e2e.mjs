import { spawnSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'
import {
  BUILTIN_ROUTES_FILE,
  clearSourceCache,
  parseBuiltinRouteTable,
  shadowsProtectedRoute,
  parseCoreRoutePaths
} from './lib/ui-gate-model.mjs'

export const EXIT_E2E = EXIT_FACES.E2E

export const CARD_ID = 'B48-S04'

export const ROUTER_FILE = 'backend/internal/extension/kernel/providerrouter/router.go'
export const CONTRACT_FILE = 'backend/internal/extension/kernel/providerrouter/contract/contract.go'
export const CORE_DESCRIPTORS_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const SETTINGS_VIEW_FILE = 'front/src/views/settings/SettingsView.vue'
export const SETTINGS_NAV_FILE = 'front/src/navigation/settings-navigation.ts'
export const SETTINGS_ROUTER_FILE = 'backend/internal/system/router.go'

export const PROBE_PACKAGE = 'internal/extension/kernel/providerrouter'
export const PROBE_TAG = 'rsi_b48'
export const PROBE_RUN = 'TestB48WebSettingsRouterProbe'
export const PROBE_FILE = 'zz_rsi_b48_router_probe_test.go'

export const UI_SERVICE_IDS = ['settings.read', 'settings.write']
export const CONTROL_SERVICE_ID = 'memory.search'

export const SOURCE_GUARDS = [
  {
    file: ROUTER_FILE,
    patterns: [
      'func (r *Router) Dispatch(ctx context.Context, req DispatchRequest) (DispatchResult, error)',
      'func (r *Router) candidatesFor(',
      'Reason:    ReasonNoBuiltin,'
    ],
    why: 'Web 设置域没有 Go 内置能力时，派发器必须命中原生 no_builtin 分支'
  },
  {
    file: CONTRACT_FILE,
    patterns: ['ErrNoBuiltin   = errors.New("providerrouter: 该服务没有任何内置实现")'],
    why: 'ErrNoBuiltin 哨兵为设置服务端到端无内置验证契约'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['ServiceID: CoreMemorySearchServiceID'],
    why: 'Core 能力目录只有 memory.search，不包含 Web 设置服务'
  },
  {
    file: SETTINGS_VIEW_FILE,
    patterns: ['slot-id="settings.shell"', 'fallback="default"', 'v-for="slotId in settingsSlots"'],
    why: '无插件或插件失败时设置页必须继续渲染内建设置壳'
  },
  {
    file: BUILTIN_ROUTES_FILE,
    patterns: ['path: "/settings"', 'component: () => import("@/views/settings/SettingsView.vue")'],
    why: '设置内建路由和组件是端到端兜底入口'
  }
]

export const ABSENT_GUARDS = [
  {
    file: ROUTER_FILE,
    patterns: ['go func(', 'os.WriteFile('],
    why: '派发器不得通过异步分支绕过同步回执或直接写盘'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['"settings.read"', '"settings.write"', '"settings.shell"', '"settings.section"'],
    why: 'Core 目录不得声明尚未原子接入的 Web 设置能力'
  },
  {
    file: SETTINGS_VIEW_FILE,
    patterns: ['return <div />; // hide builtin settings', 'fallback="none" layout="panel"'],
    why: '设置壳不得在插件不可用时丢弃内建兜底'
  }
]

export const EVIDENCE_ROWS = [
  '(a) 派发器空图下 settings.read 与 settings.write 均返回 no_builtin 与 ErrNoBuiltin，invokerCalls 保持不变',
  '(a) 对照组 memory.search 在同一派发器实例中一次派发成功并生成 receipted 回执',
  '(b) /settings 始终登记内建设置组件并受内建命名空间保护',
  '(b) SettingsView 外层 settings.shell 使用 fallback=default，插件未启用或异常时内建设置页仍可渲染',
  '全程借助 Go -overlay 内存探针与 Web 设置源码契约核验，未启动前端、未打开浏览器、未读写 AmitiaData'
]

const PROBE_SOURCE = `//go:build rsi_b48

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

type b48Invoker struct{ calls int }

func (i *b48Invoker) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	return providerrouter.InvokeResult{
		Output:  json.RawMessage("{\\"provider\\":\\"" + req.ProviderID + "\\"}"),
		Receipt: json.RawMessage("{\\"stage\\":\\"invoke\\"}"),
	}, nil
}

func b48Builtin(t *testing.T) plugincontract.ServiceDescriptor {
	t.Helper()
	catalog, err := plugincontract.DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("b48-s04 error=catalog %v", err)
	}
	entry, ok := catalog.Find("memory.search")
	if !ok {
		t.Fatalf("b48-s04 error=missing memory.search")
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

func TestB48WebSettingsRouterProbe(t *testing.T) {
	ctx := context.Background()
	catalog, err := plugincontract.DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("b48-s04 error=catalog %v", err)
	}
	services := make([]string, 0, len(catalog.Entries))
	for _, entry := range catalog.Entries {
		services = append(services, entry.ServiceID)
	}
	_, readFound := catalog.Find("settings.read")
	_, writeFound := catalog.Find("settings.write")
	fmt.Printf("b48-s04 case=catalog coreServices=%d readFound=%t writeFound=%t services=%s\\n",
		len(services), readFound, writeFound, strings.Join(services, ","))

	builtin := b48Builtin(t)
	invoker := &b48Invoker{}
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{Providers: []plugincontract.ServiceDescriptor{builtin}},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementDevice},
		Invoker:    invoker,
		Receipts:   providerrouter.NewMemoryReceiptStore(),
		Trust:      providerrouter.TrustFunc(func(string) plugincontract.TrustLevel { return plugincontract.TrustOfficial }),
		NewTraceID: func() string { return "trace-b48" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b48-s04 error=router %v", err)
	}

	ctrl, err := router.Dispatch(ctx, providerrouter.DispatchRequest{
		ServiceID:      "memory.search",
		ContractHash:   builtin.ContractHash,
		ScopeKey:       "space-b48",
		InvocationID:   "inv-b48-control",
		IdempotencyKey: "idem-b48-control",
		Input:          json.RawMessage("{\\"query\\":\\"b48\\"}"),
		Placement:      string(plugincontract.ServicePlacementDevice),
		TraceID:        "trace-b48",
	})
	if err != nil || invoker.calls != 1 {
		t.Fatalf("b48-s04 control failed err=%v calls=%d", err, invoker.calls)
	}
	fmt.Printf("b48-s04 case=control service=memory.search provider=%s invokerCalls=%d receipt=%s\\n",
		ctrl.ProviderID, invoker.calls, ctrl.Receipt.State)

	uiInvoker := &b48Invoker{}
	uiRouter, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementDevice},
		Invoker:    uiInvoker,
		Receipts:   providerrouter.NewMemoryReceiptStore(),
		Trust:      providerrouter.TrustFunc(func(string) plugincontract.TrustLevel { return plugincontract.TrustOfficial }),
		NewTraceID: func() string { return "trace-b48" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b48-s04 error=ui-router %v", err)
	}
	for _, svc := range []string{"settings.read", "settings.write"} {
		_, dispatchErr := uiRouter.Dispatch(ctx, providerrouter.DispatchRequest{
			ServiceID:      svc,
			ContractHash:   strings.Repeat("0", 64),
			ScopeKey:       "space-b48",
			InvocationID:   "inv-b48-" + svc,
			IdempotencyKey: "idem-b48-" + svc,
			Input:          json.RawMessage("{}"),
			Placement:      string(plugincontract.ServicePlacementDevice),
			TraceID:        "trace-b48",
		})
		fmt.Printf("b48-s04 case=nobuiltin service=%s reason=%s sentinel=%t invokerCalls=%d controlInvokerCalls=%d\\n",
			svc, providerrouter.ReasonOf(dispatchErr), errors.Is(dispatchErr, providerrouter.ErrNoBuiltin), uiInvoker.calls, invoker.calls)
		if !errors.Is(dispatchErr, providerrouter.ErrNoBuiltin) || uiInvoker.calls != 0 || invoker.calls != 1 {
			t.Fatalf("b48-s04 expected ErrNoBuiltin for %s, got %v", svc, dispatchErr)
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
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b48-s04-'))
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
    const rows = log.split(/\r?\n/).filter((line) => line.includes('b48-s04 '))
    return { status: result.status ?? 1, rows, log }
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
}

export function runSettingsFallbackProbe(root) {
  clearSourceCache()
  const table = parseBuiltinRouteTable(root)
  const coreRoutes = parseCoreRoutePaths(root)
  const route = table.byPath.get('/settings')
  const source = readFileSync(resolve(root, SETTINGS_VIEW_FILE), 'utf8')
  const routerSource = readFileSync(resolve(root, SETTINGS_ROUTER_FILE), 'utf8')
  const shellFallback = source.includes('slot-id="settings.shell"') && source.includes('fallback="default"')
  const fixedSlots = ['system.settings.section', 'extension.settings.section', 'extension.settings.page'].every((slot) => source.includes(`"${slot}"`))
  const protectedRoute = shadowsProtectedRoute(table, coreRoutes, '/settings')
  const adminRead = routerSource.includes('r.GET("/config", sharedCoreAdminOnly(), handler.AppConfig)')
  const adminWrite = routerSource.includes('r.PUT("/config", sharedCoreAdminOnly(), handler.UpdateConfig)')
  return {
    routeExists: Boolean(route?.component),
    shellFallback,
    fixedSlots,
    protectedRoute,
    adminRead,
    adminWrite,
    rows: [
      `b48-s04 case=web-fallback route=${Boolean(route?.component)} shellFallback=${shellFallback} fixedSlots=${fixedSlots} protected=${protectedRoute} adminRead=${adminRead} adminWrite=${adminWrite}`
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
    problems.push('Core 目录异常包含 Web 设置服务')
  }
  const byService = serviceRows(goProbe.rows, 'nobuiltin')
  for (const service of UI_SERVICE_IDS) {
    if (byService[service]?.reason !== 'no_builtin' || byService[service]?.sentinel !== 'true') {
      problems.push(`${service} 未触发 no_builtin 哨兵`)
    }
  }
  const web = runSettingsFallbackProbe(root)
  if (!web.routeExists || !web.shellFallback || !web.fixedSlots || !web.protectedRoute || !web.adminRead || !web.adminWrite) {
    problems.push('Web 设置内建路由、固定插槽、命名空间保护或管理员权限闸校验失败')
  }
  return {
    status: problems.length === 0 ? 'PASSED' : 'FAILED',
    problems,
    command: `./AmitiaData/node/bin/node ${card.script} && ./AmitiaData/node/bin/node --test scripts/rsi/__tests__/b48-s04-e2e.test.mjs`,
    sourceHash: sourceHash(root, [
      ROUTER_FILE,
      CONTRACT_FILE,
      CORE_DESCRIPTORS_FILE,
      SETTINGS_VIEW_FILE,
      SETTINGS_NAV_FILE,
      SETTINGS_ROUTER_FILE,
      BUILTIN_ROUTES_FILE
    ]),
    isolationProof: 'Go -overlay 内存 ProviderRouter 探针 + Web 设置内建回退只读核验，未启动前端或 Core',
    coverage: {
      uiServicesChecked: UI_SERVICE_IDS.length,
      controlService: CONTROL_SERVICE_ID,
      webFallbackChecks: 6
    },
    checks: [
      { id: 'anchors-present', ok: anchorProblems(root, card).length === 0 },
      { id: 'source-guards', ok: validateSource(root).length === 0 },
      { id: 'go-probe-passed', ok: goProbe.status === 0 },
      { id: 'ui-no-builtin', ok: UI_SERVICE_IDS.every((service) => byService[service]?.reason === 'no_builtin') },
      { id: 'web-fallback', ok: web.routeExists && web.shellFallback && web.fixedSlots && web.protectedRoute },
      { id: 'settings-admin-gates', ok: web.adminRead && web.adminWrite }
    ],
    rows: [...EVIDENCE_ROWS, ...goProbe.rows, ...web.rows, ...problems.map((problem) => `问题：${problem}`)]
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

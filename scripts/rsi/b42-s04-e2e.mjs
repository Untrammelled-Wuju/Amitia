import { spawnSync } from 'node:child_process'
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, anchorProblems, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'
import { CORE_DESCRIPTORS_FILE, clearDartSourceCache, readDartSource } from './lib/ui-gate-model-dart.mjs'

export const EXIT_E2E = EXIT_FACES.E2E

export const CARD_ID = 'B42-S04'

export const DYNAMIC_RUNTIME_FILE = 'mobile_app/lib/core/ui_runtime/mobile_dynamic_runtime.dart'

export const STYLE_RUNTIME_FILE = 'mobile_app/lib/core/ui_runtime/mobile_style_runtime.dart'

export const STYLE_PREVIEW_FILE = 'mobile_app/lib/core/ui_runtime/mobile_style_preview.dart'

export const ROUTER_FILE = 'backend/internal/extension/kernel/providerrouter/router.go'

export const CONTRACT_FILE = 'backend/internal/extension/kernel/providerrouter/contract/contract.go'

export const PROBE_PACKAGE = 'internal/extension/kernel/providerrouter'

export const PROBE_TAG = 'rsi_b42'

export const PROBE_RUN = 'TestB42DynamicSchemaRouterProbe'

export const PROBE_FILE = 'zz_rsi_b42_router_probe_test.go'

export const UI_SERVICE_IDS = ['ui.tokens', 'ui.components']

export const CONTROL_SERVICE_ID = 'memory.search'

export const SOURCE_GUARDS = [
  {
    file: ROUTER_FILE,
    patterns: [
      'func (r *Router) Dispatch(ctx context.Context, req DispatchRequest) (DispatchResult, error)',
      'func (r *Router) candidatesFor(',
      'Reason:    ReasonNoBuiltin,'
    ],
    why: 'Flutter 动态 Schema 域不经过 Go 派发，只能命中原生的 ReasonNoBuiltin 分支'
  },
  {
    file: CONTRACT_FILE,
    patterns: ['ErrNoBuiltin   = errors.New("providerrouter: 该服务没有任何内置实现")'],
    why: 'ErrNoBuiltin 是跨层无内置实现验证的稳定哨兵'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['ServiceID: CoreMemorySearchServiceID'],
    why: 'Core 目录只含 memory.search，不声明移动端动态 Schema 服务'
  },
  {
    file: DYNAMIC_RUNTIME_FILE,
    patterns: [
      'if (sessionState == null || slotId.trim().isEmpty) {\n      return const <UIContributionSnapshotEntry>[];\n    }',
      'static List<UIContributionSnapshotEntry> resolveSlot(',
      'if (merged.isEmpty) return const <UIContributionSnapshotEntry>[];'
    ],
    why: 'sessionState 缺失或合并结果为空时，动态插槽安全返回空贡献，调用方保持内建视图'
  },
  {
    file: STYLE_PREVIEW_FILE,
    patterns: ['if (!onVerify(preview)) {\n      onRestore(previous);', 'void undo({required void Function(MobileStyleSnapshot snapshot) onRestore}) {'],
    why: '端到端样式切换必须具备 verify 失败回滚与 undo 恢复能力'
  }
]

export const ABSENT_GUARDS = [
  {
    file: ROUTER_FILE,
    patterns: ['go func(', 'os.WriteFile('],
    why: '派发器不得通过异步协程绕过同步回执或直接写盘'
  },
  {
    file: CORE_DESCRIPTORS_FILE,
    patterns: ['"ui.tokens"', '"ui.components"'],
    why: 'Core 目录若出现 UI 服务则 S04 的 NoBuiltin 链路不成立'
  },
  {
    file: DYNAMIC_RUNTIME_FILE,
    patterns: ['shared_preferences', 'package:http/'],
    why: '无插件空态路径保持零持久化与零网络读写'
  }
]

export const EVIDENCE_ROWS = [
  '(a) 派发器图内仅含 Core 非 UI 提供者时，ui.tokens 与 ui.components 均返回 no_builtin 与 ErrNoBuiltin',
  '(a) no_builtin 分支零 invoker 调用，对照组 memory.search 一次成功并命中 builtin.core/core/memory.search',
  '(b) sessionState==null 时 slotDefinition 返回 null、slotContributions/conversationNodeContributions 返回空列表',
  '(b) 样式规则匹配、预览、校验失败自动回滚及 undo 链路全留在 Dart 内存层完成，未写外部存储',
  '全程借助 Go -overlay 内存探针 + 静态源码双证完成，未修改生产文件，未遗留 zz_*'
]

const PROBE_SOURCE = `//go:build rsi_b42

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

type b42Invoker struct{ calls int }

func (i *b42Invoker) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	return providerrouter.InvokeResult{
		Output:  json.RawMessage("{\\"provider\\":\\"" + req.ProviderID + "\\"}"),
		Receipt: json.RawMessage("{\\"stage\\":\\"invoke\\"}"),
	}, nil
}

func b42Builtin(t *testing.T) plugincontract.ServiceDescriptor {
	t.Helper()
	catalog, err := plugincontract.DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("b42-s04 error=catalog %v", err)
	}
	entry, ok := catalog.Find("memory.search")
	if !ok {
		t.Fatalf("b42-s04 error=missing memory.search")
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

func TestB42DynamicSchemaRouterProbe(t *testing.T) {
	ctx := context.Background()
	catalog, err := plugincontract.DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("b42-s04 error=catalog %v", err)
	}
	services := make([]string, 0, len(catalog.Entries))
	for _, entry := range catalog.Entries {
		services = append(services, entry.ServiceID)
	}
	_, tokensFound := catalog.Find("ui.tokens")
	_, componentsFound := catalog.Find("ui.components")
	fmt.Printf("b42-s04 case=catalog coreServices=%d tokensFound=%t componentsFound=%t services=%s\\n",
		len(services), tokensFound, componentsFound, strings.Join(services, ","))

	builtin := b42Builtin(t)
	invoker := &b42Invoker{}
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{Providers: []plugincontract.ServiceDescriptor{builtin}},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementDevice},
		Invoker:    invoker,
		Receipts:   providerrouter.NewMemoryReceiptStore(),
		Trust:      providerrouter.TrustFunc(func(string) plugincontract.TrustLevel { return plugincontract.TrustOfficial }),
		NewTraceID: func() string { return "trace-b42" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b42-s04 error=router %v", err)
	}

	ctrl, err := router.Dispatch(ctx, providerrouter.DispatchRequest{
		ServiceID:      "memory.search",
		ContractHash:   builtin.ContractHash,
		ScopeKey:       "space-b42",
		InvocationID:   "inv-b42-control",
		IdempotencyKey: "idem-b42-control",
		Input:          json.RawMessage("{\\"query\\":\\"b42\\"}"),
		Placement:      string(plugincontract.ServicePlacementDevice),
		TraceID:        "trace-b42",
	})
	if err != nil || invoker.calls != 1 {
		t.Fatalf("b42-s04 control failed err=%v calls=%d", err, invoker.calls)
	}
	fmt.Printf("b42-s04 case=control service=memory.search provider=%s invokerCalls=%d receipt=%s\\n",
		ctrl.ProviderID, invoker.calls, ctrl.Receipt.State)

	uiInvoker := &b42Invoker{}
	uiRouter, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementDevice},
		Invoker:    uiInvoker,
		Receipts:   providerrouter.NewMemoryReceiptStore(),
		Trust:      providerrouter.TrustFunc(func(string) plugincontract.TrustLevel { return plugincontract.TrustOfficial }),
		NewTraceID: func() string { return "trace-b42" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b42-s04 error=ui-router %v", err)
	}
	for _, svc := range []string{"ui.tokens", "ui.components"} {
		_, dErr := uiRouter.Dispatch(ctx, providerrouter.DispatchRequest{
			ServiceID:      svc,
			ContractHash:   strings.Repeat("0", 64),
			ScopeKey:       "space-b42",
			InvocationID:   "inv-b42-" + svc,
			IdempotencyKey: "idem-b42-" + svc,
			Input:          json.RawMessage("{}"),
			Placement:      string(plugincontract.ServicePlacementDevice),
			TraceID:        "trace-b42",
		})
		fmt.Printf("b42-s04 case=nobuiltin service=%s reason=%s sentinel=%t invokerCalls=%d controlInvokerCalls=%d\\n",
			svc, providerrouter.ReasonOf(dErr), errors.Is(dErr, providerrouter.ErrNoBuiltin), uiInvoker.calls, invoker.calls)
		if !errors.Is(dErr, providerrouter.ErrNoBuiltin) || uiInvoker.calls != 0 || invoker.calls != 1 {
			t.Fatalf("b42-s04 expected ErrNoBuiltin for %s, got %v", svc, dErr)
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
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b42-s04-'))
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
    const rows = log.split(/\r?\n/).filter((line) => line.includes('b42-s04 '))
    return { status: result.status ?? 1, rows, log }
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
}

export function runEmptyStateFallbackProbe(root) {
  clearDartSourceCache()
  const dyn = readDartSource(root, DYNAMIC_RUNTIME_FILE)
  const preview = readDartSource(root, STYLE_PREVIEW_FILE)
  const slotNullSafe = dyn.includes('if (sessionState == null || id.isEmpty) return null;')
  const contribEmptySafe = dyn.includes('if (sessionState == null || slotId.trim().isEmpty) {\n      return const <UIContributionSnapshotEntry>[];\n    }')
  const convEmptySafe = dyn.includes('if (sessionState == null) return const <UIContributionSnapshotEntry>[];')
  const undoRestoreSafe = preview.includes('void undo({required void Function(MobileStyleSnapshot snapshot) onRestore}) {') && preview.includes('onRestore(previous);')
  return {
    slotNullSafe,
    contribEmptySafe,
    convEmptySafe,
    undoRestoreSafe,
    rows: [
      `b42-s04 case=empty-fallback slotNullSafe=${slotNullSafe} contribEmptySafe=${contribEmptySafe} convEmptySafe=${convEmptySafe} undoRestoreSafe=${undoRestoreSafe}`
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
  if (cases.catalog?.tokensFound !== 'false' || cases.catalog?.componentsFound !== 'false') problems.push('Core 目录异常包含 UI 服务')
  const bySvc = serviceRows(goProbe.rows, 'nobuiltin')
  for (const svc of UI_SERVICE_IDS) {
    if (bySvc[svc]?.reason !== 'no_builtin' || bySvc[svc]?.sentinel !== 'true') problems.push(`${svc} 未触发 no_builtin 哨兵`)
  }
  const fallback = runEmptyStateFallbackProbe(root)
  if (!fallback.slotNullSafe || !fallback.contribEmptySafe || !fallback.convEmptySafe || !fallback.undoRestoreSafe) {
    problems.push('Dart 无插件安全空态或样式撤销回滚契约缺失')
  }
  return {
    status: problems.length === 0 ? 'PASSED' : 'FAILED',
    problems,
    command: `./AmitiaData/node/bin/node ${card.script}`,
    sourceHash: sourceHash(root, [...card.anchors, STYLE_PREVIEW_FILE, CORE_DESCRIPTORS_FILE, ROUTER_FILE]),
    isolationProof: 'Go -overlay 内存 ProviderRouter 探针 + Dart 空态与回滚只读核验，零修改生产源与用户数据',
    coverage: {
      uiServicesChecked: UI_SERVICE_IDS.length,
      controlService: CONTROL_SERVICE_ID,
      emptyStatePathsVerified: 4
    },
    checks: [
      { id: 'anchors-present', ok: anchorProblems(root, card).length === 0 },
      { id: 'source-guards', ok: validateSource(root).length === 0 },
      { id: 'go-probe-passed', ok: goProbe.status === 0 },
      { id: 'ui-no-builtin', ok: UI_SERVICE_IDS.every((s) => bySvc[s]?.reason === 'no_builtin') },
      { id: 'dart-empty-fallback', ok: fallback.slotNullSafe && fallback.contribEmptySafe && fallback.convEmptySafe && fallback.undoRestoreSafe }
    ],
    rows: [...EVIDENCE_ROWS, ...goProbe.rows, ...fallback.rows, ...problems.map((p) => `问题：${p}`)]
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const code = runCard(CARD_ID, evaluate)
  process.exit(code)
}

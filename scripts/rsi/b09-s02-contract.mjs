import { spawnSync } from 'node:child_process'
import { existsSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_CONTRACT = EXIT_FACES.CONTRACT

export const CARD_ID = 'B09-S02'

export const REFLECTION_FILE = 'backend/internal/interaction/reflection.go'
export const RUN_FILE = 'backend/internal/mindruntime/reflection_run.go'
export const SUPERVISOR_FILE = 'backend/internal/mindruntime/reflection_supervisor.go'
export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const DESCRIPTOR_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors.go'
export const REASON_FILE = 'backend/internal/extension/kernel/providerrouter/contract/contract.go'
export const AVAILABILITY_FILE = 'backend/internal/extension/kernel/plugincontract/route_availability.go'

export const PROBE_PACKAGE = 'internal/extension/kernel/providerrouter'
export const PROBE_TAG = 'rsi_b09'
export const PROBE_RUN = 'TestB09ContractProbe'
export const PROBE_FILE = 'zz_rsi_b09_contract_probe_test.go'

export const DOMAIN_SERVICE_ID = 'reflection.run'

export const CONTRACT_DIRS = ['backend/internal/extension/kernel/plugincontract', 'backend/internal/extension/kernel/coreadapter']

export const DOMAIN_TOKENS = ['reflection.run', 'CoreReflectionSpec']

export const EXPECTED_CATALOG_SERVICES = 'memory.search'

export const EXPECTED_ZERO_PROVIDER = { reason: 'no_builtin', sentinel: 'true', invokerCalls: '0', receiptWritten: 'false' }

export const EXPECTED_ALL_REJECTED = { reason: 'unavailable', sentinel: 'true', invokerCalls: '0', rejections: '1' }

export const SOURCE_GUARDS = [
  {
    file: REFLECTION_FILE,
    patterns: [
      'type ReflectionProcessor interface {',
      'type ReflectionProcessInput struct',
      'type ReflectionProcessResult struct',
      'type ReflectionService struct {',
      'func (s *ReflectionService) ProcessReflection('
    ],
    why: 'B09 的可替换面只有包内接口与内部结构体，入口签名承接内部输入而不是 provider 契约'
  },
  {
    file: RUN_FILE,
    patterns: [
      'func RunReflection(characterID string, evidence ReflectionEvidence, config ReflectionRunConfig, now time.Time) ReflectionCandidate',
      'func deriveBeliefAdjustments(evidence ReflectionEvidence, config ReflectionRunConfig) []BeliefAdjustment',
      'type BeliefAdjustment struct'
    ],
    why: '信念更新是包内纯函数，只有普通参数与返回值，没有 ServiceID/Provider 契约面'
  },
  {
    file: SPEC_FILE,
    patterns: [
      'func DefaultCoreDescriptorCatalog() (CoreDescriptorCatalog, error)',
      'return BuildCoreDescriptorCatalog([]CoreCapabilitySpec{CoreMemorySearchSpec()})',
      'const CoreMemorySearchServiceID = "memory.search"'
    ],
    why: '内置目录只登记 memory.search 一条 spec，本域不在其中，NoBuiltin 才有依据'
  },
  {
    file: REASON_FILE,
    patterns: [
      'ErrNoBuiltin   = errors.New("providerrouter: 该服务没有任何内置实现")',
      'ErrUnavailable = errors.New("providerrouter: 该服务有实现但当前不可用")',
      'ReasonNoBuiltin   Reason = "no_builtin"',
      'ReasonUnavailable Reason = "unavailable"',
      'func ReasonOf(err error) Reason'
    ],
    why: '无内置与不可用必须各自有独立哨兵与理由，失败语义才能被逐字断言'
  },
  {
    file: AVAILABILITY_FILE,
    patterns: [
      'ErrRouteNoBuiltin   = errors.New("plugincontract: core implementation missing")',
      'ErrRouteUnavailable = errors.New("plugincontract: route provider unavailable")',
      'RouteFailureNoBuiltin   RouteFailureClass = "NO_BUILTIN"',
      'RouteFailureUnavailable RouteFailureClass = "UNAVAILABLE"'
    ],
    why: '路由可用性必须区分 NO_BUILTIN 与 UNAVAILABLE 两类失败，不得合并成同一类'
  }
]

export const ABSENT_GUARDS = [
  {
    file: REFLECTION_FILE,
    patterns: ['ServiceID', 'ProviderID', 'ContractHash', 'AdapterDescriptor'],
    why: '反思域没有 provider 契约面，出现这些标识即意味着伪造内置实现'
  },
  {
    file: RUN_FILE,
    patterns: ['ServiceID', 'ProviderID', 'ContractHash', 'context.Context'],
    why: '候选生成没有 provider 契约面，出现这些标识即意味着伪造内置实现'
  },
  {
    file: SPEC_FILE,
    patterns: [DOMAIN_SERVICE_ID, 'BeliefAdjustment', 'ReflectionCandidate'],
    why: '内置 spec 目录不得登记本域任何符号'
  },
  {
    file: DESCRIPTOR_FILE,
    patterns: [DOMAIN_SERVICE_ID],
    why: '契约构造器不得为单个业务域硬编码 ServiceID'
  }
]

export const EVIDENCE_ROWS = [
  'builtinDeclaration=NoBuiltin：interaction/reflection.go 与 mindruntime/reflection_run.go 都没有 provider 契约面',
  '静态层：plugincontract 与 coreadapter 两个目录零命中本域 token，CoreCapabilitySpec 字面量只出现在内置 spec 文件',
  '静态层：全仓内置 spec 构造函数只有 1 个，本域没有 CoreReflectionSpec',
  '运行层：内置目录现场解析只有 1 条 spec，ServiceID 为 memory.search，Find(reflection.run) 为 false',
  '运行层：内置目录条目与 serviceGraph 都不会产出本域 provider，本域不是服务图节点',
  '语义层：空图派发返回 reason=no_builtin，可用 ErrNoBuiltin 判定，invoker 零调用且不落回执',
  '语义层：有候选但全部被落地位闸拒绝时返回 reason=unavailable，可用 ErrUnavailable 判定，invoker 零调用',
  'no_builtin 与 unavailable 分属两个哨兵，失败语义不会被合并成成功或静默降级',
  '路由可用性分类同时具备 NO_BUILTIN 与 UNAVAILABLE 两类，ErrRouteNoBuiltin/ErrRouteUnavailable 各自可判',
  '本域失败语义为 UNAVAILABLE 家族：两条支路均拒绝派发，绝不静默成功，也不伪造 builtin'
]

const PROBE_SOURCE = `//go:build rsi_b09

package providerrouter_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
)

type b09ContractInvoker struct {
	calls int
}

func (i *b09ContractInvoker) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	return providerrouter.InvokeResult{Output: json.RawMessage("{\\"ok\\":true}")}, nil
}

func b09ContractRouter(t *testing.T, providers []plugincontract.ServiceDescriptor, invoker providerrouter.ProviderInvoker, receipts providerrouter.ReceiptStore) *providerrouter.Router {
	t.Helper()
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{Providers: providers},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementDevice},
		Invoker:    invoker,
		Receipts:   receipts,
		Trust:      providerrouter.TrustFunc(func(string) plugincontract.TrustLevel { return plugincontract.TrustOfficial }),
		NewTraceID: func() string { return "trace-b09-contract" },
	})
	if err != nil {
		t.Fatalf("b09-s02 error=router 原因=%v", err)
	}
	return router
}

type routerInvoker = providerrouter.ProviderInvoker

func b09ContractRequest() providerrouter.DispatchRequest {
	return providerrouter.DispatchRequest{
		ServiceID:      "reflection.run",
		ScopeKey:       "space-b09",
		InvocationID:   "inv-b09-contract",
		IdempotencyKey: "idem-b09-contract",
		Input:          json.RawMessage("{\\"characterId\\":\\"char-1\\"}"),
		Placement:      string(plugincontract.ServicePlacementDevice),
		TraceID:        "trace-b09-contract",
	}
}

func TestB09ContractProbe(t *testing.T) {
	ctx := context.Background()

	catalog, err := plugincontract.DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("b09-s02 error=catalog 原因=%v", err)
	}
	services := make([]string, 0, len(catalog.Entries))
	for _, entry := range catalog.Entries {
		services = append(services, entry.ServiceID)
	}
	_, domainPresent := catalog.Find("reflection.run")
	fmt.Printf("b09-s02 catalog entries=%d services=%s domainPresent=%t\\n", len(catalog.Entries), strings.Join(services, ","), domainPresent)

	store := providerrouter.NewMemoryReceiptStore()
	emptyInvoker := &b09ContractInvoker{}
	emptyRouter := b09ContractRouter(t, nil, emptyInvoker, store)
	_, emptyErr := emptyRouter.Dispatch(ctx, b09ContractRequest())
	_, written, writeErr := store.Latest(ctx, "space-b09", "idem-b09-contract")
	if writeErr != nil {
		t.Fatalf("b09-s02 error=receipt-lookup 原因=%v", writeErr)
	}
	fmt.Printf("b09-s02 failure zeroProviders reason=%s sentinel=%t invokerCalls=%d receiptWritten=%t\\n",
		providerrouter.ReasonOf(emptyErr), errors.Is(emptyErr, providerrouter.ErrNoBuiltin), emptyInvoker.calls, written)

	cloud := plugincontract.ServiceDescriptor{
		ProviderID: "com.example.dsh/remote/reflection.run.provider",
		Module:     plugincontract.ModuleRef{PluginID: "com.example.dsh", ModuleID: "remote"},
		ServiceID:  "reflection.run",
		Version:    "1.0.0",
		Scopes:     []plugincontract.ServiceScope{plugincontract.ServiceScopeDevice},
		Placement:  plugincontract.ServicePlacementCloud,
		Priority:   99,
	}
	rejectedInvoker := &b09ContractInvoker{}
	rejectedStore := providerrouter.NewMemoryReceiptStore()
	rejectedRouter := b09ContractRouter(t, []plugincontract.ServiceDescriptor{cloud}, rejectedInvoker, rejectedStore)
	rejectedResult, rejectedErr := rejectedRouter.Dispatch(ctx, b09ContractRequest())
	_, rejectedWritten, rejectedWriteErr := rejectedStore.Latest(ctx, "space-b09", "idem-b09-contract")
	if rejectedWriteErr != nil {
		t.Fatalf("b09-s02 error=receipt-lookup 原因=%v", rejectedWriteErr)
	}
	fmt.Printf("b09-s02 failure allRejected reason=%s sentinel=%t invokerCalls=%d rejections=%d receiptWritten=%t\\n",
		providerrouter.ReasonOf(rejectedErr), errors.Is(rejectedErr, providerrouter.ErrUnavailable), rejectedInvoker.calls, len(rejectedResult.Trace.Rejections), rejectedWritten)

	routeFailure := &plugincontract.RouteFailureError{Class: plugincontract.RouteFailureUnavailable, ServiceID: "reflection.run", ProviderID: cloud.ProviderID, Reason: "provider health probe reported unavailable"}
	fmt.Printf("b09-s02 classes reasons=%s,%s,%s,%s routeNoBuiltin=%t routeUnavailable=%t failurePath=%s\\n",
		providerrouter.ReasonNoBuiltin, providerrouter.ReasonUnavailable, plugincontract.RouteFailureNoBuiltin, plugincontract.RouteFailureUnavailable,
		errors.Is(routeFailure, plugincontract.ErrRouteUnavailable), errors.Is(routeFailure, plugincontract.ErrRouteNoBuiltin), routeFailure.Error())
}
`

function walkGoFiles(root, dir) {
  const absolute = resolve(root, dir)
  const files = []
  if (!existsSync(absolute)) return files
  const pending = [absolute]
  while (pending.length > 0) {
    const current = pending.pop()
    for (const entry of readdirSync(current, { withFileTypes: true })) {
      const next = resolve(current, entry.name)
      if (entry.isDirectory()) {
        pending.push(next)
        continue
      }
      if (entry.isFile() && entry.name.endsWith('.go')) files.push(next)
    }
  }
  return files.sort()
}

export function directoryLeakScan(root) {
  const problems = []
  const rootLength = resolve(root).length + 1
  let files = 0
  let hits = 0
  const specFiles = []
  let specConstructors = 0
  for (const dir of CONTRACT_DIRS) {
    for (const file of walkGoFiles(root, dir)) {
      const relative = file.slice(rootLength)
      if (relative.endsWith('_test.go')) continue
      files += 1
      const text = readFileSync(file, 'utf8')
      if (text.includes('CoreCapabilitySpec{')) specFiles.push(relative)
      specConstructors += (text.match(/func Core[A-Za-z0-9]*Spec\(\) CoreCapabilitySpec/g) ?? []).length
      for (const token of DOMAIN_TOKENS) {
        if (text.includes(token)) {
          hits += 1
          problems.push(`契约目录出现本域符号：${relative} 含 ${token}`)
        }
      }
    }
  }
  if (specFiles.length !== 1) problems.push(`生产代码里 CoreCapabilitySpec 字面量只应出现在 1 个文件，实际 ${specFiles.length} 个：${specFiles.join(', ')}`)
  if (specFiles.length > 0 && specFiles[0] !== SPEC_FILE) problems.push(`CoreCapabilitySpec 字面量文件应为 ${SPEC_FILE}，实际 ${specFiles[0]}`)
  if (specConstructors !== 1) problems.push(`内置 spec 构造函数应只有 1 个，实际 ${specConstructors} 个`)
  return { problems, files, specs: specConstructors, specFiles, hits }
}

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b09-s02 ') {
  const rows = []
  for (const line of String(log ?? '').split('\n')) {
    const index = line.indexOf(prefix)
    if (index < 0) continue
    rows.push(line.slice(index + prefix.length).trim())
  }
  return rows
}

export function parseRowFields(row) {
  const fields = {}
  for (const token of String(row ?? '').split(' ')) {
    const index = token.indexOf('=')
    if (index <= 0) continue
    fields[token.slice(0, index)] = token.slice(index + 1)
  }
  return fields
}

export function runGoProbe(root) {
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b09-s02-'))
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

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root)]
  const leak = directoryLeakScan(root)
  problems.push(...leak.problems)
  const probe = runGoProbe(root)
  if (probe.status !== 0) problems.push(`NoBuiltin 契约探针未通过：\n${probe.log}`)
  const catalogRow = parseRowFields(probe.rows.find((row) => row.startsWith('catalog ')))
  const zeroRow = parseRowFields(probe.rows.find((row) => row.startsWith('failure zeroProviders')))
  const rejectedRow = parseRowFields(probe.rows.find((row) => row.startsWith('failure allRejected')))
  const classRow = parseRowFields(probe.rows.find((row) => row.startsWith('classes ')))

  if (catalogRow.entries !== '1') problems.push(`内置目录应只有 1 条 spec，实际 ${catalogRow.entries ?? '缺失'}`)
  if (catalogRow.services !== EXPECTED_CATALOG_SERVICES) problems.push(`内置目录 ServiceID 期望 ${EXPECTED_CATALOG_SERVICES}，实际 ${catalogRow.services ?? '缺失'}`)
  if (catalogRow.domainPresent !== 'false') problems.push(`内置目录不得登记 ${DOMAIN_SERVICE_ID}`)
  for (const [key, expected] of Object.entries(EXPECTED_ZERO_PROVIDER)) {
    if (zeroRow[key] !== expected) problems.push(`无 provider 派发 ${key} 期望 ${expected}，实际 ${zeroRow[key] ?? '缺失'}`)
  }
  for (const [key, expected] of Object.entries(EXPECTED_ALL_REJECTED)) {
    if (rejectedRow[key] !== expected) problems.push(`全部候选被拒 ${key} 期望 ${expected}，实际 ${rejectedRow[key] ?? '缺失'}`)
  }
  if (rejectedRow.receiptWritten !== 'false') problems.push('无内置实现失败时不得写入回执')
  if (classRow.routeNoBuiltin !== 'true') problems.push('候选拒绝必须可用 ErrRouteUnavailable 判定')
  if (classRow.routeUnavailable !== 'false') problems.push('不可用错误不得被误判成 NO_BUILTIN')

  const evidenceRows = [
    ...EVIDENCE_ROWS,
    `实时解析 catalog entries=${catalogRow.entries} services=${catalogRow.services} domainPresent=${catalogRow.domainPresent}`,
    `无 provider：reason=${zeroRow.reason} sentinel=${zeroRow.sentinel} invokerCalls=${zeroRow.invokerCalls} receiptWritten=${zeroRow.receiptWritten}`,
    `全部被拒：reason=${rejectedRow.reason} sentinel=${rejectedRow.sentinel} invokerCalls=${rejectedRow.invokerCalls} rejections=${rejectedRow.rejections} receiptWritten=${rejectedRow.receiptWritten}`,
    `失败语义分类：${classRow.reasons ?? ''}；routeNoBuiltin=${classRow.routeNoBuiltin} routeUnavailable=${classRow.routeUnavailable}`,
    `契约目录扫描：Go 文件 ${leak.files} 个，CoreCapabilitySpec 字面量 ${leak.specs} 条，本域 token 命中 ${leak.hits} 处`
  ]
  const checks = [
    {
      id: 'static-spec',
      ok: leak.specs === 1 && leak.hits === 0 && leak.specFiles.length === 1 && leak.specFiles[0] === SPEC_FILE,
      detail: `契约目录 Go 文件 ${leak.files} 个，spec 构造器 ${leak.specs} 个，本域 token 命中 ${leak.hits} 处`
    },
    {
      id: 'runtime-catalog',
      ok: catalogRow.entries === '1' && catalogRow.services === EXPECTED_CATALOG_SERVICES && catalogRow.domainPresent === 'false',
      detail: `内置目录 ${catalogRow.entries ?? '缺失'} 条 spec，Find(${DOMAIN_SERVICE_ID})=${catalogRow.domainPresent ?? '缺失'}`
    },
    {
      id: 'semantic-empty-graph',
      ok: zeroRow.reason === 'no_builtin' && zeroRow.sentinel === 'true' && zeroRow.invokerCalls === '0' && zeroRow.receiptWritten === 'false',
      detail: `空图派发 reason=${zeroRow.reason ?? '缺失'} invokerCalls=${zeroRow.invokerCalls ?? '缺失'}`
    },
    {
      id: 'unavailable-failure',
      ok: rejectedRow.reason === 'unavailable' && rejectedRow.sentinel === 'true' && rejectedRow.invokerCalls === '0',
      detail: `全部候选被拒 reason=${rejectedRow.reason ?? '缺失'} rejections=${rejectedRow.rejections ?? '缺失'}`
    },
    { id: 'no-fake-builtin', ok: classRow.routeNoBuiltin === 'true' && classRow.routeUnavailable === 'false', detail: 'unavailable 分支不得冒充 NO_BUILTIN' },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: { services: 1, domainSpecs: 0, domainAdapters: 0, contractHashes: 0, builtinDeclaration: 'NoBuiltin', contractDirFiles: leak.files },
    sourceHash: sourceHash(root, [REFLECTION_FILE, RUN_FILE, SUPERVISOR_FILE, SPEC_FILE, DESCRIPTOR_FILE, REASON_FILE, AVAILABILITY_FILE]),
    command: `node scripts/rsi/b09-s02-contract.mjs && cd backend && go test -tags ${PROBE_TAG} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（探针经 -overlay 注入，不落盘）`,
    checks,
    rows: evidenceRows,
    problems,
    isolationProof: '仅静态读取 spec/契约/反思源码，并在临时目录用 -overlay 注入探针包；未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

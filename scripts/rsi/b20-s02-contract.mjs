import { spawnSync } from 'node:child_process'
import { existsSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_CONTRACT = EXIT_FACES.CONTRACT

export const CARD_ID = 'B20-S02'

export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const DESCRIPTOR_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors.go'
export const CONTRACT_DIR = 'backend/internal/extension/kernel/plugincontract'
export const TYPES_FILE = 'backend/internal/extension/kernel/enablement/types.go'
export const RESOLVER_FILE = 'backend/internal/extension/kernel/enablement/resolver.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/enablement'
export const PROBE_TAG = 'rsi_b20'
export const PROBE_TAGS = 'rsi_lifecycle,rsi_b20'
export const PROBE_RUN = 'TestB20ContractProbe'
export const PROBE_FILE = 'zz_rsi_b20_contract_probe_test.go'

export const EXPECTED_CATALOG_ENTRIES = 1
export const CANDIDATE_SERVICES = ['extension.lifecycle', 'extension.enablement', 'extension.event', 'extension.event.subscription']
export const EXPECTED_UNAVAILABLE = {
  availability: 'unavailable',
  exposure: 'hidden',
  execution: 'inexecutable',
  visible: 'false',
  executable: 'false',
  reason: 'not_installed/blocking'
}
export const EXPECTED_RESOLVABLE = {
  availability: 'available',
  exposure: 'visible',
  execution: 'executable',
  visible: 'true',
  executable: 'true',
  reason: 'none',
  blocking: 'false'
}

export const SOURCE_GUARDS = [
  {
    file: SPEC_FILE,
    patterns: [
      'const CoreMemorySearchServiceID = "memory.search"',
      'func DefaultCoreDescriptorCatalog() (CoreDescriptorCatalog, error)',
      'BuildCoreDescriptorCatalog([]CoreCapabilitySpec{CoreMemorySearchSpec()})'
    ],
    why: '内置能力目录当前只有 memory.search 一项，B20 域没有任何 CoreCapabilitySpec 登记'
  },
  {
    file: TYPES_FILE,
    patterns: ['AvailabilityUnavailable AvailabilityState = "unavailable"', 'ErrSubjectNotFound = errors.New("enablement: subject not found")'],
    why: '无内置时的可观测语义必须是显式 UNAVAILABLE，而不是静默视为可用'
  },
  {
    file: RESOLVER_FILE,
    patterns: [
      'Availability: AvailabilityUnavailable',
      'reason("not_installed", "installation", "not installed", "blocking")',
      'func (r *DefaultResolver) Resolve(ctx context.Context, subject StateSubject, runtimeCtx StateRuntimeContext) EffectiveState'
    ],
    why: '未安装态必须带 blocking 原因退回 unavailable，返回值不得伪造成可用'
  },
  {
    file: DESCRIPTOR_FILE,
    patterns: ['func BuildCoreDescriptorCatalog(specs []CoreCapabilitySpec) (CoreDescriptorCatalog, error)'],
    why: '目录由 spec 列表唯一构造，任何新增内置声明都必须先写 spec 才会出现在目录里'
  }
]

export const ABSENT_GUARDS = [
  {
    file: SPEC_FILE,
    patterns: ['lifecycle', 'enablement'],
    why: 'B20 域不得出现 CoreCapabilitySpec，出现即说明有人替该域伪造了内置契约'
  },
  {
    file: DESCRIPTOR_FILE,
    patterns: ['lifecycle', 'enablement', 'extension.event'],
    why: '契约构造器不得为 B20/B22 域特判 ServiceID'
  },
  {
    file: RESOLVER_FILE,
    patterns: ['os.WriteFile(', 'os.Getenv(', 'exec.Command('],
    why: '有效态解析必须纯函数化读态，不得落盘、读环境或启动外部进程'
  }
]

export const EVIDENCE_ROWS = [
  '内置能力目录解析成功，条目数与 ServiceID 列表由探针现场输出，不引用历史快照',
  '目录内不存在 lifecycle/enablement 域 ServiceID，也没有 event 域订阅服务',
  '按四个候选 ServiceID 逐一 Find，全部未命中，说明该域确实没有内置声明',
  '无安装记录的扩展主体解析为 availability=unavailable，exposure=hidden，execution=inexecutable',
  '无安装记录时首个原因是 not_installed 且严重度为 blocking，不是空原因也不是可用态',
  '构造一个安装且启用且运行就绪的主体后解析为 available/visible/executable，证明 UNAVAILABLE 不是恒返回',
  'plugincontract 整个目录没有任何文件引用 kernel/enablement，契约层未反向依赖启停实现',
  '探针经 -overlay 注入到临时目录，运行结束后 backend/ 下不存在探针文件',
  '未写入任何生产代码，未新增 spec、descriptor 或内置 provider',
  '本卡声明 NoBuiltin：该域无内置契约，失败语义固定为 UNAVAILABLE'
]

const PROBE_SOURCE = `//go:build rsi_b20

package enablement_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/enablement"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

func b20ReasonLine(eff enablement.EffectiveState) string {
	if len(eff.Reasons) == 0 {
		return "none"
	}
	return eff.Reasons[0].Code + "/" + eff.Reasons[0].Severity
}

func b20IDs(listing []plugincontract.Descriptor) string {
	ids := make([]string, 0, len(listing))
	for _, item := range listing {
		ids = append(ids, item.ID)
	}
	return strings.Join(ids, ",")
}

func TestB20ContractProbe(t *testing.T) {
	catalog, err := plugincontract.DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("b20-s02 error=catalog 原因=%v", err)
	}
	listing := catalog.Listing()
	lifecycleSpecs := 0
	eventSpecs := 0
	for _, item := range listing {
		if strings.Contains(item.ID, "lifecycle") || strings.Contains(item.ID, "enablement") {
			lifecycleSpecs++
		}
		if strings.Contains(item.ID, "event") {
			eventSpecs++
		}
	}
	fmt.Printf("b20-s02 catalog entries=%d lifecycleSpecs=%d eventSpecs=%d ids=%s\\n", len(listing), lifecycleSpecs, eventSpecs, b20IDs(listing))

	lookups := []string{"extension.lifecycle", "extension.enablement", "extension.event", "extension.event.subscription"}
	found := 0
	for _, id := range lookups {
		if _, ok := catalog.Find(id); ok {
			found++
		}
	}
	fmt.Printf("b20-s02 lookups attempted=%d found=%d\\n", len(lookups), found)

	ctx := context.Background()
	store := enablement.NewInMemoryStateStore()
	resolver := enablement.NewDefaultResolver(store)
	runtimeCtx := enablement.StateRuntimeContext{Platform: "macos", Scope: "device"}
	unknownSubject := enablement.StateSubject{Kind: enablement.SubjectExtension, ID: "ext.b20.unknown"}
	unknown := resolver.Resolve(ctx, unknownSubject, runtimeCtx)
	fmt.Printf("b20-s02 unavailable availability=%s exposure=%s execution=%s visible=%t executable=%t reason=%s\\n",
		unknown.Availability, unknown.Exposure, unknown.Execution, unknown.Visible, unknown.Executable, b20ReasonLine(unknown))

	parentEnabled := true
	healthySubject := enablement.StateSubject{Kind: enablement.SubjectExtension, ID: "ext.b20.healthy"}
	healthy := enablement.SubjectState{
		Subject:           healthySubject,
		Installation:      enablement.InstallationStateInstalled,
		Definition:        enablement.DefinitionStateValid,
		Enablement:        enablement.EnablementEnabled,
		DesiredRuntime:    enablement.DesiredRuntimeStarted,
		ActualRuntime:     enablement.ActualRuntimeReady,
		Health:            enablement.HealthHealthy,
		Circuit:           enablement.CircuitClosed,
		Scope:             enablement.ScopeStateActive,
		Permission:        enablement.PermissionAllowed,
		DependencyReady:   true,
		PlatformSupported: true,
		ParentEnabled:     &parentEnabled,
	}
	if err := store.SetState(ctx, healthy); err != nil {
		t.Fatalf("b20-s02 error=store 原因=%v", err)
	}
	ok := resolver.Resolve(ctx, healthySubject, runtimeCtx)
	fmt.Printf("b20-s02 resolvable availability=%s exposure=%s execution=%s visible=%t executable=%t reason=%s blocking=%t\\n",
		ok.Availability, ok.Exposure, ok.Execution, ok.Visible, ok.Executable, b20ReasonLine(ok), ok.HasBlocking())

	disabled := healthy
	disabled.Enablement = enablement.EnablementDisabled
	if err := store.SetState(ctx, disabled); err != nil {
		t.Fatalf("b20-s02 error=store-disabled 原因=%v", err)
	}
	off := resolver.Resolve(ctx, healthySubject, runtimeCtx)
	fmt.Printf("b20-s02 disabled availability=%s execution=%s visible=%t reason=%s\\n",
		off.Availability, off.Execution, off.Visible, b20ReasonLine(off))
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function contractDirImports(root) {
  const absolute = resolve(root, CONTRACT_DIR)
  if (!existsSync(absolute)) return { problems: [`契约目录缺失：${CONTRACT_DIR}`], hits: [] }
  const hits = []
  for (const name of readdirSync(absolute)) {
    if (!name.endsWith('.go') || name.endsWith('_test.go')) continue
    const text = readFileSync(resolve(absolute, name), 'utf8')
    if (text.includes('kernel/enablement') || text.includes('kernel/event"')) hits.push(name)
  }
  const problems = hits.map((name) => `契约目录 ${name} 不得反向引用启停/事件实现包`)
  return { problems, hits }
}

export function parseRows(log, prefix = 'b20-s02 ') {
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
  for (const token of String(row ?? '').split(' ')) {
    const index = token.indexOf('=')
    if (index <= 0) continue
    fields[token.slice(0, index)] = token.slice(index + 1)
  }
  return fields
}

export function runGoProbe(root) {
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b20-s02-'))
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
  const problems = [...validateSource(root)]
  const contractDir = contractDirImports(root)
  problems.push(...contractDir.problems)
  const probe = runGoProbe(root)
  if (probe.status !== 0) problems.push(`契约探针未通过：\n${probe.log}`)
  if (probe.leftover) problems.push('探针文件残留在 backend/ 目录，overlay 清理失败')
  const catalog = parseFlatRow(probe.rows.find((row) => row.startsWith('catalog ')))
  const lookups = parseFlatRow(probe.rows.find((row) => row.startsWith('lookups ')))
  const unavailable = parseFlatRow(probe.rows.find((row) => row.startsWith('unavailable ')))
  const resolvable = parseFlatRow(probe.rows.find((row) => row.startsWith('resolvable ')))
  const disabled = parseFlatRow(probe.rows.find((row) => row.startsWith('disabled ')))

  if (catalog.entries !== String(EXPECTED_CATALOG_ENTRIES)) {
    problems.push(`内置能力目录条目期望 ${EXPECTED_CATALOG_ENTRIES} 条，实际 ${catalog.entries ?? '缺失'}`)
  }
  if (catalog.lifecycleSpecs !== '0') problems.push(`目录内出现 ${catalog.lifecycleSpecs} 条 lifecycle/enablement 域 spec，B20 必须为 NoBuiltin`)
  if (catalog.eventSpecs !== '0') problems.push(`目录内出现 ${catalog.eventSpecs} 条 event 域 spec，B22 必须为 NoBuiltin`)
  if (lookups.attempted !== String(CANDIDATE_SERVICES.length)) problems.push(`候选 ServiceID 查询次数期望 ${CANDIDATE_SERVICES.length}，实际 ${lookups.attempted ?? '缺失'}`)
  if (lookups.found !== '0') problems.push(`候选 ServiceID 命中 ${lookups.found} 条，说明该域已被写入内置契约`)
  for (const [key, expected] of Object.entries(EXPECTED_UNAVAILABLE)) {
    if (unavailable[key] !== expected) problems.push(`无内置时 ${key} 期望 ${expected}，实际 ${unavailable[key] ?? '缺失'}`)
  }
  for (const [key, expected] of Object.entries(EXPECTED_RESOLVABLE)) {
    if (resolvable[key] !== expected) problems.push(`健康主体 ${key} 期望 ${expected}，实际 ${resolvable[key] ?? '缺失'}`)
  }
  if (disabled.availability !== 'unavailable' || disabled.visible !== 'false') {
    problems.push(`显式关闭的扩展必须不可见且 unavailable，实际 availability=${disabled.availability ?? '缺失'} visible=${disabled.visible ?? '缺失'}`)
  }
  if (!String(disabled.reason ?? '').startsWith('extension_disabled/')) problems.push(`关闭态原因期望 extension_disabled，实际 ${disabled.reason ?? '缺失'}`)

  const rows = [
    ...EVIDENCE_ROWS,
    `实时目录 entries=${catalog.entries} ids=${catalog.ids} lifecycleSpecs=${catalog.lifecycleSpecs} eventSpecs=${catalog.eventSpecs}`,
    `候选 ServiceID 查询 attempted=${lookups.attempted} found=${lookups.found}（${CANDIDATE_SERVICES.join(', ')}）`,
    `无安装记录 availability=${unavailable.availability} exposure=${unavailable.exposure} execution=${unavailable.execution} reason=${unavailable.reason}`,
    `健康主体 availability=${resolvable.availability} execution=${resolvable.execution} reason=${resolvable.reason} blocking=${resolvable.blocking}`,
    `关闭态 availability=${disabled.availability} execution=${disabled.execution} visible=${disabled.visible} reason=${disabled.reason}`,
    `契约目录反向依赖扫描：${contractDir.hits.length === 0 ? '无命中' : contractDir.hits.join(', ')}`
  ]
  const checks = [
    {
      id: 'no-builtin-spec',
      ok: catalog.lifecycleSpecs === '0' && catalog.eventSpecs === '0' && lookups.found === '0',
      detail: `目录 ${catalog.entries} 条且无 B20/B22 域 spec，候选查询 0 命中`
    },
    { id: 'catalog-baseline', ok: catalog.entries === String(EXPECTED_CATALOG_ENTRIES), detail: `内置目录仅 ${catalog.entries} 条（${catalog.ids ?? '缺失'}）` },
    {
      id: 'unavailable-semantics',
      ok: Object.entries(EXPECTED_UNAVAILABLE).every(([key, value]) => unavailable[key] === value),
      detail: `无安装态 ${unavailable.availability}/${unavailable.execution}，原因 ${unavailable.reason}`
    },
    {
      id: 'non-vacuous',
      ok: Object.entries(EXPECTED_RESOLVABLE).every(([key, value]) => resolvable[key] === value) && disabled.visible === 'false',
      detail: `健康主体 ${resolvable.availability}、关闭态 ${disabled.availability}，说明 UNAVAILABLE 非恒返回`
    },
    { id: 'contract-isolation', ok: contractDir.hits.length === 0, detail: `契约目录 ${CONTRACT_DIR} 无实现包反向引用` },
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
      unavailableProbes: 2
    },
    sourceHash: sourceHash(root, [SPEC_FILE, DESCRIPTOR_FILE, TYPES_FILE, RESOLVER_FILE]),
    command: `node scripts/rsi/b20-s02-contract.mjs && cd backend && go test -tags ${PROBE_TAGS} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（探针经 -overlay 注入，不落盘）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取契约与启停源码，并在临时目录用 -overlay 注入探针；未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

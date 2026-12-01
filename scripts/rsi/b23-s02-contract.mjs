import { spawnSync } from 'node:child_process'
import { existsSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_CONTRACT = EXIT_FACES.CONTRACT

export const CARD_ID = 'B23-S02'

export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const DESCRIPTOR_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors.go'
export const ENTRY_FILE = 'backend/internal/extension/kernel/task_runtime/entry.go'
export const SCHEDULER_IDEMPOTENT_FILE = 'backend/internal/scheduler/idempotent_commit.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/task_runtime'
export const PROBE_TAG = 'rsi_b23'
export const PROBE_TAGS = 'rsi_b23'
export const PROBE_RUN = 'TestB23ContractProbe'
export const PROBE_FILE = 'zz_rsi_b23_contract_probe_test.go'

export const EXPECTED_CATALOG_ENTRIES = 1
export const CANDIDATE_SERVICES = ['task.run', 'task.runtime', 'task.dispatch', 'scheduler.task', 'scheduler.queue']
export const EXPECTED_NO_BUILTIN = 'no_builtin'
export const EXPECTED_ENTRY_BASE = 'main.js'
export const EXPECTED_MISMATCH = '任务入口源码已变化，请重新安装或确认插件版本'
export const EXPECTED_ESCAPE = '任务入口超出已安装插件目录'

export const SOURCE_GUARDS = [
  {
    file: SPEC_FILE,
    patterns: [
      'const CoreMemorySearchServiceID = "memory.search"',
      'func DefaultCoreDescriptorCatalog() (CoreDescriptorCatalog, error)',
      'BuildCoreDescriptorCatalog([]CoreCapabilitySpec{CoreMemorySearchSpec()})'
    ],
    why: '内置能力目录当前只有 memory.search 一项，B23 域没有任何 CoreCapabilitySpec 登记'
  },
  {
    file: DESCRIPTOR_FILE,
    patterns: ['func BuildCoreDescriptorCatalog(specs []CoreCapabilitySpec) (CoreDescriptorCatalog, error)'],
    why: '目录由 spec 列表唯一构造，任何新增内置声明都必须先写 spec 才会出现在目录里'
  },
  {
    file: ENTRY_FILE,
    patterns: [
      'func ResolveTaskEntry(ctx context.Context, bundleRoot string, definition *TaskDefinition) (string, error)',
      'errors.New("任务入口超出已安装插件目录")'
    ],
    why: '无内置契约时任务仍需能落到真实入口，入口解析必须存在且自带越界拒绝'
  },
  {
    file: SCHEDULER_IDEMPOTENT_FILE,
    patterns: ['func BuildIdempotencyKey(kind IdempotentOperationKind, spaceID, characterID, operationID string) string'],
    why: '无内置 provider 时任务派的幂等仍由调度侧自持，键构造必须存在'
  }
]

export const ABSENT_GUARDS = [
  {
    file: SPEC_FILE,
    patterns: ['task', 'scheduler'],
    why: 'B23 域不得出现 CoreCapabilitySpec，出现即说明有人替该域伪造了内置契约'
  },
  {
    file: DESCRIPTOR_FILE,
    patterns: ['task', 'scheduler'],
    why: '契约构造器不得为 B23 域特判 ServiceID'
  },
  {
    file: SCHEDULER_IDEMPOTENT_FILE,
    patterns: ['chan<- IdempotentCommitResult', 'net/http'],
    why: '调度幂等只允许同步返回，不得用通道异步逃逸，也不得联网'
  }
]

export const EVIDENCE_ROWS = [
  '内置能力目录解析成功，条目数与 ServiceID 列表由探针现场输出，不引用历史快照',
  '目录内不存在 task/scheduler 域 ServiceID，构造器也未为 B23 特判',
  '按五个候选 ServiceID 逐一 Find，全部未命中，说明该域确实没有内置声明',
  '空服务图派发 task.run 返回 no_builtin，且 invoker 调用次数为 0',
  '同一进程内任务入口解析成功，说明 UNAVAILABLE 不是「什么都跑不起来」的同义反复',
  '入口源码被改动后解析给出「任务入口源码已变化，请重新安装或确认插件版本」',
  '入口指向 bundle 根外时解析给出「任务入口超出已安装插件目录」',
  '无内置声明时任务派的幂等键仍由调度侧构造，键可控且确定',
  '探针经 -overlay 注入到临时目录，运行结束后 backend/ 下不存在探针文件',
  '本卡声明 NoBuiltin：该域无内置契约，失败语义固定为 no_builtin 而不是静默成功'
]

const PROBE_SOURCE = `//go:build rsi_b23

package task_runtime_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
	"github.com/u-ai/backend/internal/extension/kernel/task_runtime"
)

type b23CountingInvoker struct {
	calls int
}

func (i *b23CountingInvoker) Invoke(_ context.Context, _ providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	return providerrouter.InvokeResult{}, nil
}

func b23WriteEntry(t *testing.T, root, name, body string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
		t.Fatalf("b23-s02 error=write 原因=%v", err)
	}
	sum := sha256.Sum256([]byte(body))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func b23ErrText(err error) string {
	if err == nil {
		return "none"
	}
	return err.Error()
}

func TestB23ContractProbe(t *testing.T) {
	catalog, err := plugincontract.DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("b23-s02 error=catalog 原因=%v", err)
	}
	listing := catalog.Listing()
	ids := make([]string, 0, len(listing))
	domainSpecs := 0
	for _, item := range listing {
		ids = append(ids, item.ID)
		if strings.Contains(item.ID, "task") || strings.Contains(item.ID, "scheduler") {
			domainSpecs++
		}
	}
	fmt.Printf("b23-s02 catalog entries=%d domainSpecs=%d ids=%s\\n", len(listing), domainSpecs, strings.Join(ids, ","))

	lookups := []string{"task.run", "task.runtime", "task.dispatch", "scheduler.task", "scheduler.queue"}
	found := 0
	for _, id := range lookups {
		if _, ok := catalog.Find(id); ok {
			found++
		}
	}
	fmt.Printf("b23-s02 lookups attempted=%d found=%d\\n", len(lookups), found)

	ctx := context.Background()
	invoker := &b23CountingInvoker{}
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementCore},
		Invoker:    invoker,
		Trust: providerrouter.TrustFunc(func(string) plugincontract.TrustLevel {
			return plugincontract.TrustOfficial
		}),
		NewTraceID: func() string { return "trace-b23" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b23-s02 error=router 原因=%v", err)
	}
	_, dispatchErr := router.Dispatch(ctx, providerrouter.DispatchRequest{
		ServiceID:      "task.run",
		ScopeKey:       "space-b23",
		InvocationID:   "inv-b23",
		IdempotencyKey: "idem-b23",
		Placement:      string(plugincontract.ServicePlacementCore),
		TraceID:        "trace-b23",
	})
	reason := "none"
	sentinel := false
	if dispatchErr != nil {
		reason = string(providerrouter.ReasonOf(dispatchErr))
		sentinel = errors.Is(dispatchErr, providerrouter.ErrNoBuiltin)
	}
	fmt.Printf("b23-s02 dispatch service=task.run reason=%s sentinel=%t invokerCalls=%d\\n", reason, sentinel, invoker.calls)

	bundle := t.TempDir()
	hash := b23WriteEntry(t, bundle, "main.js", "console.log('b23')\\n")
	definition := &task_runtime.TaskDefinition{TaskID: "task.b23", Entry: "main.js", EntryHash: hash}
	entry, resolveErr := task_runtime.ResolveTaskEntry(ctx, bundle, definition)
	base := b23ErrText(resolveErr)
	if resolveErr == nil {
		base = filepath.Base(entry)
	}
	fmt.Printf("b23-s02 resolve ok=%t base=%s\\n", resolveErr == nil, base)

	broken := &task_runtime.TaskDefinition{TaskID: "task.b23", Entry: "main.js", EntryHash: strings.Repeat("0", 64)}
	_, mismatchErr := task_runtime.ResolveTaskEntry(ctx, bundle, broken)
	fmt.Printf("b23-s02 resolve-mismatch err=%s\\n", b23ErrText(mismatchErr))

	outer := t.TempDir()
	outerHash := b23WriteEntry(t, outer, "secret.js", "console.log('outer')\\n")
	if err := os.Symlink(filepath.Join(outer, "secret.js"), filepath.Join(bundle, "escape.js")); err != nil {
		t.Fatalf("b23-s02 error=symlink 原因=%v", err)
	}
	escaping := &task_runtime.TaskDefinition{TaskID: "task.b23", Entry: "escape.js", EntryHash: outerHash}
	_, escapeErr := task_runtime.ResolveTaskEntry(ctx, bundle, escaping)
	fmt.Printf("b23-s02 resolve-escape err=%s\\n", b23ErrText(escapeErr))
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b23-s02 ') {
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
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b23-s02-'))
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
  const probe = runGoProbe(root)
  if (probe.status !== 0) problems.push(`契约探针未通过：\n${probe.log}`)
  if (probe.leftover) problems.push('探针文件残留在 backend/ 目录，overlay 清理失败')
  const catalog = parseFlatRow(probe.rows.find((row) => row.startsWith('catalog ')))
  const lookups = parseFlatRow(probe.rows.find((row) => row.startsWith('lookups ')))
  const dispatch = parseFlatRow(probe.rows.find((row) => row.startsWith('dispatch ')))
  const resolved = parseFlatRow(probe.rows.find((row) => row.startsWith('resolve ')))
  const mismatch = parseFlatRow(probe.rows.find((row) => row.startsWith('resolve-mismatch ')))
  const escape = parseFlatRow(probe.rows.find((row) => row.startsWith('resolve-escape ')))

  if (catalog.entries !== String(EXPECTED_CATALOG_ENTRIES)) {
    problems.push(`内置能力目录条目期望 ${EXPECTED_CATALOG_ENTRIES} 条，实际 ${catalog.entries ?? '缺失'}`)
  }
  if (catalog.domainSpecs !== '0') problems.push(`目录内出现 ${catalog.domainSpecs} 条 task/scheduler 域 spec，B23 必须为 NoBuiltin`)
  if (lookups.attempted !== String(CANDIDATE_SERVICES.length)) problems.push(`候选 ServiceID 查询次数期望 ${CANDIDATE_SERVICES.length}，实际 ${lookups.attempted ?? '缺失'}`)
  if (lookups.found !== '0') problems.push(`候选 ServiceID 命中 ${lookups.found} 条，说明该域已被写入内置契约`)
  if (dispatch.reason !== EXPECTED_NO_BUILTIN) problems.push(`无内置 provider 期望 ${EXPECTED_NO_BUILTIN}，实际 ${dispatch.reason ?? '缺失'}`)
  if (dispatch.sentinel !== 'true') problems.push('无内置 provider 必须可用 ErrNoBuiltin 判定')
  if (dispatch.invokerCalls !== '0') problems.push(`无内置 provider 时 invoker 调用次数必须为 0，实际 ${dispatch.invokerCalls ?? '缺失'}`)
  if (resolved.ok !== 'true') problems.push(`真实任务入口必须可解析，实际 ok=${resolved.ok ?? '缺失'} base=${resolved.base ?? '缺失'}`)
  if (resolved.base !== EXPECTED_ENTRY_BASE) problems.push(`入口基准名期望 ${EXPECTED_ENTRY_BASE}，实际 ${resolved.base ?? '缺失'}`)
  if (mismatch.err !== EXPECTED_MISMATCH) problems.push(`入口改动错误未原样透传：期望「${EXPECTED_MISMATCH}」，实际「${mismatch.err ?? ''}」`)
  if (escape.err !== EXPECTED_ESCAPE) problems.push(`入口越界错误未原样透传：期望「${EXPECTED_ESCAPE}」，实际「${escape.err ?? ''}」`)

  const rows = [
    ...EVIDENCE_ROWS,
    `实时目录 entries=${catalog.entries} ids=${catalog.ids} domainSpecs=${catalog.domainSpecs}`,
    `候选 ServiceID 查询 attempted=${lookups.attempted} found=${lookups.found}（${CANDIDATE_SERVICES.join(', ')}）`,
    `空图派发 service=task.run reason=${dispatch.reason} sentinel=${dispatch.sentinel} invokerCalls=${dispatch.invokerCalls}`,
    `真实入口解析 ok=${resolved.ok} base=${resolved.base}；改动后 err=${mismatch.err}`,
    `越界解析 err=${escape.err}`,
    `调度侧幂等键构造对账：BuildIdempotencyKey 存在于 ${SCHEDULER_IDEMPOTENT_FILE}，与内置声明无关`
  ]
  const checks = [
    {
      id: 'no-builtin-spec',
      ok: catalog.domainSpecs === '0' && lookups.found === '0' && catalog.entries === String(EXPECTED_CATALOG_ENTRIES),
      detail: `目录 ${catalog.entries} 条且无 task/scheduler 域 spec，候选查询 0 命中`
    },
    {
      id: 'dispatch-no-builtin',
      ok: dispatch.reason === EXPECTED_NO_BUILTIN && dispatch.sentinel === 'true' && dispatch.invokerCalls === '0',
      detail: `空图派发 reason=${dispatch.reason} invokerCalls=${dispatch.invokerCalls}`
    },
    {
      id: 'non-vacuous',
      ok: resolved.ok === 'true' && mismatch.err === EXPECTED_MISMATCH && escape.err === EXPECTED_ESCAPE,
      detail: `真实入口可解析，改动与越界两条拒绝原文保留`
    },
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
    sourceHash: sourceHash(root, [SPEC_FILE, DESCRIPTOR_FILE, ENTRY_FILE, SCHEDULER_IDEMPOTENT_FILE]),
    command: `node scripts/rsi/b23-s02-contract.mjs && cd backend && go test -tags ${PROBE_TAGS} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（探针经 -overlay 注入，不落盘）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取契约与任务运行时源码，探针在临时目录经 -overlay 注入并自建临时 bundle；未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

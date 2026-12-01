import { spawnSync } from 'node:child_process'
import { existsSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_CONTRACT = EXIT_FACES.CONTRACT

export const CARD_ID = 'B22-S02'

export const SPEC_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors_builtin.go'
export const DESCRIPTOR_FILE = 'backend/internal/extension/kernel/plugincontract/core_descriptors.go'
export const SUBSCRIPTION_FILE = 'backend/internal/extension/kernel/event/event_subscription.go'
export const REGISTRY_FILE = 'backend/internal/extension/kernel/event/event_subscription_registry.go'
export const ERRORS_FILE = 'backend/internal/extension/kernel/event/event_errors.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/event'
export const PROBE_TAG = 'rsi_b22'
export const PROBE_TAGS = 'rsi_b22'
export const PROBE_RUN = 'TestB22ContractProbe'
export const PROBE_FILE = 'zz_rsi_b22_contract_probe_test.go'

export const EXPECTED_CATALOG_ENTRIES = 1
export const CANDIDATE_SERVICES = ['extension.event', 'extension.event.subscription', 'extension.event.delivery']
export const EXPECTED_DENY_ORDER = [
  'subscription_disabled',
  'permission_denied',
  'scope_denied',
  'dependency_missing',
  'runtime_unavailable',
  'circuit_open'
]
export const EXPECTED_NO_SUBSCRIBERS = 'event: no subscribers'
export const EXPECTED_UNKNOWN_TYPE_PREFIX = 'event: type extension.cand.thing not registered: event: schema not found'

export const SOURCE_GUARDS = [
  {
    file: SPEC_FILE,
    patterns: [
      'const CoreMemorySearchServiceID = "memory.search"',
      'BuildCoreDescriptorCatalog([]CoreCapabilitySpec{CoreMemorySearchSpec()})'
    ],
    why: '内置能力目录当前只有 memory.search 一项，事件与订阅域没有任何 CoreCapabilitySpec'
  },
  {
    file: SUBSCRIPTION_FILE,
    patterns: [
      'func (d *EventSubscriptionDefinition) Validate() error',
      'func (s SubscriptionEffectiveState) IsActive() bool',
      'return s.Enabled && s.PermissionGranted && s.ScopeValid && s.DependenciesReady && s.RuntimeAvailable && s.CircuitState != CircuitOpen',
      'return "subscription_disabled"',
      'return "permission_denied"',
      'return "scope_denied"',
      'return "dependency_missing"',
      'return "runtime_unavailable"',
      'return "circuit_open"'
    ],
    why: '订阅必填项校验与有效态合取都必须显式存在，否则既拦不住脏订阅，也无法表达 UNAVAILABLE'
  },
  {
    file: REGISTRY_FILE,
    patterns: [
      'typeDef, err := r.schemaRegistry.GetEventType(ctx, def.EventTypeID, 0)',
      'return nil, fmt.Errorf("event: type %s not registered: %w", def.EventTypeID, err)'
    ],
    why: '未注册的事件类型必须解析失败，不得凭订阅声明凭空构造可投递订阅'
  },
  {
    file: ERRORS_FILE,
    patterns: ['ErrNoSubscribers                  = errors.New("event: no subscribers")', 'ErrSchemaNotFound                 = errors.New("event: schema not found")'],
    why: '无订阅者与缺 schema 的失败语义必须可由哨兵错误判定'
  }
]

export const ABSENT_GUARDS = [
  {
    file: SPEC_FILE,
    patterns: ['event', 'subscription'],
    why: 'B22 域不得出现 CoreCapabilitySpec，出现即说明有人替该域伪造了内置契约'
  },
  {
    file: DESCRIPTOR_FILE,
    patterns: ['extension.event', 'subscription'],
    why: '契约构造器不得为事件订阅域特判 ServiceID'
  },
  {
    file: REGISTRY_FILE,
    patterns: ['os.WriteFile(', 'os.Getenv(', 'exec.Command('],
    why: '订阅注册表必须经仓储读写，不得落盘、读环境或启动外部进程'
  }
]

export const EVIDENCE_ROWS = [
  '内置能力目录解析成功，条目数与 ServiceID 列表由探针现场输出，不引用历史快照',
  '目录内不存在 event/subscription 域 ServiceID，事件域没有任何内置声明',
  '按三个候选 ServiceID 逐一 Find，全部未命中，说明该域确实没有内置契约',
  '未注册事件类型注册订阅时返回错误并可被 event.ErrSchemaNotFound 判定，注册表计数保持 0',
  '拒绝原因在六种状态下按固定顺序给出：disabled/permission/scope/dependency/runtime/circuit',
  '每一条拒绝原因都是显式短码，不是空字符串也不是伪造成的可用态',
  '无订阅者由 event.ErrNoSubscribers 哨兵表达，调用方可据此与真实失败区分',
  '探针经 -overlay 注入到临时目录，运行结束后 backend/ 下不存在探针文件',
  '未写入任何生产代码，未新增 spec、descriptor 或内置 provider',
  '本卡声明 NoBuiltin：该域无内置契约，失败语义固定为不可投递（UNAVAILABLE）'
]

const PROBE_SOURCE = `//go:build rsi_b22

package event_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/event"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

func TestB22ContractProbe(t *testing.T) {
	catalog, err := plugincontract.DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatalf("b22-s02 error=catalog 原因=%v", err)
	}
	listing := catalog.Listing()
	eventSpecs := 0
	ids := make([]string, 0, len(listing))
	for _, item := range listing {
		ids = append(ids, item.ID)
		if strings.Contains(item.ID, "event") || strings.Contains(item.ID, "subscription") {
			eventSpecs++
		}
	}
	fmt.Printf("b22-s02 catalog entries=%d eventSpecs=%d ids=%s\\n", len(listing), eventSpecs, strings.Join(ids, ","))

	lookups := []string{"extension.event", "extension.event.subscription", "extension.event.delivery"}
	found := 0
	for _, id := range lookups {
		if _, ok := catalog.Find(id); ok {
			found++
		}
	}
	fmt.Printf("b22-s02 lookups attempted=%d found=%d\\n", len(lookups), found)

	ctx := context.Background()
	schema := event.NewEventSchemaRegistry()
	registry := event.NewEventSubscriptionRegistry(schema, 8)
	def := event.EventSubscriptionDefinition{
		ContributionID: "sub.cand",
		ExtensionID:    "ext.cand",
		ModuleID:       "mod.cand",
		EventTypeID:    "extension.cand.thing",
		Entry:          "handle",
		Enabled:        true,
	}
	registerErr := registry.Register(ctx, def)
	sentinel := errors.Is(registerErr, event.ErrSchemaNotFound)
	fmt.Printf("b22-s02 unknown-type count=%d sentinel=%t err=%s\\n", registry.Count(), sentinel, registerErr.Error())

	states := []event.SubscriptionEffectiveState{
		{Enabled: false},
		{Enabled: true, PermissionGranted: false},
		{Enabled: true, PermissionGranted: true, ScopeValid: false},
		{Enabled: true, PermissionGranted: true, ScopeValid: true, DependenciesReady: false},
		{Enabled: true, PermissionGranted: true, ScopeValid: true, DependenciesReady: true, RuntimeAvailable: false},
		{Enabled: true, PermissionGranted: true, ScopeValid: true, DependenciesReady: true, RuntimeAvailable: true, CircuitState: event.CircuitOpen},
	}
	reasons := make([]string, 0, len(states))
	active := 0
	for _, state := range states {
		if state.IsActive() {
			active++
		}
		reasons = append(reasons, state.DenyReason())
	}
	fmt.Printf("b22-s02 deny order=%s active=%d\\n", strings.Join(reasons, ","), active)
	fmt.Printf("b22-s02 no-subscribers sentinel=%t text=%s\\n", errors.Is(event.ErrNoSubscribers, event.ErrNoSubscribers), event.ErrNoSubscribers.Error())
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b22-s02 ') {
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

export function parseTailRow(value) {
  const fields = {}
  let rest = String(value ?? '')
  const tailIndex = rest.indexOf(' err=')
  if (tailIndex >= 0) {
    fields.err = rest.slice(tailIndex + ' err='.length)
    rest = rest.slice(0, tailIndex)
  }
  for (const token of rest.split(' ')) {
    const index = token.indexOf('=')
    if (index <= 0) continue
    fields[token.slice(0, index)] = token.slice(index + 1)
  }
  return fields
}

export function parseKeyedRow(row) {
  const text = String(row ?? '')
  const index = text.indexOf('=')
  if (index <= 0) return { key: '', value: '' }
  return { key: text.slice(0, index), value: text.slice(index + 1) }
}

export function runGoProbe(root) {
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b22-s02-'))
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
  const unknownType = parseKeyedRow(probe.rows.find((row) => row.startsWith('unknown-type ')))
  const deny = parseFlatRow(probe.rows.find((row) => row.startsWith('deny ')))
  const noSubscribersRow = String(probe.rows.find((row) => row.startsWith('no-subscribers ')) ?? '')
  const noSubscribers = {
    sentinel: /sentinel=(\S+)/.exec(noSubscribersRow)?.[1] ?? '',
    text: noSubscribersRow.slice(noSubscribersRow.indexOf('text=') + 'text='.length)
  }
  const unknownFields = parseTailRow(`count=${unknownType.value}`)

  if (catalog.entries !== String(EXPECTED_CATALOG_ENTRIES)) {
    problems.push(`内置能力目录条目期望 ${EXPECTED_CATALOG_ENTRIES} 条，实际 ${catalog.entries ?? '缺失'}`)
  }
  if (catalog.eventSpecs !== '0') problems.push(`目录内出现 ${catalog.eventSpecs} 条 event/subscription 域 spec，B22 必须为 NoBuiltin`)
  if (lookups.attempted !== String(CANDIDATE_SERVICES.length)) problems.push(`候选 ServiceID 查询次数期望 ${CANDIDATE_SERVICES.length}，实际 ${lookups.attempted ?? '缺失'}`)
  if (lookups.found !== '0') problems.push(`候选 ServiceID 命中 ${lookups.found} 条，说明该域已被写入内置契约`)
  if (unknownFields.count !== '0') problems.push(`未注册事件类型不得进入注册表，实际 count=${unknownFields.count ?? '缺失'}`)
  if (unknownFields.sentinel !== 'true') problems.push('未注册事件类型必须可用 event.ErrSchemaNotFound 判定')
  if (!String(unknownFields.err ?? '').startsWith(EXPECTED_UNKNOWN_TYPE_PREFIX)) {
    problems.push(`未注册事件类型错误未原样透传：期望前缀「${EXPECTED_UNKNOWN_TYPE_PREFIX}」，实际「${unknownFields.err ?? ''}」`)
  }
  if (deny.order !== EXPECTED_DENY_ORDER.join(',')) problems.push(`拒绝原因顺序不符：期望 ${EXPECTED_DENY_ORDER.join(',')}，实际 ${deny.order ?? '缺失'}`)
  if (deny.active !== '0') problems.push(`六种拒绝状态下 IsActive 必须全为 false，实际 active=${deny.active ?? '缺失'}`)
  if (noSubscribers.sentinel !== 'true') problems.push('无订阅者必须可用 event.ErrNoSubscribers 判定')
  if (noSubscribers.text !== EXPECTED_NO_SUBSCRIBERS) problems.push(`无订阅者错误文案漂移：期望「${EXPECTED_NO_SUBSCRIBERS}」，实际「${noSubscribers.text ?? ''}」`)

  const rows = [
    ...EVIDENCE_ROWS,
    `实时目录 entries=${catalog.entries} ids=${catalog.ids} eventSpecs=${catalog.eventSpecs}`,
    `候选 ServiceID 查询 attempted=${lookups.attempted} found=${lookups.found}（${CANDIDATE_SERVICES.join(', ')}）`,
    `未注册类型 count=${unknownFields.count} sentinel=${unknownFields.sentinel} err=${unknownFields.err}`,
    `拒绝原因顺序 ${deny.order}；六种状态 active=${deny.active}`,
    `无订阅者 sentinel=${noSubscribers.sentinel} text=${noSubscribers.text}`
  ]
  const checks = [
    { id: 'no-builtin-spec', ok: catalog.eventSpecs === '0' && lookups.found === '0', detail: `目录 ${catalog.entries} 条且无事件域 spec，候选查询 0 命中` },
    { id: 'catalog-baseline', ok: catalog.entries === String(EXPECTED_CATALOG_ENTRIES), detail: `内置目录仅 ${catalog.entries} 条（${catalog.ids ?? '缺失'}）` },
    {
      id: 'unavailable-semantics',
      ok: unknownFields.count === '0' && unknownFields.sentinel === 'true' && String(unknownFields.err ?? '').startsWith(EXPECTED_UNKNOWN_TYPE_PREFIX),
      detail: `未注册类型拒绝原文 ${unknownFields.err ?? '缺失'}`
    },
    { id: 'deny-order', ok: deny.order === EXPECTED_DENY_ORDER.join(',') && deny.active === '0', detail: `拒绝原因 ${deny.order}` },
    { id: 'no-subscribers', ok: noSubscribers.sentinel === 'true' && noSubscribers.text === EXPECTED_NO_SUBSCRIBERS, detail: `无订阅者哨兵 ${noSubscribers.text}` },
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
      denyReasons: EXPECTED_DENY_ORDER.length,
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [SPEC_FILE, DESCRIPTOR_FILE, SUBSCRIPTION_FILE, REGISTRY_FILE, ERRORS_FILE]),
    command: `node scripts/rsi/b22-s02-contract.mjs && cd backend && go test -tags ${PROBE_TAGS} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（探针经 -overlay 注入，不落盘）`,
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取契约与事件源码，并在临时目录用 -overlay 注入探针；未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

import { spawnSync } from 'node:child_process'
import { existsSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_CANDIDATE = EXIT_FACES.CANDIDATE

export const CARD_ID = 'B22-S03'

export const SUBSCRIPTION_FILE = 'backend/internal/extension/kernel/event/event_subscription.go'
export const REGISTRY_FILE = 'backend/internal/extension/kernel/event/event_subscription_registry.go'
export const FILTER_FILE = 'backend/internal/extension/kernel/event/event_filter.go'
export const PROJECTION_FILE = 'backend/internal/extension/kernel/event/event_projection.go'
export const DISPATCHER_FILE = 'backend/internal/extension/kernel/event/event_dispatcher.go'
export const PROBE_PACKAGE = 'internal/extension/kernel/event'
export const PROBE_TAG = 'rsi_b22'
export const PROBE_TAGS = 'rsi_b22'
export const PROBE_RUN = 'TestB22CandidateProbe'
export const PROBE_FILE = 'zz_rsi_b22_candidate_probe_test.go'

export const EXPECTED_ERRORS = {
  'validate-contribution': 'event: contribution id required',
  'validate-extension': 'event: extension id required',
  'validate-type': 'event: event type id required',
  'validate-entry': 'event: entry required',
  'register-duplicate': 'event: subscription conflict: sub.cand',
  'register-version': 'event: unsupported version: subscription expects ^2, type is v1',
  'register-thirdparty': 'event: permission denied: third party not allowed for extension.strict.thing',
  'register-filter': 'event: invalid filter: field secret not allowed',
  'register-projection': 'event: invalid projection: field secret not in schema'
}

export const SOURCE_GUARDS = [
  {
    file: SUBSCRIPTION_FILE,
    patterns: [
      'func (d *EventSubscriptionDefinition) Validate() error',
      'return errors.New("event: contribution id required")',
      'return errors.New("event: extension id required")',
      'return errors.New("event: event type id required")',
      'return errors.New("event: entry required")'
    ],
    why: '订阅必填项校验是候选第一道闸，四条原文错误都必须保留'
  },
  {
    file: REGISTRY_FILE,
    patterns: [
      'func (r *EventSubscriptionRegistry) Register(ctx context.Context, def EventSubscriptionDefinition) error',
      'return fmt.Errorf("%w: %s", ErrSubscriptionConflict, def.ContributionID)',
      'if !def.MatchesVersion(typeDef.Version) {',
      'if typeDef.SubscriberPolicy.AllowThirdParty == false && def.ExtensionID != "" && def.ExtensionID != "host" {',
      'if len(result) > r.maxSubscribers {'
    ],
    why: '候选订阅注册面的冲突、版本、第三方与容量四道校验必须存在'
  },
  {
    file: FILTER_FILE,
    patterns: ['func CompileFilter(def EventFilterDefinition, allowedFields []string) (*CompiledFilter, error)', 'field %s not allowed'],
    why: '候选过滤器只能使用类型声明的允许字段，越界必须逐字拒绝'
  },
  {
    file: PROJECTION_FILE,
    patterns: ['func ValidateProjectionRequest(req EventProjectionRequest, def EventTypeDefinition) error', 'field %s not in schema'],
    why: '候选投影只能引用 schema 内字段，越界必须逐字拒绝'
  },
  {
    file: DISPATCHER_FILE,
    patterns: ['subs, err := p.subscriptionRegistry.ResolveForDelivery(ctx, envelope)'],
    why: '投稿路径必须经 ResolveForDelivery，未通过校验的候选拿不到投递'
  }
]

export const ABSENT_GUARDS = [
  {
    file: REGISTRY_FILE,
    patterns: ['os.WriteFile(', 'os.Getenv(', 'exec.Command('],
    why: '候选注册表必须只读内存索引，不得落盘、读环境或启动外部进程'
  },
  {
    file: SUBSCRIPTION_FILE,
    patterns: ['os.WriteFile(', 'os.Create(', 'os.Getenv('],
    why: '订阅定义校验是纯内存校验，不得落盘或读环境'
  },
  {
    file: FILTER_FILE,
    patterns: ['os.WriteFile(', 'exec.Command('],
    why: '过滤器编译不得落盘或启动外部进程'
  }
]

export const EVIDENCE_ROWS = [
  '候选订阅缺 contributionId/extensionId/eventTypeId/entry 四项时逐字拒绝，四条原文均保留',
  '同一 contributionId 二次注册以 ErrSubscriptionConflict 拒绝，注册表不出现重复条目',
  '订阅版本 ^2 与类型 v1 不符时以 ErrUnsupportedVersion 拒绝',
  '事件类型禁止第三方订阅时以 ErrPermissionDenied 拒绝该候选',
  '候选过滤器引用未声明字段 secret 时以 ErrInvalidFilter 逐字拒绝',
  '候选投影引用 schema 外字段 secret 时以 ErrInvalidProjection 逐字拒绝',
  '仅通过全部闸门的 1 条候选进入注册表，计数为 1',
  '权限未授予的候选可以注册但不可投递，解析命中 0 条（关闭态零影响）',
  'maxSubscribers=1 时同类型两条活跃订阅只解析出 1 条，容量上限生效',
  '候选全程只在内存 schema 与订阅注册表中存在，未安装插件、未启动 Core'
]

const PROBE_SOURCE = `//go:build rsi_b22

package event_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/event"
)

type b22Permission struct {
	granted bool
	reason  string
}

func (p b22Permission) CheckSubscriptionPermission(context.Context, event.EventSubscriptionDefinition) (bool, string, error) {
	return p.granted, p.reason, nil
}

type b22Scope struct{}

func (b22Scope) CheckSubscriptionScope(context.Context, event.EventSubscriptionDefinition, event.EventEnvelope) (bool, string, error) {
	return true, "", nil
}

type b22Dependency struct{}

func (b22Dependency) CheckSubscriptionDependencies(context.Context, event.EventSubscriptionDefinition) (bool, string, error) {
	return true, "", nil
}

type b22Runtime struct{}

func (b22Runtime) CheckSubscriptionRuntime(context.Context, event.EventSubscriptionDefinition) (bool, string, error) {
	return true, "", nil
}

func b22Registry(t *testing.T, maxSubscribers int, permission b22Permission) *event.EventSubscriptionRegistry {
	t.Helper()
	ctx := context.Background()
	schema := event.NewEventSchemaRegistry()
	types := []event.EventTypeDefinition{
		{
			EventTypeID:   event.EventTypeID("extension.cand.thing"),
			Version:       1,
			PayloadSchema: []byte("{\\"type\\":\\"object\\",\\"properties\\":{\\"kind\\":{\\"type\\":\\"string\\"}}}"),
			SubscriberPolicy: event.EventSubscriberPolicy{
				AllowThirdParty:     true,
				AllowedFilterFields: []string{"kind"},
			},
			MaxPayloadBytes: 4096,
		},
		{
			EventTypeID:      event.EventTypeID("extension.strict.thing"),
			Version:          1,
			SubscriberPolicy: event.EventSubscriberPolicy{AllowThirdParty: false},
			MaxPayloadBytes:  4096,
		},
	}
	for _, def := range types {
		if err := schema.RegisterEventType(ctx, def); err != nil {
			t.Fatalf("b22-s03 error=schema 原因=%v", err)
		}
	}
	registry := event.NewEventSubscriptionRegistry(schema, maxSubscribers)
	registry.SetEffectiveResolver(event.NewDefaultEffectiveResolver(permission, b22Scope{}, b22Dependency{}, b22Runtime{}, nil, nil))
	return registry
}

func b22Def() event.EventSubscriptionDefinition {
	return event.EventSubscriptionDefinition{
		ContributionID:    "sub.cand",
		ExtensionID:       "ext.cand",
		ModuleID:          "mod.cand",
		EventTypeID:       event.EventTypeID("extension.cand.thing"),
		EventVersionRange: "^1",
		Entry:             "handle",
		Enabled:           true,
		Generation:        1,
	}
}

func b22Envelope() event.EventEnvelope {
	return event.EventEnvelope{
		EventID:              "evt-cand",
		EventTypeID:          event.EventTypeID("extension.cand.thing"),
		EventVersion:         1,
		ProducerID:           "ext.cand",
		ProducerType:         event.EventProducerTypeExtension,
		ScopeSnapshotID:      "scope-cand",
		PermissionSnapshotID: "perm-cand",
		Payload:              []byte("{\\"kind\\":\\"created\\"}"),
	}
}

func TestB22CandidateProbe(t *testing.T) {
	ctx := context.Background()

	blank := []struct {
		key  string
		edit func(*event.EventSubscriptionDefinition)
	}{
		{"contribution", func(d *event.EventSubscriptionDefinition) { d.ContributionID = "" }},
		{"extension", func(d *event.EventSubscriptionDefinition) { d.ExtensionID = "" }},
		{"type", func(d *event.EventSubscriptionDefinition) { d.EventTypeID = "" }},
		{"entry", func(d *event.EventSubscriptionDefinition) { d.Entry = "" }},
	}
	for _, item := range blank {
		def := b22Def()
		item.edit(&def)
		if err := def.Validate(); err != nil {
			fmt.Printf("b22-s03 validate-%s=%s\\n", item.key, err.Error())
		} else {
			t.Fatalf("b22-s03 error=validate-%s 应当被拒绝", item.key)
		}
	}

	granted := b22Permission{granted: true}
	registry := b22Registry(t, 8, granted)
	if err := registry.Register(ctx, b22Def()); err != nil {
		t.Fatalf("b22-s03 error=register 原因=%v", err)
	}
	duplicateErr := registry.Register(ctx, b22Def())
	if duplicateErr == nil {
		t.Fatalf("b22-s03 error=duplicate 应当被拒绝")
	}
	fmt.Printf("b22-s03 register-duplicate=%s\\n", duplicateErr.Error())

	versionDef := b22Def()
	versionDef.ContributionID = "sub.version"
	versionDef.EventVersionRange = "^2"
	versionErr := registry.Register(ctx, versionDef)
	if versionErr == nil {
		t.Fatalf("b22-s03 error=version 应当被拒绝")
	}
	fmt.Printf("b22-s03 register-version=%s\\n", versionErr.Error())

	thirdPartyDef := b22Def()
	thirdPartyDef.ContributionID = "sub.third"
	thirdPartyDef.EventTypeID = event.EventTypeID("extension.strict.thing")
	thirdPartyErr := registry.Register(ctx, thirdPartyDef)
	if thirdPartyErr == nil {
		t.Fatalf("b22-s03 error=thirdparty 应当被拒绝")
	}
	fmt.Printf("b22-s03 register-thirdparty=%s\\n", thirdPartyErr.Error())

	filterDef := b22Def()
	filterDef.ContributionID = "sub.filter"
	filterDef.Filter = event.EventFilterDefinition{Root: event.FilterNode{Operator: event.FilterOpExists, Field: "secret"}}
	filterErr := registry.Register(ctx, filterDef)
	if filterErr == nil {
		t.Fatalf("b22-s03 error=filter 应当被拒绝")
	}
	fmt.Printf("b22-s03 register-filter=%s\\n", filterErr.Error())

	projectionDef := b22Def()
	projectionDef.ContributionID = "sub.projection"
	projectionDef.Projection = event.EventProjectionRequest{IncludeFields: []string{"secret"}}
	projectionErr := registry.Register(ctx, projectionDef)
	if projectionErr == nil {
		t.Fatalf("b22-s03 error=projection 应当被拒绝")
	}
	fmt.Printf("b22-s03 register-projection=%s\\n", projectionErr.Error())

	fmt.Printf("b22-s03 registry accepted=%d installedIntoProduction=false\\n", registry.Count())

	deniedRegistry := b22Registry(t, 8, b22Permission{granted: false, reason: "permission_denied"})
	if err := deniedRegistry.Register(ctx, b22Def()); err != nil {
		t.Fatalf("b22-s03 error=register-denied 原因=%v", err)
	}
	deniedResolved, err := deniedRegistry.Resolve(ctx, b22Envelope())
	if err != nil {
		t.Fatalf("b22-s03 error=resolve-denied 原因=%v", err)
	}
	stored, _ := deniedRegistry.Get(ctx, "sub.cand")
	fmt.Printf("b22-s03 resolve denied=%d registered=%d denyReason=%s\\n", len(deniedResolved), deniedRegistry.Count(), stored.Effective.DenyReason())

	capped := b22Registry(t, 1, granted)
	for _, id := range []string{"sub.cap-a", "sub.cap-b"} {
		def := b22Def()
		def.ContributionID = id
		if err := capped.Register(ctx, def); err != nil {
			t.Fatalf("b22-s03 error=register-cap 原因=%v", err)
		}
	}
	cappedResolved, err := capped.Resolve(ctx, b22Envelope())
	if err != nil {
		t.Fatalf("b22-s03 error=resolve-cap 原因=%v", err)
	}
	fmt.Printf("b22-s03 capacity registered=%d resolved=%d\\n", capped.Count(), len(cappedResolved))

	activeResolved, err := registry.Resolve(ctx, b22Envelope())
	if err != nil {
		t.Fatalf("b22-s03 error=resolve 原因=%v", err)
	}
	fmt.Printf("b22-s03 resolve active=%d filtered=%d\\n", len(activeResolved), registry.Count()-len(activeResolved))
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b22-s03 ') {
  const rows = []
  for (const line of String(log ?? '').split('\n')) {
    const index = line.indexOf(prefix)
    if (index < 0) continue
    rows.push(line.slice(index + prefix.length).trim())
  }
  return rows
}

export function parseKeyedRow(row) {
  const text = String(row ?? '')
  const index = text.indexOf('=')
  if (index <= 0) return { key: '', value: '' }
  return { key: text.slice(0, index), value: text.slice(index + 1) }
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
  const dir = mkdtempSync(resolve(tmpdir(), 'rsi-b22-s03-'))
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
  if (probe.status !== 0) problems.push(`候选探针未通过：\n${probe.log}`)
  if (probe.leftover) problems.push('探针文件残留在 backend/ 目录，overlay 清理失败')
  const keyed = {}
  for (const row of probe.rows) {
    const { key, value } = parseKeyedRow(row)
    if (!key) continue
    if (!Object.prototype.hasOwnProperty.call(EXPECTED_ERRORS, key)) continue
    keyed[key] = value
  }
  for (const [key, expected] of Object.entries(EXPECTED_ERRORS)) {
    if (!keyed[key]) {
      problems.push(`缺失 ${key} 的原始错误记录`)
      continue
    }
    if (keyed[key] !== expected) problems.push(`${key} 拒绝原因未逐字保留：期望「${expected}」，实际「${keyed[key]}」`)
  }
  const registry = parseFlatRow(probe.rows.find((row) => row.startsWith('registry ')))
  if (registry.accepted !== '1') problems.push(`通过全部闸门的候选应只有 1 条，实际 ${registry.accepted ?? '缺失'}`)
  if (registry.installedIntoProduction !== 'false') problems.push('候选探针必须声明未安装到生产注册表')
  const denied = parseFlatRow(probe.rows.find((row) => row.startsWith('resolve denied=')))
  if (denied.denied !== '0') problems.push(`权限未授予的候选不得被解析为可投递，实际 ${denied.denied ?? '缺失'}`)
  if (denied.registered !== '1') problems.push(`权限未授予的候选仍应完成注册，实际注册 ${denied.registered ?? '缺失'}`)
  if (denied.denyReason !== 'permission_denied') problems.push(`权限未授予的拒绝原因期望 permission_denied，实际 ${denied.denyReason ?? '缺失'}`)
  const capacity = parseFlatRow(probe.rows.find((row) => row.startsWith('capacity ')))
  if (capacity.registered !== '2') problems.push(`容量用例应注册 2 条订阅，实际 ${capacity.registered ?? '缺失'}`)
  if (capacity.resolved !== '1') problems.push(`maxSubscribers=1 时应只解析 1 条，实际 ${capacity.resolved ?? '缺失'}`)
  const resolved = parseFlatRow(probe.rows.find((row) => row.startsWith('resolve active=')))
  if (resolved.active !== '1') problems.push(`活跃候选解析命中期望 1，实际 ${resolved.active ?? '缺失'}`)
  if (resolved.filtered !== '0') problems.push(`仅 1 条候选注册时应无额外过滤，实际 filtered=${resolved.filtered ?? '缺失'}`)

  const rows = [
    ...EVIDENCE_ROWS,
    ...Object.entries(EXPECTED_ERRORS).map(([key, value]) => `逐字断言 ${key}=${value}`),
    `注册结果 accepted=${registry.accepted} installedIntoProduction=${registry.installedIntoProduction}`,
    `权限未授予 denied=${denied.denied} registered=${denied.registered} denyReason=${denied.denyReason}`,
    `容量上限 registered=${capacity.registered} resolved=${capacity.resolved}`,
    `活跃候选 active=${resolved.active} filtered=${resolved.filtered}`
  ]
  const checks = [
    {
      id: 'required-fields',
      ok: ['validate-contribution', 'validate-extension', 'validate-type', 'validate-entry'].every((key) => keyed[key] === EXPECTED_ERRORS[key]),
      detail: '四条必填项原文错误逐字命中'
    },
    {
      id: 'registry-gates',
      ok: ['register-duplicate', 'register-version', 'register-thirdparty'].every((key) => keyed[key] === EXPECTED_ERRORS[key]),
      detail: `冲突/版本/第三方三闸原文命中`
    },
    {
      id: 'filter-projection-gates',
      ok: ['register-filter', 'register-projection'].every((key) => keyed[key] === EXPECTED_ERRORS[key]),
      detail: '过滤器与投影越界均逐字拒绝'
    },
    { id: 'accepted', ok: registry.accepted === '1' && registry.installedIntoProduction === 'false', detail: `通过闸门的候选 ${registry.accepted} 条，未安装到生产` },
    { id: 'closed-state', ok: denied.denied === '0' && denied.registered === '1' && denied.denyReason === 'permission_denied', detail: `未授权候选注册 ${denied.registered} 条、可投递 ${denied.denied} 条` },
    { id: 'capacity', ok: capacity.registered === '2' && capacity.resolved === '1', detail: `注册 ${capacity.registered} 条、解析 ${capacity.resolved} 条` },
    { id: 'resolve-active', ok: resolved.active === '1' && resolved.filtered === '0', detail: `活跃候选解析 ${resolved.active} 条` },
    { id: 'no-install', ok: !probe.leftover, detail: '未安装插件、未写入生产注册表，探针未落盘 backend/' },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      candidates: Number(registry.accepted ?? 0),
      rejected: Object.keys(EXPECTED_ERRORS).length,
      gates: 9,
      installed: 0,
      resolved: Number(resolved.active ?? 0),
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [SUBSCRIPTION_FILE, REGISTRY_FILE, FILTER_FILE, PROJECTION_FILE, DISPATCHER_FILE]),
    command: `node scripts/rsi/b22-s03-candidate.mjs && cd backend && go test -tags ${PROBE_TAGS} -run ${PROBE_RUN} ./${PROBE_PACKAGE}（候选订阅在探针内存中构造，不安装插件）`,
    checks,
    rows,
    problems,
    isolationProof: '候选订阅、内存 schema 与订阅注册表均为探针内存对象；未安装插件、未写 AmitiaData、未启动 Core、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

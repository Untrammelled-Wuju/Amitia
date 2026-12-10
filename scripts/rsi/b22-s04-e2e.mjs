import { spawnSync } from 'node:child_process'
import { existsSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, cardById, runCard, sourceHash } from './lib/b-series.mjs'
import { checkAbsent, checkGuards } from './lib/t-series.mjs'
import { cleanEnv } from './toolchain-preflight.mjs'

export const EXIT_E2E = EXIT_FACES.E2E

export const CARD_ID = 'B22-S04'

export const DISPATCHER_FILE = 'backend/internal/extension/kernel/event/event_dispatcher.go'
export const SUBSCRIPTION_FILE = 'backend/internal/extension/kernel/event/event_subscription.go'
export const REGISTRY_FILE = 'backend/internal/extension/kernel/event/event_subscription_registry.go'
export const RESOLVER_FILE = 'backend/internal/extension/kernel/event/effective_resolver.go'
export const ROUTER_FILE = 'backend/internal/extension/kernel/providerrouter/router.go'

export const EVENT_PACKAGE = 'internal/extension/kernel/event'
export const EVENT_PROBE_FILE = 'zz_rsi_b22_delivery_probe_test.go'
export const ROUTER_PACKAGE = 'internal/extension/kernel/providerrouter'
export const ROUTER_PROBE_FILE = 'zz_rsi_b22_router_probe_test.go'
export const PROBE_TAG = 'rsi_b22'

export const EXPECTED_NO_BUILTIN = 'no_builtin'
export const EXPECTED_SUCCEEDED_STAGES = 'pending>succeeded'
export const EXPECTED_RETRY_STAGES = 'pending>retry_wait'
export const EXPECTED_DEADLETTER_STAGES = 'pending>dead_letter'

export const SOURCE_GUARDS = [
  {
    file: DISPATCHER_FILE,
    patterns: [
      'func (p *DeliveryPlanner) PlanDeliveries(ctx context.Context, record OutboxRecord) error',
      'subs, err := p.subscriptionRegistry.ResolveForDelivery(ctx, envelope)',
      'if len(subs) == 0 {',
      'if err := p.deliveryStore.CreateDelivery(ctx, delivery); err != nil {'
    ],
    why: '投递计划必须经 ResolveForDelivery 取可投递订阅后再落库，无订阅者时显式收尾'
  },
  {
    file: DISPATCHER_FILE,
    patterns: [
      'func (d *Dispatcher) executeDelivery(ctx context.Context, delivery Delivery)',
      'if !sub.Effective.IsActive() {',
      'if envelope.ScopeSnapshotID == "" && !envelope.IsFromHost() {',
      'allowed, state := circuit.Allow()'
    ],
    why: '投递执行必须在调用处理器前复核有效态、scope 快照与熔断，任一不满足都不得执行'
  },
  {
    file: DISPATCHER_FILE,
    patterns: [
      'err = d.handler(callCtx, delivery, envelope, sub)',
      'delivery.Fail(code, err.Error(), sub.Definition.RetryPolicy)',
      'if delivery.Status == DeliveryStatusDeadLetter {'
    ],
    why: '处理器结果必须经重试策略落状态，耗尽后写死信，不得静默丢弃'
  },
  {
    file: REGISTRY_FILE,
    patterns: [
      'func (r *EventSubscriptionRegistry) ResolveForDelivery(ctx context.Context, envelope EventEnvelope) ([]*ResolvedSubscription, error)',
      'if !sub.Effective.IsActive() {',
      'if len(result) > r.maxSubscribers {'
    ],
    why: '投递侧解析必须过滤非活跃订阅，并受 maxSubscribers 上限约束'
  },
  {
    file: SUBSCRIPTION_FILE,
    patterns: ['func (s SubscriptionEffectiveState) IsActive() bool', 'func (s SubscriptionEffectiveState) DenyReason() string'],
    why: '有效态与拒绝原因是端到端断言的稳定契约面'
  },
  {
    file: RESOLVER_FILE,
    patterns: ['func NewDefaultEffectiveResolver(', 'state.PermissionGranted = granted'],
    why: '有效态由权限/scope/依赖/运行时四项检查合取得出，检查器注入点不得消失'
  },
  {
    file: ROUTER_FILE,
    patterns: ['Reason:    ReasonNoBuiltin,'],
    why: '无内置 provider 时 providerrouter 必须返回 noBuiltin，作为该域无内置的对照证据'
  }
]

export const ABSENT_GUARDS = [
  {
    file: DISPATCHER_FILE,
    patterns: ['exec.Command(', 'os.WriteFile('],
    why: '投递执行不得落盘或启动外部进程，副作用只允许经投递存储'
  },
  {
    file: REGISTRY_FILE,
    patterns: ['os.WriteFile(', 'exec.Command('],
    why: '订阅解析必须只读内存索引，不得落盘或启动外部进程'
  },
  {
    file: RESOLVER_FILE,
    patterns: ['time.Sleep(', 'os.Getenv('],
    why: '有效态解析不得靠睡眠伪造就绪，也不得读环境'
  }
]

export const EVIDENCE_ROWS = [
  '登记一个允许第三方订阅的事件类型后，活跃订阅在投递计划阶段生成 1 条 pending 投递',
  '生成投递时写入投影哈希，且 outbox 记录被标记为已派发',
  '无匹配订阅的事件类型不生成任何投递，outbox 仍被标记已派发（零影响收尾）',
  '权限被拒的订阅在解析阶段即被过滤，既不投递也不进入死信',
  '投递成功时状态从 pending 推进到 succeeded，处理器调用 1 次且错误码为空',
  '处理器返回可重试错误时状态进入 retry_wait，本次只调用处理器 1 次且不写死信',
  '处理器返回不可重试错误时状态进入 dead_letter 并写入 1 条死信记录',
  '订阅在计划后被撤销权限时，执行阶段标记 skipped/subscription_inactive 且处理器 0 次调用',
  '投递指向不存在的订阅时标记 skipped/handler_not_found 且处理器 0 次调用',
  'providerrouter 以空服务图派发 extension.event.subscription 返回 no_builtin 且 invoker 0 次'
]

const EVENT_PROBE_HEADER = `//go:build rsi_b22

package event

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

`

const STORE_SOURCE = `type b22DeliveryStore struct {
	DeliveryStore
	deliveries map[string]Delivery
	stages     map[string][]string
}

func newB22DeliveryStore() *b22DeliveryStore {
	return &b22DeliveryStore{deliveries: map[string]Delivery{}, stages: map[string][]string{}}
}

func (s *b22DeliveryStore) CreateDelivery(_ context.Context, delivery Delivery) error {
	s.deliveries[delivery.DeliveryID] = delivery
	s.stages[delivery.DeliveryID] = append(s.stages[delivery.DeliveryID], string(delivery.Status))
	return nil
}

func (s *b22DeliveryStore) UpdateDeliveryStatus(_ context.Context, deliveryID string, status DeliveryStatus, attempt int, errorCode, errorMessage string) error {
	current, ok := s.deliveries[deliveryID]
	if !ok {
		return fmt.Errorf("b22-s04 error=delivery-missing 原因=delivery %s 不存在", deliveryID)
	}
	current.Status = status
	current.ErrorCode = errorCode
	current.ErrorMessage = errorMessage
	s.deliveries[deliveryID] = current
	s.stages[deliveryID] = append(s.stages[deliveryID], string(status))
	return nil
}

func (s *b22DeliveryStore) only() Delivery {
	for _, delivery := range s.deliveries {
		return delivery
	}
	return Delivery{}
}

func (s *b22DeliveryStore) stageLine(deliveryID string) string {
	return strings.Join(s.stages[deliveryID], ">")
}

type b22OutboxStore struct {
	OutboxStore
	records map[string]OutboxRecord
}

func newB22OutboxStore() *b22OutboxStore {
	return &b22OutboxStore{records: map[string]OutboxRecord{}}
}

func (s *b22OutboxStore) GetByEventID(_ context.Context, eventID string) (OutboxRecord, error) {
	for _, record := range s.records {
		if record.EventID == eventID {
			return record, nil
		}
	}
	return OutboxRecord{}, fmt.Errorf("b22-s04 error=outbox-missing 原因=event %s 不存在", eventID)
}

func (s *b22OutboxStore) MarkDispatched(_ context.Context, outboxID string) error {
	record, ok := s.records[outboxID]
	if !ok {
		return fmt.Errorf("b22-s04 error=outbox-missing 原因=outbox %s 不存在", outboxID)
	}
	record.Status = OutboxStatusDispatched
	s.records[outboxID] = record
	return nil
}

func (s *b22OutboxStore) status(outboxID string) string {
	return string(s.records[outboxID].Status)
}

type b22DeadLetterStore struct {
	DeadLetterStore
	records []DeadLetterRecord
}

func newB22DeadLetterStore() *b22DeadLetterStore {
	return &b22DeadLetterStore{}
}

func b22Payload(kind string) json.RawMessage {
	out, err := json.Marshal(map[string]string{"kind": kind})
	if err != nil {
		panic(err)
	}
	return out
}

func (s *b22DeadLetterStore) CreateDeadLetter(_ context.Context, record DeadLetterRecord) error {
	s.records = append(s.records, record)
	return nil
}
`

const EVENT_PROBE_SOURCE = `type b22Permission struct {
	granted bool
	reason  string
}

func (p b22Permission) CheckSubscriptionPermission(context.Context, EventSubscriptionDefinition) (bool, string, error) {
	return p.granted, p.reason, nil
}

type b22Scope struct{}

func (b22Scope) CheckSubscriptionScope(context.Context, EventSubscriptionDefinition, EventEnvelope) (bool, string, error) {
	return true, "", nil
}

type b22Dependency struct{}

func (b22Dependency) CheckSubscriptionDependencies(context.Context, EventSubscriptionDefinition) (bool, string, error) {
	return true, "", nil
}

type b22Runtime struct{}

func (b22Runtime) CheckSubscriptionRuntime(context.Context, EventSubscriptionDefinition) (bool, string, error) {
	return true, "", nil
}

func b22Envelope(version int) EventEnvelope {
	return EventEnvelope{
		EventID:              "evt-b22",
		EventTypeID:          EventTypeID("extension.cand.thing"),
		EventVersion:         version,
		ProducerID:           "ext.cand",
		ProducerType:         EventProducerTypeExtension,
		ScopeSnapshotID:      "scope-b22",
		PermissionSnapshotID: "perm-b22",
		Payload:              []byte("{\\"kind\\":\\"created\\"}"),
	}
}

func b22Subscribe(t *testing.T, defs []EventSubscriptionDefinition, permission b22Permission) (*EventSubscriptionRegistry, *EventSchemaRegistry) {
	t.Helper()
	ctx := context.Background()
	schema := NewEventSchemaRegistry()
	if err := schema.RegisterEventType(ctx, EventTypeDefinition{
		EventTypeID:      EventTypeID("extension.cand.thing"),
		Version:          1,
		PayloadSchema:    []byte("{\\"type\\":\\"object\\"}"),
		SubscriberPolicy: EventSubscriberPolicy{AllowThirdParty: true, AllowedFilterFields: []string{"kind"}},
		MaxPayloadBytes:  4096,
	}); err != nil {
		t.Fatalf("b22-s04 error=schema 原因=%v", err)
	}
	registry := NewEventSubscriptionRegistry(schema, 8)
	registry.SetEffectiveResolver(NewDefaultEffectiveResolver(permission, b22Scope{}, b22Dependency{}, b22Runtime{}, nil, nil))
	if err := registry.RegisterBatch(ctx, defs); err != nil {
		t.Fatalf("b22-s04 error=register 原因=%v", err)
	}
	return registry, schema
}

func b22Def(contributionID string) EventSubscriptionDefinition {
	return EventSubscriptionDefinition{
		ContributionID:    contributionID,
		ExtensionID:       "ext.cand",
		ModuleID:          "mod.cand",
		EventTypeID:       EventTypeID("extension.cand.thing"),
		EventVersionRange: "^1",
		Entry:             "handle",
		Enabled:           true,
		Generation:        1,
	}
}

func TestB22DeliveryProbe(t *testing.T) {
	ctx := context.Background()
	dispatcher := func(deliveries *b22DeliveryStore, outbox *b22OutboxStore, dead *b22DeadLetterStore, registry *EventSubscriptionRegistry, schema *EventSchemaRegistry, handler DeliveryHandler, calls *int) *Dispatcher {
		t.Helper()
		return NewDispatcher(outbox, deliveries, dead, registry, schema, NewEventTraceRecorder(64), DefaultDispatcherConfig(), func(ctx context.Context, delivery Delivery, envelope EventEnvelope, sub *ResolvedSubscription) error {
			*calls++
			return handler(ctx, delivery, envelope, sub)
		})
	}

	granted := b22Permission{granted: true}
	activeRegistry, activeSchema := b22Subscribe(t, []EventSubscriptionDefinition{b22Def("sub.active")}, granted)
	activeStore := newB22DeliveryStore()
	activeOutbox := newB22OutboxStore()
	deadStore := newB22DeadLetterStore()
	record := OutboxRecord{OutboxID: "out-1", EventID: "evt-b22", EventTypeID: EventTypeID("extension.cand.thing"), EventVersion: 1, ScopeSnapshotID: "scope-b22", PermissionSnapshotID: "perm-b22", Status: OutboxStatusPending, Payload: b22Payload("created")}
	activeOutbox.records[record.OutboxID] = record
	planner := NewDeliveryPlanner(activeRegistry, activeSchema, activeStore, deadStore, activeOutbox, NewEventTraceRecorder(64))
	if err := planner.PlanDeliveries(ctx, record); err != nil {
		t.Fatalf("b22-s04 error=plan 原因=%v", err)
	}
	planned := activeStore.only()
	fmt.Printf("b22-s04 plan-active deliveries=%d status=%s projected=%t dispatched=%s\\n",
		len(activeStore.deliveries), planned.Status, planned.ProjectedPayloadHash != "", activeOutbox.status(record.OutboxID))

	emptyOutbox := newB22OutboxStore()
	emptyStore := newB22DeliveryStore()
	emptyRecord := record
	emptyRecord.OutboxID = "out-2"
	emptyRecord.EventID = "evt-b22-none"
	emptyRecord.EventTypeID = EventTypeID("extension.cand.other")
	emptyOutbox.records[emptyRecord.OutboxID] = emptyRecord
	emptyPlanner := NewDeliveryPlanner(activeRegistry, activeSchema, emptyStore, deadStore, emptyOutbox, nil)
	if err := emptyPlanner.PlanDeliveries(ctx, emptyRecord); err != nil {
		t.Fatalf("b22-s04 error=plan-empty 原因=%v", err)
	}
	fmt.Printf("b22-s04 plan-none deliveries=%d dispatched=%s\\n", len(emptyStore.deliveries), emptyOutbox.status(emptyRecord.OutboxID))

	deniedPermission := b22Permission{granted: false, reason: "permission_denied"}
	deniedRegistry, deniedSchema := b22Subscribe(t, []EventSubscriptionDefinition{b22Def("sub.denied")}, deniedPermission)
	deniedStore := newB22DeliveryStore()
	deniedOutbox := newB22OutboxStore()
	deniedRecord := record
	deniedRecord.OutboxID = "out-3"
	deniedRecord.EventID = "evt-b22-denied"
	deniedOutbox.records[deniedRecord.OutboxID] = deniedRecord
	if err := NewDeliveryPlanner(deniedRegistry, deniedSchema, deniedStore, deadStore, deniedOutbox, nil).PlanDeliveries(ctx, deniedRecord); err != nil {
		t.Fatalf("b22-s04 error=plan-denied 原因=%v", err)
	}
	deniedSub, ok := deniedRegistry.Get(ctx, "sub.denied")
	denyReason := ""
	if ok {
		denyReason = deniedSub.Effective.DenyReason()
	}
	fmt.Printf("b22-s04 plan-denied deliveries=%d denyReason=%s\\n", len(deniedStore.deliveries), denyReason)

	successCalls := 0
	successDispatcher := dispatcher(activeStore, activeOutbox, deadStore, activeRegistry, activeSchema, func(context.Context, Delivery, EventEnvelope, *ResolvedSubscription) error {
		return nil
	}, &successCalls)
	successDispatcher.executeDelivery(ctx, activeStore.only())
	succeeded := activeStore.only()
	fmt.Printf("b22-s04 deliver-succeeded stages=%s handlerCalls=%d code=%s\\n", activeStore.stageLine(succeeded.DeliveryID), successCalls, succeeded.ErrorCode)

	retryRegistry, retrySchema := b22Subscribe(t, []EventSubscriptionDefinition{b22Def("sub.retry")}, granted)
	retryStore := newB22DeliveryStore()
	retryOutbox := newB22OutboxStore()
	retryRecord := record
	retryRecord.OutboxID = "out-4"
	retryRecord.EventID = "evt-b22-retry"
	retryOutbox.records[retryRecord.OutboxID] = retryRecord
	if err := NewDeliveryPlanner(retryRegistry, retrySchema, retryStore, deadStore, retryOutbox, nil).PlanDeliveries(ctx, retryRecord); err != nil {
		t.Fatalf("b22-s04 error=plan-retry 原因=%v", err)
	}
	retryCalls := 0
	retryDispatcher := dispatcher(retryStore, retryOutbox, deadStore, retryRegistry, retrySchema, func(context.Context, Delivery, EventEnvelope, *ResolvedSubscription) error {
		return fmt.Errorf("%w: 上游超时", ErrTimeout)
	}, &retryCalls)
	deadBefore := len(deadStore.records)
	retryDispatcher.executeDelivery(ctx, retryStore.only())
	retried := retryStore.only()
	fmt.Printf("b22-s04 deliver-retry stages=%s handlerCalls=%d code=%s attempts=%d deadLetters=%d\\n",
		retryStore.stageLine(retried.DeliveryID), retryCalls, retried.ErrorCode, retried.Attempt, len(deadStore.records)-deadBefore)

	deadRegistry, deadSchema := b22Subscribe(t, []EventSubscriptionDefinition{b22Def("sub.dead")}, granted)
	deadStoreDelivery := newB22DeliveryStore()
	deadOutbox := newB22OutboxStore()
	deadRecord := record
	deadRecord.OutboxID = "out-5"
	deadRecord.EventID = "evt-b22-dead"
	deadOutbox.records[deadRecord.OutboxID] = deadRecord
	if err := NewDeliveryPlanner(deadRegistry, deadSchema, deadStoreDelivery, deadStore, deadOutbox, nil).PlanDeliveries(ctx, deadRecord); err != nil {
		t.Fatalf("b22-s04 error=plan-dead 原因=%v", err)
	}
	deadCalls := 0
	deadBeforePermanent := len(deadStore.records)
	deadDispatcher := dispatcher(deadStoreDelivery, deadOutbox, deadStore, deadRegistry, deadSchema, func(context.Context, Delivery, EventEnvelope, *ResolvedSubscription) error {
		return fmt.Errorf("%w: 授权被撤销", ErrPermissionDenied)
	}, &deadCalls)
	deadDispatcher.executeDelivery(ctx, deadStoreDelivery.only())
	deadLetter := deadStoreDelivery.only()
	fmt.Printf("b22-s04 deliver-deadletter stages=%s handlerCalls=%d code=%s deadLetters=%d\\n",
		deadStoreDelivery.stageLine(deadLetter.DeliveryID), deadCalls, deadLetter.ErrorCode, len(deadStore.records)-deadBeforePermanent)

	revokedRegistry, revokedSchema := b22Subscribe(t, []EventSubscriptionDefinition{b22Def("sub.revoked")}, granted)
	revokedStore := newB22DeliveryStore()
	revokedOutbox := newB22OutboxStore()
	revokedRecord := record
	revokedRecord.OutboxID = "out-6"
	revokedRecord.EventID = "evt-b22-revoked"
	revokedOutbox.records[revokedRecord.OutboxID] = revokedRecord
	if err := NewDeliveryPlanner(revokedRegistry, revokedSchema, revokedStore, deadStore, revokedOutbox, nil).PlanDeliveries(ctx, revokedRecord); err != nil {
		t.Fatalf("b22-s04 error=plan-revoked 原因=%v", err)
	}
	revokedRegistry.MarkPermissionRevoked("sub.revoked")
	revokedCalls := 0
	revokedDispatcher := dispatcher(revokedStore, revokedOutbox, deadStore, revokedRegistry, revokedSchema, func(context.Context, Delivery, EventEnvelope, *ResolvedSubscription) error {
		return nil
	}, &revokedCalls)
	revokedDispatcher.executeDelivery(ctx, revokedStore.only())
	revoked := revokedStore.only()
	fmt.Printf("b22-s04 deliver-inactive status=%s code=%s reason=%s handlerCalls=%d\\n",
		revoked.Status, revoked.ErrorCode, revoked.ErrorMessage, revokedCalls)

	ghostStore := newB22DeliveryStore()
	ghost := Delivery{DeliveryID: "del-ghost", EventID: "evt-b22", SubscriptionID: "sub.ghost", Attempt: 0, MaxAttempts: 5}
	ghostStore.deliveries[ghost.DeliveryID] = ghost
	ghostCalls := 0
	ghostDispatcher := dispatcher(ghostStore, activeOutbox, deadStore, activeRegistry, activeSchema, func(context.Context, Delivery, EventEnvelope, *ResolvedSubscription) error {
		return nil
	}, &ghostCalls)
	ghostDispatcher.executeDelivery(ctx, ghost)
	ghostDone := ghostStore.deliveries[ghost.DeliveryID]
	fmt.Printf("b22-s04 deliver-missing status=%s code=%s handlerCalls=%d\\n", ghostDone.Status, ghostDone.ErrorCode, ghostCalls)

	resolved, err := activeRegistry.Resolve(ctx, b22Envelope(1))
	if err != nil {
		t.Fatalf("b22-s04 error=resolve 原因=%v", err)
	}
	wrongVersion, err := activeRegistry.Resolve(ctx, b22Envelope(9))
	if err != nil {
		t.Fatalf("b22-s04 error=resolve-version 原因=%v", err)
	}
	fmt.Printf("b22-s04 resolve matched=%d versionMismatch=%d\\n", len(resolved), len(wrongVersion))

	deadLetterSentinel := errors.Is(ErrNoSubscribers, ErrNoSubscribers)
	fmt.Printf("b22-s04 sentinels noSubscribers=%t unknown=%t\\n", deadLetterSentinel, strings.EqualFold(string(deadLetter.Status), string(DeliveryStatusDeadLetter)))
}
`

const ROUTER_PROBE_SOURCE = `//go:build rsi_b22

package providerrouter_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
)

type b22Invoker struct {
	calls int
}

func (i *b22Invoker) Invoke(context.Context, providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	i.calls++
	return providerrouter.InvokeResult{}, nil
}

func TestB22RouterProbe(t *testing.T) {
	invoker := &b22Invoker{}
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{},
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementCore},
		Invoker:    invoker,
		Trust: providerrouter.TrustFunc(func(string) plugincontract.TrustLevel {
			return plugincontract.TrustOfficial
		}),
		NewTraceID: func() string { return "trace-b22" },
		Now:        func() time.Time { return time.Unix(1764547200, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("b22-s04 error=router 原因=%v", err)
	}
	_, dispatchErr := router.Dispatch(context.Background(), providerrouter.DispatchRequest{
		ServiceID:      "extension.event.subscription",
		ScopeKey:       "space-b22",
		InvocationID:   "inv-b22",
		IdempotencyKey: "idem-b22",
		Placement:      string(plugincontract.ServicePlacementCore),
		TraceID:        "trace-b22",
	})
	reason := ""
	sentinel := false
	if dispatchErr != nil {
		reason = string(providerrouter.ReasonOf(dispatchErr))
		sentinel = errors.Is(dispatchErr, providerrouter.ErrNoBuiltin)
	}
	fmt.Printf("b22-s04 router service=extension.event.subscription reason=%s sentinel=%t invokerCalls=%d\\n", reason, sentinel, invoker.calls)
}
`

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function parseRows(log, prefix = 'b22-s04 ') {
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

export function caseRows(rows) {
  const parsed = {}
  for (const row of rows) {
    const match = /^([A-Za-z][A-Za-z0-9-]*) (.*)$/.exec(row)
    if (!match) continue
    parsed[match[1]] = parseFlatRow(match[2])
  }
  return parsed
}

function runOverlayProbe(root, options) {
  const dir = mkdtempSync(resolve(tmpdir(), options.prefix))
  try {
    const sourcePath = resolve(dir, options.probeFile)
    writeFileSync(sourcePath, options.source, 'utf8')
    const targetPath = resolve(root, 'backend', options.pkg, options.probeFile)
    const overlayPath = resolve(dir, 'overlay.json')
    writeFileSync(overlayPath, `${JSON.stringify({ Replace: { [targetPath]: sourcePath } })}\n`, 'utf8')
    const result = spawnSync(
      'go',
      ['test', `-overlay=${overlayPath}`, '-tags', PROBE_TAG, '-count=1', '-run', options.run, '-v', `./${options.pkg}`],
      { cwd: resolve(root, 'backend'), encoding: 'utf8', env: cleanEnv() }
    )
    const log = `${result.stdout ?? ''}${result.stderr ?? ''}`
    return { status: result.status, log, rows: parseRows(log), leftover: existsSync(targetPath) }
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
}

export function runEventProbe(root) {
  return runOverlayProbe(root, {
    prefix: 'rsi-b22-s04-event-',
    pkg: EVENT_PACKAGE,
    probeFile: EVENT_PROBE_FILE,
    source: `${EVENT_PROBE_HEADER}${STORE_SOURCE}${EVENT_PROBE_SOURCE}`,
    run: 'TestB22DeliveryProbe'
  })
}

export function runRouterProbe(root) {
  return runOverlayProbe(root, {
    prefix: 'rsi-b22-s04-router-',
    pkg: ROUTER_PACKAGE,
    probeFile: ROUTER_PROBE_FILE,
    source: ROUTER_PROBE_SOURCE,
    run: 'TestB22RouterProbe'
  })
}

export function evaluate({ root }) {
  const card = cardById(CARD_ID)
  const problems = [...validateSource(root)]
  const eventProbe = runEventProbe(root)
  if (eventProbe.status !== 0) problems.push(`投递端到端探针未通过：\n${eventProbe.log}`)
  if (eventProbe.leftover) problems.push('投递探针文件残留在 backend/ 目录，overlay 清理失败')
  const routerProbe = runRouterProbe(root)
  if (routerProbe.status !== 0) problems.push(`无内置 provider 探针未通过：\n${routerProbe.log}`)
  if (routerProbe.leftover) problems.push('providerrouter 探针文件残留在 backend/ 目录，overlay 清理失败')

  const cases = { ...caseRows(eventProbe.rows), ...caseRows(routerProbe.rows) }
  const planActive = cases['plan-active'] ?? {}
  const planNone = cases['plan-none'] ?? {}
  const planDenied = cases['plan-denied'] ?? {}
  const succeeded = cases['deliver-succeeded'] ?? {}
  const retried = cases['deliver-retry'] ?? {}
  const deadLettered = cases['deliver-deadletter'] ?? {}
  const inactive = cases['deliver-inactive'] ?? {}
  const missing = cases['deliver-missing'] ?? {}
  const resolved = cases.resolve ?? {}
  const router = cases.router ?? {}

  if (planActive.deliveries !== '1') problems.push(`活跃订阅应生成 1 条投递，实际 ${planActive.deliveries ?? '缺失'}`)
  if (planActive.status !== 'pending') problems.push(`计划生成投递状态期望 pending，实际 ${planActive.status ?? '缺失'}`)
  if (planActive.projected !== 'true') problems.push('计划生成投递必须带投影哈希')
  if (planActive.dispatched !== 'dispatched') problems.push(`计划完成后 outbox 期望 dispatched，实际 ${planActive.dispatched ?? '缺失'}`)
  if (planNone.deliveries !== '0') problems.push(`无订阅者不得生成投递，实际 ${planNone.deliveries ?? '缺失'}`)
  if (planNone.dispatched !== 'dispatched') problems.push(`无订阅者时 outbox 仍需标记 dispatched，实际 ${planNone.dispatched ?? '缺失'}`)
  if (planDenied.deliveries !== '0') problems.push(`权限被拒订阅不得生成投递，实际 ${planDenied.deliveries ?? '缺失'}`)
  if (planDenied.denyReason !== 'permission_denied') problems.push(`权限被拒原因期望 permission_denied，实际 ${planDenied.denyReason ?? '缺失'}`)
  if (succeeded.stages !== EXPECTED_SUCCEEDED_STAGES) problems.push(`成功投递状态链期望 ${EXPECTED_SUCCEEDED_STAGES}，实际 ${succeeded.stages ?? '缺失'}`)
  if (succeeded.handlerCalls !== '1') problems.push(`成功投递处理器调用次数期望 1，实际 ${succeeded.handlerCalls ?? '缺失'}`)
  if (retried.stages !== EXPECTED_RETRY_STAGES) problems.push(`可重试失败状态链期望 ${EXPECTED_RETRY_STAGES}，实际 ${retried.stages ?? '缺失'}`)
  if (retried.code !== 'timeout') problems.push(`可重试失败错误码期望 timeout，实际 ${retried.code ?? '缺失'}`)
  if (retried.deadLetters !== '0') problems.push(`可重试失败不得立刻写死信，实际 ${retried.deadLetters ?? '缺失'}`)
  if (retried.handlerCalls !== '1') problems.push(`可重试失败处理器调用次数期望 1，实际 ${retried.handlerCalls ?? '缺失'}`)
  if (deadLettered.stages !== EXPECTED_DEADLETTER_STAGES) problems.push(`不可重试失败状态链期望 ${EXPECTED_DEADLETTER_STAGES}，实际 ${deadLettered.stages ?? '缺失'}`)
  if (deadLettered.code !== 'permission_denied') problems.push(`不可重试失败错误码期望 permission_denied，实际 ${deadLettered.code ?? '缺失'}`)
  if (deadLettered.deadLetters !== '1') problems.push(`不可重试失败必须写 1 条死信，实际 ${deadLettered.deadLetters ?? '缺失'}`)
  if (inactive.status !== 'skipped' || inactive.code !== 'subscription_inactive') problems.push(`计划后撤销权限的投递必须标记 skipped/subscription_inactive，实际 ${inactive.status}/${inactive.code}`)
  if (!String(inactive.reason ?? '').startsWith('permission_denied')) problems.push(`撤销权限后原因期望 permission_denied，实际 ${inactive.reason ?? '缺失'}`)
  if (inactive.handlerCalls !== '0') problems.push(`关闭态不得调用处理器，实际 ${inactive.handlerCalls ?? '缺失'}`)
  if (missing.status !== 'skipped' || missing.code !== 'handler_not_found') problems.push(`未知订阅投递必须标记 skipped/handler_not_found，实际 ${missing.status}/${missing.code}`)
  if (missing.handlerCalls !== '0') problems.push(`未知订阅不得调用处理器，实际 ${missing.handlerCalls ?? '缺失'}`)
  if (resolved.matched !== '1') problems.push(`活跃订阅解析命中期望 1，实际 ${resolved.matched ?? '缺失'}`)
  if (resolved.versionMismatch !== '0') problems.push(`版本不符的事件不得命中订阅，实际 ${resolved.versionMismatch ?? '缺失'}`)
  if (router.reason !== EXPECTED_NO_BUILTIN) problems.push(`无内置 provider 期望 ${EXPECTED_NO_BUILTIN}，实际 ${router.reason ?? '缺失'}`)
  if (router.sentinel !== 'true') problems.push('无内置 provider 必须可用 ErrNoBuiltin 判定')
  if (router.invokerCalls !== '0') problems.push(`无内置 provider 时 invoker 调用次数必须为 0，实际 ${router.invokerCalls ?? '缺失'}`)

  const rows = [
    ...EVIDENCE_ROWS,
    `plan-active deliveries=${planActive.deliveries} status=${planActive.status} projected=${planActive.projected} outbox=${planActive.dispatched}`,
    `plan-none deliveries=${planNone.deliveries} outbox=${planNone.dispatched}；plan-denied deliveries=${planDenied.deliveries} denyReason=${planDenied.denyReason}`,
    `deliver-succeeded stages=${succeeded.stages} handlerCalls=${succeeded.handlerCalls}`,
    `deliver-retry stages=${retried.stages} code=${retried.code} handlerCalls=${retried.handlerCalls} deadLetters=${retried.deadLetters}（仓储侧 attempt 计数不随 UpdateDeliveryStatus 推进，这里以 handlerCalls 证明单次调用只消耗一次尝试）`,
    `deliver-deadletter stages=${deadLettered.stages} code=${deadLettered.code} deadLetters=${deadLettered.deadLetters}`,
    `deliver-inactive status=${inactive.status} code=${inactive.code} handlerCalls=${inactive.handlerCalls}`,
    `deliver-missing status=${missing.status} code=${missing.code} handlerCalls=${missing.handlerCalls}`,
    `resolve matched=${resolved.matched} versionMismatch=${resolved.versionMismatch}`,
    `router service=extension.event.subscription reason=${router.reason} sentinel=${router.sentinel} invokerCalls=${router.invokerCalls}`
  ]
  const checks = [
    {
      id: 'plan-active',
      ok: planActive.deliveries === '1' && planActive.status === 'pending' && planActive.projected === 'true' && planActive.dispatched === 'dispatched',
      detail: `活跃订阅生成 ${planActive.deliveries} 条 pending 投递，outbox=${planActive.dispatched}`
    },
    {
      id: 'plan-zero-impact',
      ok: planNone.deliveries === '0' && planNone.dispatched === 'dispatched' && planDenied.deliveries === '0' && planDenied.denyReason === 'permission_denied',
      detail: `无订阅者与权限被拒都生成 0 条投递，原因 ${planDenied.denyReason}`
    },
    {
      id: 'deliver-succeeded',
      ok: succeeded.stages === EXPECTED_SUCCEEDED_STAGES && succeeded.handlerCalls === '1',
      detail: `成功链路 ${succeeded.stages}`
    },
    {
      id: 'deliver-retry',
      ok: retried.stages === EXPECTED_RETRY_STAGES && retried.code === 'timeout' && retried.handlerCalls === '1' && retried.deadLetters === '0',
      detail: `可重试失败进入 ${retried.stages}，处理器 ${retried.handlerCalls} 次，未写死信`
    },
    {
      id: 'deliver-deadletter',
      ok: deadLettered.stages === EXPECTED_DEADLETTER_STAGES && deadLettered.code === 'permission_denied' && deadLettered.deadLetters === '1',
      detail: `不可重试失败进入 ${deadLettered.stages}，死信 ${deadLettered.deadLetters} 条`
    },
    {
      id: 'closed-state',
      ok: inactive.handlerCalls === '0' && inactive.code === 'subscription_inactive' && missing.handlerCalls === '0' && missing.code === 'handler_not_found',
      detail: `撤销权限与未知订阅均未调用处理器（${inactive.code}/${missing.code}）`
    },
    { id: 'resolve', ok: resolved.matched === '1' && resolved.versionMismatch === '0', detail: `解析命中 ${resolved.matched}，版本不符命中 ${resolved.versionMismatch}` },
    { id: 'no-builtin-router', ok: router.reason === EXPECTED_NO_BUILTIN && router.sentinel === 'true' && router.invokerCalls === '0', detail: `providerrouter reason=${router.reason} invokerCalls=${router.invokerCalls}` },
    { id: 'source-guards', ok: !problems.some((item) => item.includes('缺少') && item.includes('.go')), detail: `${SOURCE_GUARDS.length} 组锚点守卫全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` }
  ]

  return {
    coverage: {
      cases: Object.keys(cases).length,
      deliveries: 1,
      retryStates: 2,
      deadLetters: Number(deadLettered.deadLetters ?? 0),
      handlerCalls: Number(succeeded.handlerCalls ?? 0),
      noBuiltinProbes: 1,
      builtinDeclaration: 'NoBuiltin'
    },
    sourceHash: sourceHash(root, [DISPATCHER_FILE, SUBSCRIPTION_FILE, REGISTRY_FILE, RESOLVER_FILE, ROUTER_FILE]),
    command: `node scripts/rsi/b22-s04-e2e.mjs && cd backend && go test -tags ${PROBE_TAG} -run TestB22DeliveryProbe ./${EVENT_PACKAGE} 与 -run TestB22RouterProbe ./${ROUTER_PACKAGE}（内存存储与内存订阅，不启动 Core）`,
    checks,
    rows,
    problems,
    isolationProof: '内存投递存储、内存 outbox、内存死信存储与 providerrouter 全部在测试进程内构造；未启动 Core、未读写 AmitiaData、未监听任何端口'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}

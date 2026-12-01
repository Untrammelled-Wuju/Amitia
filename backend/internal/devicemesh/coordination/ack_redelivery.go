package coordination

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	ErrRedeliveryInvalid   = errors.New("重投递登记字段不完整")
	ErrRedeliveryNotFound  = errors.New("重投递条目不存在")
	ErrRedeliveryConflict  = errors.New("同一去重键内容不一致")
	ErrRedeliverySealed    = errors.New("重投递条目已终止")
	ErrRedeliveryEvidence  = errors.New("重投递证据不完整")
	ErrRedeliveryInvariant = errors.New("重投递计划违反应用边界")
)

type RedeliveryKind string

const (
	RedeliverySafeIdempotent    RedeliveryKind = "safe-idempotent"
	RedeliveryUnknownSideEffect RedeliveryKind = "unknown-side-effect"
)

type RedeliveryState string

const (
	RedeliveryPending           RedeliveryState = "pending"
	RedeliveryExpired           RedeliveryState = "expired"
	RedeliveryReconcileRequired RedeliveryState = "reconcile-required"
	RedeliveryDelivered         RedeliveryState = "delivered"
)

const MaxRedeliveryTTL = 24 * time.Hour

const RedeliverySchema = `CREATE TABLE IF NOT EXISTS kernel_device_ack_redelivery (
	owner_key TEXT NOT NULL,
	operation_id TEXT NOT NULL,
	target_device_id TEXT NOT NULL,
	kind TEXT NOT NULL,
	dedupe_key TEXT NOT NULL,
	content_digest TEXT NOT NULL,
	state TEXT NOT NULL,
	ttl_ms INTEGER NOT NULL,
	enqueued_at TEXT NOT NULL,
	expires_at TEXT NOT NULL,
	delivered_at TEXT NOT NULL DEFAULT '',
	intents TEXT NOT NULL DEFAULT '[]',
	reason TEXT NOT NULL DEFAULT '',
	PRIMARY KEY(owner_key, operation_id))`

const RedeliveryDedupeIndex = `CREATE UNIQUE INDEX IF NOT EXISTS kernel_device_ack_redelivery_dedupe
	ON kernel_device_ack_redelivery(owner_key, dedupe_key)`

type RedeliveryRequest struct {
	OperationID    string
	TargetDeviceID string
	Kind           RedeliveryKind
	DedupeKey      string
	PayloadDigest  string
	TTL            time.Duration
	Intents        []string
}

type RedeliveryEntry struct {
	OperationID    string
	TargetDeviceID string
	Kind           RedeliveryKind
	DedupeKey      string
	ContentDigest  string
	State          RedeliveryState
	TTL            time.Duration
	EnqueuedAt     time.Time
	ExpiresAt      time.Time
	DeliveredAt    time.Time
	Intents        []string
	Reason         string
}

func (e RedeliveryEntry) Terminal() bool {
	return e.State == RedeliveryExpired || e.State == RedeliveryDelivered
}

func (e RedeliveryEntry) ExpiredAt(now time.Time) bool {
	return !e.ExpiresAt.After(now)
}

type RedeliveryDeviceCall struct {
	OperationID    string
	TargetDeviceID string
	Kind           RedeliveryKind
	DedupeKey      string
}

type RedeliveryPlan struct {
	OwnerKey  string
	PlannedAt time.Time
	Redeliver []RedeliveryEntry
	Reconcile []RedeliveryEntry
	Expired   []RedeliveryEntry
	Skipped   []RedeliveryEntry
}

func (p RedeliveryPlan) Calls() []RedeliveryDeviceCall {
	calls := make([]RedeliveryDeviceCall, 0, len(p.Redeliver))
	for _, entry := range p.Redeliver {
		calls = append(calls, RedeliveryDeviceCall{
			OperationID:    entry.OperationID,
			TargetDeviceID: entry.TargetDeviceID,
			Kind:           entry.Kind,
			DedupeKey:      entry.DedupeKey,
		})
	}
	return calls
}

func (p RedeliveryPlan) Verify() error {
	blocked := make(map[string]RedeliveryState, len(p.Expired)+len(p.Reconcile))
	for _, entry := range p.Expired {
		if entry.State != RedeliveryExpired {
			return fmt.Errorf("%w: %s 过期条目状态为 %s", ErrRedeliveryInvariant, entry.OperationID, entry.State)
		}
		if len(entry.Intents) != 0 {
			return fmt.Errorf("%w: %s 过期条目仍保留 %d 条设备调用意图", ErrRedeliveryInvariant, entry.OperationID, len(entry.Intents))
		}
		blocked[entry.OperationID] = RedeliveryExpired
	}
	for _, entry := range p.Reconcile {
		if entry.State != RedeliveryReconcileRequired {
			return fmt.Errorf("%w: %s 对账条目状态为 %s", ErrRedeliveryInvariant, entry.OperationID, entry.State)
		}
		if len(entry.Intents) != 0 {
			return fmt.Errorf("%w: %s 对账条目仍保留 %d 条设备调用意图", ErrRedeliveryInvariant, entry.OperationID, len(entry.Intents))
		}
		blocked[entry.OperationID] = RedeliveryReconcileRequired
	}
	dispatched := make(map[string]struct{}, len(p.Redeliver))
	for _, entry := range p.Redeliver {
		if entry.Kind != RedeliverySafeIdempotent {
			return fmt.Errorf("%w: %s 类型 %s 不得重投", ErrRedeliveryInvariant, entry.OperationID, entry.Kind)
		}
		if entry.State != RedeliveryPending {
			return fmt.Errorf("%w: %s 状态 %s 不得重投", ErrRedeliveryInvariant, entry.OperationID, entry.State)
		}
		if entry.ExpiredAt(p.PlannedAt) {
			return fmt.Errorf("%w: %s 重投时刻 %s 已超过过期时刻 %s", ErrRedeliveryInvariant, entry.OperationID,
				p.PlannedAt.UTC().Format(time.RFC3339Nano), entry.ExpiresAt.UTC().Format(time.RFC3339Nano))
		}
		if state, exists := blocked[entry.OperationID]; exists {
			return fmt.Errorf("%w: %s 同时出现在重投与 %s 分类中", ErrRedeliveryInvariant, entry.OperationID, state)
		}
		if _, exists := dispatched[entry.DedupeKey]; exists {
			return fmt.Errorf("%w: 去重键 %s 在同一计划内重复投递", ErrRedeliveryInvariant, entry.DedupeKey)
		}
		dispatched[entry.DedupeKey] = struct{}{}
	}
	return nil
}

type RedeliveryLedger struct {
	db       *sql.DB
	ownerKey string
	mu       sync.Mutex
	Now      func() time.Time
}

type redeliveryScanner interface {
	Scan(dest ...any) error
}

func NewRedeliveryLedger(ctx context.Context, db *sql.DB, ownerKey string) (*RedeliveryLedger, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: db", ErrRedeliveryInvalid)
	}
	if strings.TrimSpace(ownerKey) == "" {
		return nil, fmt.Errorf("%w: ownerKey", ErrRedeliveryInvalid)
	}
	if _, err := db.ExecContext(ctx, RedeliverySchema); err != nil {
		return nil, err
	}
	if _, err := db.ExecContext(ctx, RedeliveryDedupeIndex); err != nil {
		return nil, err
	}
	return &RedeliveryLedger{db: db, ownerKey: ownerKey}, nil
}

func (l *RedeliveryLedger) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

func redeliveryFingerprint(request RedeliveryRequest) string {
	parts := []string{
		string(request.Kind),
		request.TargetDeviceID,
		request.PayloadDigest,
		strconv.FormatInt(request.TTL.Milliseconds(), 10),
		strings.Join(request.Intents, "\x00"),
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x01")))
	return hex.EncodeToString(sum[:])
}

func marshalRedeliveryIntents(intents []string) (string, error) {
	if len(intents) == 0 {
		return "[]", nil
	}
	encoded, err := json.Marshal(intents)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func scanRedelivery(scanner redeliveryScanner) (RedeliveryEntry, error) {
	var (
		entry                    RedeliveryEntry
		kind, state              string
		ttlMs                    int64
		enqueuedAt, expiresAt    string
		deliveredAt, intentsBody string
	)
	err := scanner.Scan(&entry.OperationID, &entry.TargetDeviceID, &kind, &entry.DedupeKey, &entry.ContentDigest,
		&state, &ttlMs, &enqueuedAt, &expiresAt, &deliveredAt, &intentsBody, &entry.Reason)
	if err != nil {
		return RedeliveryEntry{}, err
	}
	entry.Kind = RedeliveryKind(kind)
	entry.State = RedeliveryState(state)
	entry.TTL = time.Duration(ttlMs) * time.Millisecond
	enqueued, err := time.Parse(time.RFC3339Nano, enqueuedAt)
	if err != nil {
		return RedeliveryEntry{}, fmt.Errorf("%w: enqueuedAt=%s: %w", ErrRedeliveryConflict, enqueuedAt, err)
	}
	entry.EnqueuedAt = enqueued
	expires, err := time.Parse(time.RFC3339Nano, expiresAt)
	if err != nil {
		return RedeliveryEntry{}, fmt.Errorf("%w: expiresAt=%s: %w", ErrRedeliveryConflict, expiresAt, err)
	}
	entry.ExpiresAt = expires
	if deliveredAt != "" {
		delivered, err := time.Parse(time.RFC3339Nano, deliveredAt)
		if err != nil {
			return RedeliveryEntry{}, fmt.Errorf("%w: deliveredAt=%s: %w", ErrRedeliveryConflict, deliveredAt, err)
		}
		entry.DeliveredAt = delivered
	}
	if err := json.Unmarshal([]byte(intentsBody), &entry.Intents); err != nil {
		return RedeliveryEntry{}, fmt.Errorf("%w: intents=%s: %w", ErrRedeliveryConflict, intentsBody, err)
	}
	return entry, nil
}

const redeliveryColumns = `operation_id,target_device_id,kind,dedupe_key,content_digest,state,ttl_ms,
	enqueued_at,expires_at,delivered_at,intents,reason`

func (l *RedeliveryLedger) load(ctx context.Context, operationID string) (RedeliveryEntry, error) {
	row := l.db.QueryRowContext(ctx, `SELECT `+redeliveryColumns+` FROM kernel_device_ack_redelivery
		WHERE owner_key=? AND operation_id=?`, l.ownerKey, operationID)
	entry, err := scanRedelivery(row)
	if errors.Is(err, sql.ErrNoRows) {
		return RedeliveryEntry{}, fmt.Errorf("%w: %s", ErrRedeliveryNotFound, operationID)
	}
	if err != nil {
		return RedeliveryEntry{}, err
	}
	return entry, nil
}

func (l *RedeliveryLedger) loadByDedupeKey(ctx context.Context, dedupeKey string) (RedeliveryEntry, error) {
	row := l.db.QueryRowContext(ctx, `SELECT `+redeliveryColumns+` FROM kernel_device_ack_redelivery
		WHERE owner_key=? AND dedupe_key=?`, l.ownerKey, dedupeKey)
	entry, err := scanRedelivery(row)
	if errors.Is(err, sql.ErrNoRows) {
		return RedeliveryEntry{}, fmt.Errorf("%w: dedupeKey=%s", ErrRedeliveryNotFound, dedupeKey)
	}
	if err != nil {
		return RedeliveryEntry{}, err
	}
	return entry, nil
}

func (l *RedeliveryLedger) list(ctx context.Context) ([]RedeliveryEntry, error) {
	rows, err := l.db.QueryContext(ctx, `SELECT `+redeliveryColumns+` FROM kernel_device_ack_redelivery WHERE owner_key=?`, l.ownerKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := make([]RedeliveryEntry, 0, 8)
	for rows.Next() {
		entry, err := scanRedelivery(rows)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(entries, func(left, right int) bool {
		if !entries[left].EnqueuedAt.Equal(entries[right].EnqueuedAt) {
			return entries[left].EnqueuedAt.Before(entries[right].EnqueuedAt)
		}
		return entries[left].OperationID < entries[right].OperationID
	})
	return entries, nil
}

func (l *RedeliveryLedger) save(ctx context.Context, entry RedeliveryEntry) error {
	intents, err := marshalRedeliveryIntents(entry.Intents)
	if err != nil {
		return err
	}
	deliveredAt := ""
	if !entry.DeliveredAt.IsZero() {
		deliveredAt = entry.DeliveredAt.UTC().Format(time.RFC3339Nano)
	}
	_, err = l.db.ExecContext(ctx, `INSERT INTO kernel_device_ack_redelivery
		(owner_key,operation_id,target_device_id,kind,dedupe_key,content_digest,state,ttl_ms,enqueued_at,expires_at,delivered_at,intents,reason)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(owner_key,operation_id) DO UPDATE SET
		target_device_id=excluded.target_device_id,kind=excluded.kind,dedupe_key=excluded.dedupe_key,
		content_digest=excluded.content_digest,state=excluded.state,ttl_ms=excluded.ttl_ms,
		enqueued_at=excluded.enqueued_at,expires_at=excluded.expires_at,delivered_at=excluded.delivered_at,
		intents=excluded.intents,reason=excluded.reason`,
		l.ownerKey, entry.OperationID, entry.TargetDeviceID, string(entry.Kind), entry.DedupeKey, entry.ContentDigest,
		string(entry.State), entry.TTL.Milliseconds(), entry.EnqueuedAt.UTC().Format(time.RFC3339Nano),
		entry.ExpiresAt.UTC().Format(time.RFC3339Nano), deliveredAt, intents, entry.Reason)
	return err
}

func (r RedeliveryRequest) validate() error {
	missing := make([]string, 0, 4)
	if strings.TrimSpace(r.OperationID) == "" {
		missing = append(missing, "operationId")
	}
	if strings.TrimSpace(r.TargetDeviceID) == "" {
		missing = append(missing, "targetDeviceId")
	}
	if strings.TrimSpace(r.DedupeKey) == "" {
		missing = append(missing, "dedupeKey")
	}
	if strings.TrimSpace(r.PayloadDigest) == "" {
		missing = append(missing, "payloadDigest")
	}
	if len(missing) > 0 {
		return fmt.Errorf("%w: %s", ErrRedeliveryInvalid, strings.Join(missing, ","))
	}
	if r.Kind != RedeliverySafeIdempotent && r.Kind != RedeliveryUnknownSideEffect {
		return fmt.Errorf("%w: kind=%s", ErrRedeliveryInvalid, r.Kind)
	}
	if r.TTL <= 0 {
		return fmt.Errorf("%w: ttl=%s", ErrRedeliveryInvalid, r.TTL)
	}
	if r.TTL > MaxRedeliveryTTL {
		return fmt.Errorf("%w: ttl=%s 超过上限 %s", ErrRedeliveryInvalid, r.TTL, MaxRedeliveryTTL)
	}
	for _, intent := range r.Intents {
		if strings.TrimSpace(intent) == "" {
			return fmt.Errorf("%w: intents 含空项", ErrRedeliveryInvalid)
		}
	}
	return nil
}

func (l *RedeliveryLedger) Register(ctx context.Context, request RedeliveryRequest) (RedeliveryEntry, error) {
	if err := request.validate(); err != nil {
		return RedeliveryEntry{}, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	digest := redeliveryFingerprint(request)
	existing, err := l.load(ctx, request.OperationID)
	if err == nil {
		if existing.DedupeKey != request.DedupeKey || existing.ContentDigest != digest {
			return RedeliveryEntry{}, fmt.Errorf("%w: %s 已登记的内容不同", ErrRedeliveryConflict, request.OperationID)
		}
		return existing, nil
	}
	if !errors.Is(err, ErrRedeliveryNotFound) {
		return RedeliveryEntry{}, err
	}
	byDedupe, err := l.loadByDedupeKey(ctx, request.DedupeKey)
	if err == nil {
		if byDedupe.ContentDigest != digest {
			return RedeliveryEntry{}, fmt.Errorf("%w: 去重键 %s 已绑定内容不同的 %s", ErrRedeliveryConflict, request.DedupeKey, byDedupe.OperationID)
		}
		return byDedupe, nil
	}
	if !errors.Is(err, ErrRedeliveryNotFound) {
		return RedeliveryEntry{}, err
	}
	now := l.now()
	entry := RedeliveryEntry{
		OperationID:    request.OperationID,
		TargetDeviceID: request.TargetDeviceID,
		Kind:           request.Kind,
		DedupeKey:      request.DedupeKey,
		ContentDigest:  digest,
		State:          RedeliveryPending,
		TTL:            request.TTL,
		EnqueuedAt:     now,
		ExpiresAt:      now.Add(request.TTL),
		Intents:        append([]string(nil), request.Intents...),
		Reason:         "已登记待重连判定",
	}
	if err := l.save(ctx, entry); err != nil {
		return RedeliveryEntry{}, err
	}
	return entry, nil
}

func (l *RedeliveryLedger) Record(ctx context.Context, operationID string) (RedeliveryEntry, error) {
	if strings.TrimSpace(operationID) == "" {
		return RedeliveryEntry{}, fmt.Errorf("%w: operationId", ErrRedeliveryInvalid)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.load(ctx, operationID)
}

func (l *RedeliveryLedger) PlanOnReconnect(ctx context.Context, now time.Time) (RedeliveryPlan, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entries, err := l.list(ctx)
	if err != nil {
		return RedeliveryPlan{}, err
	}
	plan := RedeliveryPlan{OwnerKey: l.ownerKey, PlannedAt: now}
	for _, entry := range entries {
		if entry.State == RedeliveryDelivered {
			plan.Skipped = append(plan.Skipped, entry)
			continue
		}
		switch {
		case entry.Kind == RedeliveryUnknownSideEffect:
			entry.State = RedeliveryReconcileRequired
			entry.Intents = nil
			entry.Reason = "未知副作用不重投，转入对账"
			if err := l.save(ctx, entry); err != nil {
				return RedeliveryPlan{}, err
			}
			plan.Reconcile = append(plan.Reconcile, entry)
		case entry.State == RedeliveryReconcileRequired:
			plan.Reconcile = append(plan.Reconcile, entry)
		case !entry.ExpiresAt.After(now):
			entry.State = RedeliveryExpired
			entry.Intents = nil
			entry.Reason = "重投递 TTL 到期，已清空设备调用意图"
			if err := l.save(ctx, entry); err != nil {
				return RedeliveryPlan{}, err
			}
			plan.Expired = append(plan.Expired, entry)
		default:
			plan.Redeliver = append(plan.Redeliver, entry)
		}
	}
	if err := plan.Verify(); err != nil {
		return RedeliveryPlan{}, err
	}
	return plan, nil
}

func (l *RedeliveryLedger) MarkDelivered(ctx context.Context, operationID string) (RedeliveryEntry, error) {
	if strings.TrimSpace(operationID) == "" {
		return RedeliveryEntry{}, fmt.Errorf("%w: operationId", ErrRedeliveryInvalid)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, err := l.load(ctx, operationID)
	if err != nil {
		return RedeliveryEntry{}, err
	}
	if entry.State == RedeliveryDelivered {
		return entry, nil
	}
	if entry.Kind != RedeliverySafeIdempotent {
		return RedeliveryEntry{}, fmt.Errorf("%w: %s 类型 %s 不得投递", ErrRedeliverySealed, operationID, entry.Kind)
	}
	if entry.State == RedeliveryExpired {
		return RedeliveryEntry{}, fmt.Errorf("%w: %s 已过期", ErrRedeliverySealed, operationID)
	}
	if entry.State == RedeliveryReconcileRequired {
		return RedeliveryEntry{}, fmt.Errorf("%w: %s 需先对账", ErrRedeliverySealed, operationID)
	}
	now := l.now()
	if entry.ExpiredAt(now) {
		entry.State = RedeliveryExpired
		entry.Intents = nil
		entry.Reason = "重投递 TTL 到期，已清空设备调用意图"
		if err := l.save(ctx, entry); err != nil {
			return RedeliveryEntry{}, err
		}
		return RedeliveryEntry{}, fmt.Errorf("%w: %s 于 %s 过期", ErrRedeliverySealed, operationID, entry.ExpiresAt.UTC().Format(time.RFC3339Nano))
	}
	entry.State = RedeliveryDelivered
	entry.DeliveredAt = now
	entry.Reason = "重投递已完成"
	if err := l.save(ctx, entry); err != nil {
		return RedeliveryEntry{}, err
	}
	return entry, nil
}

func (l *RedeliveryLedger) ResolveReconcile(ctx context.Context, operationID, resolution string) (RedeliveryEntry, error) {
	if strings.TrimSpace(operationID) == "" || strings.TrimSpace(resolution) == "" {
		return RedeliveryEntry{}, fmt.Errorf("%w: operationId/resolution 必填", ErrRedeliveryEvidence)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, err := l.load(ctx, operationID)
	if err != nil {
		return RedeliveryEntry{}, err
	}
	if entry.State != RedeliveryReconcileRequired {
		return RedeliveryEntry{}, fmt.Errorf("%w: %s 当前状态 %s 无需对账", ErrRedeliverySealed, operationID, entry.State)
	}
	entry.State = RedeliveryDelivered
	entry.DeliveredAt = l.now()
	entry.Reason = resolution
	if err := l.save(ctx, entry); err != nil {
		return RedeliveryEntry{}, err
	}
	return entry, nil
}

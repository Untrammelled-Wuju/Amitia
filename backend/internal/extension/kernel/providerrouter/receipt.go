package providerrouter

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/providerrouter/contract"
)

type Receipt = contract.Receipt
type ReceiptState = contract.ReceiptState

const (
	ReceiptInvoked   = contract.ReceiptInvoked
	ReceiptReceipted = contract.ReceiptReceipted
	ReceiptVerified  = contract.ReceiptVerified
)

var (
	ErrReceiptInvalid       = errors.New("providerrouter: 回执记录非法")
	ErrReceiptStateConflict = errors.New("providerrouter: 回执状态流转非法或已并发变更")
	ErrReceiptExists        = errors.New("providerrouter: 回执主键已存在，拒绝覆盖")
)

const ReceiptSchema = `CREATE TABLE IF NOT EXISTS kernel_provider_receipts (
	scope_key TEXT NOT NULL,
	idempotency_key TEXT NOT NULL,
	attempt INTEGER NOT NULL,
	invocation_id TEXT NOT NULL,
	service_id TEXT NOT NULL,
	provider_id TEXT NOT NULL,
	state TEXT NOT NULL CHECK(state IN ('invoked','receipted','verified')),
	output BLOB,
	receipt BLOB,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	PRIMARY KEY(scope_key,idempotency_key,attempt))`

// receiptFingerprintSchema 是回执主表的伴随表：只增不改，用于持久化每次 attempt 的
// 请求指纹（service/contractHash/scope/input）。采用新表而不是 ALTER 既有主表，
// 避免对已部署库做列迁移；旧库首次构造存储时自动建表。
const receiptFingerprintSchema = `CREATE TABLE IF NOT EXISTS kernel_provider_attempt_fingerprints (
	scope_key TEXT NOT NULL,
	idempotency_key TEXT NOT NULL,
	attempt INTEGER NOT NULL,
	service_id TEXT NOT NULL,
	contract_hash TEXT NOT NULL,
	input_digest TEXT NOT NULL,
	PRIMARY KEY(scope_key,idempotency_key,attempt))`

type ReceiptStore interface {
	Put(ctx context.Context, receipt Receipt) error

	Get(ctx context.Context, scopeKey, idempotencyKey string, attempt int) (Receipt, bool, error)

	Latest(ctx context.Context, scopeKey, idempotencyKey string) (Receipt, bool, error)

	Advance(ctx context.Context, scopeKey, idempotencyKey string, attempt int, to ReceiptState, output, evidence json.RawMessage) (Receipt, error)
}

func validateReceiptKey(receipt Receipt) error {
	if strings.TrimSpace(receipt.ScopeKey) == "" {
		return fmt.Errorf("%w: scopeKey 不能为空", ErrReceiptInvalid)
	}
	if strings.TrimSpace(receipt.IdempotencyKey) == "" {
		return fmt.Errorf("%w: idempotencyKey 不能为空", ErrReceiptInvalid)
	}
	if receipt.Attempt < 1 {
		return fmt.Errorf("%w: attempt 必须大于 0，实际=%d", ErrReceiptInvalid, receipt.Attempt)
	}
	return nil
}

func validateReceiptForPut(receipt Receipt) error {
	if err := validateReceiptKey(receipt); err != nil {
		return err
	}
	if !receipt.State.Valid() {
		return fmt.Errorf("%w: state=%q 非法", ErrReceiptInvalid, receipt.State)
	}
	if strings.TrimSpace(receipt.InvocationID) == "" {
		return fmt.Errorf("%w: invocationId 不能为空", ErrReceiptInvalid)
	}
	if strings.TrimSpace(receipt.ProviderID) == "" {
		return fmt.Errorf("%w: providerId 不能为空", ErrReceiptInvalid)
	}
	return nil
}

func nextReceiptState(from, to ReceiptState) error {
	if !to.Valid() {
		return fmt.Errorf("%w: 目标状态 %q 非法", ErrReceiptStateConflict, to)
	}
	switch {
	case from == ReceiptInvoked && to == ReceiptReceipted:
		return nil
	case from == ReceiptReceipted && to == ReceiptVerified:
		return nil
	}
	return fmt.Errorf("%w: 不允许从 %q 前进到 %q", ErrReceiptStateConflict, from, to)
}

func advanceReceipt(receipt Receipt, to ReceiptState, output, evidence json.RawMessage, now time.Time) (Receipt, error) {
	if err := nextReceiptState(receipt.State, to); err != nil {
		return Receipt{}, err
	}
	receipt.State = to
	if output != nil {
		receipt.Output = contract.CloneRaw(output)
	}
	if evidence != nil {
		receipt.Receipt = contract.CloneRaw(evidence)
	}
	receipt.UpdatedAt = now.UTC()
	return receipt.Clone(), nil
}

type MemoryReceiptStore struct {
	mu      sync.Mutex
	records map[string]map[int]Receipt
	now     func() time.Time
}

func NewMemoryReceiptStore() *MemoryReceiptStore {
	return &MemoryReceiptStore{
		records: make(map[string]map[int]Receipt),
		now:     func() time.Time { return time.Now().UTC() },
	}
}

func receiptStreamKey(scopeKey, idempotencyKey string) string {
	return strings.TrimSpace(scopeKey) + "\x1f" + strings.TrimSpace(idempotencyKey)
}

func (s *MemoryReceiptStore) Put(ctx context.Context, receipt Receipt) error {
	if err := ctxErr(ctx); err != nil {
		return err
	}
	if err := validateReceiptForPut(receipt); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	stream := receiptStreamKey(receipt.ScopeKey, receipt.IdempotencyKey)
	if attempts, exists := s.records[stream]; exists {
		if _, duplicated := attempts[receipt.Attempt]; duplicated {
			return fmt.Errorf("%w: scope=%q key=%q attempt=%d", ErrReceiptExists, receipt.ScopeKey, receipt.IdempotencyKey, receipt.Attempt)
		}
	}
	if s.records[stream] == nil {
		s.records[stream] = make(map[int]Receipt)
	}
	now := s.now()
	stored := receipt.Clone()
	if stored.CreatedAt.IsZero() {
		stored.CreatedAt = now
	}
	stored.UpdatedAt = now
	s.records[stream][stored.Attempt] = stored
	return nil
}

func (s *MemoryReceiptStore) Get(ctx context.Context, scopeKey, idempotencyKey string, attempt int) (Receipt, bool, error) {
	if err := ctxErr(ctx); err != nil {
		return Receipt{}, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	attempts, exists := s.records[receiptStreamKey(scopeKey, idempotencyKey)]
	if !exists {
		return Receipt{}, false, nil
	}
	receipt, found := attempts[attempt]
	if !found {
		return Receipt{}, false, nil
	}
	return receipt.Clone(), true, nil
}

func (s *MemoryReceiptStore) Latest(ctx context.Context, scopeKey, idempotencyKey string) (Receipt, bool, error) {
	if err := ctxErr(ctx); err != nil {
		return Receipt{}, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	attempts, exists := s.records[receiptStreamKey(scopeKey, idempotencyKey)]
	if !exists {
		return Receipt{}, false, nil
	}
	latest := 0
	for attempt := range attempts {
		if attempt > latest {
			latest = attempt
		}
	}
	if latest == 0 {
		return Receipt{}, false, nil
	}
	return attempts[latest].Clone(), true, nil
}

func (s *MemoryReceiptStore) Advance(ctx context.Context, scopeKey, idempotencyKey string, attempt int, to ReceiptState, output, evidence json.RawMessage) (Receipt, error) {
	if err := ctxErr(ctx); err != nil {
		return Receipt{}, err
	}
	if err := validateReceiptKey(Receipt{ScopeKey: scopeKey, IdempotencyKey: idempotencyKey, Attempt: attempt}); err != nil {
		return Receipt{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	stream := receiptStreamKey(scopeKey, idempotencyKey)
	attempts, exists := s.records[stream]
	if !exists {
		return Receipt{}, fmt.Errorf("%w: scope=%q key=%q attempt=%d 不存在", ErrReceiptStateConflict, scopeKey, idempotencyKey, attempt)
	}
	current, exists := attempts[attempt]
	if !exists {
		return Receipt{}, fmt.Errorf("%w: scope=%q key=%q attempt=%d 不存在", ErrReceiptStateConflict, scopeKey, idempotencyKey, attempt)
	}
	advanced, err := advanceReceipt(current, to, output, evidence, s.now())
	if err != nil {
		return Receipt{}, err
	}
	attempts[attempt] = advanced
	return advanced.Clone(), nil
}

type SQLiteReceiptStore struct {
	db  *sql.DB
	now func() time.Time
}

func NewSQLiteReceiptStore(db *sql.DB) (*SQLiteReceiptStore, error) {
	if db == nil {
		return nil, errors.New("providerrouter: SQLite 回执存储需要非空 *sql.DB")
	}
	if _, err := db.ExecContext(context.Background(), ReceiptSchema); err != nil {
		return nil, fmt.Errorf("providerrouter: 初始化回执表 kernel_provider_receipts 失败: %w", err)
	}
	if _, err := db.ExecContext(context.Background(), receiptFingerprintSchema); err != nil {
		return nil, fmt.Errorf("providerrouter: 初始化回执指纹表 kernel_provider_attempt_fingerprints 失败: %w", err)
	}
	return &SQLiteReceiptStore{db: db, now: func() time.Time { return time.Now().UTC() }}, nil
}

func (s *SQLiteReceiptStore) Put(ctx context.Context, receipt Receipt) error {
	if err := ctxErr(ctx); err != nil {
		return err
	}
	if err := validateReceiptForPut(receipt); err != nil {
		return err
	}
	now := s.now()
	createdAt := receipt.CreatedAt
	if createdAt.IsZero() {
		createdAt = now
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO kernel_provider_receipts(scope_key,idempotency_key,attempt,invocation_id,service_id,provider_id,state,output,receipt,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		strings.TrimSpace(receipt.ScopeKey), strings.TrimSpace(receipt.IdempotencyKey), receipt.Attempt,
		receipt.InvocationID, receipt.ServiceID, receipt.ProviderID, string(receipt.State),
		[]byte(receipt.Output), []byte(receipt.Receipt),
		createdAt.UTC().Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return fmt.Errorf("%w: scope=%q key=%q attempt=%d: %w", ErrReceiptExists, receipt.ScopeKey, receipt.IdempotencyKey, receipt.Attempt, err)
		}
		return fmt.Errorf("providerrouter: 写入回执失败 scope=%q key=%q attempt=%d: %w", receipt.ScopeKey, receipt.IdempotencyKey, receipt.Attempt, err)
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO kernel_provider_attempt_fingerprints(scope_key,idempotency_key,attempt,service_id,contract_hash,input_digest) VALUES(?,?,?,?,?,?)`,
		strings.TrimSpace(receipt.ScopeKey), strings.TrimSpace(receipt.IdempotencyKey), receipt.Attempt,
		strings.TrimSpace(receipt.ServiceID), strings.TrimSpace(receipt.ContractHash), strings.TrimSpace(receipt.InputDigest)); err != nil {
		return fmt.Errorf("providerrouter: 写入回执指纹失败 scope=%q key=%q attempt=%d: %w", receipt.ScopeKey, receipt.IdempotencyKey, receipt.Attempt, err)
	}
	return nil
}

func (s *SQLiteReceiptStore) Get(ctx context.Context, scopeKey, idempotencyKey string, attempt int) (Receipt, bool, error) {
	if err := ctxErr(ctx); err != nil {
		return Receipt{}, false, err
	}
	row := s.db.QueryRowContext(ctx,
		`SELECT r.scope_key,r.idempotency_key,r.attempt,r.invocation_id,r.service_id,r.provider_id,r.state,r.output,r.receipt,r.created_at,r.updated_at,f.contract_hash,f.input_digest
FROM kernel_provider_receipts r
LEFT JOIN kernel_provider_attempt_fingerprints f
ON f.scope_key=r.scope_key AND f.idempotency_key=r.idempotency_key AND f.attempt=r.attempt
WHERE r.scope_key=? AND r.idempotency_key=? AND r.attempt=?`,
		strings.TrimSpace(scopeKey), strings.TrimSpace(idempotencyKey), attempt)
	receipt, err := scanReceipt(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Receipt{}, false, nil
	}
	if err != nil {
		return Receipt{}, false, fmt.Errorf("providerrouter: 读取回执失败 scope=%q key=%q attempt=%d: %w", scopeKey, idempotencyKey, attempt, err)
	}
	return receipt, true, nil
}

func (s *SQLiteReceiptStore) Latest(ctx context.Context, scopeKey, idempotencyKey string) (Receipt, bool, error) {
	if err := ctxErr(ctx); err != nil {
		return Receipt{}, false, err
	}
	row := s.db.QueryRowContext(ctx,
		`SELECT r.scope_key,r.idempotency_key,r.attempt,r.invocation_id,r.service_id,r.provider_id,r.state,r.output,r.receipt,r.created_at,r.updated_at,f.contract_hash,f.input_digest
FROM kernel_provider_receipts r
LEFT JOIN kernel_provider_attempt_fingerprints f
ON f.scope_key=r.scope_key AND f.idempotency_key=r.idempotency_key AND f.attempt=r.attempt
WHERE r.scope_key=? AND r.idempotency_key=? ORDER BY r.attempt DESC LIMIT 1`,
		strings.TrimSpace(scopeKey), strings.TrimSpace(idempotencyKey))
	receipt, err := scanReceipt(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Receipt{}, false, nil
	}
	if err != nil {
		return Receipt{}, false, fmt.Errorf("providerrouter: 读取最新回执失败 scope=%q key=%q: %w", scopeKey, idempotencyKey, err)
	}
	return receipt, true, nil
}

func (s *SQLiteReceiptStore) Advance(ctx context.Context, scopeKey, idempotencyKey string, attempt int, to ReceiptState, output, evidence json.RawMessage) (Receipt, error) {
	if err := ctxErr(ctx); err != nil {
		return Receipt{}, err
	}
	if err := validateReceiptKey(Receipt{ScopeKey: scopeKey, IdempotencyKey: idempotencyKey, Attempt: attempt}); err != nil {
		return Receipt{}, err
	}
	current, found, err := s.Get(ctx, scopeKey, idempotencyKey, attempt)
	if err != nil {
		return Receipt{}, err
	}
	if !found {
		return Receipt{}, fmt.Errorf("%w: scope=%q key=%q attempt=%d 不存在", ErrReceiptStateConflict, scopeKey, idempotencyKey, attempt)
	}
	advanced, err := advanceReceipt(current, to, output, evidence, s.now())
	if err != nil {
		return Receipt{}, err
	}
	result, err := s.db.ExecContext(ctx,
		`UPDATE kernel_provider_receipts SET state=?,output=?,receipt=?,updated_at=? WHERE scope_key=? AND idempotency_key=? AND attempt=? AND state=?`,
		string(advanced.State), []byte(advanced.Output), []byte(advanced.Receipt), advanced.UpdatedAt.Format(time.RFC3339Nano),
		advanced.ScopeKey, advanced.IdempotencyKey, advanced.Attempt, string(current.State))
	if err != nil {
		return Receipt{}, fmt.Errorf("providerrouter: 更新回执状态失败 scope=%q key=%q attempt=%d: %w", scopeKey, idempotencyKey, attempt, err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return Receipt{}, fmt.Errorf("providerrouter: 读取回执更新行数失败 scope=%q key=%q attempt=%d: %w", scopeKey, idempotencyKey, attempt, err)
	}
	if changed != 1 {
		return Receipt{}, fmt.Errorf("%w: scope=%q key=%q attempt=%d 期望状态 %q 已被并发变更", ErrReceiptStateConflict, scopeKey, idempotencyKey, attempt, current.State)
	}
	return advanced.Clone(), nil
}

type receiptScanner interface {
	Scan(dest ...any) error
}

func scanReceipt(scanner receiptScanner) (Receipt, error) {
	var (
		receipt      Receipt
		state        string
		output       []byte
		evidence     []byte
		createdAt    string
		updatedAt    string
		contractHash sql.NullString
		inputDigest  sql.NullString
	)
	if err := scanner.Scan(
		&receipt.ScopeKey, &receipt.IdempotencyKey, &receipt.Attempt,
		&receipt.InvocationID, &receipt.ServiceID, &receipt.ProviderID,
		&state, &output, &evidence, &createdAt, &updatedAt,
		&contractHash, &inputDigest,
	); err != nil {
		return Receipt{}, err
	}
	receipt.ContractHash = contractHash.String
	receipt.InputDigest = inputDigest.String
	receipt.State = ReceiptState(state)
	if !receipt.State.Valid() {
		return Receipt{}, fmt.Errorf("%w: state=%q 非法", ErrReceiptInvalid, state)
	}
	receipt.Output = contract.CloneRaw(output)
	receipt.Receipt = contract.CloneRaw(evidence)
	if parsed, err := time.Parse(time.RFC3339Nano, createdAt); err == nil {
		receipt.CreatedAt = parsed.UTC()
	}
	if parsed, err := time.Parse(time.RFC3339Nano, updatedAt); err == nil {
		receipt.UpdatedAt = parsed.UTC()
	}
	return receipt, nil
}

func ctxErr(ctx context.Context) error {
	if ctx == nil {
		return errors.New("providerrouter: 缺少 context")
	}
	return ctx.Err()
}

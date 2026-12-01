package providerrouter

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func receiptFixture(attempt int) Receipt {
	return Receipt{
		ScopeKey:       "space-a",
		IdempotencyKey: "key-1",
		Attempt:        attempt,
		InvocationID:   "inv-1",
		ServiceID:      "svc.chat",
		ProviderID:     "provider.a",
		State:          ReceiptInvoked,
	}
}

func runReceiptStoreContract(t *testing.T, store ReceiptStore) {
	t.Helper()
	ctx := context.Background()

	if _, found, err := store.Get(ctx, "space-a", "key-1", 1); err != nil || found {
		t.Fatalf("空账本不应有记录: found=%v err=%v", found, err)
	}
	if _, found, err := store.Latest(ctx, "space-a", "key-1"); err != nil || found {
		t.Fatalf("空账本不应有最新记录: found=%v err=%v", found, err)
	}

	if err := store.Put(ctx, receiptFixture(1)); err != nil {
		t.Fatalf("写入回执失败: %v", err)
	}
	if err := store.Put(ctx, receiptFixture(1)); !errors.Is(err, ErrReceiptExists) {
		t.Fatalf("重复主键必须拒绝覆盖，实际=%v", err)
	}

	stored, found, err := store.Get(ctx, "space-a", "key-1", 1)
	if err != nil || !found {
		t.Fatalf("读取回执失败: found=%v err=%v", found, err)
	}
	if stored.State != ReceiptInvoked || stored.ProviderID != "provider.a" {
		t.Fatalf("回执内容不正确: %+v", stored)
	}
	if stored.CreatedAt.IsZero() || stored.UpdatedAt.IsZero() {
		t.Fatalf("回执时间戳不能为零值: %+v", stored)
	}

	if _, err := store.Advance(ctx, "space-a", "key-1", 1, ReceiptVerified, nil, json.RawMessage(`"e"`)); !errors.Is(err, ErrReceiptStateConflict) {
		t.Fatalf("invoked 不得直接跳到 verified，实际=%v", err)
	}

	receipted, err := store.Advance(ctx, "space-a", "key-1", 1, ReceiptReceipted, json.RawMessage(`{"ok":true}`), json.RawMessage(`"effect-1"`))
	if err != nil {
		t.Fatalf("推进到 receipted 失败: %v", err)
	}
	if receipted.State != ReceiptReceipted || string(receipted.Output) != `{"ok":true}` || string(receipted.Receipt) != `"effect-1"` {
		t.Fatalf("receipted 记录不正确: %+v", receipted)
	}

	if _, err := store.Advance(ctx, "space-a", "key-1", 1, ReceiptInvoked, nil, nil); !errors.Is(err, ErrReceiptStateConflict) {
		t.Fatalf("状态不得倒退，实际=%v", err)
	}

	verified, err := store.Advance(ctx, "space-a", "key-1", 1, ReceiptVerified, nil, json.RawMessage(`"verified-1"`))
	if err != nil {
		t.Fatalf("推进到 verified 失败: %v", err)
	}
	if verified.State != ReceiptVerified {
		t.Fatalf("verified 记录不正确: %+v", verified)
	}

	latest, found, err := store.Latest(ctx, "space-a", "key-1")
	if err != nil || !found || latest.State != ReceiptVerified {
		t.Fatalf("最新记录不正确: found=%v err=%v latest=%+v", found, err, latest)
	}

	if err := store.Put(ctx, receiptFixture(2)); err != nil {
		t.Fatalf("写入第二次尝试失败: %v", err)
	}
	latest, found, err = store.Latest(ctx, "space-a", "key-1")
	if err != nil || !found || latest.Attempt != 2 {
		t.Fatalf("最新记录应指向 attempt=2: found=%v err=%v latest=%+v", found, err, latest)
	}

	if _, err := store.Advance(ctx, "space-a", "key-1", 9, ReceiptReceipted, nil, nil); !errors.Is(err, ErrReceiptStateConflict) {
		t.Fatalf("不存在的 attempt 不得推进，实际=%v", err)
	}
}

func TestMemoryReceiptStoreContract(t *testing.T) {
	store := NewMemoryReceiptStore()
	runReceiptStoreContract(t, store)
}

func TestMemoryReceiptStoreIsolatesStreams(t *testing.T) {
	store := NewMemoryReceiptStore()
	ctx := context.Background()
	if err := store.Put(ctx, receiptFixture(1)); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	other := receiptFixture(1)
	other.ScopeKey = "space-b"
	if err := store.Put(ctx, other); err != nil {
		t.Fatalf("不同作用域应允许同幂等键: %v", err)
	}
	if _, found, err := store.Get(ctx, "space-b", "key-1", 1); err != nil || !found {
		t.Fatalf("独立作用域记录缺失: found=%v err=%v", found, err)
	}
}

func TestMemoryReceiptStoreRejectsInvalidPut(t *testing.T) {
	store := NewMemoryReceiptStore()
	ctx := context.Background()

	missingScope := receiptFixture(1)
	missingScope.ScopeKey = " "
	if err := store.Put(ctx, missingScope); !errors.Is(err, ErrReceiptInvalid) {
		t.Fatalf("缺少 scopeKey 必须拒绝，实际=%v", err)
	}

	badAttempt := receiptFixture(0)
	badAttempt.Attempt = 0
	if err := store.Put(ctx, badAttempt); !errors.Is(err, ErrReceiptInvalid) {
		t.Fatalf("非法 attempt 必须拒绝，实际=%v", err)
	}

	badState := receiptFixture(1)
	badState.State = "settled"
	if err := store.Put(ctx, badState); !errors.Is(err, ErrReceiptInvalid) {
		t.Fatalf("非法状态必须拒绝，实际=%v", err)
	}
}

func openTestSQLite(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "kernel.db"))
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestSQLiteReceiptStoreContract(t *testing.T) {
	db := openTestSQLite(t)
	store, err := NewSQLiteReceiptStore(db)
	if err != nil {
		t.Fatalf("构造 SQLite 回执存储失败: %v", err)
	}
	runReceiptStoreContract(t, store)
}

func TestSQLiteReceiptStoreSchemaIsIdempotent(t *testing.T) {
	db := openTestSQLite(t)
	if _, err := NewSQLiteReceiptStore(db); err != nil {
		t.Fatalf("首次建表失败: %v", err)
	}
	if _, err := NewSQLiteReceiptStore(db); err != nil {
		t.Fatalf("重复建表必须幂等: %v", err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='kernel_provider_receipts'`).Scan(&count); err != nil {
		t.Fatalf("查询表失败: %v", err)
	}
	if count != 1 {
		t.Fatalf("kernel_provider_receipts 表数量应为 1，实际=%d", count)
	}
}

func TestSQLiteReceiptStoreRejectsNilDB(t *testing.T) {
	if _, err := NewSQLiteReceiptStore(nil); err == nil {
		t.Fatal("nil *sql.DB 必须被拒绝")
	}
}

func TestSQLiteReceiptStorePersistsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kernel.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	store, err := NewSQLiteReceiptStore(db)
	if err != nil {
		t.Fatalf("构造存储失败: %v", err)
	}
	ctx := context.Background()
	if err := store.Put(ctx, receiptFixture(1)); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	if _, err := store.Advance(ctx, "space-a", "key-1", 1, ReceiptReceipted, json.RawMessage(`{"n":2}`), nil); err != nil {
		t.Fatalf("推进失败: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("关闭库失败: %v", err)
	}

	reopened, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("重开库失败: %v", err)
	}
	defer func() { _ = reopened.Close() }()
	restored, err := NewSQLiteReceiptStore(reopened)
	if err != nil {
		t.Fatalf("重建存储失败: %v", err)
	}
	receipt, found, err := restored.Get(ctx, "space-a", "key-1", 1)
	if err != nil || !found {
		t.Fatalf("重开后读取失败: found=%v err=%v", found, err)
	}
	if receipt.State != ReceiptReceipted || string(receipt.Output) != `{"n":2}` {
		t.Fatalf("重开后回执不正确: %+v", receipt)
	}
	if receipt.UpdatedAt.Before(receipt.CreatedAt) {
		t.Fatalf("updatedAt 早于 createdAt: %+v", receipt)
	}
	if receipt.UpdatedAt.IsZero() {
		t.Fatalf("updatedAt 必须可解析，实际为零值: %+v", receipt)
	}
}

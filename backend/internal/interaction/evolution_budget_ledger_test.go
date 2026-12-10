package interaction

import (
	"errors"
	"fmt"
	"sync"
	"testing"
)

func ledgerTestScope(key string) BudgetScope {
	return BudgetScope{Kind: BudgetScopeTarget, Key: key}
}

func TestEvolutionBudgetLedgerConcurrentReserveNeverOvercommits(t *testing.T) {
	ledger := NewEvolutionBudgetLedger()
	scope := ledgerTestScope("target-a")
	if _, err := ledger.EnsureAccount(scope, 5); err != nil {
		t.Fatalf("ensure account: %v", err)
	}
	const contenders = 32
	var wg sync.WaitGroup
	results := make(chan error, contenders)
	for i := 0; i < contenders; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			err := ledger.Reserve(fmt.Sprintf("res-%d", index), []BudgetReservationEntry{{Scope: scope, Amount: 1}})
			results <- err
		}(i)
	}
	wg.Wait()
	close(results)
	successes := 0
	failures := 0
	for err := range results {
		if err == nil {
			successes++
			continue
		}
		if errors.Is(err, ErrEvolutionBudget) {
			failures++
			continue
		}
		t.Fatalf("unexpected reserve error: %v", err)
	}
	if successes != 5 || failures != contenders-5 {
		t.Fatalf("reserve admission mismatch: success=%d failure=%d", successes, failures)
	}
	account, ok := ledger.Account(scope)
	if !ok {
		t.Fatal("account missing")
	}
	if account.Reserved != 5 || account.Used != 0 {
		t.Fatalf("reserved usage overcommitted: %+v", account)
	}
	if account.Available() != 0 || !account.Exhausted() {
		t.Fatalf("exhaustion not observable: available=%d", account.Available())
	}
}

func TestEvolutionBudgetLedgerKnownSettlementReleasesRemainder(t *testing.T) {
	ledger := NewEvolutionBudgetLedger()
	scope := ledgerTestScope("target-known")
	if _, err := ledger.EnsureAccount(scope, 4); err != nil {
		t.Fatal(err)
	}
	if err := ledger.Reserve("res-known", []BudgetReservationEntry{{Scope: scope, Amount: 4}}); err != nil {
		t.Fatal(err)
	}
	if err := ledger.Settle("res-known", BudgetSettlementKnown, 1); err != nil {
		t.Fatalf("settle known: %v", err)
	}
	account, _ := ledger.Account(scope)
	if account.Used != 1 || account.Reserved != 0 || account.Unknown != 0 {
		t.Fatalf("known settlement mismatch: %+v", account)
	}
	if account.Available() != 3 {
		t.Fatalf("remainder not released: %+v", account)
	}
	reservation := ledger.reservations["res-known"]
	if reservation.State != BudgetReservationSettled || reservation.Unknown {
		t.Fatalf("reservation state mismatch: %+v", reservation)
	}
}

func TestEvolutionBudgetLedgerUnknownSettlementIsConservative(t *testing.T) {
	ledger := NewEvolutionBudgetLedger()
	scope := ledgerTestScope("target-unknown")
	if _, err := ledger.EnsureAccount(scope, 2); err != nil {
		t.Fatal(err)
	}
	if err := ledger.Reserve("res-unknown", []BudgetReservationEntry{{Scope: scope, Amount: 2}}); err != nil {
		t.Fatal(err)
	}
	if err := ledger.Settle("res-unknown", BudgetSettlementUnknown, 0); err != nil {
		t.Fatalf("settle unknown: %v", err)
	}
	account, _ := ledger.Account(scope)
	if account.Used != 2 || account.Reserved != 0 || account.Unknown != 1 {
		t.Fatalf("unknown settlement must consume full reservation: %+v", account)
	}
	if !account.Exhausted() {
		t.Fatalf("unknown cost must not be treated as sufficient budget: %+v", account)
	}
	if err := ledger.Reserve("res-after-unknown", []BudgetReservationEntry{{Scope: scope, Amount: 1}}); !errors.Is(err, ErrEvolutionBudget) {
		t.Fatalf("reserve after unknown exhaustion must fail: %v", err)
	}
}

func TestEvolutionBudgetLedgerReleaseReturnsCapacity(t *testing.T) {
	ledger := NewEvolutionBudgetLedger()
	scope := ledgerTestScope("target-release")
	if _, err := ledger.EnsureAccount(scope, 1); err != nil {
		t.Fatal(err)
	}
	if err := ledger.Reserve("res-release", []BudgetReservationEntry{{Scope: scope, Amount: 1}}); err != nil {
		t.Fatal(err)
	}
	if err := ledger.Settle("res-release", BudgetSettlementRelease, 0); err != nil {
		t.Fatalf("release: %v", err)
	}
	account, _ := ledger.Account(scope)
	if account.Used != 0 || account.Reserved != 0 {
		t.Fatalf("release must return capacity without usage: %+v", account)
	}
	if err := ledger.Reserve("res-after-release", []BudgetReservationEntry{{Scope: scope, Amount: 1}}); err != nil {
		t.Fatalf("capacity not restored after release: %v", err)
	}
}

func TestEvolutionBudgetLedgerSetLimitGuardsCommittedUsage(t *testing.T) {
	ledger := NewEvolutionBudgetLedger()
	scope := ledgerTestScope("target-limit")
	if _, err := ledger.EnsureAccount(scope, 5); err != nil {
		t.Fatal(err)
	}
	if err := ledger.Reserve("res-limit", []BudgetReservationEntry{{Scope: scope, Amount: 2}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.SetLimit(scope, 1); !errors.Is(err, ErrEvolutionBudget) {
		t.Fatalf("limit below committed usage must be rejected: %v", err)
	}
	account, err := ledger.SetLimit(scope, 8)
	if err != nil {
		t.Fatalf("raise limit: %v", err)
	}
	if account.Limit != 8 || account.Available() != 6 {
		t.Fatalf("raised limit not applied: %+v", account)
	}
	if err := ledger.Settle("res-limit", BudgetSettlementRelease, 0); err != nil {
		t.Fatal(err)
	}
	if err := ledger.Reserve("res-raised", []BudgetReservationEntry{{Scope: scope, Amount: 6}}); err != nil {
		t.Fatalf("raised capacity unavailable: %v", err)
	}
}

func TestEvolutionBudgetStateRoundTripAndStaleReservationReconcile(t *testing.T) {
	ledger := NewEvolutionBudgetLedger()
	scope := ledgerTestScope("target-roundtrip")
	if _, err := ledger.EnsureAccount(scope, 10); err != nil {
		t.Fatal(err)
	}
	if err := ledger.Reserve("res-settled", []BudgetReservationEntry{{Scope: scope, Amount: 3}}); err != nil {
		t.Fatal(err)
	}
	if err := ledger.Settle("res-settled", BudgetSettlementUnknown, 0); err != nil {
		t.Fatal(err)
	}
	if err := ledger.Reserve("res-orphan", []BudgetReservationEntry{{Scope: scope, Amount: 2}}); err != nil {
		t.Fatal(err)
	}
	state := ledger.State()
	if err := state.Validate(); err != nil {
		t.Fatalf("state invalid: %v", err)
	}
	firstDigest := state.Digest()
	restored, err := RestoreEvolutionBudgetLedger(state)
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	account, _ := restored.Account(scope)
	if account.Used != 3 || account.Reserved != 2 || account.Unknown != 1 {
		t.Fatalf("restored accounting mismatch: %+v", account)
	}
	if restored.State().Digest() != firstDigest {
		t.Fatalf("digest unstable across restore: %s vs %s", firstDigest, restored.State().Digest())
	}
	released, err := restored.ReleaseStaleReservations()
	if err != nil {
		t.Fatalf("reconcile stale reservations: %v", err)
	}
	if released != 1 {
		t.Fatalf("expected exactly one stale reservation released, got %d", released)
	}
	account, _ = restored.Account(scope)
	if account.Used != 3 || account.Reserved != 0 {
		t.Fatalf("stale reservation release mismatch: %+v", account)
	}
	if again, err := restored.ReleaseStaleReservations(); err != nil || again != 0 {
		t.Fatalf("stale reconcile must be idempotent: released=%d err=%v", again, err)
	}
}

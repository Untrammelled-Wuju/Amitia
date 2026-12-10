package lifecycle

import "testing"

func TestBreakerTableCellsExposeAuthoritativeState(t *testing.T) {
	table := NewBreakerTable()
	if got := table.Cells(); len(got) != 0 {
		t.Fatalf("empty table cells=%d", len(got))
	}
	if err := table.Open("global:strategy", "amitia.rsi", "notes.summarize", "crash"); err != nil {
		t.Fatalf("open: %v", err)
	}
	cells := table.Cells()
	if len(cells) != 1 {
		t.Fatalf("cells=%d want 1", len(cells))
	}
	cell := cells[0]
	if cell.ScopeKey != "global:strategy" || cell.ServiceID != "amitia.rsi" || cell.ProviderID != "notes.summarize" {
		t.Fatalf("cell identity=%+v", cell)
	}
	if cell.State != BreakerOpen || cell.Reason != "crash" || cell.Opens != 1 {
		t.Fatalf("cell state=%+v", cell)
	}
	if err := table.Reset("global:strategy", "amitia.rsi", "notes.summarize"); err != nil {
		t.Fatalf("reset: %v", err)
	}
	after := table.Cells()
	if len(after) != 1 || after[0].State != BreakerClosed || after[0].Opens != 1 {
		t.Fatalf("after reset=%+v", after)
	}

	var nilTable *BreakerTable
	if nilTable.Cells() != nil {
		t.Fatal("nil table must return nil cells")
	}
}

func TestBreakerTableRestorePreservesOpenAndClosedWithOpens(t *testing.T) {
	table := NewBreakerTable()
	if err := table.Restore([]FuseCell{
		{ScopeKey: "global:strategy", ServiceID: "amitia.rsi", ProviderID: "core.strategy", State: BreakerOpen, Reason: "crash", Opens: 2},
		{ScopeKey: "global:strategy", ServiceID: "amitia.rsi", ProviderID: "notes.summarize", State: BreakerClosed, Reason: "", Opens: 3},
	}); err != nil {
		t.Fatalf("restore: %v", err)
	}
	state, _ := table.State("global:strategy", "amitia.rsi", "core.strategy")
	if state != BreakerOpen || table.Opens("global:strategy", "amitia.rsi", "core.strategy") != 2 {
		t.Fatalf("open cell restore: state=%s opens=%d", state, table.Opens("global:strategy", "amitia.rsi", "core.strategy"))
	}
	closedState, _ := table.State("global:strategy", "amitia.rsi", "notes.summarize")
	if closedState != BreakerClosed || table.Opens("global:strategy", "amitia.rsi", "notes.summarize") != 3 {
		t.Fatalf("closed-with-opens restore: state=%s opens=%d", closedState, table.Opens("global:strategy", "amitia.rsi", "notes.summarize"))
	}
	if _, reason := table.State("global:strategy", "amitia.rsi", "core.strategy"); reason != "crash" {
		t.Fatalf("reason lost on restore: %q", reason)
	}

	if err := table.Restore([]FuseCell{{ServiceID: "amitia.rsi", ProviderID: "cap.x"}}); err == nil {
		t.Fatal("incomplete identity must be rejected")
	}
}

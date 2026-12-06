package interaction

import (
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/u-ai/backend/internal/migration"
	"gorm.io/gorm"
)

func prepareEvolutionTestDatabase(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := migration.ApplyBaseline(db); err != nil {
		t.Fatal(err)
	}
}

func TestEvolutionStorageRejectsMissingSchemaWithoutChanges(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewPersistentEvolutionStore(db); err == nil || !strings.Contains(err.Error(), "no such table: rsi_evolution_goals") {
		t.Fatalf("missing goal table must preserve SQLite error: %v", err)
	}
	if _, err := NewPersistentEvolutionBuildWorkspace(db); err == nil || !strings.Contains(err.Error(), "no such table: rsi_evolution_artifacts") {
		t.Fatalf("missing artifact table must preserve SQLite error: %v", err)
	}
	if _, err := NewEvolutionSearchTraceStore(db); err == nil || !strings.Contains(err.Error(), "no such table: rsi_evolution_search_traces") {
		t.Fatalf("missing trace table must preserve SQLite error: %v", err)
	}
	var count int64
	if err := db.Raw("SELECT COUNT(*) FROM sqlite_master WHERE type = 'table'").Scan(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("validation created %d tables", count)
	}
}

func TestEvolutionStorageUsesCurrentBaseline(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	prepareEvolutionTestDatabase(t, db)
	if _, err := NewPersistentEvolutionStore(db); err != nil {
		t.Fatal(err)
	}
	if _, err := NewPersistentEvolutionBuildWorkspace(db); err != nil {
		t.Fatal(err)
	}
}

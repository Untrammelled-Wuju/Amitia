package migration

import (
	"path/filepath"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestEnsureRSIMetaStateColumns(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "baseline.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TABLE rsi_meta_states (id TEXT PRIMARY KEY, active_policy_json TEXT NOT NULL, baseline_policy_json TEXT NOT NULL, search_trace_json TEXT NOT NULL, last_adjudication_json TEXT NOT NULL, rollbacks_count INTEGER NOT NULL, revision INTEGER NOT NULL, updated_at DATETIME NOT NULL)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := ensureRSIMetaStateColumns(db); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"vetoed_policies_json", "no_gain_rounds"} {
		if !db.Migrator().HasColumn("rsi_meta_states", name) {
			t.Fatalf("missing migrated column %s", name)
		}
	}
	if err := ensureRSIMetaStateColumns(db); err != nil {
		t.Fatalf("migration must be idempotent: %v", err)
	}
}

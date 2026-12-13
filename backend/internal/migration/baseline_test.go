package migration

import (
	"path/filepath"
	"testing"

	"github.com/u-ai/backend/internal/desktoppet/installation"
	"github.com/u-ai/backend/internal/desktoppet/installation/binding"
	"github.com/u-ai/backend/internal/desktoppet/installation/desired"
	"github.com/u-ai/backend/internal/desktoppet/installation/journal"
	"github.com/u-ai/backend/internal/desktoppet/installation/operation"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestBaselineScopesDesktopPetStateAndBindingToInstallation(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "baseline.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := ApplyBaseline(db); err != nil {
		t.Fatal(err)
	}
	repo := installation.NewRepository(db, nil)
	for _, id := range []string{"first", "second"} {
		if _, err := repo.UpsertRuntimeDesiredStateCAS(db, "space", "device", &desired.RuntimeDesiredState{
			SpaceID: "space", DeviceID: "device", InstallationID: id, DesiredRevision: 1, DesiredEnabled: true,
		}, -1); err != nil {
			t.Fatalf("write state for %s: %v", id, err)
		}
	}
	for _, id := range []string{"first", "second"} {
		if err := repo.UpsertActiveBindingTx(db, &binding.DeviceActiveInstallationBinding{
			SpaceID: "space", DeviceID: "device", InstallationID: id,
		}); err != nil {
			t.Fatalf("write binding for %s: %v", id, err)
		}
	}
	if err := repo.DeleteActiveBindingTx(db, "space", "device", "first"); err != nil {
		t.Fatal(err)
	}
	state, err := repo.GetRuntimeDesiredStateTx(db, "space", "device", "second")
	if err != nil || state == nil || !state.DesiredEnabled {
		t.Fatalf("second desired state was not retained: %+v, %v", state, err)
	}
	bound, err := repo.GetActiveBindingForSpaceDeviceTx(db, "space", "device", "second")
	if err != nil || bound.InstallationID != "second" {
		t.Fatalf("second binding was not retained: %+v, %v", bound, err)
	}
}

func TestEnsureDesktopPetInstallationOperationColumns(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "baseline.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TABLE desktop_pet_installation_operations (id TEXT PRIMARY KEY, operation_type TEXT, space_id TEXT, device_id TEXT, installation_id TEXT, pet_id TEXT, target_release_id TEXT, idempotency_key TEXT, request_hash TEXT, stage TEXT, status TEXT, attempt_number INTEGER, lease_owner TEXT, lease_expires_at TEXT, error_code TEXT, error_message TEXT, created_at TEXT, started_at TEXT, updated_at TEXT, completed_at TEXT)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TABLE desktop_pet_installation_commit_journals (id TEXT PRIMARY KEY, operation_id TEXT, installation_id TEXT, space_id TEXT, device_id TEXT, target_release_id TEXT, staging_path_key TEXT, published_path_key TEXT, trash_path_key TEXT, error_code TEXT, error_message TEXT, created_at TEXT, updated_at TEXT)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TABLE desktop_pet_installation_switch_journals (id TEXT PRIMARY KEY, operation_id TEXT, space_id TEXT, device_id TEXT, old_installation_id TEXT, new_installation_id TEXT, old_desired_revision INTEGER, new_desired_revision INTEGER, created_at TEXT, updated_at TEXT)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := ensureDesktopPetInstallationOperationColumns(db); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"runtime_id", "source_release_id", "execution_id", "heartbeat_at", "desired_revision"} {
		if !db.Migrator().HasColumn("desktop_pet_installation_operations", name) {
			t.Fatalf("missing migrated column %s", name)
		}
	}
	for table, names := range map[string][]string{
		"desktop_pet_installation_commit_journals": {"runtime_id", "pet_id", "source_release_id", "stage", "status", "execution_id", "expected_old_status", "rollback_path_key"},
		"desktop_pet_installation_switch_journals": {"runtime_id", "old_binding_revision", "new_binding_revision", "old_release_id", "new_release_id", "stage", "status", "execution_id", "expected_old_stage", "error_code", "error_message"},
	} {
		for _, name := range names {
			if !db.Migrator().HasColumn(table, name) {
				t.Fatalf("missing migrated column %s.%s", table, name)
			}
		}
	}
	if err := ensureDesktopPetInstallationOperationColumns(db); err != nil {
		t.Fatalf("migration must be idempotent: %v", err)
	}
}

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

func TestBaselineSupportsDesktopPetInstallationPersistence(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "baseline.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := ApplyBaseline(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&operation.InstallationOperation{
		ID:              "operation",
		OperationType:   "install",
		SpaceID:         "space",
		DeviceID:        "device",
		RuntimeID:       "runtime",
		InstallationID:  "installation",
		PetID:           "pet",
		SourceReleaseID: "source",
		TargetReleaseID: "target",
		IdempotencyKey:  "operation",
		RequestHash:     "hash",
		Status:          "created",
		Stage:           "created",
		AttemptNumber:   1,
		ExecutionID:     "execution",
		LeaseOwner:      "owner",
		LeaseExpiresAt:  "2030-01-01T00:00:00Z",
		HeartbeatAt:     "2030-01-01T00:00:00Z",
		DesiredRevision: 1,
		CreatedAt:       "2030-01-01T00:00:00Z",
		UpdatedAt:       "2030-01-01T00:00:00Z",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&journal.InstallationCommitJournal{
		ID:                "commit",
		OperationID:       "operation",
		SpaceID:           "space",
		DeviceID:          "device",
		RuntimeID:         "runtime",
		InstallationID:    "installation",
		PetID:             "pet",
		SourceReleaseID:   "source",
		TargetReleaseID:   "target",
		Stage:             journal.JournalStageReleaseVerified,
		Status:            "active",
		ExecutionID:       "execution",
		ExpectedOldStatus: "installed",
		StagingPathKey:    "staging",
		RollbackPathKey:   "rollback",
		PublishedPathKey:  "published",
		TrashPathKey:      "trash",
		CreatedAt:         "2030-01-01T00:00:00Z",
		UpdatedAt:         "2030-01-01T00:00:00Z",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&journal.InstallationSwitchJournal{
		ID:                 "switch",
		OperationID:        "operation",
		SpaceID:            "space",
		DeviceID:           "device",
		RuntimeID:          "runtime",
		OldInstallationID:  "old",
		NewInstallationID:  "new",
		OldBindingRevision: 1,
		NewBindingRevision: 2,
		OldDesiredRevision: 1,
		NewDesiredRevision: 2,
		OldReleaseID:       "source",
		NewReleaseID:       "target",
		Stage:              journal.SwitchJournalCreated,
		Status:             "active",
		ExecutionID:        "execution",
		ExpectedOldStage:   "completed",
		CreatedAt:          "2030-01-01T00:00:00Z",
		UpdatedAt:          "2030-01-01T00:00:00Z",
	}).Error; err != nil {
		t.Fatal(err)
	}
}
func TestDesktopPetInstallationUniquenessExcludesUninstalledHistory(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(map[bool]string{false: "fresh", true: "initialized"}[existing], func(t *testing.T) {
			db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "pet-installations.db")), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			if err := ApplyBaseline(db); err != nil {
				t.Fatal(err)
			}
			if existing {
				for _, statement := range []string{
					"DROP INDEX IF EXISTS uq_dpinst_live_space_device_pet",
					"CREATE UNIQUE INDEX IF NOT EXISTS uq_dpinst_user_device_pet ON desktop_pet_installations(space_id, device_id, pet_id)",
					"CREATE UNIQUE INDEX IF NOT EXISTS idx_dpinst_package_version ON desktop_pet_installations(package_id, package_version)",
				} {
					if err := db.Exec(statement).Error; err != nil {
						t.Fatal(err)
					}
				}
			}
			insert := func(id, device, state string) error {
				return db.Exec(`INSERT INTO desktop_pet_installations
					(id,space_id,device_id,pet_id,package_id,package_version,lifecycle_state,status)
					VALUES (?, 'space-a', ?, 'pet-a', 'release-a', '1.0.0', ?, ?)`, id, device, state, state).Error
			}
			if err := insert("history", "device-a", "uninstalled"); err != nil {
				t.Fatal(err)
			}
			if existing {
				if err := ApplyBaseline(db); err != nil {
					t.Fatal(err)
				}
			}
			if err := insert("reinstalled", "device-a", "installed"); err != nil {
				t.Fatalf("reinstall with historical record: %v", err)
			}
			if err := insert("another-device", "device-b", "installed"); err != nil {
				t.Fatalf("same release on another device: %v", err)
			}
			if err := insert("duplicate", "device-a", "uninstalling"); err == nil {
				t.Fatal("the same pet cannot have two unfinished installations on one device")
			}
			if err := ApplyBaseline(db); err != nil {
				t.Fatal(err)
			}
			var count int
			if err := db.Raw("SELECT COUNT(*) FROM desktop_pet_installations").Scan(&count).Error; err != nil || count != 3 {
				t.Fatalf("installations = %d, error = %v", count, err)
			}
		})
	}
}

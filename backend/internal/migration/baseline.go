package migration

import (
	_ "embed"
	"fmt"
	"strings"

	"gorm.io/gorm"
)

//go:embed baseline.sql
var baselineSQL string

const coreSchemaBaselineVersion = 1

func ApplyBaseline(db *gorm.DB) error {
	if db == nil {
		return fmt.Errorf("db is required")
	}
	initialized, err := coreSchemaInitialized(db)
	if err != nil {
		return fmt.Errorf("check database baseline state: %w", err)
	}
	if initialized {
		if err := ensureRolePurgeJobsTable(db); err != nil {
			return err
		}
		if err := ensureTeamMemberOwnershipColumns(db); err != nil {
			return err
		}
		if err := ensureEvolutionGoalLongTermColumns(db); err != nil {
			return err
		}
		return ensureRSIMetaStateColumns(db)
	}
	statements := splitSQLStatements(baselineSQL)
	if err := db.Transaction(func(tx *gorm.DB) error {
		for _, prefix := range []string{"CREATE TABLE ", "CREATE INDEX ", "CREATE UNIQUE INDEX "} {
			for i, statement := range statements {
				if !strings.HasPrefix(strings.ToUpper(statement), prefix) {
					continue
				}
				if err := tx.Exec(statement).Error; err != nil {
					return fmt.Errorf("execute baseline statement %d failed: %w", i+1, err)
				}
			}
		}
		if err := tx.Exec(`INSERT INTO core_schema_baseline(singleton, schema_version, created_at) VALUES(1, ?, CURRENT_TIMESTAMP)`, coreSchemaBaselineVersion).Error; err != nil {
			return fmt.Errorf("record schema baseline failed: %w", err)
		}
		return nil
	}); err != nil {
		return err
	}
	if err := ensureTeamMemberOwnershipColumns(db); err != nil {
		return err
	}
	if err := ensureEvolutionGoalLongTermColumns(db); err != nil {
		return err
	}
	return ensureRSIMetaStateColumns(db)
}

func ensureEvolutionGoalLongTermColumns(db *gorm.DB) error {
	columns := []struct {
		table string
		name  string
		ddl   string
	}{
		{table: "rsi_evolution_goals", name: "long_term", ddl: "ALTER TABLE rsi_evolution_goals ADD COLUMN long_term numeric NOT NULL DEFAULT false"},
		{table: "rsi_evolution_goals", name: "current_round", ddl: "ALTER TABLE rsi_evolution_goals ADD COLUMN current_round integer NOT NULL DEFAULT 0"},
		{table: "rsi_evolution_goals", name: "cooldown_until", ddl: "ALTER TABLE rsi_evolution_goals ADD COLUMN cooldown_until datetime"},
	}
	for _, column := range columns {
		if !db.Migrator().HasTable(column.table) || db.Migrator().HasColumn(column.table, column.name) {
			continue
		}
		if err := db.Exec(column.ddl).Error; err != nil {
			return fmt.Errorf("add %s column %s: %w", column.table, column.name, err)
		}
	}
	if !db.Migrator().HasTable("rsi_evolution_goals") {
		return nil
	}
	if err := db.Exec(`CREATE INDEX IF NOT EXISTS idx_rsi_evolution_goals_long_term_cooldown ON rsi_evolution_goals(long_term, cooldown_until)`).Error; err != nil {
		return fmt.Errorf("create evolution goal long term index: %w", err)
	}
	return nil
}

func ensureRSIMetaStateColumns(db *gorm.DB) error {
	columns := []struct {
		table string
		name  string
		ddl   string
	}{
		{table: "rsi_meta_states", name: "vetoed_policies_json", ddl: "ALTER TABLE rsi_meta_states ADD COLUMN vetoed_policies_json TEXT NOT NULL DEFAULT ''"},
		{table: "rsi_meta_states", name: "no_gain_rounds", ddl: "ALTER TABLE rsi_meta_states ADD COLUMN no_gain_rounds INTEGER NOT NULL DEFAULT 0"},
	}
	for _, column := range columns {
		if !db.Migrator().HasTable(column.table) || db.Migrator().HasColumn(column.table, column.name) {
			continue
		}
		if err := db.Exec(column.ddl).Error; err != nil {
			return fmt.Errorf("add %s column %s: %w", column.table, column.name, err)
		}
	}
	return nil
}

func ensureTeamMemberOwnershipColumns(db *gorm.DB) error {
	columns := []struct {
		table string
		name  string
		ddl   string
	}{
		{table: "team_members", name: "owner_type", ddl: "ALTER TABLE team_members ADD COLUMN owner_type TEXT NOT NULL DEFAULT 'center'"},
		{table: "team_members", name: "owner_id", ddl: "ALTER TABLE team_members ADD COLUMN owner_id TEXT NOT NULL DEFAULT ''"},
		{table: "team_members", name: "invocation_mode", ddl: "ALTER TABLE team_members ADD COLUMN invocation_mode TEXT NOT NULL DEFAULT 'role'"},
		{table: "team_members", name: "role_revision", ddl: "ALTER TABLE team_members ADD COLUMN role_revision INTEGER NOT NULL DEFAULT 0"},
	}
	for _, column := range columns {
		if !db.Migrator().HasTable(column.table) || db.Migrator().HasColumn(column.table, column.name) {
			continue
		}
		if err := db.Exec(column.ddl).Error; err != nil {
			return fmt.Errorf("add %s column %s: %w", column.table, column.name, err)
		}
	}
	if !db.Migrator().HasTable("team_members") {
		return nil
	}
	if err := db.Exec(`CREATE INDEX IF NOT EXISTS idx_team_members_owner ON team_members(owner_type, owner_id)`).Error; err != nil {
		return fmt.Errorf("create team member owner index: %w", err)
	}
	return nil
}

func ensureRolePurgeJobsTable(db *gorm.DB) error {
	if err := db.Exec(`CREATE TABLE IF NOT EXISTS role_data_purge_jobs (
	role_id TEXT PRIMARY KEY,
	state TEXT NOT NULL DEFAULT 'pending',
	attempts INTEGER NOT NULL DEFAULT 0,
	next_attempt_at TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
)`).Error; err != nil {
		return fmt.Errorf("create role data purge jobs table: %w", err)
	}
	if err := db.Exec(`CREATE INDEX IF NOT EXISTS idx_role_purge_due ON role_data_purge_jobs(state, next_attempt_at)`).Error; err != nil {
		return fmt.Errorf("create role data purge jobs index: %w", err)
	}
	return nil
}

func splitSQLStatements(raw string) []string {
	statements := make([]string, 0)
	var current strings.Builder
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "--") {
			continue
		}
		current.WriteString(trimmed)
		current.WriteString(" ")
		if strings.HasSuffix(trimmed, ";") {
			statement := strings.TrimSpace(strings.TrimSuffix(current.String(), ";"))
			current.Reset()
			if statement != "" {
				statements = append(statements, statement)
			}
		}
	}
	statement := strings.TrimSpace(current.String())
	if statement != "" {
		statements = append(statements, statement)
	}
	return statements
}

func IsNewDatabase(db *gorm.DB) (bool, error) {
	var count int64
	if err := db.Raw("SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'").Scan(&count).Error; err != nil {
		return false, err
	}
	return count == 0, nil
}

func coreSchemaInitialized(db *gorm.DB) (bool, error) {
	isNew, err := IsNewDatabase(db)
	if err != nil {
		return false, err
	}
	if isNew {
		return false, nil
	}
	var version int
	if err := db.Raw("SELECT schema_version FROM core_schema_baseline WHERE singleton = 1").Scan(&version).Error; err != nil {
		return false, fmt.Errorf("existing database does not match the current core schema baseline: %w", err)
	}
	if version != coreSchemaBaselineVersion {
		return false, fmt.Errorf("unsupported core schema baseline version %d", version)
	}
	return true, nil
}

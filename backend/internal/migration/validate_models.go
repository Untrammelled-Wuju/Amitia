package migration

import (
	"fmt"
	"strings"

	"gorm.io/gorm"
)

func ValidateModels(db *gorm.DB, models ...any) error {
	if db == nil {
		return fmt.Errorf("database is required")
	}
	for _, model := range models {
		statement := &gorm.Statement{DB: db}
		if err := statement.Parse(model); err != nil {
			return fmt.Errorf("parse database model: %w", err)
		}
		names := append([]string{statement.Schema.Table}, statement.Schema.DBNames...)
		for _, name := range names {
			if name == "" || strings.Trim(name, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_") != "" {
				return fmt.Errorf("invalid database identifier %q", name)
			}
		}
		rows, err := db.Raw("SELECT " + strings.Join(statement.Schema.DBNames, ", ") + " FROM " + statement.Schema.Table + " LIMIT 0").Rows()
		if err != nil {
			return fmt.Errorf("validate database table %s: %w", statement.Schema.Table, err)
		}
		if err := rows.Close(); err != nil {
			return fmt.Errorf("close database validation for %s: %w", statement.Schema.Table, err)
		}
	}
	return nil
}

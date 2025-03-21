package migrations

import (
	"fmt"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

func init() {
	core.SystemMigrations.Add(&core.Migration{
		Up: func(txApp core.App) error {
			return txApp.RunInTransaction(func(txApp core.App) error {
				fmt.Println("Running migration 1640988000_init...")
				// Create the UUID extension if it does not exist
				if _, err := txApp.DB().NewQuery(`CREATE EXTENSION IF NOT EXISTS "uuid-ossp";`).Execute(); err != nil {
					txApp.Logger().Error("Failed to create UUID extension", "error", err)
					return fmt.Errorf("failed to create UUID extension: %w", err)
				}

				// Create a function to generate UUID v4 without dashes
				if _, err := txApp.DB().NewQuery(`
					CREATE OR REPLACE FUNCTION generate_uuid_v4_immutable()
					RETURNS TEXT
					LANGUAGE sql
					IMMUTABLE
					AS $$
						SELECT REPLACE(CAST(uuid_generate_v4() AS TEXT), '-', '');
					$$;
				`).Execute(); err != nil {
					txApp.Logger().Error("Failed to create generate_uuid_v4_immutable function", "error", err)
					return fmt.Errorf("failed to create generate_uuid_v4_immutable function: %w", err)
				}

				// Create date truncation function (marked IMMUTABLE for index usage)
				if _, err := txApp.DB().NewQuery(`
					CREATE OR REPLACE FUNCTION date_trunc_immutable(text, timestamptz)
					RETURNS timestamptz
					LANGUAGE plpgsql
					IMMUTABLE
					AS $$
					BEGIN
						RETURN date_trunc($1, $2);
					END;
					$$;
				`).Execute(); err != nil {
					txApp.Logger().Error("Failed to create date_trunc_immutable function", "error", err)
					return fmt.Errorf("failed to create date_trunc_immutable function: %w", err)
				}

				// Create a trigger function to set log ID before inserting a new row
				if _, err := txApp.DB().NewQuery(`
					CREATE OR REPLACE FUNCTION set_log_id()
					RETURNS TRIGGER
					LANGUAGE plpgsql
					AS $$
					BEGIN
						NEW.id := 'r' || substring(generate_uuid_v4_immutable(), 1, 14);
						RETURN NEW;
					END;
					$$;
				`).Execute(); err != nil {
					txApp.Logger().Error("Failed to create set_log_id trigger function", "error", err)
					return fmt.Errorf("failed to create set_log_id trigger function: %w", err)
				}

				// Create logs table - removed quotes from column names
				if _, err := txApp.DB().NewQuery(`
					CREATE TABLE IF NOT EXISTS _logs (
						id      TEXT PRIMARY KEY DEFAULT ('r' || substring(generate_uuid_v4_immutable(), 1, 14)) NOT NULL,
						level   INTEGER DEFAULT 0 NOT NULL,
						message TEXT DEFAULT '' NOT NULL,
						data    JSONB DEFAULT '{}'::jsonb NOT NULL,
						created TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP NOT NULL
					);
				`).Execute(); err != nil {
					txApp.Logger().Error("Failed to create _logs table", "error", err)
					return fmt.Errorf("failed to create _logs table: %w", err)
				}

				// Create indexes without quotes
				queries := []string{
					`CREATE INDEX IF NOT EXISTS idx_logs_level ON _logs (level)`,
					`CREATE INDEX IF NOT EXISTS idx_logs_message ON _logs (message)`,
					`CREATE INDEX IF NOT EXISTS idx_logs_created_hour ON _logs (date_trunc_immutable('hour', created))`,
				}

				for _, query := range queries {
					if _, err := txApp.DB().NewQuery(query).Execute(); err != nil {
						txApp.Logger().Error("Failed to create index", "query", query, "error", err)
						return fmt.Errorf("failed to create index with query '%s': %w", query, err)
					}
				}

				return nil
			})
		},
		Down: func(txApp core.App) error {
			txApp.Logger().Info("Rolling back migration 1640988000_init...")
			// Drop indexes first
			indexes := []string{
				"idx_logs_level",
				"idx_logs_message",
				"idx_logs_created_hour",
			}

			for _, index := range indexes {
				if _, err := txApp.DB().NewQuery(`DROP INDEX IF EXISTS ` + index).Execute(); err != nil {
					return err
				}
			}

			// Drop the trigger - removed quotes
			if _, err := txApp.DB().NewQuery(`DROP TRIGGER IF EXISTS trigger_set_log_id ON _logs`).Execute(); err != nil {
				return err
			}

			// Drop the _logs table - removed quotes
			if _, err := txApp.DB().NewQuery(`DROP TABLE IF EXISTS _logs`).Execute(); err != nil {
				return err
			}

			// Drop functions
			functions := []string{
				"set_log_id",
				"generate_uuid_v4_immutable",
				"date_trunc_immutable",
			}

			for _, function := range functions {
				if _, err := txApp.DB().NewQuery(`DROP FUNCTION IF EXISTS ` + function + ` CASCADE`).Execute(); err != nil {
					return err
				}
			}

			return nil
		},
		ReapplyCondition: func(txApp core.App, runner *core.MigrationsRunner, fileName string) (bool, error) {
			exists, err := tableExists(txApp, "_logs")
			if err != nil {
				return false, err
			}
			return !exists, nil
		},
	})
}

func tableExists(txApp core.App, tableName string) (bool, error) {
	var exists bool
	err := txApp.DB().NewQuery(`
		SELECT EXISTS (
			SELECT FROM pg_tables 
			WHERE schemaname = 'public' 
			AND tablename = {:tablename}
		)
	`).Bind(dbx.Params{
		"tablename": tableName,
	}).One(&exists)
	return exists, err
}

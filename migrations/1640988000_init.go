package migrations

import (
	"fmt"
	"path/filepath"
	"runtime"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

// Register is a short alias for `AppMigrations.Register()`
// that is usually used in external/user defined migrations.
func Register(
	up func(app core.App) error,
	down func(app core.App) error,
	optFilename ...string,
) {
	var optFiles []string
	if len(optFilename) > 0 {
		optFiles = optFilename
	} else {
		_, path, _, _ := runtime.Caller(1)
		optFiles = append(optFiles, filepath.Base(path))
	}
	core.AppMigrations.Register(up, down, optFiles...)
}

func init() {
	core.SystemMigrations.Register(func(txApp core.App) error {
		// Ensure we're in a transaction
		return txApp.RunInTransaction(func(txApp core.App) error {
			// Create params table first
			if err := createParamsTable(txApp); err != nil {
				return fmt.Errorf("_params exec error: %w", err)
			}

			// Create collections table
			_, execerr := txApp.DB().NewQuery(`
				CREATE EXTENSION IF NOT EXISTS "uuid-ossp";

				-- Create an IMMUTABLE wrapper for uuid generation
				CREATE OR REPLACE FUNCTION generate_uuid_v4_immutable()
				RETURNS text
				LANGUAGE SQL IMMUTABLE AS $$
				  SELECT replace(uuid_generate_v4()::text, '-', '');
				$$ ;

				CREATE TABLE {{_collections}} (
					"id"         TEXT PRIMARY KEY DEFAULT ('r' || substring(generate_uuid_v4_immutable(), 1, 14)) NOT NULL,
					"system"     BOOLEAN DEFAULT FALSE NOT NULL,
					"type"       TEXT DEFAULT 'base' NOT NULL,
					"name"       TEXT UNIQUE NOT NULL,
					"fields"     JSONB DEFAULT '[]'::jsonb NOT NULL,
					"indexes"    JSONB DEFAULT '[]'::jsonb NOT NULL,
					"listRule"   TEXT DEFAULT NULL,
					"viewRule"   TEXT DEFAULT NULL,
					"createRule" TEXT DEFAULT NULL,
					"updateRule" TEXT DEFAULT NULL,
					"deleteRule" TEXT DEFAULT NULL,
					"options"    JSONB DEFAULT '{}'::jsonb NOT NULL,
					"created"    TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP NOT NULL,
					"updated"    TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP NOT NULL
				);

				CREATE INDEX IF NOT EXISTS idx__collections_type ON "_collections" ("type");
			`).Execute()
			if execerr != nil {
				return fmt.Errorf("_collections exec error: %w", execerr)
			}

			// Create system collections in a specific order
			collections := []struct {
				name    string
				creator func(core.App) error
			}{
				{"_mfas", createMFAsCollection},
				{"_otps", createOTPsCollection},
				{"_externalAuths", createExternalAuthsCollection},
				{"_authOrigins", createAuthOriginsCollection},
				{"_superusers", createSuperusersCollection},
				{"users", createUsersCollection},
			}

			// Create each collection and handle errors
			for _, col := range collections {
				if err := col.creator(txApp); err != nil {
					return fmt.Errorf("%s error: %w", col.name, err)
				}
			}

			return nil
		})
	}, func(txApp core.App) error {
		tables := []string{
			"users",
			core.CollectionNameSuperusers,
			core.CollectionNameMFAs,
			core.CollectionNameOTPs,
			core.CollectionNameAuthOrigins,
			"_params",
			"_collections",
		}

		for _, name := range tables {
			if _, err := txApp.DB().DropTable(name).Execute(); err != nil {
				return err
			}
		}

		return nil
	})
}

func createParamsTable(app core.App) error {
	_, err := app.DB().NewQuery(`
		CREATE TABLE IF NOT EXISTS {{_params}} (
			[[id]]      TEXT PRIMARY KEY NOT NULL,
			[[value]]   JSONB DEFAULT '{}'::jsonb NOT NULL,
			[[created]] TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP NOT NULL,
			[[updated]] TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP NOT NULL
		);
	`).Execute()

	return err
}

func createMFAsCollection(txApp core.App) error {
	// Create the base table and index in a single operation
	_, err := txApp.DB().NewQuery(`
		CREATE TABLE {{_mfas}} (
			"id"            TEXT PRIMARY KEY DEFAULT ('r' || substring(generate_uuid_v4_immutable(), 1, 14)) NOT NULL,
			"collectionRef" TEXT NOT NULL,
			"recordRef"     TEXT NOT NULL,
			"method"        TEXT NOT NULL,
			"created"       TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP NOT NULL,
			"updated"       TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP NOT NULL
		);

		CREATE INDEX IF NOT EXISTS idx_mfas_collectionRef_recordRef ON "_mfas" ("collectionRef", "recordRef");
	`).Execute()
	if err != nil {
		return fmt.Errorf("failed to create _mfas table and index: %w", err)
	}

	// Set up the collection model
	col := core.NewBaseCollection(core.CollectionNameMFAs)
	col.System = true

	ownerRule := "@request.auth.id != '' && recordRef = @request.auth.id && collectionRef = @request.auth.collectionId"
	col.ListRule = types.Pointer(ownerRule)
	col.ViewRule = types.Pointer(ownerRule)

	col.Fields.Add(&core.TextField{
		Name:     "collectionRef",
		System:   true,
		Required: true,
	})
	col.Fields.Add(&core.TextField{
		Name:     "recordRef",
		System:   true,
		Required: true,
	})
	col.Fields.Add(&core.TextField{
		Name:     "method",
		System:   true,
		Required: true,
	})
	col.Fields.Add(&core.AutodateField{
		Name:     "created",
		System:   true,
		OnCreate: true,
	})
	col.Fields.Add(&core.AutodateField{
		Name:     "updated",
		System:   true,
		OnCreate: true,
		OnUpdate: true,
	})

	return txApp.Save(col)
}

func createOTPsCollection(txApp core.App) error {
	col := core.NewBaseCollection(core.CollectionNameOTPs)
	col.System = true

	ownerRule := "@request.auth.id != '' && recordRef = @request.auth.id && collectionRef = @request.auth.collectionId"
	col.ListRule = types.Pointer(ownerRule)
	col.ViewRule = types.Pointer(ownerRule)

	col.Fields.Add(&core.TextField{
		Name:     "collectionRef",
		System:   true,
		Required: true,
	})
	col.Fields.Add(&core.TextField{
		Name:     "recordRef",
		System:   true,
		Required: true,
	})
	col.Fields.Add(&core.PasswordField{
		Name:     "password",
		System:   true,
		Hidden:   true,
		Required: true,
		Cost:     8, // low cost for better performance and because it is not critical
	})
	col.Fields.Add(&core.TextField{
		Name:   "sentTo",
		System: true,
		Hidden: true,
	})
	col.Fields.Add(&core.AutodateField{
		Name:     "created",
		System:   true,
		OnCreate: true,
	})
	col.Fields.Add(&core.AutodateField{
		Name:     "updated",
		System:   true,
		OnCreate: true,
		OnUpdate: true,
	})
	col.AddIndex("idx_otps_collectionRef_recordRef", false, "collectionRef, recordRef", "")

	return txApp.Save(col)
}

func createAuthOriginsCollection(txApp core.App) error {
	col := core.NewBaseCollection(core.CollectionNameAuthOrigins)
	col.System = true

	ownerRule := "@request.auth.id != '' && recordRef = @request.auth.id && collectionRef = @request.auth.collectionId"
	col.ListRule = types.Pointer(ownerRule)
	col.ViewRule = types.Pointer(ownerRule)
	col.DeleteRule = types.Pointer(ownerRule)

	col.Fields.Add(&core.TextField{
		Name:     "collectionRef",
		System:   true,
		Required: true,
	})
	col.Fields.Add(&core.TextField{
		Name:     "recordRef",
		System:   true,
		Required: true,
	})
	col.Fields.Add(&core.TextField{
		Name:     "fingerprint",
		System:   true,
		Required: true,
	})
	col.Fields.Add(&core.AutodateField{
		Name:     "created",
		System:   true,
		OnCreate: true,
	})
	col.Fields.Add(&core.AutodateField{
		Name:     "updated",
		System:   true,
		OnCreate: true,
		OnUpdate: true,
	})
	col.AddIndex("idx_authOrigins_unique_pairs", true, "collectionRef, recordRef, fingerprint", "")

	return txApp.Save(col)
}

func createExternalAuthsCollection(txApp core.App) error {
	col := core.NewBaseCollection(core.CollectionNameExternalAuths)
	col.System = true

	ownerRule := "@request.auth.id != '' && recordRef = @request.auth.id && collectionRef = @request.auth.collectionId"
	col.ListRule = types.Pointer(ownerRule)
	col.ViewRule = types.Pointer(ownerRule)
	col.DeleteRule = types.Pointer(ownerRule)

	col.Fields.Add(&core.TextField{
		Name:     "collectionRef",
		System:   true,
		Required: true,
	})
	col.Fields.Add(&core.TextField{
		Name:     "recordRef",
		System:   true,
		Required: true,
	})
	col.Fields.Add(&core.TextField{
		Name:     "provider",
		System:   true,
		Required: true,
	})
	col.Fields.Add(&core.TextField{
		Name:     "providerId",
		System:   true,
		Required: true,
	})
	col.Fields.Add(&core.AutodateField{
		Name:     "created",
		System:   true,
		OnCreate: true,
	})
	col.Fields.Add(&core.AutodateField{
		Name:     "updated",
		System:   true,
		OnCreate: true,
		OnUpdate: true,
	})
	col.AddIndex("idx_externalAuths_record_provider", true, "collectionRef, recordRef, provider", "")
	col.AddIndex("idx_externalAuths_collection_provider", true, "collectionRef, provider, providerId", "")

	return txApp.Save(col)
}

func createSuperusersCollection(txApp core.App) error {
	superusers := core.NewAuthCollection(core.CollectionNameSuperusers)
	superusers.System = true
	superusers.Fields.Add(&core.EmailField{
		Name:     "email",
		System:   true,
		Required: true,
	})
	superusers.Fields.Add(&core.AutodateField{
		Name:     "created",
		System:   true,
		OnCreate: true,
	})
	superusers.Fields.Add(&core.AutodateField{
		Name:     "updated",
		System:   true,
		OnCreate: true,
		OnUpdate: true,
	})
	superusers.AuthToken.Duration = 86400 // 1 day

	return txApp.Save(superusers)
}

func createUsersCollection(txApp core.App) error {
	users := core.NewAuthCollection("users", "_pb_users_auth_")

	ownerRule := "id = @request.auth.id"
	users.ListRule = types.Pointer(ownerRule)
	users.ViewRule = types.Pointer(ownerRule)
	users.CreateRule = types.Pointer("")
	users.UpdateRule = types.Pointer(ownerRule)
	users.DeleteRule = types.Pointer(ownerRule)

	users.Fields.Add(&core.TextField{
		Name: "name",
		Max:  255,
	})
	users.Fields.Add(&core.FileField{
		Name:      "avatar",
		MaxSelect: 1,
		MimeTypes: []string{"image/jpeg", "image/png", "image/svg+xml", "image/gif", "image/webp"},
	})
	users.Fields.Add(&core.AutodateField{
		Name:     "created",
		OnCreate: true,
	})
	users.Fields.Add(&core.AutodateField{
		Name:     "updated",
		OnCreate: true,
		OnUpdate: true,
	})
	users.OAuth2.MappedFields.Name = "name"
	users.OAuth2.MappedFields.AvatarURL = "avatar"

	return txApp.Save(users)
}

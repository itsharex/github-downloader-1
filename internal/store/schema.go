package store

import (
	"database/sql"
	"fmt"
)

// History retains the published resource snapshot even when a task is cleared.
// Local entry IDs are never reused: they also key the metadata and icon caches.
var migrations = [...]string{
	sqlCreateSettings,
	sqlCreateLibraryEntries,
	sqlAlterDownloadHistory,
	sqlCreateCategories,
	sqlCategoryAppearance,
	sqlSubscriptions,
	sqlMigrateV7,
	sqlCatalog,
	sqlCatalogV9,
	sqlMediaHistory,
	sqlMediaTarget,
	sqlMobileChecks, sqlMobileChoices,
	sqlRestorePending,
	sqlMobileReactivate,
}

func initialize(db *sql.DB) (returnErr error) {
	if _, err := db.Exec(sqlConfigureConnection); err != nil {
		return err
	}
	var version int
	if err := db.QueryRow(sqlReadSchemaVersion).Scan(&version); err != nil {
		return err
	}
	if version < initialSchemaVersion || version > len(migrations) {
		return fmt.Errorf(errMsgUnsupportedDatabaseVersion, version)
	}
	if version == len(migrations) {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer rollback(tx, &returnErr)
	// Version zero may also be a pre-versioned store with settings and tasks.
	if version == initialSchemaVersion {
		var empty bool
		if err = tx.QueryRow(sqlEmptySchema).Scan(&empty); err != nil {
			return err
		}
		if empty {
			if _, err = tx.Exec(sqlTablesV7 + sqlIndexesV7); err != nil {
				return err
			}
			version = schemaV7
		}
	}
	for ; version < len(migrations); version++ {
		if version+migrationStep == schemaV7 {
			if err = repairLegacyKeys(tx); err != nil {
				return fmt.Errorf(errMsgMigrateToSchema, schemaV7, err)
			}
		}
		if _, err := tx.Exec(migrations[version]); err != nil {
			return fmt.Errorf(errMsgMigrateToSchema, version+migrationStep, err)
		}
	}
	if _, err := tx.Exec(fmt.Sprintf(sqlSetSchemaVersion, version)); err != nil {
		return err
	}
	return tx.Commit()
}

const (
	sqlRestorePending = `ALTER TABLE library_entries ADD COLUMN restore_pending INTEGER NOT NULL DEFAULT 0;`
	sqlMediaTarget    = `ALTER TABLE download_history ADD COLUMN target_os TEXT NOT NULL DEFAULT '';
 ALTER TABLE download_history ADD COLUMN target_arch TEXT NOT NULL DEFAULT '';
 ALTER TABLE download_history ADD COLUMN target_variant TEXT NOT NULL DEFAULT '';`
	sqlMediaHistory = `ALTER TABLE download_history ADD COLUMN original_name TEXT NOT NULL DEFAULT '';
 ALTER TABLE download_history ADD COLUMN original_url TEXT NOT NULL DEFAULT '';
 ALTER TABLE download_history ADD COLUMN content_uri TEXT NOT NULL DEFAULT '';
 ALTER TABLE download_history ADD COLUMN display_name TEXT NOT NULL DEFAULT '';`
	initialSchemaVersion = 0
	migrationStep        = 1
	schemaV7             = 7
	sqlEmptySchema       = "SELECT NOT EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table')"
)

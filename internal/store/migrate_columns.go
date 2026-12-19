package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// migrate_columns.go: the columns this version adds to tables that are hot in production
// (merge fix 4, 2026-12-12). ALTER TABLE ... ADD COLUMN IF NOT EXISTS takes an ACCESS EXCLUSIVE
// lock even when the column is already there, with no lock timeout, so every start queued behind
// any open transaction on the table (a reviewer saw 7 s behind one reader), and every request
// on that table queued behind the start. Here a column that is already in the catalog is skipped
// with no table lock at all, and a missing one is added with a short lock_timeout, retried, then
// refused with an error that names the table. The ALTERs origin/main already had are unchanged
// (they stay in schema).

// addedColumn is one column this version adds to an existing table in the rogerai schema.
type addedColumn struct{ table, column, def string }

// addedColumns are applied after schema and mediaSchema, so every table exists by then.
var addedColumns = []addedColumn{
	// a grant's own media prices (founder ruling 2026-12-10): per 1,000,000 units; NULL = not covered.
	{"grants", "price_image", "DOUBLE PRECISION"},
	{"grants", "price_video", "DOUBLE PRECISION"},
	// a grant's caps in credits, chat and media together (founder ruling 2026-12-11); 0 = no cap.
	{"grants", "daily_credit_cap", "DOUBLE PRECISION NOT NULL DEFAULT 0"},
	{"grants", "monthly_credit_cap", "DOUBLE PRECISION NOT NULL DEFAULT 0"},
	// credits spent through a grant, chat and media together (founder ruling 2026-12-11).
	{"grant_usage", "credits", "DOUBLE PRECISION NOT NULL DEFAULT 0"},
	// the grant the caller added that priced the job with its own media price (M10, 2026-12-10).
	{"media_jobs", "added_grant", "TEXT NOT NULL DEFAULT ''"},
	// a video job's seconds, the offer's max_seconds, and the aspect, tier and sound it got
	// (V1 to V5, J10, 2026-12-12). An image job keeps the defaults.
	{"media_jobs", "seconds", "INT NOT NULL DEFAULT 0"},
	{"media_jobs", "max_seconds", "INT NOT NULL DEFAULT 0"},
	{"media_jobs", "aspect", "TEXT NOT NULL DEFAULT ''"},
	{"media_jobs", "resolution", "TEXT NOT NULL DEFAULT ''"},
	{"media_jobs", "audio", "BOOLEAN NOT NULL DEFAULT false"},
	// for a media_blocks table made before private was in its CREATE.
	{"media_blocks", "private", "BOOLEAN NOT NULL DEFAULT false"},
}

// columnLockTimeout and columnRetryPause bound a start that must add a column: each try waits at
// most columnLockTimeout for the table lock, columnTries times. While a try waits, reads of the
// table queue behind it, so a try is kept to about 1 s and there are more of them (A10 of the
// second review fixes; it was 5 s and 3 tries, about 17 s of blocked reads). Vars so a test can
// shorten them.
var (
	columnLockTimeout = time.Second
	columnRetryPause  = time.Second
)

const columnTries = 10

// hasColumn reads the catalog only: it takes no lock on the table.
func hasColumn(db *sql.DB, table, column string) (bool, error) {
	var ok bool
	err := db.QueryRow(`SELECT EXISTS (SELECT 1 FROM pg_catalog.pg_attribute a
		JOIN pg_catalog.pg_class c ON c.oid = a.attrelid
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'rogerai' AND c.relname = $1 AND a.attname = $2 AND a.attnum > 0 AND NOT a.attisdropped)`,
		table, column).Scan(&ok)
	return ok, err
}

// addColumnOnce runs one ALTER in its own transaction under a lock_timeout.
func addColumnOnce(db *sql.DB, c addedColumn) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(fmt.Sprintf(`SET LOCAL lock_timeout = '%dms'`, columnLockTimeout.Milliseconds())); err != nil {
		return err
	}
	if _, err := tx.Exec(fmt.Sprintf(`ALTER TABLE rogerai.%s ADD COLUMN IF NOT EXISTS %s %s`, c.table, c.column, c.def)); err != nil {
		return err
	}
	return tx.Commit()
}

// lockTimedOut reports Postgres's lock_not_available (55P03), what lock_timeout raises.
func lockTimedOut(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "55P03"
}

// ensureColumns adds every missing addedColumn, skipping the ones already there.
func ensureColumns(db *sql.DB) error {
	for _, c := range addedColumns {
		have, err := hasColumn(db, c.table, c.column)
		if err != nil {
			return fmt.Errorf("store migration: reading the catalog for rogerai.%s.%s: %w", c.table, c.column, err)
		}
		if have {
			continue
		}
		for try := 1; ; try++ {
			err = addColumnOnce(db, c)
			if err == nil {
				break
			}
			if try >= columnTries {
				if lockTimedOut(err) {
					return fmt.Errorf("store migration: adding column %s to rogerai.%s waited %s for its table lock %d times; a long transaction holds rogerai.%s - end it, or start again when traffic is lower: %w",
						c.column, c.table, columnLockTimeout, columnTries, c.table, err)
				}
				return fmt.Errorf("store migration: adding column %s to rogerai.%s: %w", c.column, c.table, err)
			}
			// A lock timeout, or a catalog race with another instance starting (pgmigrate), is
			// worth another try; anything else fails the same way again and is returned then.
			time.Sleep(columnRetryPause)
		}
	}
	return nil
}

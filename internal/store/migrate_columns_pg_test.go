package store

// migrate_columns_pg_test.go: the columns this version adds to existing, hot tables (grants,
// grant_usage, and the media tables once media runs) never make a start wait behind live traffic
// (merge fix 4, 2026-12-12). ALTER TABLE takes ACCESS EXCLUSIVE even when IF NOT EXISTS makes it
// a no-op, so one open reader used to hold every start. Now a column that is there is skipped
// with no table lock, and one that is missing waits at most its lock timeout per try, then the
// start fails with an error that names the table.

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"rogerai.fm/roger/v7/internal/pgtest"
)

// holdReader opens a transaction that reads table and keeps its ACCESS SHARE lock until release.
func holdReader(t *testing.T, dsn, table string) (release func()) {
	t.Helper()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`SELECT 1 FROM rogerai.` + table + ` LIMIT 1`); err != nil {
		t.Fatal(err)
	}
	done := false
	release = func() {
		if !done {
			done = true
			_ = tx.Rollback()
			_ = db.Close()
		}
	}
	t.Cleanup(release)
	return release
}

type startResult struct {
	p   *Postgres
	err error
}

func startAsync(dsn string) <-chan startResult {
	out := make(chan startResult, 1)
	go func() {
		p, err := NewPostgres(dsn)
		out <- startResult{p, err}
	}()
	return out
}

func TestStartSkipsAddedColumnsBehindAnOpenReader(t *testing.T) {
	dsn := pgtest.DSN(t)
	if dsn == "" {
		t.Skip("ROGERAI_TEST_DATABASE_URL not set")
	}
	first, err := NewPostgres(dsn)
	if err != nil {
		t.Fatal(err)
	}
	_ = first.Close()
	for _, table := range []string{"grant_usage", "media_jobs", "media_blocks"} {
		release := holdReader(t, dsn, table)
		select {
		case r := <-startAsync(dsn):
			if r.err != nil {
				t.Fatalf("start with a reader on %s: %v", table, r.err)
			}
			_ = r.p.Close()
		case <-time.After(3 * time.Second):
			release()
			t.Fatalf("the start waited behind one open reader on rogerai.%s: its columns are there, so it needs no table lock", table)
		}
		release()
	}
}

func TestStartAddingAColumnWaitsBoundedThenSaysWhy(t *testing.T) {
	dsn := pgtest.DSN(t)
	if dsn == "" {
		t.Skip("ROGERAI_TEST_DATABASE_URL not set")
	}
	first, err := NewPostgres(dsn)
	if err != nil {
		t.Fatal(err)
	}
	// The column is missing again, as before the first start of this version.
	if _, err := first.DB().Exec(`ALTER TABLE rogerai.grant_usage DROP COLUMN credits`); err != nil {
		t.Fatal(err)
	}
	_ = first.Close()
	oldWait, oldPause := columnLockTimeout, columnRetryPause
	columnLockTimeout, columnRetryPause = 150*time.Millisecond, 20*time.Millisecond
	t.Cleanup(func() { columnLockTimeout, columnRetryPause = oldWait, oldPause })

	release := holdReader(t, dsn, "grant_usage")
	start := time.Now()
	select {
	case r := <-startAsync(dsn):
		if r.err == nil {
			_ = r.p.Close()
			t.Fatal("the start added the column while a reader held the table")
		}
		msg := r.err.Error()
		if !strings.Contains(msg, "rogerai.grant_usage") || !strings.Contains(msg, "credits") || !strings.Contains(msg, "lock") {
			t.Fatalf("the error does not say which table lock it waited for: %v", r.err)
		}
		if waited := time.Since(start); waited > 2*time.Second {
			t.Fatalf("the start waited %v, want it bounded by its lock timeout and retries", waited)
		}
	case <-time.After(3 * time.Second):
		release()
		t.Fatal("the start waited behind one open reader with no lock timeout")
	}
	release()

	// With the reader gone the next start adds the column.
	p, err := NewPostgres(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	var n int
	if err := p.DB().QueryRow(`SELECT count(*) FROM information_schema.columns
		WHERE table_schema='rogerai' AND table_name='grant_usage' AND column_name='credits'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("credits column count %d (%v), want 1", n, err)
	}
}

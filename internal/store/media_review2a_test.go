package store

// media_review2a_test.go: docs/media-api.md "Second review fixes A (2026-12-13)", on the
// in-memory store and on a real Postgres.

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// A2: a prune pass goes on while any table gave a whole batch.
func TestMediaPrunedAddAndAnyFull(t *testing.T) {
	a := MediaPruned{Jobs: 1, UpstreamCosts: 2, Audits: 3, Fetches: 4, FetchBytes: 5}
	require.Equal(t, MediaPruned{Jobs: 2, UpstreamCosts: 4, Audits: 6, Fetches: 8, FetchBytes: 10}, a.Add(a))
	require.True(t, a.AnyFull(5))
	require.False(t, a.AnyFull(6))
	require.False(t, MediaPruned{}.AnyFull(0), "no limit is never full")
}

// A5: the prune guard. A finished job past its retention is kept while it has a hold row (even
// with held_open 0) or held_open (even with no hold row): each half of the guard on its own.
func TestMediaPruneKeepsAFinishedJobThatStillHolds(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		old := time.Now().Add(-500 * 24 * time.Hour).UnixMilli()
		al := uniq("al")
		fund(t, db, al, 10)
		mk := func() MediaJob {
			j := testMediaJob(al, 1, 0.01)
			j.Created = old
			res, err := db.CreateMediaJob(j, HoldGuard{}, MediaCreateLimits{MaxActive: 100, DailyCap: -1, MaxPrice: 2})
			require.NoError(t, err)
			require.True(t, res.Created)
			return j
		}
		// finish marks a job failed long ago without touching its money: heldOpen is what the job
		// row keeps, and dropRow removes its hold row.
		finish := func(id string, heldOpen float64, dropRow bool) {
			switch s := db.(type) {
			case *Mem:
				s.mu.Lock()
				x := s.media().jobs[id]
				x.Status, x.Finished, x.HeldOpen = MediaFailed, old, heldOpen
				if dropRow {
					delete(s.pendingHolds, id)
				}
				s.mu.Unlock()
			case *Postgres:
				_, err := s.db.Exec(`UPDATE rogerai.media_jobs SET status='failed', finished_ms=$2, held_open=$3 WHERE id=$1`, id, old, heldOpen)
				require.NoError(t, err)
				if dropRow {
					_, err = s.db.Exec(`DELETE FROM rogerai.pending_holds WHERE request_id=$1`, id)
					require.NoError(t, err)
				}
			default:
				t.Fatalf("unknown store %T", db)
			}
		}
		holdRow := mk()
		finish(holdRow.ID, 0, false) // held_open 0, but the hold row is still there
		heldOpen := mk()
		finish(heldOpen.ID, 0.01, true) // no hold row, but held_open still says 0.01
		control := mk()
		finish(control.ID, 0, true) // holds nothing: pruned

		_, err := db.PruneMedia(time.Now(), DefaultMediaRetention, 1000)
		require.NoError(t, err)
		_, found, err := db.MediaJobByID(holdRow.ID)
		require.NoError(t, err)
		require.True(t, found, "a finished job with a hold row is never pruned, whatever held_open says")
		_, found, err = db.MediaJobByID(heldOpen.ID)
		require.NoError(t, err)
		require.True(t, found, "a finished job with held_open is never pruned")
		_, found, err = db.MediaJobByID(control.ID)
		require.NoError(t, err)
		require.False(t, found, "the same job holding nothing is pruned")
	})
}

// A6: a dispute writes its chargeback rows and the charge's recovered amount in one transaction,
// once: the top-up stops counting as paid, and a redelivery adds nothing.
func TestChargebackOnChargeRecordsRecoveryOnce(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		now := time.Now()
		al, sess, pi, ch := uniq("al"), uniq("cs"), uniq("pi"), uniq("ch")
		_, _, err := db.CreditOnce("stripe:"+sess, al, 10)
		require.NoError(t, err)
		require.NoError(t, db.LinkCharge(sess, pi, ch, al, 10))
		dp := uniq("dp")
		res, err := db.ChargebackOnCharge(dp, al, "", []string{pi, ch}, 4, now)
		require.NoError(t, err)
		require.False(t, res.AlreadyHandled)
		paid, err := db.HasPaidTopup(al)
		require.NoError(t, err)
		require.False(t, paid, "a charged-back top-up is not paid")
		res, err = db.ChargebackOnCharge(dp, al, "", []string{pi, ch}, 4, now)
		require.NoError(t, err)
		require.True(t, res.AlreadyHandled, "a redelivered dispute is handled once")
		// 4 of the charge's 10 were recovered once, not twice: a refund of the whole charge
		// recovers the other 6.
		_, eff, err := db.RefundLineage(uniq("re"), []string{pi, ch}, al, "", 10, now)
		require.NoError(t, err)
		require.InDelta(t, 6, eff, 1e-9)
	})
}

// A10: each try at a missing column's table lock waits about 1 s, so reads of the table queue at
// most that long behind one try, and there are enough tries to outlast a short transaction.
func TestColumnLockWaitIsShort(t *testing.T) {
	require.LessOrEqual(t, columnLockTimeout, time.Second, "one try holds up the table's reads at most this long")
	require.GreaterOrEqual(t, columnTries, 10)
	require.GreaterOrEqual(t, time.Duration(columnTries)*columnLockTimeout+time.Duration(columnTries-1)*columnRetryPause,
		15*time.Second, "the tries together still wait out a transaction of several seconds")
}

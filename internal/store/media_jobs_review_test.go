package store

// media_jobs_review_test.go: fixes from the fresh review of media slice 3 (docs/media-api.md M6,
// M10): media never spends starter credit and always pays the station its full share; a settle and
// a close of the same job never deadlock on Postgres.

import (
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"rogerai.fm/roger/v7/internal/protocol"
)

func seedOf(t *testing.T, db Store, wallet string) float64 {
	t.Helper()
	switch d := db.(type) {
	case *Mem:
		d.mu.Lock()
		defer d.mu.Unlock()
		return d.seedRemain[wallet]
	case *Postgres:
		var v float64
		require.NoError(t, d.db.QueryRow(`SELECT seed_remaining FROM rogerai.wallet WHERE usr=$1`, wallet).Scan(&v))
		return v
	}
	t.Fatalf("unknown store %T", db)
	return 0
}

func TestMediaSettleNeverSpendsSeed(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		al := uniq("al")
		_, err := db.BalanceOf(al, 1.0) // 1.00 starter credit
		require.NoError(t, err)
		fund(t, db, al, 10) // 10.00 paid
		j := testMediaJob(al, 1, 0.5)
		j.Node = uniq("node")
		res, err := db.CreateMediaJob(j, HoldGuard{}, lim())
		require.NoError(t, err)
		require.True(t, res.Created)
		c, ok, err := db.SettleMediaFile(j.ID, 0, 0.5, protocol.UsageReceipt{RequestID: j.ID + "/0", NodeID: j.Node, TS: 1}, nil)
		require.NoError(t, err)
		require.True(t, ok)
		require.InDelta(t, 0.5, c, 1e-12)
		e, err := db.EarningsOf(j.Node)
		require.NoError(t, err)
		require.InDelta(t, 0.45, e, 1e-9, "the station earns its full share of a media charge")
		require.InDelta(t, 1.0, seedOf(t, db, al), 1e-9, "starter credit is never spent on media (M10)")
		require.InDelta(t, 10.5, balanceOf(t, db, al), 1e-9, "the charge came out of paid funds")
	})
}

func TestMediaSettleAndCloseNeverDeadlock(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		al := uniq("al")
		fund(t, db, al, 500)
		var mu sync.Mutex
		var deadlocks, other []string
		var wg sync.WaitGroup
		for i := 0; i < 200; i++ {
			j := testMediaJob(al, 1, 1)
			l := lim()
			l.DailyCap, l.MaxActive = 1e9, 1e9
			res, err := db.CreateMediaJob(j, HoldGuard{}, l)
			require.NoError(t, err)
			require.True(t, res.Created)
			wg.Add(2)
			note := func(err error) {
				if err == nil {
					return
				}
				mu.Lock()
				defer mu.Unlock()
				if strings.Contains(err.Error(), "40P01") || strings.Contains(err.Error(), "deadlock") {
					deadlocks = append(deadlocks, err.Error())
				} else {
					other = append(other, err.Error())
				}
			}
			go func(id string) {
				defer wg.Done()
				_, _, err := db.SettleMediaFile(id, 0, 0.5, protocol.UsageReceipt{RequestID: id + "/0", NodeID: "node-1", TS: int64(i)}, nil)
				note(err)
			}(j.ID)
			go func(id string) {
				defer wg.Done()
				_, err := db.CloseMediaJobHold(id)
				note(err)
			}(j.ID)
		}
		wg.Wait()
		require.Empty(t, deadlocks, "settle and close lock the job row first, then the hold row")
		require.Empty(t, other)
		_ = strconv.Itoa
	})
}

// RR6 (re-review 2026-12-13): the twin rule is decided inside the settle, under the job's lock.
// Two files of one job with the same sha256: the second to settle is free, in turn or at once.
func TestMediaSettleDuplicateIsFreeInsideTheSettle(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		al := uniq("al")
		fund(t, db, al, 100)
		twins := func() MediaJob {
			j := testMediaJob(al, 2, 1)
			j.Files[1].SHA256 = j.Files[0].SHA256
			l := lim()
			l.DailyCap, l.MaxActive = 1e9, 1e9
			res, err := db.CreateMediaJob(j, HoldGuard{}, l)
			require.NoError(t, err)
			require.True(t, res.Created)
			return j
		}
		settle := func(id string, i int) float64 {
			c, ok, err := db.SettleMediaFile(id, i, 0.5, protocol.UsageReceipt{RequestID: id + "/" + strconv.Itoa(i), NodeID: "node-1", TS: 1}, nil)
			require.NoError(t, err)
			require.True(t, ok)
			return c
		}
		j := twins()
		require.InDelta(t, 0.5, settle(j.ID, 1), 1e-12)
		require.Zero(t, settle(j.ID, 0), "the twin is settled: this one is a duplicate")

		for range 20 {
			j := twins()
			var wg sync.WaitGroup
			var mu sync.Mutex
			total := 0.0
			for i := range 2 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					c := settle(j.ID, i)
					mu.Lock()
					total += c
					mu.Unlock()
				}()
			}
			wg.Wait()
			require.InDelta(t, 0.5, total, 1e-12, "two twins settling at once are billed once")
		}
	})
}

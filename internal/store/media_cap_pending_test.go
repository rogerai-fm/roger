package store

// media_cap_pending_test.go: a raise of the daily media cap waits 24 hours (F4a, founder ruling
// 2026-12-10). The store keeps one pending raise per account; it moves into the cap only once
// due, and any direct cap change (an owner lowering it, an admin setting it) drops it.

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestMediaCapPendingRaise(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		ana := uniq("ana")
		_, _, _, set, err := db.MediaCapPending(ana)
		require.NoError(t, err)
		require.False(t, set)

		require.NoError(t, db.SetMediaCapPending(ana, 60, "owner", 1000))
		c, src, due, set, err := db.MediaCapPending(ana)
		require.NoError(t, err)
		require.True(t, set)
		require.Equal(t, 60.0, c)
		require.Equal(t, "owner", src)
		require.Equal(t, int64(1000), due)

		// Not due yet: nothing moves.
		applied, _, _, err := db.ApplyDueMediaCap(ana, 999)
		require.NoError(t, err)
		require.False(t, applied)
		_, _, set, _ = db.MediaCap(ana)
		require.False(t, set)

		// Due: it moves into the cap and the pending row is gone.
		applied, c, src, err = db.ApplyDueMediaCap(ana, 1000)
		require.NoError(t, err)
		require.True(t, applied)
		require.Equal(t, 60.0, c)
		require.Equal(t, "owner", src)
		c, _, set, _ = db.MediaCap(ana)
		require.True(t, set)
		require.Equal(t, 60.0, c)
		_, _, _, set, _ = db.MediaCapPending(ana)
		require.False(t, set)
		applied, _, _, err = db.ApplyDueMediaCap(ana, 5000)
		require.NoError(t, err)
		require.False(t, applied, "a raise applies once")
	})
}

func TestMediaCapSetDropsPendingRaise(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		ana := uniq("ana")
		require.NoError(t, db.SetMediaCapPending(ana, 80, "owner", 1000))
		require.NoError(t, db.SetMediaCap(ana, 5, "owner")) // a lower applies now and cancels the raise
		_, _, _, set, err := db.MediaCapPending(ana)
		require.NoError(t, err)
		require.False(t, set)
		applied, _, _, err := db.ApplyDueMediaCap(ana, 9999)
		require.NoError(t, err)
		require.False(t, applied)
		c, _, _, _ := db.MediaCap(ana)
		require.Equal(t, 5.0, c)
	})
}

func TestMediaCapPendingReplacedAndRefused(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		ana := uniq("ana")
		require.NoError(t, db.SetMediaCapPending(ana, 40, "owner", 1000))
		require.NoError(t, db.SetMediaCapPending(ana, 90, "owner", 2000)) // a new ask restarts the clock
		c, _, due, _, _ := db.MediaCapPending(ana)
		require.Equal(t, 90.0, c)
		require.Equal(t, int64(2000), due)
		require.Error(t, db.SetMediaCapPending(ana, -1, "owner", 3000))
		require.NoError(t, db.ClearMediaCapPending(ana))
		_, _, _, set, _ := db.MediaCapPending(ana)
		require.False(t, set)
	})
}

func TestMediaCapApplyDueOnceUnderRace(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		ana := uniq("ana")
		require.NoError(t, db.SetMediaCapPending(ana, 70, "owner", 1000))
		var wg sync.WaitGroup
		var mu sync.Mutex
		n := 0
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ok, _, _, err := db.ApplyDueMediaCap(ana, 1000)
				require.NoError(t, err)
				if ok {
					mu.Lock()
					n++
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		require.Equal(t, 1, n)
	})
}

func TestMediaCapSetIfOnlyOverWhatWasRead(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		ana := uniq("ana")
		ok, err := db.SetMediaCapIf(ana, 20, "owner", MediaCapSeen{Set: false})
		require.NoError(t, err)
		require.True(t, ok, "no row read, no row there")
		c, _, _, _ := db.MediaCap(ana)
		require.Equal(t, 20.0, c)

		require.NoError(t, db.SetMediaCap(ana, 2, "admin")) // an admin lands after the owner read
		ok, err = db.SetMediaCapIf(ana, 20, "owner", MediaCapSeen{Set: true, Cap: 20, Source: "owner"})
		require.NoError(t, err)
		require.False(t, ok, "the admin change wins")
		c, src, _, _ := db.MediaCap(ana)
		require.Equal(t, 2.0, c)
		require.Equal(t, "admin", src)

		require.NoError(t, db.SetMediaCapPending(ana, 60, "owner", 1000))
		ok, err = db.SetMediaCapIf(ana, 5, "owner", MediaCapSeen{Set: true, Cap: 2, Source: "admin"})
		require.NoError(t, err)
		require.True(t, ok)
		_, _, _, set, _ := db.MediaCapPending(ana)
		require.False(t, set, "a set drops the pending raise")
	})
}

func TestMediaTopupReversedSince(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		ana := uniq("ana")
		_, _, err := db.CreditOnce("stripe:"+ana, ana, 10)
		require.NoError(t, err)
		since := time.Now().Add(-time.Minute).Unix()
		rev, err := db.MediaTopupReversedSince(ana, since)
		require.NoError(t, err)
		require.False(t, rev, "a top-up alone is no reversal")
		_, err = db.Chargeback("dp_"+ana, ana, "", 10, time.Now())
		require.NoError(t, err)
		rev, err = db.MediaTopupReversedSince(ana, since)
		require.NoError(t, err)
		require.True(t, rev)
		rev, err = db.MediaTopupReversedSince(ana, time.Now().Add(time.Hour).Unix())
		require.NoError(t, err)
		require.False(t, rev, "only reversals at or after the time count")
	})
}

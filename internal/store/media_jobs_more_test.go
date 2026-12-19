package store

// media_jobs_more_test.go: the media job store's edges (lookups that miss, refused updates, the
// verify claim, sweeps), on both stores.

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"rogerai.fm/roger/v7/internal/protocol"
)

func TestMediaJobStoreEdges(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		alice := uniq("alice")
		fund(t, db, alice, 10)

		_, found, err := db.MediaJobByID("img_missing")
		require.NoError(t, err)
		require.False(t, found)
		_, ok, err := db.UpdateMediaJob("img_missing", nil, func(*MediaJob) bool { return true })
		require.NoError(t, err)
		require.False(t, ok)
		_, found, err = db.MediaJobByIdem(alice, "", protocol.ModalityImage, 0)
		require.NoError(t, err)
		require.False(t, found)
		_, found, err = db.MediaJobByIdem(alice, "nope", protocol.ModalityImage, 0)
		require.NoError(t, err)
		require.False(t, found)
		_, ok, err = db.SettleMediaFile("img_missing", 0, 1, protocol.UsageReceipt{}, nil)
		require.NoError(t, err)
		require.False(t, ok)
		back, err := db.CloseMediaJobHold("img_missing")
		require.NoError(t, err)
		require.Zero(t, back)

		j := testMediaJob(alice, 2, 0.02)
		j.IdemKey, j.Fingerprint = "idem-a", "fp"
		res, err := db.CreateMediaJob(j, HoldGuard{}, lim())
		require.NoError(t, err)
		require.True(t, res.Created)
		got, found, err := db.MediaJobByIdem(alice, "idem-a", protocol.ModalityImage, 0)
		require.NoError(t, err)
		require.True(t, found)
		require.Equal(t, j.ID, got.ID)

		// fn refusing changes nothing; an out-of-range or resolved file never settles.
		_, ok, err = db.UpdateMediaJob(j.ID, nil, func(*MediaJob) bool { return false })
		require.NoError(t, err)
		require.False(t, ok)
		_, ok, err = db.SettleMediaFile(j.ID, 7, 0.01, protocol.UsageReceipt{RequestID: j.ID + "/7"}, nil)
		require.NoError(t, err)
		require.False(t, ok)
		_, ok, err = db.UpdateMediaJob(j.ID, nil, func(x *MediaJob) bool { x.Files[1].Unusable = true; return true })
		require.NoError(t, err)
		require.True(t, ok)
		_, ok, err = db.SettleMediaFile(j.ID, 1, 0.01, protocol.UsageReceipt{RequestID: j.ID + "/1"}, nil)
		require.NoError(t, err)
		require.False(t, ok)

		// The verify claim: one claimant until the lease runs out.
		now := time.Now().UnixMilli()
		_, ok, err = db.UpdateMediaJob(j.ID, nil, func(x *MediaJob) bool {
			x.Status, x.Ready, x.VerifyAt = MediaReady, now-1000, now-1
			return true
		})
		require.NoError(t, err)
		require.True(t, ok)
		claimed, err := db.ClaimMediaVerify(now, time.Minute, 0)
		require.NoError(t, err)
		require.Len(t, claimed, 1)
		again, err := db.ClaimMediaVerify(now, time.Minute, 0)
		require.NoError(t, err)
		require.Empty(t, again, "a claimed job is not claimed twice inside its lease")
		later, err := db.ClaimMediaVerify(now+2*time.Minute.Milliseconds(), time.Minute, 1)
		require.NoError(t, err)
		require.Len(t, later, 1, "the lease ends and the next instance may claim it")

		ready, err := db.MediaJobsInStatus(MediaReady, "", now, 0)
		require.NoError(t, err)
		require.Len(t, ready, 1)
		queued, err := db.MediaJobsInStatus(MediaQueued, "", now, 1)
		require.NoError(t, err)
		require.Empty(t, queued)

		// Free jobs place no hold and count nothing.
		free := testMediaJob(alice, 1, 0)
		res, err = db.CreateMediaJob(free, HoldGuard{}, lim())
		require.NoError(t, err)
		require.True(t, res.Created)
		require.InDelta(t, 9.98, balanceOf(t, db, alice), 1e-9)

		// A wallet with no row cannot hold; a monthly cap refuses over it.
		res, err = db.CreateMediaJob(testMediaJob(uniq("nobody"), 1, 0.01), HoldGuard{}, lim())
		require.NoError(t, err)
		require.True(t, res.NoFunds)
		res, err = db.CreateMediaJob(testMediaJob(alice, 1, 0.01), HoldGuard{MonthlyCap: 0.005, Now: time.Now()}, lim())
		require.NoError(t, err)
		require.True(t, res.OverCap)

		a, err := db.MediaAudits(0)
		require.NoError(t, err)
		require.Empty(t, a)
		require.NoError(t, db.MediaFetchClose(alice, "never-opened", "2026-12-09", 0))
	})
}

func TestMediaTerminalAndRefs(t *testing.T) {
	for _, s := range []string{MediaExpired, MediaFailed, MediaCancelled} {
		require.True(t, MediaTerminal(s))
	}
	require.False(t, MediaTerminal(MediaReady))
	require.True(t, mediaHoldRef("img_x"))
	require.True(t, mediaHoldRef("vid_x"))
	require.False(t, mediaHoldRef("req_x"))
	require.NotEqual(t, MediaFingerprint("a", "bc"), MediaFingerprint("ab", "c"), "length-prefixed parts")
	require.False(t, finiteNonNeg(-1))
	require.True(t, (MediaFile{WrittenOff: true}).Resolved())
}

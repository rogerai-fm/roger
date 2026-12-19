package store

// media_jobs_finish_test.go: a terminal change and the return of the job's hold are one step, and a
// sweep returns any hold still attached to a finished job (docs/media-api.md M6, M8).

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFinishMediaJobReturnsTheHoldInTheSameStep(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		al := uniq("al")
		fund(t, db, al, 10)
		j := testMediaJob(al, 1, 0.3)
		_, err := db.CreateMediaJob(j, HoldGuard{}, lim())
		require.NoError(t, err)
		require.InDelta(t, 9.7, balanceOf(t, db, al), 1e-9)
		got, changed, back, err := db.FinishMediaJob(j.ID, []string{MediaQueued}, func(x *MediaJob) bool {
			x.Status, x.Reason = MediaFailed, "queue_timeout"
			return true
		})
		require.NoError(t, err)
		require.True(t, changed)
		require.Equal(t, MediaFailed, got.Status)
		require.InDelta(t, 0.3, back, 1e-12)
		require.Zero(t, got.HeldOpen)
		require.InDelta(t, 10, balanceOf(t, db, al), 1e-9)
		// Not in a from status: nothing changes, nothing moves.
		_, changed, back, err = db.FinishMediaJob(j.ID, []string{MediaQueued}, func(x *MediaJob) bool { return true })
		require.NoError(t, err)
		require.False(t, changed)
		require.Zero(t, back)
		_, changed, _, err = db.FinishMediaJob("img_nope", nil, func(x *MediaJob) bool { return true })
		require.NoError(t, err)
		require.False(t, changed)
		// fn declining changes nothing.
		k := testMediaJob(al, 1, 0.1)
		_, err = db.CreateMediaJob(k, HoldGuard{}, lim())
		require.NoError(t, err)
		_, changed, back, err = db.FinishMediaJob(k.ID, nil, func(x *MediaJob) bool { return false })
		require.NoError(t, err)
		require.False(t, changed)
		require.Zero(t, back)
	})
}

func TestCloseTerminalMediaHoldsSweepsAStuckHold(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		al := uniq("al")
		fund(t, db, al, 10)
		j := testMediaJob(al, 1, 0.4)
		_, err := db.CreateMediaJob(j, HoldGuard{}, lim())
		require.NoError(t, err)
		// The old two-step path: the status committed, the close never ran.
		_, changed, err := db.UpdateMediaJob(j.ID, nil, func(x *MediaJob) bool { x.Status = MediaFailed; return true })
		require.NoError(t, err)
		require.True(t, changed)
		require.InDelta(t, 9.6, balanceOf(t, db, al), 1e-9)
		n, err := db.CloseTerminalMediaHolds(500)
		require.NoError(t, err)
		require.GreaterOrEqual(t, n, 1)
		require.InDelta(t, 10, balanceOf(t, db, al), 1e-9, "a finished job's stuck hold goes back")
		got, _, _ := db.MediaJobByID(j.ID)
		require.Zero(t, got.HeldOpen)
		n2, err := db.CloseTerminalMediaHolds(500)
		require.NoError(t, err)
		require.InDelta(t, 10, balanceOf(t, db, al), 1e-9, "exactly once")
		_ = n2
	})
}

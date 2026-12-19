package store

// media_video_jobs_test.go: what a video job adds to the job record (J10, V5, M3, 2026-12-12) and
// the modality scoping of idempotency (J9) and the sweep's status list (J6), on both stores.

import (
	"crypto/rand"
	"encoding/hex"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"rogerai.fm/roger/v7/internal/protocol"
)

func testVideoJob(payer string, hold float64) MediaJob {
	j := testMediaJob(payer, 1, hold)
	var id [16]byte
	_, _ = rand.Read(id[:])
	j.ID = "vid_" + hex.EncodeToString(id[:])
	j.Modality, j.Model, j.Size = protocol.ModalityVideo, "acme/video-1", ""
	j.Seconds, j.Aspect, j.Resolution, j.Audio, j.MaxSeconds = 5, "9:16", "480p", true, 15
	j.Files[0].MediaType = "video/mp4"
	return j
}

func TestVideoJobRecordKeepsItsShape(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		alice := uniq("alice")
		fund(t, db, alice, 10)
		j := testVideoJob(alice, 0.25)
		res, err := db.CreateMediaJob(j, HoldGuard{Now: time.Now()}, MediaCreateLimits{MaxActive: 3, DailyCap: 20, MaxPrice: 10})
		require.NoError(t, err)
		require.True(t, res.Created)
		got, ok, err := db.MediaJobByID(j.ID)
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, 5, got.Seconds)
		require.Equal(t, "9:16", got.Aspect)
		require.Equal(t, "480p", got.Resolution)
		require.True(t, got.Audio)
		require.Equal(t, 15, got.MaxSeconds)
		// the measured and billed milliseconds ride on the file (M3, the ledger note of 2026-12-12)
		_, _, err = db.UpdateMediaJob(j.ID, nil, func(x *MediaJob) bool {
			x.Files[0].Width, x.Files[0].Height, x.Files[0].DurationMs, x.Files[0].BilledMs = 480, 848, 5041, 5000
			return true
		})
		require.NoError(t, err)
		got, _, _ = db.MediaJobByID(j.ID)
		require.Equal(t, int64(5041), got.Files[0].DurationMs)
		require.Equal(t, int64(5000), got.Files[0].BilledMs)
		require.Equal(t, 848, got.Files[0].Height)
	})
}

func TestMediaIdempotencyIsPerModality(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		alice := uniq("alice")
		fund(t, db, alice, 10)
		img := testMediaJob(alice, 1, 0.01)
		img.IdemKey, img.Fingerprint = "k1", "fp-image"
		res, err := db.CreateMediaJob(img, HoldGuard{Now: time.Now()}, lim())
		require.NoError(t, err)
		require.True(t, res.Created)
		// J9 (2026-12-12): the same key on the other modality is a new job, never a 422.
		vid := testVideoJob(alice, 0.25)
		vid.IdemKey, vid.Fingerprint = "k1", "fp-video"
		res, err = db.CreateMediaJob(vid, HoldGuard{Now: time.Now()}, MediaCreateLimits{MaxActive: 3, DailyCap: 20, MaxPrice: 10})
		require.NoError(t, err)
		require.True(t, res.Created, "%+v", res)
		j, ok, err := db.MediaJobByIdem(alice, "k1", protocol.ModalityVideo, 0)
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, vid.ID, j.ID)
		j, ok, err = db.MediaJobByIdem(alice, "k1", protocol.ModalityImage, 0)
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, img.ID, j.ID)
	})
}

func TestMediaJobsInStatusByModality(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		alice := uniq("alice")
		fund(t, db, alice, 10)
		img := testMediaJob(alice, 1, 0.01)
		vid := testVideoJob(alice, 0.25)
		for _, j := range []MediaJob{img, vid} {
			res, err := db.CreateMediaJob(j, HoldGuard{Now: time.Now()}, MediaCreateLimits{MaxActive: 3, DailyCap: 20, MaxPrice: 10})
			require.NoError(t, err)
			require.True(t, res.Created)
		}
		has := func(js []MediaJob, id string) bool {
			for _, j := range js {
				if j.ID == id {
					return true
				}
			}
			return false
		}
		now := time.Now().Add(time.Minute).UnixMilli()
		vs, err := db.MediaJobsInStatus(MediaQueued, protocol.ModalityVideo, now, 0)
		require.NoError(t, err)
		require.True(t, has(vs, vid.ID))
		require.False(t, has(vs, img.ID))
		is, err := db.MediaJobsInStatus(MediaQueued, protocol.ModalityImage, now, 0)
		require.NoError(t, err)
		require.True(t, has(is, img.ID))
		require.False(t, has(is, vid.ID))
		all, err := db.MediaJobsInStatus(MediaQueued, "", now, 0)
		require.NoError(t, err)
		require.True(t, has(all, img.ID) && has(all, vid.ID))
	})
}

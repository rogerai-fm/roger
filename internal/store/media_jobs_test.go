package store

// media_jobs_test.go: the media job store's money rules, on the in-memory store and on a real
// Postgres (docs/media-api.md J8, J9, J10, F4, M2, M4, M6, M10, Z1; features/media/image_metering.feature
// "the job owns its hold" and media_flags.feature "the daily media spend cap").

import (
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"rogerai.fm/roger/v7/internal/pgtest"
	"rogerai.fm/roger/v7/internal/protocol"
)

type mediaStoreUnderTest interface {
	Store
	MediaStore
}

func eachMediaStore(t *testing.T, run func(t *testing.T, db mediaStoreUnderTest)) {
	t.Run("mem", func(t *testing.T) { run(t, NewMem()) })
	t.Run("postgres", func(t *testing.T) {
		dsn := pgtest.DSN(t)
		if dsn == "" {
			t.Skip("ROGERAI_TEST_DATABASE_URL not set")
		}
		run(t, freshPostgres(t, dsn))
	})
}

var mediaSeq int

// uniq names a wallet for one test run: the Postgres database outlives a single test.
func uniq(name string) string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return name + "-" + hex.EncodeToString(b[:])
}

func testMediaJob(payer string, n int, hold float64) MediaJob {
	mediaSeq++
	files := make([]MediaFile, n)
	for i := range files {
		files[i] = MediaFile{Index: i, SHA256: strconv.Itoa(mediaSeq) + "-" + strconv.Itoa(i), Bytes: 100, MediaType: "image/png"}
	}
	var id [16]byte
	_, _ = rand.Read(id[:])
	return MediaJob{ID: "img_" + hex.EncodeToString(id[:]), Payer: payer, Account: payer,
		Node: "node-1", StationAcct: "acct-op", Model: "qwen/qwen-image-3", Modality: protocol.ModalityImage,
		Status: MediaQueued, Prompt: "a cat", Size: "1000x1000", Day: "2026-12-09", N: n, PriceOut: 10000,
		MinPerFile: 0.005, Share: 0.9, Hold: hold, Created: time.Now().UnixMilli(), Files: files}
}

func fund(t *testing.T, db Store, user string, amount float64) {
	t.Helper()
	_, _, err := db.CreditOnce("stripe:"+user+strconv.Itoa(mediaSeq), user, amount)
	require.NoError(t, err)
}

func balanceOf(t *testing.T, db Store, user string) float64 {
	t.Helper()
	b, err := db.BalanceOf(user, 0)
	require.NoError(t, err)
	return b
}

func lim() MediaCreateLimits {
	return MediaCreateLimits{MaxActive: 4, DailyCap: 20, MaxPrice: 2, IdemSince: 0}
}

func TestMediaJobHoldAndSettlePerFile(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		alice := uniq("alice")
		fund(t, db, alice, 10)
		j := testMediaJob(alice, 4, 0.04)
		res, err := db.CreateMediaJob(j, HoldGuard{}, lim())
		require.NoError(t, err)
		require.True(t, res.Created)
		require.InDelta(t, 9.96, balanceOf(t, db, alice), 1e-9, "the whole hold leaves the balance at once (M2)")

		for i := 0; i < 2; i++ {
			c, ok, err := db.SettleMediaFile(j.ID, i, 0.01, protocol.UsageReceipt{RequestID: j.ID + "/" + strconv.Itoa(i), NodeID: "node-1", TS: 1}, nil)
			require.NoError(t, err)
			require.True(t, ok)
			require.InDelta(t, 0.01, c, 1e-12)
		}
		got, _, err := db.MediaJobByID(j.ID)
		require.NoError(t, err)
		require.InDelta(t, 0.02, got.HeldOpen, 1e-12, "the hold row keeps what the two settles did not take")
		require.InDelta(t, 0.02, got.Charged, 1e-12)
		require.InDelta(t, 9.96, balanceOf(t, db, alice), 1e-9, "no refund before the last file")

		// A redelivered settle moves nothing.
		_, ok, err := db.SettleMediaFile(j.ID, 0, 0.01, protocol.UsageReceipt{RequestID: j.ID + "/0", NodeID: "node-1", TS: 1}, nil)
		require.NoError(t, err)
		require.False(t, ok)

		back, err := db.CloseMediaJobHold(j.ID)
		require.NoError(t, err)
		require.InDelta(t, 0.02, back, 1e-12)
		require.InDelta(t, 9.98, balanceOf(t, db, alice), 1e-9)
		back, err = db.CloseMediaJobHold(j.ID)
		require.NoError(t, err)
		require.Zero(t, back, "the rest of the hold goes back exactly once")
		require.InDelta(t, 9.98, balanceOf(t, db, alice), 1e-9)
	})
}

func TestMediaJobHoldSurvivesTheOrphanSweep(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		alice := uniq("alice")
		fund(t, db, alice, 10)
		j := testMediaJob(alice, 1, 0.01)
		res, err := db.CreateMediaJob(j, HoldGuard{}, lim())
		require.NoError(t, err)
		require.True(t, res.Created)
		ok, err := db.HoldFor(alice, "chat-req-1", 0.5)
		require.NoError(t, err)
		require.True(t, ok)
		n, err := db.ReleaseStaleHolds(time.Now().Add(time.Hour))
		require.NoError(t, err)
		require.Equal(t, 1, n, "the chat relay hold is reclaimed, the media job's is not (M6)")
		c, settled, err := db.SettleMediaFile(j.ID, 0, 0.01, protocol.UsageReceipt{RequestID: j.ID + "/0", NodeID: "node-1", TS: 1}, nil)
		require.NoError(t, err)
		require.True(t, settled)
		require.InDelta(t, 0.01, c, 1e-12)
		require.InDelta(t, 9.99, balanceOf(t, db, alice), 1e-9, "no double refund")
	})
}

func TestMediaJobNoHoldRowMovesNoMoney(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		alice := uniq("alice")
		fund(t, db, alice, 10)
		j := testMediaJob(alice, 1, 0.01)
		j.Node = uniq("node")
		_, err := db.CreateMediaJob(j, HoldGuard{}, lim())
		require.NoError(t, err)
		_, err = db.CloseMediaJobHold(j.ID) // the job failed and refunded
		require.NoError(t, err)
		_, ok, err := db.SettleMediaFile(j.ID, 0, 0.01, protocol.UsageReceipt{RequestID: j.ID + "/0", NodeID: j.Node, TS: 1}, nil)
		require.NoError(t, err)
		require.False(t, ok)
		require.InDelta(t, 10, balanceOf(t, db, alice), 1e-9)
		e, err := db.EarningsOf(j.Node)
		require.NoError(t, err)
		require.Zero(t, e)
	})
}

func TestMediaJobCreateLimits(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		alice := uniq("alice")
		fund(t, db, alice, 100)
		// Idempotency: same key and body replays, another body is a mismatch (J9).
		j := testMediaJob(alice, 1, 0.01)
		j.IdemKey, j.Fingerprint = "k1", "fp1"
		res, err := db.CreateMediaJob(j, HoldGuard{}, lim())
		require.NoError(t, err)
		require.True(t, res.Created)
		again := testMediaJob(alice, 1, 0.01)
		again.IdemKey, again.Fingerprint = "k1", "fp1"
		res, err = db.CreateMediaJob(again, HoldGuard{}, lim())
		require.NoError(t, err)
		require.True(t, res.Replay)
		require.Equal(t, j.ID, res.Job.ID)
		again.Fingerprint = "fp2"
		res, err = db.CreateMediaJob(again, HoldGuard{}, lim())
		require.NoError(t, err)
		require.True(t, res.IdemMismatch)
		require.InDelta(t, 99.99, balanceOf(t, db, alice), 1e-9, "one hold for the key")

		// Concurrency: 4 active image jobs per account (J8).
		for i := 0; i < 3; i++ {
			res, err = db.CreateMediaJob(testMediaJob(alice, 1, 0.01), HoldGuard{}, lim())
			require.NoError(t, err)
			require.True(t, res.Created)
		}
		res, err = db.CreateMediaJob(testMediaJob(alice, 1, 0.01), HoldGuard{}, lim())
		require.NoError(t, err)
		require.True(t, res.OverActive)

		// Daily cap counts charged plus open holds; max_price comes after it (F4, M4).
		l := lim()
		l.MaxActive = 0
		l.DailyCap = 0.05
		res, err = db.CreateMediaJob(testMediaJob(alice, 1, 0.02), HoldGuard{}, l)
		require.NoError(t, err)
		require.True(t, res.OverDaily, "0.04 open + 0.02 is over 0.05")
		l.DailyCap = 20
		l.MaxPrice = 0.015
		res, err = db.CreateMediaJob(testMediaJob(alice, 1, 0.02), HoldGuard{}, l)
		require.NoError(t, err)
		require.True(t, res.OverMaxPrice)
		used, err := db.MediaDailyUsage(alice, "2026-12-09")
		require.NoError(t, err)
		require.InDelta(t, 0.04, used, 1e-12)
	})
}

func TestMediaJobSeedCreditCannotPay(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		seedy := uniq("seedy")
		_, err := db.BalanceOf(seedy, 1.0) // starter credit only
		require.NoError(t, err)
		res, err := db.CreateMediaJob(testMediaJob(seedy, 1, 0.01), HoldGuard{}, lim())
		require.NoError(t, err)
		require.True(t, res.SeedOnly, "seed credits cannot pay for media (M10)")
		require.InDelta(t, 1.0, balanceOf(t, db, seedy), 1e-9)
	})
}

func TestMediaJobConcurrentSubmitsCannotJointlyBreakTheCap(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		ana := uniq("ana")
		fund(t, db, ana, 50)
		l := lim()
		l.DailyCap = 0.7
		var wg sync.WaitGroup
		var mu sync.Mutex
		created := 0
		for i := 0; i < 2; i++ {
			j := testMediaJob(ana, 1, 0.7)
			wg.Add(1)
			go func() {
				defer wg.Done()
				res, err := db.CreateMediaJob(j, HoldGuard{}, l)
				require.NoError(t, err)
				if res.Created {
					mu.Lock()
					created++
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		require.Equal(t, 1, created)
	})
}

func TestMediaCapAndPaidTopup(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		ana := uniq("ana")
		paid, err := db.HasPaidTopup(ana)
		require.NoError(t, err)
		require.False(t, paid)
		_, err = db.AddCredits(ana, 5) // admin credit is not a paid top-up
		require.NoError(t, err)
		paid, _ = db.HasPaidTopup(ana)
		require.False(t, paid)
		_, _, err = db.CreditOnce("apple:"+ana, ana, 4.99)
		require.NoError(t, err)
		paid, _ = db.HasPaidTopup(ana)
		require.True(t, paid)

		_, _, set, err := db.MediaCap(ana)
		require.NoError(t, err)
		require.False(t, set)
		require.NoError(t, db.SetMediaCap(ana, 50, "owner"))
		c, src, set, err := db.MediaCap(ana)
		require.NoError(t, err)
		require.True(t, set)
		require.Equal(t, 50.0, c)
		require.Equal(t, "owner", src)
		require.Error(t, db.SetMediaCap(ana, -1, "owner"))
	})
}

func TestMediaFetchLimitsAcrossCallers(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		ana := uniq("ana")
		for i := 0; i < 4; i++ {
			r, err := db.MediaFetchOpen(ana, "f"+strconv.Itoa(i), "2026-12-09", 10, 4, 100, time.Minute)
			require.NoError(t, err)
			require.Empty(t, r)
		}
		r, err := db.MediaFetchOpen(ana, "f4", "2026-12-09", 10, 4, 100, time.Minute)
		require.NoError(t, err)
		require.Equal(t, MediaRefusedOpen, r)
		require.NoError(t, db.MediaFetchClose(ana, "f0", "2026-12-09", 10))
		r, err = db.MediaFetchOpen(ana, "f5", "2026-12-09", 71, 4, 100, time.Minute)
		require.NoError(t, err)
		require.Equal(t, MediaRefusedBytes, r, "30 counted + 71 is over 100")
		r, err = db.MediaFetchOpen(ana, "f6", "2026-12-09", 70, 4, 100, time.Minute)
		require.NoError(t, err)
		require.Empty(t, r)
	})
}

func TestMediaSettingsAndAudit(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		_, found, err := db.MediaSettingsJSON()
		require.NoError(t, err)
		require.False(t, found)
		require.NoError(t, db.SetMediaSettingsJSON(`{"image":true}`))
		raw, found, err := db.MediaSettingsJSON()
		require.NoError(t, err)
		require.True(t, found)
		require.Equal(t, `{"image":true}`, raw)
		require.NoError(t, db.AppendMediaAudit(MediaAudit{At: 1, Who: "admin-key", Setting: "image switch", Old: "off", New: "on"}))
		require.NoError(t, db.AppendMediaAudit(MediaAudit{At: 2, Who: "refused:1.2.3.4", Setting: "admin media change", Refused: true}))
		a, err := db.MediaAudits(10)
		require.NoError(t, err)
		require.Len(t, a, 2)
		require.True(t, a[0].Refused, "newest first")
	})
}

func TestMediaJobUpdateIsCompareAndSet(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		alice := uniq("alice")
		fund(t, db, alice, 10)
		j := testMediaJob(alice, 1, 0.01)
		_, err := db.CreateMediaJob(j, HoldGuard{}, lim())
		require.NoError(t, err)
		_, ok, err := db.UpdateMediaJob(j.ID, []string{MediaQueued}, func(x *MediaJob) bool {
			x.Status, x.Dispatched = MediaRunning, 1000
			return true
		})
		require.NoError(t, err)
		require.True(t, ok)
		_, ok, err = db.UpdateMediaJob(j.ID, []string{MediaQueued}, func(x *MediaJob) bool { x.Status = MediaCancelled; return true })
		require.NoError(t, err)
		require.False(t, ok, "cancel after dispatch changes nothing")
		got, found, err := db.MediaJobByID(j.ID)
		require.NoError(t, err)
		require.True(t, found)
		require.Equal(t, MediaRunning, got.Status)
		list, err := db.MediaJobsInStatus(MediaRunning, "", 999, 10)
		require.NoError(t, err)
		require.Len(t, list, 0, "dispatched after the cutoff")
		list, err = db.MediaJobsInStatus(MediaRunning, "", 1000, 10)
		require.NoError(t, err)
		require.Len(t, list, 1)
	})
}

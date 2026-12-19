package agent

// media_review2b_test.go: the second review's station findings (docs/media-api.md, "Second
// review fixes B (2026-12-13)", SB5 to SB8 and SB11): fetches that waited behind jobs, run
// deadlines with no margin, a budget that forgot its day on restart, and a disk check that held
// nothing.

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"rogerai.fm/roger/v7/internal/protocol"
)

// fetchRig is a real media share against a stub broker that hands out the jobs it is given, one
// per poll, and records the chunk posts of fetches.
type fetchRig struct {
	jobs     chan protocol.Job
	chunkAt  chan time.Time
	chunkCtx chan context.Context // set: a chunk post waits on its request until it ends
	upHit    chan struct{}
	release  chan struct{}
	sess     *Session
	store    *MediaStore
	file     string // a stored job id with file 0
}

func newFetchRig(t *testing.T, parallel int, holdChunks bool) *fetchRig {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("HOME", tmp)
	r := &fetchRig{jobs: make(chan protocol.Job, 16), chunkAt: make(chan time.Time, 16),
		upHit: make(chan struct{}, 16), release: make(chan struct{})}
	if holdChunks {
		r.chunkCtx = make(chan context.Context, 16)
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.upHit <- struct{}{}
		select { // the image job runs until the test lets it go
		case <-r.release:
		case <-req.Context().Done():
			return
		}
		writeImages(w, 1, nil)
	}))
	t.Cleanup(up.Close)
	broker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch {
		case strings.HasPrefix(req.URL.Path, "/agent/poll"):
			select {
			case j := <-r.jobs:
				_ = json.NewEncoder(w).Encode(j)
			case <-time.After(200 * time.Millisecond):
				w.WriteHeader(http.StatusNoContent)
			case <-req.Context().Done():
			}
		case req.URL.Path == protocol.MediaChunkPath:
			r.chunkAt <- time.Now()
			if r.chunkCtx != nil {
				_, _ = io.Copy(io.Discard, req.Body) // the server sees a hang-up once the body is read
				r.chunkCtx <- req.Context()
				<-req.Context().Done()
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
		default:
			_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
		}
	}))
	t.Cleanup(broker.Close)
	store, err := OpenMediaStore(filepath.Join(tmp, "media"), 20<<30)
	require.NoError(t, err)
	r.store = store
	r.file = newJobID()
	_, _, err = store.Put(r.file, 0, bytes.NewReader(pngBytes(64)))
	require.NoError(t, err)
	min := 0.03
	sess, err := Start(Config{Broker: broker.URL, Upstream: up.URL + "/api/v1/images", NodeID: "n-fetch-lane",
		Model: "m", Modality: protocol.ModalityImage, MediaSizes: []string{"1024x1024"}, MinPerImage: &min,
		PriceOut: 7000, Parallel: parallel, Media: store})
	require.NoError(t, err)
	r.sess = sess
	t.Cleanup(func() {
		select {
		case <-r.release:
		default:
			close(r.release)
		}
		sess.Stop()
	})
	return r
}

func imageJob(id string) protocol.Job {
	b, _ := json.Marshal(protocol.MediaImageJob{Model: "m", Prompt: "a red fox", N: 1, Size: "1024x1024"})
	return protocol.Job{ID: id, Path: protocol.PathImages, Body: b}
}

func fetchJobFor(job string) protocol.Job {
	b, _ := json.Marshal(protocol.MediaFetch{Fetch: "f_" + job, Job: job, Index: 0, Offset: 0, Length: 64})
	return protocol.Job{ID: "f_" + job, Path: protocol.PathMediaFetch, Body: b}
}

// SB5: with every job slot busy on a long upstream call, a fetch is still picked up at once.
// One job more than --parallel is sent, so every job poller is busy or waiting for a slot and
// only the fetch poller is left to poll; which poller takes which job is a race, so the check runs
// 8 times for each --parallel (RR11: it must fail if the fetch poller served a job in its loop).
func TestMediaFetchIsNotStarvedByJobs(t *testing.T) {
	for _, parallel := range []int{1, 2} {
		for run := range 8 {
			r := newFetchRig(t, parallel, false)
			for range parallel {
				r.jobs <- imageJob(newJobID())
			}
			for range parallel {
				select {
				case <-r.upHit:
				case <-time.After(5 * time.Second):
					t.Fatalf("parallel %d run %d: the jobs never reached the upstream", parallel, run)
				}
			}
			r.jobs <- imageJob(newJobID())
			time.Sleep(50 * time.Millisecond) // a poller takes the extra job
			asked := time.Now()
			r.jobs <- fetchJobFor(r.file)
			select {
			case at := <-r.chunkAt:
				require.Less(t, at.Sub(asked), 3*time.Second)
			case <-time.After(5 * time.Second):
				t.Fatalf("parallel %d run %d: the fetch waited behind %d busy jobs", parallel, run, parallel)
			}
			r.sess.Stop()
			close(r.release)
			waitIdle(t, r.sess)
		}
	}
}

// SB5: Stop ends a fetch in flight; it does not run on with a background context.
func TestMediaFetchStopsWithTheShare(t *testing.T) {
	r := newFetchRig(t, 1, true)
	r.jobs <- fetchJobFor(r.file)
	var ctx context.Context
	select {
	case ctx = <-r.chunkCtx:
	case <-time.After(5 * time.Second):
		t.Fatal("the fetch never posted a chunk")
	}
	r.sess.Stop()
	select {
	case <-ctx.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("the fetch's chunk post outlived Stop")
	}
}

// SB5: the fetch client bounds a dial, a handshake, the broker's answer and a whole chunk.
func TestMediaFetchClientHasTimeouts(t *testing.T) {
	require.Equal(t, 5*time.Minute, mediaClient.Timeout)
	tr, ok := mediaClient.Transport.(*http.Transport)
	require.True(t, ok)
	require.Equal(t, 90*time.Second, tr.ResponseHeaderTimeout)
	require.Equal(t, 10*time.Second, tr.TLSHandshakeTimeout)
	require.NotNil(t, tr.DialContext)
}

// SB6: the station's clocks end a margin before the broker's (image 5 min, video 15 min).
func TestStationDeadlinesLeaveAMargin(t *testing.T) {
	require.Equal(t, 4*time.Minute, imageRunDeadline)
	require.Equal(t, 14*time.Minute, videoRunDeadline)
	require.Equal(t, 12*time.Minute, videoGiveUp)
	require.Equal(t, 30*time.Second, videoPollTimeout)
	require.GreaterOrEqual(t, 15*time.Minute-videoRunDeadline, time.Minute)
	require.GreaterOrEqual(t, videoRunDeadline-videoGiveUp, 2*time.Minute)
}

// SB6: one poll GET that hangs does not use up the run; the next tick polls again.
func TestVideoPollHasItsOwnTimeout(t *testing.T) {
	oldEvery, oldPoll := videoPollEvery, videoPollTimeout
	videoPollEvery, videoPollTimeout = 10*time.Millisecond, 100*time.Millisecond
	t.Cleanup(func() { videoPollEvery, videoPollTimeout = oldEvery, oldPoll })
	var polls atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if polls.Add(1) == 1 {
			<-req.Context().Done() // the first poll hangs
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "v1", "status": "completed"})
	}))
	defer up.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	st, _, err := pollVideo(ctx, Config{Upstream: up.URL}, "v1", time.Now())
	require.NoError(t, err)
	require.Equal(t, "completed", st.Status)
	require.GreaterOrEqual(t, polls.Load(), int32(2))
}

// SB7: a restart does not give the station a fresh day.
func TestMediaBudgetSurvivesARestart(t *testing.T) {
	dir := t.TempDir()
	day := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	b, err := OpenMediaBudget(10, dir)
	require.NoError(t, err)
	b.now = func() time.Time { return day }
	res, ok := b.Reserve(6)
	require.True(t, ok)
	b.Settle(res, 5)

	again, err := OpenMediaBudget(10, dir) // the station restarts the same day
	require.NoError(t, err)
	again.now = func() time.Time { return day.Add(time.Hour) }
	require.InDelta(t, 5, again.Spent(), 1e-9)
	_, ok = again.Reserve(6)
	require.False(t, ok, "a restart must not reset the day")

	next, err := OpenMediaBudget(10, dir) // the next UTC day starts at 0
	require.NoError(t, err)
	next.now = func() time.Time { return day.Add(24 * time.Hour) }
	require.Zero(t, next.Spent())

	fi, err := os.Stat(filepath.Join(dir, mediaBudgetFile))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), fi.Mode().Perm())
}

// SB7: a state file that is there but cannot be read counts the day as spent; a missing one is
// a fresh day.
func TestMediaBudgetFailsSafe(t *testing.T) {
	for name, body := range map[string]string{
		"not JSON":       "{",
		"negative":       `{"day":"2026-12-13","spent":-1}`,
		"not a date":     `{"day":"yesterday","spent":1}`,
		"a string spend": `{"day":"2026-12-13","spent":"1"}`,
	} {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, mediaBudgetFile), []byte(body), 0o600))
		b, err := OpenMediaBudget(10, dir)
		require.NoError(t, err, name)
		b.now = func() time.Time { return time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC) }
		_, ok := b.Reserve(0.01)
		require.False(t, ok, name)
		b.now = func() time.Time { return time.Date(2026, 12, 14, 0, 0, 1, 0, time.UTC) }
		_, ok = b.Reserve(0.01)
		require.True(t, ok, "%s: the next UTC day is a fresh day", name)
	}
	b, err := OpenMediaBudget(10, t.TempDir())
	require.NoError(t, err)
	require.Zero(t, b.Spent())
	// A reservation that cannot be written is refused, so a restart can never forget it.
	ro := t.TempDir()
	b, err = OpenMediaBudget(10, filepath.Join(ro, "gone"))
	require.NoError(t, err)
	require.NoError(t, os.RemoveAll(filepath.Join(ro, "gone")))
	_, ok := b.Reserve(1)
	require.False(t, ok)
	require.Zero(t, b.Spent())
}

// SB8: two image jobs that each need the store's whole free space: only one is admitted, and
// the second never reaches the upstream.
func TestMediaDiskHoldAdmitsOne(t *testing.T) {
	var calls atomic.Int32
	release := make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		calls.Add(1)
		<-release
		writeImages(w, 1, nil)
	}))
	defer up.Close()
	store, err := OpenMediaStore(filepath.Join(t.TempDir(), "media"), protocol.MaxImageFileBytes+1024)
	require.NoError(t, err)
	min := 0.03
	cfg := Config{Model: "m", Modality: protocol.ModalityImage, MediaSizes: []string{"1024x1024"},
		MinPerImage: &min, PriceOut: 7000, Upstream: up.URL, NodeID: "n", Media: store}
	_, priv, _ := ed25519.GenerateKey(nil)
	offer := offerOf(cfg)
	var wg sync.WaitGroup
	first := make(chan protocol.JobResult, 1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		first <- serveImage(context.Background(), cfg, offer, priv, imageJob(newJobID()))
	}()
	for calls.Load() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	second := serveImage(context.Background(), cfg, offer, priv, imageJob(newJobID()))
	require.Equal(t, http.StatusServiceUnavailable, second.Status, "the second job must not pass a check only one fits")
	require.Equal(t, int32(1), calls.Load())
	close(release)
	wg.Wait()
	require.Equal(t, http.StatusOK, (<-first).Status)
	// The hold went back: the next job is admitted (the first file is small).
	h, ok := store.Hold(newJobID(), protocol.MaxImageFileBytes)
	require.True(t, ok)
	h.Release()
}

// RR8 (re-review 2026-12-13): with --parallel 1 and one job running, the fetch poller may get the
// next job. It must not wait for the slot (no poller would be left for fetches): it answers that
// job station_unavailable without calling the upstream, and the fetch is served at once. Which
// poller gets the second job is a race, so the check runs several times.
func TestMediaFetchLaneNeverWaitsForASlot(t *testing.T) {
	for run := range 10 {
		r := newFetchRig(t, 1, false)
		r.jobs <- imageJob(newJobID())
		select {
		case <-r.upHit:
		case <-time.After(5 * time.Second):
			t.Fatalf("run %d: the first job never reached the upstream", run)
		}
		r.jobs <- imageJob(newJobID())
		time.Sleep(50 * time.Millisecond) // a poller takes the second job
		asked := time.Now()
		r.jobs <- fetchJobFor(r.file)
		select {
		case at := <-r.chunkAt:
			require.Less(t, at.Sub(asked), 3*time.Second, "run %d", run)
		case <-time.After(5 * time.Second):
			t.Fatalf("run %d: the fetch waited while the fetch poller held a job for the slot", run)
		}
		select {
		case <-r.upHit:
			t.Fatalf("run %d: the second job reached the upstream with the only slot busy", run)
		default:
		}
		r.sess.Stop()
		close(r.release)
		waitIdle(t, r.sess) // the running job is done with the media dir before it is removed
	}
}

// waitIdle waits until the session serves no job.
func waitIdle(t *testing.T, s *Session) {
	t.Helper()
	require.Eventually(t, func() bool {
		s.inflight.mu.Lock()
		defer s.inflight.mu.Unlock()
		return len(s.inflight.jobs) == 0
	}, 5*time.Second, 5*time.Millisecond)
}

// RR8: the run clocks count from when the job was received, not from when it got a slot.
func TestMediaRunClocksStartAtReceipt(t *testing.T) {
	// An image job received a minute ago has a minute less of its 4.
	var got time.Duration
	prev := imageRunContext
	imageRunContext = func(parent context.Context, d time.Duration) (context.Context, context.CancelFunc) {
		got = d
		return context.WithTimeout(parent, d)
	}
	t.Cleanup(func() { imageRunContext = prev })
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { writeImages(w, 1, nil) }))
	defer up.Close()
	cfg, priv := imageNode(t, up.URL)
	ctx := withReceived(context.Background(), time.Now().Add(-time.Minute))
	res := serveImage(ctx, cfg, offerOf(cfg), priv, protocol.Job{ID: newJobID(), Body: imageJobBody(t)})
	require.Equal(t, http.StatusOK, res.Status, string(res.Body))
	require.LessOrEqual(t, got, imageRunDeadline-time.Minute)
	require.Greater(t, got, imageRunDeadline-time.Minute-5*time.Second)

	// An image job whose 4 minutes are gone by the time it gets a slot never calls the upstream.
	calls := 0
	up2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; writeImages(w, 1, nil) }))
	defer up2.Close()
	cfg, priv = imageNode(t, up2.URL)
	ctx = withReceived(context.Background(), time.Now().Add(-imageRunDeadline))
	res = serveImage(ctx, cfg, offerOf(cfg), priv, protocol.Job{ID: newJobID(), Body: imageJobBody(t)})
	require.Equal(t, http.StatusServiceUnavailable, res.Status, string(res.Body))
	require.Contains(t, string(res.Body), protocol.MediaReasonUnavailable)
	require.Zero(t, calls)

	// A video job received past its 12 minute poll limit is never created upstream.
	vup := newFakeVideoUp(t)
	vup.pendingPolls = 1 << 30
	vcfg, vpriv := videoNode(t, vup.upstream())
	vctx, cancel := context.WithTimeout(withReceived(context.Background(), time.Now().Add(-videoGiveUp-time.Second)), 3*time.Second)
	defer cancel()
	start := time.Now()
	vres := serveMedia(vctx, vcfg, offerOf(vcfg), vpriv, videoJob(5, "16:9", "480p", true), protocol.PathVideos)
	require.Less(t, time.Since(start), time.Second)
	require.Equal(t, http.StatusServiceUnavailable, vres.Status, string(vres.Body))
	require.Zero(t, vup.creates, "no paid create for a clip the station would give up on")
}

// RR11 (re-review 2026-12-13): an unreadable budget.json is written again as today fully spent the
// first time it is used, so a restart the same day takes nothing and the next UTC day is fresh;
// every write syncs the directory after the rename.
func TestMediaBudgetRewritesAnUnreadableFile(t *testing.T) {
	var synced []string
	prev := syncDir
	syncDir = func(dir string) error { synced = append(synced, dir); return nil }
	t.Cleanup(func() { syncDir = prev })
	dir := t.TempDir()
	day := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	require.NoError(t, os.WriteFile(filepath.Join(dir, mediaBudgetFile), []byte("{"), 0o600))
	b, err := OpenMediaBudget(10, dir)
	require.NoError(t, err)
	b.now = func() time.Time { return day }
	_, ok := b.Reserve(0.01)
	require.False(t, ok, "an unreadable file counts today as spent")
	require.Contains(t, synced, dir, "the directory is synced after the rename")

	again, err := OpenMediaBudget(10, dir) // a restart the same day
	require.NoError(t, err)
	again.now = func() time.Time { return day.Add(time.Hour) }
	_, ok = again.Reserve(0.01)
	require.False(t, ok, "never open within the same day")

	next, err := OpenMediaBudget(10, dir) // a restart the next UTC day
	require.NoError(t, err)
	next.now = func() time.Time { return day.Add(24 * time.Hour) }
	_, ok = next.Reserve(0.01)
	require.True(t, ok, "the next UTC day is a fresh day")
}

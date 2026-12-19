package agent

// media_video_test.go: the station's openrouter-videos adapter (docs/media-api.md N2 to N11,
// features/media/node_share.feature) against a fake upstream that answers the way OpenRouter did
// in the live checks of 2026-12-12 (~/media-live-2026-12-12): POST /api/v1/videos answers 202
// {id, polling_url, status:"pending"}; GET /api/v1/videos/{id} answers the status, and once
// "completed" the unsigned_urls (on the same origin, /api/v1/videos/{id}/content?index=0, key
// needed), sometimes urls and expires_at, and usage.cost (per second, no floor: $0.02 at 480p,
// $0.03 at 720p); the content answers 200 video/mp4.

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"rogerai.fm/roger/v7/internal/protocol"
)

const videoTestKey = "sk-or-VIDEOKEY-0123456789"

// fakeMP4 is a small file that starts like an MP4 (ftyp first); the station checks no more.
func fakeMP4(n int) []byte {
	b := make([]byte, n)
	copy(b, []byte{0, 0, 0, 0x20, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'})
	return b
}

// fakeVideoUp is the fake OpenRouter video API.
type fakeVideoUp struct {
	t          *testing.T
	srv        *httptest.Server
	mu         sync.Mutex
	creates    int
	createBody map[string]any
	polls      int
	pollAuth   []string
	content    []byte
	cost       string // usage.cost JSON value; "" = absent
	// knobs
	createStatus  int
	createRedir   bool
	pollFails     int    // the first pollFails polls answer 500
	pendingPolls  int    // polls answering pending before the final status
	finalStatus   string // "completed" when empty
	contentURL    string // overrides the on-origin content URL
	pollingURL    string // what the create says to poll (never followed)
	contentAuth   []string
	contentStatus int
	evilHits      atomic.Int64
	id            string
}

func newFakeVideoUp(t *testing.T) *fakeVideoUp {
	f := &fakeVideoUp{t: t, content: fakeMP4(4096), cost: "0.1", id: "gen-vid-1797138845-DD06Fjd9VeQLgGLs0EZ2"}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	f.pollingURL = f.srv.URL + "/evil/poll"
	return f
}

func (f *fakeVideoUp) upstream() string { return f.srv.URL + "/api/v1/videos" }

func (f *fakeVideoUp) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case strings.HasPrefix(r.URL.Path, "/evil"):
		f.evilHits.Add(1)
		w.WriteHeader(http.StatusTeapot)
	case r.Method == http.MethodPost && r.URL.Path == "/api/v1/videos":
		f.creates++
		_ = json.NewDecoder(r.Body).Decode(&f.createBody)
		if f.createRedir {
			http.Redirect(w, r, f.srv.URL+"/evil/redirected", http.StatusTemporaryRedirect)
			return
		}
		if f.createStatus != 0 {
			w.WriteHeader(f.createStatus)
			_, _ = io.WriteString(w, `{"error":{"message":"bad key `+videoTestKey+`"}}`)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": f.id, "polling_url": f.pollingURL, "status": "pending"})
	case r.Method == http.MethodGet && r.URL.Path == "/api/v1/videos/"+f.id:
		f.polls++
		f.pollAuth = append(f.pollAuth, r.Header.Get("Authorization"))
		if f.polls <= f.pollFails {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if f.polls <= f.pollFails+f.pendingPolls {
			_ = json.NewEncoder(w).Encode(map[string]any{"id": f.id, "status": "in_progress"})
			return
		}
		st := f.finalStatus
		if st == "" {
			st = "completed"
		}
		cu := f.contentURL
		if cu == "" {
			cu = f.srv.URL + "/api/v1/videos/" + f.id + "/content?index=0"
		}
		body := `{"id":"` + f.id + `","generation_id":"` + f.id + `","polling_url":"` + f.pollingURL + `","status":"` + st + `"`
		if st == "completed" {
			body += `,"unsigned_urls":["` + cu + `"],"urls":["` + f.srv.URL + `/evil/media/x"],"expires_at":1797225310`
		}
		if f.cost != "" {
			body += `,"usage":{"cost":` + f.cost + `,"is_byok":false}`
		}
		_, _ = io.WriteString(w, body+"}")
	case r.Method == http.MethodGet && r.URL.Path == "/api/v1/videos/"+f.id+"/content":
		f.contentAuth = append(f.contentAuth, r.Header.Get("Authorization"))
		if f.contentStatus != 0 {
			w.WriteHeader(f.contentStatus)
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write(f.content)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func videoNode(t *testing.T, up string) (Config, ed25519.PrivateKey) {
	t.Helper()
	store, err := OpenMediaStore(filepath.Join(t.TempDir(), "media"), 1<<30)
	require.NoError(t, err)
	_, priv, _ := ed25519.GenerateKey(nil)
	min := 0.15
	return Config{Model: "x-ai/grok-imagine-video-1.5-lite", Modality: protocol.ModalityVideo, Resolution: "480p",
		Audio: true, MaxSeconds: 15, MinPerClip: &min, PriceOut: 50000, Aspects: []string{"16:9", "9:16", "1:1"},
		Upstream: up, UpstreamKey: videoTestKey, NodeID: "n-video", Media: store}, priv
}

func newVideoJobID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return "vid_" + hex.EncodeToString(b[:])
}

func videoJob(seconds int, aspect, res string, audio bool) protocol.Job {
	b, _ := json.Marshal(protocol.MediaVideoJob{Model: "x-ai/grok-imagine-video-1.5-lite", Prompt: "a red paper boat",
		Seconds: seconds, Aspect: aspect, Resolution: res, Audio: audio})
	return protocol.Job{ID: newVideoJobID(), Body: b, Path: protocol.PathVideos}
}

// fastVideoPolls shortens the poll step and the give-up for one test.
func fastVideoPolls(t *testing.T, giveUp time.Duration) {
	pe, gu := videoPollEvery, videoGiveUp
	videoPollEvery, videoGiveUp = 2*time.Millisecond, giveUp
	t.Cleanup(func() { videoPollEvery, videoGiveUp = pe, gu })
}

func runVideo(cfg Config, priv ed25519.PrivateKey, job protocol.Job) (protocol.JobResult, protocol.MediaJobResult) {
	res := serveMedia(context.Background(), cfg, offerOf(cfg), priv, job, protocol.PathVideos)
	var body protocol.MediaJobResult
	_ = json.Unmarshal(res.Body, &body)
	return res, body
}

func TestVideoAdapterHappyPath(t *testing.T) {
	fastVideoPolls(t, time.Minute)
	up := newFakeVideoUp(t)
	up.pendingPolls = 2
	cfg, priv := videoNode(t, up.upstream())
	job := videoJob(5, "9:16", "480p", true)
	res, body := runVideo(cfg, priv, job)
	require.Equal(t, http.StatusOK, res.Status, string(res.Body))
	// One create, the body built from the job only, with the live field names.
	require.Equal(t, 1, up.creates)
	require.Equal(t, map[string]any{"model": "x-ai/grok-imagine-video-1.5-lite", "prompt": "a red paper boat",
		"duration": float64(5), "resolution": "480p", "aspect_ratio": "9:16", "generate_audio": true}, up.createBody)
	require.Equal(t, 3, up.polls)
	for _, a := range up.pollAuth {
		require.Equal(t, "Bearer "+videoTestKey, a, "the key goes to the upstream origin")
	}
	require.Equal(t, []string{"Bearer " + videoTestKey}, up.contentAuth)
	require.Zero(t, up.evilHits.Load(), "polling_url and urls are never followed")
	sum := sha256.Sum256(up.content)
	require.Len(t, body.Files, 1)
	require.Equal(t, protocol.MediaFile{Index: 0, SHA256: hex.EncodeToString(sum[:]), Bytes: 4096, MediaType: "video/mp4"}, body.Files[0])
	require.Equal(t, body.Files, res.Receipt.MediaFiles)
	require.True(t, res.Receipt.VerifyNode(hex.EncodeToString(priv.Public().(ed25519.PublicKey))))
	require.NotNil(t, body.UpstreamCost)
	require.Equal(t, 0.1, *body.UpstreamCost)
	f, n, err := cfg.Media.Open(job.ID, 0)
	require.NoError(t, err)
	f.Close()
	require.Equal(t, int64(4096), n)
	require.NotContains(t, string(res.Body), videoTestKey)
}

func TestVideoAdapterRefusesWhatTheOfferDoesNotDeclare(t *testing.T) {
	fastVideoPolls(t, time.Minute)
	up := newFakeVideoUp(t)
	cfg, priv := videoNode(t, up.upstream())
	cfg.Aspects = []string{"16:9"}
	for name, job := range map[string]protocol.Job{
		"seconds 0":       videoJob(0, "16:9", "480p", true),
		"seconds 16":      videoJob(16, "16:9", "480p", true),
		"other tier":      videoJob(5, "16:9", "720p", true),
		"silent":          videoJob(5, "16:9", "480p", false),
		"undeclared 9:16": videoJob(5, "9:16", "480p", true),
		"unknown aspect":  videoJob(5, "4:3", "480p", true),
		"no prompt": func() protocol.Job {
			b, _ := json.Marshal(protocol.MediaVideoJob{Seconds: 5, Aspect: "16:9", Resolution: "480p", Audio: true})
			return protocol.Job{ID: newVideoJobID(), Body: b, Path: protocol.PathVideos}
		}(),
		"not json": {ID: newVideoJobID(), Body: []byte("nope"), Path: protocol.PathVideos},
		"image id": func() protocol.Job { j := videoJob(5, "16:9", "480p", true); j.ID = newJobID(); return j }(),
		"bad id":   func() protocol.Job { j := videoJob(5, "16:9", "480p", true); j.ID = "vid_XYZ"; return j }(),
	} {
		res, body := runVideo(cfg, priv, job)
		require.Equal(t, http.StatusBadRequest, res.Status, name)
		require.Equal(t, protocol.MediaReasonRefused, body.Reason, name)
	}
	require.Zero(t, up.creates, "nothing was called")
	// the longest declared length is taken
	res, _ := runVideo(cfg, priv, videoJob(15, "16:9", "480p", true))
	require.Equal(t, http.StatusOK, res.Status, string(res.Body))
}

func TestVideoAdapterBudgetAndRoom(t *testing.T) {
	fastVideoPolls(t, time.Minute)
	up := newFakeVideoUp(t)
	cfg, priv := videoNode(t, up.upstream())
	// worst case of a 10 s clip at 0.05 per second with a 0.15 minimum: 0.50
	require.InDelta(t, 0.5, videoWorstCost(cfg, offerOf(cfg), protocol.MediaVideoJob{Seconds: 10}), 1e-12)
	require.InDelta(t, 0.15, videoWorstCost(cfg, offerOf(cfg), protocol.MediaVideoJob{Seconds: 1}), 1e-12)
	cfg.MediaBudget = NewMediaBudget(0.49)
	res, body := runVideo(cfg, priv, videoJob(10, "16:9", "480p", true))
	require.Equal(t, http.StatusServiceUnavailable, res.Status)
	require.Equal(t, protocol.MediaReasonUnavailable, body.Reason)
	require.Zero(t, up.creates)
	// a fitting job settles the budget to the reported cost
	cfg.MediaBudget = NewMediaBudget(1)
	res, _ = runVideo(cfg, priv, videoJob(5, "16:9", "480p", true))
	require.Equal(t, http.StatusOK, res.Status)
	require.InDelta(t, 0.1, cfg.MediaBudget.Spent(), 1e-12)
	// no reported cost on success: the worst case counts
	up.cost = "null"
	res, body = runVideo(cfg, priv, videoJob(5, "16:9", "480p", true))
	require.Equal(t, http.StatusOK, res.Status)
	require.Nil(t, body.UpstreamCost)
	require.InDelta(t, 0.35, cfg.MediaBudget.Spent(), 1e-12)
	// the disk: 256 MiB of room or nothing is called
	small, err := OpenMediaStore(filepath.Join(t.TempDir(), "small"), 255<<20)
	require.NoError(t, err)
	cfg.Media = small
	before := up.creates
	res, body = runVideo(cfg, priv, videoJob(5, "16:9", "480p", true))
	require.Equal(t, http.StatusServiceUnavailable, res.Status)
	require.Equal(t, protocol.MediaReasonUnavailable, body.Reason)
	require.Equal(t, before, up.creates)
}

func TestVideoWorstCostCurated(t *testing.T) {
	cfg, _ := videoNode(t, "https://openrouter.ai/api/v1/videos")
	cfg.Curated, cfg.UpstreamPriceOut, cfg.UpstreamMinPerClip = true, 20000, 0.04
	require.InDelta(t, 0.1, videoWorstCost(cfg, offerOf(cfg), protocol.MediaVideoJob{Seconds: 5}), 1e-12)
	require.InDelta(t, 0.04, videoWorstCost(cfg, offerOf(cfg), protocol.MediaVideoJob{Seconds: 1}), 1e-12)
}

func TestVideoAdapterUpstreamFailures(t *testing.T) {
	fastVideoPolls(t, time.Minute)
	t.Run("create refused, error redacted", func(t *testing.T) {
		up := newFakeVideoUp(t)
		up.createStatus = http.StatusBadRequest
		cfg, priv := videoNode(t, up.upstream())
		res, body := runVideo(cfg, priv, videoJob(5, "16:9", "480p", true))
		require.Equal(t, http.StatusBadGateway, res.Status)
		require.Equal(t, protocol.MediaReasonStationError, body.Reason)
		require.Contains(t, body.Error, "400")
		require.NotContains(t, string(res.Body), videoTestKey)
		require.NotContains(t, string(res.Body), videoTestKey[:10])
		require.Zero(t, up.polls)
	})
	t.Run("create redirect is not followed", func(t *testing.T) {
		up := newFakeVideoUp(t)
		up.createRedir = true
		cfg, priv := videoNode(t, up.upstream())
		res, _ := runVideo(cfg, priv, videoJob(5, "16:9", "480p", true))
		require.Equal(t, http.StatusBadGateway, res.Status)
		require.Equal(t, 1, up.creates)
		require.Zero(t, up.evilHits.Load())
	})
	t.Run("a failed poll is retried, never a second create", func(t *testing.T) {
		up := newFakeVideoUp(t)
		up.pollFails = 3
		cfg, priv := videoNode(t, up.upstream())
		res, _ := runVideo(cfg, priv, videoJob(5, "16:9", "480p", true))
		require.Equal(t, http.StatusOK, res.Status, string(res.Body))
		require.Equal(t, 1, up.creates)
		require.Equal(t, 4, up.polls)
	})
	t.Run("failed status keeps no file and reports the cost", func(t *testing.T) {
		up := newFakeVideoUp(t)
		up.finalStatus = "failed"
		cfg, priv := videoNode(t, up.upstream())
		job := videoJob(5, "16:9", "480p", true)
		res, body := runVideo(cfg, priv, job)
		require.Equal(t, http.StatusBadGateway, res.Status)
		require.Contains(t, body.Error, "failed")
		require.NotNil(t, body.UpstreamCost)
		_, _, err := cfg.Media.Open(job.ID, 0)
		require.ErrorIs(t, err, ErrMediaGone)
	})
	t.Run("a bad upstream id is never polled", func(t *testing.T) {
		up := newFakeVideoUp(t)
		up.id = "../../evil"
		cfg, priv := videoNode(t, up.upstream())
		res, _ := runVideo(cfg, priv, videoJob(5, "16:9", "480p", true))
		require.Equal(t, http.StatusBadGateway, res.Status)
		require.Zero(t, up.polls)
	})
	t.Run("content refused or not an MP4", func(t *testing.T) {
		up := newFakeVideoUp(t)
		up.contentStatus = http.StatusForbidden
		cfg, priv := videoNode(t, up.upstream())
		res, _ := runVideo(cfg, priv, videoJob(5, "16:9", "480p", true))
		require.Equal(t, http.StatusBadGateway, res.Status)
		up2 := newFakeVideoUp(t)
		up2.content = []byte("<html>not a video</html>")
		cfg2, priv2 := videoNode(t, up2.upstream())
		job := videoJob(5, "16:9", "480p", true)
		res, body := runVideo(cfg2, priv2, job)
		require.Equal(t, http.StatusBadGateway, res.Status)
		require.Contains(t, body.Error, "MP4")
		_, _, err := cfg2.Media.Open(job.ID, 0)
		require.ErrorIs(t, err, ErrMediaGone)
	})
	t.Run("oversize", func(t *testing.T) {
		old := maxVideoFile
		maxVideoFile = 1000
		t.Cleanup(func() { maxVideoFile = old })
		up := newFakeVideoUp(t)
		cfg, priv := videoNode(t, up.upstream())
		res, body := runVideo(cfg, priv, videoJob(5, "16:9", "480p", true))
		require.Equal(t, http.StatusBadGateway, res.Status)
		require.Contains(t, body.Error, "larger")
	})
}

func TestVideoAdapterGivesUpAt12Minutes(t *testing.T) {
	require.Equal(t, 12*time.Minute, videoGiveUp, "SB6: 2 minutes before the station's own 14 minute run")
	require.Equal(t, 5*time.Second, videoPollEvery)
	fastVideoPolls(t, 40*time.Millisecond)
	up := newFakeVideoUp(t)
	up.pendingPolls = 1 << 30
	cfg, priv := videoNode(t, up.upstream())
	job := videoJob(5, "16:9", "480p", true)
	res, body := runVideo(cfg, priv, job)
	require.Equal(t, http.StatusBadGateway, res.Status)
	require.Equal(t, protocol.MediaReasonStationError, body.Reason)
	require.Contains(t, body.Error, "did not finish in time")
	require.Equal(t, 1, up.creates)
	_, _, err := cfg.Media.Open(job.ID, 0)
	require.ErrorIs(t, err, ErrMediaGone)
}

func TestVideoAdapterCancelled(t *testing.T) {
	fastVideoPolls(t, time.Minute)
	up := newFakeVideoUp(t)
	up.pendingPolls = 1 << 30
	cfg, priv := videoNode(t, up.upstream())
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	res := serveMedia(ctx, cfg, offerOf(cfg), priv, videoJob(5, "16:9", "480p", true), protocol.PathVideos)
	require.Equal(t, cancelledResult("x").Status, res.Status)
}

// cdnFetcher is the vetted fetcher pointed at a TLS test server that plays any public host.
func cdnFetcher(t *testing.T, h http.HandlerFunc) {
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	tl := srv.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	tl.ServerName = "example.com"
	old := defaultUpstreamFetcher
	defaultUpstreamFetcher = upstreamFetcher{
		resolve: func(context.Context, string) ([]net.IP, error) { return []net.IP{publicIP}, nil },
		dial: func(ctx context.Context, n, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, n, srv.Listener.Addr().String())
		},
		tls: tl,
	}
	t.Cleanup(func() { defaultUpstreamFetcher = old })
}

func TestVideoContentOffOriginGetsNoKey(t *testing.T) {
	fastVideoPolls(t, time.Minute)
	var auth []string
	var hops atomic.Int64
	cdnFetcher(t, func(w http.ResponseWriter, r *http.Request) {
		auth = append(auth, r.Header.Get("Authorization"))
		switch r.URL.Path {
		case "/r3":
			hops.Add(1)
			http.Redirect(w, r, "https://cdn.example/r2", http.StatusFound)
		case "/r2":
			http.Redirect(w, r, "https://cdn.example/r1", http.StatusFound)
		case "/r1":
			http.Redirect(w, r, "https://cdn.example/clip.mp4", http.StatusFound)
		case "/r4":
			http.Redirect(w, r, "https://cdn.example/r3", http.StatusFound)
		case "/private":
			http.Redirect(w, r, "https://127.0.0.1/clip.mp4", http.StatusFound)
		default:
			_, _ = w.Write(fakeMP4(2048))
		}
	})
	up := newFakeVideoUp(t)
	cfg, priv := videoNode(t, up.upstream())

	up.contentURL = "https://cdn.example/clip.mp4"
	res, body := runVideo(cfg, priv, videoJob(5, "16:9", "480p", true))
	require.Equal(t, http.StatusOK, res.Status, string(res.Body))
	require.Equal(t, int64(2048), body.Files[0].Bytes)
	require.Equal(t, []string{""}, auth, "a CDN never sees the key")

	auth = nil
	up.contentURL = "https://cdn.example/r3" // three redirects: allowed
	res, _ = runVideo(cfg, priv, videoJob(5, "16:9", "480p", true))
	require.Equal(t, http.StatusOK, res.Status, string(res.Body))
	for _, a := range auth {
		require.Empty(t, a)
	}

	up.contentURL = "https://cdn.example/r4" // four: refused
	res, body = runVideo(cfg, priv, videoJob(5, "16:9", "480p", true))
	require.Equal(t, http.StatusBadGateway, res.Status)
	require.Contains(t, body.Error, "redirected more than 3")

	up.contentURL = "https://cdn.example/private" // a private hop: refused
	res, _ = runVideo(cfg, priv, videoJob(5, "16:9", "480p", true))
	require.Equal(t, http.StatusBadGateway, res.Status)

	up.contentURL = "http://cdn.example/clip.mp4" // not https: refused
	res, _ = runVideo(cfg, priv, videoJob(5, "16:9", "480p", true))
	require.Equal(t, http.StatusBadGateway, res.Status)
	require.Zero(t, up.evilHits.Load())
}

func TestFetchToStreamsWithTheSameVetting(t *testing.T) {
	cdnFetcher(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/big" {
			_, _ = w.Write(make([]byte, 101))
			return
		}
		_, _ = w.Write(bytes.Repeat([]byte("v"), 100))
	})
	var buf bytes.Buffer
	n, err := defaultUpstreamFetcher.fetchTo(context.Background(), "https://cdn.example/ok", "", "", 100, &buf)
	require.NoError(t, err)
	require.Equal(t, int64(100), n)
	require.Equal(t, 100, buf.Len())
	buf.Reset()
	_, err = defaultUpstreamFetcher.fetchTo(context.Background(), "https://cdn.example/big", "", "", 100, &buf)
	require.ErrorContains(t, err, "larger")
	_, err = defaultUpstreamFetcher.fetchTo(context.Background(), "https://10.0.0.1/x", "", "", 100, &buf)
	require.ErrorIs(t, err, errBadFileURL)
}

func TestVideoUpstreamIDPattern(t *testing.T) {
	for id, ok := range map[string]bool{"gen-vid-1797138845-DD06Fjd9VeQLgGLs0EZ2": true, "abc_123": true,
		"": false, "../x": false, "a/b": false, "a?b": false, strings.Repeat("a", 129): false, strings.Repeat("a", 128): true} {
		require.Equal(t, ok, videoUpstreamIDRe.MatchString(id), id)
	}
}

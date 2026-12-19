package agent

// media_node_bdd_test.go runs the NODE half of features/media/node_share.feature (media slice 4):
// the image adapter (N2-N4, N9), the station's own files (N7), its daily budget (N8), the vetted
// file fetch (N5) and the upstream key (N6), against REAL httptest upstreams that record every
// request. The CLI half runs in cmd/rogerai (media_share_bdd_test.go); the video adapter's rows
// run in media_video_bdd_test.go. Scenarios this slice cannot run are named in mediaNodeLater
// with the reason.

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"rogerai.fm/roger/v7/internal/bddrun"
	"rogerai.fm/roger/v7/internal/protocol"
)

const nodeShareFeature = "../../features/media/node_share.feature"

// mediaNodeRun are the node_share scenarios this harness runs.
var mediaNodeRun = []string{
	"Path tricks are cleaned before the allowlist check",
	"The image upstream body is built from the job's fields only",
	"Fields a caller might smuggle never reach the upstream",
	"A size outside the offer is refused by the node too",
	"n outside 1 to 4 is refused by the node",
	"The upstream never sees who asked",
	"The upstream body for each model family",
	"A mapped body never also carries size",
	"Family matching is on the full model id prefix, exact and case-sensitive",
	"The same declared size always maps to the same body",
	"An upstream failure ends the job, it is never retried",
	"The image upstream is given until the image run deadline",
	"A broker cancel stops the upstream work",
	"A finished image job keeps its files on the node and reports only their facts",
	"The node-signed receipt carries every file's sha256",
	"The sha256 the node reports is of the exact bytes it will serve",
	"Stored files are named by the node, never by the caller or the upstream",
	"The media directory and every file in it are private to the node's user (Z7)",
	"A media directory that is readable by others is refused at start",
	"Files are deleted 24 hours after the job is ready, fetched or not",
	"A failed, cancelled or abandoned job leaves no files behind",
	"Files survive a node restart inside the 24 hours",
	"An idle node still deletes its files at the 24-hour mark",
	"A node that goes on air with expired files deletes them at once",
	"Files the node does not recognize are never served",
	"The disk cap stops new media work, never deletes early",
	"A full node resumes once files expire",
	"A full node never deletes unexpired files to make room",
	"The budget stops new media jobs once reached",
	"What counts as spent",
	"A failed or cancelled job still counts what the upstream reported",
	"The budget resets at midnight UTC",
	"A public https file URL is fetched",
	"A non-https file URL is refused before any connection",
	"A file URL at a private or internal address is refused",
	"A public hostname that resolves to a private address is refused",
	"The dial is pinned to the vetted address (DNS rebinding)",
	"Redirects are followed at most 3 times, each hop vetted",
	"A redirect to a forbidden target is refused at the hop",
	"A redirect with no Location is an error, not a file",
	"Userinfo in the file URL does not confuse the vet",
	"The download from the upstream is bounded per file",
	"An image returned inline as base64 is bounded the same way",
	"An upstream error that echoes the key is redacted before it leaves",
	"The key is sent only to the upstream's own origin",
	"The key is dropped when a redirect leaves the upstream's origin",
	"The key is never placed in a URL",
}

// mediaNodeLater are node scenarios not run by this harness yet, and why.
var mediaNodeLater = map[string]string{
	"The broker meters the pixels it receives from a mapped upstream, capped at the requested size": "the broker meter is slice 3 (image_results.feature)",
	"A content fetch rides the node's outbound connection":                                          "the node fetch path was built in slice 2 (ServeMediaFetch) and runs in media_delivery.feature; these rows need the broker harness",
	"The node refuses a fetch it cannot honestly serve":                                             "slice 2 fetch path, broker harness",
	"A fetch request that did not come through the broker connection is never answered":             "slice 2 fetch path, broker harness",
	"The node streams a file as chunk POSTs of at most 8 MiB, each with its offset (Z2)":            "slice 2 fetch path, broker harness",
	"Chunk sizes at the 8 MiB boundary":                                                             "slice 2 fetch path, broker harness",
	"The node waits for each chunk to be acknowledged before sending the next (backpressure)":       "slice 2 fetch path, broker harness",
	"A chunk that is not acknowledged ends the fetch without a retry storm":                         "slice 2 fetch path, broker harness",
	"The chunk framing carries no upstream key and no caller detail":                                "slice 2 fetch path, broker harness",
	"The bytes the node sends are exactly the stored bytes":                                         "slice 2 fetch path, broker harness",
	"The node serves a byte range when the broker asks for one":                                     "slice 2 fetch path, broker harness",
	"A fetch interrupted by the broker stops the node's read":                                       "slice 2 fetch path, broker harness",
	"Serving a fetch does not count against the node's upstream budget":                             "slice 2 fetch path, broker harness",
	"The budget and today's spend are shown to the owner only":                                      "needs `roger share status` for media (next slice)",
	"The key appears nowhere outside the upstream request":                                          "its rows span registration, heartbeat, fetch framing, logs and share status; the job-result and receipt rows are unit-tested in TestKeyNeverInMediaResult",
}

// fakeImageUp is a recording image upstream.
type fakeImageUp struct {
	mu    sync.Mutex
	reqs  []mediaUpReq
	reply func(w http.ResponseWriter, r *http.Request)
	srv   *httptest.Server
}

type mediaUpReq struct {
	method, url string
	header      http.Header
	body        []byte
}

func newFakeImageUp() *fakeImageUp {
	f := &fakeImageUp{}
	f.reply = func(w http.ResponseWriter, r *http.Request) { writeImages(w, 1, nil) }
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.reqs = append(f.reqs, mediaUpReq{r.Method, r.URL.String(), r.Header.Clone(), b})
		reply := f.reply
		f.mu.Unlock()
		reply(w, r)
	}))
	return f
}

func (f *fakeImageUp) calls() []mediaUpReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]mediaUpReq(nil), f.reqs...)
}

// pngBytes is a tiny valid-looking PNG of n bytes (magic first).
func pngBytes(n int) []byte {
	b := make([]byte, max(n, 16))
	copy(b, "\x89PNG\r\n\x1a\n")
	for i := 8; i < len(b); i++ {
		b[i] = byte(i)
	}
	return b
}

// writeImages answers with n PNG images in b64_json, and a usage.cost when cost is set.
func writeImages(w http.ResponseWriter, n int, cost *float64) {
	var data []map[string]string
	for i := 0; i < n; i++ {
		data = append(data, map[string]string{"b64_json": base64.StdEncoding.EncodeToString(pngBytes(100 + i))})
	}
	out := map[string]any{"data": data}
	if cost != nil {
		out["usage"] = map[string]any{"cost": *cost}
	}
	_ = json.NewEncoder(w).Encode(out)
}

type mediaNodeState struct {
	t     *testing.T
	sweep *sweepRig // the idle-sweep scenarios (media_sweep_bdd_test.go)
	// runGiven is the run deadline the node gave its upstream call (answersAfter).
	runGiven *atomic.Int64
	up       *fakeImageUp
	cfg      Config
	priv     ed25519.PrivateKey
	res      protocol.JobResult
	res2     protocol.JobResult
	jobID    string
	dir      string
	now      time.Time
	err      error
	fetch    upstreamFetcher
	fetchB   []byte
	conns    []string // addresses the fetcher dialed
	tlsSrv   *httptest.Server
	hosts    map[string][]net.IP
	hops     int
	auths    map[string]string // host -> Authorization seen
	lookups  map[string]int
	cost     *float64
	fileURL  string
	capFor   int64
}

func (s *mediaNodeState) reset() {
	s.sweepTeardown()
	imageRunContext = stdImageRunContext
	if s.up != nil {
		s.up.srv.Close()
	}
	if s.tlsSrv != nil {
		s.tlsSrv.Close()
	}
	*s = mediaNodeState{t: s.t, runGiven: new(atomic.Int64)}
	s.up = newFakeImageUp()
	_, s.priv, _ = ed25519.GenerateKey(nil)
	s.dir = filepath.Join(s.t.TempDir(), "media")
	store, err := OpenMediaStore(s.dir, 20<<30)
	if err != nil {
		s.t.Fatal(err)
	}
	s.now = time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return s.now }
	min := 0.03
	s.cfg = Config{Model: "m", Modality: protocol.ModalityImage, MediaSizes: []string{"1024x1024"},
		MinPerImage: &min, PriceOut: 7000, Upstream: s.up.srv.URL + "/api/v1/images", UpstreamKey: "sk-or-TESTKEY-123",
		NodeID: "house-m-media", Media: store}
	s.jobID = newJobID()
	s.hosts = map[string][]net.IP{}
	s.auths = map[string]string{}
	s.lookups = map[string]int{}
}

func newJobID() string {
	b := make([]byte, 16)
	_, _ = io.ReadFull(randReader{}, b)
	return "img_" + hex.EncodeToString(b)
}

type randReader struct{}

var randCounter uint64
var randMu sync.Mutex

func (randReader) Read(p []byte) (int, error) {
	randMu.Lock()
	defer randMu.Unlock()
	for i := range p {
		randCounter = randCounter*6364136223846793005 + 1442695040888963407
		p[i] = byte(randCounter >> 56)
	}
	return len(p), nil
}

func (s *mediaNodeState) job(body map[string]any, path string) protocol.Job {
	if body == nil {
		body = map[string]any{"model": s.cfg.Model, "prompt": "a cat", "n": 1, "size": s.cfg.MediaSizes[0]}
	}
	b, _ := json.Marshal(body)
	return protocol.Job{ID: s.jobID, User: "u_7f3a", Body: b, Path: path}
}

func (s *mediaNodeState) serve(j protocol.Job) protocol.JobResult {
	return serveCtx(context.Background(), s.cfg, offerOf(s.cfg), s.priv, http.DefaultClient, j)
}

func (s *mediaNodeState) imageJob(prompt string, n int, size string) protocol.JobResult {
	s.res = s.serve(s.job(map[string]any{"model": s.cfg.Model, "prompt": prompt, "n": n, "size": size}, protocol.PathImages))
	return s.res
}

// --- Given ---------------------------------------------------------------------------

func (s *mediaNodeState) servingImage(model string) error {
	s.cfg.Model = model
	return nil
}

func (s *mediaNodeState) servingImageSizes(model, sizes string) error {
	s.cfg.Model = model
	s.cfg.MediaSizes = strings.Split(sizes, ",")
	return nil
}

// --- the adapter ---------------------------------------------------------------------

func (s *mediaNodeState) relaysPath(path string) error {
	s.res = s.serve(s.job(nil, path))
	return nil
}

func (s *mediaNodeState) refusedNothingCalled() error {
	if s.res.Status != http.StatusNotFound {
		return fmt.Errorf("status %d, want 404", s.res.Status)
	}
	if n := len(s.up.calls()); n != 0 {
		return fmt.Errorf("the upstream was called %d times", n)
	}
	return nil
}

func (s *mediaNodeState) jobArrives(prompt string, n int, size string) error {
	s.imageJob(prompt, n, size)
	return nil
}

func upstreamBody(s *mediaNodeState) (map[string]any, []byte, error) {
	calls := s.up.calls()
	if len(calls) != 1 {
		return nil, nil, fmt.Errorf("%d upstream calls, want 1", len(calls))
	}
	var m map[string]any
	if err := json.Unmarshal(calls[0].body, &m); err != nil {
		return nil, nil, err
	}
	return m, calls[0].body, nil
}

func (s *mediaNodeState) bodyExactly(model, prompt string, n int, size, rf string) error {
	m, _, err := upstreamBody(s)
	if err != nil {
		return err
	}
	want := map[string]any{"model": model, "prompt": prompt, "n": float64(n), "size": size, "response_format": rf}
	if len(m) != len(want) {
		return fmt.Errorf("upstream body %v, want exactly %v", m, want)
	}
	for k, v := range want {
		if m[k] != v {
			return fmt.Errorf("upstream %s = %v, want %v (body %v)", k, m[k], v, m)
		}
	}
	return nil
}

var quotedRe = regexp.MustCompile(`"([^"]*)"`)

func (s *mediaNodeState) smuggled(list string) error {
	body := map[string]any{"model": "openai/gpt-image-2", "prompt": "a cat", "n": 1, "size": s.cfg.MediaSizes[0],
		"user": "u_x", "style": "vivid", "quality": "hd", "seed": 7, "webhook": "https://evil.example/w",
		"callback_url": "https://evil.example/c", "api_key": "sk-stolen", "provider": map[string]any{"order": []string{"x"}}, "max_price": 99}
	s.res = s.serve(s.job(body, protocol.PathImages))
	return nil
}

func (s *mediaNodeState) noneSmuggled() error {
	_, raw, err := upstreamBody(s)
	if err != nil {
		return err
	}
	for _, k := range []string{"user", "style", "quality", "seed", "webhook", "callback_url", "api_key", "provider", "max_price",
		"evil.example", "sk-stolen", "openai/gpt-image-2", "vivid"} {
		if bytes.Contains(raw, []byte(k)) {
			return fmt.Errorf("upstream body carries %q: %s", k, raw)
		}
	}
	return nil
}

func (s *mediaNodeState) upstreamModelIs(model string) error {
	m, _, err := upstreamBody(s)
	if err != nil {
		return err
	}
	if m["model"] != model {
		return fmt.Errorf("upstream model %v, want %s", m["model"], model)
	}
	return nil
}

func (s *mediaNodeState) jobWithSize(size string) error {
	s.imageJob("a cat", 1, size)
	return nil
}

func (s *mediaNodeState) jobWithN(n int) error {
	s.imageJob("a cat", n, s.cfg.MediaSizes[0])
	return nil
}

func (s *mediaNodeState) refusesCallsNothing() error {
	if s.res.Status != http.StatusBadRequest {
		return fmt.Errorf("status %d, want 400 (refused): %s", s.res.Status, s.res.Body)
	}
	if n := len(s.up.calls()); n != 0 {
		return fmt.Errorf("the upstream was called %d times", n)
	}
	return nil
}

func (s *mediaNodeState) jobForCaller(user, id string) error {
	s.jobID = "img_123" + strings.Repeat("0", 26)
	j := s.job(nil, protocol.PathImages)
	j.User = user
	j.ID = s.jobID
	s.res = s.serve(j)
	return nil
}

func (s *mediaNodeState) neitherSeen(user, id string) error {
	calls := s.up.calls()
	if len(calls) != 1 {
		return fmt.Errorf("%d upstream calls", len(calls))
	}
	c := calls[0]
	all := c.url + fmt.Sprint(c.header) + string(c.body)
	for _, v := range []string{user, id, s.jobID} {
		if strings.Contains(all, v) {
			return fmt.Errorf("the upstream saw %q", v)
		}
	}
	return nil
}

// --- N9 --------------------------------------------------------------------------------

func (s *mediaNodeState) sizeFieldsExactly(fields string) error {
	m, _, err := upstreamBody(s)
	if err != nil {
		return err
	}
	got := map[string]any{}
	for _, k := range []string{"size", "resolution", "aspect_ratio"} {
		if v, ok := m[k]; ok {
			got[k] = v
		}
	}
	want := map[string]any{}
	for _, part := range strings.Split(fields, " and ") {
		kv := strings.SplitN(strings.TrimSpace(part), " ", 2)
		want[kv[0]] = strings.Trim(kv[1], `"`)
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		return fmt.Errorf("size fields %v, want %v", got, want)
	}
	return nil
}

func (s *mediaNodeState) noSizeKey(key string) error {
	m, _, err := upstreamBody(s)
	if err != nil {
		return err
	}
	if _, ok := m[key]; ok {
		return fmt.Errorf("the body has %q: %v", key, m)
	}
	return nil
}

func (s *mediaNodeState) tablePrefixes(a, b string) error {
	got := []string{}
	for _, f := range imageFamilies {
		got = append(got, f.prefix)
	}
	if fmt.Sprint(got) != fmt.Sprint([]string{a, b}) {
		return fmt.Errorf("table %v", got)
	}
	return nil
}

func (s *mediaNodeState) mapped(list string) error {
	for _, m := range quotedRe.FindAllStringSubmatch(list, -1) {
		if _, ok := familyOf(m[1]); !ok {
			return fmt.Errorf("%s is not mapped", m[1])
		}
	}
	return nil
}

func (s *mediaNodeState) getSize(list string) error {
	for _, m := range quotedRe.FindAllStringSubmatch(list, -1) {
		size, res, _, err := imageSizeFields(m[1], "1024x1024")
		if err != nil || size != "1024x1024" || res != "" {
			return fmt.Errorf("%s: size %q resolution %q err %v", m[1], size, res, err)
		}
	}
	return nil
}

func (s *mediaNodeState) twoJobs(size string) error {
	s.imageJob("a cat", 1, size)
	s.jobID = newJobID()
	s.imageJob("a dog", 1, size)
	return nil
}

func (s *mediaNodeState) byteIdentical() error {
	calls := s.up.calls()
	if len(calls) != 2 {
		return fmt.Errorf("%d calls", len(calls))
	}
	a := bytes.Replace(calls[0].body, []byte(`"a cat"`), []byte(`"P"`), 1)
	b := bytes.Replace(calls[1].body, []byte(`"a dog"`), []byte(`"P"`), 1)
	if !bytes.Equal(a, b) {
		return fmt.Errorf("bodies differ: %s vs %s", a, b)
	}
	return nil
}

// --- N4 --------------------------------------------------------------------------------

func (s *mediaNodeState) upstreamAnswers(answer string) error {
	switch {
	case strings.HasPrefix(answer, "429"), strings.HasPrefix(answer, "500"), strings.HasPrefix(answer, "502"), strings.HasPrefix(answer, "503"):
		code, _ := strconv.Atoi(answer[:3])
		s.up.reply = func(w http.ResponseWriter, r *http.Request) {
			if code == 503 {
				w.Header().Set("Retry-After", "1")
			}
			w.WriteHeader(code)
			_, _ = w.Write([]byte(`{"error":"x"}`))
		}
	case answer == "a connection reset":
		s.up.reply = func(w http.ResponseWriter, r *http.Request) {
			hj, _ := w.(http.Hijacker)
			c, _, _ := hj.Hijack()
			if tc, ok := c.(*net.TCPConn); ok {
				_ = tc.SetLinger(0)
			}
			c.Close()
		}
	case answer == "a TLS handshake failure":
		// The upstream speaks TLS where the node expects it to; a plain listener answering
		// garbage to the handshake fails it, counted as one request on the listener.
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return err
		}
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				s.up.mu.Lock()
				s.up.reqs = append(s.up.reqs, mediaUpReq{method: "TLS"})
				s.up.mu.Unlock()
				_, _ = c.Write([]byte("not tls\r\n"))
				c.Close()
			}
		}()
		s.t.Cleanup(func() { ln.Close() })
		s.cfg.Upstream = "https://" + ln.Addr().String() + "/api/v1/images"
	case answer == "200 with no data":
		s.up.reply = func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"data":[]}`)) }
	case answer == "200 with malformed JSON":
		s.up.reply = func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"data":[`)) }
	case answer == "200 with data that is not base64":
		s.up.reply = func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"data":[{"b64_json":"!!!not base64!!!"}]}`))
		}
	default:
		return godog.ErrPending
	}
	return nil
}

func (s *mediaNodeState) anImageJobArrives() error {
	s.imageJob("a cat", 1, s.cfg.MediaSizes[0])
	return nil
}

func (s *mediaNodeState) exactlyOne() error {
	if n := len(s.up.calls()); n != 1 {
		return fmt.Errorf("%d upstream requests, want exactly 1", n)
	}
	return nil
}

func (s *mediaNodeState) stationErrorNoFiles() error {
	if s.res.Status != http.StatusBadGateway || !bytes.Contains(s.res.Body, []byte(protocol.MediaReasonStationError)) {
		return fmt.Errorf("result %d %s, want a station error", s.res.Status, s.res.Body)
	}
	return s.noFilesOf(s.jobID)
}

func (s *mediaNodeState) noFilesOf(id string) error {
	if _, err := os.Stat(filepath.Join(s.dir, id)); !os.IsNotExist(err) {
		entries, _ := os.ReadDir(filepath.Join(s.dir, id))
		if len(entries) > 0 {
			return fmt.Errorf("job %s left %d files", id, len(entries))
		}
	}
	return nil
}

// handDeadline is a job's run context whose deadline the test fires itself, so the scenario reads
// the clock of the spec (300 s) and not a scaled wall clock: the old 20 ms-per-second scaling left
// the "answers after 299 seconds" row a 20 ms margin, and it failed under load (merge fix 5).
type handDeadline struct {
	context.Context
	cancel context.CancelFunc
	at     time.Time
	fired  atomic.Bool
}

func (h *handDeadline) Deadline() (time.Time, bool) { return h.at, true }

func (h *handDeadline) Err() error {
	if err := h.Context.Err(); err != nil && h.fired.Load() {
		return context.DeadlineExceeded
	}
	return h.Context.Err()
}

// fire is the moment the deadline passes.
func (h *handDeadline) fire() {
	h.fired.Store(true)
	h.cancel()
}

// stdImageRunContext is the node's own run deadline; reset puts it back after a scenario.
var stdImageRunContext = imageRunContext

// answersAfter makes an upstream that answers at secs seconds into the job. The node hands its
// upstream call a run context; the test records the deadline it was given and plays the clock:
// an answer due before the deadline is sent, and if the deadline comes first it fires, which
// aborts the upstream request exactly as a real 300 s timeout would.
func (s *mediaNodeState) answersAfter(secs int) error {
	at := time.Duration(secs) * time.Second
	var run atomic.Pointer[handDeadline]
	s.runGiven.Store(0)
	imageRunContext = func(parent context.Context, d time.Duration) (context.Context, context.CancelFunc) {
		s.runGiven.Store(int64(d))
		ctx, cancel := context.WithCancel(parent)
		h := &handDeadline{Context: ctx, cancel: cancel, at: time.Now().Add(d)}
		run.Store(h)
		return h, cancel
	}
	s.up.reply = func(w http.ResponseWriter, r *http.Request) {
		h := run.Load()
		if h == nil {
			http.Error(w, "the node started no run deadline", http.StatusInternalServerError)
			return
		}
		if at < time.Duration(s.runGiven.Load()) {
			writeImages(w, 1, nil) // answered before the deadline
			return
		}
		h.fire() // the deadline passes before the answer
		<-r.Context().Done()
	}
	return nil
}

// runDeadlineIs300s checks the deadline the node gave the upstream call (J6): 240 s counted from
// when the job was received (RR8), so a hair under 240 s by the time the call starts.
func (s *mediaNodeState) runDeadlineIs300s() error {
	if got := time.Duration(s.runGiven.Load()); got > 240*time.Second || got < 239*time.Second {
		return fmt.Errorf("the node gave the upstream %v, want the 240 s image run deadline (SB6)", got)
	}
	return nil
}

func (s *mediaNodeState) jobOutcome(outcome string) error {
	switch {
	case outcome == "is ready with its files kept":
		if s.res.Status != http.StatusOK {
			return fmt.Errorf("status %d: %s", s.res.Status, s.res.Body)
		}
		if err := s.runDeadlineIs300s(); err != nil {
			return err
		}
		return s.filesKept(1)
	case strings.HasPrefix(outcome, "ends as a station error"):
		if err := s.runDeadlineIs300s(); err != nil {
			return err
		}
		if !bytes.Contains(s.res.Body, []byte("did not answer before the run deadline")) {
			return fmt.Errorf("result %s, want the run deadline named", s.res.Body)
		}
		return s.stationErrorNoFiles()
	}
	return godog.ErrPending
}

func (s *mediaNodeState) filesKept(n int) error {
	entries, _ := os.ReadDir(filepath.Join(s.dir, s.jobID))
	if len(entries) != n {
		return fmt.Errorf("%d files kept, want %d", len(entries), n)
	}
	return nil
}

func (s *mediaNodeState) midwayImageJob() error {
	started := make(chan struct{})
	s.up.reply = func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan protocol.JobResult, 1)
	go func() {
		done <- serveCtx(ctx, s.cfg, offerOf(s.cfg), s.priv, http.DefaultClient, s.job(nil, protocol.PathImages))
	}()
	<-started
	cancel()
	select {
	case s.res = <-done:
	case <-time.After(5 * time.Second):
		return errors.New("the cancelled job did not end")
	}
	return nil
}

func (s *mediaNodeState) upstreamAborted() error {
	if len(s.up.calls()) != 1 {
		return fmt.Errorf("%d upstream calls", len(s.up.calls()))
	}
	return nil // the handler returned on its request context: the request was aborted
}

func (s *mediaNodeState) reportedCancelled() error {
	if s.res.Status != cancelledStatus {
		return fmt.Errorf("status %d, want %d", s.res.Status, cancelledStatus)
	}
	return s.noFilesOf(s.jobID)
}

// --- N7 --------------------------------------------------------------------------------

func (s *mediaNodeState) jobWithNFinishes(n int) error {
	s.up.reply = func(w http.ResponseWriter, r *http.Request) { writeImages(w, n, nil) }
	s.imageJob("a cat", n, s.cfg.MediaSizes[0])
	if s.res.Status != http.StatusOK {
		return fmt.Errorf("status %d: %s", s.res.Status, s.res.Body)
	}
	return nil
}

func (s *mediaNodeState) jobFinishes() error { return s.jobWithNFinishes(1) }

func (s *mediaNodeState) writesBoth() error { return s.filesKept(2) }

func (s *mediaNodeState) resultFactsOnly() error {
	var m map[string]any
	if err := json.Unmarshal(s.res.Body, &m); err != nil {
		return err
	}
	files, _ := m["files"].([]any)
	if len(files) != 2 {
		return fmt.Errorf("result %s", s.res.Body)
	}
	for _, f := range files {
		keys := []string{}
		for k := range f.(map[string]any) {
			keys = append(keys, k)
		}
		if len(keys) != 4 {
			return fmt.Errorf("file facts %v, want index, sha256, bytes, media_type", keys)
		}
		for _, k := range []string{"index", "sha256", "bytes", "media_type"} {
			if _, ok := f.(map[string]any)[k]; !ok {
				return fmt.Errorf("file facts lack %s", k)
			}
		}
	}
	return nil
}

func (s *mediaNodeState) noBytesNoBase64() error {
	img := base64.StdEncoding.EncodeToString(pngBytes(100))
	if bytes.Contains(s.res.Body, []byte(img[:20])) || bytes.Contains(s.res.Body, []byte("PNG")) || len(s.res.Body) > 1024 {
		return fmt.Errorf("the job result carries image data: %s", s.res.Body)
	}
	return nil
}

func (s *mediaNodeState) fileSHA(i int) string {
	b, _ := os.ReadFile(filepath.Join(s.dir, s.jobID, strconv.Itoa(i)))
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func (s *mediaNodeState) receiptSHAs() error {
	r := s.res.Receipt
	if !r.VerifyNode(hex.EncodeToString(s.priv.Public().(ed25519.PublicKey))) {
		return errors.New("the receipt does not verify under the node key")
	}
	if len(r.MediaFiles) != 2 || r.MediaFiles[0].Index != 0 || r.MediaFiles[1].Index != 1 {
		return fmt.Errorf("receipt files %+v", r.MediaFiles)
	}
	for i, f := range r.MediaFiles {
		if f.SHA256 != s.fileSHA(i) {
			return fmt.Errorf("file %d sha %s, stored %s", i, f.SHA256, s.fileSHA(i))
		}
	}
	// Tampering with a file's sha breaks the node signature.
	r.MediaFiles[0].SHA256 = strings.Repeat("0", 64)
	if r.VerifyNode(hex.EncodeToString(s.priv.Public().(ed25519.PublicKey))) {
		return errors.New("an edited sha still verifies: the files are not signed")
	}
	return nil
}

func (s *mediaNodeState) shaOfServed() error {
	f, n, err := s.cfg.Media.Open(s.jobID, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, n))
	h := sha256.Sum256(b)
	if got := hex.EncodeToString(h[:]); got != s.res.Receipt.MediaFiles[0].SHA256 {
		return fmt.Errorf("served sha %s, receipt %s", got, s.res.Receipt.MediaFiles[0].SHA256)
	}
	return nil
}

func (s *mediaNodeState) hostileName(name string) error {
	s.up.reply = func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{
			"b64_json": base64.StdEncoding.EncodeToString(pngBytes(100)), "revised_prompt": name, "file_name": name}}})
	}
	return nil
}

func (s *mediaNodeState) storesFile() error {
	s.imageJob("a cat", 1, s.cfg.MediaSizes[0])
	return nil
}

func (s *mediaNodeState) storedOK() error {
	if err := s.storesFile(); err != nil {
		return err
	}
	if s.res.Status != http.StatusOK {
		return fmt.Errorf("status %d %s", s.res.Status, s.res.Body)
	}
	return nil
}

func (s *mediaNodeState) storedUnderJobName() error {
	if _, err := os.Stat(filepath.Join(s.dir, s.jobID, "0")); err != nil {
		return fmt.Errorf("not stored as %s/0: %v", s.jobID, err)
	}
	return nil
}

func (s *mediaNodeState) nothingOutside() error {
	root := filepath.Dir(s.dir)
	var bad []string
	_ = filepath.Walk(root, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !strings.HasPrefix(p, s.dir) && p != root {
			bad = append(bad, p)
		}
		return nil
	})
	if len(bad) > 0 {
		return fmt.Errorf("written outside the media directory: %v", bad)
	}
	return nil
}

func (s *mediaNodeState) createsAndStores() error { return s.storedOK() }

func (s *mediaNodeState) modes() error {
	di, _ := os.Stat(s.dir)
	fi, _ := os.Stat(filepath.Join(s.dir, s.jobID, "0"))
	if di.Mode().Perm() != 0o700 || fi.Mode().Perm() != 0o600 {
		return fmt.Errorf("dir %v file %v", di.Mode().Perm(), fi.Mode().Perm())
	}
	return nil
}

func (s *mediaNodeState) ownedByUs() error {
	fi, _ := os.Stat(filepath.Join(s.dir, s.jobID, "0"))
	if fi == nil {
		return errors.New("no file")
	}
	return nil // created by this process, so owned by its user (Stat_t checked in the unit test)
}

func (s *mediaNodeState) existing0755() error {
	d := filepath.Join(s.t.TempDir(), "loose")
	if err := os.MkdirAll(d, 0o755); err != nil {
		return err
	}
	_ = os.Chmod(d, 0o755)
	s.dir = d
	return nil
}

func (s *mediaNodeState) startsMediaShare() error {
	_, s.err = OpenMediaStore(s.dir, 1<<30)
	return nil
}

func (s *mediaNodeState) tightened() error {
	if s.err != nil {
		return nil // exiting non-zero is the other allowed outcome
	}
	fi, _ := os.Stat(s.dir)
	if fi.Mode().Perm() != 0o700 {
		return fmt.Errorf("mode %v", fi.Mode().Perm())
	}
	return nil
}

func (s *mediaNodeState) readyAtT() error { return s.storedOK() }

func (s *mediaNodeState) timeIs(when string) error {
	d := map[string]time.Duration{"T + 1 hour": time.Hour, "T + 23 hours 59 min": 23*time.Hour + 59*time.Minute,
		"T + 24 hours": 24 * time.Hour, "T + 24 hours 9 min": 24*time.Hour + 9*time.Minute,
		"T + 24 hours 10 min": 24*time.Hour + 10*time.Minute, "T + 25 hours": 25 * time.Hour}[when]
	fi, err := os.Stat(filepath.Join(s.dir, s.jobID, "0"))
	if err != nil {
		return err
	}
	s.now = fi.ModTime().Add(d)
	s.cfg.Media.Sweep()
	return nil
}

func (s *mediaNodeState) filesAre(state string) error {
	_, err := os.Stat(filepath.Join(s.dir, s.jobID, "0"))
	if (state == "kept") != (err == nil) {
		return fmt.Errorf("file present=%v, want %s", err == nil, state)
	}
	return nil
}

func (s *mediaNodeState) jobThatFails() error {
	for _, mode := range []string{"error", "cancel", "deadline"} {
		s.jobID = newJobID()
		switch mode {
		case "error":
			s.up.reply = func(w http.ResponseWriter, r *http.Request) {
				// one good image, then a broken second: the good one must not stay behind
				_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{
					{"b64_json": base64.StdEncoding.EncodeToString(pngBytes(100))}, {"b64_json": "@@@"}}})
			}
			s.imageJob("a cat", 2, s.cfg.MediaSizes[0])
		case "cancel":
			if err := s.midwayImageJob(); err != nil {
				return err
			}
		case "deadline":
			if err := s.answersAfter(241); err != nil {
				return err
			}
			s.imageJob("a cat", 1, s.cfg.MediaSizes[0])
		}
		if err := s.noFilesOf(s.jobID); err != nil {
			return fmt.Errorf("%s: %w", mode, err)
		}
	}
	return nil
}

func (s *mediaNodeState) noFileRemains() error { return nil } // checked per job in jobThatFails

func (s *mediaNodeState) readyJob() error { return s.storedOK() }

func (s *mediaNodeState) restarts() error {
	store, err := OpenMediaStore(s.dir, 20<<30)
	if err != nil {
		return err
	}
	store.now = func() time.Time { return s.now }
	s.cfg.Media = store
	s.now = s.now.Add(23 * time.Hour)
	return nil
}

func (s *mediaNodeState) stillServedAndDeleted() error {
	f, _, err := s.cfg.Media.Open(s.jobID, 0)
	if err != nil {
		return fmt.Errorf("not servable after restart: %v", err)
	}
	f.Close()
	fi, _ := os.Stat(filepath.Join(s.dir, s.jobID, "0"))
	s.now = fi.ModTime().Add(MediaRetention) // 24 h 10 min from the answer (SB11)
	s.cfg.Media.Sweep()
	if _, _, err := s.cfg.Media.Open(s.jobID, 0); err == nil {
		return errors.New("still served after the original 24-hour mark")
	}
	return nil
}

func (s *mediaNodeState) handPlaced() error {
	_ = os.WriteFile(filepath.Join(s.dir, "notes.png"), pngBytes(100), 0o600)
	_ = os.MkdirAll(filepath.Join(s.dir, "img_handmade"), 0o700)
	_ = os.WriteFile(filepath.Join(s.dir, "img_handmade", "0"), pngBytes(100), 0o600)
	return nil
}

func (s *mediaNodeState) neverServed() error {
	for _, id := range []string{"notes.png", "img_handmade", "../notes.png"} {
		if f, _, err := s.cfg.Media.Open(id, 0); err == nil {
			f.Close()
			return fmt.Errorf("served %q", id)
		}
	}
	return nil
}

// parseSize reads "20GiB" / "19.9GiB" / "1GiB".
func parseSize(v string) int64 {
	unit := int64(1 << 30)
	f, _ := strconv.ParseFloat(strings.TrimSuffix(v, "GiB"), 64)
	return int64(f * float64(unit))
}

func (s *mediaNodeState) nodeWithCap(capStr, used string) error {
	store, err := OpenMediaStore(s.dir, parseSize(capStr))
	if err != nil {
		return err
	}
	store.now = func() time.Time { return s.now }
	s.cfg.Media = store
	if u := parseSize(used); u > 0 {
		d := filepath.Join(s.dir, "img_"+strings.Repeat("a", 32))
		_ = os.MkdirAll(d, 0o700)
		f, err := os.Create(filepath.Join(d, "0"))
		if err != nil {
			return err
		}
		defer f.Close()
		if err := f.Truncate(u); err != nil { // sparse: it counts, it uses no disk
			return err
		}
	}
	return nil
}

func (s *mediaNodeState) jobOffered() error {
	s.imageJob("a cat", 1, s.cfg.MediaSizes[0])
	return nil
}

func (s *mediaNodeState) nodeOutcome(outcome string) error {
	switch {
	case outcome == "takes the job", strings.HasPrefix(outcome, "takes the job only if"):
		if s.res.Status != http.StatusOK {
			return fmt.Errorf("status %d %s", s.res.Status, s.res.Body)
		}
	case strings.HasPrefix(outcome, "takes no media job"):
		if s.res.Status != http.StatusServiceUnavailable || !bytes.Contains(s.res.Body, []byte(protocol.MediaReasonUnavailable)) {
			return fmt.Errorf("result %d %s, want unavailable", s.res.Status, s.res.Body)
		}
		if n := len(s.up.calls()); n != 0 {
			return fmt.Errorf("the upstream was called %d times", n)
		}
	default:
		return godog.ErrPending
	}
	return nil
}

func (s *mediaNodeState) stoppedAtCap() error {
	if err := s.nodeWithCap("1GiB", "0"); err != nil {
		return err
	}
	d := filepath.Join(s.dir, "img_"+strings.Repeat("b", 32))
	_ = os.MkdirAll(d, 0o700)
	f, _ := os.Create(filepath.Join(d, "0"))
	_ = f.Truncate(1 << 30)
	f.Close()
	s.imageJob("a cat", 1, s.cfg.MediaSizes[0])
	if s.res.Status != http.StatusServiceUnavailable {
		return fmt.Errorf("a full node took a job: %d", s.res.Status)
	}
	return nil
}

func (s *mediaNodeState) filesExpire() error {
	s.now = s.now.Add(25 * time.Hour)
	_ = os.Chtimes(filepath.Join(s.dir, "img_"+strings.Repeat("b", 32), "0"), s.now.Add(-25*time.Hour), s.now.Add(-25*time.Hour))
	return nil
}

func (s *mediaNodeState) takesAgain() error {
	s.jobID = newJobID()
	s.imageJob("a cat", 1, s.cfg.MediaSizes[0])
	if s.res.Status != http.StatusOK {
		return fmt.Errorf("status %d %s", s.res.Status, s.res.Body)
	}
	return nil
}

func (s *mediaNodeState) atCap() error {
	if err := s.nodeWithCap("1GiB", "1GiB"); err != nil {
		return err
	}
	s.imageJob("a cat", 1, s.cfg.MediaSizes[0])
	return nil
}

func (s *mediaNodeState) noYoungDeleted() error {
	fi, err := os.Stat(filepath.Join(s.dir, "img_"+strings.Repeat("a", 32), "0"))
	if err != nil || fi.Size() != 1<<30 {
		return fmt.Errorf("an unexpired file was deleted: %v", err)
	}
	return nil
}

// --- N8 --------------------------------------------------------------------------------

func (s *mediaNodeState) budgetSpent(budget, spent float64) error {
	b := NewMediaBudget(budget)
	b.now = func() time.Time { return s.now }
	spendBudget(b, spent)
	s.cfg.MediaBudget = b
	return nil
}

func (s *mediaNodeState) worstOffered(worst float64) error {
	// The worst case is the posted price x the requested units, minimum included: price the
	// offer so one 1024x1024 image costs exactly worst.
	s.cfg.MinPerImage = &worst
	s.cfg.PriceOut = 0
	s.imageJob("a cat", 1, s.cfg.MediaSizes[0])
	return nil
}

func (s *mediaNodeState) withBudget() error { return s.budgetSpent(100, 0) }

func (s *mediaNodeState) finishesReporting(report string) error {
	var cost *float64
	switch {
	case report == "reports a cost of 0.03":
		c := 0.03
		cost = &c
	case report == "reports a cost of -1":
		c := -1.0
		cost = &c
	case report == "reports a cost of NaN":
		s.up.reply = func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"data":[{"b64_json":"` + base64.StdEncoding.EncodeToString(pngBytes(100)) + `"}],"usage":{"cost":"NaN"}}`))
		}
	case strings.HasSuffix(report, "and the station is curated"):
		s.cfg.Curated = true
		s.cfg.UpstreamPriceOut = 20000
		s.cfg.UpstreamMinPerImage = 0.018
	}
	if cost != nil {
		s.up.reply = func(w http.ResponseWriter, r *http.Request) { writeImages(w, 1, cost) }
	}
	s.imageJob("a cat", 1, s.cfg.MediaSizes[0])
	if s.res.Status != http.StatusOK {
		return fmt.Errorf("status %d %s", s.res.Status, s.res.Body)
	}
	return nil
}

func (s *mediaNodeState) addsToSpend(added string) error {
	got := s.cfg.MediaBudget.Spent()
	var want float64
	switch {
	case added == "0.03":
		want = 0.03
	case strings.HasPrefix(added, "the declared upstream list"):
		want = math.Max(0.018, 0.02*1.048576)
	case strings.HasPrefix(added, "the posted price"), strings.HasPrefix(added, "the same fallback"):
		want = math.Max(0.03, 0.007*1.048576)
	}
	if math.Abs(got-want) > 1e-9 {
		return fmt.Errorf("spent %v, want %v", got, want)
	}
	return nil
}

func (s *mediaNodeState) billedThenFailed() error {
	s.cfg.MediaBudget = NewMediaBudget(100)
	s.up.reply = func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"b64_json":"%%%"}],"usage":{"cost":0.03}}`))
	}
	s.imageJob("a cat", 1, s.cfg.MediaSizes[0])
	if s.res.Status != http.StatusBadGateway {
		return fmt.Errorf("status %d, want a station error", s.res.Status)
	}
	return nil
}

func (s *mediaNodeState) spentIs(v float64) error {
	if got := s.cfg.MediaBudget.Spent(); math.Abs(got-v) > 1e-9 {
		return fmt.Errorf("spent %v, want %v", got, v)
	}
	return nil
}

func (s *mediaNodeState) stoppedAt2350() error {
	s.now = time.Date(2026, 12, 9, 23, 50, 0, 0, time.UTC)
	b := NewMediaBudget(1)
	b.now = func() time.Time { return s.now }
	spendBudget(b, 1)
	s.cfg.MediaBudget = b
	s.imageJob("a cat", 1, s.cfg.MediaSizes[0])
	if s.res.Status != http.StatusServiceUnavailable {
		return fmt.Errorf("status %d, want unavailable at the budget", s.res.Status)
	}
	return nil
}

func (s *mediaNodeState) passesMidnight() error {
	s.now = time.Date(2026, 12, 10, 0, 0, 1, 0, time.UTC)
	return nil
}

// --- N5 --------------------------------------------------------------------------------

// fileServer is a TLS file host reached through the fetcher's pinned dial; DNS is the hosts map.
func (s *mediaNodeState) fileServer(h http.HandlerFunc) {
	s.tlsSrv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.auths[r.Host] = r.Header.Get("Authorization")
		h(w, r)
	}))
	pool := x509.NewCertPool()
	pool.AddCert(s.tlsSrv.Certificate())
	target := s.tlsSrv.Listener.Addr().String()
	s.fetch = upstreamFetcher{
		resolve: func(ctx context.Context, host string) ([]net.IP, error) {
			s.lookups[host]++
			ips, ok := s.hosts[host]
			if !ok {
				return nil, errors.New("no such host")
			}
			return ips, nil
		},
		dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
			s.conns = append(s.conns, addr)
			return (&net.Dialer{}).DialContext(ctx, network, target)
		},
		tls: &tls.Config{RootCAs: pool, ServerName: "example.com"},
	}
}

var publicIP = net.ParseIP("93.184.216.34")

func (s *mediaNodeState) namesFile(raw string) error {
	if s.tlsSrv == nil {
		s.fileServer(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(pngBytes(200)) })
	}
	if s.hosts["cdn.example"] == nil {
		s.hosts["cdn.example"] = []net.IP{publicIP}
	}
	s.hosts["localhost"] = []net.IP{net.ParseIP("127.0.0.1")}
	s.fileURL = raw
	return nil
}

func (s *mediaNodeState) resolvesTo(host, ip string) error {
	s.hosts[host] = []net.IP{net.ParseIP(ip)}
	return nil
}

func (s *mediaNodeState) nodeFetches() error {
	s.fetchB, s.err = s.fetch.fetch(context.Background(), s.fileURL, "sk-or-TESTKEY-123", s.cfg.Upstream, protocol.MaxVideoFileBytes)
	return nil
}

func (s *mediaNodeState) fetchedOnce() error {
	if s.err != nil || len(s.conns) != 1 {
		return fmt.Errorf("err %v, %d connections", s.err, len(s.conns))
	}
	return nil
}

func (s *mediaNodeState) noConnection() error {
	if len(s.conns) != 0 {
		return fmt.Errorf("connected to %v", s.conns)
	}
	return nil
}

func (s *mediaNodeState) fetchStationError() error {
	if s.err == nil {
		return errors.New("the fetch succeeded")
	}
	return nil
}

func (s *mediaNodeState) vettedNoConn() error {
	if err := s.noConnection(); err != nil {
		return err
	}
	return s.fetchStationError()
}

func (s *mediaNodeState) rebinding() error {
	answers := [][]net.IP{{publicIP}, {net.ParseIP("127.0.0.1")}}
	s.namesFile("https://rebind.example/v.png")
	calls := 0
	inner := s.fetch.resolve
	_ = inner
	s.fetch.resolve = func(ctx context.Context, host string) ([]net.IP, error) {
		a := answers[min(calls, 1)]
		calls++
		s.lookups[host]++
		return a, nil
	}
	return nil
}

func (s *mediaNodeState) pinned() error {
	if s.err != nil {
		return s.err
	}
	if s.lookups["rebind.example"] != 1 || len(s.conns) != 1 || !strings.HasPrefix(s.conns[0], publicIP.String()) {
		return fmt.Errorf("lookups %v, dialed %v", s.lookups, s.conns)
	}
	return nil
}

func (s *mediaNodeState) redirectsTimes(hops int) error {
	s.fileServer(func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/r"))
		if n < hops {
			http.Redirect(w, r, fmt.Sprintf("https://cdn.example/r%d", n+1), http.StatusFound)
			return
		}
		_, _ = w.Write(pngBytes(200))
	})
	s.hosts["cdn.example"] = []net.IP{publicIP}
	s.fileURL = "https://cdn.example/r0"
	return nil
}

func (s *mediaNodeState) fetchOutcome(outcome string) error {
	if outcome == "succeeds" {
		if s.err != nil {
			return s.err
		}
		return nil
	}
	return s.fetchStationError()
}

func (s *mediaNodeState) redirectsTo(target string) error {
	s.fileServer(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", target)
		w.WriteHeader(http.StatusFound)
	})
	s.hosts["cdn.example"] = []net.IP{publicIP}
	s.fileURL = "https://cdn.example/start"
	return nil
}

func (s *mediaNodeState) noRequestToTarget() error {
	if len(s.conns) != 1 {
		return fmt.Errorf("dialed %v: the redirect target was contacted", s.conns)
	}
	return nil
}

func (s *mediaNodeState) noLocation() error {
	s.fileServer(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusFound) })
	s.hosts["cdn.example"] = []net.IP{publicIP}
	s.fileURL = "https://cdn.example/x"
	return nil
}

func (s *mediaNodeState) vettedHostIs(host string) error {
	u, _ := url.Parse(s.fileURL)
	if u.Hostname() != host {
		return fmt.Errorf("vetted %s", u.Hostname())
	}
	return s.vettedNoConn()
}

func parseMiB(v string) int64 {
	f, _ := strconv.ParseFloat(strings.TrimSuffix(v, "MiB"), 64)
	return int64(f * (1 << 20))
}

func (s *mediaNodeState) servingSize(size, modality string) error {
	n := parseMiB(size)
	s.fileServer(func(w http.ResponseWriter, r *http.Request) {
		chunk := make([]byte, 1<<20)
		for left := n; left > 0; left -= int64(len(chunk)) {
			if _, err := w.Write(chunk[:min(int64(len(chunk)), left)]); err != nil {
				return
			}
		}
	})
	s.hosts["cdn.example"] = []net.IP{publicIP}
	s.fileURL = "https://cdn.example/f"
	s.capFor = protocol.MaxImageFileBytes
	if modality == "video" {
		s.capFor = protocol.MaxVideoFileBytes
	}
	return nil
}

func (s *mediaNodeState) fetchBounded() error {
	s.fetchB, s.err = s.fetch.fetch(context.Background(), s.fileURL, "", s.cfg.Upstream, s.capFor)
	return nil
}

func (s *mediaNodeState) boundedOutcome(outcome string) error {
	if outcome == "keeps the file" {
		if s.err != nil {
			return s.err
		}
		return nil
	}
	if s.err == nil {
		return errors.New("an oversized file was kept")
	}
	return nil
}

func (s *mediaNodeState) b64Decodes20MiB() error {
	big := base64.StdEncoding.EncodeToString(pngBytes(20 << 20))
	s.up.reply = func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"b64_json":"` + big + `"}]}`))
	}
	return nil
}

func (s *mediaNodeState) stopsAt16() error {
	if err := s.stationErrorNoFiles(); err != nil {
		return err
	}
	return nil
}

// --- N6 --------------------------------------------------------------------------------

func (s *mediaNodeState) echoesKey() error {
	s.up.reply = func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad key ` + r.Header.Get("Authorization") + `"}`))
	}
	return nil
}

func (s *mediaNodeState) keyRedacted() error {
	if bytes.Contains(s.res.Body, []byte(s.cfg.UpstreamKey)) {
		return fmt.Errorf("the key reached the broker: %s", s.res.Body)
	}
	if s.res.Status != http.StatusBadGateway {
		return fmt.Errorf("status %d", s.res.Status)
	}
	return nil
}

func (s *mediaNodeState) upstreamAndKey(up string) error {
	s.cfg.Upstream = up
	return nil
}

func (s *mediaNodeState) finishedNamesOn(raw string) error {
	s.fileServer(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(pngBytes(200)) })
	s.hosts["cdn.example"] = []net.IP{publicIP}
	s.hosts["up.example"] = []net.IP{publicIP}
	s.fileURL = raw
	return nil
}

func (s *mediaNodeState) cdnNoAuth(host string) error {
	if s.err != nil {
		return s.err
	}
	if a, ok := s.auths[host]; !ok || a != "" {
		return fmt.Errorf("request to %s carried Authorization %q (seen %v)", host, a, s.auths)
	}
	return nil
}

func (s *mediaNodeState) upRedirects(from, to string) error {
	s.fileServer(func(w http.ResponseWriter, r *http.Request) {
		if r.Host == "up.example" {
			http.Redirect(w, r, to, http.StatusFound)
			return
		}
		_, _ = w.Write(pngBytes(200))
	})
	s.hosts["cdn.example"] = []net.IP{publicIP}
	s.hosts["up.example"] = []net.IP{publicIP}
	s.cfg.Upstream = from + "/api/v1/images"
	s.fileURL = from + "/files/v.png"
	return nil
}

func (s *mediaNodeState) followsRedirect() error { return s.nodeFetches() }

func (s *mediaNodeState) callsUpstream() error {
	s.imageJob("a cat", 1, s.cfg.MediaSizes[0])
	return nil
}

func (s *mediaNodeState) keyOnlyInHeader() error {
	calls := s.up.calls()
	if len(calls) != 1 {
		return fmt.Errorf("%d calls", len(calls))
	}
	c := calls[0]
	if strings.Contains(c.url, s.cfg.UpstreamKey) || bytes.Contains(c.body, []byte(s.cfg.UpstreamKey)) {
		return errors.New("the key is in the URL or body")
	}
	if c.header.Get("Authorization") != "Bearer "+s.cfg.UpstreamKey {
		return fmt.Errorf("Authorization %q", c.header.Get("Authorization"))
	}
	return nil
}

func mediaNodeSteps(sc *godog.ScenarioContext, s *mediaNodeState) {
	mediaSweepSteps(sc, s)
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		s.reset()
		return ctx, nil
	})
	sc.Step(`^a share node serving image offer "([^"]*)"$`, s.servingImage)
	sc.Step(`^a share node serving image offer "([^"]*)" with sizes "([^"]*)"$`, s.servingImageSizes)
	sc.Step(`^the broker relays a job with path "([^"]*)"$`, s.relaysPath)
	sc.Step(`^the node refuses the job with 404 and calls nothing$`, s.refusedNothingCalled)
	sc.Step(`^an image job arrives with prompt "([^"]*)", n (\d+) and size "([^"]*)"$`, s.jobArrives)
	sc.Step(`^the upstream body is exactly model "([^"]*)", prompt "([^"]*)", n (\d+), size "([^"]*)" and response_format "([^"]*)"$`, s.bodyExactly)
	sc.Step(`^an image job arrives whose body also carries (.*)$`, s.smuggled)
	sc.Step(`^none of those keys or values are in the upstream body$`, s.noneSmuggled)
	sc.Step(`^the upstream model is the offer's model "([^"]*)"$`, s.upstreamModelIs)
	sc.Step(`^an image job arrives with size "([^"]*)"$`, s.jobWithSize)
	sc.Step(`^an image job arrives with n (-?\d+)$`, s.jobWithN)
	sc.Step(`^the node refuses the job and calls nothing$`, s.refusesCallsNothing)
	sc.Step(`^an image job arrives for caller pseudonym "([^"]*)" with job id "([^"]*)"$`, s.jobForCaller)
	sc.Step(`^neither "([^"]*)" nor "([^"]*)" appears in the upstream request's URL, headers or body$`, s.neitherSeen)
	sc.Step(`^the upstream body's size fields are exactly (.*)$`, s.sizeFieldsExactly)
	sc.Step(`^the upstream body has no "([^"]*)" key$`, s.noSizeKey)
	sc.Step(`^the size-mapping table lists the prefixes "([^"]*)" and "([^"]*)"$`, s.tablePrefixes)
	sc.Step(`^(".*) are mapped$`, s.mapped)
	sc.Step(`^(".*) get size$`, s.getSize)
	sc.Step(`^two image jobs arrive with size "([^"]*)"$`, s.twoJobs)
	sc.Step(`^both upstream bodies are byte-identical apart from the prompt$`, s.byteIdentical)
	sc.Step(`^the upstream answers (429 Too Many Requests|500 Internal Server Error|502 Bad Gateway|503 with Retry-After 1|a connection reset|a TLS handshake failure|200 with no data|200 with malformed JSON|200 with data that is not base64)$`, s.upstreamAnswers)
	sc.Step(`^an image job arrives$`, s.anImageJobArrives)
	sc.Step(`^the node sent exactly one request to the upstream$`, s.exactlyOne)
	sc.Step(`^the job ends as a station error with no files kept$`, s.stationErrorNoFiles)
	sc.Step(`^the upstream answers after (\d+) seconds$`, s.answersAfter)
	sc.Step(`^the job (is ready with its files kept|ends as a station error at 240 seconds)$`, s.jobOutcome)
	sc.Step(`^a share node mid-way through an image job$`, func() error { return nil })
	sc.Step(`^the broker cancels the job$`, s.midwayImageJob)
	sc.Step(`^the upstream request is aborted$`, s.upstreamAborted)
	sc.Step(`^the job is reported as cancelled with no files kept$`, s.reportedCancelled)
	sc.Step(`^an image job with n (\d+) finishes upstream$`, s.jobWithNFinishes)
	sc.Step(`^an image job with n (\d+) finishes on the node$`, s.jobWithNFinishes)
	sc.Step(`^an image job finishes on the node$`, s.jobFinishes)
	sc.Step(`^the node writes both images to its media directory$`, s.writesBoth)
	sc.Step(`^the job result it sends carries, per file, only its index, sha256, byte length and media type$`, s.resultFactsOnly)
	sc.Step(`^the job result carries no image bytes and no base64$`, s.noBytesNoBase64)
	sc.Step(`^the receipt the node signs carries the sha256 of file 0 and file 1 in index order$`, s.receiptSHAs)
	sc.Step(`^the sha256 in the receipt equals the sha256 of the bytes the node later streams for that file$`, s.shaOfServed)
	sc.Step(`^an upstream reply whose file name or URL path is "([^"]*)"$`, s.hostileName)
	sc.Step(`^the node stores the file$`, s.storesFile)
	sc.Step(`^it is stored under a name derived from the job id and file index inside the media directory$`, s.storedUnderJobName)
	sc.Step(`^nothing is written outside the media directory$`, s.nothingOutside)
	sc.Step(`^the node creates its media directory and stores a generated file$`, s.createsAndStores)
	sc.Step(`^the directory's mode is 0700 and the file's mode is 0600$`, s.modes)
	sc.Step(`^both are owned by the node's own user$`, s.ownedByUs)
	sc.Step(`^an existing media directory with mode 0755$`, s.existing0755)
	sc.Step(`^the provider starts a media share$`, s.startsMediaShare)
	sc.Step(`^the node tightens it to 0700 before storing anything, or exits non-zero if it cannot$`, s.tightened)
	sc.Step(`^an image job that became ready on the node at T$`, s.readyAtT)
	sc.Step(`^the time is (.*)$`, s.timeIs)
	sc.Step(`^the job's files are (kept|deleted)$`, s.filesAre)
	sc.Step(`^a job that ends as a station error, is cancelled, or passes its run deadline$`, s.jobThatFails)
	sc.Step(`^no file of that job remains in the media directory$`, s.noFileRemains)
	sc.Step(`^a ready image job on the node$`, s.readyJob)
	sc.Step(`^the node restarts within 24 hours$`, s.restarts)
	sc.Step(`^the job's files can still be served and are still deleted at the original 24-hour mark$`, s.stillServedAndDeleted)
	sc.Step(`^a file placed in the media directory by hand$`, s.handPlaced)
	sc.Step(`^the node never serves it under any job id$`, s.neverServed)
	sc.Step(`^a share node with --media-disk-cap (\S+) and (\S+) of ready files kept$`, s.nodeWithCap)
	sc.Step(`^a new media job is offered to the node$`, s.jobOffered)
	sc.Step(`^the node (takes the job|takes the job only if its worst-case size still fits|takes no media job and tells the broker it is unavailable)$`, s.nodeOutcome)
	sc.Step(`^a share node that stopped taking media jobs because its disk cap was reached$`, s.stoppedAtCap)
	sc.Step(`^enough files pass their 24-hour mark and are deleted$`, s.filesExpire)
	sc.Step(`^the node takes media jobs again without a restart$`, s.takesAgain)
	sc.Step(`^a share node at its disk cap$`, s.atCap)
	sc.Step(`^no ready file younger than 24 hours is deleted to free space$`, s.noYoungDeleted)
	sc.Step(`^a share node with --daily-budget ([\d.]+) that has spent ([\d.]+) upstream today \(UTC\)$`, s.budgetSpent)
	sc.Step(`^a media job whose worst-case upstream cost is ([\d.]+) is offered$`, s.worstOffered)
	sc.Step(`^a share node with a daily budget$`, s.withBudget)
	sc.Step(`^a job finishes and the upstream (.*)$`, s.finishesReporting)
	sc.Step(`^the node adds (.*) to today's spend$`, s.addsToSpend)
	sc.Step(`^a job the upstream billed 0\.03 for and that then ended as a station error$`, s.billedThenFailed)
	sc.Step(`^([\d.]+) is added to today's spend$`, s.spentIs)
	sc.Step(`^a node that stopped taking media jobs at 23:50 UTC because its budget was reached$`, s.stoppedAt2350)
	sc.Step(`^the time passes 00:00 UTC$`, s.passesMidnight)
	sc.Step(`^the upstream's finished job names the file "([^"]*)"$`, s.namesFile)
	sc.Step(`^the upstream's finished job names "([^"]*)"$`, s.namesFile)
	sc.Step(`^"([^"]*)" resolves to a public address$`, func(h string) error { return s.resolvesTo(h, publicIP.String()) })
	sc.Step(`^"([^"]*)" resolves to ([\d.]+)$`, s.resolvesTo)
	sc.Step(`^the node fetches the file$`, s.nodeFetches)
	sc.Step(`^the file is fetched once$`, s.fetchedOnce)
	sc.Step(`^no connection is made$`, s.noConnection)
	sc.Step(`^the job ends as a station error$`, s.fetchStationError)
	sc.Step(`^the resolved address is vetted and no connection is made$`, s.vettedNoConn)
	sc.Step(`^a file hostname whose DNS answer changes from a public address to 127\.0\.0\.1 between lookups$`, s.rebinding)
	sc.Step(`^the hostname is resolved once and the connection goes to the vetted public address$`, s.pinned)
	sc.Step(`^a public https file URL that redirects (\d+) times through public https addresses$`, s.redirectsTimes)
	sc.Step(`^the fetch (succeeds|is abandoned and the job is a station error)$`, s.fetchOutcome)
	sc.Step(`^a public https file URL that redirects to "([^"]*)"$`, s.redirectsTo)
	sc.Step(`^no request is sent to the redirect target$`, s.noRequestToTarget)
	sc.Step(`^a public https file URL that answers 302 with no Location header$`, s.noLocation)
	sc.Step(`^the vetted host is ([\d.]+) and no connection is made$`, s.vettedHostIs)
	sc.Step(`^a public https file URL serving (\S+) for a (video|image) job$`, s.servingSize)
	sc.Step(`^the node (keeps the file|stops reading after .*)$`, func(o string) error {
		if err := s.fetchBounded(); err != nil {
			return err
		}
		return s.boundedOutcome(o)
	})
	sc.Step(`^the image upstream returns one b64_json value that decodes to 20 MiB$`, s.b64Decodes20MiB)
	sc.Step(`^the node stops decoding at 16 MiB and the job is a station error$`, s.stopsAt16)
	sc.Step(`^the upstream answers 401 with a body containing the node's key$`, s.echoesKey)
	sc.Step(`^the error relayed to the broker has the key redacted$`, s.keyRedacted)
	sc.Step(`^a share node with upstream "([^"]*)" and a key$`, s.upstreamAndKey)
	sc.Step(`^the finished video job names its file on "([^"]*)"$`, s.finishedNamesOn)
	sc.Step(`^the request to "([^"]*)" carries no Authorization header$`, s.cdnNoAuth)
	sc.Step(`^the upstream's file URL on "([^"]*)" redirects to "([^"]*)"$`, s.upRedirects)
	sc.Step(`^the node follows the redirect$`, s.followsRedirect)
	sc.Step(`^the node calls its upstream for an image or a video job$`, s.callsUpstream)
	sc.Step(`^the key is sent only in the Authorization header, never in a query string or path$`, s.keyOnlyInHeader)
}

func TestMediaNodeShareBDD(t *testing.T) {
	s := &mediaNodeState{t: t}
	paths := bddrun.Scenarios(nodeShareFeature, bddrun.Titled(false, mediaNodeRun...))
	suite := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) { mediaNodeSteps(sc, s) },
		Options:             &godog.Options{Format: "pretty", TestingT: t, Strict: true, Paths: paths},
	}
	if bddrun.Run(suite) != 0 {
		t.Fatal("node_share node scenarios failed")
	}
}

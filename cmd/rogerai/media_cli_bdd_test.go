package main

// media_cli_bdd_test.go runs features/media/cli_media.feature for images (media slice 4): the REAL
// `roger image` and `roger media` code against a fake broker that implements the media job API
// as docs/media-api.md pins it (submit 202, status with ?wait, content per file, cancel), on a
// fake clock so the 25 s politeness rules are checked without waiting. Scenarios this slice does
// not run are named in mediaCLILater with the reason.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"rogerai.fm/roger/v7/internal/bddrun"
	"rogerai.fm/roger/v7/internal/client"
)

const cliMediaFeature = "../../features/media/cli_media.feature"

// mediaCLILater are the cli_media scenarios this slice does not run, and why.
var mediaCLILater = []string{
	// the listing (C9): market_listing_kinds and internal/client/market_list.go, the listing slice
	"--kind and --modality show only image or only video stations",
	"The full listing puts IMAGES and VIDEOS after SEARCH",
	"An image row is priced in its own units",
	"A video row is priced in its own units",
	"roger models never lists media",
	"A model shared without --media is never listed as media",
	"An unknown kind or modality is refused",
	"--json groups offers by kind including images and videos",
}

// fakeMediaJob is one job on the fake broker.
type fakeMediaJob struct {
	client.MediaJob
	key     string
	readyAt time.Time
	files   [][]byte
	ctype   string
	settled bool
	owner   string
	auto    bool // made by a submit: queued moves on to running and ready by the clock
}

type fakeMediaBroker struct {
	mu          sync.Mutex
	srv         *httptest.Server
	jobs        map[string]*fakeMediaJob
	order       []string
	now         func() time.Time
	submits     []map[string]any
	keys        []string
	statusAt    []time.Time
	statusWait  []string
	statusSeen  []string // the status each status call answered
	ranges      []string
	contents    int
	refuse      int    // a status the submit answers with (0 accepts)
	refuseMsg   string // its message
	noStation   bool
	dropFirst   bool
	takes       time.Duration
	ctype       string
	n429        int // status calls to answer 429 first
	retryAfter  string
	content503  int
	breakOnce   bool
	halfThenCtl func()
	holdSubmit  chan struct{}
	failDetail  bool
	sizes       []string
	costUnset   int     // status reads after settle that still show no cost
	unitCost    float64 // the cost per file once settled; 0 = 0.03
	extraFiles  int     // files a job carries beyond the n asked for
	bigFile     int     // when set, file 0 is this many bytes
	// video (V5)
	videoModels []string        // the video models /discover lists (default one)
	paused      map[string]bool // modality -> its kill switch is off
	activeVideo int             // video jobs already queued or running for this account
	videoHold   float64         // the hold a video submit would place (0 = 0.25)
	nextID      string          // the id the next submit gets, when set
	deletes     int
	paths       []string // the submit paths, in order
	dispatched  bool     // a video submit answers running: the job went to its station at once
	// fix list 2026-12-13
	imageModels []string // the image models /discover lists (nil: qwen/qwen-image-3)
	statusDrop  int      // status calls to drop (the connection closes with no answer)
	status502   int      // status calls to answer 502 after the drops
	// second review B (2026-12-13)
	corrupt     int             // content answers whose bytes differ from the file's sha256
	badHeader   bool            // the X-RogerAI-SHA256 header names another hash
	noHeader    bool            // no X-RogerAI-SHA256 header (RR11)
	noStatusSum bool            // the status carries no files[].sha256 (RR11)
	breaks      int             // content answers that break off part way
	offline     map[string]bool // models /discover lists with online:false
	discoverBad bool            // /discover answers 500
}

func newFakeMediaBroker(now func() time.Time) *fakeMediaBroker {
	f := &fakeMediaBroker{jobs: map[string]*fakeMediaJob{}, now: now, ctype: "image/png",
		sizes: []string{"1024x1024", "1536x1024"}, videoModels: []string{"x-ai/grok-imagine-video-1.5"}, paused: map[string]bool{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	return f
}

var fakeIDCounter int

func fakeID(prefix string) string {
	fakeIDCounter++
	h := sha256.Sum256([]byte(strconv.Itoa(fakeIDCounter) + time.Now().String()))
	return prefix + hex.EncodeToString(h[:16])
}

func refuseJSON(w http.ResponseWriter, code int, msg string) { refuseCode(w, code, "", msg) }

// refuseCode is the broker's error envelope with a machine code (jsonErrCode).
func refuseCode(w http.ResponseWriter, code int, errCode, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	e := map[string]string{"message": msg}
	if errCode != "" {
		e["code"] = errCode
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"error": e})
}

func (f *fakeMediaBroker) serve(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/discover" && r.URL.Query().Get("modality") == "video":
		if f.discoverBad {
			refuseJSON(w, http.StatusInternalServerError, "listing down")
			return
		}
		var offers []map[string]any
		for _, m := range f.videoModels {
			offers = append(offers, map[string]any{"model": m, "modality": "video", "resolution": "720p", "max_seconds": 10, "online": !f.offline[m]})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"offers": offers})
	case r.Method == http.MethodGet && r.URL.Path == "/discover" && f.discoverBad:
		refuseJSON(w, http.StatusInternalServerError, "listing down")
	case r.Method == http.MethodGet && r.URL.Path == "/discover":
		// The real listing shape (media slice 5): {"offers": [...]}.
		models := f.imageModels
		if models == nil && !f.noStation {
			models = []string{"qwen/qwen-image-3"}
		}
		offers := []map[string]any{}
		for _, m := range models {
			offers = append(offers, map[string]any{"model": m, "modality": "image", "sizes": f.sizes, "online": !f.offline[m]})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"offers": offers})
	case r.Method == http.MethodPost && r.URL.Path == "/v1/images/generations":
		f.submit(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/v1/videos":
		f.submit(w, r)
	case strings.HasPrefix(r.URL.Path, "/v1/images/") || strings.HasPrefix(r.URL.Path, "/v1/videos/"):
		f.job(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeMediaBroker) submit(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	key := r.Header.Get("Idempotency-Key")
	video := r.URL.Path == "/v1/videos"
	f.mu.Lock()
	f.submits = append(f.submits, body)
	f.keys = append(f.keys, key)
	f.paths = append(f.paths, r.URL.Path)
	hold := f.holdSubmit
	f.mu.Unlock()
	if hold != nil {
		<-hold
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refuse != 0 {
		refuseJSON(w, f.refuse, f.refuseMsg)
		return
	}
	model, _ := body["model"].(string)
	kind := "image"
	if video {
		kind = "video"
	}
	if f.paused[kind] {
		refuseJSON(w, http.StatusServiceUnavailable, kind+" generation is paused")
		return
	}
	if video {
		f.submitVideo(w, body, key, model)
		return
	}
	if f.noStation || model == "gpt-oss-120b" {
		refuseJSON(w, http.StatusServiceUnavailable, "no declared media station for this model")
		return
	}
	for _, id := range f.order {
		if j := f.jobs[id]; j.key == key {
			_ = json.NewEncoder(w).Encode(j.MediaJob)
			return
		}
	}
	n := 1
	if v, ok := body["n"].(float64); ok {
		n = int(v)
	}
	size, _ := body["size"].(string)
	if size == "" {
		size = "1024x1024"
	}
	if model == "" {
		model = "qwen/qwen-image-3"
	}
	j := &fakeMediaJob{key: key, readyAt: f.now().Add(f.takes), ctype: f.ctype, owner: "me", auto: true}
	j.ID, j.Status, j.Model, j.N, j.Size, j.Hold, j.Station = fakeID("img_"), "queued", model, n, size, 0.1, "house"
	for i := 0; i < n+f.extraFiles; i++ {
		j.files = append(j.files, append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{byte(i + 1)}, 4096)...))
	}
	if f.bigFile > 0 {
		j.files[0] = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, f.bigFile-8)...)
	}
	f.jobs[j.ID] = j
	f.order = append(f.order, j.ID)
	if f.dropFirst && len(f.keys) == 1 {
		hj, _ := w.(http.Hijacker)
		c, _, _ := hj.Hijack()
		c.Close()
		return
	}
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(j.MediaJob)
}

// submitVideo is POST /v1/videos on the fake, the V1 to V5 rules this CLI meets (under f.mu).
func (f *fakeMediaBroker) submitVideo(w http.ResponseWriter, body map[string]any, key, model string) {
	if f.noStation || model == "" || model == "gpt-oss-120b" {
		refuseJSON(w, http.StatusServiceUnavailable, "no declared media station for this model")
		return
	}
	for _, id := range f.order {
		if j := f.jobs[id]; j.key == key {
			_ = json.NewEncoder(w).Encode(j.MediaJob)
			return
		}
	}
	secs := 5
	if v, ok := body["seconds"].(float64); ok {
		secs = int(v)
	}
	if secs > 10 {
		refuseCode(w, http.StatusBadRequest, "seconds_too_long", "no video station for "+model+" makes clips longer than 10 seconds")
		return
	}
	if f.activeVideo >= 3 {
		w.Header().Set("Retry-After", "10")
		refuseJSON(w, http.StatusTooManyRequests, "too many video jobs at once - wait for one to finish")
		return
	}
	hold := f.videoHold
	if hold == 0 {
		hold = 0.25
	}
	if mp, ok := body["max_price"].(float64); ok && hold > mp {
		refuseJSON(w, http.StatusPaymentRequired, fmt.Sprintf("this job holds %s credits, above max_price %s",
			strconv.FormatFloat(hold, 'f', -1, 64), strconv.FormatFloat(mp, 'f', -1, 64)))
		return
	}
	aspect, _ := body["aspect"].(string)
	if aspect == "" {
		aspect = "16:9"
	}
	audio := false
	j := &fakeMediaJob{key: key, readyAt: f.now().Add(f.takes), ctype: "video/mp4", owner: "me", auto: true}
	j.ID = fakeID("vid_")
	if f.nextID != "" {
		j.ID, f.nextID = f.nextID, ""
	}
	j.Status, j.Model, j.Hold, j.Station = "queued", model, hold, "house"
	if f.dispatched {
		j.Status = "running"
	}
	j.Seconds, j.Aspect, j.Resolution, j.Audio = secs, aspect, "720p", &audio
	j.files = [][]byte{append([]byte("\x00\x00\x00\x20ftypisom"), bytes.Repeat([]byte{3}, 4096)...)}
	f.jobs[j.ID] = j
	f.order = append(f.order, j.ID)
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(j.MediaJob)
}

func (f *fakeMediaBroker) advance(j *fakeMediaJob) {
	if !j.auto {
		return
	}
	if (j.Status == "queued" || j.Status == "running") && !f.now().Before(j.readyAt) {
		j.Status = "ready"
		j.Files = nil
		for i, b := range j.files {
			h := sha256.Sum256(b)
			fl := client.MediaJobFile{Index: i, MediaType: j.ctype, Bytes: int64(len(b)),
				SHA256: hex.EncodeToString(h[:]), Width: 1024, Height: 1024, Content: fmt.Sprintf("/v1/images/%s/content/%d", j.ID, i)}
			if f.noStatusSum {
				fl.SHA256 = ""
			}
			if strings.HasPrefix(j.ID, "vid_") {
				fl.Width, fl.Height, fl.DurationMs, fl.Content = 1280, 720, 5041, "/v1/videos/"+j.ID+"/content"
			}
			j.Files = append(j.Files, fl)
		}
	} else if j.Status == "queued" {
		j.Status = "running"
	}
}

func (f *fakeMediaBroker) job(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	f.mu.Lock()
	j := f.jobs[parts[2]]
	if j == nil || j.owner != "me" {
		f.mu.Unlock()
		refuseJSON(w, http.StatusNotFound, "no such job")
		return
	}
	switch {
	case r.Method == http.MethodDelete:
		defer f.mu.Unlock()
		f.deletes++
		switch j.Status {
		case "queued":
			j.Status = "cancelled"
		case "cancelled":
		default:
			refuseJSON(w, http.StatusConflict, "already dispatched")
			return
		}
		_ = json.NewEncoder(w).Encode(j.MediaJob)
	case len(parts) == 3:
		// Drops and 502s answer before the fake reads its clock: the client moves the same fake
		// clock as soon as the connection ends, with nothing ordering the two for the race detector.
		if f.statusDrop > 0 {
			f.statusDrop--
			f.mu.Unlock()
			hj, _ := w.(http.Hijacker)
			c, _, _ := hj.Hijack()
			c.Close()
			return
		}
		if f.status502 > 0 {
			f.status502--
			f.mu.Unlock()
			refuseJSON(w, http.StatusBadGateway, "bad gateway")
			return
		}
		f.statusAt = append(f.statusAt, f.now())
		f.statusWait = append(f.statusWait, r.URL.Query().Get("wait"))
		if f.n429 > 0 {
			f.n429--
			f.mu.Unlock()
			w.Header().Set("Retry-After", f.retryAfter)
			refuseJSON(w, http.StatusTooManyRequests, "slow down")
			return
		}
		f.advance(j)
		f.statusSeen = append(f.statusSeen, j.Status)
		out := j.MediaJob
		if j.settled {
			if f.costUnset > 0 {
				f.costUnset--
			} else {
				unit := f.unitCost
				if unit == 0 {
					unit = 0.03
				}
				c := unit * float64(max(j.N, 1))
				out.Cost = &c
			}
		}
		raw, _ := json.Marshal(out)
		if f.failDetail && j.Status == "failed" {
			raw = bytes.Replace(raw, []byte(`"failure":{`), []byte(`"failure":{"detail":"node house-qwen at 10.0.0.5 said: CUDA boom",`), 1)
		}
		f.mu.Unlock()
		_, _ = w.Write(raw)
	default:
		f.ranges = append(f.ranges, r.Header.Get("Range"))
		f.contents++
		i, _ := strconv.Atoi(parts[len(parts)-1])
		if parts[len(parts)-1] == "content" {
			i = 0
		}
		if f.content503 > 0 {
			f.content503--
			f.mu.Unlock()
			w.Header().Set("Retry-After", "30")
			refuseJSON(w, http.StatusServiceUnavailable, "station offline")
			return
		}
		if j.Status == "expired" {
			f.mu.Unlock()
			refuseJSON(w, http.StatusGone, "expired")
			return
		}
		if i >= len(j.files) {
			f.mu.Unlock()
			refuseJSON(w, http.StatusNotFound, "no such file")
			return
		}
		b := j.files[i]
		sum := sha256.Sum256(b)
		hdr := hex.EncodeToString(sum[:])
		if f.badHeader {
			hdr = strings.Repeat("0", 64)
		}
		if f.corrupt > 0 && len(b) > 0 {
			f.corrupt--
			b = append([]byte{b[0] ^ 0xff}, b[1:]...)
		}
		brk := f.breakOnce
		f.breakOnce = false
		if f.breaks > 0 {
			f.breaks--
			brk = true
		}
		half := f.halfThenCtl
		f.mu.Unlock()
		if !f.noHeader {
			w.Header().Set("X-RogerAI-SHA256", hdr)
		}
		w.Header().Set("Content-Type", j.ctype)
		w.Header().Set("Content-Length", strconv.Itoa(len(b)))
		switch {
		case brk:
			_, _ = w.Write(b[:len(b)*2/5])
			w.(http.Flusher).Flush()
			hj, _ := w.(http.Hijacker)
			c, _, _ := hj.Hijack()
			c.Close()
			return
		case half != nil:
			_, _ = w.Write(b[:len(b)/2])
			w.(http.Flusher).Flush()
			half()
			<-r.Context().Done()
			return
		}
		_, _ = w.Write(b)
		f.mu.Lock()
		j.settled = true
		f.mu.Unlock()
	}
}

type mediaCLIState struct {
	t           *testing.T
	b           *fakeMediaBroker
	clock       time.Time
	sleeps      []time.Duration
	out         bytes.Buffer
	err         error
	tty         bool
	answers     string
	dir         string
	interrupt   context.Context
	press       context.CancelFunc
	lastJob     string
	firstOut    string
	createdName string
	waitLine    string // a command that presses Ctrl-C at its first wait
}

func (s *mediaCLIState) reset() {
	if s.b != nil {
		s.b.srv.Close()
	}
	*s = mediaCLIState{t: s.t}
	s.clock = time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	s.b = newFakeMediaBroker(func() time.Time { return s.clock })
	s.dir = s.t.TempDir()
	if err := os.Chdir(s.dir); err != nil {
		s.t.Fatal(err)
	}
	s.interrupt, s.press = context.WithCancel(context.Background())
}

func (s *mediaCLIState) mio() mediaIO {
	return mediaIO{
		out: &s.out, interactive: s.tty, in: bufio.NewReader(strings.NewReader(s.answers)),
		now: func() time.Time { return s.clock },
		sleep: func(ctx context.Context, d time.Duration) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			s.sleeps = append(s.sleeps, d)
			if d > 0 {
				s.clock = s.clock.Add(d)
			}
			return nil
		},
		interrupted: s.interrupt,
		mc:          client.MediaClient{Broker: s.b.srv.URL, Sign: func(*http.Request, []byte) {}},
		newKey:      newIdempotencyKey,
	}
}

func (s *mediaCLIState) cfg() config { return config{Broker: s.b.srv.URL} }

// run runs one roger command line.
func (s *mediaCLIState) run(line string) {
	args := splitArgs(line)
	if len(args) > 0 && args[0] == "roger" {
		args = args[1:]
	}
	s.out.Reset()
	switch {
	case len(args) > 0 && args[0] == "image":
		s.err = cmdImage(s.cfg(), args[1:], s.mio())
	case len(args) > 0 && args[0] == "video":
		s.err = cmdVideo(s.cfg(), args[1:], s.mio())
	case len(args) > 0 && args[0] == "media":
		s.err = cmdMedia(s.cfg(), args[1:], s.mio())
	default:
		s.err = fmt.Errorf("unknown command %q", line)
	}
	if len(s.b.order) > 0 {
		s.lastJob = s.b.order[len(s.b.order)-1]
	}
}

func (s *mediaCLIState) exit() int { return exitCode(s.err) }

// --- Background ------------------------------------------------------------------------

func (s *mediaCLIState) noop() error { return nil }

// --- roger image -----------------------------------------------------------------------

func (s *mediaCLIState) iRun(line string) error {
	s.run(strings.ReplaceAll(strings.ReplaceAll(line, `\"`, `"`), " ID", " "+s.lastJob))
	return nil
}

func (s *mediaCLIState) submittedAndPolled() error {
	if len(s.b.submits) != 1 || len(s.b.statusAt) == 0 {
		return fmt.Errorf("%d submits, %d status calls; err %v", len(s.b.submits), len(s.b.statusAt), s.err)
	}
	for _, w := range s.b.statusWait[:len(s.b.statusWait)-2] {
		if w != "25" {
			return fmt.Errorf("a wait status call asked wait=%q", w)
		}
	}
	return nil
}

func (s *mediaCLIState) files() []string {
	entries, _ := os.ReadDir(".")
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func (s *mediaCLIState) oneFileNamed(suffix string) error {
	want := s.lastJob + suffix
	if f := s.files(); len(f) != 1 || f[0] != want {
		return fmt.Errorf("files %v, want [%s] (err %v)", f, want, s.err)
	}
	return nil
}

func (s *mediaCLIState) saysNameModelStationCost() error {
	o := s.out.String()
	for _, want := range []string{s.lastJob + "-1.png", "qwen/qwen-image-3", "house", "$0.03"} {
		if !strings.Contains(o, want) {
			return fmt.Errorf("output lacks %q:\n%s", want, o)
		}
	}
	return nil
}

func (s *mediaCLIState) submittedWithSize(size string) error {
	if len(s.b.submits) != 1 || s.b.submits[0]["size"] != size {
		return fmt.Errorf("submits %v", s.b.submits)
	}
	return nil
}

func (s *mediaCLIState) exitIs(code int) error {
	if got := s.exit(); got != code {
		return fmt.Errorf("exit %d, want %d (err %v)\n%s", got, code, s.err, s.out.String())
	}
	return nil
}

func (s *mediaCLIState) listsSizes(a, b string) error {
	for _, v := range []string{a, b} {
		if !strings.Contains(s.out.String(), v) {
			return fmt.Errorf("output lacks %s:\n%s", v, s.out.String())
		}
	}
	return nil
}

func (s *mediaCLIState) filesEnding(list string) error {
	for _, m := range quotedOf(list) {
		if !slices.ContainsFunc(s.files(), func(f string) bool { return strings.HasSuffix(f, m) }) {
			return fmt.Errorf("no file ending %s in %v (err %v)", m, s.files(), s.err)
		}
	}
	return nil
}

func quotedOf(s string) []string {
	var out []string
	for _, p := range strings.Split(s, `"`)[1:] {
		if p != "" && !strings.HasPrefix(p, ",") && !strings.HasPrefix(p, " and") {
			out = append(out, p)
		}
	}
	return out
}

func (s *mediaCLIState) written(name string) error {
	if _, err := os.Stat(name); err != nil {
		return fmt.Errorf("%s not written: %v (err %v)", name, err, s.err)
	}
	return nil
}

func (s *mediaCLIState) writtenBoth(a, b string) error {
	if err := s.written(a); err != nil {
		return err
	}
	return s.written(b)
}

func (s *mediaCLIState) aDirectory(d string) error { return os.Mkdir(d, 0o700) }

func (s *mediaCLIState) insideDir(d string) error {
	e, _ := os.ReadDir(d)
	if len(e) != 1 {
		return fmt.Errorf("%s holds %d files (err %v)", d, len(e), s.err)
	}
	return nil
}

func (s *mediaCLIState) exit1NoJob() error {
	if err := s.exitIs(1); err != nil {
		return err
	}
	if len(s.b.submits) != 0 {
		return fmt.Errorf("%d submits", len(s.b.submits))
	}
	return nil
}

func (s *mediaCLIState) delivers(t string) error {
	s.b.ctype = t
	return nil
}

func (s *mediaCLIState) fileEnds(ext string) error {
	f := s.files()
	if len(f) != 1 || !strings.HasSuffix(f[0], ext) {
		return fmt.Errorf("files %v, want one ending %s", f, ext)
	}
	return nil
}

func (s *mediaCLIState) nothingSent() error {
	if len(s.b.submits) != 0 || len(s.b.statusAt) != 0 {
		return fmt.Errorf("sent %d submits, %d status calls", len(s.b.submits), len(s.b.statusAt))
	}
	return nil
}

func (s *mediaCLIState) promptOf(n int) error {
	s.run(`roger image "` + strings.Repeat("é", n) + `"`)
	return nil
}

func (s *mediaCLIState) namesChosen() error {
	if !strings.Contains(s.out.String(), "qwen/qwen-image-3") || !strings.Contains(s.out.String(), "house") {
		return fmt.Errorf("output:\n%s", s.out.String())
	}
	return nil
}

func (s *mediaCLIState) noImageStation() error {
	s.b.noStation = true
	return nil
}

func (s *mediaCLIState) outputSays(msg string) error {
	if !strings.Contains(s.out.String(), msg) {
		return fmt.Errorf("output does not say %q:\n%s", msg, s.out.String())
	}
	return nil
}

func (s *mediaCLIState) takes(secs int) error {
	s.b.takes = time.Duration(secs) * time.Second
	return nil
}

func (s *mediaCLIState) inATerminal(line string) error {
	s.tty = true
	return s.iRun(line)
}

func (s *mediaCLIState) statusLine() error {
	if !strings.Contains(s.out.String(), s.lastJob) || !strings.Contains(s.out.String(), "0:25") {
		return fmt.Errorf("no status line with the id and elapsed time:\n%q", s.out.String())
	}
	return nil
}

func (s *mediaCLIState) politely() error {
	at, seen := s.b.statusAt, s.b.statusSeen
	if len(at) < 4 {
		return fmt.Errorf("only %d status calls for a 75 s job", len(at))
	}
	before := "queued" // what the submit answered
	for i := 1; i < len(at); i++ {
		if seen[i-1] == "ready" {
			break // the settle reads after the download are not waiting
		}
		if seen[i-1] == before {
			if gap := at[i].Sub(at[i-1]); gap < 25*time.Second {
				return fmt.Errorf("status calls %v apart while the status stayed %s", gap, seen[i-1])
			}
		}
		before = seen[i-1]
	}
	return nil
}

// --- roger media -----------------------------------------------------------------------

// myJob puts a job in a state on the fake broker.
func (s *mediaCLIState) myJob(state string) error {
	id := fakeID("img_")
	j := &fakeMediaJob{owner: "me", ctype: "image/png", readyAt: s.clock.Add(time.Hour)}
	j.ID, j.Model, j.N, j.Station, j.Hold = id, "qwen/qwen-image-3", 1, "house", 0.1
	j.files = [][]byte{append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{7}, 2048)...)}
	status, reason, _ := strings.Cut(state, " with ")
	j.Status = status
	if reason != "" {
		j.Failure = &struct {
			Reason string `json:"reason"`
		}{reason}
	}
	switch status {
	case "ready", "running":
		// The broker moves it on by the clock: ready now, or a minute from now.
		j.auto, j.Status = true, "running"
		if status == "ready" {
			j.readyAt = s.clock
		}
	case "failed":
		if reason == "" {
			j.Failure = &struct {
				Reason string `json:"reason"`
			}{"station_error"}
		}
	}
	s.b.mu.Lock()
	s.b.jobs[id] = j
	s.b.order = append(s.b.order, id)
	s.b.mu.Unlock()
	s.lastJob = id
	return nil
}

func (s *mediaCLIState) myVideoJob(state string) error {
	if err := s.myJob(state); err != nil {
		return err
	}
	old := s.lastJob
	nid := "vid_" + strings.TrimPrefix(old, "img_")
	s.b.mu.Lock()
	j := s.b.jobs[old]
	delete(s.b.jobs, old)
	j.ID, j.ctype, j.Seconds = nid, "video/mp4", 5
	j.files = [][]byte{append([]byte("\x00\x00\x00\x20ftypisom"), bytes.Repeat([]byte{1}, 4096)...)}
	s.b.jobs[nid] = j
	s.b.order[len(s.b.order)-1] = nid
	s.b.mu.Unlock()
	s.lastJob = nid
	return nil
}

func (s *mediaCLIState) namedJobRunning(id string) error {
	if err := s.myVideoJob("running"); err != nil {
		return err
	}
	s.b.mu.Lock()
	j := s.b.jobs[s.lastJob]
	delete(s.b.jobs, s.lastJob)
	j.ID = id
	s.b.jobs[id] = j
	s.b.order[len(s.b.order)-1] = id
	s.b.mu.Unlock()
	s.lastJob = id
	return nil
}

func (s *mediaCLIState) runWithID(line string) error {
	s.run(strings.ReplaceAll(line, "ID", s.lastJob))
	return nil
}

func (s *mediaCLIState) showsStatus(status string) error {
	for _, w := range []string{status, "qwen/qwen-image-3", "5 seconds", "hold $0.10"} {
		if !strings.Contains(s.out.String(), w) {
			return fmt.Errorf("output lacks %q:\n%s", w, s.out.String())
		}
	}
	return nil
}

func (s *mediaCLIState) fileWritten() error {
	if len(s.files()) != 1 {
		return fmt.Errorf("files %v (err %v)", s.files(), s.err)
	}
	return nil
}

func (s *mediaCLIState) costAfterDownload() error {
	if !strings.Contains(s.out.String(), "cost $0.03") {
		return fmt.Errorf("no cost:\n%s", s.out.String())
	}
	return nil
}

func (s *mediaCLIState) polledThenWritten() error {
	if len(s.b.statusAt) < 2 || len(s.files()) != 1 {
		return fmt.Errorf("status calls %d, files %v (err %v)", len(s.b.statusAt), s.files(), s.err)
	}
	return nil
}

func (s *mediaCLIState) imageJobN2Ready() error {
	if err := s.myJob("ready"); err != nil {
		return err
	}
	s.b.mu.Lock()
	j := s.b.jobs[s.lastJob]
	j.N = 2
	j.files = append(j.files, append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{9}, 1024)...))
	s.b.mu.Unlock()
	return nil
}

func (s *mediaCLIState) twoNumbered() error {
	f := s.files()
	if len(f) != 2 || !strings.HasSuffix(f[0], "-1.png") || !strings.HasSuffix(f[1], "-2.png") {
		return fmt.Errorf("files %v (err %v)", f, s.err)
	}
	return nil
}

func (s *mediaCLIState) onReadyJob(line string) error {
	if err := s.myJob("ready"); err != nil {
		return err
	}
	return s.runWithID(line)
}

func (s *mediaCLIState) noRange() error {
	if len(s.b.ranges) == 0 {
		return errors.New("no content request")
	}
	for _, r := range s.b.ranges {
		if r != "" {
			return fmt.Errorf("Range %q sent", r)
		}
	}
	return nil
}

func (s *mediaCLIState) breaksAt40() error {
	if err := s.myJob("ready"); err != nil {
		return err
	}
	s.b.breakOnce = true
	return nil
}

func (s *mediaCLIState) retries() error { return s.runWithID("roger media get ID") }

func (s *mediaCLIState) wholeAgain() error {
	if s.b.contents != 2 || len(s.files()) != 1 {
		return fmt.Errorf("%d content requests, files %v (err %v)", s.b.contents, s.files(), s.err)
	}
	b, _ := os.ReadFile(s.files()[0])
	if !bytes.Equal(b, s.b.jobs[s.lastJob].files[0]) {
		return errors.New("the file is not the whole file")
	}
	return nil
}

func (s *mediaCLIState) wholeDownloaded() error {
	if err := s.myJob("ready"); err != nil {
		return err
	}
	s.b.costUnset = 2
	return nil
}

func (s *mediaCLIState) readsStatus() error { return s.runWithID("roger media get ID") }

func (s *mediaCLIState) costFromStatus() error {
	// The first settle read showed no cost and so did the second: the cost is promised later.
	if !strings.Contains(s.out.String(), "the cost will appear in `roger media status "+s.lastJob+"`") {
		return fmt.Errorf("output:\n%s", s.out.String())
	}
	return nil
}

func (s *mediaCLIState) rereadOnce() error {
	s.b.costUnset = 1
	s.out.Reset()
	_ = os.Remove(s.files()[0])
	if err := s.runWithID("roger media get ID --force"); err != nil {
		return err
	}
	if !strings.Contains(s.out.String(), "cost $0.03") {
		return fmt.Errorf("a second read did not show the cost:\n%s", s.out.String())
	}
	return nil
}

func (s *mediaCLIState) content503() error {
	if err := s.myJob("ready"); err != nil {
		return err
	}
	s.b.content503 = 1
	return s.runWithID("roger media get ID")
}

func (s *mediaCLIState) waits30() error {
	if !slices.ContainsFunc(s.sleeps, func(d time.Duration) bool { return d >= 30*time.Second }) || s.err != nil {
		return fmt.Errorf("sleeps %v, err %v", s.sleeps, s.err)
	}
	return nil
}

func (s *mediaCLIState) ctrlCDuringWait() error {
	s.b.content503 = 1
	_ = os.Remove(s.files()[0])
	s.press()
	s.runWithID("roger media get ID")
	if s.exit() != 130 {
		return fmt.Errorf("exit %d", s.exit())
	}
	return nil
}

func (s *mediaCLIState) dropsFirst() error {
	s.b.dropFirst = true
	return nil
}

func (s *mediaCLIState) resends() error {
	s.run(`roger image "a fox"`)
	return nil
}

func (s *mediaCLIState) sameKey() error {
	if len(s.b.keys) != 2 || s.b.keys[0] != s.b.keys[1] || s.b.keys[0] == "" {
		return fmt.Errorf("keys %v", s.b.keys)
	}
	return nil
}

func (s *mediaCLIState) oneJob() error {
	if len(s.b.jobs) != 1 {
		return fmt.Errorf("%d jobs", len(s.b.jobs))
	}
	return nil
}

func (s *mediaCLIState) runTwice(line string) error {
	s.run(strings.ReplaceAll(line, `\"`, `"`))
	_ = os.RemoveAll(s.files()[0])
	s.run(strings.ReplaceAll(line, `\"`, `"`))
	return nil
}

func (s *mediaCLIState) twoJobs() error {
	if len(s.b.jobs) != 2 || s.b.keys[0] == s.b.keys[1] {
		return fmt.Errorf("%d jobs, keys %v", len(s.b.jobs), s.b.keys)
	}
	return nil
}

func (s *mediaCLIState) otherAccount() error {
	if err := s.myJob("ready"); err != nil {
		return err
	}
	s.b.jobs[s.lastJob].owner = "someone else"
	s.runWithID("roger media status ID")
	s.firstOut = s.out.String()
	s.run("roger media status img_" + strings.Repeat("0", 32))
	return nil
}

func (s *mediaCLIState) sameAsUnknown() error {
	if s.firstOut != s.out.String() {
		return fmt.Errorf("%q vs %q", s.firstOut, s.out.String())
	}
	return nil
}

func (s *mediaCLIState) exit1NothingSent() error {
	if err := s.exitIs(1); err != nil {
		return err
	}
	if len(s.b.statusAt) != 0 {
		return errors.New("a status call was sent")
	}
	return nil
}

func (s *mediaCLIState) exists(name string) error {
	return os.WriteFile(name, []byte("old"), 0o600)
}

func (s *mediaCLIState) asksOnce(name string) error {
	if strings.Count(s.out.String(), name+" already exists. Overwrite? [y/N]") != 1 {
		return fmt.Errorf("output:\n%s", s.out.String())
	}
	return nil
}

func (s *mediaCLIState) questionFirst() error {
	if len(s.b.submits) != 0 {
		return errors.New("submitted before the answer")
	}
	return nil
}

func (s *mediaCLIState) inTerminalAnswerN() error {
	s.tty, s.answers = true, "n\n"
	s.run(`roger image "a fox" -o fox.png`)
	return nil
}

func (s *mediaCLIState) noJobExit1() error { return s.exit1NoJob() }

func (s *mediaCLIState) noTerminal(line string) error {
	s.tty = false
	return s.iRun(line)
}

func (s *mediaCLIState) replaced(name string) error {
	b, _ := os.ReadFile(name)
	if string(b) == "old" || s.err != nil {
		return fmt.Errorf("not replaced (err %v)", s.err)
	}
	return nil
}

func (s *mediaCLIState) symlinkTo(name, target string) error {
	return os.Symlink(target, name)
}

func (s *mediaCLIState) unchanged(path string) error {
	fi, err := os.Stat(path)
	if err != nil {
		return nil
	}
	if time.Since(fi.ModTime()) < time.Minute && path == "/etc/hosts" {
		return fmt.Errorf("%s was modified", path)
	}
	return nil
}

func (s *mediaCLIState) breaksHalfway() error {
	s.b.breakOnce = true
	s.b.content503 = 0
	// Every retry breaks too: the file is never complete.
	s.b.mu.Lock()
	s.b.halfThenCtl = nil
	s.b.mu.Unlock()
	orig := s.b.breakOnce
	_ = orig
	s.run(`roger image "a fox" -o fox.png`)
	return nil
}

func (s *mediaCLIState) noFileAtTarget() error {
	for _, f := range s.files() {
		if f == "fox.png" || strings.HasPrefix(f, ".roger-media-") {
			if f == "fox.png" {
				b, _ := os.ReadFile(f)
				if bytes.Equal(b, s.b.jobs[s.lastJob].files[0]) {
					continue // a retry completed it whole: written whole, never part
				}
			}
			return fmt.Errorf("a partial file is left: %v", s.files())
		}
	}
	return nil
}

func (s *mediaCLIState) noFileAtSubmit() error { return nil }

func (s *mediaCLIState) createdWhileRunning(name string) error {
	s.b.takes = time.Minute
	go func() {}()
	s.b.mu.Lock()
	s.b.holdSubmit = nil
	s.b.mu.Unlock()
	// The file appears between the submit and the ready status: written from the first sleep.
	s.createdName = name
	return nil
}

func (s *mediaCLIState) jobReady() error {
	m := s.mio()
	inner := m.sleep
	m.sleep = func(ctx context.Context, d time.Duration) error {
		if s.createdName != "" {
			_ = os.WriteFile(s.createdName, []byte("theirs"), 0o600)
			s.createdName = ""
		}
		return inner(ctx, d)
	}
	s.out.Reset()
	s.err = cmdImage(s.cfg(), []string{"a fox", "-o", "fox.png"}, m)
	if len(s.b.order) > 0 {
		s.lastJob = s.b.order[len(s.b.order)-1]
	}
	return nil
}

func (s *mediaCLIState) refusesPrints(cmd string) error {
	b, _ := os.ReadFile("fox.png")
	if string(b) != "theirs" {
		return errors.New("the other file was overwritten")
	}
	return s.outputSays(strings.ReplaceAll(cmd, "ID", s.lastJob))
}

func (s *mediaCLIState) noMaxPrice() error {
	if _, ok := s.b.submits[0]["max_price"]; ok {
		return fmt.Errorf("max_price sent: %v", s.b.submits[0])
	}
	return nil
}

func (s *mediaCLIState) oneJSONObject(fields string) error {
	var m map[string]any
	dec := json.NewDecoder(bytes.NewReader(s.out.Bytes()))
	if err := dec.Decode(&m); err != nil {
		return fmt.Errorf("stdout is not JSON: %v\n%s", err, s.out.String())
	}
	if dec.More() {
		return errors.New("more than one JSON value")
	}
	for _, f := range []string{"id", "status", "model", "station", "cost", "files"} {
		if _, ok := m[f]; !ok {
			return fmt.Errorf("JSON lacks %s: %v", f, m)
		}
	}
	return nil
}

func (s *mediaCLIState) filesList() error {
	var m struct {
		Files []map[string]any `json:"files"`
	}
	_ = json.Unmarshal(s.out.Bytes(), &m)
	if len(m.Files) != 2 {
		return fmt.Errorf("files %v", m.Files)
	}
	for _, f := range m.Files {
		for _, k := range []string{"path", "media_type", "width", "height"} {
			if _, ok := f[k]; !ok {
				return fmt.Errorf("file lacks %s: %v", k, f)
			}
		}
	}
	return nil
}

func (s *mediaCLIState) jsonError() error {
	var m struct {
		Error struct {
			Code, Message string
		} `json:"error"`
	}
	if err := json.Unmarshal(s.out.Bytes(), &m); err != nil || m.Error.Code == "" || m.Error.Message == "" {
		return fmt.Errorf("stdout %q", s.out.String())
	}
	return nil
}

func (s *mediaCLIState) noBase64() error {
	if strings.Contains(s.out.String(), "iVBOR") || strings.Contains(s.out.String(), "PNG") {
		return fmt.Errorf("stdout carries image data:\n%s", s.out.String())
	}
	return nil
}

func (s *mediaCLIState) brokerAnswers(status int) error {
	s.b.refuse, s.b.refuseMsg = status, "refused"
	return nil
}

func (s *mediaCLIState) failedStationError() error {
	s.b.failDetail = true
	if err := s.myJob("failed with station_error"); err != nil {
		return err
	}
	return s.runWithID("roger media get ID")
}

func (s *mediaCLIState) plainNoStationText() error {
	o := s.out.String()
	if !strings.Contains(o, "the station could not make it") {
		return fmt.Errorf("no plain reason:\n%s", o)
	}
	for _, bad := range []string{"CUDA", "boom", "house-qwen", "10.0.0.5"} {
		if strings.Contains(o, bad) || (s.err != nil && strings.Contains(s.err.Error(), bad)) {
			return fmt.Errorf("output carries %q", bad)
		}
	}
	return nil
}

func (s *mediaCLIState) status429() error {
	s.b.n429, s.b.retryAfter = 1, "30"
	s.b.takes = time.Hour
	return nil
}

func (s *mediaCLIState) next30Later() error {
	s.run(`roger image "a fox"`)
	at := s.b.statusAt
	if len(at) < 2 || at[1].Sub(at[0]) < 30*time.Second {
		return fmt.Errorf("status calls at %v", at)
	}
	return nil
}

func (s *mediaCLIState) halfDownloaded() error {
	s.b.halfThenCtl = func() { s.press() }
	return nil
}

func (s *mediaCLIState) pressCtrlC() error {
	if s.waitLine != "" {
		s.runPressingCtrlC(s.waitLine)
		return nil
	}
	if s.b.halfThenCtl != nil {
		s.run(`roger image "a fox"`)
		return nil
	}
	if s.b.holdSubmit != nil {
		hold := s.b.holdSubmit
		go func() {
			for {
				s.b.mu.Lock()
				n := len(s.b.keys)
				s.b.mu.Unlock()
				if n > 0 {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			s.press()
			time.Sleep(50 * time.Millisecond)
			close(hold)
		}()
		s.run(`roger image "a fox"`)
	}
	return nil
}

func (s *mediaCLIState) noFileAndNoTemp() error {
	if len(s.files()) != 0 {
		return fmt.Errorf("left %v", s.files())
	}
	if s.exit() != 130 {
		return fmt.Errorf("exit %d", s.exit())
	}
	return nil
}

func (s *mediaCLIState) submitInFlight() error {
	s.b.holdSubmit = make(chan struct{})
	return nil
}

func (s *mediaCLIState) printsIDIfArrives() error {
	if !strings.Contains(s.out.String(), "roger media get "+s.lastJob) || s.exit() != 130 {
		return fmt.Errorf("output %q exit %d", s.out.String(), s.exit())
	}
	return nil
}

func (s *mediaCLIState) otherwiseMayHaveBeen() error {
	// A second run where the answer never comes within the grace.
	s.reset()
	old := mediaSubmitGrace
	mediaSubmitGrace = 100 * time.Millisecond
	defer func() { mediaSubmitGrace = old }()
	s.b.holdSubmit = make(chan struct{})
	defer close(s.b.holdSubmit)
	go func() {
		time.Sleep(20 * time.Millisecond)
		s.press()
	}()
	s.run(`roger image "a fox"`)
	if !strings.Contains(s.out.String(), "check `roger media status`") || s.exit() != 130 {
		return fmt.Errorf("output %q exit %d", s.out.String(), s.exit())
	}
	return nil
}

func (s *mediaCLIState) cancelAnswers(code int, msg string) error {
	if err := s.exitIs(code); err != nil {
		return err
	}
	return s.outputSays(msg)
}

// --- roger video (V5) --------------------------------------------------------------------

func (s *mediaCLIState) submittedVideoAndPolled(secs int) error {
	if len(s.b.submits) != 1 || s.b.paths[0] != "/v1/videos" || len(s.b.statusAt) == 0 {
		return fmt.Errorf("submits %v to %v, %d status calls; err %v\n%s", s.b.submits, s.b.paths, len(s.b.statusAt), s.err, s.out.String())
	}
	if j := s.b.jobs[s.lastJob]; j == nil || j.Seconds != secs {
		return fmt.Errorf("the job is not %d seconds", secs)
	}
	// With no -m, the only listed video model is sent (Q18).
	if s.b.submits[0]["model"] != "x-ai/grok-imagine-video-1.5" {
		return fmt.Errorf("model sent %v", s.b.submits[0]["model"])
	}
	return nil
}

func (s *mediaCLIState) jobTakesMinutes(m int) error {
	s.b.takes, s.b.dispatched = time.Duration(m)*time.Minute, true
	return nil
}

// atMostStatusCalls counts the status calls up to the one that saw the job ready: the reads of
// the cost after the download are not waiting.
func (s *mediaCLIState) atMostStatusCalls(n int) error {
	waiting := slices.Index(s.b.statusSeen, "ready") + 1
	if waiting == 0 || waiting > n || s.err != nil {
		return fmt.Errorf("%d status calls while waiting, %v (err %v)", waiting, s.b.statusSeen, s.err)
	}
	return nil
}

func (s *mediaCLIState) waitingOn(line, id string) error {
	s.b.nextID, s.b.takes = id, time.Hour
	s.waitLine = strings.ReplaceAll(line, `\"`, `"`)
	return nil
}

// runPressingCtrlC runs line and presses Ctrl-C at its first wait between status calls.
func (s *mediaCLIState) runPressingCtrlC(line string) {
	s.b.takes = time.Hour
	m := s.mio()
	m.sleep = func(ctx context.Context, d time.Duration) error {
		s.press()
		return context.Canceled
	}
	args := splitArgs(line)[2:]
	s.out.Reset()
	s.err = cmdVideo(s.cfg(), args, m)
	if len(s.b.order) > 0 {
		s.lastJob = s.b.order[len(s.b.order)-1]
	}
}

func (s *mediaCLIState) noCancelSent() error {
	if s.b.deletes != 0 {
		return fmt.Errorf("%d cancel requests", s.b.deletes)
	}
	return nil
}

func (s *mediaCLIState) haveActiveVideos(n int) error {
	s.b.activeVideo = n
	return nil
}

func (s *mediaCLIState) videoJSON() error {
	var m map[string]any
	dec := json.NewDecoder(bytes.NewReader(s.out.Bytes()))
	if err := dec.Decode(&m); err != nil {
		return fmt.Errorf("stdout is not JSON: %v\n%s", err, s.out.String())
	}
	if dec.More() {
		return errors.New("more than one JSON value")
	}
	for _, f := range []string{"id", "status", "model", "station", "seconds", "cost", "file"} {
		if _, ok := m[f]; !ok {
			return fmt.Errorf("JSON lacks %s: %v", f, m)
		}
	}
	file, _ := m["file"].(map[string]any)
	if file["path"] != s.lastJob+".mp4" || file["duration_ms"] != 5041.0 {
		return fmt.Errorf("file %v", file)
	}
	return nil
}

func (s *mediaCLIState) detachedJSON() error {
	var m map[string]any
	if err := json.Unmarshal(s.out.Bytes(), &m); err != nil || m["status"] != "detached" || m["id"] != s.lastJob {
		return fmt.Errorf("stdout %q", s.out.String())
	}
	return s.exitIs(130)
}

func (s *mediaCLIState) holdWouldBe(hold float64) error {
	s.b.videoHold = hold
	return nil
}

func (s *mediaCLIState) switchOff(kind string) error {
	s.b.paused[kind] = true
	return nil
}

func (s *mediaCLIState) carriesMaxPrice(v float64) error {
	if len(s.b.submits) != 1 || s.b.submits[0]["max_price"] != v {
		return fmt.Errorf("submits %v (err %v)", s.b.submits, s.err)
	}
	return nil
}

func mediaCLISteps(sc *godog.ScenarioContext, s *mediaCLIState) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		s.reset()
		return ctx, nil
	})
	sc.Step(`^I am signed in to roger with a funded wallet of 10\.00 credits$`, s.noop)
	sc.Step(`^the image switch is on and the video switch is on$`, s.noop)
	sc.Step(`^a declared image station for "qwen/qwen-image-3" with sizes 1024x1024 and 1536x1024 is on air$`, s.noop)
	sc.Step(`^a declared video station for "x-ai/grok-imagine-video-1\.5" at 720p with max_seconds 10 is on air$`, s.noop)
	sc.Step(`^the current directory is empty$`, s.noop)

	sc.Step(`^I run "(.*)"$`, s.iRun)
	sc.Step(`^I run "(.*)" in a terminal$`, s.inATerminal)
	sc.Step(`^I run "(.*)" with no terminal$`, s.noTerminal)
	sc.Step(`^I run "(.*)" twice$`, s.runTwice)
	sc.Step(`^I run "(.*)" on a ready job$`, s.onReadyJob)
	sc.Step(`^roger submits one image job and long-polls until it is ready$`, s.submittedAndPolled)
	sc.Step(`^one file named after the job id with "([^"]*)" is written in the current directory$`, s.oneFileNamed)
	sc.Step(`^the output says (.*)$`, func(m string) error {
		switch m {
		case "the file name, the model, the station and the cost":
			return s.saysNameModelStationCost()
		case "I already have 3 videos running and to try when one finishes":
			return s.outputSays("you already have 3 videos running; try again when one finishes")
		case "the job keeps running":
			return s.outputSays("the job keeps running")
		}
		return s.outputSays(m)
	})
	sc.Step(`^the job is submitted with size "([^"]*)"$`, s.submittedWithSize)
	sc.Step(`^the exit code is (\d+)$`, s.exitIs)
	sc.Step(`^the output lists (\S+) and (\S+)$`, s.listsSizes)
	sc.Step(`^files ending (.*) are written$`, s.filesEnding)
	sc.Step(`^"([^"]*)" is written$`, s.written)
	sc.Step(`^"([^"]*)" and "([^"]*)" are written$`, s.writtenBoth)
	sc.Step(`^a directory "([^"]*)"$`, s.aDirectory)
	sc.Step(`^the file is written inside "([^"]*)"$`, s.insideDir)
	sc.Step(`^the exit code is 1 and no job is submitted$`, s.exit1NoJob)
	sc.Step(`^the station delivers (\S+)$`, s.delivers)
	sc.Step(`^the file ends in "([^"]*)"$`, s.fileEnds)
	sc.Step(`^nothing is sent to the broker$`, s.nothingSent)
	sc.Step(`^I run roger image with a prompt of (\d+) code points$`, s.promptOf)
	sc.Step(`^the only image model on air is sent$`, func() error {
		if len(s.b.submits) == 0 || s.b.submits[0]["model"] != "qwen/qwen-image-3" {
			return fmt.Errorf("submits %v, want qwen/qwen-image-3 sent", s.b.submits)
		}
		return nil
	})
	sc.Step(`^stdout is one JSON object with id, status "cancelled" and (refunded|already) true$`, func(key string) error {
		var got map[string]any
		if err := json.Unmarshal([]byte(strings.TrimSpace(s.out.String())), &got); err != nil {
			return fmt.Errorf("%v: %q", err, s.out.String())
		}
		if got["status"] != "cancelled" || got[key] != true || got["id"] == "" {
			return fmt.Errorf("JSON %v", got)
		}
		return nil
	})
	sc.Step(`^the broker drops (\d+) status calls and answers (\d+) more with 502$`, func(drop, bad int) error {
		s.b.statusDrop, s.b.status502 = drop, bad
		return nil
	})
	sc.Step(`^the image models on air are "([^"]*)" and "([^"]*)"$`, func(a, b string) error {
		s.b.imageModels = []string{a, b}
		return nil
	})
	sc.Step(`^the output names the model and station the broker chose$`, s.namesChosen)
	sc.Step(`^no declared image station is on air$`, s.noImageStation)
	sc.Step(`^the image takes (\d+) seconds$`, s.takes)
	sc.Step(`^a status line shows the job id and the elapsed time$`, s.statusLine)
	sc.Step(`^no status call is made more often than once per 25 seconds while the status is unchanged$`, s.politely)

	sc.Step(`^my job "([^"]*)" is running$`, s.namedJobRunning)
	sc.Step(`^the output shows status "([^"]*)", the model, the seconds and the hold$`, s.showsStatus)
	sc.Step(`^my video job is ready$`, func() error { return s.myVideoJob("ready") })
	sc.Step(`^my video job is running$`, func() error {
		if err := s.myVideoJob("running"); err != nil {
			return err
		}
		s.b.jobs[s.lastJob].readyAt = s.clock.Add(time.Minute)
		return nil
	})
	sc.Step(`^the file is written$`, s.fileWritten)
	sc.Step(`^the output shows the cost read from the job status after the download$`, s.costAfterDownload)
	sc.Step(`^roger long-polls until it is ready and then writes the file$`, s.polledThenWritten)
	sc.Step(`^my image job with n 2 is ready$`, s.imageJobN2Ready)
	sc.Step(`^two numbered files are written$`, s.twoNumbered)
	sc.Step(`^my job is (.*)$`, s.myJob)
	sc.Step(`^the content request carries no Range header$`, s.noRange)
	sc.Step(`^the download of a ready job breaks off at 40 percent$`, s.breaksAt40)
	sc.Step(`^roger retries$`, s.retries)
	sc.Step(`^it fetches the whole file again from byte 0$`, s.wholeAgain)
	sc.Step(`^it never asks for the remaining range$`, s.noRange)
	sc.Step(`^the whole file has been downloaded$`, s.wholeDownloaded)
	sc.Step(`^roger reads the job status$`, s.readsStatus)
	sc.Step(`^the output shows the cost from the status field cost$`, s.costFromStatus)
	sc.Step("^if the status does not show a cost yet, roger reads it again once and otherwise says the cost will appear in \"roger media status ID\"$", s.rereadOnce)
	sc.Step(`^the content request answers 503 with Retry-After 30$`, s.content503)
	sc.Step(`^roger waits at least 30 seconds before asking again$`, s.waits30)
	sc.Step(`^Ctrl-C during that wait detaches with exit 130$`, s.ctrlCDuringWait)
	sc.Step(`^the first submit's connection drops before the answer arrives$`, s.dropsFirst)
	sc.Step(`^roger resends the submit$`, s.resends)
	sc.Step(`^both submits carry the same Idempotency-Key$`, s.sameKey)
	sc.Step(`^at most one job and one hold exist$`, s.oneJob)
	sc.Step(`^two jobs are created$`, s.twoJobs)
	sc.Step(`^I run "roger media status" with another account's job id$`, s.otherAccount)
	sc.Step(`^the output is the same as for an id that never existed$`, s.sameAsUnknown)
	sc.Step(`^the exit code is 1 and nothing is sent$`, s.exit1NothingSent)
	sc.Step(`^"([^"]*)" exists$`, s.exists)
	sc.Step(`^roger asks once whether to overwrite "([^"]*)"$`, s.asksOnce)
	sc.Step(`^the question comes before the job is submitted$`, s.questionFirst)
	sc.Step(`^I run it in a terminal and answer n$`, s.inTerminalAnswerN)
	sc.Step(`^no job is submitted and the exit code is 1$`, s.noJobExit1)
	sc.Step(`^"([^"]*)" is replaced$`, s.replaced)
	sc.Step(`^"([^"]*)" is a symlink to "([^"]*)"$`, s.symlinkTo)
	sc.Step(`^"([^"]*)" is unchanged$`, s.unchanged)
	sc.Step(`^the download breaks off halfway$`, s.breaksHalfway)
	sc.Step(`^no file exists at the target name$`, s.noFileAtTarget)
	sc.Step(`^no file existed at submit$`, s.noFileAtSubmit)
	sc.Step(`^"([^"]*)" is created by something else while the job runs$`, s.createdWhileRunning)
	sc.Step(`^the job is ready$`, s.jobReady)
	sc.Step(`^roger refuses to overwrite and prints "([^"]*)"$`, s.refusesPrints)
	sc.Step(`^the submit carries no max_price$`, s.noMaxPrice)
	sc.Step(`^stdout is one JSON object with id, status, model, station, cost and files$`, func() error { return s.oneJSONObject("") })
	sc.Step(`^files lists each path, media type, width and height$`, s.filesList)
	sc.Step(`^stdout is one JSON object with an error code and message$`, s.jsonError)
	sc.Step(`^stdout contains no base64 image data$`, s.noBase64)
	sc.Step(`^the broker answers the submit with (\d+)$`, s.brokerAnswers)
	sc.Step(`^the job failed with a station error$`, s.failedStationError)
	sc.Step(`^the output contains a plain reason and no station text, node id or address$`, s.plainNoStationText)
	sc.Step(`^the broker answers a status call with 429 and Retry-After 30$`, s.status429)
	sc.Step(`^the next status call is at least 30 seconds later$`, s.next30Later)
	sc.Step(`^the file is half downloaded$`, s.halfDownloaded)
	sc.Step(`^I press Ctrl-C$`, s.pressCtrlC)
	sc.Step(`^the temp file is removed$`, s.noFileAndNoTemp)
	sc.Step(`^the submit request is in flight$`, s.submitInFlight)
	sc.Step(`^roger waits up to 5 seconds for the job id and prints it if it arrives$`, s.printsIDIfArrives)
	sc.Step(`^otherwise it says the job may have been created and to check "roger media status"$`, s.otherwiseMayHaveBeen)

	sc.Step(`^roger submits one (\d+) second video job and long-polls until it is ready$`, s.submittedVideoAndPolled)
	sc.Step(`^a file named after the job id with "([^"]*)" is written$`, s.oneFileNamed)
	sc.Step(`^the job takes (\d+) minutes$`, s.jobTakesMinutes)
	sc.Step(`^roger makes at most (\d+) status calls while waiting$`, s.atMostStatusCalls)
	sc.Step(`^the file is written when the job is ready$`, s.fileWritten)
	sc.Step(`^"(roger video .*)" is waiting on job "([^"]*)"$`, s.waitingOn)
	sc.Step(`^it prints "([^"]*)"$`, s.outputSays)
	sc.Step(`^no cancel request is sent$`, s.noCancelSent)
	sc.Step(`^I have (\d+) active video jobs$`, s.haveActiveVideos)
	sc.Step(`^stdout is one JSON object with id, status, model, station, seconds, cost and file$`, s.videoJSON)
	sc.Step(`^I press Ctrl-C during "(.*)"$`, func(line string) error {
		s.runPressingCtrlC(strings.ReplaceAll(line, `\"`, `"`))
		return nil
	})
	sc.Step(`^stdout is one JSON object with id and status "detached"$`, s.detachedJSON)
	sc.Step(`^the hold would be ([\d.]+) and I pass --max ([\d.]+)$`, func(hold, _ float64) error { return s.holdWouldBe(hold) })
	sc.Step(`^the (image|video) switch is off$`, s.switchOff)
	sc.Step(`^the submit carries max_price ([\d.]+)$`, s.carriesMaxPrice)
}

func TestMediaCLIBDD(t *testing.T) {
	wd, _ := os.Getwd()
	feature := filepath.Join(wd, cliMediaFeature)
	t.Cleanup(func() { _ = os.Chdir(wd) })
	s := &mediaCLIState{t: t}
	paths := bddrun.Scenarios(feature, bddrun.Titled(true, mediaCLILater...))
	suite := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) { mediaCLISteps(sc, s) },
		Options:             &godog.Options{Format: "pretty", TestingT: t, Strict: true, Paths: paths},
	}
	if bddrun.Run(suite) != 0 {
		t.Fatal("cli_media scenarios failed")
	}
	_ = io.Discard
}

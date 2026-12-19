package agent

// media_video_bdd_test.go runs the VIDEO node rows of features/media/node_share.feature (V4, N2 to
// N5): the openrouter-videos adapter against one recording TLS upstream that plays every host the
// scenarios name (openrouter.ai, up.example, evil.example), reached through the station's own
// upstream clients with only their dial redirected. Time is scaled: one second of the scenarios
// is one millisecond here (the poll step 5 ms, the give-up 780 ms); the real constants, 5 s and
// 12 minutes (SB6), are checked as values. The CLI-side share rows run in cmd/rogerai.

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"rogerai.fm/roger/v7/internal/bddrun"
	"rogerai.fm/roger/v7/internal/protocol"
)

// mediaVideoNodeRun are the node_share scenarios this harness runs.
var mediaVideoNodeRun = []string{
	"The media paths join the node's allowlist, bound to the share's modality",
	"The node posts to exactly the endpoint it was given",
	"The video adapter creates one upstream job and polls it",
	"The video upstream body pins the offer's tier",
	"A video job asking beyond the tier is refused by the node",
	"A failed video create is not retried",
	"A failed poll is not a second create",
	"A video job is abandoned 12 minutes after the station received it",
	"The node polls its own upstream, never the polling_url it is given",
	"An upstream job id outside the strict pattern is a station error",
	"The poll interval is 5 seconds, not faster",
}

// videoBDDScale is one scenario second.
const videoBDDScale = time.Millisecond

type vnReq struct {
	method, host, path, auth string
	body                     map[string]any
	at                       time.Time
}

type videoNodeState struct {
	t    *testing.T
	srv  *httptest.Server
	mu   sync.Mutex
	reqs []vnReq
	cfg  Config
	priv ed25519.PrivateKey
	res  protocol.JobResult

	createStatus int
	createID     string
	pollingURL   string
	pollFails    int
	completeAt   time.Duration // after dispatch; < 0 = never
	start        time.Time
	polls        int
	sentBody     protocol.MediaVideoJob
}

func (s *videoNodeState) serve(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reqs = append(s.reqs, vnReq{r.Method, r.Host, r.URL.Path, r.Header.Get("Authorization"), body, time.Now()})
	up := strings.TrimPrefix(s.cfg.Upstream, "https://")
	upPath := up[strings.Index(up, "/"):]
	switch {
	case r.Method == http.MethodPost && s.cfg.Modality == protocol.ModalityImage:
		writeImages(w, 1, nil)
	case r.Method == http.MethodPost && r.URL.Path == upPath:
		if s.createStatus != 0 {
			w.WriteHeader(s.createStatus)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": s.createID, "polling_url": s.pollingURL, "status": "pending"})
	case r.Method == http.MethodGet && r.URL.Path == upPath+"/"+s.createID:
		s.polls++
		if s.polls <= s.pollFails {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if s.completeAt < 0 || time.Since(s.start) < s.completeAt {
			_ = json.NewEncoder(w).Encode(map[string]any{"id": s.createID, "status": "pending"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": s.createID, "status": "completed",
			"unsigned_urls": []string{s.cfg.Upstream + "/" + s.createID + "/content?index=0"}, "usage": map[string]any{"cost": 0.1}})
	case r.Method == http.MethodGet && r.URL.Path == upPath+"/"+s.createID+"/content":
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write(fakeMP4(1024))
	default:
		w.WriteHeader(http.StatusTeapot)
	}
}

// requests returns a copy of what the upstream saw.
func (s *videoNodeState) requests() []vnReq {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]vnReq(nil), s.reqs...)
}

func (s *videoNodeState) reset() {
	s.mu.Lock()
	s.reqs, s.res, s.createStatus, s.createID, s.pollFails, s.polls = nil, protocol.JobResult{}, 0, "gen-vid-1", 0, 0
	s.completeAt, s.pollingURL = 0, "https://evil.example/poll/gen-vid-1"
	s.mu.Unlock()
}

func (s *videoNodeState) node(modality, model, upstream string) error {
	store, err := OpenMediaStore(filepath.Join(s.t.TempDir(), "media"), 1<<30)
	if err != nil {
		return err
	}
	_, s.priv, _ = ed25519.GenerateKey(nil)
	min := 0.5
	cfg := Config{Model: model, Modality: modality, Upstream: upstream, UpstreamKey: "sk-or-VIDEOBDD-0123456789",
		NodeID: "n-vid", Media: store, PriceOut: 140000}
	switch modality {
	case protocol.ModalityVideo:
		cfg.Resolution, cfg.Audio, cfg.MaxSeconds, cfg.MinPerClip, cfg.Aspects = "720p", false, 10, &min, []string{"16:9"}
	case protocol.ModalityImage:
		cfg.MediaSizes, cfg.MinPerImage = []string{"1024x1024"}, &min
	case "chat":
		cfg.Modality = ""
	}
	s.mu.Lock()
	s.cfg = cfg
	s.mu.Unlock()
	return nil
}

func (s *videoNodeState) servingOffer(modality, model string) error {
	up := "https://openrouter.ai/api/v1/videos"
	if modality == protocol.ModalityImage {
		up = "https://openrouter.ai/api/v1/images"
	}
	return s.node(modality, model, up)
}

func (s *videoNodeState) servingTier(model, res, audio string, maxSecs int) error {
	if err := s.node(protocol.ModalityVideo, model, "https://openrouter.ai/api/v1/videos"); err != nil {
		return err
	}
	s.cfg.Resolution, s.cfg.Audio, s.cfg.MaxSeconds = res, audio == "with", maxSecs
	return nil
}

func (s *videoNodeState) run(job protocol.Job) {
	s.mu.Lock()
	s.start = time.Now()
	cfg := s.cfg
	s.mu.Unlock()
	s.res = serveCtx(context.Background(), cfg, offerOf(cfg), s.priv, http.DefaultClient, job)
}

func (s *videoNodeState) videoJobBody(j protocol.MediaVideoJob) protocol.Job {
	s.sentBody = j
	b, _ := json.Marshal(j)
	return protocol.Job{ID: newVideoJobID(), Body: b, Path: protocol.PathVideos}
}

func (s *videoNodeState) defaultVideoJob() protocol.Job {
	return s.videoJobBody(protocol.MediaVideoJob{Model: s.cfg.Model, Prompt: "waves at sunset", Seconds: 5,
		Aspect: "16:9", Resolution: s.cfg.Resolution, Audio: s.cfg.Audio})
}

func (s *videoNodeState) relays(path, _ string) error {
	job := s.defaultVideoJob()
	if s.cfg.Modality != protocol.ModalityVideo {
		job = protocol.Job{ID: newJobID(), Body: imageJobBody(s.t), Path: path}
	}
	job.Path = path
	if s.cfg.Modality == protocol.ModalityImage {
		b, _ := json.Marshal(protocol.MediaImageJob{Model: s.cfg.Model, Prompt: "a cat", N: 1, Size: "1024x1024"})
		job.Body = b
	}
	s.run(job)
	return nil
}

func (s *videoNodeState) jobArrives(kind string) error {
	if kind == "image" {
		b, _ := json.Marshal(protocol.MediaImageJob{Model: s.cfg.Model, Prompt: "a cat", N: 1, Size: "1024x1024"})
		s.run(protocol.Job{ID: newJobID(), Body: b, Path: protocol.PathImages})
		return nil
	}
	s.run(s.defaultVideoJob())
	return nil
}

func (s *videoNodeState) posts() []vnReq {
	var out []vnReq
	for _, r := range s.requests() {
		if r.method == http.MethodPost {
			out = append(out, r)
		}
	}
	return out
}

func (s *videoNodeState) outcome(o string) error {
	n := len(s.requests())
	if strings.HasPrefix(o, "refuses") {
		if s.res.Status != http.StatusNotFound || n != 0 {
			return fmt.Errorf("status %d, %d upstream requests", s.res.Status, n)
		}
		return nil
	}
	if s.res.Status != http.StatusOK || len(s.posts()) != 1 {
		return fmt.Errorf("status %d (%s), %d posts", s.res.Status, s.res.Body, len(s.posts()))
	}
	return nil
}

func (s *videoNodeState) onePostTo(u string) error {
	ps := s.posts()
	if len(ps) != 1 {
		return fmt.Errorf("%d posts", len(ps))
	}
	if got := "https://" + ps[0].host + ps[0].path; got != u {
		return fmt.Errorf("posted to %s, want %s", got, u)
	}
	return nil
}

func (s *videoNodeState) pollsEvery5() error {
	if videoPollEvery != 5*videoBDDScale {
		return fmt.Errorf("the harness scale is off")
	}
	if s.res.Status != http.StatusOK {
		return fmt.Errorf("status %d %s", s.res.Status, s.res.Body)
	}
	var last time.Time
	for _, r := range s.requests() {
		if r.method != http.MethodGet || strings.HasSuffix(r.path, "/content") {
			continue
		}
		if !last.IsZero() && r.at.Sub(last) < videoPollEvery {
			return fmt.Errorf("two polls %s apart", r.at.Sub(last))
		}
		last = r.at
	}
	return nil
}

func (s *videoNodeState) tierJob(prompt string, secs int, aspect string) error {
	s.run(s.videoJobBody(protocol.MediaVideoJob{Model: s.cfg.Model, Prompt: prompt, Seconds: secs, Aspect: aspect,
		Resolution: s.cfg.Resolution, Audio: s.cfg.Audio}))
	return nil
}

func (s *videoNodeState) bodyCarries(prompt string, secs int, res, aspect string) error {
	ps := s.posts()
	if len(ps) != 1 {
		return fmt.Errorf("%d posts", len(ps))
	}
	want := map[string]any{"model": s.cfg.Model, "prompt": prompt, "duration": float64(secs), "resolution": res,
		"aspect_ratio": aspect, "generate_audio": false}
	b1, _ := json.Marshal(ps[0].body)
	b2, _ := json.Marshal(want)
	if string(b1) != string(b2) {
		return fmt.Errorf("upstream body %s, want %s", b1, b2)
	}
	return nil
}

func (s *videoNodeState) nothingElse() error {
	// bodyCarries compared the whole body: model, prompt, duration, resolution, aspect_ratio and
	// generate_audio and no other key. The job id, the caller and the station never appear.
	for _, r := range s.posts() {
		b, _ := json.Marshal(r.body)
		if strings.Contains(string(b), "vid_") || strings.Contains(string(b), "n-vid") {
			return fmt.Errorf("the body names the job or the station: %s", b)
		}
	}
	return nil
}

func (s *videoNodeState) beyondTier(field string) error {
	j := protocol.MediaVideoJob{Model: s.cfg.Model, Prompt: "waves", Seconds: 5, Aspect: "16:9", Resolution: s.cfg.Resolution, Audio: s.cfg.Audio}
	k, v, _ := strings.Cut(field, " ")
	v = strings.Trim(v, `"`)
	switch k {
	case "seconds":
		j.Seconds, _ = strconv.Atoi(v)
	case "resolution":
		j.Resolution = v
	case "audio":
		j.Audio = v == "true"
	case "aspect":
		j.Aspect = v
	default:
		return godog.ErrPending
	}
	s.run(s.videoJobBody(j))
	return nil
}

func (s *videoNodeState) refusesNothing() error {
	var body protocol.MediaJobResult
	_ = json.Unmarshal(s.res.Body, &body)
	if s.res.Status != http.StatusBadRequest || body.Reason != protocol.MediaReasonRefused {
		return fmt.Errorf("status %d %s", s.res.Status, s.res.Body)
	}
	if n := len(s.requests()); n != 0 {
		return fmt.Errorf("%d upstream requests", n)
	}
	return nil
}

func (s *videoNodeState) creates() int {
	n := 0
	for _, r := range s.posts() {
		if strings.HasSuffix(r.path, "/videos") {
			n++
		}
	}
	return n
}

func (s *videoNodeState) oneCreate() error {
	if n := s.creates(); n != 1 {
		return fmt.Errorf("%d create requests", n)
	}
	return nil
}

func (s *videoNodeState) stationError() error {
	var body protocol.MediaJobResult
	_ = json.Unmarshal(s.res.Body, &body)
	if s.res.Status != http.StatusBadGateway || body.Reason != protocol.MediaReasonStationError {
		return fmt.Errorf("status %d %s", s.res.Status, s.res.Body)
	}
	return nil
}

func (s *videoNodeState) stationErrorNoFiles() error {
	if err := s.stationError(); err != nil {
		return err
	}
	if _, _, err := s.cfg.Media.Open(s.lastJobID(), 0); !errors.Is(err, ErrMediaGone) {
		return fmt.Errorf("a file was kept: %v", err)
	}
	return nil
}

func (s *videoNodeState) lastJobID() string { return s.res.ID }

func (s *videoNodeState) keptPolling() error {
	if err := s.pollsEvery5(); err != nil {
		return err
	}
	fetched := 0
	for _, r := range s.requests() {
		if strings.HasSuffix(r.path, "/content") {
			fetched++
		}
	}
	if fetched != 1 || s.polls != 3 {
		return fmt.Errorf("fetched %d times after %d polls", fetched, s.polls)
	}
	return nil
}

func (s *videoNodeState) stopsAt13() error {
	if videoGiveUp != 12*time.Minute*videoBDDScale/time.Second {
		return fmt.Errorf("the harness scale is off")
	}
	reqs := s.requests()
	last := reqs[len(reqs)-1].at.Sub(s.start)
	// The last poll starts before the give-up, and the job ends at it. The station's clock starts
	// a little after s.start and the request takes a moment to land, so the poll that starts just
	// before the give-up may land just after it: four poll steps of slack (20 ms here), far below
	// one more poll round of 12 minutes' worth.
	if last > videoGiveUp+4*videoPollEvery {
		return fmt.Errorf("polled at %s, after the give-up at %s", last, videoGiveUp)
	}
	if s.polls < 100 {
		return fmt.Errorf("only %d polls before the give-up", s.polls)
	}
	return nil
}

func (s *videoNodeState) createWith(id, polling string) error {
	s.createID, s.pollingURL = id, polling
	return nil
}

func (s *videoNodeState) everyPollTo(u string) error {
	n := 0
	for _, r := range s.requests() {
		if r.method == http.MethodGet && !strings.HasSuffix(r.path, "/content") {
			n++
			if got := "https://" + r.host + r.path; got != u {
				return fmt.Errorf("a poll went to %s", got)
			}
		}
	}
	if n == 0 {
		return errors.New("no poll")
	}
	return nil
}

func (s *videoNodeState) noRequestTo(host string) error {
	for _, r := range s.requests() {
		if r.host == host {
			return fmt.Errorf("a request went to %s%s", host, r.path)
		}
	}
	return nil
}

func (s *videoNodeState) pollsNothing() error {
	for _, r := range s.requests() {
		if r.method == http.MethodGet {
			return fmt.Errorf("polled %s", r.path)
		}
	}
	return s.stationError()
}

func (s *videoNodeState) atMostPolls(n int) error {
	if s.res.Status != http.StatusOK {
		return fmt.Errorf("status %d %s", s.res.Status, s.res.Body)
	}
	if s.polls > n {
		return fmt.Errorf("%d polls, at most %d", s.polls, n)
	}
	return nil
}

func mediaVideoNodeSteps(sc *godog.ScenarioContext, s *videoNodeState) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) { s.reset(); return ctx, nil })
	sc.Step(`^a share node serving (image|video|chat|tts|search) offer "([^"]*)"$`, s.servingOffer)
	sc.Step(`^a share node serving (image|video) offer "([^"]*)" with upstream "([^"]*)"$`, s.node)
	sc.Step(`^a share node serving video offer "([^"]*)" at "([^"]*)" (with|without) audio and max_seconds (\d+)$`, s.servingTier)
	sc.Step(`^the broker relays a job with path "([^"]*)" for model "([^"]*)"$`, s.relays)
	sc.Step(`^the node (calls its (?:image|video) adapter once|refuses the job with 404 and calls nothing)$`, s.outcome)
	sc.Step(`^an? (image|video) job arrives$`, s.jobArrives)
	sc.Step(`^the node sends one POST to "([^"]*)" and to no other path$`, s.onePostTo)
	sc.Step(`^the node sends one create POST to "([^"]*)"$`, s.onePostTo)
	sc.Step(`^it polls that upstream job every 5 seconds until it finishes or the run deadline passes$`, s.pollsEvery5)
	sc.Step(`^a video job arrives with prompt "([^"]*)", seconds (\d+) and aspect "([^"]*)"$`, s.tierJob)
	sc.Step(`^the upstream body carries prompt "([^"]*)", (\d+) seconds, resolution "([^"]*)", aspect "([^"]*)" and no audio$`, s.bodyCarries)
	sc.Step(`^it carries nothing else from the job$`, s.nothingElse)
	sc.Step(`^a video job arrives with (seconds -?\d+|resolution "[^"]*"|audio (?:true|false)|aspect "[^"]*")$`, s.beyondTier)
	sc.Step(`^the node refuses the job and calls nothing$`, s.refusesNothing)
	sc.Step(`^the upstream answers the create with 503$`, func() error { s.createStatus = http.StatusServiceUnavailable; return nil })
	sc.Step(`^the node sent exactly one create request$`, s.oneCreate)
	sc.Step(`^the job ends as a station error$`, s.stationError)
	sc.Step(`^the upstream's poll endpoint answers 500 twice and then "completed"$`, func() error { s.pollFails = 2; return nil })
	sc.Step(`^it kept polling every 5 seconds and fetched the file once$`, s.keptPolling)
	sc.Step(`^the upstream job never completes$`, func() error { s.completeAt = -1; return nil })
	sc.Step(`^the node stops polling 12 minutes after it received the job, 2 minutes before its own run deadline$`, s.stopsAt13)
	sc.Step(`^the job ends as a station error with no files kept$`, s.stationErrorNoFiles)
	sc.Step(`^the upstream answers the create with id "([^"]*)" and polling_url "([^"]*)"$`, s.createWith)
	sc.Step(`^every poll goes to "([^"]*)"$`, s.everyPollTo)
	sc.Step(`^no request is sent to "([^"]*)"$`, s.noRequestTo)
	sc.Step(`^the upstream answers the create with id "([^"]*)"$`, func(id string) error { s.createID = id; return nil })
	sc.Step(`^the node polls nothing and the job ends as a station error$`, s.pollsNothing)
	sc.Step(`^the upstream job completes after (\d+) seconds$`, func(n int) error {
		s.completeAt = time.Duration(n) * videoBDDScale
		return nil
	})
	sc.Step(`^the node sent at most (\d+) poll requests$`, s.atMostPolls)
}

func TestMediaVideoNodeShareBDD(t *testing.T) {
	if videoPollEvery != 5*time.Second || videoGiveUp != 12*time.Minute {
		t.Fatalf("the node's poll step is %s and its give-up %s: want 5 s and 12 minutes (N4, SB6)", videoPollEvery, videoGiveUp)
	}
	s := &videoNodeState{t: t}
	s.srv = httptest.NewTLSServer(http.HandlerFunc(s.serve))
	defer s.srv.Close()
	// Every host the scenarios name dials the recording server; TLS is checked against its
	// certificate, so nothing here can reach the real network.
	pool := s.srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	tr := &http.Transport{
		DialContext: func(ctx context.Context, n, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, n, s.srv.Listener.Addr().String())
		},
		TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: "example.com"},
	}
	oldUp, oldNR := mediaUpClient.Transport, videoNoRedirect.Transport
	mediaUpClient.Transport, videoNoRedirect.Transport = tr, tr
	pe, gu := videoPollEvery, videoGiveUp
	videoPollEvery, videoGiveUp = 5*videoBDDScale, 12*60*videoBDDScale
	defer func() {
		mediaUpClient.Transport, videoNoRedirect.Transport = oldUp, oldNR
		videoPollEvery, videoGiveUp = pe, gu
	}()
	paths := bddrun.Scenarios(nodeShareFeature, bddrun.Titled(false, mediaVideoNodeRun...))
	suite := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) { mediaVideoNodeSteps(sc, s) },
		Options:             &godog.Options{Format: "pretty", TestingT: t, Strict: true, Paths: paths},
	}
	if bddrun.Run(suite) != 0 {
		t.Fatal("node_share video node scenarios failed")
	}
}

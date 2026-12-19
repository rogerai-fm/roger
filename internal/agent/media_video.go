package agent

// media_video.go is the station's video adapter, `openrouter-videos` (docs/media-api.md N2 to
// N11; features/media/node_share.feature). A video job carries only the fields the broker built
// (model, prompt, seconds, aspect, resolution, audio); the station checks them against its own
// offer, makes ONE create call at the endpoint the operator gave, polls the job it created at an
// address it builds itself, streams the finished clip into its media store, and answers with the
// facts of that one file. It never retries the paid create, never follows an address the
// upstream names for polling, never sends its key off the upstream's origin, and never spends
// past its owner's daily budget or fills the disk past its cap.
//
// The upstream shape was checked live on 2026-12-12 (x-ai/grok-imagine-video-1.5-lite, nine
// clips, ~/media-live-2026-12-12):
//   - POST {upstream} {"model","prompt","duration","resolution","aspect_ratio","generate_audio"}
//     answers 202 {id, polling_url, status:"pending"}. Durations 1 to 15 were taken (1, 5, 7, 15
//     tried) at 16:9, 9:16 and 1:1, at 480p and 720p.
//   - GET {upstream}/{id} answers the status; once "completed" it carries unsigned_urls (on the
//     upstream's own origin, {upstream}/{id}/content?index=0, the key needed), sometimes urls and
//     expires_at, and usage.cost. Billing is per second with no floor: $0.02 a second at 480p and
//     $0.03 at 720p, with or without sound. A clip took 24 to 30 s.
//   - The content answers 200 video/mp4 on the same origin, no redirect.
//   - generate_audio false is accepted and returns a silent clip, but that clip came back with
//     its moov AFTER its mdat (not faststart). The station passes bytes unchanged (R2), and the
//     broker's R3 refuses a moov after the mdat, so a silent offer of this model makes nothing
//     usable; the share refuses it anyway (N10, AlwaysAudioVideo).

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"rogerai.fm/roger/v7/internal/protocol"
)

// The video timings (N4, SB6 2026-12-13). The broker's run clock (15 minutes) starts before the
// station receives the job, so the station's own run ends 60 s earlier: 14 minutes from receipt,
// the download included. It stops polling at 12 minutes, which leaves 2 minutes of its own run
// to download and hash the clip. Each poll GET has its own timeout, so one hung poll cannot use
// up the run. Vars so a test can shorten them.
var (
	videoPollEvery   = 5 * time.Second
	videoPollTimeout = 30 * time.Second
	videoGiveUp      = 12 * time.Minute
	videoRunDeadline = 14 * time.Minute
)

// maxVideoFile is the largest clip the station keeps (D7, N5). A var so a test can lower it.
var maxVideoFile int64 = protocol.MaxVideoFileBytes

// maxVideoReply bounds one create or poll answer.
const maxVideoReply = 1 << 20

// videoUpstreamIDRe is the only form of upstream job id the station polls (N5): the id is put
// into a path the station builds itself, so it may not carry a slash, a dot-dot or a query.
var videoUpstreamIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// videoJobIDRe is a broker video job id (J2): the station keeps its file under it.
var videoJobIDRe = regexp.MustCompile(`^vid_[0-9a-f]{32}$`)

// videoUpstreamBody is the exact create request, built from the job only (N3). Field order is
// fixed, so equal jobs give equal bytes. The resolution is the offer's; the aspect and the sound
// are the job's, which the offer was checked to make.
type videoUpstreamBody struct {
	Model         string `json:"model"`
	Prompt        string `json:"prompt"`
	Duration      int    `json:"duration"`
	Resolution    string `json:"resolution"`
	AspectRatio   string `json:"aspect_ratio"`
	GenerateAudio bool   `json:"generate_audio"`
}

// buildVideoUpstreamBody checks a video job against the offer and builds the create body. A
// job whose seconds, tier, sound or aspect the offer does not declare is refused (N3).
func buildVideoUpstreamBody(offer protocol.ModelOffer, job protocol.MediaVideoJob) ([]byte, error) {
	switch {
	case job.Seconds < 1 || job.Seconds > offer.MaxSeconds:
		return nil, fmt.Errorf("seconds %d: this station makes 1 to %d", job.Seconds, offer.MaxSeconds)
	case job.Resolution != offer.Resolution:
		return nil, fmt.Errorf("resolution %q: this station makes %s", job.Resolution, offer.Resolution)
	case job.Audio != offer.Audio:
		if offer.Audio {
			return nil, errors.New("this station makes clips with sound only")
		}
		return nil, errors.New("this station makes silent clips only")
	case !protocol.IsVideoAspect(job.Aspect) || !offer.MakesAspect(job.Aspect):
		return nil, fmt.Errorf("aspect %q: this station makes %s", job.Aspect, strings.Join(offer.VideoAspects(), ", "))
	case strings.TrimSpace(job.Prompt) == "":
		return nil, errors.New("a video job needs a prompt")
	}
	return json.Marshal(videoUpstreamBody{Model: offer.Model, Prompt: job.Prompt, Duration: job.Seconds,
		Resolution: offer.Resolution, AspectRatio: job.Aspect, GenerateAudio: job.Audio})
}

// clipCost is max(floor, price per 1,000,000 seconds x seconds).
func clipCost(per1M, floor float64, seconds int) float64 {
	return math.Max(floor, protocol.PerUnit(per1M)*float64(seconds))
}

// videoWorstCost is a video job's worst case before it runs, and the spend recorded when the
// upstream reports no usable cost (N8): a curated station's declared upstream list and floor,
// else the posted price and minimum, for the requested seconds.
func videoWorstCost(cfg Config, offer protocol.ModelOffer, job protocol.MediaVideoJob) float64 {
	if cfg.Curated {
		return clipCost(cfg.UpstreamPriceOut, cfg.UpstreamMinPerClip, job.Seconds)
	}
	floor := 0.0
	if offer.MinPerClip != nil {
		floor = *offer.MinPerClip
	}
	return clipCost(offer.PriceOut, floor, job.Seconds)
}

// serveVideo answers one video job (N2 to N5, N7, N8).
func serveVideo(ctx context.Context, cfg Config, offer protocol.ModelOffer, priv ed25519.PrivateKey, job protocol.Job) protocol.JobResult {
	var vj protocol.MediaVideoJob
	if err := json.Unmarshal(job.Body, &vj); err != nil {
		return mediaRefused(job.ID, "a video job body must be JSON")
	}
	if !videoJobIDRe.MatchString(job.ID) {
		return mediaRefused(job.ID, "a video job id is vid_ and 32 lowercase hex digits")
	}
	body, err := buildVideoUpstreamBody(offer, vj)
	if err != nil {
		return mediaRefused(job.ID, err.Error())
	}
	worst := videoWorstCost(cfg, offer, vj)
	received := receivedAt(ctx) // RR8: the clocks count from receipt, not from the slot
	if cfg.Media == nil || time.Since(received) >= videoGiveUp {
		return mediaResult(job.ID, http.StatusServiceUnavailable, protocol.MediaJobResult{Reason: protocol.MediaReasonUnavailable})
	}
	disk, ok := cfg.Media.Hold(job.ID, protocol.MaxVideoFileBytes) // SB8: the worst case is held
	if !ok {
		return mediaResult(job.ID, http.StatusServiceUnavailable, protocol.MediaJobResult{Reason: protocol.MediaReasonUnavailable})
	}
	defer disk.Release()
	var held Reservation
	if cfg.MediaBudget != nil {
		if held, ok = cfg.MediaBudget.Reserve(worst); !ok {
			return mediaResult(job.ID, http.StatusServiceUnavailable, protocol.MediaJobResult{Reason: protocol.MediaReasonUnavailable})
		}
	}

	runCtx, cancel := context.WithDeadline(ctx, received.Add(videoRunDeadline))
	defer cancel()
	file, cost, accepted, err := callVideoUpstream(runCtx, cfg, body, job.ID)
	if cfg.MediaBudget != nil {
		cfg.MediaBudget.Settle(held, budgetSpend(cost, accepted, worst))
	}
	if err != nil {
		cfg.Media.RemoveJob(job.ID)
		if ctx.Err() != nil {
			return cancelledResult(job.ID)
		}
		return stationErrorCost(cfg, job.ID, err.Error(), cost)
	}
	files := []protocol.MediaFile{file}
	cfg.Media.MarkReady(job.ID) // SB11: the 24 h 10 min start from the answer
	rec := protocol.UsageReceipt{RequestID: job.ID, NodeID: cfg.NodeID, User: job.User, Model: cfg.Model,
		PriceOut: offer.PriceOut, TS: time.Now().Unix(), LineageMethod: "p0-media", MediaFiles: files}
	chainSign(cfg.NodeID, &rec, priv)
	res := mediaResult(job.ID, http.StatusOK, protocol.MediaJobResult{Files: files, UpstreamCost: usableCost(cost)})
	res.Receipt = rec
	return res
}

// videoReply is the part of a create or poll answer the station reads. polling_url and urls are
// deliberately not read: the station polls an address it builds (N5) and fetches unsigned_urls.
type videoReply struct {
	ID           string          `json:"id"`
	Status       string          `json:"status"`
	UnsignedURLs []string        `json:"unsigned_urls"`
	Error        json.RawMessage `json:"error"`
	Usage        struct {
		Cost json.RawMessage `json:"cost"`
	} `json:"usage"`
}

func (r videoReply) cost() *float64 { return costOf(r.Usage.Cost) }

// videoGet is one keyed GET on the upstream's own origin, following no redirect.
func videoGet(ctx context.Context, cfg Config, u string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	if cfg.UpstreamKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.UpstreamKey)
	}
	return videoNoRedirect.Do(req)
}

// videoNoRedirect hands a redirect back to the caller instead of following it, so a redirect
// never carries the key anywhere.
var videoNoRedirect = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// upstreamWords is an upstream error body, redacted before it is cut.
func upstreamWords(cfg Config, raw []byte) string {
	clean := redactKeyPrefixes(string(redactUpstreamKey(raw, cfg.UpstreamKey)), cfg.UpstreamKey)
	return clean[:min(len(clean), 300)]
}

// callVideoUpstream makes the one create call, polls it to the end and keeps the clip. cost is
// the upstream's own figure when an answer carried one, even if the job then failed. accepted
// reports that the upstream took the job (the create answered 2xx, or reached it and no answer
// came), so a failure from then on may have been billed (N8).
func callVideoUpstream(ctx context.Context, cfg Config, body []byte, jobID string) (file protocol.MediaFile, cost *float64, accepted bool, err error) {
	start := receivedAt(ctx) // the 12 minute poll limit counts from receipt (RR8)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.Upstream, bytes.NewReader(body))
	if err != nil {
		return file, nil, false, errors.New("the video upstream address is not usable")
	}
	req.Header.Set("Content-Type", "application/json")
	if cfg.UpstreamKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.UpstreamKey)
	}
	resp, sent, err := sendUpstream(req)
	if err != nil {
		if errors.Is(err, errUpstreamRedirect) {
			return file, nil, false, errors.New("the video upstream redirected the request; the station follows no redirect")
		}
		return file, nil, sent, errors.New("the video upstream could not be reached")
	}
	raw, rerr := io.ReadAll(io.LimitReader(resp.Body, maxVideoReply))
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return file, nil, false, fmt.Errorf("the video upstream answered %d: %s", resp.StatusCode, upstreamWords(cfg, raw))
	}
	// The create answered 2xx: the upstream took the job, and may bill it whatever happens next.
	var created videoReply
	if rerr != nil || json.Unmarshal(raw, &created) != nil {
		return file, nil, true, errors.New("the video upstream's answer to the create is not JSON")
	}
	cost = created.cost()
	if !videoUpstreamIDRe.MatchString(created.ID) {
		return file, cost, true, errors.New("the video upstream named a job id the station does not poll")
	}
	done, polled, err := pollVideo(ctx, cfg, created.ID, start)
	if polled != nil {
		cost = polled
	}
	if err != nil {
		return file, cost, true, err
	}
	if len(done.UnsignedURLs) == 0 || strings.TrimSpace(done.UnsignedURLs[0]) == "" {
		return file, cost, true, errors.New("the video upstream finished with no file address")
	}
	file, err = keepVideo(ctx, cfg, jobID, done.UnsignedURLs[0])
	return file, cost, true, err
}

// pollVideo polls GET {upstream}/{id} every videoPollEvery until a final status, stopping
// videoGiveUp after dispatch (N4). A failed poll is tried again at the next tick: never a second
// create.
func pollVideo(ctx context.Context, cfg Config, id string, start time.Time) (videoReply, *float64, error) {
	pollURL := strings.TrimRight(cfg.Upstream, "/") + "/" + id
	giveUp := time.NewTimer(time.Until(start.Add(videoGiveUp)))
	defer giveUp.Stop()
	var cost *float64
	for {
		tick := time.NewTimer(videoPollEvery)
		select {
		case <-ctx.Done():
			tick.Stop()
			return videoReply{}, cost, errors.New("the video job ended before the upstream finished")
		case <-giveUp.C:
			tick.Stop()
			return videoReply{}, cost, errors.New("the video upstream did not finish in time")
		case <-tick.C:
		}
		// A tick and the give-up can be ready together, and select picks either: never start a
		// poll once the give-up has passed (N4).
		if !time.Now().Before(start.Add(videoGiveUp)) {
			return videoReply{}, cost, errors.New("the video upstream did not finish in time")
		}
		pctx, pcancel := context.WithTimeout(ctx, videoPollTimeout) // SB6: one poll, one bound
		resp, err := videoGet(pctx, cfg, pollURL)
		if err != nil {
			pcancel()
			continue
		}
		raw, rerr := io.ReadAll(io.LimitReader(resp.Body, maxVideoReply))
		resp.Body.Close()
		pcancel()
		var st videoReply
		if rerr != nil || resp.StatusCode != http.StatusOK || json.Unmarshal(raw, &st) != nil {
			continue
		}
		if c := st.cost(); c != nil {
			cost = c
		}
		switch st.Status {
		case "completed":
			return st, cost, nil
		case "failed", "cancelled", "expired":
			return st, cost, fmt.Errorf("the video upstream says the job %s: %s", st.Status, upstreamWords(cfg, st.Error))
		}
	}
}

// keepVideo streams the finished clip into the media store (N5, N7): from the upstream's own
// origin with the key, else through the vetted fetch with no key. A redirect from the origin is
// followed through the vetted fetch, without the key.
func keepVideo(ctx context.Context, cfg Config, jobID, rawURL string) (protocol.MediaFile, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return protocol.MediaFile{}, errBadFileURL
	}
	up, _ := url.Parse(cfg.Upstream)
	var src io.ReadCloser
	if up != nil && u.Scheme != "" && sameOrigin(u, up) {
		resp, err := videoGet(ctx, cfg, u.String())
		if err != nil {
			return protocol.MediaFile{}, errors.New("the clip could not be fetched from the upstream")
		}
		switch {
		case resp.StatusCode == http.StatusOK:
			src = resp.Body
		case isMediaRedirect(resp.StatusCode):
			loc, lerr := u.Parse(strings.TrimSpace(resp.Header.Get("Location")))
			resp.Body.Close()
			if lerr != nil || loc.String() == "" {
				return protocol.MediaFile{}, errBadFileURL
			}
			src = vettedStream(ctx, loc.String())
		default:
			resp.Body.Close()
			return protocol.MediaFile{}, fmt.Errorf("the clip address answered %d", resp.StatusCode)
		}
	} else {
		src = vettedStream(ctx, u.String())
	}
	defer src.Close()
	var head bytes.Buffer
	sha, n, err := cfg.Media.Put(jobID, 0, io.TeeReader(io.LimitReader(src, maxVideoFile+1), &headWriter{buf: &head, max: 12}))
	if err != nil {
		var fe fetchErr
		if errors.As(err, &fe) {
			return protocol.MediaFile{}, fe.err
		}
		return protocol.MediaFile{}, fmt.Errorf("the clip could not be kept: %s", storeErrWords(err))
	}
	switch {
	case n > maxVideoFile:
		return protocol.MediaFile{}, fmt.Errorf("the clip is larger than %d MiB", protocol.MaxVideoFileBytes>>20)
	case n == 0:
		return protocol.MediaFile{}, errors.New("the clip is empty")
	case head.Len() < 8 || string(head.Bytes()[4:8]) != "ftyp":
		return protocol.MediaFile{}, errors.New("the clip is not an MP4")
	}
	return protocol.MediaFile{Index: 0, SHA256: sha, Bytes: n, MediaType: "video/mp4"}, nil
}

// fetchErr marks an error that came from the vetted fetch, so its words survive the store.
type fetchErr struct{ err error }

func (e fetchErr) Error() string { return e.err.Error() }

// vettedStream is the vetted fetch of rawURL with no key, as a reader: the bytes go straight
// from the response into whatever reads it.
func vettedStream(ctx context.Context, rawURL string) io.ReadCloser {
	pr, pw := io.Pipe()
	go func() {
		_, err := defaultUpstreamFetcher.fetchTo(ctx, rawURL, "", "", maxVideoFile, pw)
		if err != nil {
			pw.CloseWithError(fetchErr{err})
			return
		}
		pw.Close()
	}()
	return pr
}

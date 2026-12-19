package agent

// media_image.go is the station's image adapter, `openai-images` (media slice 4,
// docs/media-api.md N2-N4, N7-N9; features/media/node_share.feature). An image job carries only
// the fields the broker built (model, prompt, n, size); the station checks them against its own
// offer, asks its upstream once at the endpoint the operator gave, keeps the files it got back in
// its media store, and answers with the facts of each file. It never retries a paid call, never
// sends the caller's identity upstream, never lets its key leave in a result, and never spends
// past its owner's daily budget or fills the disk past its cap.

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"rogerai.fm/roger/v7/internal/protocol"
)

// imageRunDeadline is how long an image job may take on the station (J6, SB6 2026-12-13): the
// broker's 5 minutes less a 60 s margin, because the broker's clock starts before the station
// receives the job.
const imageRunDeadline = 4 * time.Minute

// imageRunContext starts a job's run deadline (J6). A var so a test can fire the deadline itself
// instead of waiting on a scaled wall clock.
var imageRunContext = func(parent context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(parent, d)
}

// mediaUpClient asks a media upstream. It has no overall timeout of its own: the job's run
// deadline bounds the call instead, because an image may take minutes (N4). It follows no
// redirect: a redirect would re-send the paid POST and could carry the key to another scheme or
// port (N4, the one call), so it is a station_error.
var mediaUpClient = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return errUpstreamRedirect }}

// errUpstreamRedirect is an upstream that answered the image POST with a redirect.
var errUpstreamRedirect = errors.New("the image upstream redirected the request; the station follows no redirect")

// imageTier is one resolution tier of a model family that refuses pixel sizes (N9).
type imageTier struct {
	side  int    // the long side the tier is named by
	label string // what the upstream calls it
}

// imageFamily is a model family whose upstream takes resolution plus aspect_ratio, matched on
// the full model id prefix, exact and case-sensitive.
type imageFamily struct {
	prefix string
	tiers  []imageTier
}

var (
	tier512  = imageTier{512, "512"}
	tier768  = imageTier{768, "768"}
	tier1K   = imageTier{1024, "1K"}
	tier15K  = imageTier{1536, "1.5K"}
	tier2K   = imageTier{2048, "2K"}
	tier4K   = imageTier{4096, "4K"}
	allTiers = []imageTier{tier512, tier768, tier1K, tier15K, tier2K, tier4K} // N9's list
)

// familyRatios are the aspect ratios a tiered family is asked for (W:H reduced). It is a
// conservative common set, the ratios both families take: a declared size with any other ratio
// is refused at share time rather than failing at the upstream.
var familyRatios = []string{"1:1", "2:3", "3:2", "3:4", "4:3", "9:16", "16:9"}

// imageFamilies is the size-mapping table (N9, live 400s of 2026-12-09). Every other model is
// sent its declared size as "size".
var imageFamilies = []imageFamily{
	{prefix: "x-ai/grok-imagine-image-", tiers: allTiers},
	{prefix: "black-forest-labs/flux-3-", tiers: []imageTier{tier768, tier1K, tier15K, tier2K, tier4K}},
}

func familyOf(model string) (imageFamily, bool) {
	for _, f := range imageFamilies {
		if strings.HasPrefix(model, f.prefix) {
			return f, true
		}
	}
	return imageFamily{}, false
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// imageSizeFields is how the upstream body names a declared size for model: the size itself,
// or the family's tier (named by the long side) plus the reduced aspect ratio. A size with no
// tier is an error naming it and the family's tiers.
func imageSizeFields(model, size string) (sizeField, resolution, aspect string, err error) {
	w, h, ok := protocol.ParseImageSize(size)
	if !ok {
		return "", "", "", fmt.Errorf("size %s is not a valid image size", size)
	}
	fam, mapped := familyOf(model)
	if !mapped {
		return size, "", "", nil
	}
	long := max(w, h)
	g := gcd(w, h)
	ratio := fmt.Sprintf("%d:%d", w/g, h/g)
	for _, t := range fam.tiers {
		if t.side == long {
			if !slices.Contains(familyRatios, ratio) {
				return "", "", "", fmt.Errorf("size %s has the aspect ratio %s, which %s does not take: use one of %s", size, ratio, model, strings.Join(familyRatios, ", "))
			}
			return "", t.label, ratio, nil
		}
	}
	labels := make([]string, len(fam.tiers))
	for i, t := range fam.tiers {
		labels[i] = t.label
	}
	return "", "", "", fmt.Errorf("size %s does not map to a %s tier: its long side must be one of %s", size, model, strings.Join(labels, ", "))
}

// CheckImageSizes refuses, at share time, any declared size that the model's upstream could
// not be asked for (N9).
func CheckImageSizes(model string, sizes []string) error {
	for _, s := range sizes {
		if _, _, _, err := imageSizeFields(model, s); err != nil {
			return err
		}
	}
	return nil
}

// imageUpstreamBody is the exact upstream request: the offer's model and the job's prompt, n
// and size, nothing else (N3). Field order is fixed, so equal jobs give equal bytes.
type imageUpstreamBody struct {
	Model          string `json:"model"`
	Prompt         string `json:"prompt"`
	N              int    `json:"n"`
	Size           string `json:"size,omitempty"`
	Resolution     string `json:"resolution,omitempty"`
	AspectRatio    string `json:"aspect_ratio,omitempty"`
	ResponseFormat string `json:"response_format"`
}

// buildImageUpstreamBody checks an image job against the offer and builds the upstream body
// from its fields only. A size outside the offer or an n outside 1..4 is refused.
func buildImageUpstreamBody(offer protocol.ModelOffer, job protocol.MediaImageJob) ([]byte, error) {
	if job.N < 1 || job.N > protocol.MaxImageN {
		return nil, fmt.Errorf("n %d: want 1 to %d", job.N, protocol.MaxImageN)
	}
	if !slices.Contains(offer.Sizes, job.Size) {
		return nil, fmt.Errorf("size %q is not one this station serves", job.Size)
	}
	if strings.TrimSpace(job.Prompt) == "" {
		return nil, errors.New("an image job needs a prompt")
	}
	size, res, aspect, err := imageSizeFields(offer.Model, job.Size)
	if err != nil {
		return nil, err
	}
	return json.Marshal(imageUpstreamBody{Model: offer.Model, Prompt: job.Prompt, N: job.N,
		Size: size, Resolution: res, AspectRatio: aspect, ResponseFormat: "b64_json"})
}

// MediaBudget is the station's own cap on upstream spend per UTC day (N8). Reached, the
// station takes no media job until the next UTC day.
type MediaBudget struct {
	limit float64
	now   func() time.Time
	mu    sync.Mutex
	day   string
	spent float64
	// SB7 (2026-12-13): the state file in the media directory ("" keeps the budget in memory),
	// and whether the file was there but unreadable (the day it is first used counts as spent).
	path    string
	corrupt bool
}

// mediaBudgetFile is the budget's state file in the station's media directory (SB7).
const mediaBudgetFile = "budget.json"

// mediaBudgetState is what budget.json holds: today's UTC date and today's spend.
type mediaBudgetState struct {
	Day   string  `json:"day"`
	Spent float64 `json:"spent"`
}

// OpenMediaBudget is a daily budget of limit dollars kept in dir/budget.json, so a restart does
// not start the day again (SB7). A missing file is a fresh day; a file that is there but cannot
// be read counts the day as fully spent.
func OpenMediaBudget(limit float64, dir string) (*MediaBudget, error) {
	b := &MediaBudget{limit: limit, now: time.Now, path: filepath.Join(dir, mediaBudgetFile)}
	raw, err := os.ReadFile(b.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return b, nil
	case err != nil:
		b.corrupt = true
		return b, nil
	}
	var st mediaBudgetState
	if json.Unmarshal(raw, &st) != nil {
		b.corrupt = true
		return b, nil
	}
	if _, derr := time.Parse(time.DateOnly, st.Day); derr != nil || math.IsNaN(st.Spent) || math.IsInf(st.Spent, 0) || st.Spent < 0 {
		b.corrupt = true
		return b, nil
	}
	b.day, b.spent = st.Day, st.Spent
	return b, nil
}

// saveLocked writes the state atomically (a temp file renamed over it, 0600). No-op in memory.
func (b *MediaBudget) saveLocked() error {
	if b.path == "" {
		return nil
	}
	raw, _ := json.Marshal(mediaBudgetState{Day: b.day, Spent: b.spent})
	tmp, err := os.CreateTemp(filepath.Dir(b.path), ".budget-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), b.path); err != nil {
		return err
	}
	return syncDir(filepath.Dir(b.path)) // the rename itself survives a power cut (RR11)
}

// syncDir flushes a directory, so a rename in it is on disk. A var so a test can see it run.
var syncDir = func(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// NewMediaBudget is a daily budget of limit dollars.
func NewMediaBudget(limit float64) *MediaBudget {
	return &MediaBudget{limit: limit, now: time.Now}
}

// budgetSlack absorbs float noise: 19.97 + 0.03 is a hair above 20 in binary.
const budgetSlack = 1e-9

func (b *MediaBudget) rollLocked() {
	d := b.now().UTC().Format(time.DateOnly)
	if b.corrupt {
		// SB7: unreadable state counts the day it is first used as fully spent. It is written
		// again as such (RR11), so a restart the same day reads it as spent and the next UTC day
		// starts at 0; while that write fails, every day it is used stays spent.
		b.day, b.spent = d, b.limit
		if b.saveLocked() == nil {
			b.corrupt = false
		}
		return
	}
	if d != b.day {
		b.day, b.spent = d, 0
		_ = b.saveLocked() // RR11: the file is written at the start of each new UTC day
	}
}

// Reservation is a job's worst case held against the budget from admission until it settles.
type Reservation struct {
	day    string
	amount float64
}

// Reserve holds worst against today's budget when it still fits, so jobs admitted at the same
// time cannot all pass a check that only one of them fits (N8). The caller always settles it.
func (b *MediaBudget) Reserve(worst float64) (Reservation, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.rollLocked()
	if b.spent+worst > b.limit+budgetSlack {
		return Reservation{}, false
	}
	b.spent += worst
	if err := b.saveLocked(); err != nil { // SB7: never admit spend a restart could forget
		b.spent -= worst
		return Reservation{}, false
	}
	return Reservation{day: b.day, amount: worst}, true
}

// Settle replaces a reservation with what the job really cost upstream (0 when it cost nothing).
// A reservation from an earlier day is no longer in today's spend: only the cost is added.
func (b *MediaBudget) Settle(r Reservation, cost float64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.rollLocked()
	if r.day == b.day {
		b.spent -= r.amount
	}
	b.spent = max(b.spent+cost, 0)
	_ = b.saveLocked() // a failed write keeps the value in memory for the next one (SB7)
}

// Spent is today's upstream spend.
func (b *MediaBudget) Spent() float64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.rollLocked()
	return b.spent
}

// Limit is the daily budget.
func (b *MediaBudget) Limit() float64 { return b.limit }

// budgetSpend is what one job counts against the daily budget when it ends (N8, fix list
// 2026-12-13): the upstream's usable reported cost when it gave one; else the whole reservation
// when the upstream accepted the job, whether the job then succeeded or failed (a bad file, a
// failed screen or a timeout after the upstream started may still be billed); else 0, for a job
// the upstream never took (it refused the request, or the request never reached it).
func budgetSpend(cost *float64, accepted bool, worst float64) float64 {
	if c, ok := reportedCost(cost); ok {
		return c
	}
	if accepted {
		return worst
	}
	return 0
}

// sendUpstream sends one upstream request on mediaUpClient. sent reports that the whole request
// was written to the connection: from then on the upstream may have started (and billed) the job
// even when no answer comes back.
func sendUpstream(req *http.Request) (resp *http.Response, sent bool, err error) {
	var wrote atomic.Bool
	trace := &httptrace.ClientTrace{WroteRequest: func(i httptrace.WroteRequestInfo) {
		if i.Err == nil {
			wrote.Store(true)
		}
	}}
	resp, err = mediaUpClient.Do(req.WithContext(httptrace.WithClientTrace(req.Context(), trace)))
	return resp, wrote.Load(), err
}

// imageUnitCost is what one image of size costs at a per-megapixel price (stored per 1M MP) with
// a per-file floor: max(floor, price x MP).
func imageUnitCost(per1M, floor float64, size string) float64 {
	w, h, _ := protocol.ParseImageSize(size)
	return math.Max(floor, protocol.PerUnit(per1M)*protocol.Megapixels(protocol.ImagePixels(w, h)))
}

// imageFallbackCost is the spend recorded when the upstream reports no usable cost (N8): a
// curated station's declared upstream list and floor, else the posted price and minimum, for the
// requested units. It is also a job's worst case before it runs.
func imageFallbackCost(cfg Config, offer protocol.ModelOffer, job protocol.MediaImageJob) float64 {
	if cfg.Curated {
		return float64(job.N) * imageUnitCost(cfg.UpstreamPriceOut, cfg.UpstreamMinPerImage, job.Size)
	}
	floor := 0.0
	if offer.MinPerImage != nil {
		floor = *offer.MinPerImage
	}
	return float64(job.N) * imageUnitCost(offer.PriceOut, floor, job.Size)
}

// reportedCost is the upstream's own cost figure when it is usable: present, finite, not negative.
func reportedCost(c *float64) (float64, bool) {
	if c == nil || math.IsNaN(*c) || math.IsInf(*c, 0) || *c < 0 {
		return 0, false
	}
	return *c, true
}

// mediaResult is a media job's answer: a status and the MediaJobResult body.
func mediaResult(id string, status int, res protocol.MediaJobResult) protocol.JobResult {
	b, _ := json.Marshal(res)
	return protocol.JobResult{ID: id, Status: status, Body: b}
}

// Room reports whether need more bytes fit under the disk cap, after expired files are swept,
// counting the space every job holds (SB8).
func (s *MediaStore) Room(need int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked()
	return s.usedLocked()+s.heldTotal+need <= s.capBytes
}

// RemoveJob deletes every file a job left behind (a failed, cancelled or abandoned job, N7).
func (s *MediaStore) RemoveJob(job string) {
	p, err := s.path(job, 0)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = os.RemoveAll(filepath.Dir(p))
}

// imageMediaType names a stored image by its magic bytes; "" for anything else.
func imageMediaType(head []byte) string {
	switch {
	case bytes.HasPrefix(head, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case bytes.HasPrefix(head, []byte{0xff, 0xd8, 0xff}):
		return "image/jpeg"
	case len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WEBP":
		return "image/webp"
	}
	return ""
}

// minKeyPrefix is the shortest prefix of the upstream key redactKeyPrefixes treats as the key.
const minKeyPrefix = 8

// redactKeyPrefixes removes any run of text that is a prefix of key at least minKeyPrefix long
// (defense in depth for a key cut off at a text boundary). A no-op without a key.
func redactKeyPrefixes(text, key string) string {
	if len(key) < minKeyPrefix {
		return text
	}
	stub := key[:minKeyPrefix]
	var b strings.Builder
	for {
		i := strings.Index(text, stub)
		if i < 0 {
			b.WriteString(text)
			return b.String()
		}
		n := minKeyPrefix
		for n < len(key) && i+n < len(text) && text[i+n] == key[n] {
			n++
		}
		b.WriteString(text[:i])
		b.WriteString("[redacted]")
		text = text[i+n:]
	}
}

// stationError is a station_error result whose detail never carries the upstream key.
func stationError(cfg Config, id string, detail string) protocol.JobResult {
	return stationErrorCost(cfg, id, detail, nil)
}

// stationErrorCost is stationError carrying the upstream's usable reported cost, if it billed
// before the job failed (C2: shown to the operator as unrecovered, never counted or billed).
func stationErrorCost(cfg Config, id string, detail string, cost *float64) protocol.JobResult {
	detail = redactKeyPrefixes(string(redactUpstreamKey([]byte(detail), cfg.UpstreamKey)), cfg.UpstreamKey)
	b, _ := json.Marshal(protocol.MediaJobResult{Error: detail, Reason: protocol.MediaReasonStationError, UpstreamCost: usableCost(cost)})
	return protocol.JobResult{ID: id, Status: http.StatusBadGateway, Body: b}
}

// usableCost is the reported cost when reportedCost accepts it, else nil.
func usableCost(c *float64) *float64 {
	v, ok := reportedCost(c)
	if !ok {
		return nil
	}
	return &v
}

// serveImage answers one image job (N2-N4, N7-N9).
func serveImage(ctx context.Context, cfg Config, offer protocol.ModelOffer, priv ed25519.PrivateKey, job protocol.Job) protocol.JobResult {
	var ij protocol.MediaImageJob
	if err := json.Unmarshal(job.Body, &ij); err != nil {
		return mediaRefused(job.ID, "an image job body must be JSON")
	}
	body, err := buildImageUpstreamBody(offer, ij)
	if err != nil {
		return mediaRefused(job.ID, err.Error())
	}
	worst := imageFallbackCost(cfg, offer, ij)
	left := imageRunDeadline - time.Since(receivedAt(ctx)) // RR8: counted from receipt
	if cfg.Media == nil || left <= 0 {
		return mediaResult(job.ID, http.StatusServiceUnavailable, protocol.MediaJobResult{Reason: protocol.MediaReasonUnavailable})
	}
	disk, ok := cfg.Media.Hold(job.ID, int64(ij.N)*protocol.MaxImageFileBytes) // SB8: held, not just checked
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

	runCtx, cancel := imageRunContext(ctx, left)
	defer cancel()
	files, cost, accepted, err := callImageUpstream(runCtx, cfg, ij, body, job.ID)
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
	cfg.Media.MarkReady(job.ID) // SB11: the 24 h 10 min start from the answer
	rec := protocol.UsageReceipt{RequestID: job.ID, NodeID: cfg.NodeID, User: job.User, Model: cfg.Model,
		PriceOut: offer.PriceOut, TS: time.Now().Unix(), LineageMethod: "p0-media", MediaFiles: files}
	chainSign(cfg.NodeID, &rec, priv)
	res := mediaResult(job.ID, http.StatusOK, protocol.MediaJobResult{Files: files, UpstreamCost: usableCost(cost)})
	res.Receipt = rec
	return res
}

// mediaRefused answers a job the offer does not serve: nothing was called (N3).
func mediaRefused(id, why string) protocol.JobResult {
	b, _ := json.Marshal(map[string]string{"error": why, "reason": protocol.MediaReasonRefused})
	return protocol.JobResult{ID: id, Status: http.StatusBadRequest, Body: b}
}

// imageReply is the part of an OpenAI-images reply the station reads.
type imageReply struct {
	Data []struct {
		B64JSON string `json:"b64_json"`
		URL     string `json:"url"`
	} `json:"data"`
	Usage struct {
		Cost json.RawMessage `json:"cost"`
	} `json:"usage"`
}

// cost is the reply's usage.cost when it is a plain JSON number; anything else (absent, a
// string such as "NaN", null) reads as no reported cost (N8).
func (r imageReply) cost() *float64 { return costOf(r.Usage.Cost) }

// costOf reads a usage.cost value when it is a plain JSON number; anything else (absent, a
// string such as "NaN", null) reads as no reported cost (N8).
func costOf(raw json.RawMessage) *float64 {
	var c float64
	// json.Unmarshal of null into a float64 succeeds and leaves 0: a null cost would read as a free
	// job and the daily budget would count nothing for it. null is no report.
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) || json.Unmarshal(raw, &c) != nil {
		return nil
	}
	return &c
}

// maxImageReply bounds the whole upstream reply: n images in base64 plus room for the rest.
func maxImageReply(n int) int64 {
	return int64(n)*(protocol.MaxImageFileBytes*4/3+4096) + 1<<20
}

// callImageUpstream makes the one upstream call and keeps the files it returns. cost is the
// upstream's own figure when the reply carried one, even if the job then failed. accepted reports
// that the upstream took the job (it answered 2xx, or the request reached it and no answer came),
// so a failure from then on may have been billed (N8).
func callImageUpstream(ctx context.Context, cfg Config, ij protocol.MediaImageJob, body []byte, jobID string) (files []protocol.MediaFile, cost *float64, accepted bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.Upstream, bytes.NewReader(body))
	if err != nil {
		return nil, nil, false, errors.New("the image upstream address is not usable")
	}
	req.Header.Set("Content-Type", "application/json")
	if cfg.UpstreamKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.UpstreamKey)
	}
	resp, sent, err := sendUpstream(req)
	if err != nil {
		if errors.Is(err, errUpstreamRedirect) {
			return nil, nil, false, errUpstreamRedirect // an answer, and a refusal
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, nil, sent, errors.New("the image upstream did not answer before the run deadline")
		}
		return nil, nil, sent, errors.New("the image upstream could not be reached")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxImageReply(ij.N)+1))
		// Redact first, then cut: a cut made first can leave a prefix of the key the whole-key
		// redaction no longer matches.
		clean := redactKeyPrefixes(string(redactUpstreamKey(raw, cfg.UpstreamKey)), cfg.UpstreamKey)
		snippet := clean[:min(len(clean), 300)]
		return nil, nil, false, fmt.Errorf("the image upstream answered %d: %s", resp.StatusCode, snippet)
	}
	files, cost, err = keepImageReply(ctx, cfg, ij, resp, jobID)
	return files, cost, true, err
}

// keepImageReply reads a 2xx image reply and keeps its files: the upstream accepted the job.
func keepImageReply(ctx context.Context, cfg Config, ij protocol.MediaImageJob, resp *http.Response, jobID string) (files []protocol.MediaFile, cost *float64, err error) {
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxImageReply(ij.N)+1))
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, nil, errors.New("the image upstream did not answer before the run deadline")
		}
		return nil, nil, errors.New("the image upstream reply broke off")
	}
	if int64(len(raw)) > maxImageReply(ij.N) {
		return nil, nil, errors.New("the image upstream reply is too large")
	}
	var rep imageReply
	if err := json.Unmarshal(raw, &rep); err != nil {
		return nil, nil, errors.New("the image upstream reply is not JSON")
	}
	cost = rep.cost()
	if len(rep.Data) == 0 {
		return nil, cost, errors.New("the image upstream returned no image")
	}
	if len(rep.Data) > ij.N {
		rep.Data = rep.Data[:ij.N]
	}
	for i, d := range rep.Data {
		var src io.Reader
		switch {
		case d.B64JSON != "":
			src = base64.NewDecoder(base64.StdEncoding, strings.NewReader(d.B64JSON))
		case d.URL != "":
			b, ferr := defaultUpstreamFetcher.fetch(ctx, d.URL, cfg.UpstreamKey, cfg.Upstream, protocol.MaxImageFileBytes)
			if ferr != nil {
				return nil, cost, ferr
			}
			src = bytes.NewReader(b)
		default:
			return nil, cost, errors.New("the image upstream returned an empty image")
		}
		f, ferr := keepImage(cfg.Media, jobID, i, src)
		if ferr != nil {
			return nil, cost, ferr
		}
		files = append(files, f)
	}
	return files, cost, nil
}

// keepImage decodes one image into the media store, at most MaxImageFileBytes, and names its
// type from its magic bytes. The store names the file from the job id and index only.
func keepImage(store *MediaStore, jobID string, index int, src io.Reader) (protocol.MediaFile, error) {
	var head bytes.Buffer
	lim := &io.LimitedReader{R: src, N: protocol.MaxImageFileBytes + 1}
	sha, n, err := store.Put(jobID, index, io.TeeReader(io.LimitReader(lim, protocol.MaxImageFileBytes+1), &headWriter{buf: &head, max: 16}))
	if err != nil {
		return protocol.MediaFile{}, fmt.Errorf("image %d could not be kept: %s", index, storeErrWords(err))
	}
	if n > protocol.MaxImageFileBytes {
		return protocol.MediaFile{}, fmt.Errorf("image %d is larger than %d MiB", index, protocol.MaxImageFileBytes>>20)
	}
	if n == 0 {
		return protocol.MediaFile{}, fmt.Errorf("image %d is empty", index)
	}
	mt := imageMediaType(head.Bytes())
	if mt == "" {
		return protocol.MediaFile{}, fmt.Errorf("image %d is not a PNG, JPEG or WebP", index)
	}
	return protocol.MediaFile{Index: index, SHA256: sha, Bytes: n, MediaType: mt}, nil
}

// storeErrWords says why a store refused a file without echoing a path.
func storeErrWords(err error) string {
	switch {
	case errors.Is(err, ErrMediaFull):
		return "the media store is full"
	case errors.Is(err, ErrMediaName):
		return "the job id is not a media job id"
	}
	var ce base64.CorruptInputError
	if errors.As(err, &ce) {
		return "the image data is not base64"
	}
	return "the file could not be written"
}

// headWriter keeps the first max bytes written to it.
type headWriter struct {
	buf *bytes.Buffer
	max int
}

func (h *headWriter) Write(p []byte) (int, error) {
	if room := h.max - h.buf.Len(); room > 0 {
		h.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

// serveMedia routes a media job: an image share answers image jobs only, and a media job never
// reaches a share of another kind (N2).
func serveMedia(ctx context.Context, cfg Config, offer protocol.ModelOffer, priv ed25519.PrivateKey, job protocol.Job, p string) protocol.JobResult {
	// A media path must arrive in its exact canonical form: cleaning is for refusing tricks
	// ("//v1/images/generations" included), never for rescuing them into a paid call.
	if strings.TrimSpace(job.Path) != p {
		p = ""
	}
	switch {
	case cfg.Modality == protocol.ModalityImage && p == protocol.PathImages:
		return serveImage(ctx, cfg, offer, priv, job)
	case cfg.Modality == protocol.ModalityVideo && p == protocol.PathVideos:
		return serveVideo(ctx, cfg, offer, priv, job)
	}
	return protocol.JobResult{ID: job.ID, Status: http.StatusNotFound, Body: []byte(`{"error":"unsupported path"}`)}
}

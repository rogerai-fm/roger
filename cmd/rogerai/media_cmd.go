package main

// media_cmd.go is `roger image` and `roger media status|get|cancel` (media slice 4,
// docs/media-api.md L3; features/media/cli_media.feature C1-C12). Every image is a background
// job: roger submits it once (one Idempotency-Key per run, reused on a resend), long-polls its
// status no faster than the broker's 25 s window, downloads each file whole, writes it under a
// temp name and renames it only when complete, never over a file it was not told it may
// replace, and reads the cost from the job status. Ctrl-C detaches: the job keeps running.

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mattn/go-isatty"

	"rogerai.fm/roger/v7/internal/client"
	"rogerai.fm/roger/v7/internal/protocol"
)

// mediaPollWindow is the longest status long-poll (J4) and the shortest gap between two status
// calls while nothing has changed (C3).
const mediaPollWindow = 25 * time.Second

// A status read that fails on the way (a network blip, a 5xx) is tried again after
// mediaRetryFirst, doubling up to mediaRetryMax, until the job's own deadline: the broker's queue
// and run waits (image 2 + 5 minutes, video 5 + 15, J6 and V3) from when the job was created,
// plus mediaWaitGrace for the broker to record the end (C3, FB4).
const (
	mediaRetryFirst = time.Second
	mediaRetryMax   = 30 * time.Second
	mediaWaitGrace  = time.Minute
)

// mediaJobDeadline is when a job still queued or running has certainly ended on the broker.
func mediaJobDeadline(job client.MediaJob, start time.Time) time.Time {
	base := start
	if job.Created > 0 {
		if c := time.Unix(job.Created, 0); c.Before(start) {
			base = c
		}
	}
	d := 2*time.Minute + 5*time.Minute
	if strings.HasPrefix(job.ID, "vid_") {
		d = 5*time.Minute + 15*time.Minute
	}
	return base.Add(d + mediaWaitGrace)
}

// mediaSubmitGrace is how long Ctrl-C waits for an unanswered submit to return its job id (C4).
// A var so a test can shorten it; production never assigns it.
var mediaSubmitGrace = 5 * time.Second

// mediaReported is an error the command has already shown (as a sentence or as JSON): main does
// not print it again, it only sets the exit status.
type mediaReported struct{ msg string }

func (e *mediaReported) Error() string { return e.msg }

// errMediaInterrupted is Ctrl-C before anything was submitted: exit 130, nothing to come back to.
var errMediaInterrupted = errors.New("interrupted: nothing was submitted")

// mediaDiscoverClient reads the sizes on air for a refusal message; it never hangs the command.
var mediaDiscoverClient = &http.Client{Timeout: 10 * time.Second}

// mediaDetached is Ctrl-C: the job keeps running and the command exits 130 (C4).
type mediaDetached struct{ id string }

func (e *mediaDetached) Error() string {
	if e.id == "" {
		return "detached: the job may have been created; check `roger media status`"
	}
	return "detached: " + e.id + " keeps running"
}

// mediaIO is what a media command reads from and writes to, with the clock and Ctrl-C as seams.
type mediaIO struct {
	out         io.Writer
	interactive bool
	in          *bufio.Reader
	now         func() time.Time
	sleep       func(ctx context.Context, d time.Duration) error
	interrupted context.Context // done when the person pressed Ctrl-C
	mc          client.MediaClient
	newKey      func() string
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func newIdempotencyKey() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func defaultMediaIO(cfg config, interrupted context.Context) mediaIO {
	return mediaIO{
		out:         os.Stdout,
		interactive: isatty.IsTerminal(os.Stdin.Fd()) && isatty.IsTerminal(os.Stdout.Fd()),
		in:          bufio.NewReader(os.Stdin),
		now:         time.Now,
		sleep:       sleepCtx,
		interrupted: interrupted,
		mc:          client.MediaClient{Broker: cfg.Broker},
		newKey:      newIdempotencyKey,
	}
}

// imageUsage is `roger image --help`.
const imageUsage = `roger image "PROMPT" [-m MODEL] [--size WxH] [-n N] [--max CREDITS] [-o PATH] [--json] [--force]

Makes an image on a station that serves generated images. With no -m, the only image model on
the air is used; when there are several, roger names them and asks for -m. The job runs in the background:
roger waits for it, saves the file, and prints the cost. Ctrl-C leaves the job running; pick
it up later with roger media get ID.
`

// mediaOpts are the flags of roger image and roger media get.
type mediaOpts struct {
	model, size, out string
	n                int
	max              *float64
	json, force      bool
	picked           bool // the CLI chose model itself, from the one image model on air (FB4)
	// roger video (V5): the shape asked for ("" leaves it to the broker); audio is "", "true"
	// or "false".
	video                     bool
	seconds                   int
	aspect, resolution, audio string
	detach                    bool
}

// mediaFail is a refusal or error: printed as a plain sentence (or JSON with --json), exit 1.
func (mio mediaIO) fail(o mediaOpts, code, msg string) error {
	if o.json {
		_ = json.NewEncoder(mio.out).Encode(map[string]any{"error": map[string]string{"code": code, "message": msg}})
	} else {
		fmt.Fprintln(mio.out, msg)
	}
	return &mediaReported{msg: msg}
}

// wantsJSON reports whether args ask for --json anywhere before a "--", so an argument that the
// flag parser refuses before it reaches --json is still answered as JSON (SB9).
func wantsJSON(args []string) bool {
	for _, a := range args {
		switch a {
		case "--":
			return false
		case "--json", "-json", "--json=true", "-json=true":
			return true
		}
	}
	return false
}

// cmdImage is `roger image "PROMPT" ...`.
func cmdImage(cfg config, args []string, mio mediaIO) error {
	fs := flag.NewFlagSet("image", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	o := mediaOpts{json: wantsJSON(args)} // a usage error is JSON too (SB9)
	fs.StringVar(&o.model, "m", "", "model")
	fs.StringVar(&o.model, "model", "", "model")
	fs.StringVar(&o.size, "size", "", "size WxH")
	nStr := fs.String("n", "1", "how many images, 1 to 4")
	maxStr := fs.String("max", "", "the most to hold for the job, in credits")
	fs.StringVar(&o.out, "o", "", "output file or directory")
	fs.BoolVar(&o.json, "json", false, "one JSON object on stdout")
	fs.BoolVar(&o.force, "force", false, "overwrite an existing file")
	o.json = wantsJSON(args) // after BoolVar, which sets the default
	prompt, help, err := parsePromptArgs(fs, args)
	if help {
		fmt.Fprint(mio.out, imageUsage)
		return nil
	}
	if err != nil {
		return mio.fail(o, "bad_argument", err.Error())
	}
	switch n := utf8.RuneCountInString(prompt); {
	case n == 0:
		return mio.fail(o, "bad_argument", `give a prompt: roger image "a lighthouse at dawn"`)
	case n > 4000:
		return mio.fail(o, "bad_argument", "the prompt is longer than 4000 characters")
	}
	n, err := strconv.Atoi(*nStr)
	if err != nil || n < 1 || n > protocol.MaxImageN {
		return mio.fail(o, "bad_argument", "-n must be a whole number from 1 to 4")
	}
	o.n = n
	if *maxStr != "" {
		v, err := strconv.ParseFloat(*maxStr, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return mio.fail(o, "bad_argument", "--max must be a number of credits at or above 0")
		}
		o.max = &v
	}
	if o.size != "" {
		w, h, ok := strings.Cut(o.size, "x")
		if _, werr := strconv.Atoi(w); !ok || werr != nil {
			return mio.fail(o, "bad_argument", "--size must be WIDTHxHEIGHT, like 1024x1024")
		}
		if _, herr := strconv.Atoi(h); herr != nil {
			return mio.fail(o, "bad_argument", "--size must be WIDTHxHEIGHT, like 1024x1024")
		}
		if _, _, ok := protocol.ParseImageSize(o.size); !ok {
			return mio.fail(o, "bad_size", noSuchSize(cfg, o.size))
		}
	}
	targets, err := mio.planTargets(o, "")
	if err != nil {
		return mio.fail(o, "bad_output", err.Error())
	}
	// No -m: the only image model on air, else a refusal that names them and the flag (C1, FB4),
	// as roger video does (Q18). The broker has no default model (image_jobs.feature I1).
	if o.model == "" {
		models := imageModelsOnAir(cfg.Broker)
		switch {
		case models == nil: // the listing could not be read
			return mio.fail(o, "refused", "could not reach the broker: try again shortly")
		case len(models) == 0:
			return mio.fail(o, "no_station", "no station can make images right now")
		case len(models) == 1:
			o.model, o.picked = models[0], true
		default:
			return mio.fail(o, "pick_model", "several image models are on air: "+strings.Join(models, ", ")+". Pick one with -m")
		}
	}
	if err := mio.approveOverwrite(o, targets); err != nil {
		if errors.Is(err, errMediaInterrupted) {
			return err
		}
		return mio.fail(o, "exists", err.Error())
	}

	req := client.ImageRequest{Model: o.model, Prompt: prompt, N: n, Size: o.size, MaxPrice: o.max}
	job, err := mio.submitImage(req)
	if err != nil {
		var d *mediaDetached
		if errors.As(err, &d) {
			return mio.detach(o, d.id)
		}
		return mio.fail(o, "refused", mio.refusalWords(cfg, err, o))
	}
	return mio.finish(o, job, preexisting(targets))
}

// noSuchSize names the sizes image stations serve right now, for a size no station offers.
func noSuchSize(cfg config, size string) string {
	sizes := imageSizesOnAir(cfg.Broker)
	if len(sizes) == 0 {
		return fmt.Sprintf("no station makes %s images; no image station is on air right now", size)
	}
	return fmt.Sprintf("no station makes %s images; sizes on air: %s", size, strings.Join(sizes, ", "))
}

// imageSizesOnAir reads the sizes the image stations on air declare (GET /discover?modality=image).
var imageSizesOnAir = func(broker string) []string {
	var offers []protocol.ModelOffer
	resp, err := mediaDiscoverClient.Get(broker + "/discover?modality=image")
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	// The listing's shape is {"offers": [...]}, each offer carrying its declared sizes.
	var raw struct {
		Offers []struct {
			protocol.ModelOffer
		} `json:"offers"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&raw) != nil {
		return nil
	}
	for _, r := range raw.Offers {
		offers = append(offers, r.ModelOffer)
	}
	var sizes []string
	for _, o := range offers {
		for _, s := range o.Sizes {
			if !slices.Contains(sizes, s) {
				sizes = append(sizes, s)
			}
		}
	}
	return sizes
}

// imageModelsOnAir lists the image models on air, in listing order (GET /discover?modality=image).
var imageModelsOnAir = func(broker string) []string { return mediaModelsOnAir(broker, protocol.ModalityImage) }

// mediaModelsOnAir lists the models of one media modality on air, in listing order. It is nil
// when the listing could not be read, and empty when it lists none.
func mediaModelsOnAir(broker, modality string) []string {
	resp, err := mediaDiscoverClient.Get(broker + "/discover?modality=" + modality)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var raw struct {
		Offers []struct {
			Model    string `json:"model"`
			Modality string `json:"modality"`
			Online   *bool  `json:"online"`
		} `json:"offers"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&raw) != nil {
		return nil
	}
	out := []string{}
	for _, r := range raw.Offers {
		if r.Online != nil && !*r.Online {
			continue // listed but off air: never picked (SB9)
		}
		if r.Modality == modality && r.Model != "" && !slices.Contains(out, r.Model) {
			out = append(out, r.Model)
		}
	}
	return out
}

// submitImage sends the job once, resending with the same key after a network error (C12).
// Ctrl-C while the submit is unanswered waits up to 5 s for the id (C4).
func (mio mediaIO) submitImage(req client.ImageRequest) (client.MediaJob, error) {
	return mio.submit(func(ctx contextT, key string) (client.MediaJob, error) { return mio.mc.SubmitImage(ctx, req, key) })
}

// contextT is context.Context, named for the submit callbacks.
type contextT = context.Context

// submit sends one job with one Idempotency-Key, resending with the same key after a network
// blip (C12): only an error client.IsTransient calls one, never a refusal, a name that does not
// resolve or a certificate that does not verify (SB9, RR9). Ctrl-C while the submit is unanswered
// waits up to 5 s for the id (C4).
func (mio mediaIO) submit(send func(ctx contextT, key string) (client.MediaJob, error)) (client.MediaJob, error) {
	key := mio.newKey()
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		ctx, cancel := context.WithCancel(context.Background())
		type answer struct {
			job client.MediaJob
			err error
		}
		ch := make(chan answer, 1)
		go func() {
			j, err := send(ctx, key)
			ch <- answer{j, err}
		}()
		var a answer
		select {
		case a = <-ch:
		case <-mio.interruptDone():
			select {
			case a = <-ch:
				cancel()
				if a.err == nil {
					return client.MediaJob{}, &mediaDetached{id: a.job.ID}
				}
			case <-time.After(mediaSubmitGrace):
			}
			cancel()
			return client.MediaJob{}, &mediaDetached{}
		}
		cancel()
		if a.err == nil {
			return a.job, nil
		}
		var me *client.MediaError
		if errors.As(a.err, &me) || !client.IsTransient(a.err) {
			return client.MediaJob{}, a.err
		}
		lastErr = a.err
	}
	return client.MediaJob{}, lastErr
}

func (mio mediaIO) interruptDone() <-chan struct{} {
	if mio.interrupted == nil {
		return nil
	}
	return mio.interrupted.Done()
}

// refusalWords turns a broker refusal into a plain sentence (C8, C10). Station text is never
// printed: only the broker's status and its own known phrases.
func (mio mediaIO) refusalWords(cfg config, err error, o mediaOpts) string {
	var me *client.MediaError
	if !errors.As(err, &me) {
		return "could not reach the broker: try again shortly"
	}
	msg := strings.ToLower(me.Message)
	switch me.Status {
	case 400:
		if strings.Contains(msg, "size") {
			return noSuchSize(cfg, o.size)
		}
		return "the broker refused the request as malformed"
	case 401:
		return `sign in with "roger login" first`
	case 402:
		return "not enough credits, or above your --max"
	case 403:
		return "your account cannot make media yet"
	case 404:
		return "that job does not exist"
	case 413:
		return "the request is too large"
	case 422:
		return "that request id was already used for a different request"
	case 429:
		return "too many requests; try again shortly"
	case 451:
		return "the prompt was blocked by the content policy"
	case 503:
		switch {
		case strings.Contains(msg, "image generation is paused"):
			return "image generation is paused right now"
		case strings.Contains(msg, "video generation is paused"):
			return "video generation is paused right now"
		case strings.Contains(msg, "paused for this model"):
			return "this model's media is paused right now"
		case o.model != "" && !o.picked:
			return fmt.Sprintf("that model does not make images: no station serves %s as an image model right now", o.model)
		}
		return "no station can make images right now"
	}
	return fmt.Sprintf("the broker refused the request (%d)", me.Status)
}

// reasonWords is a failed or ended job's plain reason (C10).
func reasonWords(j client.MediaJob) string {
	switch j.Status {
	case "cancelled":
		return "the job was cancelled; you were refunded"
	case "expired":
		return "the file is gone after 24 hours"
	}
	switch j.Reason() {
	case "queue_timeout":
		return "no station picked the job up; you were refunded"
	case "run_timeout":
		return "the station took too long; you were refunded"
	case "station_error":
		return "the station could not make it; you were refunded"
	case "station_unavailable":
		return "the station could not take the job right now; you were refunded"
	case "unusable_file":
		return "the file could not be used; you were refunded"
	case "station_gone":
		return "the station went away; you were refunded"
	case "media_disabled":
		return "video or image generation was paused before your job started; you were refunded"
	}
	return "the job failed; you were refunded"
}

// target is one file a command will write.
type target struct {
	path    string // the final name ("" until the extension is known)
	dir     string // where a default name goes
	base    string // a -o file name before numbering ("" for the default name)
	existed bool   // a file was there before the submit (and the person allowed replacing it)
}

// planTargets checks -o before any money moves: a directory that does not exist is refused.
func (mio mediaIO) planTargets(o mediaOpts, id string) ([]target, error) {
	n := max(o.n, 1)
	ts := make([]target, n)
	dir, base := ".", ""
	switch {
	case o.out == "":
	case strings.HasSuffix(o.out, "/") || isDir(o.out):
		dir = strings.TrimSuffix(o.out, "/")
		if !isDir(dir) {
			return nil, fmt.Errorf("the directory %s does not exist", o.out)
		}
	default:
		dir, base = filepath.Dir(o.out), filepath.Base(o.out)
		if !isDir(dir) {
			return nil, fmt.Errorf("the directory %s does not exist", dir)
		}
	}
	for i := range ts {
		ts[i] = target{dir: dir, base: base}
		if base != "" {
			ts[i].path = numbered(filepath.Join(dir, base), i, n)
		}
	}
	return ts, nil
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// numbered is name for one file, name-1.ext .. name-N.ext for several.
func numbered(name string, i, n int) string {
	if n == 1 {
		return name
	}
	ext := filepath.Ext(name)
	return strings.TrimSuffix(name, ext) + "-" + strconv.Itoa(i+1) + ext
}

// approveOverwrite asks once, before the submit, about named targets that exist (C6).
func (mio mediaIO) approveOverwrite(o mediaOpts, ts []target) error {
	var there []string
	for i := range ts {
		if ts[i].path == "" {
			continue
		}
		fi, err := os.Lstat(ts[i].path)
		if err != nil {
			continue
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s is a symlink; roger does not write through it", ts[i].path)
		}
		there = append(there, ts[i].path)
		ts[i].existed = true
	}
	if len(there) == 0 || o.force {
		return nil
	}
	if !mio.interactive {
		return fmt.Errorf("%s already exists: pass --force to replace it", strings.Join(there, ", "))
	}
	fmt.Fprintf(mio.out, "%s already exists. Overwrite? [y/N] ", strings.Join(there, ", "))
	line, err := mio.readLine()
	if err != nil {
		return err
	}
	if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
		return errors.New("not overwriting: nothing was submitted")
	}
	return nil
}

// readLine reads one answer, or ends with errMediaInterrupted when Ctrl-C comes first.
func (mio mediaIO) readLine() (string, error) {
	ch := make(chan string, 1)
	go func() {
		line, _ := mio.in.ReadString('\n')
		ch <- line
	}()
	select {
	case line := <-ch:
		return line, nil
	case <-mio.interruptDone():
		return "", errMediaInterrupted
	}
}

func preexisting(ts []target) []target { return ts }

// detach is Ctrl-C: the job keeps running (C4).
func (mio mediaIO) detach(o mediaOpts, id string) error {
	if o.json {
		_ = json.NewEncoder(mio.out).Encode(map[string]string{"id": id, "status": "detached"})
	} else if id == "" {
		fmt.Fprintln(mio.out, "the job may have been created; check `roger media status`")
	} else {
		fmt.Fprintf(mio.out, "the job keeps running. Pick it up with:\n  roger media get %s\n", id)
	}
	return &mediaDetached{id: id}
}

// wait long-polls a job until it leaves queued and running (C3): at most one status call per
// 25 s while nothing changes, and a 429 waits its Retry-After.
func (mio mediaIO) wait(o mediaOpts, job client.MediaJob) (client.MediaJob, error) {
	start := mio.now()
	deadline := mediaJobDeadline(job, start)
	retry := mediaRetryFirst
	last := job.Status
	for job.Status == "queued" || job.Status == "running" {
		if mio.interactive && !o.json {
			el := mio.now().Sub(start).Round(time.Second)
			fmt.Fprintf(mio.out, "\r%s %s %d:%02d", job.ID, job.Status, int(el.Minutes()), int(el.Seconds())%60)
		}
		called := mio.now()
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			select {
			case <-mio.interruptDone():
				cancel()
			case <-ctx.Done():
			}
		}()
		next, err := mio.mc.Status(ctx, job.ID, int(mediaPollWindow/time.Second))
		cancel()
		if mio.interrupted != nil && mio.interrupted.Err() != nil {
			return job, &mediaDetached{id: job.ID}
		}
		var me *client.MediaError
		switch {
		case errors.As(err, &me) && me.Status == http.StatusTooManyRequests:
			if !mio.now().Before(deadline) { // a 429 waits too, but never past the job (SB9)
				return job, err
			}
			if err := mio.sleep(mio.interruptCtx(), mio.untilDeadline(max(me.RetryAfter, time.Second), deadline)); err != nil {
				return job, &mediaDetached{id: job.ID}
			}
			continue
		case err != nil:
			// A blip is tried again with backoff until the job's own deadline (FB4).
			if !client.IsTransient(err) || !mio.now().Before(deadline) {
				return job, err
			}
			if err := mio.sleep(mio.interruptCtx(), mio.untilDeadline(retry, deadline)); err != nil {
				return job, &mediaDetached{id: job.ID}
			}
			retry = min(retry*2, mediaRetryMax)
			continue
		}
		retry = mediaRetryFirst
		job = next
		if job.Status == last {
			if err := mio.sleep(mio.interruptCtx(), mediaPollWindow-mio.now().Sub(called)); err != nil {
				return job, &mediaDetached{id: job.ID}
			}
		}
		last = job.Status
	}
	if mio.interactive && !o.json {
		fmt.Fprintln(mio.out)
	}
	return job, nil
}

// untilDeadline is d cut to the time left before deadline (RR10): no sleep in the wait runs
// past the job's own deadline, whatever Retry-After a 429 named.
func (mio mediaIO) untilDeadline(d time.Duration, deadline time.Time) time.Duration {
	return max(min(d, deadline.Sub(mio.now())), 0)
}

func (mio mediaIO) interruptCtx() context.Context {
	if mio.interrupted == nil {
		return context.Background()
	}
	return mio.interrupted
}

// written is one saved file, for the summary and --json.
type written struct {
	Path      string `json:"path"`
	MediaType string `json:"media_type"`
	Width     int    `json:"width,omitempty"`
	Height    int    `json:"height,omitempty"`
	// DurationMs is a clip's duration as the broker measured it (R4).
	DurationMs int64 `json:"duration_ms,omitempty"`
}

// finish waits for a job, saves every file, and prints the result and the cost.
func (mio mediaIO) finish(o mediaOpts, job client.MediaJob, ts []target) error {
	job, err := mio.wait(o, job)
	if err != nil {
		var d *mediaDetached
		if errors.As(err, &d) {
			return mio.detach(o, d.id)
		}
		return mio.fail(o, "status", "could not read the job's status: try `roger media status "+job.ID+"`")
	}
	if job.Status != "ready" {
		return mio.fail(o, "failed", reasonWords(job))
	}
	// Each file has its own planned target, approved for overwrite by its exact path: a job
	// with more files than were asked for is refused rather than renumbered onto other names.
	if len(job.Files) > len(ts) {
		return mio.fail(o, "download", fmt.Sprintf("the broker returned more files than were asked for (%d, not %d); nothing was saved", len(job.Files), len(ts)))
	}
	var out []written
	for i, f := range job.Files {
		w, err := mio.download(o, job, f, &ts[i], len(job.Files))
		if err != nil {
			var d *mediaDetached
			if errors.As(err, &d) {
				return mio.detach(o, job.ID)
			}
			return mio.fail(o, "download", err.Error())
		}
		out = append(out, w)
	}
	// The cost is set once the download has settled the file (Z1): read it from the status. The
	// files are saved by now, so Ctrl-C or a silent broker only leaves the cost unknown.
	costCtx, cancel := context.WithTimeout(mio.interruptCtx(), 30*time.Second)
	final, err := mio.mc.Status(costCtx, job.ID, 0)
	if err == nil && final.Cost == nil {
		final, err = mio.mc.Status(costCtx, job.ID, 0)
	}
	cancel()
	if err == nil {
		job = mergeJob(job, final)
	}
	if strings.HasPrefix(job.ID, "vid_") {
		return mio.finishVideo(o, job, out)
	}
	if o.json {
		obj := map[string]any{"id": job.ID, "status": job.Status, "model": job.Model, "station": job.Station, "files": out}
		if job.Cost != nil {
			obj["cost"] = *job.Cost
		} else {
			obj["cost"] = nil
		}
		return json.NewEncoder(mio.out).Encode(obj)
	}
	for _, w := range out {
		fmt.Fprintf(mio.out, "saved %s (AI-generated)\n", w.Path)
	}
	station := job.Station
	if station == "" {
		station = "a station"
	}
	if job.Cost != nil {
		fmt.Fprintf(mio.out, "%s on %s, cost %s\n", job.Model, station, client.FormatMediaUSD(*job.Cost))
	} else {
		fmt.Fprintf(mio.out, "%s on %s; the cost will appear in `roger media status %s`\n", job.Model, station, job.ID)
	}
	return nil
}

// finishVideo prints a saved clip: its shape, the measured length and the cost (C7, V5).
func (mio mediaIO) finishVideo(o mediaOpts, job client.MediaJob, out []written) error {
	var file written
	if len(out) > 0 {
		file = out[0]
	}
	if o.json {
		obj := map[string]any{"id": job.ID, "status": job.Status, "model": job.Model, "station": job.Station,
			"seconds": job.Seconds, "aspect": job.Aspect, "resolution": job.Resolution, "file": file}
		if job.Audio != nil {
			obj["audio"] = *job.Audio
		}
		if file.DurationMs > 0 {
			obj["duration_ms"] = file.DurationMs
		}
		if job.Cost != nil {
			obj["cost"] = *job.Cost
		} else {
			obj["cost"] = nil
		}
		return json.NewEncoder(mio.out).Encode(obj)
	}
	fmt.Fprintf(mio.out, "saved %s (AI-generated)\n", file.Path)
	station := job.Station
	if station == "" {
		station = "a station"
	}
	line := fmt.Sprintf("%s on %s · %s", job.Model, station, videoShape(job))
	if file.DurationMs > 0 {
		line += fmt.Sprintf(" · measured %s s", strconv.FormatFloat(float64(file.DurationMs)/1000, 'f', -1, 64))
	}
	if job.Cost != nil {
		fmt.Fprintf(mio.out, "%s · cost %s\n", line, client.FormatMediaUSD(*job.Cost))
	} else {
		fmt.Fprintf(mio.out, "%s; the cost will appear in `roger media status %s`\n", line, job.ID)
	}
	return nil
}

// videoShape is a job's length, aspect, tier and sound as the broker gave them.
func videoShape(job client.MediaJob) string {
	parts := []string{}
	if job.Seconds > 0 {
		parts = append(parts, strconv.Itoa(job.Seconds)+" s")
	}
	for _, p := range []string{job.Aspect, job.Resolution} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	if job.Audio != nil {
		if *job.Audio {
			parts = append(parts, "with sound")
		} else {
			parts = append(parts, "silent")
		}
	}
	return strings.Join(parts, ", ")
}

func mergeJob(a, b client.MediaJob) client.MediaJob {
	if b.Cost != nil {
		a.Cost = b.Cost
	}
	if b.Station != "" {
		a.Station = b.Station
	}
	return a
}

// extFor is a file's extension from the Content-Type the broker returned (C5).
func extFor(ctype string) string {
	mt, _, _ := mime.ParseMediaType(ctype)
	switch mt {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "video/mp4":
		return ".mp4"
	}
	return ".bin"
}

// mediaDownloadRetries is how many times a broken download starts again (SB9): each try is one
// of the file's 5 full fetches (D5), so two are always left for a later `roger media get`.
const mediaDownloadRetries = 2

// download fetches one file whole and writes it under a temp name, renamed only when complete
// (C6, C11). A broken download starts again from byte 0; a 503 waits its Retry-After.
func (mio mediaIO) download(o mediaOpts, job client.MediaJob, f client.MediaJobFile, t *target, n int) (written, error) {
	for attempt := 0; ; attempt++ {
		ctx, cancel := context.WithCancel(context.Background())
		stop := context.AfterFunc(mio.interruptCtx(), cancel)
		w, retry, err := mio.downloadOnce(ctx, o, job, f, t, n)
		stop()
		cancel()
		if mio.interrupted != nil && mio.interrupted.Err() != nil {
			return written{}, &mediaDetached{id: job.ID}
		}
		if err == nil {
			return w, nil
		}
		if retry < 0 || attempt >= mediaDownloadRetries {
			return written{}, err
		}
		if err := mio.sleep(mio.interruptCtx(), retry); err != nil {
			return written{}, &mediaDetached{id: job.ID}
		}
	}
}

// downloadOnce is one whole-file GET. retry < 0 means do not try again.
func (mio mediaIO) downloadOnce(ctx context.Context, o mediaOpts, job client.MediaJob, f client.MediaJobFile, t *target, n int) (written, time.Duration, error) {
	resp, err := mio.mc.Content(ctx, job.ID, f.Index)
	if err != nil {
		var me *client.MediaError
		if errors.As(err, &me) {
			switch me.Status {
			case http.StatusServiceUnavailable:
				return written{}, max(me.RetryAfter, time.Second), errors.New("the station is offline right now")
			case http.StatusGone:
				return written{}, -1, errors.New("the file is gone after 24 hours")
			}
			return written{}, -1, fmt.Errorf("the broker refused the download (%d)", me.Status)
		}
		return written{}, time.Second, errors.New("the download could not start")
	}
	defer resp.Body.Close()
	if t.path == "" {
		t.path = filepath.Join(t.dir, fmt.Sprintf("%s-%d%s", job.ID, f.Index+1, extFor(resp.Header.Get("Content-Type"))))
		if strings.HasPrefix(job.ID, "vid_") {
			t.path = filepath.Join(t.dir, job.ID+extFor(resp.Header.Get("Content-Type")))
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(t.path), ".roger-media-*")
	if err != nil {
		return written{}, -1, errors.New("could not write in " + filepath.Dir(t.path))
	}
	defer os.Remove(tmp.Name())
	capBytes := int64(protocol.MaxImageFileBytes)
	if strings.HasPrefix(job.ID, "vid_") {
		capBytes = protocol.MaxVideoFileBytes
	}
	h := sha256.New()
	got, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(resp.Body, capBytes+1))
	if err != nil {
		tmp.Close()
		return written{}, time.Second, errors.New("the download broke off")
	}
	if got > capBytes {
		tmp.Close()
		return written{}, -1, fmt.Errorf("the file is larger than %d MiB, the most a media file may be; not saving it", capBytes>>20)
	}
	if err := tmp.Close(); err != nil {
		return written{}, -1, err
	}
	// SB9: the bytes must be the file the station signed, by the status and by the header. A
	// file that does not match is deleted (the temp file goes with the deferred remove), and so
	// is a file with no hash at all to check it against (RR11).
	sum := hex.EncodeToString(h.Sum(nil))
	hdr := strings.ToLower(strings.TrimSpace(resp.Header.Get("X-RogerAI-SHA256")))
	if f.SHA256 == "" && hdr == "" {
		return written{}, -1, errors.New("the broker sent no sha256 for this file, so it cannot be checked; it was not saved")
	}
	if (f.SHA256 != "" && !strings.EqualFold(f.SHA256, sum)) || (hdr != "" && hdr != sum) {
		return written{}, -1, errors.New("the downloaded file does not match its sha256; it was not saved")
	}
	if fi, err := os.Lstat(t.path); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			return written{}, -1, fmt.Errorf("%s is a symlink; roger does not write through it", t.path)
		}
		if !t.existed && !o.force {
			return written{}, -1, fmt.Errorf("%s appeared while the job ran; not overwriting it. Save it under another name: roger media get %s -o another-name", t.path, job.ID)
		}
	}
	if err := os.Rename(tmp.Name(), t.path); err != nil {
		return written{}, -1, err
	}
	return written{Path: t.path, MediaType: f.MediaType, Width: f.Width, Height: f.Height, DurationMs: f.DurationMs}, 0, nil
}

// cmdMedia is `roger media status|get|cancel ID`.
func cmdMedia(cfg config, args []string, mio mediaIO) error {
	o := mediaOpts{json: wantsJSON(args)} // a usage error is JSON too (SB9)
	if len(args) < 2 || !slices.Contains([]string{"status", "get", "cancel"}, args[0]) {
		if o.json {
			return mio.fail(o, "bad_argument", "usage: roger media status|get|cancel ID")
		}
		return errors.New("usage: roger media status|get|cancel ID")
	}
	verb, id := args[0], args[1]
	fs := flag.NewFlagSet("media", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&o.out, "o", "", "output file or directory")
	fs.BoolVar(&o.json, "json", false, "one JSON object on stdout")
	fs.BoolVar(&o.force, "force", false, "overwrite an existing file")
	o.json = wantsJSON(args) // after BoolVar, which sets the default
	if err := fs.Parse(args[2:]); err != nil {
		return mio.fail(o, "bad_argument", err.Error())
	}
	if !client.MediaJobIDRe.MatchString(id) {
		return mio.fail(o, "bad_argument", fmt.Sprintf("%q is not a media job id (img_ or vid_ and 32 hex characters)", id))
	}
	job, err := mio.mc.Status(mio.interruptCtx(), id, 0)
	if err != nil {
		if mio.interrupted != nil && mio.interrupted.Err() != nil {
			return mio.detach(o, id)
		}
		return mio.fail(o, "refused", mio.refusalWords(cfg, err, o))
	}
	switch verb {
	case "status":
		if o.json {
			return json.NewEncoder(mio.out).Encode(job)
		}
		fmt.Fprintf(mio.out, "%s  %s  %s", job.ID, job.Status, job.Model)
		if job.Seconds > 0 {
			fmt.Fprintf(mio.out, "  %d seconds", job.Seconds)
			if sh := videoShape(client.MediaJob{Aspect: job.Aspect, Resolution: job.Resolution, Audio: job.Audio}); sh != "" {
				fmt.Fprintf(mio.out, "  %s", sh)
			}
		}
		fmt.Fprintf(mio.out, "  hold %s", client.FormatMediaUSD(job.Hold))
		if job.Cost != nil {
			fmt.Fprintf(mio.out, "  cost %s", client.FormatMediaUSD(*job.Cost))
		}
		if job.Status == "failed" || job.Status == "cancelled" || job.Status == "expired" {
			fmt.Fprintf(mio.out, "  (%s)", reasonWords(job))
		}
		fmt.Fprintln(mio.out)
		return nil
	case "cancel":
		switch job.Status {
		case "cancelled":
			if o.json {
				return json.NewEncoder(mio.out).Encode(map[string]any{"id": id, "status": "cancelled", "already": true})
			}
			fmt.Fprintln(mio.out, "it was already cancelled")
			return nil
		case "running":
			return mio.fail(o, "running", "it is already running and can no longer be cancelled")
		case "ready":
			return mio.fail(o, "done", "it is already done")
		case "failed", "expired":
			return mio.fail(o, "ended", "it already ended")
		}
		if _, err := mio.mc.Cancel(mio.interruptCtx(), id); err != nil {
			if mio.interrupted != nil && mio.interrupted.Err() != nil {
				return mio.detach(o, id)
			}
			var me *client.MediaError
			if errors.As(err, &me) && me.Status == http.StatusConflict {
				return mio.fail(o, "running", "it is already running and can no longer be cancelled")
			}
			return mio.fail(o, "refused", mio.refusalWords(cfg, err, o))
		}
		if o.json {
			return json.NewEncoder(mio.out).Encode(map[string]any{"id": id, "status": "cancelled", "refunded": true})
		}
		fmt.Fprintln(mio.out, "cancelled; you were refunded")
		return nil
	}
	o.n = max(job.N, len(job.Files), 1)
	ts, err := mio.planTargets(o, id)
	if err != nil {
		return mio.fail(o, "bad_output", err.Error())
	}
	if err := mio.approveOverwrite(o, ts); err != nil {
		if errors.Is(err, errMediaInterrupted) {
			return mio.detach(o, id)
		}
		return mio.fail(o, "exists", err.Error())
	}
	return mio.finish(o, job, ts)
}

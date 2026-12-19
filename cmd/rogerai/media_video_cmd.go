package main

// media_video_cmd.go is `roger video` (video slice V5, docs/media-api.md V1 to V5 and L3;
// features/media/cli_media.feature C1 to C12). It is `roger image` for one clip: one submit with
// its own Idempotency-Key, polite long-polls, one whole download renamed into place, the cost read
// from the job status, and Ctrl-C detaching. The shape fields (aspect, resolution, sound) are
// checked here before any request; an omitted field is not sent, so the broker's own defaults
// apply (5 seconds, 16:9, and the cheapest matching tier with or without sound).

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"rogerai.fm/roger/v7/internal/client"
	"rogerai.fm/roger/v7/internal/protocol"
)

// videoUsage is `roger video --help`.
const videoUsage = `roger video "PROMPT" [-m MODEL] [--seconds N] [--aspect 16:9|9:16|1:1] [--resolution 480p|720p|1080p]
            [--audio | --no-audio] [--max CREDITS] [-o PATH] [--json] [--force] [--detach]

Makes a short video clip on a station that serves generated video. The job runs in the
background: roger waits for it, saves the MP4, and prints the cost. Omitted options leave the
choice to the broker: 5 seconds, 16:9, and the cheapest station with or without sound. Ctrl-C
(or --detach) leaves the job running; pick it up later with roger media get ID.
`

// cmdVideo is `roger video "PROMPT" ...`.
func cmdVideo(cfg config, args []string, mio mediaIO) error {
	fs := flag.NewFlagSet("video", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	o := mediaOpts{n: 1, video: true, json: wantsJSON(args)} // a usage error is JSON too (SB9)
	fs.StringVar(&o.model, "m", "", "model")
	fs.StringVar(&o.model, "model", "", "model")
	secStr := fs.String("seconds", "", "clip length in whole seconds, 1 to 60")
	fs.StringVar(&o.aspect, "aspect", "", "16:9, 9:16 or 1:1")
	fs.StringVar(&o.resolution, "resolution", "", "480p, 720p or 1080p")
	audio := fs.Bool("audio", false, "ask for a clip with sound")
	noAudio := fs.Bool("no-audio", false, "ask for a silent clip")
	maxStr := fs.String("max", "", "the most to hold for the job, in credits")
	maxPrice := fs.String("max-price", "", "the same as --max")
	fs.StringVar(&o.out, "o", "", "output file or directory")
	fs.BoolVar(&o.json, "json", false, "one JSON object on stdout")
	fs.BoolVar(&o.force, "force", false, "overwrite an existing file")
	fs.BoolVar(&o.detach, "detach", false, "submit and print the job id without waiting")
	o.json = wantsJSON(args) // after BoolVar, which sets the default
	prompt, help, err := parsePromptArgs(fs, args)
	if help {
		fmt.Fprint(mio.out, videoUsage)
		return nil
	}
	if err != nil {
		return mio.fail(o, "bad_argument", err.Error())
	}
	switch n := utf8.RuneCountInString(prompt); {
	case n == 0:
		return mio.fail(o, "bad_argument", `give a prompt: roger video "waves at sunset"`)
	case n > 4000:
		return mio.fail(o, "bad_argument", "the prompt is longer than 4000 characters")
	}
	if *secStr != "" {
		v, err := strconv.Atoi(*secStr)
		if err != nil || v < 1 || v > protocol.MaxVideoSeconds {
			return mio.fail(o, "bad_argument", "--seconds must be a whole number from 1 to 60")
		}
		o.seconds = v
	}
	if o.aspect != "" && !protocol.IsVideoAspect(o.aspect) {
		return mio.fail(o, "bad_argument", "--aspect must be 16:9, 9:16 or 1:1")
	}
	if o.resolution != "" && !protocol.IsVideoResolution(o.resolution) {
		return mio.fail(o, "bad_argument", "--resolution must be 480p, 720p or 1080p")
	}
	switch {
	case *audio && *noAudio:
		return mio.fail(o, "bad_argument", "give --audio or --no-audio, not both")
	case *audio:
		o.audio = "true"
	case *noAudio:
		o.audio = "false"
	}
	if *maxPrice != "" {
		if *maxStr != "" && *maxStr != *maxPrice {
			return mio.fail(o, "bad_argument", "give --max once")
		}
		*maxStr = *maxPrice
	}
	if *maxStr != "" {
		v, err := strconv.ParseFloat(*maxStr, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return mio.fail(o, "bad_argument", "--max must be a number of credits at or above 0")
		}
		o.max = &v
	}
	targets, err := mio.planTargets(o, "")
	if err != nil {
		return mio.fail(o, "bad_output", err.Error())
	}
	// No -m: the only video model on air, else a refusal that names them (Q18).
	if o.model == "" {
		models := videoModelsOnAir(cfg.Broker)
		switch {
		case models == nil: // the listing could not be read: the same words as roger image (SB9)
			return mio.fail(o, "refused", "could not reach the broker: try again shortly")
		case len(models) == 0:
			return mio.fail(o, "no_station", "no station can make video right now")
		case len(models) == 1:
			o.model = models[0]
		default:
			return mio.fail(o, "pick_model", "several video models are on air: "+strings.Join(models, ", ")+". Pick one with -m")
		}
	}
	if err := mio.approveOverwrite(o, targets); err != nil {
		if errors.Is(err, errMediaInterrupted) {
			return err
		}
		return mio.fail(o, "exists", err.Error())
	}
	req := client.VideoRequest{Model: o.model, Prompt: prompt, Seconds: o.seconds, Aspect: o.aspect,
		Resolution: o.resolution, MaxPrice: o.max}
	if o.audio != "" {
		v := o.audio == "true"
		req.Audio = &v
	}
	job, err := mio.submitVideo(req)
	if err != nil {
		var d *mediaDetached
		if errors.As(err, &d) {
			return mio.detach(o, d.id)
		}
		code := "refused"
		var me *client.MediaError
		if errors.As(err, &me) && me.Code != "" {
			code = me.Code
		}
		return mio.fail(o, code, mio.videoRefusalWords(err, o))
	}
	if o.detach {
		if o.json {
			return json.NewEncoder(mio.out).Encode(map[string]any{"id": job.ID, "status": job.Status, "hold": job.Hold})
		}
		fmt.Fprintf(mio.out, "%s is %s, holding %s. Pick it up with:\n  roger media get %s\n", job.ID, job.Status, client.FormatMediaUSD(job.Hold), job.ID)
		return nil
	}
	return mio.finish(o, job, preexisting(targets))
}

// parsePromptArgs reads `"PROMPT" [flags]` or `[flags] "PROMPT"`: the prompt once, trimmed.
func parsePromptArgs(fs *flag.FlagSet, args []string) (prompt string, help bool, err error) {
	flags := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		prompt, flags = args[0], args[1:]
	}
	if err := fs.Parse(flags); errors.Is(err, flag.ErrHelp) {
		return "", true, nil
	} else if err != nil {
		return "", false, err
	}
	if fs.NArg() > 0 {
		if prompt != "" {
			return "", false, errors.New("give the prompt once, in quotes")
		}
		prompt = fs.Arg(0)
		if err := fs.Parse(fs.Args()[1:]); err != nil {
			return "", false, err
		}
		if fs.NArg() > 0 {
			return "", false, errors.New("give the prompt once, in quotes")
		}
	}
	return strings.TrimSpace(prompt), false, nil
}

// videoModelsOnAir lists the video models on air, in listing order (GET /discover?modality=video).
var videoModelsOnAir = func(broker string) []string { return mediaModelsOnAir(broker, protocol.ModalityVideo) }

// submitVideo sends the job once, resending with the same key after a network error (C12).
func (mio mediaIO) submitVideo(req client.VideoRequest) (client.MediaJob, error) {
	return mio.submit(func(ctx contextT, key string) (client.MediaJob, error) { return mio.mc.SubmitVideo(ctx, req, key) })
}

// mediaHoldRe reads the broker's max_price refusal (M4): "this job holds H credits, above
// max_price M". The numbers are the broker's own, never station text.
var mediaHoldRe = regexp.MustCompile(`holds ([0-9.]+) credits, above max_price ([0-9.]+)`)

// videoRefusalWords turns a video submit refusal into a plain sentence (C8, V2). The machine codes
// decide first; station text is never printed.
func (mio mediaIO) videoRefusalWords(err error, o mediaOpts) string {
	var me *client.MediaError
	if !errors.As(err, &me) {
		return "could not reach the broker: try again shortly"
	}
	aspect := o.aspect
	if aspect == "" {
		aspect = protocol.DefaultVideoAspect
	}
	switch me.Code {
	case "no_station_resolution":
		return fmt.Sprintf("no station makes %s video of %s right now", o.resolution, o.model)
	case "no_station_audio":
		if o.audio == "false" {
			return fmt.Sprintf("no station makes silent %s video right now", o.model)
		}
		return fmt.Sprintf("no station makes %s video with sound right now", o.model)
	case "no_station_aspect":
		return fmt.Sprintf("no station makes %s video of %s right now", aspect, o.model)
	case "seconds_too_long":
		return fmt.Sprintf("no station makes %s clips that long: ask for fewer --seconds", o.model)
	case "invalid_aspect":
		return "--aspect must be 16:9, 9:16 or 1:1"
	case "invalid_resolution":
		return "--resolution must be 480p, 720p or 1080p"
	case "invalid_audio":
		return "--audio and --no-audio are the only sound choices"
	case "only_blocked":
		return "only stations you blocked serve this model right now"
	}
	msg := strings.ToLower(me.Message)
	switch me.Status {
	case http.StatusBadRequest:
		return "the broker refused the request as malformed"
	case http.StatusPaymentRequired:
		if m := mediaHoldRe.FindStringSubmatch(me.Message); m != nil {
			h, _ := strconv.ParseFloat(m[1], 64)
			c, _ := strconv.ParseFloat(m[2], 64)
			return fmt.Sprintf("this would hold %s, above the %s limit", client.FormatMediaUSD(h), client.FormatMediaUSD(c))
		}
		return "not enough credits, or above your --max"
	case http.StatusNotFound:
		return "video generation is not available on this broker"
	case http.StatusTooManyRequests:
		if strings.Contains(msg, "video jobs at once") {
			return "you already have 3 videos running; try again when one finishes"
		}
		return "too many requests; try again shortly"
	case http.StatusServiceUnavailable:
		switch {
		case strings.Contains(msg, "video generation is paused"):
			return "video generation is paused right now"
		case strings.Contains(msg, "paused for this model"):
			return "this model's media is paused right now"
		case strings.Contains(msg, "screen"):
			return "prompts cannot be checked right now; try again shortly"
		case strings.Contains(msg, "can take a job right now"):
			return "every station for " + o.model + " is busy right now; try again shortly"
		case o.model != "":
			return fmt.Sprintf("that model does not make video: no station serves %s as a video model right now", o.model)
		}
		return "no station can make video right now"
	}
	return mio.refusalWords(config{}, err, o)
}

package main

// media_share_bdd_test.go runs the CLI half of features/media/node_share.feature (media slice 4):
// `roger share <model> --media ...`, its required media prices, the one-time confirmation, the
// saved declaration and the sibling node identity, down the REAL share code. The go-live is the
// agentStart seam: "registered" means the share reached agentStart with that config. A text
// side goes through the ordinary cmdShare path against a local upstream. Scenarios this slice
// cannot run are named in mediaShareLater with the reason; the node half runs in internal/agent.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/cucumber/godog"
	"rogerai.fm/roger/v7/internal/agent"
	"rogerai.fm/roger/v7/internal/bddrun"
	"rogerai.fm/roger/v7/internal/detect"
	"rogerai.fm/roger/v7/internal/protocol"
)

const mediaNodeShareFeature = "../../features/media/node_share.feature"

// mediaShareRun are the node_share scenarios this harness runs.
var mediaShareRun = []string{
	"A share without --media is exactly today's share",
	"An image share registers an image offer with its sizes, price and minimum",
	"--modality image or video is refused with a pointer to --media",
	"The --modality error lists only the non-media modalities and names --media",
	"A media share missing any required flag refuses and names every missing one",
	"A media price or shape flag without --media is refused",
	"A flag for the other media modality is refused",
	"Shape flags are validated",
	"A price or minimum outside its range is refused before registering",
	"A media-only share refuses token prices",
	"A text-and-media share applies each price to its own offer only",
	"A text-and-media share needs a media endpoint of its own",
	"Changing a token price never changes a media price, and the other way round",
	"The first media share in a terminal shows what it will serve and asks once",
	"The confirmation shows the per-image and per-clip price with the minimum applied",
	"A video share's confirmation states its tier and the screening line",
	"Only a yes registers media",
	"Declining a text-and-media share registers neither side",
	"--yes confirms for scripts and shows the same summary without asking",
	"Outside a terminal, --media without --yes refuses",
	"The declaration is saved with the share config and restarts keep it without asking",
	"A changed declaration asks again",
	"A changed declaration from a script without --yes keeps media off",
	"--media none turns media off and is saved",
	"--media none on a media-only share leaves nothing to serve",
	"The saved declaration file is owner-only",
	"The media side registers under a sibling node identity derived from the share's own",
	"The sibling identity is stable across restarts",
	"A media-only share registers under the media identity only",
	"A broker that refuses the media registration leaves the text side on air",
	"A media share needs a signed-in owner and says so first",
	"A text-and-media share by a signed-out owner registers neither side",
	"The media endpoint must be explicit and https",
	"A declared size that does not map to the family's tiers is refused at share time",
	"The disk cap flag is validated",
	"A curated media share must set a budget",
	"The budget flag is validated",
	// video (V5)
	"A video share registers one tier with its price and minimum",
	"--audio marks the tier as carrying sound",
	"Detection suggests --audio for an upstream that always returns sound (N10)",
	"An always-audio upstream shared with --audio registers an audio tier (N10)",
	"A model not on the always-audio list may be shared silent (N10)",
	"The always-audio list matches the full model id exactly (N10)",
	"A share of image and video together is refused for now (N11)",
	"--aspects declares the shapes a video share makes",
	"--media accepts only known members, each at most once",
	"Media prices are given in people's units and stored per 1M",
}

// mediaShareLater are the CLI scenarios this slice does not run, and why.
var mediaShareLater = map[string]string{
	"One share can declare both image and video for the same model":    "@later: refused for now by N11 (founder ruling 2026-12-12)",
	"Detection may suggest media, never enable it (S5)":                "needs detection to read an upstream's output modalities (internal/detect); next slice",
	"A suggestion never registers anything by itself, even with --yes": "same as the detection suggestion",
	"Detection never adds --media to a saved share config":             "same as the detection suggestion",
	"The operator handles one command and one process":                 "needs `roger share status` for media (next slice)",
	"Media offers on one machine do not disturb its other shares":      "needs two roger processes on one machine; the in-process half is the media-refused scenario",
}

type mediaShareState struct {
	t         *testing.T
	cfg       config
	tty       bool
	answers   string
	out       strings.Builder
	err       error
	started   []agent.Config
	refuse    string // the media registration error the stub broker gives ("" accepts)
	chatUp    *httptest.Server
	saved     MediaDecl
	model     string
	textImage bool
}

func (s *mediaShareState) reset() {
	if s.chatUp != nil {
		s.chatUp.Close()
	}
	*s = mediaShareState{t: s.t, tty: false}
	s.t.Setenv("XDG_CONFIG_HOME", s.t.TempDir())
	s.t.Setenv("HOME", s.t.TempDir())
	s.chatUp = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"m"}]}`))
	}))
	s.cfg = config{Broker: "https://b", User: "u", Station: "acme"}
	_ = saveConfig(s.cfg)
}

// mapURLs points the spec's text endpoints at the local chat upstream; media endpoints are
// never contacted at share time, so they stay as written.
func (s *mediaShareState) mapURLs(args string) string {
	for _, from := range []string{"https://openrouter.ai/api/v1/chat/completions", "http://127.0.0.1:8060/v1", "https://u/v1"} {
		args = strings.ReplaceAll(args, from, s.chatUp.URL+"/v1")
	}
	// The spec writes the key as a placeholder "k"; a real share refuses a key that short
	// (tower_upstream_key.feature), so a long one stands in for it.
	return regexp.MustCompile(`--upstream-key k\b`).ReplaceAllString(args, "--upstream-key "+testMediaKey)
}

const testMediaKey = "sk-test-media-key-0123456789"

var errTextStub = errors.New("stub: text side on air")

// share runs `roger share <args>` with the go-live seam: a media config is accepted (or refused
// by the stub broker), a text config ends the run once it reaches the broker.
func (s *mediaShareState) share(args string) {
	origStart, origBlock, origFull, origProbe := agentStart, shareBlock, detectFull, detectProbeKey
	origPre := sharePreflight
	agentStart = func(c agent.Config) (*agent.Session, error) {
		s.started = append(s.started, c)
		if protocol.IsMedia(c.Modality) {
			if s.refuse != "" {
				return nil, errors.New(s.refuse)
			}
			return &agent.Session{}, nil
		}
		return nil, errTextStub
	}
	shareBlock = func() {}
	detectFull = func(...string) ([]detect.Found, []string) { return nil, nil }
	detectProbeKey = func(string, string) (detect.Found, detect.Status) { return detect.Found{}, detect.Unreachable }
	sharePreflight = func() detect.Preflight { return detect.Preflight{} }
	defer func() {
		agentStart, shareBlock, detectFull, detectProbeKey, sharePreflight = origStart, origBlock, origFull, origProbe, origPre
	}()
	s.out.Reset()
	cfg := loadConfig()
	cfg.Broker, cfg.Station = s.cfg.Broker, firstNonEmpty(s.cfg.Station, cfg.Station)
	argv := splitArgs(s.mapURLs(args))
	if wantsMediaShare(cfg, argv) {
		s.err = shareMedia(cfg, argv, mediaShareIO{interactive: s.tty, in: bufio.NewReader(strings.NewReader(s.answers)), out: &s.out})
	} else {
		s.err = cmdShare(cfg, argv)
	}
	if errors.Is(s.err, errTextStub) {
		s.err = nil
	}
}

func (s *mediaShareState) media() []agent.Config {
	var out []agent.Config
	for _, c := range s.started {
		if protocol.IsMedia(c.Modality) {
			out = append(out, c)
		}
	}
	return out
}

func (s *mediaShareState) text() []agent.Config {
	var out []agent.Config
	for _, c := range s.started {
		if !protocol.IsMedia(c.Modality) {
			out = append(out, c)
		}
	}
	return out
}

// --- complete shares, by modality --------------------------------------------------------

const (
	completeImage     = "--media image --sizes 1024x1024 --price-per-mp 0.007 --min-per-image 0.03 --upstream https://openrouter.ai/api/v1/images --upstream-key k"
	completeVideo     = "--media video --resolution 720p --max-seconds 10 --price-per-second 0.14 --min-per-clip 0.5 --upstream https://openrouter.ai/api/v1/videos --upstream-key k"
	completeTextImage = "--media text,image --upstream https://openrouter.ai/api/v1/chat/completions --media-upstream https://openrouter.ai/api/v1/images --price-in 0.5 --price-out 3 --sizes 1024x1024 --price-per-mp 0.06 --min-per-image 0.07 --upstream-key k"
)

func complete(modality string) string {
	switch modality {
	case "video":
		return completeVideo
	case "text,image":
		return completeTextImage
	}
	return completeImage
}

// withFlag replaces a flag's value in a complete share (or adds it).
func withFlag(args, flag, value string) string {
	re := regexp.MustCompile(regexp.QuoteMeta(flag) + ` \S+`)
	if re.MatchString(args) {
		return re.ReplaceAllLiteralString(args, flag+" "+value)
	}
	return args + " " + flag + " " + value
}

// --- steps -----------------------------------------------------------------------------

func (s *mediaShareState) loggedIn(name string) error {
	writeAuth(s.t)
	s.cfg.Station = strings.TrimPrefix(name, "@")
	return nil
}

func (s *mediaShareState) loggedInTTY(name string) error {
	s.tty = true
	return s.loggedIn(name)
}

func (s *mediaShareState) loggedInNoTTY(name string) error {
	s.tty = false
	return s.loggedIn(name)
}

func (s *mediaShareState) notLoggedIn() error {
	_ = os.Remove(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "rogerai", "auth.json"))
	return nil
}

func (s *mediaShareState) runs(args string) error {
	s.share(args)
	return nil
}

func (s *mediaShareState) exitsNonZero() error {
	if s.err == nil {
		return fmt.Errorf("the command succeeded:\n%s", s.out.String())
	}
	return nil
}

func (s *mediaShareState) says(msg string) error {
	all := s.out.String()
	if s.err != nil {
		all += "\n" + s.err.Error()
	}
	if !strings.Contains(all, msg) {
		return fmt.Errorf("the output does not say %q:\n%s", msg, all)
	}
	return nil
}

func (s *mediaShareState) nothingRegistered() error {
	if len(s.started) != 0 {
		return fmt.Errorf("registered %d offers", len(s.started))
	}
	return nil
}

func (s *mediaShareState) oneTextOffer(model string) error {
	t := s.text()
	if len(t) != 1 || len(s.media()) != 0 || t[0].Model != model || strings.HasSuffix(t[0].NodeID, "-media") {
		return fmt.Errorf("started %+v", s.started)
	}
	b, _ := json.Marshal(agentOffer(t[0]))
	for _, k := range []string{"sizes", "min_per_image", "resolution", "max_seconds", "min_per_clip", "audio"} {
		if strings.Contains(string(b), `"`+k+`"`) {
			return fmt.Errorf("the text offer carries %s: %s", k, b)
		}
	}
	return nil
}

// agentOffer is the offer a config registers.
func agentOffer(c agent.Config) protocol.ModelOffer {
	return protocol.ModelOffer{Model: c.Model, Modality: c.Modality, PriceIn: c.PriceIn, PriceOut: c.PriceOut,
		Sizes: c.MediaSizes, MinPerImage: c.MinPerImage, Resolution: c.Resolution, Audio: c.Audio,
		MaxSeconds: c.MaxSeconds, MinPerClip: c.MinPerClip, Aspects: c.Aspects}
}

func (s *mediaShareState) noMediaNoSibling() error {
	for _, c := range s.started {
		if protocol.IsMedia(c.Modality) || strings.HasSuffix(c.NodeID, "-media") {
			return fmt.Errorf("media registered: %+v", c)
		}
	}
	return nil
}

func (s *mediaShareState) registersOffer(model, modality string) error {
	if s.err != nil {
		return s.err
	}
	for _, c := range s.started {
		if c.Model == model && c.Modality == modality {
			return nil
		}
	}
	return fmt.Errorf("no %s offer for %s in %+v", modality, model, s.started)
}

func (s *mediaShareState) sizesAre(a, b string) error {
	m := s.media()
	if len(m) != 1 || !slices.Equal(m[0].MediaSizes, []string{a, b}) {
		return fmt.Errorf("sizes %+v", m)
	}
	return nil
}

func (s *mediaShareState) imagePrices(out float64, min float64) error {
	m := s.media()
	if len(m) != 1 {
		return fmt.Errorf("%d media offers", len(m))
	}
	o := agentOffer(m[0])
	if o.PriceOut != out || o.MinPerImage == nil || *o.MinPerImage != min || o.PriceIn != 0 {
		return fmt.Errorf("price_out %v min %v price_in %v", o.PriceOut, o.MinPerImage, o.PriceIn)
	}
	return nil
}

func (s *mediaShareState) noTextFor(model string) error {
	for _, c := range s.text() {
		if c.Model == model {
			return fmt.Errorf("a text offer for %s was registered", model)
		}
	}
	return nil
}

func (s *mediaShareState) listsModalities() error {
	if err := s.exitsNonZero(); err != nil {
		return err
	}
	msg := s.err.Error()
	for _, m := range []string{"tts", "stt", "search"} {
		if !strings.Contains(msg, m) {
			return fmt.Errorf("%q does not list %s", msg, m)
		}
	}
	if strings.Contains(msg, "image") || strings.Contains(msg, "video") {
		return fmt.Errorf("%q lists a media modality", msg)
	}
	return nil
}

func (s *mediaShareState) saysMediaDeclared() error {
	if !strings.Contains(s.err.Error(), "generated media is declared with --media") {
		return fmt.Errorf("%q", s.err)
	}
	return nil
}

var requiredFlags = []string{"--sizes", "--price-per-mp", "--min-per-image", "--resolution", "--max-seconds", "--price-per-second", "--min-per-clip"}

func (s *mediaShareState) namesExactly(list string) error {
	if s.err == nil {
		return errors.New("no error")
	}
	want := regexp.MustCompile(`--[a-z-]+`).FindAllString(list, -1)
	msg := s.err.Error()
	for _, f := range requiredFlags {
		named := regexp.MustCompile(regexp.QuoteMeta(f) + `\b`).MatchString(msg)
		if named != slices.Contains(want, f) {
			return fmt.Errorf("%q: named %s = %v, want the set %v", msg, f, named, want)
		}
	}
	return nil
}

func (s *mediaShareState) completeAlsoPasses(declared, flag string) error {
	s.share("m " + complete(declared) + " --yes " + flag)
	return nil
}

func (s *mediaShareState) completeOfAlsoPasses(declared, model, flag string) error {
	s.share(model + " " + complete(declared) + " --yes " + flag)
	return nil
}

func (s *mediaShareState) completeWhose(flag, value string) error {
	modality := "image"
	if flag == "--resolution" || flag == "--max-seconds" {
		modality = "video"
	}
	return s.completeModalityWhose(modality, flag, value)
}

func (s *mediaShareState) completeModalityWhose(modality, flag, value string) error {
	if value == "9 sizes" {
		value = "256x256,264x264,272x272,280x280,288x288,296x296,304x304,312x312,320x320"
	}
	args := complete(modality) + " --yes"
	if value == "" {
		args = regexp.MustCompile(regexp.QuoteMeta(flag)+` \S+`).ReplaceAllLiteralString(args, flag)
		args = strings.Replace(args, flag, flag+"=", 1)
	} else {
		args = withFlag(args, flag, value)
	}
	s.share("m " + args)
	return nil
}

func (s *mediaShareState) namesLimit() error {
	if s.err == nil || !strings.Contains(s.err.Error(), "from 0 to") {
		return fmt.Errorf("the message names no limit: %v", s.err)
	}
	return nil
}

func (s *mediaShareState) textPrices(in, out float64) error {
	t := s.text()
	if len(t) != 1 || t[0].PriceIn != in || t[0].PriceOut != out {
		return fmt.Errorf("text %+v", t)
	}
	return nil
}

func (s *mediaShareState) imageOfferPrices(out, min float64) error { return s.imagePrices(out, min) }

func (s *mediaShareState) noCrossPrices() error {
	m, t := s.media(), s.text()
	if len(m) != 1 || len(t) != 1 {
		return fmt.Errorf("media %d text %d", len(m), len(t))
	}
	if m[0].PriceIn != 0 {
		return fmt.Errorf("the image offer carries price_in %v", m[0].PriceIn)
	}
	if len(t[0].MediaSizes) > 0 || t[0].MinPerImage != nil {
		return errors.New("the text offer carries a media field")
	}
	return nil
}

func (s *mediaShareState) completeWithout(flag string) error {
	args := strings.Replace(completeTextImage, " --media-upstream https://openrouter.ai/api/v1/images", "", 1)
	s.share("m " + args + " --yes")
	return nil
}

func (s *mediaShareState) runningTextAndMedia(model string) error {
	writeAuth(s.t)
	s.model = model
	s.share(model + " " + completeTextImage + " --yes")
	if s.err != nil || len(s.media()) != 1 {
		return fmt.Errorf("the first share failed: %v", s.err)
	}
	return nil
}

func (s *mediaShareState) changesPriceOut() error {
	before := s.media()[0]
	s.started = nil
	s.tty = false
	s.share(s.model + " --price-out 4 --price-in 0.5 --upstream-key k")
	if s.err != nil {
		return s.err
	}
	after := s.media()
	if len(after) != 1 || after[0].PriceOut != before.PriceOut || *after[0].MinPerImage != *before.MinPerImage {
		return fmt.Errorf("media changed: %+v", after)
	}
	if t := s.text(); len(t) != 1 || t[0].PriceOut != 4 {
		return fmt.Errorf("text %+v", t)
	}
	return nil
}

func (s *mediaShareState) noAskAgain() error {
	if strings.Contains(s.out.String(), "Serve generated media") || strings.Contains(s.out.String(), "This share will serve") {
		return fmt.Errorf("asked again:\n%s", s.out.String())
	}
	return nil
}

func (s *mediaShareState) terminalShows(doc *godog.DocString) error {
	if len(s.started) != 0 {
		return errors.New("something was registered before the answer")
	}
	want := strings.TrimSpace(doc.Content)
	got := strings.TrimSpace(s.out.String())
	if got != want {
		return fmt.Errorf("the terminal shows:\n%s\n\nwant:\n%s", got, want)
	}
	return nil
}

func (s *mediaShareState) completeWithPrice(modality, price string) error {
	args := complete(modality)
	for _, f := range regexp.MustCompile(`(--[a-z-]+) (\S+)`).FindAllStringSubmatch(price, -1) {
		args = withFlag(args, f[1], f[2])
	}
	s.share("m " + args + " --yes")
	return nil
}

// --- video shares (V5) --------------------------------------------------------------------

func (s *mediaShareState) oneMedia() (agent.Config, error) {
	if s.err != nil {
		return agent.Config{}, s.err
	}
	m := s.media()
	if len(m) != 1 {
		return agent.Config{}, fmt.Errorf("%d media offers", len(m))
	}
	return m[0], nil
}

func (s *mediaShareState) videoOffer(model, res, audio string, secs int) error {
	c, err := s.oneMedia()
	if err != nil {
		return err
	}
	o := agentOffer(c)
	if o.Model != model || o.Modality != protocol.ModalityVideo || o.Resolution != res || fmt.Sprint(o.Audio) != audio || o.MaxSeconds != secs {
		return fmt.Errorf("offer %+v", o)
	}
	if e := o.OfferError(); e != "" {
		return errors.New(e)
	}
	return nil
}

func (s *mediaShareState) videoPrices(out, min float64) error {
	c, err := s.oneMedia()
	if err != nil {
		return err
	}
	if c.PriceOut != out || c.MinPerClip == nil || *c.MinPerClip != min || c.PriceIn != 0 {
		return fmt.Errorf("price_out %v min %v price_in %v", c.PriceOut, c.MinPerClip, c.PriceIn)
	}
	return nil
}

func (s *mediaShareState) offerAudio(audio string) error {
	c, err := s.oneMedia()
	if err != nil {
		return err
	}
	if fmt.Sprint(c.Audio) != audio {
		return fmt.Errorf("audio %v", c.Audio)
	}
	return nil
}

func (s *mediaShareState) alwaysAudioHolds(model string) error {
	if !agent.AlwaysAudioVideo(model) {
		return fmt.Errorf("%s is not on the list", model)
	}
	return nil
}

func (s *mediaShareState) notOnList(a, b, c string) error {
	for _, m := range []string{a, b, c} {
		if agent.AlwaysAudioVideo(m) {
			return fmt.Errorf("%s is on the list", m)
		}
	}
	return nil
}

const everyImageVideoFlag = "--sizes 1024x1024 --price-per-mp 0.007 --min-per-image 0.03 --resolution 720p --max-seconds 10 --price-per-second 0.14 --min-per-clip 0.5"

func (s *mediaShareState) shareImageVideo(model, value string) error {
	args := model + " --media " + value + " " + everyImageVideoFlag + " --upstream-key k --yes"
	if strings.Contains(value, "text") {
		args += " --upstream https://u/v1 --media-upstream https://openrouter.ai/api/v1/images --price-in 0.1 --price-out 0.4"
	} else {
		args += " --upstream https://openrouter.ai/api/v1/images"
	}
	s.share(args)
	return nil
}

// knownMembers runs a share with --media VALUE and the flags its known members need.
func (s *mediaShareState) knownMembers(value string) error {
	members := strings.Split(value, ",")
	has := func(m string) bool { return slices.Contains(members, m) }
	args := "m --media \"" + value + "\" --upstream-key k --yes"
	if has("image") {
		args += " --sizes 1024x1024 --price-per-mp 0.007 --min-per-image 0.03"
	}
	if has("video") {
		args += " --resolution 720p --max-seconds 10 --price-per-second 0.14 --min-per-clip 0.5"
	}
	mediaUp := "https://openrouter.ai/api/v1/images"
	if has("video") && !has("image") {
		mediaUp = "https://openrouter.ai/api/v1/videos"
	}
	switch {
	case has("text") || has("none"):
		args += " --upstream https://u/v1 --price-in 0.1 --price-out 0.4"
		if !has("none") {
			args += " --media-upstream " + mediaUp
		}
	default:
		args += " --upstream " + mediaUp
	}
	s.share(args)
	return nil
}

func (s *mediaShareState) videoWithAspects(model, res, flag string) error {
	args := model + " --media video --resolution " + res + " --max-seconds 10 --price-per-second 0.14 --min-per-clip 0.5 --upstream https://openrouter.ai/api/v1/videos --upstream-key k --yes"
	if flag != "no --aspects" {
		args += " " + flag
	}
	s.share(args)
	return nil
}

func (s *mediaShareState) listsAspects(list string) error {
	c, err := s.oneMedia()
	if err != nil {
		return err
	}
	want := quotedOf(list)
	if !slices.Equal(c.Aspects, want) {
		return fmt.Errorf("aspects %v, want %v", c.Aspects, want)
	}
	return s.videoOffer(c.Model, c.Resolution, fmt.Sprint(c.Audio), c.MaxSeconds)
}

func (s *mediaShareState) registeredPriceOut(v float64) error {
	c, err := s.oneMedia()
	if err != nil {
		return err
	}
	if c.PriceOut != v {
		return fmt.Errorf("price_out %v", c.PriceOut)
	}
	return nil
}

func (s *mediaShareState) registeredMin(field string, v float64) error {
	c, err := s.oneMedia()
	if err != nil {
		return err
	}
	p := c.MinPerImage
	if field == "min_per_clip" {
		p = c.MinPerClip
	}
	if p == nil || *p != v {
		return fmt.Errorf("%s %v", field, p)
	}
	return nil
}

func (s *mediaShareState) registeredPriceIn0() error {
	c, err := s.oneMedia()
	if err != nil {
		return err
	}
	if c.PriceIn != 0 {
		return fmt.Errorf("price_in %v", c.PriceIn)
	}
	return nil
}

func (s *mediaShareState) confirmationShows(line string) error {
	if !strings.Contains(s.out.String(), line) {
		return fmt.Errorf("the confirmation does not show %q:\n%s", line, s.out.String())
	}
	return nil
}

func (s *mediaShareState) videoAt(model, res string, secs int) error {
	args := fmt.Sprintf("%s --media video --resolution %s --max-seconds %d --price-per-second 0.14 --min-per-clip 0.5 --upstream https://openrouter.ai/api/v1/videos --upstream-key k", model, res, secs)
	s.share(args)
	return nil
}

func (s *mediaShareState) firstConfirmation() error {
	writeAuth(s.t)
	s.tty = true
	return nil
}

func (s *mediaShareState) answerWith(a string) error {
	s.answers = a + "\n"
	if s.textImage {
		s.share("m " + completeTextImage)
		return nil
	}
	s.share("m " + completeImage)
	return nil
}

func (s *mediaShareState) answerOutcome(outcome string) error {
	if outcome == "the media offer is registered" {
		if s.err != nil || len(s.media()) != 1 {
			return fmt.Errorf("err %v, %d media", s.err, len(s.media()))
		}
		return nil
	}
	if s.err == nil || len(s.started) != 0 {
		return fmt.Errorf("err %v, started %d", s.err, len(s.started))
	}
	return nil
}

func (s *mediaShareState) firstTextImageConfirmation() error {
	writeAuth(s.t)
	s.tty, s.textImage = true, true
	return nil
}

func (s *mediaShareState) answersN(a string) error {
	s.answers = a + "\n"
	s.share("m " + completeTextImage)
	return nil
}

func (s *mediaShareState) neitherRegistered() error { return s.nothingRegistered() }

func (s *mediaShareState) completeWithYes() error {
	s.share("m " + completeImage + " --yes")
	return nil
}

func (s *mediaShareState) summaryOnce() error {
	if n := strings.Count(s.out.String(), "This share will serve"); n != 1 {
		return fmt.Errorf("summary printed %d times", n)
	}
	return nil
}

func (s *mediaShareState) registeredNoQuestion() error {
	if strings.Contains(s.out.String(), "[y/N]") || len(s.media()) != 1 {
		return fmt.Errorf("asked or not registered:\n%s", s.out.String())
	}
	return nil
}

func (s *mediaShareState) completeWithoutYes() error {
	s.share("m " + completeImage)
	return nil
}

func (s *mediaShareState) confirmedShare(model string) error {
	writeAuth(s.t)
	s.model = model
	s.share(model + " " + completeImage + " --yes")
	if s.err != nil {
		return s.err
	}
	s.saved = loadConfig().Media[model]
	s.started = nil
	return nil
}

func (s *mediaShareState) confirmedShareAt(model string, perMP, min float64) error {
	return s.confirmedShare(model)
}

func (s *mediaShareState) confirmedAny() error { return s.confirmedShare("qwen/qwen-image-3") }

func (s *mediaShareState) restartsSaved() error {
	s.tty = false
	s.share(s.model + " --upstream-key k")
	return nil
}

func (s *mediaShareState) sameOffer() error {
	if s.err != nil {
		return s.err
	}
	m := s.media()
	if len(m) != 1 || !slices.Equal(m[0].MediaSizes, s.saved.Sizes) || m[0].PriceOut != *s.saved.PricePerMP*1e6 || *m[0].MinPerImage != *s.saved.MinPerImage {
		return fmt.Errorf("restart registered %+v, saved %+v", m, s.saved)
	}
	return nil
}

func (s *mediaShareState) noConfirmation() error { return s.noAskAgain() }

func (s *mediaShareState) restartsWith(change string) error {
	s.tty = true
	s.answers = "" // shown, not yet answered
	args := s.model + " --upstream-key k"
	switch change {
	case "--media image,video and the video flags":
		args += " --media image,video --resolution 720p --max-seconds 10 --price-per-second 0.14 --min-per-clip 0.5"
	default:
		args += " " + change
	}
	s.share(args)
	return nil
}

func (s *mediaShareState) shownAgain() error {
	if !strings.Contains(s.out.String(), "This share will serve") || len(s.media()) != 0 {
		return fmt.Errorf("confirmation not shown before registering:\n%s (media %d)", s.out.String(), len(s.media()))
	}
	return nil
}

func (s *mediaShareState) serviceRestart() error {
	s.tty = false
	s.share(s.model + " --upstream-key k --min-per-image 0.02")
	return nil
}

func (s *mediaShareState) savedUnchanged() error {
	if got := loadConfig().Media[s.model]; !sameDeclaration(got, s.saved) {
		return fmt.Errorf("saved %+v, was %+v", got, s.saved)
	}
	return nil
}

func (s *mediaShareState) confirmedTextImage(model string) error {
	writeAuth(s.t)
	s.model = model
	s.share(model + " " + completeTextImage + " --yes")
	if s.err != nil {
		return s.err
	}
	s.started = nil
	return nil
}

func (s *mediaShareState) restartsNone() error {
	s.share(s.model + " --media none --upstream-key k")
	return nil
}

func (s *mediaShareState) siblingGone() error {
	if len(s.media()) != 0 {
		return errors.New("the media offer registered again")
	}
	return nil
}

func (s *mediaShareState) textStays() error {
	if t := s.text(); len(t) != 1 || t[0].Model != s.model {
		return fmt.Errorf("text %+v err %v", t, s.err)
	}
	return nil
}

func (s *mediaShareState) noSavedMedia() error {
	if _, ok := loadConfig().Media[s.model]; ok {
		return errors.New("the declaration is still saved")
	}
	s.started = nil
	s.share(s.model + " --upstream-key k")
	return s.siblingGone()
}

func (s *mediaShareState) nothingLeft() error {
	if s.err == nil || !strings.Contains(s.err.Error(), "nothing left to share") {
		return fmt.Errorf("err %v", s.err)
	}
	return nil
}

func (s *mediaShareState) declarationSaved() error { return s.confirmedShare("qwen/qwen-image-3") }

func (s *mediaShareState) ownerOnly() error {
	fi, err := os.Stat(configPath())
	if err != nil {
		return err
	}
	if fi.Mode().Perm() != 0o600 {
		return fmt.Errorf("config mode %v", fi.Mode().Perm())
	}
	return nil
}

func (s *mediaShareState) noKeySaved() error {
	b, _ := os.ReadFile(configPath())
	var raw map[string]json.RawMessage
	_ = json.Unmarshal(b, &raw)
	if strings.Contains(string(raw["share_media"]), `"k"`) || strings.Contains(string(raw["share_media"]), "key") {
		return fmt.Errorf("the media declaration holds a key: %s", raw["share_media"])
	}
	return nil
}

func (s *mediaShareState) confirmedTextMediaNode(model, node string) error {
	writeAuth(s.t)
	s.share(model + " " + completeTextImage + " --yes")
	return s.err
}

func (s *mediaShareState) textUnder(node string) error {
	for _, c := range s.text() {
		if c.NodeID == node {
			return nil
		}
	}
	return fmt.Errorf("no text offer under %s: %+v", node, s.started)
}

func (s *mediaShareState) imageUnder(node string) error {
	for _, c := range s.media() {
		if c.NodeID == node && c.Modality == protocol.ModalityImage {
			return nil
		}
	}
	return fmt.Errorf("no image offer under %s: %+v", node, s.started)
}

func (s *mediaShareState) noMixed() error {
	byNode := map[string][]string{}
	for _, c := range s.started {
		byNode[c.NodeID] = append(byNode[c.NodeID], c.Modality)
	}
	for n, ms := range byNode {
		media := slices.ContainsFunc(ms, protocol.IsMedia)
		other := slices.ContainsFunc(ms, func(m string) bool { return !protocol.IsMedia(m) })
		if media && other {
			return fmt.Errorf("node %s registers media and non-media", n)
		}
	}
	return nil
}

func (s *mediaShareState) mediaIdentity(node string) error {
	writeAuth(s.t)
	s.model = "m"
	s.share("m " + completeTextImage + " --yes")
	return s.imageUnder(node)
}

func (s *mediaShareState) shareRestarts() error {
	s.started = nil
	s.share(s.model + " --upstream-key k")
	return s.err
}

func (s *mediaShareState) confirmedImageNode(model, node string) error {
	writeAuth(s.t)
	s.cfg.Station = "house"
	s.share(model + " " + completeImage + " --yes")
	return s.err
}

func (s *mediaShareState) nothingUnder(node string) error {
	for _, c := range s.started {
		if c.NodeID == node {
			return fmt.Errorf("registered under %s", node)
		}
	}
	return nil
}

func (s *mediaShareState) brokerRefuses() error {
	writeAuth(s.t)
	s.refuse = "unknown modality image"
	return nil
}

func (s *mediaShareState) confirmedTextMedia() error {
	writeAuth(s.t)
	s.share("m " + completeTextImage + " --yes")
	return nil
}

func (s *mediaShareState) textOnAir() error {
	if s.err != nil || len(s.text()) != 1 {
		return fmt.Errorf("err %v text %d", s.err, len(s.text()))
	}
	return nil
}

func (s *mediaShareState) reportsRefused() error {
	if !strings.Contains(s.out.String(), "unknown modality image") {
		return fmt.Errorf("the refusal is not reported:\n%s", s.out.String())
	}
	return nil
}

func (s *mediaShareState) beforeAnyCheck() error {
	if !strings.Contains(s.err.Error(), "signed-in owner") || len(s.started) != 0 {
		return fmt.Errorf("%v", s.err)
	}
	// The same command with a bad size still answers the login first.
	s.share("m --media image --sizes 12x12 --price-per-mp nope --upstream http://u/images --yes")
	if s.err == nil || !strings.Contains(s.err.Error(), "signed-in owner") {
		return fmt.Errorf("a flag check came first: %v", s.err)
	}
	return nil
}

func (s *mediaShareState) completeShare(modality string) error {
	s.share("m " + complete(modality) + " --yes")
	return nil
}

func (s *mediaShareState) loginMessage() error {
	if s.err == nil || !strings.Contains(s.err.Error(), "run `roger login` first") {
		return fmt.Errorf("err %v", s.err)
	}
	return nil
}

func (s *mediaShareState) completeWithUpstream(up string) error {
	args := strings.Replace(completeImage, "--upstream https://openrouter.ai/api/v1/images", "", 1)
	if up != "" {
		args += " --upstream " + up
	}
	s.share("m " + args + " --yes")
	return nil
}

func (s *mediaShareState) commandOutcome(outcome string) error {
	switch {
	case outcome == "starts with no media offer":
		if s.err != nil || len(s.media()) != 0 {
			return fmt.Errorf("err %v, media %d", s.err, len(s.media()))
		}
		return nil
	case strings.HasPrefix(outcome, "starts"):
		if s.err != nil || len(s.media()) != 1 {
			return fmt.Errorf("err %v, media %d", s.err, len(s.media()))
		}
		if strings.Contains(outcome, "default") && s.media()[0].Media == nil {
			return errors.New("no media store")
		}
		return nil
	case outcome == "exits non-zero":
		return s.exitsNonZero()
	case strings.HasPrefix(outcome, "exits non-zero naming "):
		if err := s.exitsNonZero(); err != nil {
			return err
		}
		named := strings.TrimPrefix(outcome, "exits non-zero naming ")
		return s.says(named) // the member, in quotes, as the refusal names it
	case strings.HasPrefix(outcome, "exits non-zero: "):
		if err := s.exitsNonZero(); err != nil {
			return err
		}
		return s.says(strings.TrimPrefix(outcome, "exits non-zero: "))
	}
	return godog.ErrPending
}

func (s *mediaShareState) sharesWith(model, flags string) error {
	s.share(model + " " + flags + " --price-per-mp 0.01 --min-per-image 0.01 --upstream https://openrouter.ai/api/v1/images --upstream-key k --yes")
	return nil
}

func (s *mediaShareState) exitsBeforeRegistering() error {
	if err := s.exitsNonZero(); err != nil {
		return err
	}
	return s.nothingRegistered()
}

func (s *mediaShareState) namesSizeTiers(size, tiers string) error {
	if err := s.says(size); err != nil {
		return err
	}
	return s.says(tiers)
}

func (s *mediaShareState) diskCap(v string) error {
	writeAuth(s.t) // the scenario is about the flag; a media share has a signed-in owner (P8)
	args := completeImage + " --yes"
	if v != "" {
		args += " --media-disk-cap " + v
	}
	s.share("m " + args)
	return nil
}

func (s *mediaShareState) curatedNoBudget() error {
	s.share("m " + completeImage + " --curated openrouter --yes")
	return nil
}

func (s *mediaShareState) budgetFlag(v string) error {
	writeAuth(s.t)
	s.share("m " + completeImage + " --yes --daily-budget " + v)
	return nil
}

func mediaShareSteps(sc *godog.ScenarioContext, s *mediaShareState) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		s.reset()
		return ctx, nil
	})
	sc.Step(`^roger is logged in as "([^"]*)"$`, s.loggedIn)
	sc.Step(`^roger is logged in as "([^"]*)" in an interactive terminal$`, s.loggedInTTY)
	sc.Step(`^roger is logged in as "([^"]*)" with no interactive terminal$`, s.loggedInNoTTY)
	sc.Step(`^roger is not logged in$`, s.notLoggedIn)
	sc.Step(`^the provider runs "roger share (.*)"$`, s.runs)
	sc.Step(`^the node registers one text offer "([^"]*)" exactly as a broker built before media expects$`, s.oneTextOffer)
	sc.Step(`^no media offer and no sibling node identity is registered$`, s.noMediaNoSibling)
	sc.Step(`^the node registers an offer "([^"]*)" with modality "([^"]*)"$`, s.registersOffer)
	sc.Step(`^the offer's sizes are "([^"]*)" then "([^"]*)"$`, s.sizesAre)
	sc.Step(`^its price_out is (\d+) per 1,000,000 megapixels, its min_per_image is ([\d.]+) and its price_in is 0$`, s.imagePrices)
	sc.Step(`^no text offer is registered for "([^"]*)"$`, s.noTextFor)
	sc.Step(`^the command exits non-zero$`, s.exitsNonZero)
	sc.Step(`^the message says "([^"]*)"$`, s.says)
	sc.Step(`^nothing is registered$`, s.nothingRegistered)
	sc.Step(`^the message lists tts, stt and search as the modalities --modality accepts$`, s.listsModalities)
	sc.Step(`^it says generated media is declared with --media$`, s.saysMediaDeclared)
	sc.Step(`^the message names exactly (.*)$`, s.namesExactly)
	sc.Step(`^the provider runs a complete "--media ([a-z,]+)" share that also passes "([^"]*)"$`, s.completeAlsoPasses)
	sc.Step(`^the provider runs a complete "--media ([a-z,]+)" share of "([^"]*)" that also passes "([^"]*)"$`, s.completeOfAlsoPasses)
	sc.Step(`^the provider runs a complete media share whose (\S+) is (.*)$`, s.completeWhose)
	sc.Step(`^the provider runs a complete "--media (image|video)" share whose (\S+) is (.*)$`, s.completeModalityWhose)
	sc.Step(`^the message names the limit$`, s.namesLimit)
	sc.Step(`^the text offer's price_in is ([\d.]+) and price_out is ([\d.]+) per 1,000,000 tokens$`, s.textPrices)
	sc.Step(`^the image offer's price_out is (\d+) per 1,000,000 megapixels, min_per_image ([\d.]+) and price_in 0$`, s.imageOfferPrices)
	sc.Step(`^the image offer carries no token price and the text offer carries no media field$`, s.noCrossPrices)
	sc.Step(`^the provider runs a complete "--media text,image" share without (--media-upstream)$`, s.completeWithout)
	sc.Step(`^a running text-and-media share of "([^"]*)"$`, s.runningTextAndMedia)
	sc.Step(`^the owner changes only --price-out and restarts the share$`, s.changesPriceOut)
	sc.Step(`^the image offer's price_out and min_per_image are unchanged$`, func() error { return nil })
	sc.Step(`^the media declaration is not asked to be confirmed again$`, s.noAskAgain)
	sc.Step(`^before anything is registered the terminal shows:$`, s.terminalShows)
	sc.Step(`^nothing is registered until the provider answers$`, s.nothingRegistered)
	sc.Step(`^the provider runs a complete "--media (image|video)" share with "([^"]*)"$`, s.completeWithPrice)
	sc.Step(`^the confirmation shows "([^"]*)"$`, s.confirmationShows)
	sc.Step(`^the provider runs a complete "--media video" share of "([^"]*)" at (\S+), max (\d+) seconds, without audio$`, s.videoAt)
	sc.Step(`^it shows "([^"]*)"$`, s.confirmationShows)
	sc.Step(`^the first media confirmation is on screen$`, s.firstConfirmation)
	sc.Step(`^the provider answers "([^"]*)"$`, s.answerWith)
	sc.Step(`^(the media offer is registered|nothing is registered and the command exits non-zero)$`, s.answerOutcome)
	sc.Step(`^the first confirmation for a "--media text,image" share is on screen$`, s.firstTextImageConfirmation)
	sc.Step(`^neither the text offer nor the image offer is registered$`, s.neitherRegistered)
	sc.Step(`^the provider runs a complete "--media image" share with --yes$`, s.completeWithYes)
	sc.Step(`^the summary is printed once$`, s.summaryOnce)
	sc.Step(`^the media offer is registered without a question$`, s.registeredNoQuestion)
	sc.Step(`^the provider runs a complete "--media image" share without --yes$`, s.completeWithoutYes)
	sc.Step(`^a confirmed "--media image" share of "([^"]*)"$`, s.confirmedShare)
	sc.Step(`^the share restarts from its saved config, by the owner or by a service manager$`, s.restartsSaved)
	sc.Step(`^the same image offer is registered with the same sizes, price and minimum$`, s.sameOffer)
	sc.Step(`^no confirmation is asked$`, s.noConfirmation)
	sc.Step(`^a confirmed and saved "--media image" share of "([^"]*)" at ([\d.]+) per MP, minimum ([\d.]+)$`, s.confirmedShareAt)
	sc.Step(`^the owner restarts it with (.*) in an interactive terminal$`, s.restartsWith)
	sc.Step(`^the confirmation is shown again before anything new is registered$`, s.shownAgain)
	sc.Step(`^a confirmed and saved "--media image" share$`, s.confirmedAny)
	sc.Step(`^a service manager restarts it with --min-per-image 0\.02 and no --yes and no terminal$`, s.serviceRestart)
	sc.Step(`^the saved declaration is unchanged$`, s.savedUnchanged)
	sc.Step(`^a confirmed and saved "--media text,image" share of "([^"]*)"$`, s.confirmedTextImage)
	sc.Step(`^a confirmed and saved "--media image" share of "([^"]*)"$`, s.confirmedShare)
	sc.Step(`^the owner restarts it with --media none$`, s.restartsNone)
	sc.Step(`^the sibling media node identity deregisters its image offer$`, s.siblingGone)
	sc.Step(`^the text offer stays on air unchanged$`, s.textStays)
	sc.Step(`^the saved config has no media declaration, so later restarts register no media$`, s.noSavedMedia)
	sc.Step(`^the image offer is deregistered$`, s.siblingGone)
	sc.Step(`^the command says there is nothing left to share and exits$`, s.nothingLeft)
	sc.Step(`^a media declaration is saved$`, s.declarationSaved)
	sc.Step(`^the share config file holding it is readable and writable only by the owner's user$`, s.ownerOnly)
	sc.Step(`^it holds no upstream key in clear text beyond what today's share config already holds$`, s.noKeySaved)
	sc.Step(`^the provider runs a confirmed text-and-media share of "([^"]*)" whose node id is "([^"]*)"$`, s.confirmedTextMediaNode)
	sc.Step(`^the text offer is registered under "([^"]*)"$`, s.textUnder)
	sc.Step(`^the image offer is registered under "([^"]*)"$`, s.imageUnder)
	sc.Step(`^no registration contains both a media offer and a non-media offer$`, s.noMixed)
	sc.Step(`^a text-and-media share whose media identity is "([^"]*)"$`, s.mediaIdentity)
	sc.Step(`^the share restarts$`, s.shareRestarts)
	sc.Step(`^the media offer registers again as "([^"]*)"$`, s.imageUnder)
	sc.Step(`^the provider runs a confirmed "--media image" share of "([^"]*)" whose node id is "([^"]*)"$`, s.confirmedImageNode)
	sc.Step(`^nothing is registered under "([^"]*)"$`, s.nothingUnder)
	sc.Step(`^a broker that predates media, or one that refuses this owner's media offers$`, s.brokerRefuses)
	sc.Step(`^the provider runs a confirmed text-and-media share$`, s.confirmedTextMedia)
	sc.Step(`^the text offer is registered and on air exactly as without --media$`, s.textOnAir)
	sc.Step(`^the command reports that the media side was refused, with the broker's reason$`, s.reportsRefused)
	sc.Step(`^the message comes before any flag or upstream check$`, s.beforeAnyCheck)
	sc.Step(`^the provider runs a complete "--media (text,image)" share$`, s.completeShare)
	sc.Step(`^the command exits non-zero with the login message$`, s.loginMessage)
	sc.Step(`^no text offer is registered either$`, s.nothingRegistered)
	sc.Step(`^the provider runs a complete "--media image" share with upstream "([^"]*)"$`, s.completeWithUpstream)
	sc.Step(`^the command (starts.*|exits non-zero: .*|exits non-zero naming ".*")$`, s.commandOutcome)
	sc.Step(`^the provider shares "([^"]*)" with "([^"]*)" and complete image pricing$`, s.sharesWith)
	sc.Step(`^the share exits non-zero before registering anything$`, s.exitsBeforeRegistering)
	sc.Step(`^the message names the size "([^"]*)" and lists the tiers "([^"]*)"$`, s.namesSizeTiers)
	sc.Step(`^the provider runs a media share with --media-disk-cap (.*)$`, s.diskCap)
	sc.Step(`^the provider runs a curated image share with no --daily-budget$`, s.curatedNoBudget)
	sc.Step(`^the message says a curated media station needs --daily-budget$`, func() error { return s.says("a curated media station needs --daily-budget") })
	sc.Step(`^the provider runs a media share with --daily-budget (.*)$`, s.budgetFlag)
}

func mediaShareVideoSteps(sc *godog.ScenarioContext, s *mediaShareState) {
	sc.Step(`^the node registers an offer "([^"]*)" with modality "video", resolution "([^"]*)", audio (true|false) and max_seconds (\d+)$`, s.videoOffer)
	sc.Step(`^its price_out is (\d+) per 1,000,000 seconds and its min_per_clip is ([\d.]+)$`, s.videoPrices)
	sc.Step(`^the node registers an offer with audio (true|false)$`, s.offerAudio)
	sc.Step(`^the always-audio list holds "([^"]*)"$`, s.alwaysAudioHolds)
	sc.Step(`^"([^"]*)", "([^"]*)" and "([^"]*)" are not on it$`, s.notOnList)
	sc.Step(`^the provider runs a share of "([^"]*)" with "--media ([^"]*)" and every image and video flag$`, s.shareImageVideo)
	sc.Step(`^the provider runs a share with "--media ([^"]*)" and every flag the known members need$`, s.knownMembers)
	sc.Step(`^the provider runs a complete "--media video" share of "([^"]*)" at (\S+) with (.*)$`, s.videoWithAspects)
	sc.Step(`^the offer lists aspects (.*)$`, s.listsAspects)
	sc.Step(`^the share exits non-zero: (.*)$`, func(msg string) error { return s.commandOutcome("exits non-zero: " + msg) })
	sc.Step(`^the registered price_out is (\d+) credits per 1,000,000 units$`, s.registeredPriceOut)
	sc.Step(`^the registered (min_per_image|min_per_clip) is ([\d.]+)$`, s.registeredMin)
	sc.Step(`^the registered price_in is 0$`, s.registeredPriceIn0)
}

func TestMediaShareCLIBDD(t *testing.T) {
	s := &mediaShareState{t: t}
	paths := bddrun.Scenarios(mediaNodeShareFeature, bddrun.Titled(false, mediaShareRun...))
	suite := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) { mediaShareSteps(sc, s); mediaShareVideoSteps(sc, s) },
		Options:             &godog.Options{Format: "pretty", TestingT: t, Strict: true, Paths: paths, Tags: "~@later"},
	}
	if bddrun.Run(suite) != 0 {
		t.Fatal("node_share CLI scenarios failed")
	}
}

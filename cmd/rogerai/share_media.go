package main

// share_media.go is `roger share <model> --media image ...`: an operator declaring, deliberately,
// that a model serves generated media, with media prices of its own (media slice 4,
// docs/media-api.md S1-S7 and N1, N7-N9; features/media/node_share.feature). Nothing is inferred:
// without --media a share is exactly today's. The declaration is shown once for a yes, saved
// with the share config so restarts keep it, and registered under a sibling node identity, so a
// text registration never carries a media offer. A model that does both is shared once: the
// media side here, the text side by the ordinary share path.

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/mattn/go-isatty"

	"rogerai.fm/roger/v7/internal/agent"
	"rogerai.fm/roger/v7/internal/client"
	"rogerai.fm/roger/v7/internal/protocol"
)

// MediaDecl is a saved media declaration: what a model serves, where its media endpoint is and
// what it charges. Saved per model in the share config; the upstream key is never saved here.
type MediaDecl struct {
	Members        []string `json:"members"`
	Upstream       string   `json:"upstream"`
	TextUpstream   string   `json:"text_upstream,omitempty"`
	Sizes          []string `json:"sizes,omitempty"`
	PricePerMP     *float64 `json:"price_per_mp,omitempty"`
	MinPerImage    *float64 `json:"min_per_image,omitempty"`
	Resolution     string   `json:"resolution,omitempty"`
	MaxSeconds     int      `json:"max_seconds,omitempty"`
	Audio          bool     `json:"audio,omitempty"`
	PricePerSecond *float64 `json:"price_per_second,omitempty"`
	MinPerClip     *float64 `json:"min_per_clip,omitempty"`
	// Aspects are the shapes a video share makes (P5, 2026-12-12); 16:9 when none was given.
	Aspects []string `json:"aspects,omitempty"`
	// The upstream pair a curated media share pays (curated_media.feature S2, C1): the list per
	// unit and the floor per file, kept apart from the posted pair above.
	UpstreamPricePerMP     *float64 `json:"upstream_price_per_mp,omitempty"`
	UpstreamMinPerImage    *float64 `json:"upstream_min_per_image,omitempty"`
	UpstreamPricePerSecond *float64 `json:"upstream_price_per_second,omitempty"`
	UpstreamMinPerClip     *float64 `json:"upstream_min_per_clip,omitempty"`
	DailyBudget            float64  `json:"daily_budget,omitempty"`
	DiskCap                int64    `json:"disk_cap,omitempty"`
}

func (d MediaDecl) has(m string) bool { return slices.Contains(d.Members, m) }

// sameDeclaration reports whether two declarations serve the same media at the same prices:
// the budget and disk cap are the station's own limits, not part of what callers are offered.
func sameDeclaration(a, b MediaDecl) bool {
	eqf := func(x, y *float64) bool { return (x == nil) == (y == nil) && (x == nil || *x == *y) }
	return slices.Equal(a.Members, b.Members) && a.Upstream == b.Upstream && slices.Equal(a.Sizes, b.Sizes) &&
		eqf(a.PricePerMP, b.PricePerMP) && eqf(a.MinPerImage, b.MinPerImage) && a.Resolution == b.Resolution &&
		a.MaxSeconds == b.MaxSeconds && a.Audio == b.Audio && slices.Equal(a.Aspects, b.Aspects) && eqf(a.PricePerSecond, b.PricePerSecond) &&
		eqf(a.MinPerClip, b.MinPerClip) && eqf(a.UpstreamPricePerMP, b.UpstreamPricePerMP) &&
		eqf(a.UpstreamMinPerImage, b.UpstreamMinPerImage) && eqf(a.UpstreamPricePerSecond, b.UpstreamPricePerSecond) &&
		eqf(a.UpstreamMinPerClip, b.UpstreamMinPerClip)
}

// mediaShareIO is everything a media share reads from or writes to the person running it.
type mediaShareIO struct {
	interactive bool
	in          *bufio.Reader
	out         io.Writer
}

func defaultMediaShareIO() mediaShareIO {
	tty := isatty.IsTerminal(os.Stdin.Fd()) && isatty.IsTerminal(os.Stdout.Fd())
	return mediaShareIO{interactive: tty, in: bufio.NewReader(os.Stdin), out: os.Stdout}
}

// mediaValueFlags are the media flags that take a value; --audio and --yes are booleans.
var mediaValueFlags = []string{"media", "sizes", "price-per-mp", "min-per-image", "price-per-second",
	"min-per-clip", "resolution", "max-seconds", "aspects", "house-config", "media-upstream", "media-disk-cap", "daily-budget",
	"upstream-price-per-mp", "upstream-min-per-image", "upstream-price-per-second", "upstream-min-per-clip"}

// mediaSettingFlags are the flags that mean nothing without --media, in the order they are named.
var mediaSettingFlags = []string{"price-per-mp", "min-per-image", "price-per-second", "min-per-clip",
	"sizes", "resolution", "max-seconds", "audio", "aspects", "media-upstream", "media-disk-cap",
	"upstream-price-per-mp", "upstream-min-per-image", "upstream-price-per-second", "upstream-min-per-clip"}

var (
	imageOnlyFlags = []string{"sizes", "price-per-mp", "min-per-image", "upstream-price-per-mp", "upstream-min-per-image"}
	videoOnlyFlags = []string{"resolution", "max-seconds", "audio", "aspects", "price-per-second", "min-per-clip",
		"upstream-price-per-second", "upstream-min-per-clip"}
)

// mediaArgs is a share command line split in two: the media flags (by name, with their values)
// and everything else, which the text side parses as today.
type mediaArgs struct {
	set   map[string]string // flag name -> value ("" for a bare boolean)
	order []string          // flag names in the order given
	rest  []string          // every other argument, in order
	yes   bool
	model string // the positional model or --model, when given
}

func flagName(a string) (name, val string, hasVal, ok bool) {
	if !strings.HasPrefix(a, "-") || a == "-" || a == "--" {
		return "", "", false, false
	}
	name, val, hasVal = strings.Cut(strings.TrimLeft(a, "-"), "=")
	return name, val, hasVal, true
}

func splitMediaArgs(args []string) mediaArgs {
	m := mediaArgs{set: map[string]string{}}
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, val, hasVal, ok := flagName(a)
		switch {
		case ok && name == "yes":
			m.yes = val == "" || val == "true"
			continue
		case ok && name == "audio":
			if !hasVal || val == "true" {
				m.set["audio"] = "true"
			} else {
				m.set["audio"] = val
			}
			m.order = append(m.order, name)
			continue
		case ok && slices.Contains(mediaValueFlags, name):
			if !hasVal && i+1 < len(args) {
				i++
				val = args[i]
			}
			m.set[name] = val
			m.order = append(m.order, name)
			continue
		case ok && name == "model" && !hasVal && i+1 < len(args):
			m.model = args[i+1]
		case ok && name == "model":
			m.model = val
		case !ok && i == 0:
			m.model = a
		}
		m.rest = append(m.rest, a)
	}
	return m
}

// restValue reads a value flag out of the text-side arguments ("" when absent).
func restValue(rest []string, flag string) (string, bool) {
	for i, a := range rest {
		name, val, hasVal, ok := flagName(a)
		if !ok || name != flag {
			continue
		}
		if hasVal {
			return val, true
		}
		if i+1 < len(rest) {
			return rest[i+1], true
		}
		return "", true
	}
	return "", false
}

// dropRest removes a flag (and its value) from the text-side arguments.
func dropRest(rest []string, flag string, takesValue bool) []string {
	var out []string
	for i := 0; i < len(rest); i++ {
		name, _, hasVal, ok := flagName(rest[i])
		if ok && name == flag {
			if takesValue && !hasVal {
				i++
			}
			continue
		}
		out = append(out, rest[i])
	}
	return out
}

// wantsMediaShare reports whether a share command line touches media at all: --media, a media
// setting (refused below without --media), or a model with a saved declaration.
func wantsMediaShare(cfg config, args []string) bool {
	m := splitMediaArgs(args)
	if len(m.order) > 0 {
		return true
	}
	_, saved := cfg.Media[m.model]
	return m.model != "" && saved
}

// joinNames joins flag names as "a, b and c".
func joinNames(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

func dashed(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = "--" + n
	}
	return out
}

// parseMembers reads --media: a comma list of text, image, video, or the single word none.
func parseMembers(v string) ([]string, error) {
	if v == "" {
		return nil, errors.New("--media needs a value: image, video, image,video, text,image or none")
	}
	seen := map[string]bool{}
	var out []string
	for _, m := range strings.Split(v, ",") {
		switch m {
		case "text", "image", "video", "none":
		default:
			return nil, fmt.Errorf("--media does not know %q: use image, video, text,image or none", m)
		}
		if seen[m] {
			return nil, fmt.Errorf("--media lists %s twice: %s is listed twice", m, m)
		}
		seen[m] = true
		out = append(out, m)
	}
	if seen["none"] && len(out) > 1 {
		return nil, errors.New("--media none cannot be combined with anything else")
	}
	if len(out) == 1 && out[0] == "text" {
		return nil, errors.New("--media text alone is a plain share, drop --media")
	}
	order := map[string]int{"text": 0, "image": 1, "video": 2, "none": 3}
	slices.SortFunc(out, func(a, b string) int { return order[a] - order[b] })
	return out, nil
}

// parseMediaPrice reads a price flag: a finite number from 0 to ceiling.
func parseMediaPrice(flag, v string, ceiling float64, unit string) (*float64, error) {
	f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 || f > ceiling {
		return nil, fmt.Errorf("--%s must be a number from 0 to %s (%s)", flag, trimAmt(ceiling), unit)
	}
	return &f, nil
}

// checkSizes validates --sizes in the operator's words (P4).
func checkSizes(v string) ([]string, error) {
	sizes := strings.Split(v, ",")
	if len(sizes) > protocol.MaxImageSizes {
		return nil, fmt.Errorf("--sizes: at most %d sizes", protocol.MaxImageSizes)
	}
	seen := map[string]bool{}
	for _, s := range sizes {
		ws, hs, ok := strings.Cut(s, "x")
		w, werr := strconv.Atoi(ws)
		h, herr := strconv.Atoi(hs)
		switch {
		case !ok || werr != nil || herr != nil:
			return nil, fmt.Errorf("size %s: write it as WIDTHxHEIGHT", s)
		case w < protocol.MinImageSide || h < protocol.MinImageSide || w > protocol.MaxImageSide || h > protocol.MaxImageSide:
			return nil, fmt.Errorf("size %s: each side must be %d to %d", s, protocol.MinImageSide, protocol.MaxImageSide)
		case w%8 != 0 || h%8 != 0:
			return nil, fmt.Errorf("size %s: each side must be a multiple of 8", s)
		case seen[s]:
			return nil, fmt.Errorf("size %s is listed twice", s)
		}
		if _, _, ok := protocol.ParseImageSize(s); !ok {
			return nil, fmt.Errorf("size %s: write it as WIDTHxHEIGHT", s)
		}
		seen[s] = true
	}
	return sizes, nil
}

// checkAspects validates --aspects in the operator's words (P5): 1 to 3 of 16:9, 9:16 and 1:1.
func checkAspects(v string) ([]string, error) {
	var out []string
	for _, a := range strings.Split(v, ",") {
		switch {
		case a == "":
			return nil, errors.New("--aspects needs 16:9, 9:16 or 1:1")
		case !protocol.IsVideoAspect(a):
			return nil, fmt.Errorf("aspect %s: use 16:9, 9:16 or 1:1", a)
		case slices.Contains(out, a):
			return nil, fmt.Errorf("%s is listed twice", a)
		}
		out = append(out, a)
	}
	return out, nil
}

// videoAspectsOf is the shapes a video declaration makes: its aspects, else 16:9.
func videoAspectsOf(d MediaDecl) []string {
	if len(d.Aspects) == 0 {
		return []string{protocol.DefaultVideoAspect}
	}
	return d.Aspects
}

// parseDiskCap reads --media-disk-cap: a positive size in GiB or MiB.
func parseDiskCap(v string) (int64, error) {
	bad := fmt.Errorf("--media-disk-cap %q: give a size above 0, like 20GiB or 512MiB", v)
	unit := int64(0)
	num := v
	switch {
	case strings.HasSuffix(v, "GiB"):
		unit, num = 1<<30, strings.TrimSuffix(v, "GiB")
	case strings.HasSuffix(v, "MiB"):
		unit, num = 1<<20, strings.TrimSuffix(v, "MiB")
	default:
		return 0, bad
	}
	f, err := strconv.ParseFloat(num, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f <= 0 {
		return 0, bad
	}
	return int64(f * float64(unit)), nil
}

// defaultMediaDiskCap is the disk cap when --media-disk-cap is omitted (OPEN-14, founder 2026-12-09).
const defaultMediaDiskCap = 20 << 30

// mediaNoun is what a declaration serves, for the confirmation's first line.
func mediaNoun(d MediaDecl) string {
	switch {
	case d.has("image") && d.has("video"):
		return "generated images and video"
	case d.has("video"):
		return "generated video"
	}
	return "generated images"
}

// money prints a price with at least two decimals and no float noise (0.5 -> 0.50, 0.007 -> 0.007).
func money(v float64) string {
	s := strconv.FormatFloat(v, 'f', -1, 64)
	dot := strings.IndexByte(s, '.')
	switch {
	case dot < 0:
		return s + ".00"
	case len(s)-dot-1 < 2:
		return s + strings.Repeat("0", 2-(len(s)-dot-1))
	}
	return s
}

func costLine(v float64) string {
	if v == 0 {
		return "0 (free)"
	}
	return money(math.Round(v*1e6) / 1e6)
}

// mediaSummary is the one-time confirmation's text, before the question (S4).
func mediaSummary(model string, d MediaDecl, priceIn, priceOut float64) string {
	var b strings.Builder
	fmt.Fprintf(&b, "This share will serve %s for %s.\n", mediaNoun(d), model)
	if d.has("text") {
		fmt.Fprintf(&b, "  text   %s in / %s out per 1M tokens\n", money(priceIn), money(priceOut))
	}
	if d.has("image") {
		fmt.Fprintf(&b, "  image  %s per megapixel, at least %s per image\n", money(*d.PricePerMP), money(*d.MinPerImage))
		fmt.Fprintf(&b, "         one 1024x1024 image costs %s\n", costLine(math.Max(*d.MinPerImage, *d.PricePerMP)))
	}
	if d.has("video") {
		sound := "no audio"
		if d.Audio {
			sound = "with audio"
		}
		fmt.Fprintf(&b, "  video  %s, %s, up to %d seconds\n", d.Resolution, sound, d.MaxSeconds)
		fmt.Fprintf(&b, "         shapes %s\n", strings.Join(videoAspectsOf(d), ", "))
		fmt.Fprintf(&b, "         %s per second, at least %s per clip\n", money(*d.PricePerSecond), money(*d.MinPerClip))
		fmt.Fprintf(&b, "         one 5-second clip costs %s\n", costLine(math.Max(*d.MinPerClip, *d.PricePerSecond*5)))
	}
	b.WriteString("RogerAI does not screen generated images or video.\n")
	return b.String()
}

// errMediaNotConfirmed is a media share the operator did not say yes to.
var errMediaNotConfirmed = errors.New("not sharing: serving generated media was not confirmed")

// shareMedia is `roger share <model> --media ...`, and a restart of a share whose media
// declaration is saved.
func shareMedia(cfg config, args []string, mio mediaShareIO) error {
	m := splitMediaArgs(args)
	saved, hasSaved := cfg.Media[m.model]
	mediaFlag, hasMedia := m.set["media"]

	// A media setting without --media and without a saved declaration means nothing: refused
	// before anything else, so media is never priced by accident (S2).
	if !hasMedia && !hasSaved {
		for _, f := range mediaSettingFlags {
			if slices.Contains(m.order, f) {
				return fmt.Errorf("--%s is a media setting: add --media to serve generated media", f)
			}
		}
		if slices.Contains(m.order, "daily-budget") {
			return errors.New("--daily-budget is a media setting: add --media to serve generated media")
		}
	}

	members := saved.Members
	if hasMedia {
		var err error
		if members, err = parseMembers(mediaFlag); err != nil {
			return err
		}
	}
	if slices.Equal(members, []string{"none"}) {
		return shareMediaNone(cfg, m, hasSaved, saved)
	}

	// Every media station has a signed-in owner (P8): said before any flag or upstream check.
	if client.LinkedLogin() == "" {
		return errors.New("a media station needs a signed-in owner: run `roger login` first")
	}
	if m.model == "" {
		return errors.New("name the model to share: roger share <model> --media image ...")
	}

	d := MediaDecl{Members: members}
	if hasSaved {
		d = saved
		d.Members = members
	}
	// Z6: a house media share at cost takes its prices and shape from its house price line.
	if err := applyHouseLine(&m, members); err != nil {
		return err
	}
	if err := applyMediaFlags(&d, m); err != nil {
		return err
	}
	priceIn, _ := restValue(m.rest, "price-in")
	priceOut, _ := restValue(m.rest, "price-out")
	if !d.has("text") && (priceIn != "" || priceOut != "") {
		return errors.New("--price-in and --price-out price text; this share serves no text. Add text to --media to share the text side too")
	}
	up, _ := restValue(m.rest, "upstream")
	mu, hasMU := m.set["media-upstream"]
	if d.has("text") {
		if !hasMU && d.Upstream == "" {
			return errors.New("a share serving text and media needs --media-upstream for the media endpoint")
		}
		if up != "" {
			d.TextUpstream = up
		}
	} else if up != "" {
		d.Upstream = up
	}
	if hasMU {
		d.Upstream = mu
	}
	if err := checkMediaUpstream(d); err != nil {
		return err
	}
	if d.has("image") {
		if err := agent.CheckImageSizes(m.model, d.Sizes); err != nil {
			return err
		}
	}
	// N10: a model that always returns sound cannot be shared silent; every clip would be
	// unusable (R3).
	if d.has("video") && !d.Audio && agent.AlwaysAudioVideo(m.model) {
		return fmt.Errorf("%s always returns sound: add --audio (a silent offer would make every clip unusable)", m.model)
	}
	curated, _ := restValue(m.rest, "curated")
	if strings.TrimSpace(curated) != "" && d.DailyBudget == 0 {
		return errors.New("a curated media station needs --daily-budget, its own cap on upstream spend per day")
	}
	if err := checkUpstreamPair(d, strings.TrimSpace(curated) != "", m.rest); err != nil {
		return err
	}

	// N11 (founder ruling 2026-12-12): one share cannot serve image and video for now. The
	// declaration is shown, so the person sees what was asked, and refused without a question.
	if d.has("image") && d.has("video") {
		if !hasSaved || !sameDeclaration(saved, d) {
			in, out := parsedTokenPrices(priceIn, priceOut)
			fmt.Fprint(mio.out, mediaSummary(m.model, d, in, out))
		}
		return errors.New("share image and video in two runs for now: one run with --media image, one with --media video")
	}

	// One deliberate confirmation (S4): asked when the declaration is new or changed.
	if !hasSaved || !sameDeclaration(saved, d) {
		in, out := parsedTokenPrices(priceIn, priceOut)
		summary := mediaSummary(m.model, d, in, out)
		switch {
		case m.yes:
			fmt.Fprint(mio.out, summary)
		case !mio.interactive:
			return errors.New("serving generated media needs confirmation: run in a terminal or pass --yes")
		default:
			fmt.Fprint(mio.out, summary)
			fmt.Fprint(mio.out, "Serve generated media from this model? [y/N] ")
			line, _ := mio.in.ReadString('\n')
			if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
				return errMediaNotConfirmed
			}
		}
	}
	if cfg.Media == nil {
		cfg.Media = map[string]MediaDecl{}
	}
	cfg.Media[m.model] = d
	if err := saveConfig(cfg); err != nil {
		return err
	}
	return goMediaOnAir(cfg, m, d, mio)
}

func parsedTokenPrices(in, out string) (float64, float64) {
	pi, _ := strconv.ParseFloat(in, 64)
	po, _ := strconv.ParseFloat(out, 64)
	return pi, po
}

// applyMediaFlags folds the media flags given onto a declaration and checks it is complete and
// coherent (S2): every missing flag is named at once, and a flag for a modality the share does
// not declare is refused.
func applyMediaFlags(d *MediaDecl, m mediaArgs) error {
	var missing []string
	need := func(flag string, have bool) {
		if !have {
			missing = append(missing, "--"+flag)
		}
	}
	if d.has("image") {
		_, ok := m.set["sizes"]
		need("sizes", ok || len(d.Sizes) > 0)
		_, ok = m.set["price-per-mp"]
		need("price-per-mp", ok || d.PricePerMP != nil)
		_, ok = m.set["min-per-image"]
		need("min-per-image", ok || d.MinPerImage != nil)
	}
	if d.has("video") {
		_, ok := m.set["resolution"]
		need("resolution", ok || d.Resolution != "")
		_, ok = m.set["max-seconds"]
		need("max-seconds", ok || d.MaxSeconds != 0)
		_, ok = m.set["price-per-second"]
		need("price-per-second", ok || d.PricePerSecond != nil)
		_, ok = m.set["min-per-clip"]
		need("min-per-clip", ok || d.MinPerClip != nil)
	}
	if len(missing) > 0 {
		return fmt.Errorf("--media %s needs %s", strings.Join(d.Members, ","), joinNames(missing))
	}
	for _, f := range m.order {
		if !d.has("image") && slices.Contains(imageOnlyFlags, f) {
			return fmt.Errorf("--%s is an image setting; this share does not declare image", f)
		}
		if !d.has("video") && slices.Contains(videoOnlyFlags, f) {
			return fmt.Errorf("--%s is a video setting; this share does not declare video", f)
		}
	}
	var err error
	if v, ok := m.set["sizes"]; ok {
		if d.Sizes, err = checkSizes(v); err != nil {
			return err
		}
	}
	if v, ok := m.set["resolution"]; ok {
		if v != "480p" && v != "720p" && v != "1080p" {
			return fmt.Errorf("resolution %s: use 480p, 720p or 1080p", v)
		}
		d.Resolution = v
	}
	if v, ok := m.set["max-seconds"]; ok {
		n, err := strconv.Atoi(v)
		if err != nil {
			return errors.New("--max-seconds must be a whole number")
		}
		if n < 1 || n > protocol.MaxVideoSeconds {
			return fmt.Errorf("--max-seconds must be 1 to %d", protocol.MaxVideoSeconds)
		}
		d.MaxSeconds = n
	}
	if v, ok := m.set["audio"]; ok {
		d.Audio = v == "true"
	}
	if v, ok := m.set["aspects"]; ok {
		if d.Aspects, err = checkAspects(v); err != nil {
			return err
		}
	}
	prices := []struct {
		flag    string
		ceiling float64
		unit    string
		dst     **float64
	}{
		{"price-per-mp", 1, "credits per megapixel", &d.PricePerMP},
		{"min-per-image", 1, "credits per image", &d.MinPerImage},
		{"price-per-second", 2, "credits per second", &d.PricePerSecond},
		{"min-per-clip", 20, "credits per clip", &d.MinPerClip},
		{"upstream-price-per-mp", 1, "credits per megapixel", &d.UpstreamPricePerMP},
		{"upstream-min-per-image", 1, "credits per image", &d.UpstreamMinPerImage},
		{"upstream-price-per-second", 2, "credits per second", &d.UpstreamPricePerSecond},
		{"upstream-min-per-clip", 20, "credits per clip", &d.UpstreamMinPerClip},
	}
	for _, p := range prices {
		if v, ok := m.set[p.flag]; ok {
			if *p.dst, err = parseMediaPrice(p.flag, v, p.ceiling, p.unit); err != nil {
				return err
			}
		}
	}
	if v, ok := m.set["daily-budget"]; ok {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f <= 0 {
			return fmt.Errorf("--daily-budget %q: give dollars per day above 0", v)
		}
		d.DailyBudget = f
	}
	if v, ok := m.set["media-disk-cap"]; ok {
		if d.DiskCap, err = parseDiskCap(v); err != nil {
			return err
		}
	}
	return nil
}

// checkUpstreamPair is curated_media.feature S2: a curated media share declares the upstream
// pair it pays (list per unit and floor per file) for each media kind it serves; a share that is
// not curated declares none; and the token lists price text, never media.
func checkUpstreamPair(d MediaDecl, curated bool, rest []string) error {
	if !d.has("text") {
		_, in := restValue(rest, "upstream-price-in")
		_, out := restValue(rest, "upstream-price-out")
		if in || out {
			return errors.New("--upstream-price-in and --upstream-price-out are token lists and price text; a media share needs the media list and floor (--upstream-price-per-mp and --upstream-min-per-image)")
		}
	}
	declared := d.UpstreamPricePerMP != nil || d.UpstreamMinPerImage != nil || d.UpstreamPricePerSecond != nil || d.UpstreamMinPerClip != nil
	if !curated {
		if declared {
			return errors.New("only a curated media share declares the upstream cost it pays: add --curated PROVIDER, or drop the --upstream-price-per-* and --upstream-min-per-* flags")
		}
		return nil
	}
	var missing []string
	if d.has("image") {
		if d.UpstreamPricePerMP == nil {
			missing = append(missing, "--upstream-price-per-mp")
		}
		if d.UpstreamMinPerImage == nil {
			missing = append(missing, "--upstream-min-per-image")
		}
	}
	if d.has("video") {
		if d.UpstreamPricePerSecond == nil {
			missing = append(missing, "--upstream-price-per-second")
		}
		if d.UpstreamMinPerClip == nil {
			missing = append(missing, "--upstream-min-per-clip")
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("a curated media share declares the upstream cost it pays: it needs %s", joinNames(missing))
	}
	return nil
}

// checkMediaUpstream: the media endpoint is the exact https URL the station posts to (N2).
func checkMediaUpstream(d MediaDecl) error {
	kind := "an image station"
	if !d.has("image") {
		kind = "a video station"
	}
	if strings.TrimSpace(d.Upstream) == "" {
		return fmt.Errorf("%s needs an explicit upstream: the https endpoint it posts to", kind)
	}
	u, err := url.Parse(d.Upstream)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return errors.New("the media upstream must be https")
	}
	return nil
}

// mediaNodeID is the sibling identity a media offer registers under (S6, P7): the share's own
// node id with "-media" appended, stable across restarts.
func mediaNodeID(station, model string) string {
	return agent.ShareNodeID(station, model, 0) + "-media"
}

// mediaStoreDir is where a media station keeps its generated files (N7).
func mediaStoreDir(nodeID string) string {
	return filepath.Join(filepath.Dir(configPath()), "media", nodeID)
}

// goMediaOnAir registers the media side and, for a text-and-media share, then the text side
// exactly as today. A refused media side never takes the text side down.
func goMediaOnAir(cfg config, m mediaArgs, d MediaDecl, mio mediaShareIO) error {
	station := agentSlugStation(firstNonEmpty(mustRest(m.rest, "node"), ""))
	if station != "" {
		saveStation(station)
	} else {
		station = loadOrCreateStation()
	}
	nodeID := mediaNodeID(station, m.model)
	capBytes := d.DiskCap
	if capBytes == 0 {
		capBytes = defaultMediaDiskCap
	}
	store, err := agent.OpenMediaStore(mediaStoreDir(nodeID), capBytes)
	if err != nil {
		return fmt.Errorf("the media directory could not be made private: %w", err)
	}
	key, _ := restValue(m.rest, "upstream-key")
	if err := agent.CheckUpstreamKey(key); err != nil {
		return err
	}
	broker := firstNonEmpty(mustRest(m.rest, "broker"), cfg.Broker)
	curated := strings.TrimSpace(mustRest(m.rest, "curated"))
	_, atCost := restValue(m.rest, "at-cost")
	mcfg := agent.Config{
		Broker: broker, Upstream: d.Upstream, UpstreamKey: key,
		NodeID: nodeID, Station: station, Region: "home", Model: m.model, Parallel: 4, Media: store,
		Curated: curated != "", CuratedProvider: curated, CuratedAtCost: atCost,
	}
	if d.has("video") {
		mcfg.Modality, mcfg.Resolution, mcfg.Audio, mcfg.MaxSeconds = protocol.ModalityVideo, d.Resolution, d.Audio, d.MaxSeconds
		mcfg.MinPerClip, mcfg.PriceOut, mcfg.Aspects = d.MinPerClip, per1M(*d.PricePerSecond), videoAspectsOf(d)
		if mcfg.Curated && d.UpstreamPricePerSecond != nil && d.UpstreamMinPerClip != nil {
			// The real upstream cost per second and per clip, signed in the offer (C1).
			mcfg.UpstreamPriceOut, mcfg.UpstreamMinPerClip = per1M(*d.UpstreamPricePerSecond), *d.UpstreamMinPerClip
		}
	} else {
		mcfg.Modality, mcfg.MediaSizes, mcfg.MinPerImage = protocol.ModalityImage, d.Sizes, d.MinPerImage
		mcfg.PriceOut = per1M(*d.PricePerMP)
		if mcfg.Curated && d.UpstreamPricePerMP != nil && d.UpstreamMinPerImage != nil {
			// The real upstream cost: signed in the offer (C1) and what the budget counts when the
			// upstream reports no cost of its own (N8).
			mcfg.UpstreamPriceOut, mcfg.UpstreamMinPerImage = per1M(*d.UpstreamPricePerMP), *d.UpstreamMinPerImage
		}
	}
	if d.DailyBudget > 0 {
		// SB7: today's spend is kept in the media directory, so a restart keeps the day.
		if mcfg.MediaBudget, err = agent.OpenMediaBudget(d.DailyBudget, mediaStoreDir(nodeID)); err != nil {
			return err
		}
	}
	if _, err := agentStart(mcfg); err != nil {
		if !d.has("text") {
			return fmt.Errorf("the broker refused the media offer: %w", err)
		}
		fmt.Fprintf(mio.out, "media side not on air: the broker refused the media offer: %v\n", err)
	} else if d.has("video") {
		sound := "no audio"
		if d.Audio {
			sound = "with audio"
		}
		fmt.Fprintf(mio.out, "on air - %s · video · %s, %s, up to %d seconds, %s · %s per second, at least %s per clip · node %s\n",
			m.model, d.Resolution, sound, d.MaxSeconds, strings.Join(videoAspectsOf(d), " "), money(*d.PricePerSecond), money(*d.MinPerClip), nodeID)
	} else {
		fmt.Fprintf(mio.out, "on air - %s · images · %s per megapixel, at least %s per image · node %s\n",
			m.model, money(*d.PricePerMP), money(*d.MinPerImage), nodeID)
	}
	if d.has("text") {
		cfg.mediaTextSide = true
		return cmdShare(cfg, textShareArgs(m, d))
	}
	shareBlock()
	return nil
}

// per1M stores a per-unit media price per 1,000,000 units, without float noise in the last
// place (0.047683 per MP is 47683, not 47682.99999999999).
func per1M(perUnit float64) float64 { return math.Round(perUnit*1e12) / 1e6 }

// textShareArgs is the text side's command line: the media flags and --yes removed, the saved
// text endpoint restored on a restart that did not repeat it.
func textShareArgs(m mediaArgs, d MediaDecl) []string {
	rest := slices.Clone(m.rest)
	if _, ok := restValue(rest, "upstream"); !ok && d.TextUpstream != "" {
		rest = append(rest, "--upstream", d.TextUpstream)
	}
	return withoutMediaFlags(rest)
}

func withoutMediaFlags(rest []string) []string {
	for _, f := range mediaValueFlags {
		rest = dropRest(rest, f, true)
	}
	rest = dropRest(rest, "audio", false)
	return dropRest(rest, "yes", false)
}

func mustRest(rest []string, flag string) string {
	v, _ := restValue(rest, flag)
	return v
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

// shareMediaNone is --media none: the saved declaration is removed, so this and later starts
// register no media. A text side, if any, starts as today; a media-only share has nothing left.
func shareMediaNone(cfg config, m mediaArgs, hasSaved bool, saved MediaDecl) error {
	if hasSaved {
		delete(cfg.Media, m.model)
		if err := saveConfig(cfg); err != nil {
			return err
		}
	}
	if hasSaved && !saved.has("text") {
		return fmt.Errorf("media is off for %s and it serves no text: there is nothing left to share", m.model)
	}
	rest := slices.Clone(m.rest)
	if _, ok := restValue(rest, "upstream"); !ok && saved.TextUpstream != "" {
		rest = append(rest, "--upstream", saved.TextUpstream)
	}
	cfg.mediaTextSide = true
	return cmdShare(cfg, withoutMediaFlags(rest))
}

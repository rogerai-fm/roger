package main

// house_media.go is the house media price record (docs/media-api.md Z6, OPEN-20;
// features/media/curated_media.feature "house media stations post the founders' round prices at
// cost"). Only the house shares media at cost, and a house media share takes its posted price,
// minimum and declared upstream cost from one line of the house price file it names with
// --house-config, never from flags. The file lives beside the house station config
// (rogerai-house), one line per model and shape:
//
//	kind|model|shape|price|min|max_seconds|recorded date|recorded cost
//
//	image|qwen/qwen-image-3|1024x1024|0.05|-|-|2026-12-09|0.03
//	video|x-ai/grok-imagine-video-1.5-lite|480p+audio|0.05|0.15|15|2026-12-12|0.02
//
// An image line is always 1024x1024; its price is per image and is also the minimum (min and
// max_seconds are "-"). A video line's shape is the tier, "480p+audio" or "720p+silent"; its
// price is per second. The recorded date and cost come from one live paid generation (both "-"
// until it has been made, and such a line does not start). A file, not a flag of seven values,
// because the record is kept and reviewed with the house station config and a service manager
// restarts the share with the same short command line; pipe-separated like stations.conf.
//
// What the line becomes (Z6): images post price_out = the price / 1.048576 MP rounded down to a
// whole credit per 1,000,000 MP and min_per_image = the price, over a declared upstream list of 0
// and a floor of the recorded cost; video posts the price per second and the minimum per clip,
// over a declared list of the recorded cost per second and a floor of 0. The recorded date stays
// on this machine: it never reaches the registration.

import (
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"rogerai.fm/roger/v7/internal/protocol"
)

// houseImageSize is the one size a house image share offers (Z6).
const houseImageSize = "1024x1024"

// houseNow is the clock a recorded date is checked against; tests may replace it.
var houseNow = time.Now

// houseLine is one parsed house price line.
type houseLine struct {
	n           int
	kind, model string
	shape       string // 1024x1024, or the video tier "480p+audio"
	res         string
	audio       bool
	price, min  float64
	maxSeconds  int
	recorded    bool
	date        string
	cost        float64
}

// houseFlags are the price flags a house share may not give: its line is its price.
var houseFlags = []string{"price-per-mp", "min-per-image", "price-per-second", "min-per-clip", "max-seconds",
	"upstream-price-per-mp", "upstream-min-per-image", "upstream-price-per-second", "upstream-min-per-clip"}

func houseNum(s string) (float64, bool) {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return v, err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0
}

// parseHouseLines reads a house price file. Every line must be well formed: one bad line refuses
// the share, naming it, so a typo can never start a house station at a wrong price.
func parseHouseLines(text string, now time.Time) ([]houseLine, error) {
	var out []houseLine
	seen := map[string]bool{}
	today := now.UTC().Format("2006-01-02")
	for i, raw := range strings.Split(text, "\n") {
		t := strings.TrimSpace(raw)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		bad := func(why string) error { return fmt.Errorf("line %d (%s): %s", i+1, t, why) }
		f := strings.Split(t, "|")
		if len(f) != 8 {
			return nil, bad("a house line has 8 fields: kind|model|shape|price|min|max_seconds|recorded date|recorded cost")
		}
		for k := range f {
			f[k] = strings.TrimSpace(f[k])
		}
		l := houseLine{n: i + 1, kind: f[0], model: f[1], shape: f[2]}
		if l.model == "" {
			return nil, bad("the model is missing")
		}
		if f[3] == "" {
			return nil, bad("the house price is missing")
		}
		var ok bool
		if l.price, ok = houseNum(f[3]); !ok {
			return nil, bad("the house price must be a number at or above 0")
		}
		switch l.kind {
		case protocol.ModalityImage:
			if l.shape != houseImageSize {
				return nil, bad("an image house line is " + houseImageSize + ", the house size")
			}
			if f[4] != "-" || f[5] != "-" {
				return nil, bad("the minimum of an image line is - (the house price is the minimum) and so is max_seconds")
			}
			l.min = l.price
		case protocol.ModalityVideo:
			res, sound, cut := strings.Cut(l.shape, "+")
			if !cut || !protocol.IsVideoResolution(res) || (sound != "audio" && sound != "silent") {
				return nil, bad("a video tier is written 480p+audio or 480p+silent (480p, 720p or 1080p)")
			}
			l.res, l.audio = res, sound == "audio"
			if l.min, ok = houseNum(f[4]); !ok {
				return nil, bad("the minimum per clip must be a number at or above 0")
			}
			n, err := strconv.Atoi(f[5])
			if err != nil || n < 1 || n > protocol.MaxVideoSeconds {
				return nil, bad("max_seconds must be 1 to 60")
			}
			l.maxSeconds = n
		default:
			return nil, bad("the kind must be image or video")
		}
		date, cost := f[6], f[7]
		switch {
		case date == "-" && cost == "-":
		case date == "" || date == "-" || cost == "" || cost == "-":
			return nil, bad("a live-cost record needs both the date and the reported cost (or - for both)")
		default:
			d, err := time.Parse("2006-01-02", date)
			if err != nil {
				return nil, bad("the recorded date must be YYYY-MM-DD")
			}
			if d.Format("2006-01-02") > today {
				return nil, bad("the recorded date " + date + " is in the future")
			}
			if l.cost, ok = houseNum(cost); !ok {
				return nil, bad("the reported cost must be a number at or above 0")
			}
			l.recorded, l.date = true, date
		}
		key := l.kind + "|" + l.model + "|" + l.shape
		if seen[key] {
			return nil, bad(l.model + " " + l.shape + " is listed twice")
		}
		seen[key] = true
		out = append(out, l)
	}
	return out, nil
}

// pickHouseLine finds the share's line: by kind and model, and for video by --resolution and
// --audio when given. More than one candidate is refused rather than guessed.
func pickHouseLine(lines []houseLine, kind, model, res string, audio, audioGiven bool) (houseLine, error) {
	var got []houseLine
	for _, l := range lines {
		if l.kind != kind || l.model != model {
			continue
		}
		if kind == protocol.ModalityVideo && ((res != "" && l.res != res) || (audioGiven && l.audio != audio)) {
			continue
		}
		got = append(got, l)
	}
	switch len(got) {
	case 0:
		at := ""
		if res != "" {
			at = " at " + res
		}
		return houseLine{}, fmt.Errorf("no house price line for %s%s (%s)", model, at, kind)
	case 1:
		return got[0], nil
	}
	return houseLine{}, fmt.Errorf("several house tiers for %s: pick one with --resolution and --audio", model)
}

// housePerMP is a house image price as price_out per 1,000,000 MP: the price / 1.048576 MP,
// rounded down to a whole credit, so the minimum decides at 1024x1024 (Z6).
func housePerMP(price float64) int64 {
	return int64(math.Floor(price*1e6/1.048576 + 1e-9))
}

// houseMaxOverCost is the most a house price may be over its recorded upstream cost (SB11).
const houseMaxOverCost = 10

// houseTierPrice is a house video tier's price per second from its recorded upstream cost per
// second: the cost x 2.5, rounded up to the cent (founder ruling 2026-12-12).
func houseTierPrice(cost float64) float64 {
	return math.Ceil(cost*2.5*100-1e-9) / 100
}

func houseFmt(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// applyHouseLine is Z6 for a share at cost: it reads the house price line and puts its price,
// minimum, shape and upstream cost in as the share's media flags, so every other media rule
// (S2, C1, N10) judges them as if typed. A share that is not at cost is untouched.
func applyHouseLine(m *mediaArgs, members []string) error {
	_, atCost := restValue(m.rest, "at-cost")
	path, hasPath := m.set["house-config"]
	isImage, isVideo := slicesHas(members, "image"), slicesHas(members, "video")
	if !atCost {
		if hasPath {
			return errors.New("--house-config is for the house's --at-cost media shares; drop it, or add --at-cost")
		}
		return nil
	}
	if !isImage && !isVideo {
		return nil
	}
	if isImage && isVideo {
		return errors.New("share image and video in two runs for now: one run with --media image, one with --media video")
	}
	if !hasPath || strings.TrimSpace(path) == "" {
		return errors.New("a media share at cost is the house's: it needs --house-config, the house price file with this model's line (docs/media-api.md Z6)")
	}
	for _, f := range houseFlags {
		if _, ok := m.set[f]; ok {
			return fmt.Errorf("a house media share takes its prices from its line in --house-config: drop --%s", f)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("--house-config: %w", err)
	}
	lines, err := parseHouseLines(string(raw), houseNow())
	if err != nil {
		return fmt.Errorf("--house-config %s %w", path, err)
	}
	kind := protocol.ModalityImage
	if isVideo {
		kind = protocol.ModalityVideo
	}
	audioV, audioGiven := m.set["audio"]
	l, err := pickHouseLine(lines, kind, m.model, m.set["resolution"], audioV == "true", audioGiven)
	if err != nil {
		return fmt.Errorf("--house-config %s: %w", path, err)
	}
	if !l.recorded {
		return fmt.Errorf("the house price for %s %s needs one live paid generation recorded first: add its date and reported cost to line %d of %s", l.model, l.shape, l.n, path)
	}
	if l.price < l.cost {
		return fmt.Errorf("the house price %s is below the recorded upstream cost %s (%s)", houseFmt(l.price), houseFmt(l.cost), l.date)
	}
	// SB11 (2026-12-13): a price far above the cost is a slipped decimal point, not a price.
	if l.cost > 0 && l.price > houseMaxOverCost*l.cost {
		return fmt.Errorf("the house price %s is more than %d times the recorded upstream cost %s (%s): check the line", houseFmt(l.price), houseMaxOverCost, houseFmt(l.cost), l.date)
	}
	if kind == protocol.ModalityImage {
		if v, ok := m.set["sizes"]; ok {
			for _, s := range strings.Split(v, ",") {
				if s != houseImageSize {
					return fmt.Errorf("a house image share makes only the house size %s: %s is not offered", houseImageSize, s)
				}
			}
		}
		m.set["sizes"] = houseImageSize
		m.set["price-per-mp"] = houseFmt(float64(housePerMP(l.price)) / 1e6)
		m.set["min-per-image"] = houseFmt(l.price)
		m.set["upstream-price-per-mp"] = "0"
		m.set["upstream-min-per-image"] = houseFmt(l.cost)
		return nil
	}
	m.set["resolution"] = l.res
	m.set["audio"] = strconv.FormatBool(l.audio)
	m.set["max-seconds"] = strconv.Itoa(l.maxSeconds)
	m.set["price-per-second"] = houseFmt(l.price)
	m.set["min-per-clip"] = houseFmt(l.min)
	m.set["upstream-price-per-second"] = houseFmt(l.cost)
	m.set["upstream-min-per-clip"] = "0"
	return nil
}

func slicesHas(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

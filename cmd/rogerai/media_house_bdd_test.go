package main

// media_house_bdd_test.go runs the CLI side of features/media/curated_media.feature's Z6 rule:
// a house media share at cost reads its house price line (--house-config) and does not start
// when the line is missing, malformed, has no live-cost record, or posts below the recorded
// upstream cost. "Registered" is the agentStart seam, as in media_share_bdd_test.go. The
// broker-side rows of the rule (the underwater rule on house stations) run in
// cmd/rogerai-broker; mediaHouseLater names them.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"rogerai.fm/roger/v7/internal/bddrun"
	"rogerai.fm/roger/v7/internal/protocol"
)

const curatedMediaFeatureCLI = "../../features/media/curated_media.feature"

// mediaHouseRun are the Z6 scenarios that are CLI-side.
var mediaHouseRun = []string{
	"Each house image model posts its round price at the house size",
	"The house video model posts 0.05 per second at 480p (founder ruling 2026-12-12)",
	"The house video max_seconds falls back to the model's own maximum",
	"A house video tier with no recorded upstream cost does not start",
	"No markup is applied to a house media price",
	"A house price below the recorded live upstream cost does not start",
	"A house image share at any size but 1024x1024 does not start",
	"A house media share with no live-cost record does not start",
	"A malformed house price line never lets a share start",
	"The Z6 rule binds house stations only",
	"The live-cost record reaches the broker only as the declared upstream floor",
}

// mediaHouseLater are the Z6 scenarios this harness does not run, and why.
var mediaHouseLater = map[string]string{
	"The underwater rule still binds house stations": "broker-side (C2 off air), covered by TestCuratedMediaC2BDD",
}

type houseState struct {
	*mediaShareState
	lines []string
	model string
	kind  string
	flags string // extra share flags (--sizes, --resolution, --audio)
}

func (h *houseState) path() string {
	p := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "house-media.conf")
	_ = os.WriteFile(p, []byte("# house media prices (Z6)\n"+strings.Join(h.lines, "\n")+"\n"), 0o600)
	return p
}

func (h *houseState) pin(kind, model, line string) {
	h.kind, h.model = kind, model
	h.lines = append(h.lines, line)
}

func (h *houseState) startShare() error {
	if h.kind == "" {
		h.kind, h.model = "image", "qwen/qwen-image-3"
	}
	writeAuth(h.t)
	h.cfg.Station = "house"
	up := "https://openrouter.ai/api/v1/images"
	if h.kind == "video" {
		up = "https://openrouter.ai/api/v1/videos"
	}
	h.share(fmt.Sprintf("%s --media %s --curated openrouter --at-cost --daily-budget 1 --upstream %s --upstream-key k --house-config %s --yes %s",
		h.model, h.kind, up, h.path(), h.flags))
	return nil
}

func (h *houseState) pinImage(model, price, cost string) error {
	h.pin("image", model, "image|"+model+"|1024x1024|"+price+"|-|-|2026-12-09|"+cost)
	return nil
}

func (h *houseState) pinImageNoCost(model, price string) error {
	h.pin("image", model, "image|"+model+"|1024x1024|"+price+"|-|-|-|-")
	return nil
}

func (h *houseState) pinVideo(model, res, price, min string, max int, date, cost string) error {
	h.pin("video", model, fmt.Sprintf("video|%s|%s+audio|%s|%s|%d|%s|%s", model, res, price, min, max, date, cost))
	return nil
}

func (h *houseState) pinVideoNoRecord(model, tier string) error {
	res, sound, _ := strings.Cut(tier, " ")
	shape, flags := res+"+audio", " --resolution "+res+" --audio"
	if sound == "silent" {
		shape, flags = res+"+silent", " --resolution "+res
	}
	h.pin("video", model, fmt.Sprintf("video|%s|%s|0.08|0.15|15|-|-", model, shape))
	h.flags = flags
	return nil
}

func (h *houseState) badLine(record string) error {
	fields := []string{"image", "qwen/qwen-image-3", "1024x1024", "0.05", "-", "-", "2026-12-09", "0.03"}
	switch record {
	case "missing a date":
		fields[6] = ""
	case "missing the reported cost":
		fields[7] = ""
	case "missing the house price":
		fields[3] = ""
	case "a reported cost of -0.03":
		fields[7] = "-0.03"
	case "a reported cost of NaN":
		fields[7] = "NaN"
	case "a house price of NaN":
		fields[3] = "NaN"
	case "a size that is not WIDTHxHEIGHT":
		fields[2] = "1024"
	case "a date in the future":
		fields[6] = time.Now().UTC().AddDate(0, 0, 2).Format("2006-01-02")
	default:
		return godog.ErrPending
	}
	h.pin("image", "qwen/qwen-image-3", strings.Join(fields, "|"))
	return nil
}

func (h *houseState) imagePosts(per1m float64, price float64) error {
	c, err := h.oneMedia()
	if err != nil {
		return err
	}
	if c.PriceOut != per1m || c.MinPerImage == nil || *c.MinPerImage != price || !c.CuratedAtCost || !c.Curated {
		return fmt.Errorf("price_out %v min %v at cost %v", c.PriceOut, c.MinPerImage, c.CuratedAtCost)
	}
	return nil
}

func (h *houseState) imageUpstream(list, floor float64) error {
	c, err := h.oneMedia()
	if err != nil {
		return err
	}
	if c.UpstreamPriceOut != list || c.UpstreamMinPerImage != floor {
		return fmt.Errorf("upstream list %v floor %v", c.UpstreamPriceOut, c.UpstreamMinPerImage)
	}
	return nil
}

func (h *houseState) onlySize(size string) error {
	c, err := h.oneMedia()
	if err != nil {
		return err
	}
	if len(c.MediaSizes) != 1 || c.MediaSizes[0] != size {
		return fmt.Errorf("sizes %v", c.MediaSizes)
	}
	return nil
}

func (h *houseState) imageCosts(price float64) error {
	c, err := h.oneMedia()
	if err != nil {
		return err
	}
	perImage := c.PriceOut / 1e6 * 1.048576
	if perImage > *c.MinPerImage || math.Max(*c.MinPerImage, perImage) != price {
		return fmt.Errorf("one image costs %v (unit part %v)", math.Max(*c.MinPerImage, perImage), perImage)
	}
	return nil
}

func (h *houseState) videoPosts(out, min float64, res, audio string, max int) error {
	c, err := h.oneMedia()
	if err != nil {
		return err
	}
	if c.PriceOut != out || c.MinPerClip == nil || *c.MinPerClip != min || c.Resolution != res || fmt.Sprint(c.Audio) != audio || c.MaxSeconds != max || !c.CuratedAtCost {
		return fmt.Errorf("video %+v", agentOffer(c))
	}
	return nil
}

func (h *houseState) videoUpstream(list, floor float64) error {
	c, err := h.oneMedia()
	if err != nil {
		return err
	}
	if c.UpstreamPriceOut != list || c.UpstreamMinPerClip != floor {
		return fmt.Errorf("upstream list %v floor %v", c.UpstreamPriceOut, c.UpstreamMinPerClip)
	}
	return nil
}

func (h *houseState) clipCosts(secs int, want float64) error {
	c, err := h.oneMedia()
	if err != nil {
		return err
	}
	got := math.Max(*c.MinPerClip, c.PriceOut/1e6*float64(secs))
	if math.Abs(got-want) > 1e-9 {
		return fmt.Errorf("a %d s clip costs %v, want %v", secs, got, want)
	}
	return nil
}

func (h *houseState) l2Takes(model string, max int) error {
	return h.pinVideo(model, "480p", "0.05", "0.15", max, "2026-12-12", "0.02")
}

func (h *houseState) declaresMax(max int) error {
	if err := h.startShare(); err != nil {
		return err
	}
	c, err := h.oneMedia()
	if err != nil {
		return err
	}
	if c.MaxSeconds != max {
		return fmt.Errorf("max_seconds %d", c.MaxSeconds)
	}
	return nil
}

func (h *houseState) needsRecord() error {
	return h.says("needs one live paid generation recorded first")
}

func (h *houseState) noMarkup(min float64) error {
	c, err := h.oneMedia()
	if err != nil {
		return err
	}
	if c.MinPerImage == nil || *c.MinPerImage != min {
		return fmt.Errorf("min_per_image %v", c.MinPerImage)
	}
	return nil
}

func (h *houseState) houseKeepsAll(credit float64) error {
	// At cost the house keeps the whole charge (C1): the share registers at cost, and one
	// 1024x1024 image is charged exactly the minimum.
	if err := h.imageCosts(credit); err != nil {
		return err
	}
	if c, _ := h.oneMedia(); !c.CuratedAtCost {
		return errors.New("not registered at cost")
	}
	return nil
}

func (h *houseState) withSizes(sizes string) error {
	h.flags = "--sizes " + sizes
	return h.startShare()
}

func (h *houseState) namesSizes(size, house string) error {
	if err := h.exitsNonZero(); err != nil {
		return err
	}
	if err := h.says(size); err != nil {
		return err
	}
	return h.says(house)
}

func (h *houseState) namesBadLine() error {
	if err := h.exitsBeforeRegistering(); err != nil {
		return err
	}
	return h.says("line 2") // the comment is line 1
}

func (h *houseState) acmeShare() error {
	writeAuth(h.t)
	h.cfg.Station = "acme"
	h.share("qwen/qwen-image-3 --media image --sizes 1024x1024 --price-per-mp 0.06 --min-per-image 0.07 --curated openrouter --daily-budget 1 " +
		"--upstream-price-per-mp 0.01 --upstream-min-per-image 0.03 --upstream https://openrouter.ai/api/v1/images --upstream-key k --yes")
	return nil
}

func (h *houseState) typedPrices() error {
	c, err := h.oneMedia()
	if err != nil {
		return err
	}
	if c.PriceOut != 60000 || *c.MinPerImage != 0.07 || c.CuratedAtCost {
		return fmt.Errorf("posted %v / %v at cost %v", c.PriceOut, *c.MinPerImage, c.CuratedAtCost)
	}
	return nil
}

func (h *houseState) startedFromLine() error {
	if err := h.pinImage("qwen/qwen-image-3", "0.05", "0.03"); err != nil {
		return err
	}
	return h.startShare()
}

func (h *houseState) costIsFloor() error {
	return h.imageUpstream(0, 0.03)
}

func (h *houseState) dateNowhere() error {
	c, err := h.oneMedia()
	if err != nil {
		return err
	}
	o := agentOffer(c)
	b, _ := json.Marshal(o)
	saved, _ := os.ReadFile(configPath())
	for _, where := range [][]byte{b, saved, []byte(h.out.String())} {
		if strings.Contains(string(where), "2026-12-09") {
			return fmt.Errorf("the recorded date leaked: %s", where)
		}
	}
	return nil
}

func mediaHouseSteps(sc *godog.ScenarioContext, h *houseState) {
	sc.Step(`^a consumer with a funded wallet of 10\.00 credits$`, func() error { return nil })
	sc.Step(`^the image switch and the video switch are on$`, func() error { return nil })
	sc.Step(`^the house station config pins "([^"]*)" at 1024x1024 for ([\d.]+) per image, recorded live on 2026-12-09 at ([\d.]+)$`, h.pinImage)
	sc.Step(`^"@house" starts its curated --at-cost "--media (image|video)" share of "?([^"]*?)"?$`, func(kind, _ string) error { return h.startShare() })
	sc.Step(`^the image offer posts price_out (\d+) per 1,000,000 megapixels and min_per_image ([\d.]+)$`, h.imagePosts)
	sc.Step(`^it declares an upstream list of ([\d.]+) per megapixel and an upstream floor of ([\d.]+) per image$`, h.imageUpstream)
	sc.Step(`^its only size is "([^"]*)"$`, h.onlySize)
	sc.Step(`^one 1024x1024 image costs the consumer exactly ([\d.]+)$`, h.imageCosts)
	sc.Step(`^the house station config pins "([^"]*)" at (\S+) with audio for ([\d.]+) per second and ([\d.]+) per clip, max_seconds (\d+), recorded live on (\S+) at ([\d.]+) per second$`, h.pinVideo)
	sc.Step(`^the video offer posts price_out (\d+) per 1,000,000 seconds and min_per_clip ([\d.]+), at "([^"]*)" with audio (true|false) and max_seconds (\d+)$`, h.videoPosts)
	sc.Step(`^it declares an upstream list of (\d+) per 1,000,000 seconds and an upstream floor of ([\d.]+) per clip$`, h.videoUpstream)
	sc.Step(`^a (\d+) second clip costs the consumer (?:exactly )?([\d.]+)(?:, the minimum)?$`, h.clipCosts)
	sc.Step(`^live check L2 shows "([^"]*)" refuses 15 seconds and takes at most (\d+)$`, h.l2Takes)
	sc.Step(`^the house station config is written$`, func() error { return nil })
	sc.Step(`^the house video offer declares max_seconds (\d+)$`, h.declaresMax)
	sc.Step(`^the house station config pins "([^"]*)" at (.+) with no live-cost record$`, h.pinVideoNoRecord)
	sc.Step(`^"@house" starts its media share$`, h.startShare)
	sc.Step(`^"@house" starts the curated media share$`, h.startShare)
	sc.Step(`^the message says the price needs one live paid generation recorded first$`, h.needsRecord)
	sc.Step(`^the house station config pins "([^"]*)" at 1024x1024 for ([\d.]+) per image$`, func(m, p string) error { return h.pinImage(m, p, "0.03") })
	sc.Step(`^the posted min_per_image is ([\d.]+), not [\d.]+$`, h.noMarkup)
	sc.Step(`^the operator credit for one 1024x1024 image is ([\d.]+) and the network keeps 0$`, h.houseKeepsAll)
	sc.Step(`^the house station config pins "([^"]*)" for ([\d.]+), recorded live on 2026-12-09 at ([\d.]+)$`, h.pinImage)
	sc.Step(`^"@house" starts its media share with sizes "([^"]*)"$`, h.withSizes)
	sc.Step(`^the command exits non-zero naming the size "([^"]*)" and the house size "([^"]*)"$`, h.namesSizes)
	sc.Step(`^the house station config pins "([^"]*)" for ([\d.]+) per image with no live-cost record$`, h.pinImageNoCost)
	sc.Step(`^the house station config's line for the model is (.+)$`, h.badLine)
	sc.Step(`^the command exits non-zero naming the bad line$`, h.namesBadLine)
	sc.Step(`^an operator "@acme" that is not the house account$`, func() error { return nil })
	sc.Step(`^"@acme" starts a curated "--media image" share with its posted pair and upstream pair and no live-cost record$`, h.acmeShare)
	sc.Step(`^the share starts and its posted prices are the ones it typed$`, h.typedPrices)
	sc.Step(`^a house media station started from its house price line$`, h.startedFromLine)
	sc.Step(`^the line's reported cost is in the signed registration as the upstream floor \(or list, for video\)$`, h.costIsFloor)
	sc.Step(`^the line's date is not in the registration, the heartbeat or any public listing$`, h.dateNowhere)
	sc.Step(`^the command exits non-zero$`, h.exitsNonZero)
	sc.Step(`^nothing is registered$`, h.nothingRegistered)
	sc.Step(`^the command (exits non-zero: .*)$`, h.commandOutcome)
}

func TestHouseMediaCLIBDD(t *testing.T) {
	h := &houseState{mediaShareState: &mediaShareState{t: t}}
	paths := bddrun.Scenarios(curatedMediaFeatureCLI, bddrun.Titled(false, mediaHouseRun...))
	suite := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			sc.Before(func(ctx contextT, _ *godog.Scenario) (contextT, error) {
				h.reset()
				h.lines, h.model, h.kind, h.flags = nil, "", "", ""
				return ctx, nil
			})
			mediaHouseSteps(sc, h)
		},
		Options: &godog.Options{Format: "pretty", TestingT: t, Strict: true, Paths: paths},
	}
	if bddrun.Run(suite) != 0 {
		t.Fatal("curated_media Z6 CLI scenarios failed")
	}
	_ = protocol.ModalityImage
	_ = mediaHouseLater
}

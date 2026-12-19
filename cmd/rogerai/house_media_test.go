package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// houseMediaFixture is the house media price file as recorded live (Z6): the five image models
// at the founders' 2026-12-09 prices over their 2026-12-09 upstream cost, and
// x-ai/grok-imagine-video-1.5-lite at 480p and 720p with sound, recorded 2026-12-12 (live checks
// L1 to L9: 0.02 per second at 480p, 0.03 per second at 720p; 720p's house price is 0.03 x 2.5
// rounded up to the cent, 0.08). The silent tier is not offered: the live silent clip put its
// moov after the mdat, which R3 refuses.
const houseMediaFixture = `# kind|model|shape|price|min|max_seconds|recorded date|recorded cost
image|black-forest-labs/flux-3-image-klein|1024x1024|0.015|-|-|2026-12-09|0.009
image|bytedance-seed/seedream-5-0-flash|1024x1024|0.03|-|-|2026-12-09|0.018
image|qwen/qwen-image-3|1024x1024|0.05|-|-|2026-12-09|0.03
image|x-ai/grok-imagine-image-2.0|1024x1024|0.08|-|-|2026-12-09|0.06
image|google/gemini-3.1-flash-image|1024x1024|0.09|-|-|2026-12-09|0.067
video|x-ai/grok-imagine-video-1.5-lite|480p+audio|0.05|0.15|15|2026-12-12|0.02
video|x-ai/grok-imagine-video-1.5-lite|720p+audio|0.08|0.15|15|2026-12-12|0.03
`

func TestHouseLinesParseTheFixture(t *testing.T) {
	now := time.Date(2026, 12, 12, 23, 0, 0, 0, time.UTC)
	lines, err := parseHouseLines(houseMediaFixture, now)
	require.NoError(t, err)
	require.Len(t, lines, 7)
	l, err := pickHouseLine(lines, "video", "x-ai/grok-imagine-video-1.5-lite", "720p", true, true)
	require.NoError(t, err)
	require.Equal(t, 0.08, l.price)
	require.Equal(t, 0.15, l.min)
	require.Equal(t, 15, l.maxSeconds)
	require.Equal(t, 0.03, l.cost)
	require.Equal(t, "2026-12-12", l.date)
	// Two video tiers: the share must name one.
	_, err = pickHouseLine(lines, "video", "x-ai/grok-imagine-video-1.5-lite", "", false, false)
	require.ErrorContains(t, err, "--resolution")
	l, err = pickHouseLine(lines, "image", "qwen/qwen-image-3", "", false, false)
	require.NoError(t, err)
	require.Equal(t, int64(47683), housePerMP(l.price))
	for price, per := range map[float64]int64{0.015: 14305, 0.03: 28610, 0.05: 47683, 0.08: 76293, 0.09: 85830} {
		require.Equal(t, per, housePerMP(price), price)
	}
	_, err = pickHouseLine(lines, "image", "acme/none", "", false, false)
	require.ErrorContains(t, err, "no house price line for acme/none")
	// The 720p house price is the upstream cost x 2.5, rounded up to the cent (2026-12-12).
	require.Equal(t, 0.08, houseTierPrice(0.03))
	require.Equal(t, 0.05, houseTierPrice(0.02))
	require.Equal(t, 0.35, houseTierPrice(0.14))
}

func TestHouseLinesRefuseBadLines(t *testing.T) {
	now := time.Date(2026, 12, 12, 23, 0, 0, 0, time.UTC)
	for line, says := range map[string]string{
		"image|qwen/qwen-image-3|1024x1024|0.05|-|-":                    "8 fields",
		"image|qwen/qwen-image-3|1024x1024|0.05|-|-|2026-12-13|0.03":    "in the future",
		"image|qwen/qwen-image-3|1024x1024|0.05|-|-|2026-13-01|0.03":    "date",
		"image|qwen/qwen-image-3|1024x1024|0.05|-|-|-|0.03":             "date and the reported cost",
		"image|qwen/qwen-image-3|1024x1024|Inf|-|-|2026-12-09|0.03":     "house price",
		"image|qwen/qwen-image-3|512x512|0.05|-|-|2026-12-09|0.03":      "1024x1024",
		"music|qwen/qwen-image-3|1024x1024|0.05|-|-|2026-12-09|0.03":    "image or video",
		"video|m|480p|0.05|0.15|15|2026-12-09|0.02":                     "480p+audio or 480p+silent",
		"video|m|480p+audio|0.05|0.15|61|2026-12-09|0.02":               "max_seconds",
		"video|m|480p+audio|0.05|x|15|2026-12-09|0.02":                  "minimum",
		"image||1024x1024|0.05|-|-|2026-12-09|0.03":                     "model",
		"image|qwen/qwen-image-3|1024x1024|0.05|0.05|-|2026-12-09|0.03": "the minimum of an image line is -",
	} {
		_, err := parseHouseLines("# head\n"+line+"\n", now)
		require.ErrorContains(t, err, says, line)
		require.ErrorContains(t, err, "line 2", line)
	}
	// Duplicate lines for one model and shape are refused.
	_, err := parseHouseLines("image|q|1024x1024|0.05|-|-|2026-12-09|0.03\nimage|q|1024x1024|0.06|-|-|2026-12-09|0.03\n", now)
	require.ErrorContains(t, err, "twice")
}

func TestHouseShareNeedsItsLine(t *testing.T) {
	s := &mediaShareState{t: t}
	s.reset()
	writeAuth(t)
	// At cost without --house-config: refused before anything registers.
	s.share("qwen/qwen-image-3 --media image --curated openrouter --at-cost --daily-budget 1 --sizes 1024x1024 --price-per-mp 0.047683 --min-per-image 0.05 " +
		"--upstream-price-per-mp 0 --upstream-min-per-image 0.03 --upstream https://openrouter.ai/api/v1/images --upstream-key k --yes")
	require.ErrorContains(t, s.err, "--house-config")
	require.Empty(t, s.started)
	// With the line, a price flag is refused: the line is the price.
	p := filepath.Join(t.TempDir(), "house.conf")
	require.NoError(t, os.WriteFile(p, []byte(houseMediaFixture), 0o600))
	s.share("qwen/qwen-image-3 --media image --curated openrouter --at-cost --daily-budget 1 --min-per-image 0.06 --house-config " + p +
		" --upstream https://openrouter.ai/api/v1/images --upstream-key k --yes")
	require.ErrorContains(t, s.err, "--min-per-image")
	require.Empty(t, s.started)
	// --house-config on a share that is not at cost means nothing.
	s.share("qwen/qwen-image-3 --media image --curated openrouter --daily-budget 1 --house-config " + p +
		" --upstream https://openrouter.ai/api/v1/images --upstream-key k --yes")
	require.ErrorContains(t, s.err, "--at-cost")
	// The video tier is picked by --resolution and --audio.
	s.share("x-ai/grok-imagine-video-1.5-lite --media video --curated openrouter --at-cost --daily-budget 1 --resolution 720p --audio --aspects 16:9,9:16,1:1 --house-config " + p +
		" --upstream https://openrouter.ai/api/v1/videos --upstream-key k --yes")
	require.NoError(t, s.err, s.out.String())
	c, err := s.oneMedia()
	require.NoError(t, err)
	require.Equal(t, 80000.0, c.PriceOut)
	require.Equal(t, 30000.0, c.UpstreamPriceOut)
	require.Equal(t, "720p", c.Resolution)
	require.True(t, strings.Contains(s.out.String(), "0.08 per second"))
}

// SB11 (2026-12-13): a mistyped house price does not start: below the recorded cost, as before,
// and now also more than 10 times it (0.5 typed for 0.05 is 25 times the cost).
func TestHousePriceFarAboveCostDoesNotStart(t *testing.T) {
	s := &mediaShareState{t: t}
	s.reset()
	writeAuth(t)
	for line, want := range map[string]string{
		"video|x-ai/grok-imagine-video-1.5-lite|480p+audio|0.5|0.15|15|2026-12-12|0.02":  "more than 10 times",
		"video|x-ai/grok-imagine-video-1.5-lite|480p+audio|0.01|0.15|15|2026-12-12|0.02": "below the recorded upstream cost",
		"image|qwen/qwen-image-3|1024x1024|0.5|-|-|2026-12-09|0.03":                      "more than 10 times",
	} {
		p := filepath.Join(t.TempDir(), "house.conf")
		require.NoError(t, os.WriteFile(p, []byte(line+"\n"), 0o600))
		if strings.HasPrefix(line, "video") {
			s.share("x-ai/grok-imagine-video-1.5-lite --media video --curated openrouter --at-cost --daily-budget 1 --resolution 480p --audio --house-config " + p +
				" --upstream https://openrouter.ai/api/v1/videos --upstream-key k --yes")
		} else {
			s.share("qwen/qwen-image-3 --media image --curated openrouter --at-cost --daily-budget 1 --house-config " + p +
				" --upstream https://openrouter.ai/api/v1/images --upstream-key k --yes")
		}
		require.ErrorContains(t, s.err, want, line)
		require.Empty(t, s.started, line)
	}
	// 2.5 times the cost (the house rule) starts.
	p := filepath.Join(t.TempDir(), "house.conf")
	require.NoError(t, os.WriteFile(p, []byte(houseMediaFixture), 0o600))
	s.share("x-ai/grok-imagine-video-1.5-lite --media video --curated openrouter --at-cost --daily-budget 1 --resolution 480p --audio --house-config " + p +
		" --upstream https://openrouter.ai/api/v1/videos --upstream-key k --yes")
	require.NoError(t, s.err, s.out.String())
}

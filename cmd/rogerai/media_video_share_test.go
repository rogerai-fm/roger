package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCheckAspects(t *testing.T) {
	got, err := checkAspects("9:16,1:1")
	require.NoError(t, err)
	require.Equal(t, []string{"9:16", "1:1"}, got)
	for v, says := range map[string]string{"16:9,16:9": "16:9 is listed twice", "4:3": "aspect 4:3: use 16:9, 9:16 or 1:1",
		"16:9,": "--aspects needs 16:9, 9:16 or 1:1", "": "--aspects needs", "16:09": "aspect 16:09"} {
		_, err := checkAspects(v)
		require.ErrorContains(t, err, says, v)
	}
	require.Equal(t, []string{"16:9"}, videoAspectsOf(MediaDecl{}))
}

// A curated video share signs the upstream pair it pays (C1): per 1M seconds and per clip.
func TestCuratedVideoShareConfig(t *testing.T) {
	s := &mediaShareState{t: t}
	s.reset()
	require.NoError(t, s.loggedIn("@house"))
	s.share("x-ai/grok-imagine-video-1.5-lite --media video --resolution 480p --max-seconds 15 --audio --aspects 16:9,9:16,1:1 " +
		"--price-per-second 0.05 --min-per-clip 0.15 --curated openrouter --daily-budget 1 " +
		"--upstream-price-per-second 0.02 --upstream-min-per-clip 0 --upstream https://openrouter.ai/api/v1/videos --upstream-key k --yes")
	require.NoError(t, s.err, s.out.String())
	c, err := s.oneMedia()
	require.NoError(t, err)
	require.Equal(t, 50000.0, c.PriceOut)
	require.Equal(t, 20000.0, c.UpstreamPriceOut)
	require.Equal(t, 0.0, c.UpstreamMinPerClip)
	require.True(t, c.Curated)
	require.False(t, c.CuratedAtCost)
	require.NotNil(t, c.MediaBudget)
	require.Equal(t, []string{"16:9", "9:16", "1:1"}, c.Aspects)
	require.Contains(t, s.out.String(), "shapes 16:9, 9:16, 1:1")
	require.Contains(t, s.out.String(), "on air - x-ai/grok-imagine-video-1.5-lite · video · 480p, with audio, up to 15 seconds")
}

package agent

import (
	"testing"

	"github.com/stretchr/testify/require"
	"rogerai.fm/roger/v7/internal/protocol"
)

// A video share's offer carries its aspects and, when curated, its declared upstream floor per
// clip (P5, C1); every other offer's signed bytes are unchanged.
func TestVideoOfferOfCarriesAspectsAndClipFloor(t *testing.T) {
	min := 0.15
	cfg := Config{Model: "x-ai/grok-imagine-video-1.5-lite", Modality: protocol.ModalityVideo, Resolution: "480p",
		Audio: true, MaxSeconds: 15, MinPerClip: &min, PriceOut: 50000, Aspects: []string{"16:9", "9:16"}}
	o := offerOf(cfg)
	require.Equal(t, []string{"16:9", "9:16"}, o.Aspects)
	require.Nil(t, o.UpstreamMinPerClip, "a share that is not curated declares no upstream floor")
	require.Empty(t, o.OfferError())

	cfg.Curated, cfg.CuratedProvider, cfg.UpstreamPriceOut, cfg.UpstreamMinPerClip = true, "openrouter", 20000, 0
	o = offerOf(cfg)
	require.NotNil(t, o.UpstreamMinPerClip)
	require.Equal(t, 0.0, *o.UpstreamMinPerClip)
	require.Nil(t, o.UpstreamMinPerImage)

	img := Config{Model: "qwen/qwen-image-3", Modality: protocol.ModalityImage, MediaSizes: []string{"1024x1024"}, MinPerImage: &min, Curated: true}
	require.Nil(t, offerOf(img).UpstreamMinPerClip)
	require.Nil(t, offerOf(img).Aspects)
}

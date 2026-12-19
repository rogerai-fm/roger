package protocol

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// The declared upstream floor per file (C1, curated_media.feature) belongs to its own media
// modality, is a finite number at least 0, and is signed with the rest of the offer.
func TestUpstreamFloorBelongsToItsModality(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	img := func() ModelOffer {
		return ModelOffer{Model: "m", Modality: ModalityImage, Sizes: []string{"1024x1024"}, MinPerImage: f(0.03), PriceOut: 7000}
	}
	o := img()
	o.UpstreamMinPerImage = f(0.01)
	require.Empty(t, o.mediaOfferError())
	o.UpstreamMinPerImage = f(-0.01)
	require.Contains(t, o.mediaOfferError(), "upstream_min_per_image")
	o = img()
	o.UpstreamMinPerClip = f(0.5)
	require.Contains(t, o.mediaOfferError(), "cannot carry upstream_min_per_clip")
	chat := ModelOffer{Model: "m", UpstreamMinPerImage: f(0.01)}
	require.Contains(t, chat.mediaOfferError(), "cannot carry upstream_min_per_image")
	// Signed bytes: the field is omitted when unset, present when set.
	plain := NodeRegistration{NodeID: "n", Offers: []ModelOffer{img()}}.regSigningBytes()
	require.NotContains(t, string(plain), "upstream_min_per_image")
	o = img()
	o.UpstreamMinPerImage = f(0.01)
	signed := NodeRegistration{NodeID: "n", Offers: []ModelOffer{o}}.regSigningBytes()
	require.Contains(t, string(signed), `"upstream_min_per_image":0.01`)
}

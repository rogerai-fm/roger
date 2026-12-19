package protocol

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// The media offer rules as units (the behavior is pinned by features/media/offer_modality.feature,
// run against the broker's register door; these keep the protocol package's own floor honest).

func fp(v float64) *float64 { return &v }

func img(sizes ...string) ModelOffer {
	return ModelOffer{Model: "i", Modality: ModalityImage, Sizes: sizes, PriceOut: 7000, MinPerImage: fp(0.003)}
}

func vid() ModelOffer {
	return ModelOffer{Model: "v", Modality: ModalityVideo, Resolution: "720p", MaxSeconds: 10, PriceOut: 140000, MinPerClip: fp(0.4)}
}

func TestMediaHelpers(t *testing.T) {
	for m, want := range map[string]bool{"": true, "chat": true, "text": true, "tts": false, "search": false, "image": false, "video": false, "music": false} {
		require.Equal(t, want, IsChatModality(m), m)
	}
	require.True(t, IsMedia(ModalityImage))
	require.True(t, IsMedia(ModalityVideo))
	require.False(t, IsMedia("Image"))
	require.Equal(t, int64(4300800), ImagePixels(1792, 2400))
	require.Equal(t, 4.3008, Megapixels(4300800))
	require.Equal(t, 0.007, PerUnit(7000))
	require.Equal(t, "1536x1024", img("1536x1024", "1024x1024").DefaultSize())
	require.Equal(t, "", ModelOffer{}.DefaultSize())
	require.Equal(t, UnitMegapixel, canonicalUnit(ModalityImage))
	require.Equal(t, UnitSecond, canonicalUnit(ModalityVideo))

	now := time.Now().UTC()
	o := img("1024x1024")
	o.PriceIn = 5000
	require.Equal(t, 7000.0, o.MediaUnitPrice(now))
	o.Schedule = []PriceWindow{{Start: now.Add(-time.Minute).Format("15:04"), End: now.Add(2 * time.Minute).Format("15:04"), In: 9, Out: 3500}}
	require.Equal(t, 3500.0, o.MediaUnitPrice(now))
}

func TestParseImageSize(t *testing.T) {
	for s, ok := range map[string]bool{
		"1024x1024": true, "256x256": true, "4096x4096": true, "1000x1000": true, "1792x2400": true,
		"248x256": false, "4104x256": false, "1025x1024": false, "01024x1024": false, "1024X1024": false,
		"1024": false, "": false, "+1024x1024": false, "1024 x 1024": false, "１０２４x1024": false,
	} {
		w, h, got := ParseImageSize(s)
		require.Equal(t, ok, got, s)
		if ok {
			require.Positive(t, w)
			require.Positive(t, h)
		}
	}
}

func TestMediaOfferError(t *testing.T) {
	nineSizes := []string{"256x256", "264x256", "272x256", "280x256", "288x256", "296x256", "304x256", "312x256", "320x256"}
	withSched := func(o ModelOffer, w PriceWindow) ModelOffer { o.Schedule = []PriceWindow{w}; return o }
	set := func(o ModelOffer, f func(*ModelOffer)) ModelOffer { f(&o); return o }
	cases := []struct {
		o    ModelOffer
		want string // substring; "" = accepted
	}{
		{img("1024x1024"), ""},
		{vid(), ""},
		{set(vid(), func(o *ModelOffer) { o.Audio = true }), ""},
		{ModelOffer{Model: "c", Sizes: []string{"1024x1024"}}, "chat offer \"c\" cannot carry sizes"},
		{ModelOffer{Model: "c", Modality: "text", MinPerClip: fp(1)}, "chat offer \"c\" cannot carry min_per_clip"},
		{ModelOffer{Model: "t", Modality: ModalityTTS, Audio: true}, "tts offer \"t\" cannot carry audio"},
		{ModelOffer{Model: "s", Modality: ModalitySearch, Engine: EngineSearXNG, MaxSeconds: 10}, "search offer \"s\" cannot carry max_seconds"},
		{set(img("1024x1024"), func(o *ModelOffer) { o.Resolution = "720p" }), "cannot carry resolution"},
		{set(vid(), func(o *ModelOffer) { o.MinPerImage = fp(0.1) }), "cannot carry min_per_image"},
		{set(img(), func(o *ModelOffer) { o.MinPerImage = nil }), "missing sizes and min_per_image"},
		{set(vid(), func(o *ModelOffer) { o.Resolution, o.MaxSeconds, o.MinPerClip = "", 0, nil }), "missing resolution and max_seconds and min_per_clip"},
		{set(img("1024x1024"), func(o *ModelOffer) { o.PriceOut = math.NaN() }), "finite"},
		{set(img("1024x1024"), func(o *ModelOffer) { o.PriceIn = math.Inf(1) }), "finite"},
		{withSched(img("1024x1024"), PriceWindow{Out: math.NaN()}), "window price must be a finite"},
		{img(nineSizes...), "declares 9 sizes"},
		{img("1024x1020"), "invalid size"},
		{img("1024x1024", "1536x1024", "1024x1024"), "duplicate size \"1024x1024\""},
		{set(img("1024x1024"), func(o *ModelOffer) { o.MinPerImage = fp(-1) }), "min_per_image must be"},
		{set(img("1024x1024"), func(o *ModelOffer) { o.MinPerImage = fp(math.NaN()) }), "min_per_image must be"},
		{set(vid(), func(o *ModelOffer) { o.Resolution = "4k" }), "resolution \"4k\""},
		{set(vid(), func(o *ModelOffer) { o.MaxSeconds = 61 }), "max_seconds 61"},
		{set(vid(), func(o *ModelOffer) { o.MaxSeconds = -1 }), "max_seconds -1"},
		{set(vid(), func(o *ModelOffer) { o.MinPerClip = fp(math.Inf(1)) }), "min_per_clip must be"},
		{set(img("1024x1024"), func(o *ModelOffer) { o.Engine = EngineBrave }), "cannot carry engine"},
	}
	for _, c := range cases {
		got := c.o.OfferError()
		if c.want == "" {
			require.Empty(t, got, "%+v", c.o)
			continue
		}
		require.Contains(t, got, c.want, "%+v", c.o)
	}
}

func TestNormalizeMedia(t *testing.T) {
	o := img("1024x1024")
	o.Unit, o.PriceIn, o.Ctx, o.CtxEstimated, o.Capabilities = "token", 5000, 131072, true, []string{"vision", "tools"}
	o.Schedule = []PriceWindow{{Start: "00:00", End: "01:00", In: 9000, Out: 12000}}
	o.Taxonomy.Category, o.Taxonomy.Subcategory, o.Taxonomy.TaxonomySource = "language", "chat", SourceDeclared
	o.Normalize()
	require.Equal(t, UnitMegapixel, o.Unit)
	require.Zero(t, o.PriceIn)
	require.Zero(t, o.Schedule[0].In)
	require.Equal(t, 12000.0, o.Schedule[0].Out)
	require.Nil(t, o.Capabilities)
	require.Zero(t, o.Ctx)
	require.False(t, o.CtxEstimated)
	require.Equal(t, "generation", o.Taxonomy.Category)
	require.Equal(t, ModalityImage, o.Taxonomy.Subcategory)
	require.Empty(t, o.Taxonomy.TaxonomySource)

	v := vid()
	v.Normalize()
	require.Equal(t, UnitSecond, v.Unit)
	require.Equal(t, "video", v.Taxonomy.Subcategory)
}

package protocol

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// The video offer's aspects (P5, 2026-12-12) and the video job body (N3).

func TestVideoOfferAspects(t *testing.T) {
	set := func(f func(*ModelOffer)) ModelOffer { o := vid(); f(&o); return o }
	cases := []struct {
		o    ModelOffer
		want string // substring; "" = accepted
	}{
		{set(func(o *ModelOffer) { o.Aspects = []string{"16:9"} }), ""},
		{set(func(o *ModelOffer) { o.Aspects = []string{"16:9", "9:16", "1:1"} }), ""},
		{set(func(o *ModelOffer) { o.Aspects = nil }), ""}, // an offer that names none makes 16:9
		{set(func(o *ModelOffer) { o.Aspects = []string{"4:3"} }), `has aspect "4:3": want 16:9, 9:16 or 1:1`},
		{set(func(o *ModelOffer) { o.Aspects = []string{"16:9", "16:9"} }), `declares the duplicate aspect "16:9"`},
		{set(func(o *ModelOffer) { o.Aspects = []string{"16:9", "9:16", "1:1", "16:9"} }), "at most 3"},
		{set(func(o *ModelOffer) { o.Aspects = []string{"16:9", ""} }), `has aspect ""`},
		{func() ModelOffer { o := img("1024x1024"); o.Aspects = []string{"16:9"}; return o }(), "cannot carry aspects"},
	}
	for _, c := range cases {
		got := c.o.OfferError()
		if c.want == "" {
			require.Empty(t, got, "%+v", c.o.Aspects)
		} else {
			require.Contains(t, got, c.want, "%+v", c.o.Aspects)
		}
	}
	require.Equal(t, []string{"16:9"}, vid().VideoAspects())
	o := vid()
	o.Aspects = []string{"9:16", "1:1"}
	require.Equal(t, []string{"9:16", "1:1"}, o.VideoAspects())
	require.True(t, o.MakesAspect("1:1"))
	require.False(t, o.MakesAspect("16:9"))
	require.True(t, vid().MakesAspect("16:9"))
	for a, ok := range map[string]bool{"16:9": true, "9:16": true, "1:1": true, "4:3": false, "16:09": false, "": false} {
		require.Equal(t, ok, IsVideoAspect(a), a)
	}
}

func TestVideoAspectsKeepOtherSignedBytes(t *testing.T) {
	// omitempty: an offer with no aspects serializes as before the field existed.
	b, err := json.Marshal(vid())
	require.NoError(t, err)
	require.NotContains(t, string(b), "aspects")
	o := vid()
	o.Aspects = []string{"16:9", "9:16"}
	b, err = json.Marshal(o)
	require.NoError(t, err)
	require.Contains(t, string(b), `"aspects":["16:9","9:16"]`)
}

func TestMediaVideoJobBody(t *testing.T) {
	b, err := json.Marshal(MediaVideoJob{Model: "m", Prompt: "p", Seconds: 5, Aspect: "9:16", Resolution: "480p", Audio: false})
	require.NoError(t, err)
	// every field is present, audio false included: the station is told the sound it must make (V4).
	require.JSONEq(t, `{"model":"m","prompt":"p","seconds":5,"aspect":"9:16","resolution":"480p","audio":false}`, string(b))
}

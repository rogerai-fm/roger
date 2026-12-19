package store

// grant_media_price_parity_test.go: a grant's own media prices (founder ruling 2026-12-10, Q6),
// on BOTH backends. Prices are per 1,000,000 units, the unit of the media offers: megapixels for
// image, seconds for video. A grant with no media price for a modality does not cover it.

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func pf(v float64) *float64 { return &v }

func TestGrantMediaPriceParity(t *testing.T) {
	for name, s := range parityStores(t) {
		t.Run(name, func(t *testing.T) {
			sfx := time.Now().Format("150405.000000")
			owner := "own-media-" + sfx
			g := Grant{ID: "grant_m1_" + sfx, SecretHash: "hm1-" + sfx, Owner: owner, Label: "media", PriceOut: 0.5,
				PriceImage: pf(4000), CreatedAt: 1}
			require.NoError(t, s.CreateGrant(g))
			none := Grant{ID: "grant_m2_" + sfx, SecretHash: "hm2-" + sfx, Owner: owner, Label: "chat", PriceOut: 0.5, CreatedAt: 2}
			require.NoError(t, s.CreateGrant(none))

			got, ok, err := s.GrantBySecretHash("hm1-" + sfx)
			require.NoError(t, err)
			require.True(t, ok)
			require.NotNil(t, got.PriceImage)
			require.Equal(t, 4000.0, *got.PriceImage)
			require.Nil(t, got.PriceVideo, "no video price: the grant does not cover video")
			got, _, _ = s.GrantBySecretHash("hm2-" + sfx)
			require.Nil(t, got.PriceImage)
			require.Nil(t, got.PriceVideo)

			// A patch lowers a media price and keeps the other.
			patched, ok, err := s.UpdateGrant(g.ID, owner, GrantPatch{PriceImage: pf(3000)})
			require.NoError(t, err)
			require.True(t, ok)
			require.Equal(t, 3000.0, *patched.PriceImage)
			require.Nil(t, patched.PriceVideo)
			list, err := s.GrantsByOwner(owner)
			require.NoError(t, err)
			for _, l := range list {
				if l.ID == g.ID {
					require.Equal(t, 3000.0, *l.PriceImage, "the patch is stored")
				}
			}

			// A reprice with media prices replaces both; one without keeps them.
			kept, ok, err := s.RepriceGrant(g.ID, owner, "hm1b-"+sfx, 0, 0.6, GrantScope{})
			require.NoError(t, err)
			require.True(t, ok)
			require.Equal(t, 3000.0, *kept.PriceImage, "a reprice that names no media price keeps it")
			repriced, ok, err := s.RepriceGrant(g.ID, owner, "hm1c-"+sfx, 0, 0.6, GrantScope{Media: &GrantMediaPrices{Video: pf(20000)}})
			require.NoError(t, err)
			require.True(t, ok)
			require.Nil(t, repriced.PriceImage, "a reprice that names media prices replaces both")
			require.Equal(t, 20000.0, *repriced.PriceVideo)
			require.False(t, repriced.Free)

			// A grant priced on media only is not free.
			mediaOnly, ok, err := s.RepriceGrant(none.ID, owner, "hm2b-"+sfx, 0, 0, GrantScope{Media: &GrantMediaPrices{Image: pf(5000)}})
			require.NoError(t, err)
			require.True(t, ok)
			require.False(t, mediaOnly.Free, "a media price makes the grant priced")
			require.True(t, mediaOnly.Priced())

			// The copy an account added reads the media prices too.
			require.NoError(t, s.AddGrantToWallet("u_media_"+sfx, g.ID, repriced.Gen, map[string][]string{"n1-media": {"m"}}, 5, time.Unix(1_000, 0)))
			adds, err := s.GrantAddsOfWallet("u_media_" + sfx)
			require.NoError(t, err)
			require.Len(t, adds, 1)
			require.Equal(t, 20000.0, *adds[0].Grant.PriceVideo)
		})
	}
}

func TestGrantMediaPriceOf(t *testing.T) {
	g := Grant{PriceOut: 1, PriceImage: pf(4000)}
	p, ok := g.MediaPrice("image")
	require.True(t, ok)
	require.Equal(t, 4000.0, p)
	_, ok = g.MediaPrice("video")
	require.False(t, ok, "no video price: not covered")
	_, ok = g.MediaPrice("chat")
	require.False(t, ok)

	neg := Grant{PriceImage: pf(-5)}
	p, ok = neg.MediaPrice("image")
	require.True(t, ok)
	require.Zero(t, p, "a negative stored price is clamped to 0, never a credit")

	// The free flag never gives media a price of 0 (review of 838f013b0, M10): only the grant's
	// own media price covers media. A free grant key stays free through the request's pricing.
	free := Grant{Free: true, PriceImage: pf(4000)}
	p, ok = free.MediaPrice("image")
	require.True(t, ok)
	require.Equal(t, 4000.0, p, "the media price stands whatever the free flag says")
	require.False(t, free.Priced())
	_, ok = Grant{Free: true}.MediaPrice("image")
	require.False(t, ok, "a free grant with no media price does not cover media")

	require.True(t, Grant{PriceVideo: pf(1)}.Priced())
	require.False(t, Grant{PriceVideo: pf(0)}.Priced(), "a media price of 0 alone is free")
	require.True(t, Grant{PriceIn: 1}.Priced())
}

package store

// grant_media_clear_parity_test.go: an edit that clears a grant's media price (the owner sent
// null, founder ruling 2026-12-12), on BOTH backends. A grant that still carries a media price is
// never marked free, even by a patch that asks for it.

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestGrantMediaClearParity(t *testing.T) {
	for name, s := range parityStores(t) {
		t.Run(name, func(t *testing.T) {
			sfx := time.Now().Format("150405.000000")
			owner := "own-clear-" + sfx
			g := Grant{ID: "grant_c1_" + sfx, SecretHash: "hc1-" + sfx, Owner: owner, Label: "media",
				PriceImage: pf(4000), PriceVideo: pf(20000), DailyCreditCap: 5, CreatedAt: 1}
			require.NoError(t, s.CreateGrant(g))

			free := true
			got, ok, err := s.UpdateGrant(g.ID, owner, GrantPatch{Free: &free, ClearImage: true})
			require.NoError(t, err)
			require.True(t, ok)
			require.Nil(t, got.PriceImage, "null clears the image price")
			require.NotNil(t, got.PriceVideo, "the video price is kept")
			require.False(t, got.Free, "a grant that still carries a media price is never free")

			got, ok, err = s.UpdateGrant(g.ID, owner, GrantPatch{ClearVideo: true, PriceImage: pf(0)})
			require.NoError(t, err)
			require.True(t, ok)
			require.Nil(t, got.PriceVideo)
			require.NotNil(t, got.PriceImage, "a price in the patch wins over no clear")
			require.Equal(t, 0.0, *got.PriceImage)

			zero := 0.0
			got, ok, err = s.UpdateGrant(g.ID, owner, GrantPatch{Free: &free, ClearImage: true, DailyCreditCap: &zero})
			require.NoError(t, err)
			require.True(t, ok)
			require.False(t, got.HasMediaPrice())
			require.True(t, got.Free, "with every media price cleared the grant may be free")
			require.Zero(t, got.DailyCreditCap)

			list, err := s.GrantsByOwner(owner)
			require.NoError(t, err)
			require.Len(t, list, 1)
			require.False(t, list[0].HasMediaPrice(), "the clear is stored")
			require.True(t, list[0].Free)
		})
	}
}

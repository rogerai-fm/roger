package store

// grant_review_store_test.go: fixes from the review of 838f013b0 and 207ebaf8f, on both backends:
// a reprice never marks a grant with media prices free, and a media block remembers that its
// station was private.

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRepriceNeverMarksAMediaGrantFree(t *testing.T) {
	for name, s := range parityStores(t) {
		t.Run(name, func(t *testing.T) {
			sfx := time.Now().Format("150405.000000")
			owner := "own-rp-" + sfx
			id := "grant_rp_" + sfx
			require.NoError(t, s.CreateGrant(Grant{ID: id, SecretHash: "hrp-" + sfx, Owner: owner, Label: "x", PriceImage: pf(0), CreatedAt: 1}))
			g, ok, err := s.RepriceGrant(id, owner, "hrp2-"+sfx, 0, 0, GrantScope{Media: &GrantMediaPrices{Image: pf(0)}})
			require.NoError(t, err)
			require.True(t, ok)
			require.False(t, g.Free, "in == 0 && out == 0 with a media price is not free")
			g, ok, err = s.RepriceGrant(id, owner, "hrp3-"+sfx, 0, 0, GrantScope{})
			require.NoError(t, err)
			require.True(t, ok)
			require.False(t, g.Free, "a kept media price keeps the grant priced")
			got, _, _ := s.GrantBySecretHash("hrp3-" + sfx)
			require.False(t, got.Free)
			// Dropping every media price with no chat price is free again.
			g, ok, err = s.RepriceGrant(id, owner, "hrp4-"+sfx, 0, 0, GrantScope{Media: &GrantMediaPrices{}})
			require.NoError(t, err)
			require.True(t, ok)
			require.True(t, g.Free)
		})
	}
}

func TestMediaBlockRemembersPrivate(t *testing.T) {
	eachBlockStore(t, func(t *testing.T, db blocksUnderTest) {
		acct := uniq("w")
		pub, priv := uniq("n"), uniq("n")
		_, _, err := db.AddMediaBlock(MediaBlock{ID: uniq("blk"), Account: acct, Node: pub, At: 1}, 200)
		require.NoError(t, err)
		_, _, err = db.AddMediaBlock(MediaBlock{ID: uniq("blk"), Account: acct, Node: priv, At: 2, Private: true}, 200)
		require.NoError(t, err)
		list, err := db.MediaBlocks(acct)
		require.NoError(t, err)
		require.Len(t, list, 2)
		require.True(t, list[0].Private)
		require.False(t, list[1].Private)
		// Re-blocking a station later seen as private marks the stored block private (stricter).
		got, created, err := db.AddMediaBlock(MediaBlock{ID: uniq("blk"), Account: acct, Node: pub, At: 3, Private: true}, 200)
		require.NoError(t, err)
		require.False(t, created)
		require.True(t, got.Private)
		list, _ = db.MediaBlocks(acct)
		for _, b := range list {
			require.True(t, b.Private, b.Node)
		}
	})
}

package store

// media_blocks_test.go: the per-account blocked stations list (docs/media-api.md "Blocked stations
// (iOS 1.5)", B1 to B10), on the in-memory store and on Postgres.

import (
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

type blocksUnderTest interface {
	mediaStoreUnderTest
	MediaBlockStore
}

func eachBlockStore(t *testing.T, run func(t *testing.T, db blocksUnderTest)) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		b, ok := db.(blocksUnderTest)
		require.True(t, ok, "the store keeps media blocks")
		run(t, b)
	})
}

func TestMediaBlockAddIsIdempotentPerStation(t *testing.T) {
	eachBlockStore(t, func(t *testing.T, db blocksUnderTest) {
		acct, node := uniq("w"), uniq("n")
		b, created, err := db.AddMediaBlock(MediaBlock{ID: uniq("blk"), Account: acct, Node: node, At: 1000}, 200)
		require.NoError(t, err)
		require.True(t, created)
		again, created, err := db.AddMediaBlock(MediaBlock{ID: uniq("blk"), Account: acct, Node: node, At: 2000}, 200)
		require.NoError(t, err)
		require.False(t, created, "a station already blocked keeps its block")
		require.Equal(t, b.ID, again.ID)
		require.Equal(t, int64(1000), again.At)
		list, err := db.MediaBlocks(acct)
		require.NoError(t, err)
		require.Len(t, list, 1)
		other, err := db.MediaBlocks(uniq("w"))
		require.NoError(t, err)
		require.Empty(t, other, "blocks are per account")
	})
}

func TestMediaBlockListNewestFirstAndNodeSet(t *testing.T) {
	eachBlockStore(t, func(t *testing.T, db blocksUnderTest) {
		acct := uniq("w")
		n1, n2, n3 := uniq("n"), uniq("n"), uniq("n")
		for i, n := range []string{n1, n2, n3} {
			_, _, err := db.AddMediaBlock(MediaBlock{ID: uniq("blk"), Account: acct, Node: n, At: int64(1000 * (i + 1))}, 200)
			require.NoError(t, err)
		}
		list, err := db.MediaBlocks(acct)
		require.NoError(t, err)
		require.Len(t, list, 3)
		require.Equal(t, []string{n3, n2, n1}, []string{list[0].Node, list[1].Node, list[2].Node})
		set, err := db.MediaBlockedNodes(acct)
		require.NoError(t, err)
		require.Equal(t, map[string]bool{n1: true, n2: true, n3: true}, set)
	})
}

func TestMediaBlockLimit(t *testing.T) {
	eachBlockStore(t, func(t *testing.T, db blocksUnderTest) {
		acct := uniq("w")
		first := uniq("n")
		_, _, err := db.AddMediaBlock(MediaBlock{ID: uniq("blk"), Account: acct, Node: first, At: 1}, 2)
		require.NoError(t, err)
		_, _, err = db.AddMediaBlock(MediaBlock{ID: uniq("blk"), Account: acct, Node: uniq("n"), At: 2}, 2)
		require.NoError(t, err)
		_, _, err = db.AddMediaBlock(MediaBlock{ID: uniq("blk"), Account: acct, Node: uniq("n"), At: 3}, 2)
		require.True(t, errors.Is(err, ErrMediaBlockLimit), "a third block over a limit of 2 is refused: %v", err)
		_, created, err := db.AddMediaBlock(MediaBlock{ID: uniq("blk"), Account: acct, Node: first, At: 4}, 2)
		require.NoError(t, err, "re-blocking a station already blocked is fine at the limit")
		require.False(t, created)
	})
}

func TestMediaBlockLimitHoldsUnderConcurrency(t *testing.T) {
	eachBlockStore(t, func(t *testing.T, db blocksUnderTest) {
		acct := uniq("w")
		var wg sync.WaitGroup
		var mu sync.Mutex
		ok, refused := 0, 0
		for range 12 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, _, err := db.AddMediaBlock(MediaBlock{ID: uniq("blk"), Account: acct, Node: uniq("n"), At: 1}, 5)
				mu.Lock()
				defer mu.Unlock()
				if errors.Is(err, ErrMediaBlockLimit) {
					refused++
				} else if err == nil {
					ok++
				} else {
					t.Errorf("unexpected error: %v", err)
				}
			}()
		}
		wg.Wait()
		require.Equal(t, 5, ok)
		require.Equal(t, 7, refused)
		list, err := db.MediaBlocks(acct)
		require.NoError(t, err)
		require.Len(t, list, 5)
	})
}

func TestMediaBlockRemoveOnlyOwn(t *testing.T) {
	eachBlockStore(t, func(t *testing.T, db blocksUnderTest) {
		acct, node := uniq("w"), uniq("n")
		b, _, err := db.AddMediaBlock(MediaBlock{ID: uniq("blk"), Account: acct, Node: node, At: 1}, 200)
		require.NoError(t, err)
		_, ok, err := db.RemoveMediaBlock(uniq("w"), b.ID)
		require.NoError(t, err)
		require.False(t, ok, "another account cannot remove it")
		got, ok, err := db.RemoveMediaBlock(acct, b.ID)
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, node, got.Node)
		_, ok, err = db.RemoveMediaBlock(acct, b.ID)
		require.NoError(t, err)
		require.False(t, ok, "removed once")
		set, err := db.MediaBlockedNodes(acct)
		require.NoError(t, err)
		require.Empty(t, set)
	})
}

func TestMediaBlocksDeletedWithTheAccount(t *testing.T) {
	eachBlockStore(t, func(t *testing.T, db blocksUnderTest) {
		acct, keep := uniq("w"), uniq("w")
		for range 3 {
			_, _, err := db.AddMediaBlock(MediaBlock{ID: uniq("blk"), Account: acct, Node: uniq("n"), At: 1}, 200)
			require.NoError(t, err)
		}
		_, _, err := db.AddMediaBlock(MediaBlock{ID: uniq("blk"), Account: keep, Node: uniq("n"), At: 1}, 200)
		require.NoError(t, err)
		require.NoError(t, db.DeleteMediaBlocks(acct))
		list, err := db.MediaBlocks(acct)
		require.NoError(t, err)
		require.Empty(t, list)
		list, err = db.MediaBlocks(keep)
		require.NoError(t, err)
		require.Len(t, list, 1, "other accounts keep theirs")
	})
}

func TestMediaBlockRejectsEmptyFields(t *testing.T) {
	eachBlockStore(t, func(t *testing.T, db blocksUnderTest) {
		_, _, err := db.AddMediaBlock(MediaBlock{ID: uniq("blk"), Account: "", Node: uniq("n"), At: 1}, 200)
		require.Error(t, err)
		_, _, err = db.AddMediaBlock(MediaBlock{ID: uniq("blk"), Account: uniq("w"), Node: "", At: 1}, 200)
		require.Error(t, err)
		_, _, err = db.AddMediaBlock(MediaBlock{ID: "", Account: uniq("w"), Node: uniq("n"), At: 1}, 200)
		require.Error(t, err)
	})
}

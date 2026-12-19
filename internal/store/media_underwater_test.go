package store

// media_underwater_test.go: the C2 records (curated_media.feature "five underwater jobs in 24
// hours take the station's media offers off air"): one reported cost per job, resolved once
// against what the job earned, counted per station inside 24 hours and since the station last
// came back on air; and the off-air state, set once and cleared by an admin or a changed offer.

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

type underwaterUnderTest interface {
	mediaStoreUnderTest
	MediaUnderwaterStore
}

func eachUnderwaterStore(t *testing.T, run func(t *testing.T, db underwaterUnderTest)) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		u, ok := db.(underwaterUnderTest)
		require.True(t, ok, "the store keeps the C2 records")
		run(t, u)
	})
}

func TestMediaUpstreamCostResolvesOnce(t *testing.T) {
	eachUnderwaterStore(t, func(t *testing.T, db underwaterUnderTest) {
		node, job := uniq("n"), uniq("img_")
		require.NoError(t, db.RecordMediaUpstreamCost(MediaUpstreamCost{JobID: job, Node: node, Reported: 0.03, At: 1000}))
		require.NoError(t, db.RecordMediaUpstreamCost(MediaUpstreamCost{JobID: job, Node: node, Reported: 9, At: 1000}), "a second record for the job changes nothing")
		c, ok, err := db.ResolveMediaUpstreamCost(job, 0.0108, 2000)
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, MediaUnderwater, c.State)
		require.Equal(t, 0.03, c.Reported)
		require.Equal(t, 0.0108, c.Earned)
		_, ok, err = db.ResolveMediaUpstreamCost(job, 1, 3000)
		require.NoError(t, err)
		require.False(t, ok, "resolved once")
		n, err := db.MediaUnderwaterSince(node, 0)
		require.NoError(t, err)
		require.Equal(t, 1, n)
		_, ok, err = db.ResolveMediaUpstreamCost(uniq("img_"), 1, 3000)
		require.NoError(t, err)
		require.False(t, ok, "a job with no report resolves nothing")
	})
}

func TestMediaUpstreamCostAboveWaterAndUnrecovered(t *testing.T) {
	eachUnderwaterStore(t, func(t *testing.T, db underwaterUnderTest) {
		node := uniq("n")
		a, b := uniq("img_"), uniq("img_")
		require.NoError(t, db.RecordMediaUpstreamCost(MediaUpstreamCost{JobID: a, Node: node, Reported: 0.0108, At: 1000}))
		c, ok, err := db.ResolveMediaUpstreamCost(a, 0.012*0.9, 2000)
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, MediaAboveWater, c.State, "equal within float noise is not underwater")
		require.NoError(t, db.RecordMediaUpstreamCost(MediaUpstreamCost{JobID: b, Node: node, Reported: 0.03, At: 1000, State: MediaUnrecovered}))
		_, ok, err = db.ResolveMediaUpstreamCost(b, 0, 2000)
		require.NoError(t, err)
		require.False(t, ok, "an unrecovered cost is never resolved or counted")
		ok, err = db.MarkMediaUpstreamUnrecovered(b)
		require.NoError(t, err)
		require.False(t, ok)
		n, _ := db.MediaUnderwaterSince(node, 0)
		require.Equal(t, 0, n)
		all, err := db.MediaUpstreamCosts(node, 0, 10)
		require.NoError(t, err)
		require.Len(t, all, 2)
	})
}

func TestMediaUnderwaterCountsInsideTheWindow(t *testing.T) {
	eachUnderwaterStore(t, func(t *testing.T, db underwaterUnderTest) {
		node := uniq("n")
		for i, at := range []int64{100, 200, 300} {
			j := uniq("img_")
			require.NoError(t, db.RecordMediaUpstreamCost(MediaUpstreamCost{JobID: j, Node: node, Reported: 1, At: at}))
			_, _, err := db.ResolveMediaUpstreamCost(j, 0.5, at+int64(i))
			require.NoError(t, err)
		}
		n, _ := db.MediaUnderwaterSince(node, 200)
		require.Equal(t, 2, n, "counted by when each job was judged, strictly after since")
	})
}

func TestMediaOffAirSetOnceAndCleared(t *testing.T) {
	eachUnderwaterStore(t, func(t *testing.T, db underwaterUnderTest) {
		node := uniq("n")
		set, err := db.SetMediaOffAir(MediaOffAir{Node: node, At: 1000, Reason: "underwater", OfferFP: "fp1"})
		require.NoError(t, err)
		require.True(t, set)
		set, err = db.SetMediaOffAir(MediaOffAir{Node: node, At: 2000, Reason: "again", OfferFP: "fp2"})
		require.NoError(t, err)
		require.False(t, set, "already off air: the first record stands")
		all, err := db.MediaOffAirAll()
		require.NoError(t, err)
		var got *MediaOffAir
		for i := range all {
			if all[i].Node == node {
				got = &all[i]
			}
		}
		require.NotNil(t, got)
		require.Equal(t, "fp1", got.OfferFP)
		require.Equal(t, int64(1000), got.At)

		cleared, err := db.ClearMediaOffAir(node, 3000)
		require.NoError(t, err)
		require.True(t, cleared)
		cleared, err = db.ClearMediaOffAir(node, 3000)
		require.NoError(t, err)
		require.False(t, cleared)
		all, _ = db.MediaOffAirAll()
		for _, o := range all {
			require.NotEqual(t, node, o.Node)
		}
		since, err := db.MediaOnAirSince(node)
		require.NoError(t, err)
		require.Equal(t, int64(3000), since, "the count restarts when the station comes back on air")
		set, err = db.SetMediaOffAir(MediaOffAir{Node: node, At: 4000, Reason: "underwater", OfferFP: "fp3"})
		require.NoError(t, err)
		require.True(t, set, "it can go off air again")
	})
}

func TestMediaOffAirOnceUnderRace(t *testing.T) {
	eachUnderwaterStore(t, func(t *testing.T, db underwaterUnderTest) {
		node := uniq("n")
		var wg sync.WaitGroup
		var mu sync.Mutex
		n := 0
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ok, err := db.SetMediaOffAir(MediaOffAir{Node: node, At: 1000, Reason: "underwater"})
				require.NoError(t, err)
				if ok {
					mu.Lock()
					n++
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		require.Equal(t, 1, n)
	})
}

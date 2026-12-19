package store

// media_review_fixes_test.go: the store side of the wt/media-ops review fixes (2026-12-10).

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// A free job's reported cost is recorded "free": never judged, never counted.
func TestMediaFreeJobCostIsNeverCounted(t *testing.T) {
	eachUnderwaterStore(t, func(t *testing.T, db underwaterUnderTest) {
		node, job := uniq("n"), uniq("img_")
		require.NoError(t, db.RecordMediaUpstreamCost(MediaUpstreamCost{JobID: job, Node: node, Reported: 0.05, At: 1000, State: MediaFree}))
		_, ok, err := db.ResolveMediaUpstreamCost(job, 0, 2000)
		require.NoError(t, err)
		require.False(t, ok)
		n, _ := db.MediaUnderwaterSince(node, 0)
		require.Equal(t, 0, n)
	})
}

// The dashboard asks for alarm states only, so 100 above-water rows never hide an alarm.
func TestMediaUpstreamCostsFilterByState(t *testing.T) {
	eachUnderwaterStore(t, func(t *testing.T, db underwaterUnderTest) {
		node := uniq("n")
		under := uniq("img_")
		require.NoError(t, db.RecordMediaUpstreamCost(MediaUpstreamCost{JobID: under, Node: node, Reported: 1, At: 10}))
		_, _, _ = db.ResolveMediaUpstreamCost(under, 0, 10)
		for i := 0; i < 5; i++ {
			j := uniq("img_")
			require.NoError(t, db.RecordMediaUpstreamCost(MediaUpstreamCost{JobID: j, Node: node, Reported: 0.001, At: int64(100 + i)}))
			_, _, _ = db.ResolveMediaUpstreamCost(j, 1, int64(100+i))
		}
		got, err := db.MediaUpstreamCosts(node, 0, 3, MediaUnderwater, MediaUnrecovered)
		require.NoError(t, err)
		require.Len(t, got, 1)
		require.Equal(t, under, got[0].JobID)
		all, err := db.MediaUpstreamCosts(node, 0, 100)
		require.NoError(t, err)
		require.Len(t, all, 6, "no state given lists every row")
	})
}

// The pending raise is written only while the cap row is what the owner read.
func TestMediaCapPendingIfTheCapIsUnchanged(t *testing.T) {
	eachMediaStore(t, func(t *testing.T, db mediaStoreUnderTest) {
		ana := uniq("ana")
		ok, err := db.SetMediaCapPendingIf(ana, 60, "owner", 1000, MediaCapSeen{})
		require.NoError(t, err)
		require.True(t, ok, "no row read, no row now")

		bo := uniq("bo")
		// bo read the default; an admin set 5 before bo's raise landed: the admin wins.
		require.NoError(t, db.SetMediaCap(bo, 5, "admin"))
		ok, err = db.SetMediaCapPendingIf(bo, 60, "owner", 1000, MediaCapSeen{})
		require.NoError(t, err)
		require.False(t, ok)
		_, _, _, set, _ := db.MediaCapPending(bo)
		require.False(t, set)

		// bo read the admin's 5; it is still 5 with source admin: the raise is recorded.
		ok, err = db.SetMediaCapPendingIf(bo, 5, "owner/admin-max:5", 1000, MediaCapSeen{Set: true, Cap: 5, Source: "admin"})
		require.NoError(t, err)
		require.True(t, ok)
		// a stale read (the admin changed it to 3 since) is refused
		require.NoError(t, db.SetMediaCap(bo, 3, "admin"))
		ok, err = db.SetMediaCapPendingIf(bo, 5, "owner", 1000, MediaCapSeen{Set: true, Cap: 5, Source: "admin"})
		require.NoError(t, err)
		require.False(t, ok)
	})
}

// Going off air counts only underwater jobs judged after the latest on_air, and a clear that
// lands first means the jobs before it never take the station off again.
func TestMediaOffAirIfUnderwaterCountsSinceTheLastOnAir(t *testing.T) {
	eachUnderwaterStore(t, func(t *testing.T, db underwaterUnderTest) {
		node := uniq("n")
		for i := 0; i < 5; i++ {
			j := uniq("img_")
			require.NoError(t, db.RecordMediaUpstreamCost(MediaUpstreamCost{JobID: j, Node: node, Reported: 1, At: int64(100 + i)}))
			_, _, _ = db.ResolveMediaUpstreamCost(j, 0, int64(100+i))
		}
		_, _ = db.SetMediaOffAir(MediaOffAir{Node: node, At: 105, Reason: "r"})
		cleared, err := db.ClearMediaOffAir(node, 200)
		require.NoError(t, err)
		require.True(t, cleared)
		set, n, err := db.SetMediaOffAirIfUnderwater(MediaOffAir{Node: node, At: 210, Reason: "r", OfferFP: "fp"}, 0, 5)
		require.NoError(t, err)
		require.False(t, set, "the five jobs were before the admin's on_air")
		require.Equal(t, 0, n)
		for i := 0; i < 5; i++ {
			j := uniq("img_")
			require.NoError(t, db.RecordMediaUpstreamCost(MediaUpstreamCost{JobID: j, Node: node, Reported: 1, At: int64(300 + i)}))
			_, _, _ = db.ResolveMediaUpstreamCost(j, 0, int64(300+i))
		}
		set, n, err = db.SetMediaOffAirIfUnderwater(MediaOffAir{Node: node, At: 310, Reason: "r", OfferFP: "fp"}, 250, 5)
		require.NoError(t, err)
		require.True(t, set)
		require.Equal(t, 5, n)
		set, _, err = db.SetMediaOffAirIfUnderwater(MediaOffAir{Node: node, At: 311, Reason: "r", OfferFP: "fp"}, 250, 5)
		require.NoError(t, err)
		require.False(t, set, "already off air")
		set, _, err = db.SetMediaOffAirIfUnderwater(MediaOffAir{Node: uniq("n"), At: 1, Reason: "r", OfferFP: "fp"}, 0, 5)
		require.NoError(t, err)
		require.False(t, set, "a station with no underwater jobs")
	})
}

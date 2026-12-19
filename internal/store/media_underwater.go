package store

// media_underwater.go: the records behind the underwater alarm and the off-air rule (C2,
// curated_media.feature). A station reports what its upstream billed for a job; when the job's
// files are all resolved the broker judges that cost against what the job earned the operator,
// once. Five underwater jobs inside 24 hours, counted since the station last came back on air,
// take the station's media offers off air until an admin clears it or the operator re-registers
// with a changed price, minimum, list or floor. The reported cost is never billed.

import (
	"errors"
	"math"
	"sort"
)

// The states of a reported upstream cost.
const (
	MediaCostOpen    = "open"        // recorded, the job's files are not all resolved yet
	MediaUnderwater  = "underwater"  // it cost more upstream than it earned
	MediaAboveWater  = "above"       // it earned at least what it cost
	MediaUnrecovered = "unrecovered" // the job failed after the upstream billed: shown, never counted
	MediaFree        = "free"        // the job was priced at 0 (a free grant or window): shown, never counted
)

// mediaUnderwaterSlack keeps float noise from turning an even job underwater: 0.012 x 0.9 is
// 0.010799999999999999 in binary, and a reported 0.0108 must read as even.
const mediaUnderwaterSlack = 1e-9

// MediaUpstreamCost is one job's reported upstream cost. Times are unix ms; At is when it was
// recorded and then when it was judged.
type MediaUpstreamCost struct {
	JobID, Node      string
	Reported, Earned float64
	State            string
	At               int64
}

// MediaOffAir is a station whose media offers the underwater rule took off air. OfferFP is the
// station's media offers (price, minimum, list, floor) when it went off air.
type MediaOffAir struct {
	Node, Reason, OfferFP string
	At                    int64
}

// MediaUnderwaterStore keeps the C2 records. Both stores implement it; the broker type-asserts it.
type MediaUnderwaterStore interface {
	// RecordMediaUpstreamCost keeps a job's reported cost (State open unless given). A job keeps
	// its first record.
	RecordMediaUpstreamCost(c MediaUpstreamCost) error
	// ResolveMediaUpstreamCost judges an open record against what the job earned, once.
	ResolveMediaUpstreamCost(jobID string, earned float64, atMs int64) (MediaUpstreamCost, bool, error)
	// MarkMediaUpstreamUnrecovered turns an open record unrecovered (the job failed), once.
	MarkMediaUpstreamUnrecovered(jobID string) (bool, error)
	// MediaUnderwaterSince counts the node's underwater jobs judged strictly after sinceMs.
	MediaUnderwaterSince(node string, sinceMs int64) (int, error)
	// MediaUpstreamCosts lists the node's records at or after sinceMs, newest first, only in the
	// given states when any are given.
	MediaUpstreamCosts(node string, sinceMs int64, limit int, states ...string) ([]MediaUpstreamCost, error)
	// SetMediaOffAir takes the node off air; false when it already is (the first record stands).
	SetMediaOffAir(o MediaOffAir) (bool, error)
	// SetMediaOffAirIfUnderwater takes o.Node off air when it has at least threshold underwater
	// jobs judged after both sinceMs and its latest return on air, counted and set in one
	// transaction under the station's off-air row lock, so an admin's on_air either lands first
	// (and the jobs before it no longer count) or clears the result. n is the count read.
	SetMediaOffAirIfUnderwater(o MediaOffAir, sinceMs int64, threshold int) (set bool, n int, err error)
	// MediaOffAirAll lists every node now off air.
	MediaOffAirAll() ([]MediaOffAir, error)
	// ClearMediaOffAir puts the node back on air at atMs; false when it was not off air.
	ClearMediaOffAir(node string, atMs int64) (bool, error)
	// MediaOnAirSince is when the node last came back on air (0 = never off air).
	MediaOnAirSince(node string) (int64, error)
}

func validUpstreamCost(c MediaUpstreamCost) error {
	if c.JobID == "" || c.Node == "" || math.IsNaN(c.Reported) || math.IsInf(c.Reported, 0) || c.Reported < 0 {
		return errors.New("a media upstream cost needs a job, a node and a finite cost >= 0")
	}
	switch c.State {
	case "", MediaCostOpen, MediaUnrecovered, MediaFree:
		return nil
	}
	return errors.New("a media upstream cost is recorded open, unrecovered or free")
}

func judgeUpstream(reported, earned float64) string {
	if reported > earned+mediaUnderwaterSlack {
		return MediaUnderwater
	}
	return MediaAboveWater
}

// ---- in-memory twin -------------------------------------------------------------------------

type memUnderwater struct {
	costs   map[string]*MediaUpstreamCost
	offAir  map[string]MediaOffAir
	onSince map[string]int64
}

func (m *Mem) underwater() *memUnderwater {
	if m.uw == nil {
		m.uw = &memUnderwater{costs: map[string]*MediaUpstreamCost{}, offAir: map[string]MediaOffAir{}, onSince: map[string]int64{}}
	}
	return m.uw
}

func (m *Mem) RecordMediaUpstreamCost(c MediaUpstreamCost) error {
	if err := validUpstreamCost(c); err != nil {
		return err
	}
	if c.State == "" {
		c.State = MediaCostOpen
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.underwater().costs[c.JobID]; !ok {
		m.underwater().costs[c.JobID] = &c
	}
	return nil
}

func (m *Mem) ResolveMediaUpstreamCost(jobID string, earned float64, atMs int64) (MediaUpstreamCost, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.underwater().costs[jobID]
	if !ok || c.State != MediaCostOpen {
		return MediaUpstreamCost{}, false, nil
	}
	c.Earned, c.State, c.At = earned, judgeUpstream(c.Reported, earned), atMs
	return *c, true, nil
}

func (m *Mem) MarkMediaUpstreamUnrecovered(jobID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.underwater().costs[jobID]
	if !ok || c.State != MediaCostOpen {
		return false, nil
	}
	c.State = MediaUnrecovered
	return true, nil
}

func (m *Mem) MediaUnderwaterSince(node string, sinceMs int64) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, c := range m.underwater().costs {
		if c.Node == node && c.State == MediaUnderwater && c.At > sinceMs {
			n++
		}
	}
	return n, nil
}

func (m *Mem) MediaUpstreamCosts(node string, sinceMs int64, limit int, states ...string) ([]MediaUpstreamCost, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	want := map[string]bool{}
	for _, s := range states {
		want[s] = true
	}
	var out []MediaUpstreamCost
	for _, c := range m.underwater().costs {
		if c.Node == node && c.At >= sinceMs && (len(want) == 0 || want[c.State]) {
			out = append(out, *c)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].At != out[j].At {
			return out[i].At > out[j].At
		}
		return out[i].JobID > out[j].JobID
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *Mem) SetMediaOffAir(o MediaOffAir) (bool, error) {
	if o.Node == "" {
		return false, errors.New("off air needs a node")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.underwater().offAir[o.Node]; ok {
		return false, nil
	}
	m.underwater().offAir[o.Node] = o
	return true, nil
}

func (m *Mem) SetMediaOffAirIfUnderwater(o MediaOffAir, sinceMs int64, threshold int) (bool, int, error) {
	if o.Node == "" {
		return false, 0, errors.New("off air needs a node")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	uw := m.underwater()
	if on := uw.onSince[o.Node]; on > sinceMs {
		sinceMs = on
	}
	n := 0
	for _, c := range uw.costs {
		if c.Node == o.Node && c.State == MediaUnderwater && c.At > sinceMs {
			n++
		}
	}
	if _, off := uw.offAir[o.Node]; off || n < threshold {
		return false, n, nil
	}
	uw.offAir[o.Node] = o
	return true, n, nil
}

func (m *Mem) MediaOffAirAll() ([]MediaOffAir, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]MediaOffAir, 0, len(m.underwater().offAir))
	for _, o := range m.underwater().offAir {
		out = append(out, o)
	}
	return out, nil
}

func (m *Mem) ClearMediaOffAir(node string, atMs int64) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.underwater().offAir[node]; !ok {
		return false, nil
	}
	delete(m.underwater().offAir, node)
	m.underwater().onSince[node] = atMs
	return true, nil
}

func (m *Mem) MediaOnAirSince(node string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.underwater().onSince[node], nil
}

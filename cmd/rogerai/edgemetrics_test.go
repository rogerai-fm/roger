package main

// The corners of `roger edge metrics` the feature's scenarios do not reach: the wording of each
// answer, and what happens when a file is damaged or cannot be written.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"rogerai.fm/roger/v7/internal/edge"
	"rogerai.fm/roger/v7/internal/edgemetrics"
	"rogerai.fm/roger/v7/internal/store"
)

func mxAuthority(t *testing.T) {
	t.Helper()
	offline(t)
	t.Setenv(edge.EnvDiscovery, "0")
	_, code := edgeRun(t, "edge", "authority", "local", "shed")
	require.Equal(t, 0, code)
	_, code = edgeRun(t, "edge", "enroll", "shed")
	require.Equal(t, 0, code)
}

func TestEdgeMetricsCommandWording(t *testing.T) {
	mxAuthority(t)
	run := func(args ...string) (string, int) { return edgeRun(t, append([]string{"edge", "metrics"}, args...)...) }

	out, code := run()
	require.Zero(t, code)
	require.Contains(t, out, "metrics are off", "no verb is status")
	out, _ = run("token")
	require.Contains(t, out, "no token is set")
	out, code = run("status", "--for", "prometheus")
	require.NotZero(t, code)
	require.Contains(t, out, "never been turned on")
	_, code = run("sideways")
	require.Equal(t, 2, code, "an unknown verb is a usage error")
	_, code = run("on", "--bogus")
	require.Equal(t, 2, code)

	out, code = run("on")
	require.Zero(t, code)
	require.Contains(t, out, "labelled by a short id")
	out, _ = run("off")
	require.NotContains(t, out, "the token is kept", "there is no token to keep yet")
	out, _ = run("status", "--for", "telegraf")
	require.Contains(t, out, "# metrics are off right now")
	require.NotContains(t, out, "bearer_token_string", "a loopback endpoint needs no token")
	out, code = run("status", "--for", "splunk")
	require.Equal(t, 2, code)
	require.Contains(t, out, "prometheus, grafana, datadog, telegraf")
	for _, p := range edgeMetricsPlatforms {
		out, code = run("status", "--for", strings.ToUpper(p))
		require.Zero(t, code, p)
		require.NotContains(t, out, "<YOUR TOKEN>", "%s: a loopback endpoint needs no token", p)
	}

	out, _ = run("on", "--to-lan", "--names")
	require.Contains(t, out, "labelled by the names you gave them")
	out, _ = run("token")
	require.Contains(t, out, "cannot be shown again")
	out, _ = run("status")
	require.Contains(t, out, "nobody has read it yet")
	require.Contains(t, out, "NOT ANSWERING right now", "no roger is serving it, and status says so")
	out, _ = run("off")
	require.Contains(t, out, "the token is kept")

	// a token file somebody damaged is no token, and status says what that means
	require.NoError(t, os.WriteFile(edgeMetricsFile("metrics-token"), []byte("short\n"), 0o600))
	require.Empty(t, edgeMetricsTokenHash())
	out, _ = run("on", "--to-lan")
	require.Regexp(t, `rgm_[0-9a-f]{48}`, out, "a new token replaces the damaged one")
	require.NoError(t, os.Remove(edgeMetricsFile("metrics-token")))
	out, _ = run("status")
	require.Contains(t, out, "NO token is set")

	// who read it last, from this machine
	require.NoError(t, edgeMetricsWriteJSON("metrics-read.json", edgeMetricsLastRead{At: time.Now().Unix(), From: "127.0.0.1"}))
	out, _ = run("status")
	require.Contains(t, out, "from this machine")

	// the short ids, for the owner
	edgeSeed(t, edgeNodeFor("n_bench", "bench", "host"))
	out, code = run("status", "--ids")
	require.Zero(t, code)
	require.Contains(t, out, edgeMetricsLabel("n_bench")+"  bench")
	require.Contains(t, out, "shed")
}

func TestEdgeMetricsFilesThatCannotBeReadOrWritten(t *testing.T) {
	mxAuthority(t)
	// a choice that cannot be read is OFF
	require.NoError(t, os.WriteFile(edgeMetricsFile("metrics.json"), []byte("{not json"), 0o600))
	require.Equal(t, edgeMetricsConf{}, edgeMetricsLoad())
	require.NoError(t, os.Remove(edgeMetricsFile("metrics.json")))

	// counters that cannot be read are left alone, and the scrape says so rather than serving zeros
	require.NoError(t, edgeMetricsWriteJSON("metrics.json", edgeMetricsConf{On: true, Port: 1}))
	require.NoError(t, os.WriteFile(edgeMetricsFile("metrics-counters.json"), []byte("{not json"), 0o600))
	require.Error(t, edgeMetricsCount([]edge.Alert{{Firing: true, Metric: edge.MetricCPUTemp}}, nil, time.Now()))
	b, _ := os.ReadFile(edgeMetricsFile("metrics-counters.json"))
	require.Equal(t, "{not json", string(b), "a damaged counter file is never restarted from zero")
	h, err := newEdgeHost("roger-desk")
	require.NoError(t, err)
	h.countMetrics(nil, time.Now()) // logs, does not panic
	_, err = edgeMetricsRead(h.st.fleet, "", false, time.Now())
	require.Error(t, err)
	require.NoError(t, os.Remove(edgeMetricsFile("metrics-counters.json")))

	// a standing-call log that cannot be read is an error too
	require.NoError(t, os.MkdirAll(filepath.Join(edgeAuthDir(), "alerts", "log.jsonl"), 0o700))
	_, err = edgeMetricsRead(h.st.fleet, "", false, time.Now())
	require.Error(t, err)
	require.NoError(t, os.Remove(filepath.Join(edgeAuthDir(), "alerts", "log.jsonl")))
	_, err = edgeMetricsRead(h.st.fleet, "", false, time.Now())
	require.NoError(t, err)

	// what is not counted: a cleared alert, a test alert, a session with no request
	require.NoError(t, edgeMetricsCount([]edge.Alert{{Firing: false, Metric: edge.MetricDisk}, {Firing: true, Test: true, Metric: edge.MetricDisk}},
		[]edge.Session{{Band: "x"}}, time.Now()))
	_, err = os.Stat(edgeMetricsFile("metrics-counters.json"))
	require.True(t, os.IsNotExist(err), "nothing happened, so nothing is written")
	// a band name is a device's word: it is cut to size before it is kept
	require.NoError(t, edgeMetricsCount(nil, []edge.Session{{Request: "long", Band: strings.Repeat("é", 200), Outcome: edge.OutcomeServed}}, time.Now()))
	c0, err := edgeMetricsLoadCounters()
	require.NoError(t, err)
	require.Contains(t, c0.Sessions, strings.Repeat("é", 64))
	// nothing is counted by the host while metrics are off
	require.NoError(t, edgeMetricsWriteJSON("metrics.json", edgeMetricsConf{}))
	require.NoError(t, os.Remove(edgeMetricsFile("metrics-counters.json")))
	h.countMetrics([]edge.Alert{{Firing: true, Metric: edge.MetricDisk}}, time.Now())
	_, err = os.Stat(edgeMetricsFile("metrics-counters.json"))
	require.True(t, os.IsNotExist(err))
	// a counted session is forgotten once it has long faded, and the count stays
	old := time.Now().Add(-time.Hour)
	require.NoError(t, edgeMetricsCount(nil, []edge.Session{{Request: "r1", Band: "x", Outcome: edge.OutcomeServed}}, old))
	require.NoError(t, edgeMetricsCount(nil, nil, time.Now()))
	c, err := edgeMetricsLoadCounters()
	require.NoError(t, err)
	require.Empty(t, c.Seen)
	require.Equal(t, uint64(1), c.Sessions["x"]["served"])

	// nowhere to write: the command fails and says so, and turns nothing on
	dir := edgeAuthDir()
	require.NoError(t, os.RemoveAll(dir))
	require.NoError(t, os.WriteFile(dir, []byte("in the way"), 0o600))
	require.Error(t, edgeMetricsWrite("metrics.json", []byte("{}")))
	require.Error(t, edgeMetricsWriteJSON("metrics.json", edgeMetricsConf{}))
	_, err = edgeMetricsNewToken()
	require.Error(t, err)
	out, code := edgeRun(t, "edge", "metrics", "off")
	require.NotZero(t, code, out)
	out, code = edgeRun(t, "edge", "metrics", "token", "--new")
	require.NotZero(t, code, out)
	require.Error(t, edgeMetricsWriteJSON("metrics.json", func() {}), "a value that cannot be encoded")
}

func TestEdgeMetricsSnapshotReadsWhatTheDeviceReported(t *testing.T) {
	now := time.Now()
	pct, temp := 37, 44.0
	phone := store.EdgeNode{ID: "n_phone", Name: "pocket", Kind: "mobile", Presence: string(edge.PresenceVerified), LastSeen: now.Unix()}
	never := store.EdgeNode{ID: "n_never", Name: "ghost", Kind: "board", Presence: string(edge.PresenceVerified)}
	hs := []edge.NodeHealth{{ID: "n_phone", Power: &store.EdgePower{BatteryPct: &pct}, Readings: &store.EdgeResources{CPUTempC: &temp}}}
	snap := edgeMetricsSnapshot([]store.EdgeNode{phone, never}, hs, "n_self", []edge.TroubleCall{{NodeID: "n_gone", Metric: edge.MetricDisk, Acked: true}},
		edgeMetricsCounters{Sessions: map[string]map[string]uint64{"m": {"served": 3}}}, false, now)
	require.Len(t, snap.Devices, 2)
	require.InDelta(t, 0.37, *snap.Devices[0].Battery, 1e-9)
	require.Equal(t, 44.0, *snap.Devices[0].CPUTempC)
	require.Nil(t, snap.Devices[0].Models, "a device with no roger reports no models, not zero")
	require.True(t, snap.Devices[1].LastSeen.IsZero(), "never heard has no last-seen")
	require.Equal(t, 1, snap.Standing[edgemetrics.StandingKey{Rule: "disk", Answered: true}])
	require.Equal(t, uint64(3), snap.Sessions[edgemetrics.SessionKey{Model: "m", Outcome: "served"}])
	require.NotContains(t, string(edgemetrics.Render(snap)), "pocket")

	// a version is kept only if it looks like one, and a band name is bounded before it is stored
	for v, want := range map[string]string{"7.1.0": "7.1.0", "7.2.0-rc1+build.5": "7.2.0-rc1+build.5", "": "", "7.1.0 beat 991": "", "x\"y": "", strings.Repeat("9", 33): ""} {
		require.Equal(t, want, edgeMetricsVersion(v), v)
	}
	odd := phone
	odd.Instances = []store.EdgeInstance{{Software: &store.EdgeSoftware{Roger: "beat-" + strings.Repeat("z", 40)}}}
	require.Empty(t, edgeMetricsSnapshot([]store.EdgeNode{odd}, nil, "", nil, edgeMetricsCounters{}, false, now).Devices[0].Version)
}

func TestEdgeMetricsHostOpensAndClosesWithTheChoice(t *testing.T) {
	mxAuthority(t)
	h, err := newEdgeHost("roger-desk")
	require.NoError(t, err)
	t.Cleanup(func() { h.stopMetrics(); h.closeListeners() })
	_, code := edgeRun(t, "edge", "metrics", "on")
	require.Zero(t, code)
	h.syncMetrics()
	require.Nil(t, h.metrics, "a host that is not serving the authority does not serve its metrics")
	h.startAuthority()
	h.syncMetrics()
	require.NotNil(t, h.metrics)
	first := h.metrics
	h.syncMetrics()
	require.Same(t, first, h.metrics, "an unchanged choice leaves the listener alone")

	// the port is taken by something else: the host says so and serves nothing, rather than moving
	h.stopMetrics()
	c := edgeMetricsLoad()
	busy, err := edgeMetricsListen(c)
	require.NoError(t, err)
	h.syncMetrics()
	require.Nil(t, h.metrics)
	require.NoError(t, busy.Close())
	h.syncMetrics()
	require.NotNil(t, h.metrics)
	_, code = edgeRun(t, "edge", "metrics", "off")
	require.Zero(t, code)
	h.syncMetrics()
	require.Nil(t, h.metrics)
	h.stopMetrics() // twice is fine
}

package edge

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// report.feature §2: a damaged line in the history is skipped AND counted.
func TestHistoryCountsTheLinesItCouldNotRead(t *testing.T) {
	l := AlertLog{Dir: t.TempDir()}
	alerts, skipped, err := l.History()
	require.NoError(t, err)
	require.Empty(t, alerts)
	require.Zero(t, skipped)

	good := `{"at":"2026-11-21T10:00:00Z","rule":"r1","node_id":"n1","node":"pi","metric":"disk","firing":true}`
	require.NoError(t, os.WriteFile(filepath.Join(l.Dir, "log.jsonl"), []byte(good+"\n{broken\n"+good+"\n\n"+good+"\n"), 0o600))
	alerts, skipped, err = l.History()
	require.NoError(t, err)
	require.Len(t, alerts, 3)
	require.Equal(t, 1, skipped)

	recent, err := l.Recent(2)
	require.NoError(t, err)
	require.Len(t, recent, 2, "Recent is the same read, cut to the newest n")

	require.NoError(t, os.Remove(filepath.Join(l.Dir, "log.jsonl")))
	require.NoError(t, os.Mkdir(filepath.Join(l.Dir, "log.jsonl"), 0o700))
	_, _, err = l.History()
	require.Error(t, err, "a record that cannot be read is an error, never an empty history")
}

// report.feature §6 and §11: the sign-off figures are a pure sum of the history and the state log,
// so the report and the sign-off cannot disagree.
func TestSignOffOfSumsCallsDeadAirAndWhatWasWatched(t *testing.T) {
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	hist := []Alert{
		{At: now.Add(-25 * time.Hour), RuleID: "r", NodeID: "a", Node: "pi-a", Firing: true},
		{At: now.Add(-24 * time.Hour), RuleID: "r", NodeID: "a", Node: "pi-a", Firing: true},
		{At: now.Add(-time.Hour), RuleID: "r", NodeID: "b", Node: "pi-b", Firing: true},
		{At: now.Add(-time.Hour), RuleID: "r", NodeID: "b", Node: "pi-b", Firing: true},
		{At: now.Add(-30 * time.Minute), RuleID: "r", NodeID: "b", Node: "pi-b"},
		{At: now.Add(-time.Minute), RuleID: "r", NodeID: "a", Node: "pi-a", Firing: true, Test: true},
		{At: now.Add(time.Minute), RuleID: "r", NodeID: "a", Node: "pi-a", Firing: true},
	}
	at := func(min int) int64 { return now.Add(-time.Duration(min) * time.Minute).Unix() }
	samples := []StateSample{
		{At: at(400), States: map[string]UnitState{"a": StateDark, "b": StateAir}},
		// nobody judged for five hours: the gap is not dead air and not watched
		{At: at(100), States: map[string]UnitState{"a": StateDark, "b": StateAir}},
		{At: at(99), States: map[string]UnitState{"a": StateAir}},
	}
	so := SignOffOf(hist, samples, now, 24*time.Hour)
	require.Equal(t, 3, so.Raised)
	require.Equal(t, 1, so.Cleared)
	require.Equal(t, map[string]int{"a": 1, "b": 2}, so.Calls)
	require.Equal(t, "pi-b", so.Names["b"])
	require.Equal(t, "pi-b", so.Loudest)
	require.Equal(t, 2, so.LoudestCount)
	require.Equal(t, 2*time.Minute, so.DeadAir["a"])
	require.Equal(t, 3*time.Minute, so.Watched["a"])
	require.Equal(t, 2*time.Minute, so.Watched["b"])
	require.Equal(t, 3*time.Minute, so.Judged)
	require.Equal(t, 2, RateOf(hist, now, time.Hour))
}

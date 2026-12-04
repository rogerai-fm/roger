package main

import (
	"crypto/sha256"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"rogerai.fm/roger/v7/internal/edge"
	"rogerai.fm/roger/v7/internal/edgeauth"
	"rogerai.fm/roger/v7/internal/edgereport"
	"rogerai.fm/roger/v7/internal/store"
)

// features/edge/report.feature §8 (@cli): `roger edge report`.

// rpSeed is an authority with two devices, a judged minute, and one call raised on pi-garage.
func rpSeed(t *testing.T) time.Time {
	t.Helper()
	mxAuthority(t)
	now := time.Now()
	edgeSeed(t,
		store.EdgeNode{ID: "n_garage", Name: "pi-garage", Kind: "board", Presence: string(edge.PresenceVerified), LastSeen: now.Unix(),
			Instances: []store.EdgeInstance{{Name: "roger", Bands: []string{"qwen3"}}}},
		store.EdgeNode{ID: "n_attic", Name: "pi-attic", Kind: "board", Presence: string(edge.PresenceVerified), LastSeen: now.Unix()})
	dir := edgeAlertLog().Dir
	require.NoError(t, os.MkdirAll(dir, 0o700))
	line := func(v any) string { b, err := json.Marshal(v); require.NoError(t, err); return string(b) + "\n" }
	require.NoError(t, os.WriteFile(filepath.Join(dir, "log.jsonl"), []byte(line(edge.Alert{At: now.Add(-30 * time.Minute), RuleID: "r_temp", NodeID: "n_garage",
		Node: "pi-garage", Metric: edge.MetricCPUTemp, Op: edge.OpGT, Threshold: 85, Value: 91, Firing: true})), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "states.jsonl"), []byte(line(edge.StateSample{At: now.Add(-10 * time.Second).Unix(),
		States: map[string]edge.UnitState{"n_garage": edge.StateTrouble, "n_attic": edge.StateAir}})), 0o600))
	return now
}

// rpFiles is every file under the Edge's directory with its contents' hash.
func rpFiles(t *testing.T) map[string][32]byte {
	t.Helper()
	out := map[string][32]byte{}
	require.NoError(t, filepath.WalkDir(filepath.Dir(configPath()), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		out[p] = sha256.Sum256(b)
		return err
	}))
	return out
}

func TestEdgeReportPrintsItsSectionsInOrderAndIsARead(t *testing.T) {
	rpSeed(t)
	before := rpFiles(t)
	out, code := edgeRun(t, "edge", "report")
	require.Equal(t, 0, code, out)
	require.Equal(t, before, rpFiles(t), "the report is a read: no file changed")

	require.True(t, strings.HasPrefix(out, "ROGER EDGE REPORT · last 24h\n"), out)
	at := -1
	for _, title := range []string{"FRESHNESS", "STANDING CALLS", "ALERT HEALTH", "WHAT CHANGED", "MOST CALLS", "DEAD AIR", "MODEL COVERAGE"} {
		i := strings.Index(out, "\n"+title+"\n")
		require.Greater(t, i, at, "%s is out of order in:\n%s", title, out)
		at = i
	}
	require.Contains(t, out, "  raised 1, cleared 0 · 1 in the last hour\n")
	require.Contains(t, out, "  pi-garage  1\n")
	require.Contains(t, out, "  qwen3  1 device  ONE DEVICE\n")
	require.NotRegexp(t, regexp.MustCompile(`\x1b`), out, "a pipe gets no escape sequence")

	out, code = edgeRun(t, "edge", "report", "--window", "1h")
	require.Equal(t, 0, code, out)
	require.Contains(t, out, "ROGER EDGE REPORT · last 1h\n")
}

func TestEdgeReportJSONIsTheSameReportAsData(t *testing.T) {
	rpSeed(t)
	out, code := edgeRun(t, "edge", "report", "--json", "--window", "8h")
	require.Equal(t, 0, code, out)
	var r edgereport.Report
	require.NoError(t, json.Unmarshal([]byte(out), &r))
	require.Equal(t, 1, r.Schema)
	require.Equal(t, "8h", r.Window)
	require.Equal(t, 1, r.Health.Raised)
	require.Equal(t, "pi-garage", r.MostCalls[0].Node)
	require.Nil(t, r.Health.ClearMedianS, "unknown is absent, never 0")
	require.Len(t, r.Sections, 7)
	require.NotContains(t, out, "clear_median_s")
	text, _ := edgeRun(t, "edge", "report", "--window", "8h")
	for _, s := range r.Sections {
		require.Contains(t, text, "\n"+s.Title+"\n")
		for _, l := range s.Lines {
			if !strings.HasPrefix(l.Text, "judged ") { // the two reads are a moment apart
				require.Contains(t, text, "  "+l.Text+"\n", "every line of the data is a line of the text")
			}
		}
	}
}

func TestEdgeReportRefusesAWindowThatIsNotOneOfTheThree(t *testing.T) {
	rpSeed(t)
	before := rpFiles(t)
	for _, v := range []string{"48h", "0", "-1h", "1h30m", "forever", "1h;ls"} {
		out, code := edgeRun(t, "edge", "report", "--window="+v)
		require.Equal(t, 2, code, v)
		require.Contains(t, out, "the window is one of 1h, 8h or 24h", v)
		require.NotContains(t, out, "FRESHNESS", v)
	}
	out, code := edgeRun(t, "edge", "report", "extra")
	require.Equal(t, 2, code, out)
	require.Equal(t, before, rpFiles(t))
}

func TestEdgeReportIsReadOnTheAuthority(t *testing.T) {
	offline(t)
	out, code := edgeRun(t, "edge", "report")
	require.Equal(t, 1, code)
	require.Contains(t, out, "this machine is not on an Edge yet")

	rpSeed(t)
	require.NoError(t, os.RemoveAll(filepath.Join(edgeAuthDir(), edgeauth.AuthorityDir)))
	out, code = edgeRun(t, "edge", "report")
	require.Equal(t, 1, code)
	require.Contains(t, out, "the report is read on the authority, and this machine is not the authority")
	require.NotContains(t, out, "FRESHNESS")
}

func TestEdgeReportSaysWhenTheRecordCannotBeRead(t *testing.T) {
	rpSeed(t)
	dir := edgeAlertLog().Dir
	for _, name := range []string{"log.jsonl", "states.jsonl"} {
		p := filepath.Join(dir, name)
		keep, err := os.ReadFile(p)
		require.NoError(t, err)
		require.NoError(t, os.Remove(p))
		require.NoError(t, os.Mkdir(p, 0o700))
		out, code := edgeRun(t, "edge", "report")
		require.Equal(t, 1, code, name)
		require.Contains(t, out, "the Edge's record could not be read", name)
		require.NotContains(t, out, "FRESHNESS", "never an empty report")
		require.NoError(t, os.Remove(p))
		require.NoError(t, os.WriteFile(p, keep, 0o600))
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, "acks.json"), []byte("{broken"), 0o600))
	out, code := edgeRun(t, "edge", "report")
	require.Equal(t, 1, code, out)
	require.Contains(t, out, "the Edge's record could not be read")
}

func TestEdgeReportCountsADamagedLine(t *testing.T) {
	rpSeed(t)
	f, err := os.OpenFile(filepath.Join(edgeAlertLog().Dir, "log.jsonl"), os.O_APPEND|os.O_WRONLY, 0o600)
	require.NoError(t, err)
	_, err = f.WriteString("{broken\n")
	require.NoError(t, err)
	require.NoError(t, f.Close())
	out, code := edgeRun(t, "edge", "report")
	require.Equal(t, 0, code, out)
	require.Contains(t, out, "1 line of the record could not be read")
	require.Contains(t, out, "raised 1, cleared 0")
}

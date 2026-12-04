package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"rogerai.fm/roger/v7/internal/edge"
	"rogerai.fm/roger/v7/internal/store"
)

// The board ([3] EDGE, features/edge/board.feature) tells trouble from newly dark from dark by the
// standing calls, and remembers the size the owner chose. Both come from the host.

func TestEdgeTroubleCallsAreWhatTheHostJudged(t *testing.T) {
	useTempConfig(t)
	edgeWriteAuth(t, "owner")
	now := time.Now()
	temp := 99.0
	edgeSeed(t, store.EdgeNode{ID: "n_hot", Name: "hot-pi", Kind: "board", Presence: string(edge.PresenceVerified), LastSeen: now.Unix(),
		Instances: []store.EdgeInstance{{Name: "sensor", Resources: &store.EdgeResources{CPUTempC: &temp, ReadAt: now.Unix()}}}})
	_, _, err := edgeReadHealth(now)
	require.NoError(t, err)
	resetTrouble := func() { edgeTroubleMu.Lock(); edgeTroubleAt = time.Time{}; edgeTroubleMu.Unlock() }
	resetTrouble()
	t.Cleanup(resetTrouble)

	calls := edgeTroubleCalls()
	require.Len(t, calls, 1)
	require.Equal(t, "n_hot", calls[0].NodeID)
	require.Equal(t, edge.MetricCPUTemp, calls[0].Metric)
	require.InDelta(t, 99, calls[0].Value, 0.01)
	require.InDelta(t, 85, calls[0].Threshold, 0.01)
	require.False(t, calls[0].Acked)

	// Read again inside the cache window: the same answer, without another read of the log.
	require.Equal(t, calls, edgeTroubleCalls())

	// ROGERed, the call still stands and says who answered it.
	require.NoError(t, edgeAlertLog().Roger(calls[0].RuleID, "n_hot", "owner", now))
	resetTrouble()
	calls = edgeTroubleCalls()
	require.Len(t, calls, 1)
	require.True(t, calls[0].Acked)
}

// A call log that cannot be read is not a quiet Edge: the hook hands back nil, and the screen
// falls back to what is firing by wording instead of drawing every device healthy.
func TestEdgeTroubleCallsThatCannotBeReadAreNotQuiet(t *testing.T) {
	useTempConfig(t)
	edgeWriteAuth(t, "owner")
	edgeTroubleMu.Lock()
	edgeTroubleAt = time.Time{}
	edgeTroubleMu.Unlock()
	t.Cleanup(func() { edgeTroubleMu.Lock(); edgeTroubleAt = time.Time{}; edgeTroubleMu.Unlock() })

	l := edgeAlertLog()
	require.NoError(t, os.MkdirAll(l.Dir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(l.Dir, "acks.json"), []byte("{not json"), 0o600))
	require.Nil(t, edgeTroubleCalls())
}

func TestTheBoardSizeIsSeededAndSaved(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cases := []struct{ saved, want string }{
		{"m", "m"},
		{"l", "l"},
		{"s", "s"},
		{"auto", ""}, // auto clears the key
		{"huge", ""}, // not a size: nothing is written
	}
	for _, c := range cases {
		require.NoError(t, saveConfig(config{Broker: "https://b"}))
		h := tuiHooks(loadConfig())
		require.NotNil(t, h.SaveEdgeBoardSize)
		h.SaveEdgeBoardSize(c.saved)
		require.Equal(t, c.want, loadConfig().EdgeBoardSize, "saving %q", c.saved)
		require.Equal(t, c.want, tuiHooks(loadConfig()).EdgeBoardSize, "the next launch is seeded with it")
	}
}

// A small Edge is the scene unless the config asks for the classic map.
func TestTheSceneIsOnUnlessTheConfigSaysClassic(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	require.True(t, tuiHooks(config{Broker: "https://b"}).EdgeScene)
	require.True(t, tuiHooks(config{Broker: "https://b", EdgeView: "scene"}).EdgeScene)
	require.False(t, tuiHooks(config{Broker: "https://b", EdgeView: "classic"}).EdgeScene)
}

package main

import (
	"crypto/ed25519"
	"encoding/hex"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"rogerai.fm/roger/v7/internal/client"
	"rogerai.fm/roger/v7/internal/edge"
	"rogerai.fm/roger/v7/internal/keyfile"
	"rogerai.fm/roger/v7/internal/store"
	"rogerai.fm/roger/v7/internal/tui"
)

// console_board.feature §3: the size the owner picks in the console is the terminal's saved size.
func TestTheBoardSizeIsOneSavedSetting(t *testing.T) {
	offline(t)
	for _, size := range []string{"s", "m", "l"} {
		require.NoError(t, saveEdgeBoardSize(size))
		require.Equal(t, size, loadConfig().EdgeBoardSize)
	}
	require.EqualError(t, saveEdgeBoardSize("xl"), "the size is one of s, m, l or auto")
	require.EqualError(t, saveEdgeBoardSize(""), "the size is one of s, m, l or auto")
	require.Equal(t, "l", loadConfig().EdgeBoardSize, "a refused size changes nothing")
	require.NoError(t, saveEdgeBoardSize("auto"))
	require.Equal(t, "", loadConfig().EdgeBoardSize, "auto clears it")
}

// features/edge/console_parity.feature section 6: the console's resume, remove, rename and allow
// line go through the very hooks the terminal's u, x, n and y use.
func TestTheConsoleGetsTheTerminalsAgentHooks(t *testing.T) {
	var got []string
	h := &tui.Hooks{
		EdgeResumeAgent:  func(n string) error { got = append(got, "resume "+n); return nil },
		EdgeRemoveAgent:  func(n string) error { got = append(got, "remove "+n); return nil },
		EdgeRenameSelf:   func(n string) error { got = append(got, "rename "+n); return nil },
		EdgeSelfInstance: func() string { return "roger" },
		EdgeSetup:        &tui.EdgeSetup{UserKeyHex: func() string { return "c0ffee" }},
		EdgeFleet:        edge.NewFleet(store.NewMem(), "acct-1"),
	}
	e := edgeHooksFor(config{}, h)
	require.NoError(t, e.ResumeAgent("watcher"))
	require.NoError(t, e.RemoveAgent("watcher"))
	require.NoError(t, e.RenameSelf("bench"))
	require.Equal(t, []string{"resume watcher", "remove watcher", "rename bench"}, got)
	require.Equal(t, "roger", e.SelfInstance())
}

// Review 2026-11-24: the console's allow line reads this user's key without ever ending roger: a
// missing or damaged key file draws no line, and a key once read is kept.
func TestTheConsoleReadsTheUserKeyWithoutExiting(t *testing.T) {
	offline(t)
	consoleUserKey = atomic.Value{}
	path := client.UserKeyPath()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte("not a key"), 0o600))
	require.Equal(t, "", edgeConsoleUserKey(), "a damaged key draws no line and roger keeps running")
	require.NoError(t, os.Remove(path))
	require.Equal(t, "", edgeConsoleUserKey(), "no key, no line: the console never makes one")
	_, err := os.Stat(path)
	require.True(t, os.IsNotExist(err))
	priv, err := keyfile.LoadOrCreate(path)
	require.NoError(t, err)
	want := hex.EncodeToString(priv.Public().(ed25519.PublicKey))
	require.Equal(t, want, edgeConsoleUserKey())
	require.NoError(t, os.Remove(path))
	require.Equal(t, want, edgeConsoleUserKey(), "read once, then kept")
	consoleUserKey = atomic.Value{}
}

// Audit 2026-11-24: one live board size for the terminal and the console in one roger.
func TestTheBoardSizeIsLiveForBothSurfaces(t *testing.T) {
	offline(t)
	setEdgeBoardSize("")
	require.NoError(t, saveEdgeBoardSize("s"))
	require.Equal(t, "s", currentEdgeBoardSize(), "a save is seen at once")
	h := tuiHooks(loadConfig())
	require.Equal(t, "s", h.EdgeBoardSizeNow())
	require.NoError(t, saveEdgeBoardSize("auto"))
	require.Equal(t, "", h.EdgeBoardSizeNow(), "the terminal sees the console's save")
	require.Error(t, saveEdgeBoardSize("xl"))
	require.Equal(t, "", currentEdgeBoardSize(), "a refused size changes nothing")
}

// Audit 2026-11-24: a save that fails must not take z away. The terminal's z still changes the
// size for this session, as it did before the live value, and the config is left as it was.
func TestZStillWorksWhenTheConfigCannotBeSaved(t *testing.T) {
	offline(t)
	setEdgeBoardSize("")
	h := tuiHooks(loadConfig())
	require.NoError(t, saveEdgeBoardSize("s"))
	// a directory where the config's lock file goes: no save can take the lock
	require.NoError(t, os.Remove(configPath()+".lock"))
	require.NoError(t, os.MkdirAll(configPath()+".lock", 0o700))
	require.Error(t, saveEdgeBoardSize("m"), "the save fails")
	h.SaveEdgeBoardSize("m")
	require.Equal(t, "m", h.EdgeBoardSizeNow(), "z changes the size for this session anyway")
	h.SaveEdgeBoardSize("auto")
	require.Equal(t, "", h.EdgeBoardSizeNow())
	h.SaveEdgeBoardSize("xl")
	require.Equal(t, "", h.EdgeBoardSizeNow(), "a size that is not one never takes")
	require.Equal(t, "s", loadConfig().EdgeBoardSize, "the config keeps what was last saved")
	setEdgeBoardSize("")
}

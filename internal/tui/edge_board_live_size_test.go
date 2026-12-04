package tui

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// console_board.feature D2, "one Edge, one choice": a size saved from the web console reaches a
// terminal that is already running, and the terminal's z saves through the same value.
// (Audit 2026-11-24: the terminal read the size once, at launch.)
func TestTheBoardSizeFollowsAChoiceMadeElsewhere(t *testing.T) {
	live := ""
	var m model
	m.hooks.EdgeBoardSize = "l" // what the config held at launch
	m.hooks.EdgeBoardSizeNow = func() string { return live }
	m.hooks.SaveEdgeBoardSize = func(v string) {
		if v == "auto" {
			v = ""
		}
		live = v
	}
	require.Equal(t, "", m.boardSizeChoice(), "the live value wins over the launch copy")
	live = "s" // saved from the console
	require.Equal(t, "s", m.boardSizeChoice())
	require.True(t, m.onBoardKey("z"))
	require.Equal(t, "m", live, "z steps from the live choice and saves it")
	require.Equal(t, "m", m.boardSizeChoice())
	live = "l" // the console again, after the terminal's z
	require.Equal(t, "l", m.boardSizeChoice(), "the newest choice wins, wherever it was made")

	var old model
	old.hooks.EdgeBoardSize = "s"
	require.Equal(t, "s", old.boardSizeChoice(), "a build with no live value keeps the launch copy")
}

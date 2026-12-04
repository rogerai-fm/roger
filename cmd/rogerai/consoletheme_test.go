package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// features/console/theme.feature: the choice outlives the browser and the port, because it is
// saved in roger's own config.
func TestTheConsoleThemeIsSavedInTheConfig(t *testing.T) {
	offline(t)
	require.Equal(t, "", loadConfig().ConsoleTheme, "no choice: the system decides")
	for _, theme := range []string{"light", "dark"} {
		require.NoError(t, saveConsoleTheme(theme))
		require.Equal(t, theme, loadConfig().ConsoleTheme)
	}
	require.EqualError(t, saveConsoleTheme("blue"), "the theme is one of auto, light or dark")
	require.EqualError(t, saveConsoleTheme(""), "the theme is one of auto, light or dark")
	require.Equal(t, "dark", loadConfig().ConsoleTheme, "a refused theme changes nothing")
	require.NoError(t, saveConsoleTheme("auto"))
	require.Equal(t, "", loadConfig().ConsoleTheme, "auto clears it")
}

// A setting saved from the console must not undo one saved a moment before from somewhere else:
// both go through the config's lock and keep what they do not own.
func TestConsoleSettingsKeepEachOther(t *testing.T) {
	offline(t)
	require.NoError(t, saveEdgeBoardSize("s"))
	require.NoError(t, saveConsoleTheme("dark"))
	require.NoError(t, saveWelcomeSeen())
	c := loadConfig()
	require.Equal(t, "s", c.EdgeBoardSize)
	require.Equal(t, "dark", c.ConsoleTheme)
	require.True(t, c.WelcomeSeen)
}

// Review 2026-11-22: the console's page is served without a token, so serving it must not read or
// repair the config file. The page's theme comes from memory, kept in step by each save.
func TestThePagesThemeIsHeldInMemory(t *testing.T) {
	offline(t)
	setConsoleTheme("light")
	require.Equal(t, "light", currentConsoleTheme())
	require.NoError(t, saveConsoleTheme("dark"))
	require.Equal(t, "dark", currentConsoleTheme())
	require.Error(t, saveConsoleTheme("blue"))
	require.Equal(t, "dark", currentConsoleTheme(), "a refused theme changes nothing")
	require.NoError(t, saveConsoleTheme("auto"))
	require.Equal(t, "", currentConsoleTheme())
}

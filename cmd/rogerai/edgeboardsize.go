package main

import (
	"errors"
	"sync/atomic"
)

// saveEdgeBoardSize saves the [3] EDGE board's size: s, m or l, and "auto" clears it. The
// terminal's z and the console's size control both save through here, so one Edge has one choice
// (features/edge/console_board.feature, decision D2).
func saveEdgeBoardSize(size string) error {
	switch size {
	case "s", "m", "l":
	case "auto":
		size = ""
	default:
		return errors.New("the size is one of s, m, l or auto")
	}
	if err := saveSetting(func(c *config) { c.EdgeBoardSize = size }); err != nil {
		return err
	}
	setEdgeBoardSize(size)
	return nil
}

// keepEdgeBoardSize is the terminal's z: it saves the size, and when the config cannot be written
// it still changes the size for this session, as z did before the size was shared live.
func keepEdgeBoardSize(size string) {
	if saveEdgeBoardSize(size) == nil {
		return
	}
	switch size {
	case "s", "m", "l":
		setEdgeBoardSize(size)
	case "auto":
		setEdgeBoardSize("")
	}
}

// edgeBoardSize is the board size as it stands now, held in memory so the terminal and the console
// running in one roger see one choice the moment either saves it, without reading the config file
// on every frame or poll. It is set when roger starts and on each save.
var edgeBoardSize atomic.Value

func setEdgeBoardSize(size string) { edgeBoardSize.Store(size) }

func currentEdgeBoardSize() string {
	size, _ := edgeBoardSize.Load().(string)
	return size
}

// saveConsoleTheme saves the web console's theme: light or dark, and "auto" clears it
// (features/console/theme.feature).
func saveConsoleTheme(theme string) error {
	switch theme {
	case "light", "dark":
	case "auto":
		theme = ""
	default:
		return errors.New("the theme is one of auto, light or dark")
	}
	if err := saveSetting(func(c *config) { c.ConsoleTheme = theme }); err != nil {
		return err
	}
	setConsoleTheme(theme)
	return nil
}

// consoleTheme is the theme the console's page is served with. The page loads without a token, so
// serving it reads this and never the config file. The console sets it when it starts and each
// save keeps it in step.
var consoleTheme atomic.Value

func setConsoleTheme(theme string) { consoleTheme.Store(theme) }

func currentConsoleTheme() string {
	theme, _ := consoleTheme.Load().(string)
	return theme
}

// saveSetting changes one setting under the config's lock, so a save from the console and a save
// from the terminal a moment apart both land.
func saveSetting(set func(*config)) error {
	release, err := acquireConfigLock()
	if err != nil {
		return err
	}
	defer release()
	c := loadConfig()
	set(&c)
	return saveConfigLocked(c)
}

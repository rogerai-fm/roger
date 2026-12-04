package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"rogerai.fm/roger/v7/internal/edge"
	"rogerai.fm/roger/v7/internal/edgereport"
	"rogerai.fm/roger/v7/internal/look"
	"rogerai.fm/roger/v7/internal/store"
)

// features/edge/report.feature §9 (@tui): d on [3] EDGE opens the report over the board or the
// scene. The panel draws internal/edgereport's sections; it words and counts nothing itself.

// rpInput is an Edge with an unanswered call, a model on one device and a quiet history.
func rpInput(now time.Time, w time.Duration) edgereport.Input {
	st := map[string]edge.UnitState{"n_a": edge.StateAir}
	return edgereport.Input{Now: now, Window: w,
		Samples:  []edge.StateSample{{At: now.Add(-20 * time.Second).Unix(), States: st}},
		Standing: []edge.TroubleCall{{RuleID: "r", NodeID: "n_a", Node: "pi-garage", Since: 3 * time.Hour, FiredAt: now.Add(-3 * time.Hour)}},
		History:  []edge.Alert{{At: now.Add(-3 * time.Hour), RuleID: "r", NodeID: "n_a", Node: "pi-garage", Metric: edge.MetricCPUTemp, Op: edge.OpGT, Threshold: 85, Firing: true}},
		Nodes:    []store.EdgeNode{{ID: "n_a", Name: "pi-garage", Kind: "board", Instances: []store.EdgeInstance{{Name: "roger", Bands: []string{"whisper"}}}}},
	}
}

type rpPanel struct {
	boardBDD
	asked []time.Duration
	err   error
	extra bool // one more call raised a minute ago
}

// openReportOn opens [3] EDGE at w by h on a large Edge (the board) or a small one (the scene).
func openReportOn(t *testing.T, w, h int, scene bool) *rpPanel {
	t.Helper()
	p := &rpPanel{}
	p.reset(t)
	if scene {
		p.plainEdge(3)
		p.f.scene = true
	}
	p.open(w, h)
	p.m.edge.status.AuthorityHere = true // the report is read on the authority
	p.m.hooks.EdgeReport = func(win time.Duration, now time.Time) (edgereport.Report, error) {
		p.asked = append(p.asked, win)
		in := rpInput(now, win)
		if p.extra {
			in.History = append(in.History, edge.Alert{At: now.Add(-time.Minute), RuleID: "r2", NodeID: "n_b", Node: "pi-attic", Metric: edge.MetricDisk, Op: edge.OpGT, Threshold: 90, Firing: true})
		}
		return edgereport.Build(in), p.err
	}
	return p
}

func TestDOpensTheReportOverTheBoardAndEscClosesIt(t *testing.T) {
	p := openReportOn(t, 120, 40, false)
	require.True(t, p.isBoard())
	p.pick("pi-007")
	board := p.text()
	p.render()
	board = p.text()

	require.NoError(t, p.want("d report  ·  ↑↓ select"), "the footer offers it")
	p.key("d")
	require.False(t, p.isBoard(), "the report is shown over the board")
	require.NoError(t, p.want("REPORT · last 24h", "FRESHNESS", "STANDING CALLS", "ALERT HEALTH", "WHAT CHANGED", "MOST CALLS", "DEAD AIR", "MODEL COVERAGE",
		"1 call stands: 1 unanswered, 0 answered, 0 on stand by", "whisper  1 device  ONE DEVICE", "esc closes · tab changes the window"))
	require.NoError(t, p.fits())
	require.Equal(t, []time.Duration{24 * time.Hour}, p.asked)

	p.key("esc")
	require.Equal(t, board, p.text(), "the board is shown as it was")
	require.Equal(t, "pi-007", p.sel())

	for _, close := range []string{"d", "q"} {
		p.key("d")
		require.False(t, p.isBoard())
		p.key(close)
		require.True(t, p.isBoard(), close+" closes it too")
	}
}

func TestDOpensTheReportOverTheSceneToo(t *testing.T) {
	p := openReportOn(t, 100, 30, true)
	require.NoError(t, p.wantNot("REPORT · last"))
	p.render()
	require.NoError(t, p.want("d report"), "the footer offers it over the scene too")
	p.key("d")
	require.NoError(t, p.want("REPORT · last 24h", "FRESHNESS"))
	require.NoError(t, p.fits())
}

func TestTabStepsTheWindow(t *testing.T) {
	p := openReportOn(t, 120, 40, false)
	p.key("d")
	for _, want := range []string{"1h", "8h", "24h"} {
		p.key("tab")
		require.NoError(t, p.want("REPORT · last "+want))
	}
	require.Equal(t, []time.Duration{24 * time.Hour, time.Hour, 8 * time.Hour, 24 * time.Hour}, p.asked)
}

func TestDWhileAFilterIsTypedIsALetter(t *testing.T) {
	p := openReportOn(t, 120, 40, false)
	p.key("/", "d")
	require.Equal(t, "d", p.m.edge.board.filter)
	require.False(t, p.m.edge.report.open)
	require.Empty(t, p.asked)
}

func TestThePanelKeepsUpAndOwnsItsKeys(t *testing.T) {
	p := openReportOn(t, 120, 40, false)
	p.key("d")
	require.NoError(t, p.want("raised 1, cleared 0", "tab window  ·  r re-read  ·  esc closes the report"))
	p.extra = true
	p.key("r")
	require.NoError(t, p.want("raised 2, cleared 0"), "r re-reads it")
	p.extra = false
	p.key("r")
	require.NoError(t, p.want("raised 1, cleared 0"))
	p.extra = true
	p.m.refreshEdge()
	p.render()
	require.NoError(t, p.want("raised 2, cleared 0"), "a call raised while it is open shows on the next refresh")

	// every other key is the panel's: nothing behind it moves, and no other screen opens
	sel := p.sel()
	p.key("→", "↓", "x", "m", "s", "4", "/")
	require.True(t, p.m.edge.report.open)
	require.Equal(t, sel, p.sel())
	require.False(t, p.m.edge.board.typing)
	require.NoError(t, p.want("REPORT · last 24h"))
}

func TestThePanelFitsTheFrameItIsGiven(t *testing.T) {
	for _, sz := range [][2]int{{60, 16}, {80, 24}, {120, 40}, {200, 60}} {
		p := openReportOn(t, sz[0], sz[1], false)
		p.key("d")
		name := fmt.Sprintf("%dx%d", sz[0], sz[1])
		require.NoError(t, p.fits(), name)
		require.NoError(t, p.want("judged 20s ago", "1 call stands: 1 unanswered", "esc closes"), name+": the freshness and the standing calls are always shown")
		shown := 0
		for _, title := range []string{"FRESHNESS", "STANDING CALLS", "ALERT HEALTH", "WHAT CHANGED", "MOST CALLS", "DEAD AIR", "MODEL COVERAGE"} {
			if p.row(title) >= 0 {
				shown++
			}
		}
		switch shown {
		case 7:
			require.NoError(t, p.wantNot("hidden"), name)
		case 0: // too short for a titled section: the two lines that matter, and the rest counted
			require.NoError(t, p.want("5 sections hidden"), name)
		default:
			require.NoError(t, p.want(plural(7-shown, "section")+" hidden"), name)
		}
	}
	p := openReportOn(t, 200, 60, false)
	p.key("d")
	require.NoError(t, p.want("MODEL COVERAGE"), "a big frame shows every section")
	require.NoError(t, p.wantNot("hidden"))
	p = openReportOn(t, 60, 16, false)
	p.key("d")
	require.NoError(t, p.want(" hidden"), "a small frame says what it left out")
}

func TestRedIsOnlyForWhatIsAnAlarm(t *testing.T) {
	p := openReportOn(t, 120, 40, false)
	p.key("d")
	require.NoError(t, p.wantColour("1 call stands: 1 unanswered", look.Live))
	r, err := p.colourOf("whisper  1 device  ONE DEVICE")
	require.NoError(t, err)
	require.False(t, r.hasF && near(r.fg, look.Live), "a model on one device is a risk, not an alarm")
}

func TestAReportThatCannotBeReadSaysSoAndGivesNoFigure(t *testing.T) {
	p := openReportOn(t, 120, 40, false)
	p.err = errors.New("the Edge's record could not be read: disk gone")
	p.key("d")
	require.NoError(t, p.want("REPORT", "the Edge's record could not be read: disk gone", "esc closes"))
	require.NoError(t, p.wantNot("FRESHNESS", "raised"))
	require.NoError(t, p.fits())
}

func TestWithNoReportWiredDOpensNothing(t *testing.T) {
	p := openReportOn(t, 120, 40, false)
	p.m.hooks.EdgeReport = nil
	p.render()
	before := p.text()
	require.NoError(t, p.wantNot("d report"))
	p.key("d")
	require.False(t, p.m.edge.report.open)
	require.Equal(t, before, p.text())
}

// Review 2026-11-21: a member machine was offered "d report" and then told to go elsewhere.
func TestAMemberMachineIsNotOfferedTheReport(t *testing.T) {
	p := openReportOn(t, 120, 40, false)
	p.m.edge.status.AuthorityHere = false
	p.render()
	require.NoError(t, p.wantNot("d report"))
	p.key("d")
	require.False(t, p.m.edge.report.open)
	require.Empty(t, p.asked)
}

// Review 2026-11-21: an error of two lines made the frame a row taller than its pane.
func TestAnErrorOfSeveralLinesTakesARowEach(t *testing.T) {
	p := openReportOn(t, 100, 30, false)
	p.err = errors.New("the report is read on the authority.\n  run this on the machine that holds the Edge's root")
	p.key("d")
	require.NoError(t, p.fits())
	require.NoError(t, p.want("the report is read on the authority.", "  run this on the machine that holds the Edge's root"))
	for _, ln := range p.m.edgeReportLines(100, 30) {
		require.NotContains(t, ln, "\n")
	}
}

func TestAMachineOnNoEdgeHasNoReportKey(t *testing.T) {
	p := openReportOn(t, 120, 40, false)
	p.m.edge.status.Enrolled = false
	p.render()
	require.NoError(t, p.wantNot("d report"))
	require.False(t, p.m.edgeReportOpen(), "there is no Edge to report on")
	p.m.edge.status.Enrolled = true
	p.m.edge.detail = true
	require.False(t, p.m.edgeReportOpen(), "a device's page is open: d is not the report there")
}

func TestTheMiniViewAndAPromptKeepD(t *testing.T) {
	p := openReportOn(t, 120, 40, false)
	p.m.edge.renaming = true
	p.key("d")
	require.False(t, p.m.edge.report.open, "d typed into a prompt is a letter")
	require.True(t, strings.Contains(p.m.edge.renameBuf, "d") || p.m.edge.renaming)
}

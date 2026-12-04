package tui

import (
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"rogerai.fm/roger/v7/internal/edgereport"
)

// THE REPORT PANEL (features/edge/report.feature §9): d on the enrolled [3] EDGE opens the Edge's
// report over the board or the scene; esc closes it, tab steps its window. The figures and every
// word are internal/edgereport's, read through the same hook as `roger edge report` and the web
// console. This file lays the sections out in the rows it is given, and nothing else.

// edgeReportState is the panel: open or not, the window in force, and the last read.
type edgeReportState struct {
	open   bool
	window time.Duration
	rep    edgereport.Report
	err    string // the report could not be read (shown, never an empty report)
}

// edgeReportLoad reads the report for the window in force, as of the frame's own clock.
func (m *model) edgeReportLoad() {
	r := &m.edge.report
	rep, err := m.hooks.EdgeReport(r.window, m.edgeNow())
	r.rep, r.err = rep, ""
	if err != nil {
		r.rep, r.err = edgereport.Report{}, err.Error()
	}
}

// edgeReportHere reports whether this screen has a report to offer: the report is read on the
// authority, so a member machine is not offered a key that could only answer "not here".
func (m model) edgeReportHere() bool {
	return m.hooks.EdgeReport != nil && m.edgeMapActive() && m.edge.status.AuthorityHere
}

// edgeReportOpen opens the panel where there is a report to show: an enrolled screen with nothing
// else open over it. It reports whether it opened.
func (m *model) edgeReportOpen() bool {
	if !m.edgeReportHere() || m.edge.detail || m.edge.netDetail || m.edge.board.typing {
		return false
	}
	m.edge.report = edgeReportState{open: true, window: edgereport.DefaultWindow.D}
	m.edgeReportLoad()
	return true
}

// onEdgeReportKey owns every key while the panel is open, so nothing behind it moves.
func (m *model) onEdgeReportKey(key string) {
	switch key {
	case "esc", "q", "d":
		m.edge.report = edgeReportState{}
	case "tab":
		m.edge.report.window = edgereport.NextWindow(m.edge.report.window).D
		m.edgeReportLoad()
	case "r":
		m.edgeReportLoad()
	}
}

// edgeReportFooter is the screen's footer keys with the report's own: d where there is a report to
// open, and the panel's keys while it is open.
func (m model) edgeReportFooter(keys string) string {
	switch {
	case m.edge.report.open:
		return "tab window  ·  r re-read  ·  esc closes the report"
	case m.edgeReportHere():
		return "d report  ·  " + keys
	}
	return keys
}

// edgeReportColumns is how many sections stand side by side at a width.
func edgeReportColumns(w int) int {
	switch {
	case w >= 170:
		return 3
	case w >= 100:
		return 2
	}
	return 1
}

// edgeReportLines draws the panel in at most h rows (h <= 0: every row). The first row of sections
// (freshness and the standing calls) is always shown; a later row that does not fit is left out
// whole, and the panel says how many sections that hides.
func (m model) edgeReportLines(w, h int) []string {
	p, st := newBoardPal(), m.edge.report
	type styled struct {
		style lipgloss.Style
		text  string
	}
	lineStyle := func(l edgereport.Line) lipgloss.Style {
		if l.Alarm {
			return p.live // the one alarm colour; the words carry the meaning without it
		}
		return p.ink
	}
	clip := func(lines []string) []string {
		for i, ln := range lines {
			lines[i] = edgeLookClip(ln, w)
		}
		return lines
	}
	hint := "  " + p.dim.Render("esc closes · tab changes the window")
	if st.err != "" {
		out := []string{"  " + p.ink.Render("REPORT"), ""}
		for _, ln := range strings.Split(st.err, "\n") { // an error may run to several lines: one row each
			out = append(out, "  "+p.live.Render(strings.TrimSpace(ln)))
		}
		return clip(append(out, "", hint))
	}
	head := "  " + p.ink.Render("REPORT") + p.muted.Render(" · last "+st.rep.Window)

	// Each section is a block of lines one cell wide; cells stand side by side in grid rows.
	cols := edgeReportColumns(w)
	cell := (w - 2) / cols
	var grid [][]string // one entry per grid row: its lines
	var inRow []int     // how many sections each grid row holds
	for i := 0; i < len(st.rep.Sections); i += cols {
		secs := st.rep.Sections[i:min(i+cols, len(st.rep.Sections))]
		var lines []*boardLine // pointers: a boardLine holds a strings.Builder and cannot be copied
		for c, s := range secs {
			block := []styled{{p.muted, s.Title}}
			for _, l := range s.Lines {
				block = append(block, styled{lineStyle(l), "  " + l.Text})
			}
			for len(lines) < len(block) {
				lines = append(lines, &boardLine{})
			}
			for r := range lines {
				lines[r].padTo(c * cell)
				if r < len(block) {
					lines[r].add(block[r].style, truncVisibleTail(block[r].text, cell-2))
				}
			}
		}
		row := make([]string, len(lines))
		for r := range lines {
			row[r] = "  " + lines[r].b.String()
		}
		grid, inRow = append(grid, row), append(inRow, len(secs))
	}

	// Fit whole grid rows into the body: the frame less the head and the hint with its blank line.
	// The grid rows holding the first two sections (freshness, the standing calls) are always shown.
	must := 1
	if cols == 1 {
		must = 2
	}
	budget, hidden, compact := h-3, 0, false
	var body []string
	for i, row := range grid {
		if i >= must && h > 0 && len(body)+1+len(row) > budget {
			for _, n := range inRow[i:] {
				hidden += n
			}
			break
		}
		body = append(append(body, ""), row...)
	}
	if h > 0 && len(body) > budget {
		// A pane too short for even those keeps the first line of each, with no titles and no
		// blank rows: the freshness and the standing calls are never dropped.
		compact, body, hidden = true, nil, len(st.rep.Sections)
		for _, sec := range st.rep.Sections[:min(min(2, len(st.rep.Sections)), max(0, h-2))] {
			if len(sec.Lines) > 0 {
				first := sec.Lines[0]
				body = append(body, "  "+lineStyle(first).Render(truncVisibleTail(first.Text, w-2)))
			}
			hidden--
		}
	}
	if hidden > 0 {
		hint += p.dim.Render(" · " + plural(hidden, "section") + " hidden")
	}
	out := append([]string{head}, body...)
	if !compact {
		out = append(out, "")
	}
	return clip(append(out, hint))
}

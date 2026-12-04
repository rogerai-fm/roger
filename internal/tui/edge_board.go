package tui

// edge_board.go is THE BOARD (features/edge/board.feature): what the enrolled [3] EDGE draws
// wherever it used to draw the list. One device can always be one cell, whose shape is its state
// and whose colour repeats it; what needs the owner is named, what is healthy stays a cell; the
// terminal's size picks the vocabulary (S cells, M chips, L cards and an inspector) and the owner
// can overrule it; and the frame never exceeds the rows it is given: groups fold to a count, the
// lowest priority first, and a fold always says how many it hides.

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"rogerai.fm/roger/v7/internal/edge"
	"rogerai.fm/roger/v7/internal/edgeboard"
	"rogerai.fm/roger/v7/internal/edgescene"
	"rogerai.fm/roger/v7/internal/glyphs"
	"rogerai.fm/roger/v7/internal/look"
	"rogerai.fm/roger/v7/internal/store"
)

// The states, in status order: the default sort, the default grouping, and the fold priority.
const (
	bsTrouble = int(edgescene.Trouble)
	bsNewDark = int(edgescene.NewDark)
	bsNear    = int(edgescene.Near)
	bsHeard   = int(edgescene.Heard)
	bsAir     = int(edgescene.Air)
	bsDark    = int(edgescene.Dark)
	bsCount   = int(edgescene.Count)
)

// The board's rules live in internal/edgeboard, shared with the web console. These are its words
// and choices under the names this file draws with.
var (
	boardWords     = edgeboard.StateWords
	boardSortWords = edgeboard.SortWords
	boardTintWords = edgeboard.TintWords
)
var boardFilterWords = edgescene.Words // one wording, shared with the web console

const (
	boardSortStatus  = edgeboard.SortStatus
	boardSortCount   = edgeboard.SortCount
	boardTintState   = edgeboard.TintState
	boardTintHeat    = edgeboard.TintHeat
	boardTintLoad    = edgeboard.TintLoad
	boardTintCount   = edgeboard.TintCount
	boardGroupStatus = edgeboard.GroupStatus
	boardGroupNone   = edgeboard.GroupNone
	boardGroupCount  = edgeboard.GroupCount
)

// edgeBoardState is what the owner has done to the board: the size chosen, the sort, the grouping
// and the filter. Only the size is saved (D5).
type edgeBoardState struct {
	size    string // "s", "m", "l", or "" for auto
	sizeSet bool   // the owner changed it this session (else the config's value stands)
	sort    edgeboard.Sort
	group   edgeboard.Group
	filter  string
	typing  bool
	tint    edgeboard.Tint // what a cell's colour says: its state, its temperature, or its load
	classic bool           // on a small Edge: the owner switched the scene back to the classic map (v)
}

// boardItem is one device as the board sees it.
type boardItem struct {
	idx   int // its index in edgeNetItems, which is what the selection is
	it    edgeNetItem
	st    int
	kind  string // machine, board, phone, device, roger
	hub   bool
	roger bool // a roger running on this machine: drawn, in a group of its own, and never counted as a device
	node  *store.EdgeNode
	res   *store.EdgeResources
	model string
	calls []edge.TroubleCall
	seen  int64
}

// boardPal is the board's styles and glyphs for one frame.
type boardPal struct {
	lookPal
	glow, dial lipgloss.Style
	ascii      bool
	st         [bsCount]lipgloss.Style
	cell       [bsCount]string
}

func newBoardPal() boardPal {
	p := boardPal{lookPal: lookPalette(lookMono()), glow: lookStyle(look.Glow), dial: lookStyle(look.Dial), ascii: glyphs.ASCII()}
	if p.mono {
		p.glow, p.dial = p.glow.UnsetForeground(), p.dial.UnsetForeground()
	}
	p.st = [bsCount]lipgloss.Style{p.live, p.live, p.glow, p.glow, p.eye, p.ash}
	for st := range p.cell {
		p.cell[st] = edgescene.State(st).Cell(p.ascii, p.mono) // with no colour, newly dark and dark still differ
	}
	return p
}

// g picks a glyph or its plain stand-in.
func (p boardPal) g(uni, plain string) string {
	if p.ascii {
		return plain
	}
	return uni
}

// boardSizeChoice is the size the owner chose: "s", "m", "l", or "" for auto.
func (m model) boardSizeChoice() string {
	v := m.hooks.EdgeBoardSize
	if m.edge.board.sizeSet {
		v = m.edge.board.size
	}
	if m.hooks.EdgeBoardSizeNow != nil {
		v = m.hooks.EdgeBoardSizeNow() // one choice for the terminal and the console, live
	}
	switch v {
	case "s", "m", "l":
		return v
	}
	return ""
}

// boardFits reports whether a size fits a terminal (an unmeasured height fits).
func boardFits(size string, w, h int) bool {
	switch size {
	case "l":
		return w >= 120 && (h <= 0 || h >= 36)
	case "m":
		return w >= 80 && (h <= 0 || h >= 24)
	}
	return true
}

// boardSize is the size drawn and the words the header's right end says about it.
func (m model) boardSize(w int) (string, string) {
	h := m.height
	auto := "s"
	for _, s := range []string{"l", "m"} {
		if boardFits(s, w, h) {
			auto = s
			break
		}
	}
	want := m.boardSizeChoice()
	switch {
	case want == "":
		return auto, "size " + strings.ToUpper(auto) + " · auto"
	case boardFits(want, w, h):
		return want, "size " + strings.ToUpper(want)
	}
	need := map[string]string{"l": "120x36", "m": "80x24"}[want]
	return auto, "size " + strings.ToUpper(want) + " needs " + need + " · drawing " + strings.ToUpper(auto)
}

// boardCalls is the standing trouble calls by node id. Without the host's calls every firing
// rule the screen knows of counts as an unanswered call.
func (m model) boardCalls() map[string][]edge.TroubleCall {
	out := map[string][]edge.TroubleCall{}
	if m.edge.trouble != nil {
		calls := append([]edge.TroubleCall(nil), m.edge.trouble...)
		edge.SortCalls(calls)
		for _, c := range calls {
			out[c.NodeID] = append(out[c.NodeID], c)
		}
		return out
	}
	for id, words := range m.edge.alerts {
		for _, w := range words {
			out[id] = append(out[id], edge.TroubleCall{NodeID: id, When: w})
		}
	}
	return out
}

// boardItems is every device on the screen, with its state.
func (m model) boardItems() []boardItem {
	items := m.edgeNetItems()
	calls := m.boardCalls()
	selfID := ""
	if m.edge.status != nil {
		selfID = m.edge.status.NodeID
	}
	out := make([]boardItem, 0, len(items))
	for i, it := range items {
		b := boardItem{idx: i, it: it, st: bsAir, kind: "roger", node: it.node, roger: !it.machine && !it.member && !it.cand}
		id := it.id
		switch {
		case it.machine:
			b.kind, b.hub, id = "machine", true, selfID
			b.node = m.edge.selfNode
		case it.member || it.cand:
			if b.kind = edge.KindWord(it.kind); b.kind == "" {
				b.kind = "device"
			}
		}
		b.calls = calls[id]
		if b.node != nil {
			b.seen = b.node.LastSeen
			b.res = edgeboard.Newest(b.node.Instances)
		}
		if it.inst != nil && it.inst.Resources != nil {
			b.res = it.inst.Resources
		}
		b.model, _ = edgeItemServes(it)
		if b.model == "" && b.node != nil {
			b.model, _ = edgeItemServes(edgeNetItem{node: b.node})
		}
		// One definition of a device's state, shared with the web console (internal/edgescene).
		b.st = int(edgescene.Classify(edgescene.In{Nearby: it.cand, Dark: it.dark, Roger: b.roger, Member: it.member,
			Calls: b.calls, Node: b.node, Now: m.edge.at}))
		if b.st == bsDark || b.st == bsNewDark {
			b.res = nil // a reading from before it went dark is not a reading
		}
		out = append(out, b)
	}
	return out
}

// dev is the device as the shared rules see it (internal/edgeboard).
func (b boardItem) dev() edgeboard.Device {
	d := edgeboard.Device{Name: b.it.name, Kind: b.kind, State: edgescene.State(b.st), Hub: b.hub, Roger: b.roger,
		Model: b.model, Seen: b.seen}
	if b.node != nil {
		d.ID, d.Tags = b.node.ID, b.node.Tags
	}
	if b.res != nil {
		d.Temp, d.Load = b.res.CPUTempC, b.res.CPULoad1
	}
	if len(b.calls) > 0 {
		d.Call = &b.calls[0]
	}
	return d
}

func boardDevs(items []boardItem) []edgeboard.Device {
	out := make([]edgeboard.Device, len(items))
	for i, b := range items {
		out[i] = b.dev()
	}
	return out
}

// boardOptions is what the owner has done to the board, as the shared rules take it.
func (m model) boardOptions(large bool) edgeboard.Options {
	b := m.edge.board
	return edgeboard.Options{Filter: b.filter, Sort: b.sort, Group: b.group, Large: large}
}

// boardShown is the devices the board draws, in the order it draws them: the filter, then the
// groups, then the sort inside each. The rules are edgeboard's.
func (m model) boardShown(large bool) []boardItem {
	all := m.boardItems()
	order := edgeboard.Arrange(boardDevs(all), m.boardOptions(large))
	shown := make([]boardItem, len(order))
	for i, at := range order {
		shown[i] = all[at]
	}
	return shown
}

// ---- drawing ---------------------------------------------------------------

// boardRow is one row of the board: its text, the devices drawn on it and where, and the group
// it belongs to (-1: the board's own rows).
type boardRow struct {
	text  string
	cells []boardCell
	group int
}

type boardCell struct{ x, idx int }

// boardLine builds one row, tracking the visible width so a cell knows its column.
type boardLine struct {
	b     strings.Builder
	w     int
	cells []boardCell
}

func (l *boardLine) add(st lipgloss.Style, s string) {
	l.b.WriteString(st.Render(s))
	l.w += lipgloss.Width(s)
}

func (l *boardLine) raw(s string) { l.b.WriteString(s); l.w += lipgloss.Width(s) }

func (l *boardLine) padTo(w int) {
	if l.w < w {
		l.raw(strings.Repeat(" ", w-l.w))
	}
}

func (l *boardLine) row(group int) boardRow {
	return boardRow{text: l.b.String(), cells: l.cells, group: group}
}

// boardFrame is a drawn board: its rows, and the devices in drawing order.
type boardFrame struct {
	rows  []boardRow
	order []int // edgeNetItems indexes, in drawing order (folded groups included)
	mini  bool
}

type boardDraw struct {
	m     model
	p     boardPal
	w     int
	size  string
	sel   int // the selected item's edgeNetItems index
	dense bool
	now   time.Time
	// loadMax is the fleet's highest load: a load average has no scale of its own, so a load meter
	// is drawn against the busiest device.
	loadMax float64
	// frame is the animation clock while the scene moves, 0 while it is still.
	frame int
}

func (d boardDraw) selStyle(st lipgloss.Style, sel bool) lipgloss.Style {
	if sel {
		return st.Reverse(true)
	}
	return st
}

// tintSteps is the ramp a tint draws a reading on: cool to hot, never the alarm red.
func (d boardDraw) tintSteps() [4]lipgloss.Style {
	return [4]lipgloss.Style{d.p.dial, d.p.eye, d.p.glow, d.p.paper.Bold(true)}
}

// cellStyle is a cell's colour under the current tint. A device a rule is firing on stays red
// under every tint, and one with no reading is dim.
func (d boardDraw) cellStyle(b boardItem) lipgloss.Style {
	if d.p.mono {
		return d.p.st[b.st]
	}
	switch step := edgeboard.TintStep(b.dev(), d.m.edge.board.tint, d.loadMax); step {
	case edgeboard.TintOwn:
		return d.p.st[b.st]
	case edgeboard.TintNone:
		return d.p.dim
	default:
		return d.tintSteps()[step]
	}
}

// mark is the column before a cell or a chip: ">" on the selection when there is no colour to
// reverse, a space otherwise.
func (d boardDraw) mark(sel bool) string {
	if sel && d.p.mono {
		return ">"
	}
	return " "
}

// pitch is how many columns a wall cell takes: two where the selection needs its mark or the
// size has the room, one otherwise.
func (d boardDraw) pitch() int {
	if d.p.mono || (d.size == "l" && !d.dense) {
		return 2
	}
	return 1
}

// boardLabelW is the column a group's devices start in when its heading shares their first row.
const boardLabelW = 16

// flow lays devices out in rows of unit-wide slots: the first row opens with lead (a heading, or
// nothing), the rest are indented to the same column.
func (d boardDraw) flow(items []boardItem, unit, group int, lead string, indent int, draw func(*boardLine, boardItem)) []boardRow {
	var rows []boardRow
	for i := 0; i < len(items); {
		var l boardLine
		if i == 0 && lead != "" {
			l.raw(lead)
			l.raw("  ")
		}
		l.padTo(indent)
		per := max(1, (d.w-1-l.w)/unit)
		for _, b := range items[i:min(i+per, len(items))] {
			draw(&l, b)
		}
		i += per
		rows = append(rows, l.row(group))
	}
	return rows
}

// wall draws devices as cells.
func (d boardDraw) wall(items []boardItem, group int, lead string, indent int) []boardRow {
	pitch := d.pitch()
	return d.flow(items, pitch, group, lead, indent, func(l *boardLine, b boardItem) {
		sel := b.idx == d.sel
		if pitch == 2 {
			l.raw(d.mark(sel))
		}
		l.cells = append(l.cells, boardCell{x: l.w, idx: b.idx})
		l.add(d.selStyle(d.cellStyle(b), sel), d.p.cell[b.st])
	})
}

// chip is a named device: the mark, its cell, its name and, for one that needs the owner, why.
func (d boardDraw) chip(l *boardLine, b boardItem, cw int) {
	sel := b.idx == d.sel
	start := l.w
	l.raw(d.mark(sel))
	l.cells = append(l.cells, boardCell{x: l.w, idx: b.idx})
	extra := strings.TrimPrefix(d.why(b), "dark ")
	nameW := cw - 4
	if extra != "" {
		nameW = min(nameW, max(8, cw-6-lipgloss.Width(extra)))
	}
	name := edgeTrunc(b.it.name, nameW)
	ns := d.p.paper
	if b.st == bsDark {
		ns = d.p.ash
	}
	if sel {
		l.add(d.p.paper.Reverse(true), d.p.cell[b.st]+" "+name) // one reversed run: the cell and its name
	} else {
		l.add(d.cellStyle(b), d.p.cell[b.st]+" ")
		l.add(ns, name)
	}
	if extra != "" {
		l.raw("  ")
		l.add(d.p.st[b.st], edgeTrunc(extra, max(1, start+cw-1-l.w)))
	}
	l.padTo(start + cw)
}

// why is the short reason a device needs the owner: the reading that crossed, or how long dark.
func (d boardDraw) why(b boardItem) string { return edgeboard.Why(b.dev(), d.now) }

func (d boardDraw) chips(items []boardItem, cw, group int, lead string, indent int) []boardRow {
	return d.flow(items, cw, group, lead, indent, func(l *boardLine, b boardItem) { d.chip(l, b, cw) })
}

// meter is a bar of w cells filled to frac, with a tick at the threshold th (0: none) and the
// alarm colour from the tick onward.
func (d boardDraw) meter(l *boardLine, frac, th float64, w int) {
	frac = math.Max(0, math.Min(frac, 1))
	n, tick := int(frac*float64(w)+0.5), -1
	if th > 0 && th < 1 {
		tick = min(w-2, int(th*float64(w)))
		if frac >= th {
			n = max(n, tick+2) // a reading over its threshold always shows past the tick
		}
	}
	l.add(d.p.dim, d.p.g("▕", "["))
	for i := 0; i < w; i++ {
		switch {
		case i == tick:
			l.add(d.p.muted, d.p.g("┊", "|"))
		case i < n && tick >= 0 && i > tick:
			l.add(d.p.live, d.p.g("█", "#"))
		case i < n:
			l.add(d.p.eye, d.p.g("█", "#"))
		default:
			l.add(d.p.dim, d.p.g("░", "."))
		}
	}
	l.add(d.p.dim, d.p.g("▏", "]"))
}

// callScale is a call's value and threshold as fractions of its metric's scale, when it has one.
func callScale(c edge.TroubleCall) (float64, float64, bool) {
	switch c.Metric {
	case edge.MetricCPUTemp, edge.MetricDisk, edge.MetricMemory, edge.MetricSDWear:
		return c.Value / 100, c.Threshold / 100, true
	}
	return 0, 0, false
}

// cards draws devices three rows each: the name, what it is with what matters, and a meter.
func (d boardDraw) cards(items []boardItem, cw, group int) []boardRow {
	per := max(1, (d.w-4)/cw)
	var rows []boardRow
	for i := 0; i < len(items); i += per {
		var a, b2, c boardLine
		a.raw("  ")
		b2.raw("  ")
		c.raw("  ")
		for _, b := range items[i:min(i+per, len(items))] {
			start := a.w
			sel := b.idx == d.sel
			a.raw(d.mark(sel))
			a.cells = append(a.cells, boardCell{x: a.w, idx: b.idx})
			if sel {
				a.add(d.p.paper.Reverse(true), d.p.cell[b.st]+" "+edgeTrunc(b.it.name, cw-4))
			} else {
				a.add(d.cellStyle(b), d.p.cell[b.st]+" ")
				a.add(d.p.paper, edgeTrunc(b.it.name, cw-4))
			}
			a.padTo(start + cw)
			glyph, _ := b.it.icon()
			if d.p.ascii || b.hub {
				glyph = ""
			}
			b2.raw("   ")
			if glyph != "" {
				b2.add(d.p.muted, glyph+" ")
			}
			c.raw("   ")
			switch {
			case b.st == bsNewDark:
				b2.add(d.p.live, edgeTrunc(d.why(b), cw-6))
				c.add(d.p.ash, "no reading since then")
			case b.st == bsTrouble:
				call := b.calls[0]
				words := d.why(b)
				if call.Since > 0 {
					words += " · " + edgeAge(call.Since)
				}
				b2.add(d.p.live, edgeTrunc(words, cw-6))
				if v, th, ok := callScale(call); ok {
					d.meter(&c, v, th, cw-8)
				} else {
					c.add(d.p.live, edgeTrunc(call.When, cw-4))
				}
			default:
				what := b.model
				if what == "" {
					what = b.kind
				}
				b2.add(d.p.dial, edgeTrunc(what, cw-6))
				if b.res != nil && b.res.CPULoad1 != nil {
					d.meter(&c, *b.res.CPULoad1/d.loadMax, 0, cw-8)
				}
			}
			b2.padTo(start + cw)
			c.padTo(start + cw)
		}
		rows = append(rows, a.row(group), b2.row(group), c.row(group))
	}
	return rows
}

func (d boardDraw) rule(w int) string {
	return "  " + d.p.dim.Render(strings.Repeat(d.p.g("─", "-"), max(1, w-4)))
}

// boardGroup is one group: its heading, the one row it folds to, and how to draw its devices with
// the heading on their first row or on a row of its own.
type boardGroup struct {
	word   string
	pri    int // the lower, the sooner it folds
	items  []boardItem
	label  string // the heading ("" at size S and with no grouping: one wall)
	folded string
	own    bool // the heading takes a row of its own (cards)
	block  int  // rows per device row: 3 for cards
	hasSel bool
	draw   func(lead string) []boardRow
}

// boardDevices is how many devices are on the Edge: not the nearby ones, not the rogers here.
func boardDevices(items []boardItem) int { return edgeboard.Devices(boardDevs(items)) }

func boardCounts(items []boardItem) [bsCount]int { return edgeboard.Counts(boardDevs(items)) }

// groups splits the shown devices into their groups.
func (d boardDraw) groups(shown []boardItem) []boardGroup {
	large := d.size == "l"
	one := d.size == "s" || d.m.edge.board.group == boardGroupNone
	var gs []boardGroup
	order := make([]int, len(shown))
	for i := range order {
		order[i] = i
	}
	for _, run := range edgeboard.Runs(boardDevs(shown), order, d.m.boardOptions(large), d.size) {
		g := boardGroup{word: run.Word, block: 1}
		for _, at := range run.Items {
			g.items = append(g.items, shown[at])
			g.hasSel = g.hasSel || shown[at].idx == d.sel
		}
		gs = append(gs, g)
	}
	status := d.m.edge.board.group == boardGroupStatus
	for gi := range gs {
		g := &gs[gi]
		gi, items, st := gi, g.items, g.items[0].st
		if one {
			g.draw = func(string) []boardRow { return d.wall(items, gi, "", 2) }
			continue
		}
		g.pri = len(gs) - gi // by default the last group folds first
		headStyle, cell := d.p.paper, ""
		rogers := g.word == "ROGERS HERE"
		if status && !rogers {
			g.pri = map[int]int{bsDark: 0, bsAir: 1, bsHeard: 2, bsNear: 3, bsNewDark: 4, bsTrouble: 5}[st]
			headStyle, cell = d.p.st[st], d.p.cell[st]+" "
			if g.word == "NEEDS YOU" {
				g.pri, cell = 5, d.p.cell[bsTrouble]+" "
			}
		}
		if rogers {
			g.pri = -1 // the rogers here give way before any device does
		}
		g.label = "  " + headStyle.Render(cell) + d.p.paper.Bold(true).Render(g.word) + d.p.muted.Render(" "+strconv.Itoa(len(items)))
		g.folded = g.label + d.p.muted.Render(" · folded")
		switch {
		case !status || rogers:
			g.draw = func(lead string) []boardRow {
				if len(items) <= 12 {
					return d.chips(items, 18, gi, lead, boardLabelW)
				}
				return d.wall(items, gi, lead, boardLabelW)
			}
		case g.word == "NEEDS YOU":
			g.own, g.block = true, 3
			g.draw = func(string) []boardRow { return d.cards(items, 22, gi) }
		case st == bsTrouble || st == bsNewDark:
			g.draw = func(lead string) []boardRow { return d.chips(items, 26, gi, lead, boardLabelW) }
		case st == bsNear:
			g.draw = func(lead string) []boardRow { return d.chips(items, 20, gi, lead, boardLabelW) }
		case st == bsHeard:
			g.draw = func(lead string) []boardRow { return d.chips(items, 16, gi, lead, boardLabelW) }
		case st == bsDark:
			oldest := int64(0)
			for _, b := range items {
				if b.seen > 0 && (oldest == 0 || b.seen < oldest) {
					oldest = b.seen
				}
			}
			if oldest > 0 {
				g.label += d.p.dim.Render("  oldest " + edgeAge(d.now.Sub(time.Unix(oldest, 0))))
			}
			g.draw = func(lead string) []boardRow { return d.wall(items, gi, lead, boardLabelW) }
		default: // on air: the machines by name, every other kind as a wall
			var machines []boardItem
			byKind := map[string][]boardItem{}
			var kinds []string
			for _, b := range items {
				if b.kind == "machine" {
					machines = append(machines, b)
					continue
				}
				if byKind[b.kind] == nil {
					kinds = append(kinds, b.kind)
				}
				byKind[b.kind] = append(byKind[b.kind], b)
			}
			foldTail := ""
			if len(machines) > 12 {
				foldTail += " · machines " + strconv.Itoa(len(machines))
			}
			for _, k := range kinds {
				foldTail += " · " + k + "s " + strconv.Itoa(len(byKind[k]))
			}
			g.folded = g.label + d.p.muted.Render(foldTail+" · folded")
			asCards := large && !d.dense && len(machines) > 0 && len(machines) <= 12
			g.own, g.block = asCards, 1
			g.draw = func(lead string) []boardRow {
				var rows []boardRow
				switch {
				case len(machines) > 12:
					rows = d.wall(machines, gi, lead, boardLabelW)
				case asCards:
					rows = d.cards(machines, 22, gi)
				case len(machines) > 0:
					rows = d.chips(machines, 16, gi, lead, boardLabelW)
				default:
					if lead != "" {
						rows = []boardRow{{text: lead, group: gi}}
					}
				}
				for _, k := range kinds {
					label := d.p.muted.Render("   " + k + "s " + strconv.Itoa(len(byKind[k])))
					rows = append(rows, d.wall(byKind[k], gi, label, boardLabelW)...)
				}
				return rows
			}
		}
	}
	return gs
}

// rowsOf is a group's rows as it stands: folded, in full, or (room > 0 and too tall for it) a
// window around the selection with a row that says what it shows.
func (d boardDraw) rowsOf(g boardGroup, gi int, folded bool, room int) []boardRow {
	if folded {
		return []boardRow{{text: g.folded, group: gi}}
	}
	var full []boardRow
	if g.own {
		full = append([]boardRow{{text: g.label, group: gi}}, g.draw("")...)
	} else {
		full = g.draw(g.label)
	}
	if room <= 0 || len(full) <= room {
		return full
	}
	// A window: the heading, as many device rows as fit, holding the selection, and what it shows.
	var out []boardRow
	if g.label != "" {
		out = append(out, boardRow{text: g.label, group: gi})
	}
	body := g.draw("")
	blocks := len(body) / g.block
	fit := max(1, (room-len(out)-1)/g.block)
	at := 0
	for i, r := range body {
		for _, c := range r.cells {
			if c.idx == d.sel {
				at = i / g.block
			}
		}
	}
	top := max(0, min(at-fit/2, blocks-fit))
	win := body[top*g.block : min(len(body), (top+fit)*g.block)]
	in := map[int]bool{}
	for _, r := range win {
		for _, c := range r.cells {
			in[c.idx] = true
		}
	}
	first, last := 0, 0
	for i, b := range g.items {
		if in[b.idx] {
			if first == 0 {
				first = i + 1
			}
			last = i + 1
		}
	}
	note := "showing " + strconv.Itoa(first) + "-" + strconv.Itoa(last) + " of " + strconv.Itoa(len(g.items))
	if g.label == "" {
		note = "showing cells " + strconv.Itoa(first) + "-" + strconv.Itoa(last) + " of " + strconv.Itoa(len(g.items)) + " · ↑↓ moves through them"
	}
	out = append(out, win...)
	return append(out, boardRow{text: "  " + d.p.muted.Render(note), group: gi})
}

// fit draws the groups in at most room rows (0: every row): everything, then size L made dense,
// then groups folded from the lowest priority, never the one holding the selection, and last
// that one windowed.
// legend says what the cells mean under the current tint: every state's shape and word, or the
// ramp a reading is drawn on.
func (d boardDraw) legend() string {
	var l boardLine
	l.raw("  ")
	switch d.m.edge.board.tint {
	case boardTintState:
		for st := 0; st < bsCount; st++ {
			if st > 0 {
				l.raw("  ")
			}
			l.add(d.p.st[st], d.p.cell[st])
			l.add(d.p.muted, " "+boardFilterWords[st])
		}
	default:
		ends := map[edgeboard.Tint][2]string{boardTintHeat: {"cool", "hot"}, boardTintLoad: {"idle", "busy"}}[d.m.edge.board.tint]
		l.add(d.p.muted, "tint "+boardTintWords[d.m.edge.board.tint]+"  "+ends[0]+" ")
		for _, st := range d.tintSteps() {
			l.add(st, d.p.cell[bsAir])
		}
		l.add(d.p.muted, " "+ends[1]+"  ")
		l.add(d.p.dim, d.p.cell[bsAir])
		l.add(d.p.muted, " no reading  ")
		l.add(d.p.live, d.p.cell[bsTrouble])
		l.add(d.p.muted, " a rule is firing")
	}
	return l.b.String()
}

// fit also reports whether a group had to be windowed, and whether anything was folded or
// windowed at all (a board with rows to spare carries its legend).
func (d boardDraw) fit(shown []boardItem, room int) ([]boardRow, bool, bool) {
	gs := d.groups(shown)
	// Each group is drawn in full once, and the folding below only counts rows.
	var full [][]boardRow
	drawAll := func() {
		full = full[:0]
		for i, g := range gs {
			full = append(full, d.rowsOf(g, i, false, 0))
		}
	}
	drawAll()
	total := func(folded map[int]bool) int {
		n := 0
		for i := range gs {
			if folded[i] {
				n++
			} else {
				n += len(full[i])
			}
		}
		return n
	}
	folded := map[int]bool{}
	if room > 0 && total(folded) > room && !d.dense && d.size == "l" {
		d.dense = true
		gs = d.groups(shown)
		drawAll()
	}
	for room > 0 && total(folded) > room {
		pick := -1
		for i, g := range gs {
			if !folded[i] && !g.hasSel && g.label != "" && (pick < 0 || g.pri < gs[pick].pri) {
				pick = i
			}
		}
		if pick < 0 {
			break
		}
		folded[pick] = true
	}
	// A fold has to earn its row: once the frame fits, a folded group that fits after all is drawn
	// again, the highest priority first.
	for room > 0 {
		pick := -1
		for i, g := range gs {
			if !folded[i] {
				continue
			}
			folded[i] = false
			if total(folded) <= room && (pick < 0 || g.pri > gs[pick].pri) {
				pick = i
			}
			folded[i] = true
		}
		if pick < 0 {
			break
		}
		folded[pick] = false
	}
	var out []boardRow
	over := 0
	if room > 0 {
		over = total(folded) - room
	}
	for i, g := range gs {
		switch {
		case folded[i]:
			out = append(out, boardRow{text: g.folded, group: i})
		case over > 0 && (g.hasSel || len(gs) == 1):
			out = append(out, d.rowsOf(g, i, false, max(2, len(full[i])-over))...)
		default:
			out = append(out, full[i]...)
		}
	}
	if room > 0 && len(out) > room {
		out = out[:room]
	}
	return out, over > 0, over > 0 || len(folded) > 0 && anyTrue(folded)
}

func anyTrue(m map[int]bool) bool {
	for _, v := range m {
		if v {
			return true
		}
	}
	return false
}

// header is the board's first row: the count, every state's count, the filter, and at the right
// end the sort and the size.
func (d boardDraw) header(all, shown []boardItem, sizeWords string) string {
	n := boardCounts(all)
	on := boardDevices(all)
	var l boardLine
	l.raw("  ")
	l.add(d.p.paper.Bold(true), "YOUR EDGE")
	word := " " + strconv.Itoa(on) + " devices"
	if on == 1 {
		word = " 1 device"
	}
	if d.w < 80 {
		word = " " + strconv.Itoa(on)
	}
	l.add(d.p.muted, word)
	l.raw(map[bool]string{true: "  ", false: " "}[d.w >= 80])
	d.counts(&l, n)
	if f := d.m.edge.board.filter; f != "" || d.m.edge.board.typing {
		cursor := ""
		if d.m.edge.board.typing {
			cursor = "_"
		}
		matched := boardDevices(shown)
		l.raw("  ")
		l.add(d.p.glow, "/"+f+cursor)
		l.add(d.p.muted, "  "+strconv.Itoa(matched)+" of "+strconv.Itoa(on))
	}
	long := "sort " + boardSortWords[d.m.edge.board.sort] + " · " + sizeWords
	if t := d.m.edge.board.tint; t != boardTintState {
		long = "tint " + boardTintWords[t] + " · " + long
	}
	for _, right := range []string{long, sizeWords} {
		if gap := d.w - l.w - lipgloss.Width(right); gap >= 2 {
			l.raw(strings.Repeat(" ", gap))
			l.add(d.p.dim, right)
			break
		}
	}
	return l.b.String()
}

// counts writes every state's count with its cell, leaving out a state with no devices.
func (d boardDraw) counts(l *boardLine, n [bsCount]int) {
	first := true
	for _, state := range edgeboard.HeaderOrder {
		st := int(state)
		if n[st] == 0 {
			continue
		}
		if !first {
			l.raw(" ")
		}
		first = false
		l.add(d.p.st[st], d.p.cell[st]+strconv.Itoa(n[st]))
	}
}

// bar is the fleet in proportion, w cells wide: no state with a device is left out of it.
func (d boardDraw) bar(l *boardLine, n [bsCount]int, w int) {
	total := 0
	order := []int{bsAir, bsHeard, bsTrouble, bsNewDark, bsDark}
	for _, st := range order {
		total += n[st]
	}
	if total == 0 || w <= 0 {
		return
	}
	glyph := map[int]string{bsAir: "█", bsHeard: "▓", bsTrouble: "▒", bsNewDark: "▒", bsDark: "░"}
	style := map[int]lipgloss.Style{bsAir: d.p.eye, bsHeard: d.p.glow, bsTrouble: d.p.live, bsNewDark: d.p.live, bsDark: d.p.dim}
	widths := map[int]int{}
	used, biggest := 0, bsAir
	for _, st := range order {
		if n[st] == 0 {
			continue
		}
		widths[st] = max(1, int(float64(n[st])/float64(total)*float64(w)+0.5))
		used += widths[st]
		if widths[st] > widths[biggest] {
			biggest = st
		}
	}
	widths[biggest] = max(1, widths[biggest]+w-used)
	for _, st := range order {
		g := glyph[st]
		if d.p.ascii {
			g = d.p.cell[st]
		}
		l.add(style[st], strings.Repeat(g, widths[st]))
	}
}

// fleetNumbers is the fleet's own numbers: the on air share, the models on air, the mean load.
func fleetNumbers(all []boardItem) (share int, models int, load float64, hasLoad bool, loads []float64) {
	n := edgeboard.NumbersOf(boardDevs(all))
	return n.Share, n.Models, n.Load, n.HasLoad, n.Loads
}

// readout is the selected device in two rows: what it is, and what matters about it now.
func (d boardDraw) readout(b boardItem) []string {
	var a, c boardLine
	a.raw("  ")
	a.add(d.p.st[b.st], d.p.cell[b.st]+" ")
	a.add(d.p.paper.Bold(true), b.it.name)
	what := strings.ToUpper(b.kind) + " · " + boardFilterWords[b.st]
	if b.hub {
		what = "THIS MACHINE · " + boardFilterWords[b.st]
	}
	if b.st == bsNear {
		what = strings.ToUpper(b.kind) + " · nearby, not on your Edge yet"
	} else if b.seen > 0 {
		what += " · heard " + edgeAge(d.now.Sub(time.Unix(b.seen, 0))) + " ago"
	}
	a.add(d.p.muted, "  "+what)
	c.raw("    ")
	switch {
	case b.st == bsNear:
		c.add(d.p.muted, "i invite · a approve")
	case len(b.calls) > 0 && b.st != bsDark:
		call := b.calls[0]
		words := call.When
		if call.Since > 0 {
			words += " · " + edgeAge(call.Since)
		}
		c.add(d.p.live, words)
		c.add(d.p.muted, "   o opens the fleet window to ROGER it or stand by")
	default:
		if b.model != "" {
			c.add(d.p.muted, "serves ")
			c.add(d.p.dial, b.model)
		} else {
			c.add(d.p.muted, "serves no model yet")
		}
		if r := b.res; r != nil {
			if r.CPULoad1 != nil {
				c.add(d.p.muted, "   load "+strconv.FormatFloat(*r.CPULoad1, 'f', 2, 64))
			}
			if r.CPUTempC != nil {
				c.add(d.p.muted, "   "+edge.FormatValue(edge.MetricCPUTemp, *r.CPUTempC))
			}
		}
	}
	return []string{a.b.String(), c.b.String()}
}

// inspector is the selected device's pane at size L: only what the device has.
func (d boardDraw) inspector(b boardItem, w int) []string {
	var out []string
	kv := func(k string, fill func(l *boardLine)) {
		var l boardLine
		l.add(d.p.muted, pad(k, 9))
		fill(&l)
		out = append(out, l.b.String())
	}
	text := func(st lipgloss.Style, s string) func(*boardLine) {
		return func(l *boardLine) { l.add(st, edgeTrunc(s, max(4, w-9))) }
	}
	eye := map[int]string{bsTrouble: "◉◉", bsNewDark: "··", bsNear: "◌◌", bsHeard: "◉◎", bsAir: "◉◉", bsDark: "··"}[b.st]
	var head boardLine
	if !d.p.ascii {
		head.add(d.p.st[b.st], eye+"  ")
	}
	head.add(d.p.paper.Bold(true), edgeTrunc(b.it.name, w-5))
	out = append(out, head.b.String())
	kind := strings.ToUpper(b.kind)
	switch {
	case b.hub:
		kind = "THIS MACHINE · the authority"
	case b.st == bsNear:
		kind += " · nearby, not on your Edge"
	case b.it.member:
		kind += " · member"
	}
	out = append(out, d.p.muted.Render(edgeTrunc(kind, w)))
	out = append(out, d.p.dim.Render(strings.Repeat(d.p.g("─", "-"), w)))
	status := boardWords[b.st]
	if b.seen > 0 {
		status += " · heard " + edgeAge(d.now.Sub(time.Unix(b.seen, 0))) + " ago"
	}
	kv("STATUS", text(d.p.st[b.st], status))
	for _, c := range b.calls {
		words := c.When
		if c.Since > 0 {
			words += " · " + edgeAge(c.Since)
		}
		kv("ALERT", text(d.p.live, words))
	}
	if r := b.res; r != nil {
		mw := max(6, min(14, w-9-10))
		if r.CPUTempC != nil {
			kv("CPU", func(l *boardLine) {
				d.meter(l, *r.CPUTempC/100, 0.85, mw)
				l.add(d.p.ink, " "+edge.FormatValue(edge.MetricCPUTemp, *r.CPUTempC))
			})
		}
		if r.CPULoad1 != nil {
			kv("LOAD", func(l *boardLine) {
				d.meter(l, *r.CPULoad1/d.loadMax, 0, mw)
				l.add(d.p.ink, " "+strconv.FormatFloat(*r.CPULoad1, 'f', 2, 64))
			})
		}
		full := -1.0
		for _, dk := range r.Disks {
			if dk.TotalGB > 0 {
				full = math.Max(full, dk.UsedGB/dk.TotalGB)
			}
		}
		if full >= 0 {
			kv("DISK", func(l *boardLine) { d.meter(l, full, 0.9, mw); l.add(d.p.ink, " "+fmtPct(full)) })
		}
	}
	if b.st != bsNear {
		if b.model != "" {
			kv("SERVES", text(d.p.dial, b.model))
		} else {
			kv("SERVES", text(d.p.muted, "no model yet"))
		}
		if b.it.member {
			kv("PATH", text(d.p.ink, edgePathWords(d.m.edgeSelfName(), b.it)))
		}
		if b.node != nil && len(b.node.Tags) > 0 {
			kv("TAGS", text(d.p.dial, strings.Join(b.node.Tags, "  ")))
		}
		if b.node != nil {
			for i, ev := range edgeLastEvents(b.node.History, 3) {
				k := ""
				if i == 0 {
					k = "LATELY"
				}
				kv(k, text(d.p.ink, edgeAge(d.now.Sub(time.Unix(ev.At, 0)))+" ago  "+ev.What))
			}
		}
	}
	out = append(out, d.p.dim.Render(strings.Repeat(d.p.g("─", "-"), w)))
	keys := "⏎ page   n rename   f forget"
	switch {
	case b.st == bsNear:
		keys = "i invite   a approve   ⏎ page"
	case len(b.calls) > 0:
		keys = "o fleet window: ROGER, stand by   ⏎ page"
	case b.hub:
		keys = "⏎ page   s add a device"
	}
	return append(out, d.p.muted.Render(edgeTrunc(keys, w)))
}

// summary is size L's row of fleet numbers.
func (d boardDraw) summary(all []boardItem) string {
	share, models, load, hasLoad, loads := fleetNumbers(all)
	var l boardLine
	l.raw("  ")
	l.add(d.p.muted, "ON AIR ")
	l.add(d.p.eye, strconv.Itoa(share)+"%")
	l.add(d.p.muted, "   MODELS ")
	l.add(d.p.dial, strconv.Itoa(models)+" on air")
	if hasLoad {
		l.add(d.p.muted, "   LOAD ")
		if !d.p.ascii {
			l.add(d.p.dial, boardSpark(loads, d.loadMax, 10)+" ")
		}
		l.add(d.p.ink, strconv.FormatFloat(load, 'f', 2, 64))
	}
	if at := edgeboard.Hottest(boardDevs(all)); at >= 0 {
		hot := &all[at]
		st := d.p.ink
		for _, c := range hot.calls {
			if c.Metric == edge.MetricCPUTemp {
				st = d.p.live
			}
		}
		l.add(d.p.muted, "   HOTTEST ")
		l.add(st, hot.it.name+" "+edge.FormatValue(edge.MetricCPUTemp, *hot.res.CPUTempC))
	}
	return l.b.String()
}

// boardSpark is the spread of the fleet's loads, lowest to highest, as n ticks.
func boardSpark(v []float64, top float64, n int) string {
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	ticks := []rune("▁▂▃▄▅▆▇█")
	var b strings.Builder
	for i := 0; i < n && len(s) > 0; i++ {
		x := math.Max(0, math.Min(s[i*len(s)/n]/math.Max(top, 1), 1))
		b.WriteRune(ticks[int(x*float64(len(ticks)-1)+0.5)])
	}
	return b.String()
}

// loudest is the device whose unanswered call edge.SortCalls puts first, and how many others
// need the owner.
func boardLoudest(all []boardItem) (*boardItem, int) {
	at, more := edgeboard.Loudest(boardDevs(all))
	if at < 0 {
		return nil, 0
	}
	return &all[at], more
}

// edgeBoardFrame draws the board in at most h rows (0: every row).
func (m model) edgeBoardFrame(w, h int) boardFrame {
	size, sizeWords := m.boardSize(w)
	items := m.edgeNetItems()
	d := boardDraw{m: m, p: newBoardPal(), w: w, size: size, sel: edgeSelIndex(m.edge, items), now: m.edge.at}
	large := size == "l"
	all := m.boardItems()
	if m.edgeSceneMoving() {
		d.frame = m.frame
	}
	d.loadMax = edgeboard.LoadMax(boardDevs(all))
	for _, b := range all {
		if b.res != nil && b.res.CPULoad1 != nil {
			d.loadMax = math.Max(d.loadMax, *b.res.CPULoad1)
		}
	}
	shown := m.boardShown(large)
	f := boardFrame{}
	for _, b := range shown {
		f.order = append(f.order, b.idx)
	}
	var selItem *boardItem
	for i := range shown {
		if shown[i].idx == d.sel {
			selItem = &shown[i]
		}
	}
	own := func(s string) boardRow { return boardRow{text: s, group: -1} }
	if h > 0 && (h < 4 || w < 40) {
		// Too small for a board: the numbers, and the selection's name when there is a second row.
		f.mini = true
		var l boardLine
		l.raw("  ")
		l.add(d.p.paper.Bold(true), "EDGE ")
		l.add(d.p.muted, strconv.Itoa(boardDevices(all))+" ")
		d.counts(&l, boardCounts(all))
		switch {
		case selItem == nil:
			f.rows = []boardRow{own(l.b.String())}
		case h >= 2:
			f.rows = []boardRow{own(l.b.String()), own(d.readout(*selItem)[0])}
		default: // one row: the numbers, then the selection's cell and name
			l.raw("  ")
			l.add(d.p.st[selItem.st], d.p.cell[selItem.st]+" ")
			l.add(d.p.paper, selItem.it.name)
			f.rows = []boardRow{own(l.b.String())}
		}
		return f
	}
	var bar boardLine
	bar.raw("  ")
	d.bar(&bar, boardCounts(all), w-4)
	top := []boardRow{own(d.header(all, shown, sizeWords)), own(bar.b.String())}
	if len(shown) == 0 {
		on := boardDevices(all)
		f.rows = append(top, own("  "+d.p.muted.Render("nothing matches /"+m.edge.board.filter+" · "+plural(on, "device")+" are still on your Edge · esc clears")))
		return f
	}
	if !large {
		var tail []boardRow
		if selItem != nil {
			tail = append(tail, own(d.rule(w)))
			for _, r := range d.readout(*selItem) {
				tail = append(tail, own(r))
			}
		}
		if m.edgeSceneOn() && size == "m" { // size S is cells, M is sprites, L is large sprites
			room := 0
			if h > 0 {
				room = h - len(top) - len(tail)
			}
			if rows, order, ok := d.scene(shown, room, false); ok && (h <= 0 || room > 0) {
				f.order = order
				if h <= 0 || len(top)+len(rows)+len(tail) < h {
					rows = append(rows, own(d.legend()))
				}
				f.rows = append(append(top, rows...), tail...)
				return f
			}
		}
		if h <= 0 {
			rows, _, _ := d.fit(shown, 0)
			f.rows = append(append(append(top, rows...), own(d.legend())), tail...)
			return f
		}
		// The readout's second row gives way before the selection's own group is cut to a window.
		// Its first row names the selection, so it stays unless the devices would have no row.
		rows, windowed, tight := d.fit(shown, max(1, h-len(top)-len(tail)))
		if windowed && len(tail) == 3 {
			tail = tail[:2]
			rows, _, tight = d.fit(shown, max(1, h-len(top)-len(tail)))
		}
		if h-len(top)-len(tail) < 1 {
			tail = nil
			rows, _, tight = d.fit(shown, max(1, h-len(top)))
		}
		if !tight && len(top)+len(rows)+len(tail) < h {
			rows = append(rows, own(d.legend())) // the legend takes a spare row, never a device's
		}
		f.rows = append(append(top, rows...), tail...)
		return f
	}
	// Size L: the board on the left, the selection's inspector on the right.
	rw := 42
	lw := w - rw - 3
	left := d
	left.w = lw
	var lbar boardLine
	lbar.raw("  ")
	left.bar(&lbar, boardCounts(all), lw-4)
	ltop := []boardRow{own(left.header(all, shown, sizeWords)), own(lbar.b.String()), own(left.summary(all))}
	room := 0
	if h > 0 {
		room = max(1, h-len(ltop))
	}
	fitted, _, tight := left.fit(shown, room)
	if m.edgeSceneOn() {
		for _, big := range []bool{true, false} {
			if rows, order, ok := left.scene(shown, room, big); ok {
				fitted, tight, f.order = rows, false, order
				break
			}
		}
	}
	lrows := append(ltop, fitted...)
	if !tight && (h <= 0 || len(lrows) < h) {
		lrows = append(lrows, own(left.legend()))
	}
	var right []string
	if selItem != nil {
		right = d.inspector(*selItem, rw)
	}
	n := max(len(lrows), len(right))
	if h > 0 {
		n = min(n, h)
	}
	sep := d.p.dim.Render(d.p.g(" │ ", " | "))
	for i := 0; i < n; i++ {
		var l boardLine
		var r boardRow
		if i < len(lrows) {
			r = lrows[i]
			l.raw(r.text)
		} else {
			r.group = -1
		}
		l.padTo(lw)
		l.b.WriteString(sep)
		if i < len(right) {
			l.b.WriteString(right[i])
		}
		f.rows = append(f.rows, boardRow{text: l.b.String(), cells: r.cells, group: r.group})
	}
	return f
}

// boardChrome is what stands around the board in a body of h rows (0: unmeasured): the title, what
// the owner can do with the selection, and the keys, and the rows that leaves the board. What is
// not the board gives way first, until the board has six rows: the keys, the brand row, the "what
// you can do" heading, and last the buttons.
func (m model) boardChrome(w, h int) (head, who, caps, keys []string, rows int) {
	p := lookPalette(lookMono())
	head = m.edgeLookHead(p, edgeEmptyHeadline(m.edge))
	if m.edge.err != "" {
		head = append(head, "  "+p.live.Render(edgeTrunc("the Edge could not be read: "+m.edge.err, max(8, w-2))))
	}
	if m.edgeSceneOn() {
		head = append(head, m.sceneFacts(w)...)
	}
	items := m.edgeNetItems()
	m.edgeLookActions(p, w, items[edgeSelIndex(m.edge, items)], func(tag int, s string) {
		switch tag {
		case lookRow:
			who = append(who, s)
		case lookCaps:
			caps = append(caps, s)
		}
	})
	keys = []string{lookActionBar(m.boardKeys(w))}
	// What the list said under the units is still said: a device being adopted and its code, and
	// the sessions, in full where there is room and as one row each where there is not.
	var notesFull, notesFold []string
	m.edgeLookAdopting(p, func(tag int, s string) {
		switch tag {
		case lookNotesFull:
			notesFull = append(notesFull, s)
		case lookNotesFold:
			notesFold = append(notesFold, s)
		case lookRow:
			notesFull, notesFold = append(notesFull, s), append(notesFold, s)
		}
	})
	if n := len(m.edge.sessions); n > 0 {
		notesFold = append(notesFold, "  "+p.muted.Render(plural(n, "session")+" · a taller pane shows them"))
		notesFull = append(notesFull, notesFold[len(notesFold)-1])
	}
	if h <= 0 {
		return append(head, notesFull...), who, caps, keys, 0
	}
	need := max(6, len(m.edgeBoardFrame(w, 0).rows)) // what the board would take with every row
	if h-len(head)-len(notesFull)-len(who)-len(caps)-len(keys) >= need {
		head = append(head, notesFull...)
	} else {
		head = append(head, notesFold...)
	}
	room := func() int { return h - len(head) - len(who) - len(caps) - len(keys) }
	if room() < need {
		keys = nil
	}
	if room() < need && len(head) > 1 {
		head = head[1:] // the brand row
	}
	if room() < need && len(who) == 1 {
		who = nil
	}
	if size, _ := m.boardSize(w); room() < need && len(who) == 0 && size == "s" {
		caps = nil // at size S the buttons give way too: the keys they name still work
	}
	if room() < 6 && len(who) == 0 {
		caps = nil
	}
	return head, who, caps, keys, max(1, room())
}

// edgeBoardLines is the enrolled [3] EDGE as the board, in at most h rows (0: every row).
func (m model) edgeBoardLines(w, h int) []string {
	var out []string
	if h > 0 && (h < 5 || w < 40) {
		// Too small for a board: the numbers, and the selection's name when there is a second row.
		for _, r := range m.edgeBoardFrame(w, min(h, 3)).rows {
			out = append(out, r.text)
		}
	} else {
		head, who, caps, keys, rows := m.boardChrome(w, h)
		out = append(out, head...)
		for _, r := range m.edgeBoardFrame(w, rows).rows {
			out = append(out, r.text)
		}
		out = append(append(append(out, who...), caps...), keys...)
	}
	ascii := glyphs.ASCII()
	for i := range out {
		if ascii {
			out[i] = strings.ReplaceAll(out[i], "°", "")
		}
		out[i] = edgeLookClip(out[i], w)
	}
	if h > 0 && len(out) > h {
		out = out[:h]
	}
	return out
}

// boardKeys is the board's key line, the short one where the long one does not fit.
func (m model) boardKeys(w int) []look.Action {
	full := []look.Action{{Key: "←↑↓→", Label: "move"}, {Key: "/", Label: "filter"}, {Key: "< >", Label: "sort"}, {Key: "w", Label: "group"},
		{Key: "t", Label: "tint"}, {Key: "⏎", Label: "open"}, {Key: "z", Label: "size"}, {Key: "m", Label: "mini"}, {Key: "esc", Label: "back"}}
	if lipgloss.Width(lookActionBar(full)) <= w-2 {
		return full
	}
	return []look.Action{{Key: "/", Label: "filter"}, {Key: "⏎", Label: "open"}, {Key: "z", Label: "size"}, {Key: "m", Label: "mini"}}
}

// ---- the mini view ---------------------------------------------------------

// edgeMini reports whether [3] EDGE is drawing numbers only: the windowshade on a set-up machine
// with nothing open over the Edge (D3).
func (m model) edgeMini() bool {
	st := m.edge
	return m.compact && m.mode == modeEdge && m.edgeMapActive() && !st.detail && !st.netDetail && !m.own.list &&
		(st.setup == nil || !st.setup.open) && st.nearby.invite == nil && !m.edgeEmptySimple() && !m.edgePrompting()
}

// edgeMiniCounts is the fleet's counts as the windowshade's title carries them.
func (m model) edgeMiniCounts() string {
	all := m.boardItems()
	d := boardDraw{m: m, p: newBoardPal()}
	var l boardLine
	l.add(d.p.paper.Bold(true), strconv.Itoa(boardDevices(all))+" ")
	d.counts(&l, boardCounts(all))
	return l.b.String()
}

// edgeMiniLines is the mini view's rows under the title: the fleet's bar and numbers, and the
// loudest thing that needs the owner. A narrow terminal keeps the second, then neither.
func (m model) edgeMiniLines(w int) []string {
	all := m.boardItems()
	d := boardDraw{m: m, p: newBoardPal(), w: w, now: m.edge.at}
	var out []string
	if w >= 80 {
		share, models, load, hasLoad, _ := fleetNumbers(all)
		var l boardLine
		l.raw("  ")
		d.bar(&l, boardCounts(all), min(60, w-44))
		l.add(d.p.eye, " "+strconv.Itoa(share)+"% on air")
		l.add(d.p.muted, " · "+plural(models, "model"))
		if hasLoad {
			l.add(d.p.muted, " · load "+strconv.FormatFloat(load, 'f', 2, 64))
		}
		out = append(out, l.b.String())
	}
	if w >= 60 {
		var l boardLine
		l.raw("  ")
		near := boardCounts(all)[bsNear]
		if b, more := boardLoudest(all); b != nil {
			c := b.calls[0]
			words := d.p.cell[b.st] + " " + b.it.name + " " + c.When
			if c.Since > 0 {
				words += " · " + edgeAge(c.Since)
			}
			l.add(d.p.live, words)
			if more > 0 {
				l.add(d.p.muted, "   and "+strconv.Itoa(more)+" more")
			}
			if near > 0 {
				l.add(d.p.glow, "   "+d.p.cell[bsNear]+" "+strconv.Itoa(near)+" nearby waiting")
			}
		} else if near > 0 {
			l.add(d.p.glow, d.p.cell[bsNear]+" "+strconv.Itoa(near)+" nearby waiting")
		} else {
			l.add(d.p.muted, "all quiet")
		}
		out = append(out, l.b.String())
	}
	for i := range out {
		out[i] = edgeLookClip(out[i], w)
	}
	return out
}

// onEdgeMiniKey takes the keys the mini view answers: enter expands onto the loudest device, and
// a key that acts on a device says why it did nothing. Everything else is the screen's own.
func (m *model) onEdgeMiniKey(key string) bool {
	switch key {
	case "enter":
		if b, _ := boardLoudest(m.boardItems()); b != nil {
			m.edge.netSel, m.edge.netSelSet = b.idx, true
		}
		*m = m.toggleCompact()
		return true
	case "f", "n", "b", "M", "p", "g", "x", "u", "c", "y", "i", "a", "+", "tab", "up", "down", "left", "right", "j", "k", "/", "<", ">", "w", "z", "v":
		m.status = stDim.Render("m expands to pick a device")
		return true
	}
	return false
}

// ---- keys ------------------------------------------------------------------

// edgeBoardOn reports whether the board is what [3] EDGE's body is drawing right now: a set-up
// machine whose Edge is too large for the tree, with nothing open over it. A small Edge keeps its
// tree and its list, with their facts and notes.
func (m model) edgeBoardOn() bool {
	st := m.edge
	if !m.edgeMapActive() || m.compact || st.detail || st.netDetail || m.own.list || m.own.invite != nil ||
		(st.setup != nil && st.setup.open) || st.nearby.invite != nil || m.edgeEmptySimple() {
		return false
	}
	return m.edgeSceneOn() || m.edgeListNote(m.effWidth()) == edgeLargeNote
}

// boardSelect puts the selection on a device.
func (m *model) boardSelect(idx int) {
	m.edge.netSel, m.edge.netSelSet = idx, true
	m.edge.actionFocused = false
}

// boardKeepSelection moves the selection to the first drawn device when the filter hid it.
func (m *model) boardKeepSelection() {
	shown := m.boardShown(false)
	sel := edgeSelIndex(m.edge, m.edgeNetItems())
	for _, b := range shown {
		if b.idx == sel {
			return
		}
	}
	if len(shown) > 0 {
		m.boardSelect(shown[0].idx)
	}
}

// onBoardFilterKey owns every key while the filter is being typed: letters are text.
func (m *model) onBoardFilterKey(key string) {
	b := &m.edge.board
	switch key {
	case "enter":
		b.typing = false
	case "esc":
		b.typing, b.filter = false, ""
	case "backspace":
		if r := []rune(b.filter); len(r) > 0 {
			b.filter = string(r[:len(r)-1])
		}
	case "space":
		b.filter += " "
	default:
		if r := []rune(key); len(r) == 1 {
			b.filter += key
		}
	}
	m.boardKeepSelection()
}

// onBoardKey takes the board's own keys: the arrows across it, the filter, the sort, the
// grouping and the size. It reports whether the key was the board's.
func (m *model) onBoardKey(key string) bool {
	b := &m.edge.board
	switch key {
	case "/":
		b.typing = true
		return true
	case "esc":
		if b.filter == "" {
			return false
		}
		b.filter = ""
		return true
	case ">", "<":
		b.sort = edgeboard.Step(b.sort, map[string]int{">": 1, "<": -1}[key], boardSortCount)
		return true
	case "w":
		b.group = edgeboard.Step(b.group, 1, boardGroupCount)
		return true
	case "t":
		if lookMono() {
			m.status = stDim.Render("the tint is a colour: this terminal draws none")
			return true
		}
		b.tint = edgeboard.Step(b.tint, 1, boardTintCount)
		return true
	case "z":
		next := map[string]string{"": "s", "s": "m", "m": "l", "l": ""}[m.boardSizeChoice()]
		b.size, b.sizeSet = next, true
		if m.hooks.SaveEdgeBoardSize != nil {
			saved := next
			if saved == "" {
				saved = "auto"
			}
			m.hooks.SaveEdgeBoardSize(saved)
		}
		return true
	}
	if m.edge.actionFocused {
		return false // the buttons own the arrows while they hold the focus
	}
	switch key {
	case "left", "right", "home", "end":
		f := m.edgeBoardFrame(m.effWidth(), m.boardRows())
		at := f.at(edgeSelIndex(m.edge, m.edgeNetItems()))
		to := map[string]int{"left": at - 1, "right": at + 1, "home": 0, "end": len(f.order) - 1}[key]
		if at < 0 {
			to = 0
		}
		if to >= 0 && to < len(f.order) {
			m.boardSelect(f.order[to])
		}
		return true
	case "up", "k":
		m.boardMoveRow(-1)
		return true
	case "down", "j":
		m.boardMoveRow(+1)
		return true
	case "pgup", "pgdown":
		step := map[string]int{"pgup": -1, "pgdown": 1}[key]
		for i := 0; i < boardPage && m.boardMoveRow(step) && !m.edge.actionFocused; i++ {
		}
		return true
	}
	return false
}

// boardPage is how many rows PgUp and PgDn move.
const boardPage = 5

// at is where a device sits in the drawing order (-1: not drawn).
func (f boardFrame) at(idx int) int {
	for i, v := range f.order {
		if v == idx {
			return i
		}
	}
	return -1
}

// boardMoveRow moves the selection one row up or down: to the nearest device on the next row
// that has any, else a row's worth along the drawing order (a windowed wall scrolls that way),
// else, going down, onto the buttons below the board. It reports whether anything moved.
func (m *model) boardMoveRow(step int) bool {
	f := m.edgeBoardFrame(m.effWidth(), m.boardRows())
	sel := edgeSelIndex(m.edge, m.edgeNetItems())
	at := f.at(sel)
	if at < 0 {
		if len(f.order) > 0 {
			m.boardSelect(f.order[0])
		}
		return len(f.order) > 0
	}
	row, x, per := -1, 0, 1
	for i, r := range f.rows {
		for _, c := range r.cells {
			if c.idx == sel {
				row, x, per = i, c.x, len(r.cells)
			}
		}
	}
	for i := row + step; row >= 0 && i >= 0 && i < len(f.rows); i += step {
		if cells := f.rows[i].cells; len(cells) > 0 {
			best := cells[0]
			for _, c := range cells {
				if absI(c.x-x) < absI(best.x-x) {
					best = c
				}
			}
			m.boardSelect(best.idx)
			return true
		}
	}
	if to := at + step*per; to >= 0 && to < len(f.order) {
		m.boardSelect(f.order[to])
		return true
	}
	if step > 0 && len(m.edgeActions()) > 0 {
		m.edge.actionFocused, m.edge.actionSel = true, 0
		return true
	}
	return false
}

// onBoardMouse selects the device under a left click, opens it when it is already the selection,
// and moves by rows on the wheel. It reports whether the board took the event.
func (m *model) onBoardMouse(x, y int, left, wheelUp, wheelDown bool) bool {
	if !m.edgeBoardOn() || m.edge.board.typing {
		return false
	}
	switch {
	case wheelUp:
		m.boardMoveRow(-1)
		return true
	case wheelDown:
		m.boardMoveRow(+1)
		return true
	case !left:
		return false
	}
	chrome, at, w := m.viewChrome()
	if at < 0 {
		return false
	}
	head, _, _, _, rows := m.boardChrome(w, edgeRowsLeft(m.height, chrome))
	row := y - strings.Count(chrome[:at], "\n") - len(head)
	f := m.edgeBoardFrame(w, rows)
	if row < 0 || row >= len(f.rows) {
		return false
	}
	// The device whose cell or name the click is on: the last one starting at or before it.
	hit := -1
	for _, c := range f.rows[row].cells {
		if c.x <= x+1 {
			hit = c.idx
		}
	}
	if hit < 0 {
		return false
	}
	if hit == edgeSelIndex(m.edge, m.edgeNetItems()) && m.edge.netSelSet {
		m.edge.netDetail = true // a second click opens the device
		return true
	}
	m.boardSelect(hit)
	return true
}

// boardRows is the rows the board itself has in this frame.
func (m model) boardRows() int {
	_, _, _, _, rows := m.boardChrome(m.effWidth(), m.edgeBodyRows())
	return rows
}

// edgePrompting reports whether a prompt that owns the keys is open on [3] EDGE: the mini view
// never hides one.
func (m model) edgePrompting() bool {
	st := m.edge
	return st.renaming || st.binding || st.forgetID != "" || st.actuateID != "" || st.serveModel.open || st.join.open
}

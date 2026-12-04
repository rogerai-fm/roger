package tui

// edge_scene.go is THE SCENE (features/edge/board.feature section 15): a small Edge drawn as
// ASCII art. Every device is a sprite of its kind, in its state's colour, standing on a wire
// from this machine's mast: a machine, a board, a phone, a roger at its desk. It is the board
// zoomed in. The same header, bar, filter, sort, tint, mouse and keys apply, and the moment the
// sprites no longer fit the rows it is given, the board draws its cells and chips instead.

import (
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"rogerai.fm/roger/v7/internal/edgescene"
)

const (
	sceneTileW    = 19 // a sprite's tile: the art, the name, two rows of words (odd, so the drop sits over the art)
	sceneBigTileW = 23 // the large sprite's tile
)

// spriteOf is a device's art as it is now, from the one definition both surfaces draw from
// (internal/edgescene).
func (d boardDraw) spriteOf(b boardItem, big bool) []string {
	return edgescene.Sprite(edgescene.Kind(b.hub, b.roger, b.it.agent, b.kind), edgescene.State(b.st),
		edgescene.Opts{Big: big, ASCII: d.p.ascii, Pulse: d.m.edgeAnyPulse(), Frame: d.frame, Seed: b.idx})
}

// edgeSceneMoving reports whether the scene is animating: a small Edge drawn as sprites, outside
// the windowshade and reduced motion. A large Edge's board, the mini view and the classic map
// stay as still as the rest of the app.
func (m model) edgeSceneMoving() bool {
	if quiet || m.compact || m.mode != modeEdge || !m.edgeSceneOn() || !m.edgeBoardOn() {
		return false
	}
	if m.edgeListNote(m.effWidth()) == edgeLargeNote {
		return false
	}
	size, _ := m.boardSize(m.effWidth())
	return size != "s"
}

// edgeAnyPulse reports whether a member's heartbeat is being shown right now.
func (m model) edgeAnyPulse() bool { return len(m.edge.pulses) > 0 }

// sceneWords is a tile's two rows of words: its state, and what it does.
func (d boardDraw) sceneWords(b boardItem) (string, lipgloss.Style, string) {
	state := d.p.cell[b.st] + " " + boardFilterWords[b.st]
	switch {
	case b.hub:
		state = d.p.cell[b.st] + " you are here"
	case b.st == bsTrouble:
		state = d.p.cell[b.st] + " " + d.why(b)
	case (b.st == bsDark || b.st == bsNewDark) && b.seen > 0:
		state += " " + edgeAge(d.now.Sub(time.Unix(b.seen, 0)))
	case b.st == bsNear:
		state = d.p.cell[b.st] + " nearby"
	}
	does := b.kind
	switch n := len(b.it.bands); {
	case b.model != "" && n > 1:
		does = strconv.Itoa(n) + " models"
	case b.model != "":
		does = b.model
	case n > 0:
		does = plural(n, "model")
	case b.hub:
		does = "the authority"
	case b.roger && b.it.agent:
		does = "agent"
	}
	return state, d.p.st[b.st], does
}

// scene draws the shown devices as sprites on a wire, with the order it drew them in, or reports
// that they do not fit room rows (0: any) at this width.
func (d boardDraw) scene(shown []boardItem, room int, big bool) ([]boardRow, []int, bool) {
	tileW, artH := sceneTileW, 3
	if big {
		tileW, artH = sceneBigTileW, 5
	}
	tileH := artH + 4
	per := (d.w - 4) / tileW
	if per < 1 || len(shown) == 0 {
		return nil, nil, false
	}
	// This machine first, then its rogers, then the rest in the order the board has them.
	items := make([]boardItem, 0, len(shown))
	for _, pick := range []func(boardItem) bool{
		func(b boardItem) bool { return b.hub },
		func(b boardItem) bool { return b.roger },
		func(b boardItem) bool { return !b.hub && !b.roger },
	} {
		for _, b := range shown {
			if pick(b) {
				items = append(items, b)
			}
		}
	}
	bands := (len(items) + per - 1) / per
	if room > 0 && bands*tileH > room {
		return nil, nil, false
	}
	center := func(s string, w int) string {
		n := lipgloss.Width(s)
		if n >= w {
			return edgeTrunc(s, w)
		}
		left := (w - n) / 2
		return strings.Repeat(" ", left) + s + strings.Repeat(" ", w-n-left)
	}
	var rows []boardRow
	for at := 0; at < len(items); at += per {
		band := items[at:min(at+per, len(items))]
		lines := make([]boardLine, tileH)
		for i := range lines {
			lines[i].raw("  ")
		}
		for k, b := range band {
			sel := b.idx == d.sel
			body := d.cellStyle(b)
			// The wire: this machine's mast feeds it, and each device hangs from it by a drop that
			// is solid when it is heard and broken when it is not.
			wire, drop := d.p.g("═", "="), d.p.g("╤", "+")
			if b.st == bsDark || b.st == bsNewDark || b.st == bsNear {
				drop = d.p.g("┊", ":")
			}
			half := tileW / 2
			for c := 0; c < tileW; c++ {
				glyph, st := wire, d.p.dim
				switch {
				case c == half:
					glyph, st = drop, body
				case at == 0 && k == 0 && c < half, k == len(band)-1 && at+per >= len(items) && c > half:
					glyph = " " // the wire starts at the mast and ends at the last device
				case d.frame > 0 && (at+k)*tileW+c == half+d.frame%(len(items)*tileW-half):
					glyph, st = d.p.g("●", "o"), d.p.eye // a signal running down the wire
				}
				lines[0].add(st, glyph)
			}
			art := d.spriteOf(b, big)
			for i := 0; i < artH; i++ {
				lines[1+i].add(body, center(art[i], tileW))
			}
			nameAt := artH + 1
			// The name is the cell the arrows and the mouse land on.
			name := edgeTrunc(b.it.name, tileW-4)
			pad := (tileW - lipgloss.Width(name) - 2) / 2
			nl := &lines[nameAt]
			nl.raw(strings.Repeat(" ", pad))
			nl.cells = append(nl.cells, boardCell{x: nl.w, idx: b.idx})
			switch {
			case sel && d.p.mono:
				nl.add(d.p.paper, ">"+name+"<")
			case sel:
				nl.add(d.p.paper.Reverse(true), " "+name+" ")
			default:
				nl.add(d.p.paper.Bold(true), " "+name+" ")
			}
			nl.padTo(2 + (k+1)*tileW)
			state, st, does := d.sceneWords(b)
			lines[nameAt+1].add(st, center(edgeTrunc(state, tileW-2), tileW))
			lines[nameAt+2].add(d.p.muted, center(edgeTrunc(does, tileW-2), tileW))
		}
		for i := range lines {
			rows = append(rows, lines[i].row(0))
		}
	}
	order := make([]int, len(items))
	for i, b := range items {
		order[i] = b.idx
	}
	return rows, order, true
}

// sceneFacts is what a small Edge's screen still says above its scene: how the next device joins
// and what discovery is doing.
func (m model) sceneFacts(w int) []string {
	st := m.edge.status
	if st == nil {
		return nil
	}
	p := lookPalette(lookMono())
	var out []string
	if st.AuthorityHere && st.AuthorityAddr != "" {
		out = append(out, "  "+p.muted.Render(pad("JOIN HERE", edgeFactW))+p.ink.Render(edgeTrunc(st.AuthorityAddr, max(8, w-2-edgeFactW))))
	}
	out = append(out, "  "+p.muted.Render(pad("DISCOVERY", edgeFactW))+p.ink.Render(edgeTrunc(st.DiscoveryLine(m.edge.at), max(8, w-2-edgeFactW))))
	return out
}

// edgeSceneOn reports whether a small Edge is drawn as the scene: the host asked for it and the
// owner has not switched back to the classic map (v).
func (m model) edgeSceneOn() bool { return m.hooks.EdgeScene && !m.edge.board.classic }

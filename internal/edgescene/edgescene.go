// Package edgescene is the ONE definition of how a device on an Edge is shown: its state, the
// shape and word that state has, and the ASCII-art sprite of its kind. The terminal's [3] EDGE
// (internal/tui) and the web console's EDGE tab (internal/webui) both draw from it, so a state or
// a kind added here reaches both, and a test in each fails until that surface draws it
// (features/edge/board.feature sections 15-17).
package edgescene

import (
	"strings"
	"time"

	"rogerai.fm/roger/v7/internal/edge"
	"rogerai.fm/roger/v7/internal/store"
)

// State is what a device is doing, in status order: the default sort and the fold priority.
type State int

const (
	Trouble State = iota // a rule is firing on a device that is heard
	NewDark              // the offline rule is firing, unanswered, on a device dark within the day
	Near                 // discovered on this network, not on the Edge yet
	Heard                // heard, not on air
	Air                  // on air
	Dark                 // dark, and answered, on stand by, stale, or dark for more than a day
	Count
)

// Names are the states as identifiers (JSON, CSS classes); Words as an owner reads them.
var (
	Names = [Count]string{"trouble", "newdark", "near", "heard", "air", "dark"}
	Words = [Count]string{"trouble", "newly dark", "nearby", "heard", "on air", "dark"}
	cells = [Count]string{"▲", "○", "◌", "◐", "●", "○"}
	plain = [Count]string{"!", "x", "?", "o", "#", "."}
)

// Cell is a state's one-character shape. Without Unicode it is a plain character; without
// colour, newly dark is told from dark by its own shape.
func (s State) Cell(ascii, mono bool) string {
	switch {
	case ascii:
		return plain[s]
	case mono && s == NewDark:
		return "⊗"
	}
	return cells[s]
}

// Quiet reports whether a standing call has been answered, shelved, or left so long it is stale.
func Quiet(c edge.TroubleCall) bool { return c.Acked || c.Shelved || c.Stale }

// In is what Classify needs to know about one device.
type In struct {
	Nearby bool // discovered, not on the Edge
	Dark   bool // not heard within the liveness window
	Roger  bool // a roger running on this machine, not a device
	Member bool // another machine on this Edge (its Node says whether it can be controlled)
	Calls  []edge.TroubleCall
	Node   *store.EdgeNode
	Now    time.Time
}

// Classify is a device's state.
func Classify(in In) State {
	seen := int64(0)
	if in.Node != nil {
		seen = in.Node.LastSeen
	}
	unanswered := false
	for _, c := range in.Calls {
		// Newly dark is the OFFLINE rule unanswered (a call with no metric is the wording-only
		// fallback, where the rule cannot be told).
		unanswered = unanswered || (!Quiet(c) && (c.Metric == edge.MetricOffline || c.Metric == ""))
	}
	switch {
	case in.Nearby:
		return Near
	case in.Roger && in.Dark:
		return Dark // a stopped agent: nobody is paged for it
	case in.Dark && unanswered && seen > 0 && in.Now.Sub(time.Unix(seen, 0)) <= edge.StaleAfter:
		return NewDark // dark within the day: a device dark longer than that is not news
	case in.Dark:
		return Dark
	case len(in.Calls) > 0:
		return Trouble
	case in.Member && in.Node != nil:
		if word, _ := edge.UnitWord(*in.Node, 0, in.Now); word != edge.WordOnAir {
			return Heard
		}
	}
	return Air
}

// The sprite kinds. Kinds lists them all, for the surfaces' own completeness tests.
var Kinds = []string{"mast", "machine", "board", "phone", "roger", "agent", "device"}

// Kind is the sprite a device wears: this machine is the mast, a roger its operator (an agent
// has its own eyes), and a device its kind word's sprite.
func Kind(hub, roger, agent bool, kindWord string) string {
	switch {
	case hub:
		return "mast"
	case roger && agent:
		return "agent"
	case roger:
		return "roger"
	}
	if _, ok := small[kindWord]; ok {
		return kindWord
	}
	return "device"
}

// small is a kind's sprite, three rows of nine cells, and its plain stand-in.
var small = map[string][2][3]string{
	"mast":    {{"  ((•))  ", "   ╱│╲   ", " ▟█████▙ "}, {"  ((*))  ", "   /|\\   ", " [=====] "}},
	"machine": {{" ┌─────┐ ", " │▪▪ ══│ ", " └┬───┬┘ "}, {" +-----+ ", " |:: ==| ", " +-----+ "}},
	"board":   {{" ╒╤╤╤╤╤╕ ", " │ ▣ ░ │ ", " ╘╧╧╧╧╧╛ "}, {" .|||||. ", " | # . | ", " '|||||' "}},
	"phone":   {{"  ╭───╮  ", "  │ ▪ │  ", "  ╰─○─╯  "}, {"  .---.  ", "  | . |  ", "  '-o-'  "}},
	"roger":   {{"   ▁▁▁   ", "  [•_•]  ", "  /███\\  "}, {"   ___   ", "  [o_o]  ", "  /###\\  "}},
	"agent":   {{"   ▁▁▁   ", "  [◆_◆]  ", "  /███\\  "}, {"   ___   ", "  [*_*]  ", "  /###\\  "}},
	"device":  {{"  ┌───┐  ", "  │ ? │  ", "  └───┘  "}, {"  +---+  ", "  | ? |  ", "  +---+  "}},
}

// big is the same sprites drawn large: five rows of thirteen cells.
var big = map[string][5]string{
	"mast":    {"   (( • ))   ", "      │      ", "     ╱│╲     ", "    ╱ │ ╲    ", "  ▟███████▙  "},
	"machine": {" ┌─────────┐ ", " │ ▪▪▪  ══ │ ", " │ ░░░░░░░ │ ", " └──┬───┬──┘ ", "   ═╧═══╧═   "},
	"board":   {"  ╒╤╤╤╤╤╤╤╕  ", "  ╞ ▣▣ ░░ ╡  ", "  ╞ ▪▪ ══ ╡  ", "  ╞ ░░ ▪▪ ╡  ", "  ╘╧╧╧╧╧╧╧╛  "},
	"phone":   {"   ╭─────╮   ", "   │ ▪▪▪ │   ", "   │ ▪▪▪ │   ", "   │     │   ", "   ╰──○──╯   "},
	"roger":   {"    ▁▁▁▁▁    ", "   ▕ • • ▏   ", "   ▕  ▂  ▏   ", "   ╱█████╲   ", "  ▔▔▔▔▔▔▔▔▔  "},
	"agent":   {"    ▁▁▁▁▁    ", "   ▕ ◆ ◆ ▏   ", "   ▕  ▂  ▏   ", "   ╱█████╲   ", "  ▔▔▔▔▔▔▔▔▔  "},
	"device":  {"   ┌─────┐   ", "   │     │   ", "   │  ?  │   ", "   │     │   ", "   └─────┘   "},
}

// Beat is how many frames one step of the scene's slow motion lasts.
const Beat = 4

// Opts is how a sprite is drawn right now.
type Opts struct {
	Big   bool // five rows, not three
	ASCII bool // no Unicode
	Pulse bool // a member's heartbeat just arrived (the mast rings wider)
	Frame int  // the animation clock; 0 draws the still sprite
	Seed  int  // sets a sprite's own beat apart from its neighbours'
}

// badge writes a mark at the right end of an art row, over its blank cells.
func badge(row, mark string) string {
	r, m := []rune(row), []rune(mark)
	for i := range m {
		if at := len(r) - len(m) + i; at >= 0 && r[at] == ' ' {
			r[at] = m[i]
		}
	}
	return string(r)
}

// Sprite is a kind's art in a state: a dark device's lamps and screen go out and its eyes close,
// a nearby one is an outline with a question in it, and while the clock runs the mast rings, a
// roger blinks, trouble flashes its mark and the dark sleep.
func Sprite(kind string, st State, o Opts) []string {
	if _, ok := small[kind]; !ok {
		kind = "device"
	}
	if o.Big && o.ASCII { // the plain set has one size: the small sprite between blank rows
		o.Big = false
		s := Sprite(kind, st, o)
		return []string{"", s[0], s[1], s[2], ""}
	}
	set := small[kind]
	art := set[0][:]
	if o.ASCII {
		art = set[1][:]
	}
	if o.Big {
		b := big[kind]
		art = b[:]
	}
	art = append([]string(nil), art...)
	dot := "•"
	if o.ASCII {
		dot = "*"
	}
	blink := o.Frame > 0 && (o.Frame+o.Seed*7)%29 == 0
	switch {
	case kind == "mast" && o.Pulse && o.Big:
		art[0] = "  ((( " + dot + " )))  "
	case kind == "mast" && o.Pulse:
		art[0] = " (((" + dot + "))) "
	case kind == "mast" && o.Big:
		art[0] = []string{"   (( " + dot + " ))   ", "  ( ( " + dot + " ) )  ", " (  ( " + dot + " )  ) "}[o.Frame/Beat%3]
	case kind == "mast":
		art[0] = []string{"  ((" + dot + "))  ", " ( (" + dot + ") ) ", "(  (" + dot + ")  )"}[o.Frame/Beat%3]
	case st == Air && (kind == "roger" || kind == "agent") && blink:
		art[1] = strings.NewReplacer("•", "-", "◆", "-", "o_o", "-_-", "*_*", "-_-").Replace(art[1])
	case st == Trouble && o.Frame > 0 && o.Frame/Beat%2 == 1:
		art[0] = badge(art[0], "!")
	case (st == Dark || st == NewDark) && kind != "roger" && kind != "agent" && o.Frame > 0:
		art[0] = badge(art[0], []string{"", "z", "zZ"}[(o.Frame/(Beat*2)+o.Seed)%3])
	}
	if st != Dark && st != NewDark && st != Near {
		return art
	}
	eyes, mark := "x", " "
	if st == Near {
		eyes, mark = " ", "?"
	}
	if !o.Big {
		art[1] = strings.NewReplacer("•_•", eyes+"_"+eyes, "◆_◆", eyes+"_"+eyes, "o_o", eyes+"_"+eyes, "*_*", eyes+"_"+eyes,
			"▪▪ ══", "  "+mark+"  ", ":: ==", "  "+mark+"  ", "▣ ░", " "+mark+" ", "# .", " "+mark+" ", " ▪ ", " "+mark+" ", " . ", " "+mark+" ").Replace(art[1])
		return art
	}
	off := strings.NewReplacer("▪", " ", "▣", " ", "░", " ", "═", " ", "▂", " ", "•", eyes, "◆", eyes)
	for i := 1; i < 4; i++ {
		art[i] = off.Replace(art[i])
	}
	if st == Near {
		r := []rune(art[2])
		r[len(r)/2] = '?'
		art[2] = string(r)
	}
	return art
}

package edgescene

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"rogerai.fm/roger/v7/internal/edge"
	"rogerai.fm/roger/v7/internal/store"
)

func TestClassify(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	node := func(ago time.Duration, controllable bool) *store.EdgeNode {
		n := &store.EdgeNode{ID: "n", Presence: "VERIFIED", LastSeen: now.Add(-ago).Unix()}
		if controllable {
			n.Transports = []store.EdgeTransport{{Kind: "lan", Addr: "10.0.0.2:1", Fingerprint: "ab"}}
		}
		return n
	}
	offline := edge.TroubleCall{Metric: edge.MetricOffline, When: "offline > 5"}
	temp := edge.TroubleCall{Metric: edge.MetricCPUTemp, When: "cpu_temp > 85", Value: 91}
	answered, shelved, stale := offline, offline, offline
	answered.Acked, shelved.Shelved, stale.Stale = true, true, true
	cases := []struct {
		name string
		in   In
		want State
	}{
		{"nearby wins over everything", In{Nearby: true, Dark: true, Calls: []edge.TroubleCall{temp}}, Near},
		{"this machine, nothing firing", In{}, Air},
		{"this machine, a rule firing", In{Calls: []edge.TroubleCall{temp}}, Trouble},
		{"a member that can be controlled", In{Member: true, Node: node(3*time.Second, true)}, Air},
		{"a member only heard", In{Member: true, Node: node(20*time.Second, false)}, Heard},
		{"a member with a rule firing", In{Member: true, Node: node(3*time.Second, true), Calls: []edge.TroubleCall{temp}}, Trouble},
		{"dark with nothing firing", In{Member: true, Dark: true, Node: node(time.Hour, true)}, Dark},
		{"dark, offline unanswered, within the day", In{Member: true, Dark: true, Node: node(9*time.Minute, true), Calls: []edge.TroubleCall{offline}}, NewDark},
		{"dark, offline unanswered, exactly a day", In{Member: true, Dark: true, Node: node(edge.StaleAfter, true), Calls: []edge.TroubleCall{offline}}, NewDark},
		{"dark, offline unanswered, past the day", In{Member: true, Dark: true, Node: node(edge.StaleAfter+time.Second, true), Calls: []edge.TroubleCall{offline}}, Dark},
		{"dark, offline ROGERed", In{Member: true, Dark: true, Node: node(9*time.Minute, true), Calls: []edge.TroubleCall{answered}}, Dark},
		{"dark, offline on stand by", In{Member: true, Dark: true, Node: node(9*time.Minute, true), Calls: []edge.TroubleCall{shelved}}, Dark},
		{"dark, offline stale", In{Member: true, Dark: true, Node: node(9*time.Minute, true), Calls: []edge.TroubleCall{stale}}, Dark},
		{"dark, only a temperature call", In{Member: true, Dark: true, Node: node(9*time.Minute, true), Calls: []edge.TroubleCall{temp}}, Dark},
		{"dark, a wording-only call (no metric known)", In{Member: true, Dark: true, Node: node(9*time.Minute, true), Calls: []edge.TroubleCall{{When: "offline > 5"}}}, NewDark},
		{"dark, never seen", In{Member: true, Dark: true, Node: &store.EdgeNode{}, Calls: []edge.TroubleCall{offline}}, Dark},
		{"dark with no record", In{Dark: true, Calls: []edge.TroubleCall{offline}}, Dark},
		{"a roger here", In{Roger: true}, Air},
		{"a stopped roger is never news", In{Roger: true, Dark: true, Calls: []edge.TroubleCall{offline}}, Dark},
	}
	for _, c := range cases {
		c.in.Now = now
		require.Equal(t, c.want, Classify(c.in), c.name)
	}
}

func TestCellsNamesAndWords(t *testing.T) {
	seen := map[string]bool{}
	for st := State(0); st < Count; st++ {
		require.NotEmpty(t, Names[st])
		require.NotEmpty(t, Words[st])
		require.False(t, seen[Names[st]], "a state name is used twice: %s", Names[st])
		seen[Names[st]] = true
		require.Equal(t, 1, utf8.RuneCountInString(st.Cell(false, false)))
		require.Len(t, st.Cell(true, false), 1, "the plain cell is one ASCII character")
		require.Less(t, st.Cell(true, true)[0], byte(128))
	}
	// Colour tells newly dark from dark; without it the shape does, and without Unicode the character.
	require.Equal(t, NewDark.Cell(false, false), Dark.Cell(false, false))
	require.NotEqual(t, NewDark.Cell(false, true), Dark.Cell(false, true))
	require.NotEqual(t, NewDark.Cell(true, false), Dark.Cell(true, false))
}

func TestKind(t *testing.T) {
	cases := []struct {
		hub, roger, agent bool
		word, want        string
	}{
		{true, false, false, "machine", "mast"},
		{true, true, true, "board", "mast"},
		{false, true, false, "roger", "roger"},
		{false, true, true, "roger", "agent"},
		{false, false, false, "machine", "machine"},
		{false, false, false, "board", "board"},
		{false, false, false, "phone", "phone"},
		{false, false, false, "device", "device"},
		{false, false, false, "", "device"},
		{false, false, false, "toaster", "device"},
	}
	for _, c := range cases {
		require.Equal(t, c.want, Kind(c.hub, c.roger, c.agent, c.word))
	}
	for _, k := range Kinds {
		require.Contains(t, small, k)
		require.Contains(t, big, k)
	}
	require.Len(t, Kinds, len(small), "every sprite kind is listed for the surfaces' own tests")
}

// Every kind in every state draws a rectangle: the same rows, each the same width, at both sizes,
// with and without Unicode, on every frame of the clock.
func TestSpritesAreRectangles(t *testing.T) {
	for _, kind := range append([]string{"no such kind"}, Kinds...) {
		for st := State(0); st < Count; st++ {
			for _, o := range []Opts{{}, {Big: true}, {ASCII: true}, {Big: true, ASCII: true}, {Pulse: true}, {Big: true, Pulse: true}} {
				for frame := 0; frame < 64; frame++ {
					o.Frame, o.Seed = frame, 3
					art := Sprite(kind, st, o)
					rows, width := 3, 9
					if o.Big {
						rows, width = 5, 13
					}
					require.Len(t, art, rows, "%s %s %+v", kind, Names[st], o)
					for i, row := range art {
						if o.Big && o.ASCII && (i == 0 || i == 4) {
							require.Empty(t, row) // the plain set has one size: blank rows above and below
							continue
						}
						if o.Big && o.ASCII {
							width = 9
						}
						require.Equal(t, width, utf8.RuneCountInString(row), "%s %s %+v row %d %q", kind, Names[st], o, i, row)
						if o.ASCII {
							require.Equal(t, len(row), utf8.RuneCountInString(row), "a plain sprite holds a non-ASCII character: %q", row)
						}
					}
				}
			}
		}
	}
}

func TestSpriteStates(t *testing.T) {
	join := func(a []string) string { return strings.Join(a, "\n") }
	// Still (frame 0), a sprite is its kind's art and nothing else.
	require.Equal(t, []string{" ┌─────┐ ", " │▪▪ ══│ ", " └┬───┬┘ "}, Sprite("machine", Air, Opts{}))
	require.Equal(t, join(Sprite("machine", Air, Opts{})), join(Sprite("machine", Heard, Opts{})))
	require.Equal(t, join(Sprite("machine", Air, Opts{})), join(Sprite("machine", Trouble, Opts{})))
	// Dark: the lamps and the screen go out, a roger's eyes close.
	require.Equal(t, " │     │ ", Sprite("machine", Dark, Opts{})[1])
	require.Equal(t, " │     │ ", Sprite("machine", NewDark, Opts{})[1])
	require.Equal(t, "  [x_x]  ", Sprite("roger", Dark, Opts{})[1])
	require.Equal(t, "  [x_x]  ", Sprite("agent", Dark, Opts{})[1])
	require.Equal(t, "  [x_x]  ", Sprite("roger", Dark, Opts{ASCII: true})[1])
	require.NotContains(t, join(Sprite("board", Dark, Opts{Big: true})), "▣")
	require.Contains(t, join(Sprite("roger", Dark, Opts{Big: true})), "x x")
	// Nearby: an outline with a question in it.
	require.Contains(t, Sprite("board", Near, Opts{})[1], "?")
	require.Contains(t, Sprite("phone", Near, Opts{Big: true})[2], "?")
	require.NotContains(t, join(Sprite("machine", Near, Opts{Big: true})), "▪")
	// An unknown kind is the plain device.
	require.Equal(t, Sprite("device", Air, Opts{}), Sprite("toaster", Air, Opts{}))
	// The caller's art is never changed under it.
	a := Sprite("mast", Air, Opts{Frame: Beat})
	a[0] = "scribble"
	require.NotEqual(t, "scribble", Sprite("mast", Air, Opts{Frame: Beat})[0])
}

func TestSpriteMotion(t *testing.T) {
	// The mast rings through three shapes, and wider still on a heartbeat.
	for _, big := range []bool{false, true} {
		rings := map[string]bool{}
		for f := 0; f < 3*Beat; f++ {
			rings[Sprite("mast", Air, Opts{Big: big, Frame: f})[0]] = true
		}
		require.Len(t, rings, 3)
		pulse := Sprite("mast", Air, Opts{Big: big, Pulse: true, Frame: 5})[0]
		require.False(t, rings[pulse])
		require.Contains(t, pulse, "(((")
	}
	// A roger on air blinks now and then; a dark one does not, and nothing blinks at frame 0.
	blinks := 0
	for f := 0; f < 120; f++ {
		if strings.Contains(Sprite("roger", Air, Opts{Frame: f})[1], "-_-") {
			blinks++
		}
		require.NotContains(t, Sprite("roger", Dark, Opts{Frame: f})[1], "-_-")
	}
	require.Greater(t, blinks, 0)
	require.Less(t, blinks, 12)
	// Trouble flashes its mark; the dark sleep; a roger never snores.
	marks, sleeps := map[bool]int{}, map[string]int{}
	for f := 1; f <= 48; f++ {
		marks[strings.Contains(Sprite("board", Trouble, Opts{Frame: f})[0], "!")]++
		row := Sprite("machine", Dark, Opts{Frame: f})[0]
		sleeps[row[strings.LastIndex(row, " ")+1:]]++
		require.NotContains(t, Sprite("roger", Dark, Opts{Frame: f})[0], "z")
	}
	require.Greater(t, marks[true], 0)
	require.Greater(t, marks[false], 0)
	require.GreaterOrEqual(t, len(sleeps), 2)
	require.NotContains(t, Sprite("board", Trouble, Opts{})[0], "!")
	require.NotContains(t, Sprite("machine", Dark, Opts{})[0], "z")
}

func TestQuiet(t *testing.T) {
	require.False(t, Quiet(edge.TroubleCall{}))
	require.True(t, Quiet(edge.TroubleCall{Acked: true}))
	require.True(t, Quiet(edge.TroubleCall{Shelved: true}))
	require.True(t, Quiet(edge.TroubleCall{Stale: true}))
}

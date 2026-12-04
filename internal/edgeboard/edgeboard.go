// Package edgeboard is the ONE definition of how a large Edge is arranged as the board: which
// devices a filter matches, each sort's order and tie-break, the groups and their order, the
// counts, when the board is drawn at all, and which devices need the owner. The terminal's
// [3] EDGE (internal/tui) and the web console's EDGE tab (internal/webui) both arrange from it,
// so the two cannot disagree (features/edge/board.feature, features/edge/console_board.feature).
// It draws nothing: a surface lays out what this returns.
package edgeboard

import (
	"errors"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"rogerai.fm/roger/v7/internal/edge"
	"rogerai.fm/roger/v7/internal/edgescene"
	"rogerai.fm/roger/v7/internal/store"
)

// MaxGraph is the most devices an Edge is drawn as a tree or a scene. One more and it is the board.
const MaxGraph = 24

// Large reports whether an Edge is drawn as the board: its members, the devices nearby and this
// machine are more than MaxGraph.
func Large(members, nearby int) bool { return members+nearby+1 > MaxGraph }

// Sort is the order inside a group.
type Sort int

const (
	SortStatus Sort = iota
	SortName
	SortKind
	SortSeen
	SortCount
)

// Group is how the board is split.
type Group int

const (
	GroupStatus Group = iota
	GroupKind
	GroupTag
	GroupNone
	GroupCount
)

// Tint is what a cell's colour says. Its shape is always its state.
type Tint int

const (
	TintState Tint = iota
	TintHeat
	TintLoad
	TintCount
)

// The words an owner reads and a request carries, in stepping order.
var (
	SortWords  = [SortCount]string{"status", "name", "kind", "last seen"}
	GroupWords = [GroupCount]string{"status", "kind", "tag", "none"}
	TintWords  = [TintCount]string{"state", "heat", "load"}
	Sizes      = []string{"s", "m", "l"}
	// StateWords head a status group.
	StateWords = [edgescene.Count]string{"TROUBLE", "NEWLY DARK", "NEARBY", "HEARD", "ON AIR", "DARK"}
)

// The group words that are not a state, a kind or a tag.
const (
	WordNeedsYou = "NEEDS YOU"
	WordRogers   = "ROGERS HERE"
	WordUntagged = "UNTAGGED"
)

// MaxFilter is the longest filter, in characters.
const MaxFilter = 200

// oneOf says a list as an owner reads it: "status, name, kind or last seen".
func oneOf(words []string) string {
	return strings.Join(words[:len(words)-1], ", ") + " or " + words[len(words)-1]
}

// parse finds a word on a list. The empty word is the first, the default.
func parse(words []string, s, what string) (int, error) {
	if s == "" {
		return 0, nil
	}
	for i, w := range words {
		if w == s {
			return i, nil
		}
	}
	return 0, errors.New("the " + what + " is one of " + oneOf(words))
}

func ParseSort(s string) (Sort, error) {
	i, err := parse(SortWords[:], s, "sort")
	return Sort(i), err
}

func ParseGroup(s string) (Group, error) {
	i, err := parse(GroupWords[:], s, "grouping")
	return Group(i), err
}

func ParseTint(s string) (Tint, error) {
	i, err := parse(TintWords[:], s, "tint")
	return Tint(i), err
}

// CheckSize refuses a size that is not one of the three.
func CheckSize(s string) error {
	for _, ok := range Sizes {
		if s == ok {
			return nil
		}
	}
	return errors.New("the size is one of " + oneOf(Sizes))
}

// ErrAuto refuses an "auto" mark that is not the one a surface sends.
var ErrAuto = errors.New("auto is 1 or absent")

// CheckFilter refuses a filter that is too long.
func CheckFilter(s string) error {
	if utf8.RuneCountInString(s) > MaxFilter {
		return errors.New("the filter is at most 200 characters")
	}
	return nil
}

// Step walks a sort, a grouping or a tint by one, either way, and wraps.
func Step[T ~int](v T, by int, count T) T {
	return T(((int(v)+by)%int(count) + int(count)) % int(count))
}

// Device is one device as the board sees it.
type Device struct {
	ID    string
	Name  string
	Kind  string // machine, board, phone, device, roger
	State edgescene.State
	Hub   bool // this machine
	Roger bool // a roger running on this machine: drawn in a group of its own, never counted as a device
	Tags  []string
	Model string            // what it serves
	Seen  int64             // when it was last heard, unix seconds
	Temp  *float64          // CPU temperature, °C (nil: no reading)
	Load  *float64          // one-minute load (nil: no reading)
	Call  *edge.TroubleCall // its first standing call
}

// KindRank orders the kinds: this machine, machines, boards, phones, devices, then the rogers.
func (d Device) KindRank() int {
	if d.Hub {
		return 0
	}
	switch d.Kind {
	case "machine":
		return 1
	case "board":
		return 2
	case "phone":
		return 3
	case "device":
		return 4
	}
	return 5
}

// Tag is the tag a device is grouped under: its first.
func (d Device) Tag() string {
	if len(d.Tags) > 0 {
		return d.Tags[0]
	}
	return ""
}

// NeedsYou reports whether the owner is being called for this device.
func (d Device) NeedsYou() bool { return d.State == edgescene.Trouble || d.State == edgescene.NewDark }

// Matches reports whether every word of the filter matches the device: its name, kind, state,
// tags or the model it serves. "tag:x" matches a tag exactly. A word is text, never a pattern.
func (d Device) Matches(filter string) bool {
	hay := strings.ToLower(d.Name + "\n" + d.Kind + "\n" + edgescene.Words[d.State] + "\n" + d.Model)
	for _, t := range d.Tags {
		hay += "\n" + strings.ToLower(t)
	}
	for _, word := range strings.Fields(strings.ToLower(filter)) {
		if tag, ok := strings.CutPrefix(word, "tag:"); ok {
			found := false
			for _, t := range d.Tags {
				found = found || strings.ToLower(t) == tag
			}
			if !found {
				return false
			}
			continue
		}
		if !strings.Contains(hay, word) {
			return false
		}
	}
	return true
}

// Options is what the owner has done to the board.
type Options struct {
	Filter string
	Sort   Sort
	Group  Group
	Large  bool // size L: trouble and newly dark share one group, NEEDS YOU
}

// GroupOf is a device's group under a grouping: its order and its heading word.
func GroupOf(d Device, g Group, large bool) (int, string) {
	if d.Roger && g != GroupNone {
		return int(edgescene.Count) + 10, WordRogers // after every device, whatever the grouping
	}
	switch g {
	case GroupKind:
		return max(1, d.KindRank()), strings.ToUpper(d.Kind) + "S"
	case GroupTag:
		if t := d.Tag(); t != "" {
			return 0, strings.ToUpper(t)
		}
		return 1, WordUntagged
	case GroupNone:
		return 0, ""
	}
	if large && d.NeedsYou() {
		return int(edgescene.Trouble), WordNeedsYou
	}
	return int(d.State), StateWords[d.State]
}

// less is a sort's order inside a group: the devices before the rogers, then the sort, then the name.
func less(a, b Device, by Sort) bool {
	if a.Roger != b.Roger {
		return b.Roger
	}
	switch by {
	case SortStatus:
		if a.State != b.State {
			return a.State < b.State
		}
		if a.KindRank() != b.KindRank() {
			return a.KindRank() < b.KindRank()
		}
	case SortKind:
		if a.KindRank() != b.KindRank() {
			return a.KindRank() < b.KindRank()
		}
	case SortSeen:
		if a.Seen != b.Seen {
			return a.Seen < b.Seen
		}
	}
	return a.Name < b.Name
}

// Arrange is the devices the board draws, in the order it draws them, as indexes into devs: the
// filter, then the groups, then the sort inside each.
func Arrange(devs []Device, o Options) []int {
	type placed struct {
		at, rank int
		word     string
	}
	shown := make([]placed, 0, len(devs))
	for i, d := range devs {
		if o.Filter == "" || d.Matches(o.Filter) {
			rank, word := GroupOf(d, o.Group, o.Large)
			shown = append(shown, placed{i, rank, word})
		}
	}
	sort.SliceStable(shown, func(i, j int) bool {
		a, b := shown[i], shown[j]
		if a.rank != b.rank {
			return a.rank < b.rank
		}
		if a.word != b.word {
			return a.word < b.word
		}
		da, db := devs[a.at], devs[b.at]
		// On air, under the default sort and grouping, the kinds stay together.
		if o.Group == GroupStatus && o.Sort == SortStatus && da.State == edgescene.Air && db.State == edgescene.Air &&
			da.KindRank() != db.KindRank() {
			return da.KindRank() < db.KindRank()
		}
		return less(da, db, o.Sort)
	})
	out := make([]int, len(shown))
	for i, p := range shown {
		out[i] = p.at
	}
	return out
}

// Run is one group as it is drawn: its heading word and its devices, as indexes into devs.
type Run struct {
	Word  string
	Items []int
}

// Runs splits an arranged board into its groups. Size S and no grouping are one wall with no heading.
func Runs(devs []Device, order []int, o Options, size string) []Run {
	one := size == "s" || o.Group == GroupNone
	var out []Run
	for _, at := range order {
		word := ""
		if !one {
			_, word = GroupOf(devs[at], o.Group, o.Large)
		}
		if len(out) == 0 || out[len(out)-1].Word != word {
			out = append(out, Run{Word: word})
		}
		out[len(out)-1].Items = append(out[len(out)-1].Items, at)
	}
	return out
}

// Form is how a device is drawn at a size where every healthy device is a cell: what needs the
// owner is a named chip at M and a card at L.
func Form(d Device, size string) string {
	switch {
	case !d.NeedsYou() || size == "s":
		return Forms[0]
	case size == "l":
		return Forms[2]
	}
	return Forms[1]
}

// Hottest is the device with the highest temperature read, or -1 when none took a reading.
func Hottest(devs []Device) int {
	at := -1
	for i, d := range devs {
		if d.Temp != nil && (at < 0 || *d.Temp > *devs[at].Temp) {
			at = i
		}
	}
	return at
}

// Served is the first model these instances serve with a VERIFIED serve, or "". A serve that is
// only claimed is not on air: nothing routes to it.
func Served(insts []store.EdgeInstance) string {
	for _, in := range insts {
		for _, c := range in.Caps {
			if c.Name == string(edge.Serve) && c.State == string(edge.Verified) && len(in.Bands) > 0 {
				return in.Bands[0]
			}
		}
	}
	return ""
}

// Newest is the newest reading these instances took of their machine, or nil.
func Newest(insts []store.EdgeInstance) *store.EdgeResources {
	var res *store.EdgeResources
	for i := range insts {
		if r := insts[i].Resources; r != nil && (res == nil || r.ReadAt > res.ReadAt) {
			res = r
		}
	}
	return res
}

// Forms are the forms a device is drawn in, smallest first. A surface must be able to draw each.
var Forms = []string{"cell", "chip", "card"}

// Counts is how many devices are in each state. The rogers on this machine are not devices.
func Counts(devs []Device) [edgescene.Count]int {
	var n [edgescene.Count]int
	for _, d := range devs {
		if !d.Roger {
			n[d.State]++
		}
	}
	return n
}

// Devices is how many devices are on the Edge: not the nearby ones, not the rogers here.
func Devices(devs []Device) int {
	n := 0
	for _, d := range devs {
		if !d.Roger && d.State != edgescene.Near {
			n++
		}
	}
	return n
}

// Numbers is the fleet in figures: the share on air, the models on air, and the load.
type Numbers struct {
	Share   int // percent of the devices on air
	Models  int // different models on air
	Load    float64
	HasLoad bool
	Loads   []float64
}

// NumbersOf is the fleet's own numbers.
func NumbersOf(devs []Device) Numbers {
	var n Numbers
	if on := Devices(devs); on > 0 {
		n.Share = int(float64(Counts(devs)[edgescene.Air])/float64(on)*100 + 0.5)
	}
	seen := map[string]bool{}
	sum := 0.0
	for _, d := range devs {
		if d.State == edgescene.Air && d.Model != "" {
			seen[d.Model] = true
		}
		if d.Load != nil {
			sum += *d.Load
			n.Loads = append(n.Loads, *d.Load)
		}
	}
	n.Models = len(seen)
	if len(n.Loads) > 0 {
		n.Load, n.HasLoad = sum/float64(len(n.Loads)), true
	}
	return n
}

// LoadMax is the fleet's highest load, never under one: a load average has no scale of its own,
// so a load is drawn against the busiest device.
func LoadMax(devs []Device) float64 {
	top := 1.0
	for _, d := range devs {
		if d.Load != nil {
			top = math.Max(top, *d.Load)
		}
	}
	return top
}

// Loudest is the device whose call edge.SortCalls puts first (-1: nothing needs the owner), and
// how many others need the owner.
func Loudest(devs []Device) (at, more int) {
	var calls []edge.TroubleCall
	for _, d := range devs {
		if d.NeedsYou() && d.Call != nil {
			calls = append(calls, *d.Call)
		}
	}
	if len(calls) == 0 {
		return -1, 0
	}
	edge.SortCalls(calls)
	for i, d := range devs {
		if d.NeedsYou() && d.Call != nil && d.Call.NodeID == calls[0].NodeID && d.Call.RuleID == calls[0].RuleID {
			return i, len(calls) - 1
		}
	}
	return -1, 0 // unreachable: the first call came from one of these devices
}

// What TintStep says when a cell is not on the ramp.
const (
	TintOwn  = -1 // the state's own colour
	TintNone = -2 // no reading: dim
	Steps    = 4  // the ramp's steps, cool to hot
)

// TintStep is a cell's step on the ramp under a tint. A device a rule is firing on keeps its
// state's colour under every tint, and one with no reading is dim.
func TintStep(d Device, t Tint, loadMax float64) int {
	if t == TintState || d.NeedsYou() {
		return TintOwn
	}
	var frac float64
	switch {
	case t == TintHeat && d.Temp != nil:
		frac = (*d.Temp - 40) / 45 // 40°C is cool, 85°C is where the default rule fires
	case t == TintLoad && d.Load != nil:
		frac = *d.Load / loadMax
	default:
		return TintNone
	}
	return max(0, min(Steps-1, int(math.Max(0, frac)*Steps)))
}

// HeaderOrder is the order the header says the states in: what is well, then what is not, and
// the nearby last, since they are not on the Edge.
var HeaderOrder = [edgescene.Count]edgescene.State{edgescene.Air, edgescene.Heard, edgescene.Trouble,
	edgescene.NewDark, edgescene.Dark, edgescene.Near}

// Why is the short reason a device needs the owner: the reading that crossed, or how long dark.
func Why(d Device, now time.Time) string {
	switch {
	case d.State == edgescene.Trouble && d.Call != nil:
		if d.Call.Metric != "" {
			return edge.FormatValue(d.Call.Metric, d.Call.Value)
		}
		return d.Call.When
	case d.State == edgescene.NewDark && d.Seen > 0:
		return "dark " + edge.Age(now.Sub(time.Unix(d.Seen, 0)))
	case d.State == edgescene.NewDark:
		return "dark"
	}
	return ""
}

// Reading is what a device last said about itself: its load and its temperature.
func Reading(d Device) string {
	var parts []string
	if d.Load != nil {
		parts = append(parts, "load "+strconv.FormatFloat(*d.Load, 'f', 2, 64))
	}
	if d.Temp != nil {
		parts = append(parts, edge.FormatValue(edge.MetricCPUTemp, *d.Temp))
	}
	return strings.Join(parts, " · ")
}

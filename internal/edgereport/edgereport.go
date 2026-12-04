// Package edgereport is the Edge's report (features/edge/report.feature): is this Edge healthy,
// what changed, and what needs a look. It holds the figures AND the words. The command, the
// terminal panel and the web console only lay out what Build returns, so the three cannot disagree.
//
// Build is pure: what the Edge already records comes in as an Input, a Report goes out. This
// package reads no file, records nothing and opens nothing.
package edgereport

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"rogerai.fm/roger/v7/internal/edge"
	"rogerai.fm/roger/v7/internal/store"
)

// The report's fixed numbers (the spec's decisions D2, D3 and D5).
const (
	Schema = 1
	// StaleAfter is how old the last judgement may be before every figure is marked stale. The
	// authority judges every half minute and logs a state a minute.
	StaleAfter = 2 * time.Minute
	// FlapAt calls from one rule on one device inside the window is a rule that flaps.
	FlapAt = 3
	// Top is how many lines a top list shows.
	Top = 5
	// MaxEvents and MaxModels bound the two long lists; MaxKinds the kinds summed above the events.
	MaxEvents = 10
	MaxModels = 10
	MaxKinds  = 6
	// MaxName bounds a name a device chose, in runes.
	MaxName = 64
)

// Window is one of the three spans a report can cover.
type Window struct {
	Name string
	D    time.Duration
}

// Windows are the spans on offer. The longest is 24 hours because the state log keeps 24 hours.
var Windows = []Window{{"1h", time.Hour}, {"8h", 8 * time.Hour}, {"24h", 24 * time.Hour}}

// DefaultWindow is the span a report covers when nobody says.
var DefaultWindow = Windows[len(Windows)-1]

// ErrWindow is what every face says of a window that is not one of the three.
var ErrWindow = errors.New("the window is one of 1h, 8h or 24h")

// ParseWindow reads a window by its name. Only the three names are taken: a duration that happens
// to equal one ("60m") is refused too, so there is one way to ask.
func ParseWindow(s string) (time.Duration, error) {
	if s == "" {
		return DefaultWindow.D, nil
	}
	for _, w := range Windows {
		if w.Name == s {
			return w.D, nil
		}
	}
	return 0, ErrWindow
}

// windowOf is the window a span names, or the default for any other span.
func windowOf(d time.Duration) (int, Window) {
	for i, w := range Windows {
		if w.D == d {
			return i, w
		}
	}
	return len(Windows) - 1, DefaultWindow
}

// NextWindow is the window after d, round and round: what tab steps to.
func NextWindow(d time.Duration) Window {
	i, _ := windowOf(d)
	return Windows[(i+1)%len(Windows)]
}

// Input is what the Edge already records, as read by the caller.
type Input struct {
	Now    time.Time
	Window time.Duration // one of Windows; anything else is the default
	// History is the alert history, oldest first, and Skipped the lines of it that could not be read.
	History []edge.Alert
	Skipped int
	// Samples is the state log, oldest first: ALL of it, so a report can say how old the newest is.
	Samples  []edge.StateSample
	Standing []edge.TroubleCall
	Nodes    []store.EdgeNode
	// Dark is the devices not heard now, by id.
	Dark map[string]bool
}

// Report is the report. A figure that is not known is nil and absent from the JSON, never 0.
type Report struct {
	Schema      int        `json:"schema"`
	At          time.Time  `json:"at"`
	Window      string     `json:"window"`
	WindowS     int        `json:"window_s"`
	Fresh       Fresh      `json:"freshness"`
	Calls       Calls      `json:"calls"`
	Health      Health     `json:"alert_health"`
	Changed     Changed    `json:"changed"`
	MostCalls   []Offender `json:"most_calls"`
	MoreCalls   int        `json:"more_calls,omitempty"`
	DeadAir     []Offender `json:"dead_air"`
	MoreDeadAir int        `json:"more_dead_air,omitempty"`
	Models      []Model    `json:"models"`
	MoreModels  int        `json:"more_models,omitempty"`
	// Sections is the whole report in words, in the order every face shows it.
	Sections []Section `json:"sections"`
}

// MarshalJSON leaves every figure out of a report on an Edge that was never judged: a count of 0
// there would be a figure nobody measured.
func (r Report) MarshalJSON() ([]byte, error) {
	if r.Fresh.Never {
		return json.Marshal(struct {
			Schema   int             `json:"schema"`
			At       time.Time       `json:"at"`
			Window   string          `json:"window"`
			WindowS  int             `json:"window_s"`
			Fresh    map[string]bool `json:"freshness"`
			Sections []Section       `json:"sections"`
		}{r.Schema, r.At, r.Window, r.WindowS, map[string]bool{"never": true, "stale": true}, r.Sections})
	}
	type plain Report // the same fields, without this method
	return json.Marshal(plain(r))
}

// Fresh says whether the figures can be trusted.
type Fresh struct {
	Never    bool       `json:"never,omitempty"` // nothing was ever judged
	Stale    bool       `json:"stale"`
	JudgedAt *time.Time `json:"judged_at,omitempty"`
	AgeS     *int       `json:"age_s,omitempty"`
	WatchedS int        `json:"watched_s"` // how much of the window somebody was judging
	Skipped  int        `json:"skipped_lines,omitempty"`
}

// Oldest is the unanswered call that has stood longest.
type Oldest struct {
	Node string `json:"node"`
	AgeS int    `json:"age_s"`
}

// Calls is the calls standing now.
type Calls struct {
	Standing   int     `json:"standing"`
	Unanswered int     `json:"unanswered"`
	Answered   int     `json:"answered"`
	StandBy    int     `json:"stand_by"`
	Stale      int     `json:"stale"`
	Oldest     *Oldest `json:"oldest_unanswered,omitempty"`
}

// RuleCount is a rule and the calls it raised.
type RuleCount struct {
	Rule  string `json:"rule"`
	Calls int    `json:"calls"`
}

// Flap is a rule that kept raising on one device.
type Flap struct {
	Rule   string `json:"rule"`
	NodeID string `json:"node_id"`
	Node   string `json:"node"`
	Calls  int    `json:"calls"`
}

// Health is how the alerts themselves are doing over the window.
type Health struct {
	Raised        int        `json:"raised"`
	Cleared       int        `json:"cleared"`
	LastHour      int        `json:"raised_last_hour"`
	ClearMedianS  *int       `json:"clear_median_s,omitempty"`
	ClearLongestS *int       `json:"clear_longest_s,omitempty"`
	AnswerS       *int       `json:"answer_s,omitempty"` // median, standing calls only
	Noisiest      *RuleCount `json:"noisiest_rule,omitempty"`
	Flapping      []Flap     `json:"flapping,omitempty"`
	MoreFlapping  int        `json:"more_flapping,omitempty"`
}

// KindCount is how many times one kind of thing happened.
type KindCount struct {
	What  string `json:"what"`
	Count int    `json:"count"`
}

// Changed is the events timeline inside the window.
type Changed struct {
	Kinds     []KindCount  `json:"kinds"`
	MoreKinds int          `json:"more_kinds,omitempty"`
	Events    []edge.Event `json:"events"`
	More      int          `json:"more,omitempty"`
}

// Offender is one device on a top list.
type Offender struct {
	NodeID   string `json:"node_id"`
	Node     string `json:"node"`
	Calls    int    `json:"calls,omitempty"`
	DeadAirS int    `json:"dead_air_s,omitempty"`
	OnAirPct *int   `json:"on_air_pct,omitempty"`
	Removed  bool   `json:"removed,omitempty"`
}

// The two marks a model can carry.
const (
	MarkOffAir    = "OFF AIR"
	MarkOneDevice = "ONE DEVICE"
)

// Model is one model and the devices that carry it.
type Model struct {
	Name     string `json:"name"`
	Live     int    `json:"live"`
	Carriers int    `json:"carriers"`
	Mark     string `json:"mark,omitempty"`
}

// Section is one titled block of the report, and Line one line of it. Alarm marks the one thing a
// face draws in the alarm colour; the words carry the meaning without it.
type Section struct {
	Title string `json:"title"`
	Lines []Line `json:"lines"`
}

type Line struct {
	Text  string `json:"text"`
	Alarm bool   `json:"alarm,omitempty"`
}

// Clean is a name a device or an owner chose, made safe to print: no control character, and no
// longer than MaxName runes.
func Clean(s string) string {
	// Every control rune (C0, DEL and C1: U+009B is CSI on some terminals) and every format rune
	// (bidi overrides, zero-width marks) is dropped: none of them is part of a name.
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	if r := []rune(s); len(r) > MaxName {
		s = string(r[:MaxName])
	}
	return s
}

// Span is a length of time the way an operator says it: 20s, 14m, 1h 30m, 3d.
func Span(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", max(0, int(d.Seconds())))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d >= 48*time.Hour:
		return fmt.Sprintf("%dd", int(d.Hours())/24)
	}
	if m := int(d.Minutes()) % 60; m > 0 {
		return fmt.Sprintf("%dh %dm", int(d.Hours()), m)
	}
	return fmt.Sprintf("%dh", int(d.Hours()))
}

// clock is a moment as the reader's clock shows it: the time, and the day too when it is not today,
// so a line from last night is never read as later today.
func clock(at, now time.Time) string {
	at = at.In(now.Location())
	if at.YearDay() != now.YearDay() || at.Year() != now.Year() {
		return at.Format("Jan 2 15:04")
	}
	return at.Format("15:04")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

func seconds(d time.Duration) *int {
	s := int(d.Seconds())
	return &s
}

// median is the middle of the spans (the mean of the middle two when there are an even number).
func median(ds []time.Duration) time.Duration {
	sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
	mid := len(ds) / 2
	if len(ds)%2 == 1 {
		return ds[mid]
	}
	return (ds[mid-1] + ds[mid]) / 2
}

// ruleOf is how the rule behind an alert is worded: "cpu_temp > 85".
func ruleOf(a edge.Alert) string {
	return Clean(edge.Rule{Metric: a.Metric, Op: a.Op, Value: a.Threshold}.Key())
}

// Build is the report for in.
func Build(in Input) Report {
	_, w := windowOf(in.Window)
	now, since := in.Now, in.Now.Add(-w.D)
	r := Report{Schema: Schema, At: now, Window: w.Name, WindowS: int(w.D.Seconds()),
		MostCalls: []Offender{}, DeadAir: []Offender{}, Models: []Model{}}
	r.Changed.Kinds, r.Changed.Events = []KindCount{}, []edge.Event{}

	// A test call is nobody's trouble: it is dropped once, here, and no figure below can count it.
	hist := make([]edge.Alert, 0, len(in.History))
	for _, a := range in.History {
		if !a.Test {
			hist = append(hist, a)
		}
	}
	so := edge.SignOffOf(hist, in.Samples, now, w.D)

	r.Fresh = fresh(in, so)
	if r.Fresh.Never {
		r.Sections = []Section{{Title: "FRESHNESS", Lines: []Line{{Text: "nothing has been judged yet"}}}}
		return r
	}
	names, known := edge.UnitNames(in.Nodes), len(in.Nodes) > 0
	offender := func(id string) Offender {
		o := Offender{NodeID: id, Node: names[id]}
		if _, on := names[id]; !on {
			// A device since removed keeps the name it raised its calls under. With no fleet read
			// at all, nothing can be said to be removed.
			o.Node, o.Removed = so.Names[id], known
		}
		if o.Node == "" {
			o.Node = id
		}
		o.Node = Clean(o.Node)
		return o
	}

	r.Calls, r.Health = calls(in.Standing), health(hist, so, now, since)
	r.Health.AnswerS = answer(in.Standing)
	r.Changed = changed(in.Nodes, hist, w.D, now)

	for id, n := range so.Calls {
		o := offender(id)
		o.Calls = n
		r.MostCalls = append(r.MostCalls, o)
	}
	r.MostCalls, r.MoreCalls = top(r.MostCalls, func(o Offender) int { return o.Calls })
	for id, d := range so.DeadAir {
		if d <= 0 {
			continue
		}
		o := offender(id)
		o.DeadAirS = int(d.Seconds())
		pct := int(math.Round(100 * (1 - d.Seconds()/so.Watched[id].Seconds())))
		o.OnAirPct = &pct
		r.DeadAir = append(r.DeadAir, o)
	}
	r.DeadAir, r.MoreDeadAir = top(r.DeadAir, func(o Offender) int { return o.DeadAirS })
	r.Models, r.MoreModels = models(in.Nodes, in.Dark)

	r.Sections = sections(r, w)
	return r
}

// top is the Top offenders by figure, most first, ties by name, and how many were left out.
func top(os []Offender, figure func(Offender) int) ([]Offender, int) {
	sort.Slice(os, func(i, j int) bool {
		if a, b := figure(os[i]), figure(os[j]); a != b {
			return a > b
		}
		if os[i].Node != os[j].Node {
			return os[i].Node < os[j].Node
		}
		return os[i].NodeID < os[j].NodeID
	})
	if len(os) > Top {
		return os[:Top], len(os) - Top
	}
	return os, 0
}

func fresh(in Input, so edge.SignOffReport) Fresh {
	f := Fresh{WatchedS: int(so.Judged.Seconds()), Skipped: in.Skipped}
	if len(in.Samples) == 0 {
		// A history with no state log is a record nobody is judging now.
		f.Never, f.Stale = len(in.History) == 0 && in.Skipped == 0, true
		return f
	}
	at := time.Unix(in.Samples[len(in.Samples)-1].At, 0)
	age := in.Now.Sub(at)
	f.JudgedAt, f.AgeS, f.Stale = &at, seconds(age), age >= StaleAfter
	return f
}

func calls(standing []edge.TroubleCall) Calls {
	c := Calls{Standing: len(standing)}
	for _, t := range standing {
		switch {
		case t.Shelved:
			c.StandBy++
		case t.Acked:
			c.Answered++
		default:
			c.Unanswered++
			if c.Oldest == nil || int(t.Since.Seconds()) > c.Oldest.AgeS {
				c.Oldest = &Oldest{Node: Clean(t.Node), AgeS: int(t.Since.Seconds())}
			}
		}
		if t.Stale {
			c.Stale++
		}
	}
	return c
}

// answer is the median time from a call being raised to somebody answering it. Only a standing
// call still has its acknowledgement: it leaves with the call.
func answer(standing []edge.TroubleCall) *int {
	var took []time.Duration
	for _, t := range standing {
		if t.Acked && !t.FiredAt.IsZero() && !t.AckAt.Before(t.FiredAt) {
			took = append(took, t.AckAt.Sub(t.FiredAt))
		}
	}
	if len(took) == 0 {
		return nil
	}
	return seconds(median(took))
}

func health(hist []edge.Alert, so edge.SignOffReport, now, since time.Time) Health {
	h := Health{Raised: so.Raised, Cleared: so.Cleared, LastHour: edge.RateOf(hist, now, time.Hour)}
	type pair struct{ rule, node string }
	var (
		open    = map[pair]time.Time{} // rule id + node id -> when it was last raised
		took    []time.Duration
		byRule  = map[string]int{}
		byPair  = map[pair]int{}
		nodeFor = map[pair]string{}
	)
	for _, a := range hist {
		if a.At.After(now) {
			continue
		}
		k, in := pair{a.RuleID, a.NodeID}, !a.At.Before(since)
		if a.Firing {
			open[k] = a.At
			if in {
				word := ruleOf(a)
				byRule[word]++
				p := pair{word, a.NodeID}
				byPair[p]++
				nodeFor[p] = Clean(a.Node)
			}
			continue
		}
		// A clear whose raise is older than the history is counted, and not timed.
		if at, ok := open[k]; ok && in {
			took = append(took, a.At.Sub(at))
		}
		delete(open, k)
	}
	if len(took) > 0 {
		h.ClearMedianS, h.ClearLongestS = seconds(median(took)), seconds(slices.Max(took))
	}
	for word, n := range byRule {
		if h.Noisiest == nil || n > h.Noisiest.Calls || (n == h.Noisiest.Calls && word < h.Noisiest.Rule) {
			h.Noisiest = &RuleCount{Rule: word, Calls: n}
		}
	}
	for p, n := range byPair {
		if n >= FlapAt {
			h.Flapping = append(h.Flapping, Flap{Rule: p.rule, NodeID: p.node, Node: nodeFor[p], Calls: n})
		}
	}
	sort.Slice(h.Flapping, func(i, j int) bool {
		a, b := h.Flapping[i], h.Flapping[j]
		if a.Calls != b.Calls {
			return a.Calls > b.Calls
		}
		if a.Node != b.Node {
			return a.Node < b.Node
		}
		if a.Rule != b.Rule {
			return a.Rule < b.Rule
		}
		return a.NodeID < b.NodeID
	})
	if len(h.Flapping) > Top {
		h.Flapping, h.MoreFlapping = h.Flapping[:Top], len(h.Flapping)-Top
	}
	return h
}

// changed is the events timeline (internal/edge.Events, the one `roger edge events` reads) inside
// the window: summed by kind, and its newest lines.
func changed(nodes []store.EdgeNode, hist []edge.Alert, window time.Duration, now time.Time) Changed {
	c := Changed{Kinds: []KindCount{}, Events: []edge.Event{}}
	limit := len(hist) + 1
	for _, n := range nodes {
		limit += len(n.History)
	}
	kinds := map[string]int{}
	for _, e := range edge.Events(nodes, hist, edge.EventQuery{Since: window, Limit: limit}, now) {
		if e.At.After(now) {
			continue
		}
		e.Node, e.What, e.Detail = Clean(e.Node), Clean(e.What), Clean(e.Detail)
		kinds[e.What] += max(1, e.Count)
		if len(c.Events) < MaxEvents {
			c.Events = append(c.Events, e)
		} else {
			c.More++
		}
	}
	for what, n := range kinds {
		c.Kinds = append(c.Kinds, KindCount{What: what, Count: n})
	}
	sort.Slice(c.Kinds, func(i, j int) bool {
		if c.Kinds[i].Count != c.Kinds[j].Count {
			return c.Kinds[i].Count > c.Kinds[j].Count
		}
		return c.Kinds[i].What < c.Kinds[j].What
	})
	if len(c.Kinds) > MaxKinds {
		c.Kinds, c.MoreKinds = c.Kinds[:MaxKinds], len(c.Kinds)-MaxKinds
	}
	return c
}

// models is each model on the Edge with the devices that carry it, the ones at risk first.
func models(nodes []store.EdgeNode, dark map[string]bool) ([]Model, int) {
	by := map[string]*Model{}
	for _, n := range nodes {
		on := map[string]bool{}
		for _, in := range n.Instances {
			for _, b := range in.Bands {
				on[Clean(b)] = true
			}
		}
		for name := range on {
			m := by[name]
			if m == nil {
				m = &Model{Name: name}
				by[name] = m
			}
			m.Carriers++
			if !dark[n.ID] {
				m.Live++
			}
		}
	}
	out := make([]Model, 0, len(by))
	for _, m := range by {
		switch m.Live {
		case 0:
			m.Mark = MarkOffAir
		case 1:
			m.Mark = MarkOneDevice
		}
		out = append(out, *m)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Live != out[j].Live {
			return out[i].Live < out[j].Live
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > MaxModels {
		return out[:MaxModels], len(out) - MaxModels
	}
	return out, 0
}

// --- the words ------------------------------------------------------------------------------------

func sections(r Report, w Window) []Section {
	return []Section{
		{"FRESHNESS", freshLines(r, w)},
		{"STANDING CALLS", callLines(r.Calls)},
		{"ALERT HEALTH", healthLines(r.Health)},
		{"WHAT CHANGED", changedLines(r.Changed, r.At, w)},
		{"MOST CALLS", offenderLines(r.MostCalls, r.MoreCalls, "no calls raised", func(o Offender) string { return fmt.Sprint(o.Calls) })},
		{"DEAD AIR", offenderLines(r.DeadAir, r.MoreDeadAir, "no dead air", func(o Offender) string {
			return fmt.Sprintf("%s  on the air %d%% of the watched time", Span(time.Duration(o.DeadAirS)*time.Second), *o.OnAirPct)
		})},
		{"MODEL COVERAGE", modelLines(r.Models, r.MoreModels)},
	}
}

func more(lines []Line, n int) []Line {
	if n > 0 {
		lines = append(lines, Line{Text: fmt.Sprintf("and %d more", n)})
	}
	return lines
}

func freshLines(r Report, w Window) []Line {
	f := r.Fresh
	watched := fmt.Sprintf("watched %s of %s", Span(time.Duration(f.WatchedS)*time.Second), w.Name)
	var out []Line
	switch {
	case f.JudgedAt == nil:
		out = []Line{{Text: "STALE: no judging on record", Alarm: true},
			{Text: "Keep a roger running on the authority: nobody is judging this Edge."}}
	case f.Stale:
		out = []Line{{Text: "STALE: last judged " + Span(time.Duration(*f.AgeS)*time.Second) + " ago", Alarm: true},
			{Text: "Keep a roger running on the authority: nobody is judging this Edge."},
			{Text: "Every figure below is as of " + clock(*f.JudgedAt, r.At) + ". " + watched + "."}}
	default:
		out = []Line{{Text: "judged " + Span(time.Duration(*f.AgeS)*time.Second) + " ago · " + watched}}
	}
	if f.Skipped > 0 {
		out = append(out, Line{Text: plural(f.Skipped, "line", "lines") + " of the record could not be read"})
	}
	return out
}

func callLines(c Calls) []Line {
	if c.Standing == 0 {
		return []Line{{Text: "no calls standing"}}
	}
	stand := "calls stand"
	if c.Standing == 1 {
		stand = "call stands"
	}
	out := []Line{{Text: fmt.Sprintf("%d %s: %d unanswered, %d answered, %d on stand by", c.Standing, stand, c.Unanswered, c.Answered, c.StandBy),
		Alarm: c.Unanswered > 0}}
	if c.Oldest != nil {
		out = append(out, Line{Text: "oldest unanswered: " + c.Oldest.Node + ", " + Span(time.Duration(c.Oldest.AgeS)*time.Second)})
	}
	if c.Stale > 0 {
		out = append(out, Line{Text: plural(c.Stale, "stale call", "stale calls") + ", standing past " + Span(edge.StaleAfter) +
			": a call that stands that long is a sign the rule is wrong"})
	}
	return out
}

func healthLines(h Health) []Line {
	out := []Line{{Text: fmt.Sprintf("raised %d, cleared %d · %d in the last hour", h.Raised, h.Cleared, h.LastHour)}}
	if h.ClearMedianS != nil {
		out = append(out, Line{Text: "time to clear: median " + Span(time.Duration(*h.ClearMedianS)*time.Second) +
			", longest " + Span(time.Duration(*h.ClearLongestS)*time.Second)})
	}
	if h.AnswerS != nil {
		out = append(out, Line{Text: "time to answer: " + Span(time.Duration(*h.AnswerS)*time.Second) + " (standing calls only)"})
	}
	if h.Noisiest != nil {
		out = append(out, Line{Text: "noisiest rule: " + h.Noisiest.Rule + ", " + plural(h.Noisiest.Calls, "call", "calls")})
	}
	for _, f := range h.Flapping {
		out = append(out, Line{Text: fmt.Sprintf("flapping: %s on %s, %dx: the line may be too tight for that device", f.Rule, f.Node, f.Calls)})
	}
	return more(out, h.MoreFlapping)
}

func changedLines(c Changed, now time.Time, w Window) []Line {
	if len(c.Events) == 0 {
		return []Line{{Text: "nothing changed"}}
	}
	kinds := make([]string, 0, len(c.Kinds)+1)
	for _, k := range c.Kinds {
		kinds = append(kinds, fmt.Sprintf("%d %s", k.Count, k.What))
	}
	if c.MoreKinds > 0 {
		kinds = append(kinds, fmt.Sprintf("and %d other kinds", c.MoreKinds))
	}
	out := []Line{{Text: strings.Join(kinds, ", ")}}
	for _, e := range c.Events {
		text := clock(e.At, now) + "  " + e.Node + "  " + e.What
		if e.Detail != "" {
			text += ": " + e.Detail
		}
		if e.Count > 1 {
			text += fmt.Sprintf("  ×%d", e.Count) // a run of the same thing, folded by the timeline
		}
		out = append(out, Line{Text: text})
	}
	if c.More > 0 {
		out = append(out, Line{Text: fmt.Sprintf("%d more: roger edge events --since %s", c.More, w.Name)})
	}
	return out
}

func offenderLines(os []Offender, left int, none string, figure func(Offender) string) []Line {
	if len(os) == 0 {
		return []Line{{Text: none}}
	}
	out := make([]Line, 0, len(os)+1)
	for _, o := range os {
		text := o.Node + "  " + figure(o)
		if o.Removed {
			text += "  (removed)"
		}
		out = append(out, Line{Text: text})
	}
	return more(out, left)
}

func modelLines(ms []Model, left int) []Line {
	if len(ms) == 0 {
		return []Line{{Text: "no models on the air"}}
	}
	out := make([]Line, 0, len(ms)+1)
	for _, m := range ms {
		devices := plural(m.Live, "device", "devices")
		if m.Live != m.Carriers {
			devices = fmt.Sprintf("%d of %d devices", m.Live, m.Carriers)
		}
		text := m.Name + "  " + devices
		if m.Mark != "" {
			text += "  " + m.Mark
		}
		out = append(out, Line{Text: text, Alarm: m.Mark == MarkOffAir})
	}
	return more(out, left)
}

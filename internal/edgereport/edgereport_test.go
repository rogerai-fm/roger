package edgereport

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"rogerai.fm/roger/v7/internal/edge"
	"rogerai.fm/roger/v7/internal/store"
)

// features/edge/report.feature, sections 1 to 7 and 11: the figures and the words. Build is pure,
// so every scenario is an Input and what the Report says of it.

var noon = time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)

func ago(d time.Duration) time.Time { return noon.Add(-d) }

// judged is a state log with one sample a minute for the last n minutes, every unit in states.
func judged(n int, states map[string]edge.UnitState) []edge.StateSample {
	out := make([]edge.StateSample, 0, n)
	for i := n; i > 0; i-- {
		out = append(out, edge.StateSample{At: ago(time.Duration(i-1)*time.Minute + 20*time.Second).Unix(), States: states})
	}
	return out
}

func raise(node string, d time.Duration) edge.Alert {
	return edge.Alert{At: ago(d), RuleID: "r_temp", NodeID: "n_" + node, Node: node, Metric: edge.MetricCPUTemp, Op: edge.OpGT, Threshold: 85, Value: 91, Firing: true}
}

func clear(node string, d time.Duration) edge.Alert {
	a := raise(node, d)
	a.Firing = false
	return a
}

// base is an Edge somebody is judging, with nothing wrong.
func base() Input {
	return Input{Now: noon, Window: 24 * time.Hour, Samples: judged(10, map[string]edge.UnitState{"n_pi": edge.StateAir})}
}

func text(r Report) string {
	var b strings.Builder
	for _, s := range r.Sections {
		b.WriteString(s.Title + "\n")
		for _, l := range s.Lines {
			b.WriteString("  " + l.Text + "\n")
		}
	}
	return b.String()
}

func section(t *testing.T, r Report, title string) Section {
	t.Helper()
	for _, s := range r.Sections {
		if s.Title == title {
			return s
		}
	}
	t.Fatalf("no section %q in:\n%s", title, text(r))
	return Section{}
}

// §1 the window

func TestParseWindowTakesTheThreeAndRefusesTheRest(t *testing.T) {
	for in, want := range map[string]time.Duration{"": 24 * time.Hour, "1h": time.Hour, "8h": 8 * time.Hour, "24h": 24 * time.Hour} {
		got, err := ParseWindow(in)
		require.NoError(t, err, in)
		require.Equal(t, want, got, in)
	}
	for _, in := range []string{"48h", "0", "-1h", "1h30m", "forever", "1h;ls", " 1h", "1H", "60m"} {
		_, err := ParseWindow(in)
		require.EqualError(t, err, "the window is one of 1h, 8h or 24h", in)
	}
}

func TestTheReportCoversTheWindowAskedFor(t *testing.T) {
	for _, w := range Windows {
		in := base()
		in.Window = w.D
		r := Build(in)
		require.Equal(t, w.Name, r.Window)
		require.Equal(t, int(w.D.Seconds()), r.WindowS)
	}
	in := base()
	in.Window = 0
	require.Equal(t, "24h", Build(in).Window, "no window is 24 hours")
	require.Equal(t, "1h", NextWindow(24*time.Hour).Name)
	require.Equal(t, "8h", NextWindow(time.Hour).Name)
	require.Equal(t, "24h", NextWindow(8*time.Hour).Name)
	require.Equal(t, "1h", NextWindow(5*time.Minute).Name, "a span that is no window counts as the default")
}

func TestTheWindowsEdgesAndTheFuture(t *testing.T) {
	in := base()
	in.History = []edge.Alert{raise("pi", 24*time.Hour), raise("pi", 24*time.Hour+time.Second), raise("pi", -10*time.Minute)}
	r := Build(in)
	require.Equal(t, 1, r.Health.Raised, "the start of the window is inside it; a second older and the future are not")
}

// §2 freshness

func TestFreshnessSaysHowOldTheJudgingIs(t *testing.T) {
	r := Build(base())
	require.False(t, r.Fresh.Stale)
	require.False(t, r.Fresh.Never)
	require.Equal(t, 20, *r.Fresh.AgeS)
	require.Contains(t, section(t, r, "FRESHNESS").Lines[0].Text, "judged 20s ago")

	for age, stale := range map[time.Duration]bool{119 * time.Second: false, 120 * time.Second: true, 14 * time.Minute: true, 72 * time.Hour: true} {
		in := base()
		in.Samples = []edge.StateSample{{At: ago(age).Unix(), States: map[string]edge.UnitState{"n_pi": edge.StateAir}}}
		require.Equal(t, stale, Build(in).Fresh.Stale, age.String())
	}
}

func TestAStaleReportSaysSoFirstAndWhatToDo(t *testing.T) {
	in := base()
	in.Samples = []edge.StateSample{{At: ago(14 * time.Minute).Unix(), States: map[string]edge.UnitState{"n_pi": edge.StateAir}}}
	r := Build(in)
	first := r.Sections[0]
	require.Equal(t, "FRESHNESS", first.Title)
	require.Equal(t, "STALE: last judged 14m ago", first.Lines[0].Text)
	require.True(t, first.Lines[0].Alarm)
	require.Contains(t, text(r), "Keep a roger running on the authority")
	require.Contains(t, text(r), "as of 11:46", "the figures are given as of then, not as of now")

	in.Samples[0].At = ago(72 * time.Hour).Unix()
	require.Equal(t, "STALE: last judged 3d ago", Build(in).Sections[0].Lines[0].Text)
}

func TestAnEdgeNeverJudgedGivesNoFigure(t *testing.T) {
	r := Build(Input{Now: noon, Window: 24 * time.Hour})
	require.True(t, r.Fresh.Never)
	require.Len(t, r.Sections, 1)
	require.Equal(t, "nothing has been judged yet", r.Sections[0].Lines[0].Text)
	require.NotRegexp(t, regexp.MustCompile(`[0-9%]`), text(r), "no count, rate or percentage")
	require.Nil(t, r.Fresh.AgeS)
}

func TestTheReportSaysHowMuchOfTheWindowWasWatched(t *testing.T) {
	in := base()
	in.Samples = judged(371, map[string]edge.UnitState{"n_pi": edge.StateAir})
	r := Build(in)
	require.Equal(t, 370*60+20, r.Fresh.WatchedS, "the newest sample stands only for the time since it")
	require.Contains(t, section(t, r, "FRESHNESS").Lines[0].Text, "watched 6h 10m of 24h")
}

func TestADamagedLineIsCounted(t *testing.T) {
	in := base()
	in.History = []edge.Alert{raise("pi", time.Hour), raise("pi", 2*time.Hour), raise("pi", 3*time.Hour)}
	in.Skipped = 1
	r := Build(in)
	require.Equal(t, 3, r.Health.Raised)
	require.Contains(t, text(r), "1 line of the record could not be read")
	in.Skipped = 4
	require.Contains(t, text(Build(in)), "4 lines of the record could not be read")
}

func TestAHistoryWithNoStateLogIsStaleNotNever(t *testing.T) {
	r := Build(Input{Now: noon, Window: time.Hour, History: []edge.Alert{raise("pi", 10*time.Minute)}})
	require.False(t, r.Fresh.Never)
	require.True(t, r.Fresh.Stale)
	require.Nil(t, r.Fresh.AgeS)
	require.Equal(t, Line{Text: "STALE: no judging on record", Alarm: true}, r.Sections[0].Lines[0])
	require.Equal(t, 1, r.Health.Raised)
	require.Equal(t, "pi", r.MostCalls[0].Node)
}

func TestAnOffenderWithNoNameIsCalledByItsID(t *testing.T) {
	in := base()
	a := raise("", time.Hour)
	in.History = []edge.Alert{a}
	require.Equal(t, "n_", Build(in).MostCalls[0].Node)
}

// §3 the standing calls

func call(node string, since time.Duration) edge.TroubleCall {
	return edge.TroubleCall{RuleID: "r_temp", NodeID: "n_" + node, Node: node, When: "cpu_temp > 85", FiredAt: ago(since), Since: since, Stale: since > edge.StaleAfter}
}

func TestStandingCallsAreCountedByWhetherSomebodyAnswered(t *testing.T) {
	in := base()
	answered := call("pi-a", time.Hour)
	answered.Acked, answered.AckBy, answered.AckAt = true, "ana", ago(45*time.Minute)
	shelved := call("pi-b", time.Hour)
	shelved.Shelved = true
	in.Standing = []edge.TroubleCall{call("pi-attic", 10*time.Minute), call("pi-garage", 3*time.Hour), answered, shelved}
	r := Build(in)
	require.Equal(t, Calls{Standing: 4, Unanswered: 2, Answered: 1, StandBy: 1, Oldest: &Oldest{Node: "pi-garage", AgeS: 3 * 3600}}, r.Calls)
	s := section(t, r, "STANDING CALLS")
	require.Equal(t, "4 calls stand: 2 unanswered, 1 answered, 1 on stand by", s.Lines[0].Text)
	require.True(t, s.Lines[0].Alarm, "an unanswered call is the alarm")
	require.Equal(t, "oldest unanswered: pi-garage, 3h", s.Lines[1].Text)
	require.Equal(t, 15*60, *r.Health.AnswerS)
	require.Contains(t, text(r), "time to answer: 15m (standing calls only)")
}

func TestOneCallStandsInTheSingularAndAnsweredIsNoAlarm(t *testing.T) {
	in := base()
	c := call("pi", time.Hour)
	c.Acked, c.AckAt = true, ago(30*time.Minute)
	in.Standing = []edge.TroubleCall{c}
	s := section(t, Build(in), "STANDING CALLS")
	require.Equal(t, "1 call stands: 0 unanswered, 1 answered, 0 on stand by", s.Lines[0].Text)
	require.False(t, s.Lines[0].Alarm)
	require.Len(t, s.Lines, 1, "nothing unanswered, so no oldest")
}

func TestAStaleCallSaysTheRuleMayBeWrong(t *testing.T) {
	in := base()
	in.Standing = []edge.TroubleCall{call("pi-garage", 30*time.Hour)}
	r := Build(in)
	require.Equal(t, 1, r.Calls.Stale)
	require.Contains(t, text(r), "1 stale call, standing past 24h: a call that stands that long is a sign the rule is wrong")
}

func TestNoCallStandingIsSaidPlainly(t *testing.T) {
	s := section(t, Build(base()), "STANDING CALLS")
	require.Equal(t, []Line{{Text: "no calls standing"}}, s.Lines)
}

func TestATestCallIsNeverCounted(t *testing.T) {
	in := base()
	a := raise("pi", 5*time.Minute)
	a.Test = true
	in.History = []edge.Alert{a}
	r := Build(in)
	require.Zero(t, r.Health.Raised)
	require.Zero(t, r.Health.LastHour)
	require.Empty(t, r.MostCalls)
	require.Empty(t, r.Changed.Events)
	require.Empty(t, r.Health.Flapping)
}

// §4 alert health

func TestRaisedClearedAndTheTimeToClear(t *testing.T) {
	in := base()
	in.History = []edge.Alert{
		raise("a", 10*time.Hour), clear("a", 10*time.Hour-2*time.Minute),
		raise("b", 9*time.Hour), clear("b", 9*time.Hour-10*time.Minute),
		raise("c", 8*time.Hour), clear("c", 5*time.Hour),
		raise("d", 2*time.Hour), raise("e", 30*time.Minute),
	}
	r := Build(in)
	require.Equal(t, 5, r.Health.Raised)
	require.Equal(t, 3, r.Health.Cleared)
	require.Equal(t, 1, r.Health.LastHour)
	require.Equal(t, 600, *r.Health.ClearMedianS)
	require.Equal(t, 3*3600, *r.Health.ClearLongestS)
	s := section(t, r, "ALERT HEALTH")
	require.Equal(t, "raised 5, cleared 3 · 1 in the last hour", s.Lines[0].Text)
	require.Equal(t, "time to clear: median 10m, longest 3h", s.Lines[1].Text)
}

func TestAnEvenNumberOfClearsTakesTheMiddleTwo(t *testing.T) {
	in := base()
	in.History = []edge.Alert{raise("a", 10*time.Hour), clear("a", 10*time.Hour-10*time.Minute), raise("b", 9*time.Hour), clear("b", 9*time.Hour-20*time.Minute)}
	require.Equal(t, 15*60, *Build(in).Health.ClearMedianS)
}

func TestAClearWhoseRaiseIsGoneIsCountedAndNotTimed(t *testing.T) {
	in := base()
	in.History = []edge.Alert{clear("a", time.Hour)}
	r := Build(in)
	require.Equal(t, 1, r.Health.Cleared)
	require.Nil(t, r.Health.ClearMedianS)
	require.NotContains(t, text(r), "time to clear")
}

func TestWithNothingClearedOrAnsweredTheTimesAreAbsent(t *testing.T) {
	in := base()
	in.History = []edge.Alert{raise("a", time.Hour), raise("b", 2*time.Hour)}
	in.Standing = []edge.TroubleCall{call("a", time.Hour), call("b", 2*time.Hour)}
	r := Build(in)
	require.Nil(t, r.Health.ClearMedianS)
	require.Nil(t, r.Health.ClearLongestS)
	require.Nil(t, r.Health.AnswerS)
	require.NotContains(t, text(r), "time to")
	b, err := json.Marshal(r.Health)
	require.NoError(t, err)
	require.NotContains(t, string(b), "clear_median_s", "unknown is absent, never 0")
	require.NotContains(t, string(b), "answer_s")
}

func TestARuleThatKeepsRaisingOnOneDeviceIsFlapping(t *testing.T) {
	for n, want := range map[int]bool{2: false, 3: true, 9: true} {
		in := base()
		for i := 0; i < n; i++ {
			in.History = append(in.History, raise("pi-garage", time.Duration(i+1)*time.Hour))
		}
		r := Build(in)
		if !want {
			require.Empty(t, r.Health.Flapping, n)
			require.NotContains(t, text(r), "flapping")
			continue
		}
		require.Equal(t, []Flap{{Rule: "cpu_temp > 85", NodeID: "n_pi-garage", Node: "pi-garage", Calls: n}}, r.Health.Flapping)
		require.Contains(t, text(r), fmt.Sprintf("flapping: cpu_temp > 85 on pi-garage, %dx: the line may be too tight for that device", n))
	}
}

func TestOneRuleOnceOnEachOfThreeDevicesIsNoisyNotFlapping(t *testing.T) {
	in := base()
	for _, n := range []string{"a", "b", "c"} {
		a := raise(n, time.Hour)
		a.Metric, a.Threshold = edge.MetricDisk, 90
		in.History = append(in.History, a)
	}
	in.History = append(in.History, raise("a", 2*time.Hour))
	r := Build(in)
	require.Empty(t, r.Health.Flapping)
	require.Equal(t, &RuleCount{Rule: "disk > 90", Calls: 3}, r.Health.Noisiest)
	require.Contains(t, text(r), "noisiest rule: disk > 90, 3 calls")
}

func TestThePileUpIsTheLastHourWhateverTheWindow(t *testing.T) {
	in := base()
	for i := 0; i < 12; i++ {
		in.History = append(in.History, raise(fmt.Sprint("n", i), time.Duration(i+1)*time.Minute))
	}
	for i := 0; i < 30; i++ {
		in.History = append(in.History, raise(fmt.Sprint("m", i), 2*time.Hour+time.Duration(i)*time.Minute))
	}
	r := Build(in)
	require.Equal(t, 42, r.Health.Raised)
	require.Equal(t, 12, r.Health.LastHour)
	require.Contains(t, text(r), "12 in the last hour")
}

// §5 what changed

func node(name string, dark bool, bands []string, events ...store.EdgeEvent) store.EdgeNode {
	n := store.EdgeNode{ID: "n_" + name, Name: name, Kind: "board", History: events}
	if bands != nil {
		n.Instances = []store.EdgeInstance{{Name: "roger", Bands: bands}}
	}
	_ = dark
	return n
}

func TestWhatChangedIsTheTimelineInsideTheWindowNewestFirst(t *testing.T) {
	in := base()
	in.Nodes = []store.EdgeNode{
		node("pi-garage", false, nil, store.EdgeEvent{At: ago(3 * time.Hour).Unix(), What: "went dark"}, store.EdgeEvent{At: ago(time.Hour).Unix(), What: "heard again"},
			store.EdgeEvent{At: ago(30 * time.Hour).Unix(), What: "enrolled"}, store.EdgeEvent{At: ago(-time.Hour).Unix(), What: "went dark"}),
		node("pi-attic", false, nil, store.EdgeEvent{At: ago(2 * time.Hour).Unix(), What: "enrolled"}),
		node("pi-shed", false, nil, store.EdgeEvent{At: ago(4 * time.Hour).Unix(), What: "went dark"}),
	}
	r := Build(in)
	var got []string
	for _, e := range r.Changed.Events {
		got = append(got, e.Node+" "+e.What)
	}
	require.Equal(t, []string{"pi-garage heard again", "pi-attic enrolled", "pi-garage went dark", "pi-shed went dark"}, got)
	s := section(t, r, "WHAT CHANGED")
	require.Equal(t, "2 went dark, 1 enrolled, 1 heard again", s.Lines[0].Text)
	require.Equal(t, "11:00  pi-garage  heard again", s.Lines[1].Text)
	require.Zero(t, r.Changed.More)
}

func TestWhatChangedShowsTheNewestTenAndSaysHowManyMore(t *testing.T) {
	in := base()
	in.Window = 8 * time.Hour
	var ev []store.EdgeEvent
	for i := 0; i < 34; i++ {
		ev = append(ev, store.EdgeEvent{At: ago(time.Duration(i+1) * time.Minute).Unix(), What: fmt.Sprint("tagged ", i)})
	}
	in.Nodes = []store.EdgeNode{node("pi", false, nil, ev...)}
	r := Build(in)
	require.Len(t, r.Changed.Events, 10)
	require.Equal(t, 24, r.Changed.More)
	s := section(t, r, "WHAT CHANGED")
	require.Equal(t, "24 more: roger edge events --since 8h", s.Lines[len(s.Lines)-1].Text)
	require.Contains(t, s.Lines[0].Text, "and 28 other kinds")
}

func TestAQuietWindowSaysNothingChanged(t *testing.T) {
	require.Equal(t, []Line{{Text: "nothing changed"}}, section(t, Build(base()), "WHAT CHANGED").Lines)
}

// §6 top offenders

func TestTheDevicesThatRaisedTheMostCallsMostFirst(t *testing.T) {
	in := base()
	for node, n := range map[string]int{"pi-garage": 6, "pi-attic": 2, "pi-shed": 1, "pi-b": 2, "pi-a": 2} {
		for i := 0; i < n; i++ {
			in.History = append(in.History, raise(node, time.Duration(i+1)*time.Hour))
		}
	}
	for i := 0; i < 2; i++ {
		r := Build(in)
		var got []string
		for _, o := range r.MostCalls {
			got = append(got, fmt.Sprint(o.Node, " ", o.Calls))
		}
		require.Equal(t, []string{"pi-garage 6", "pi-a 2", "pi-attic 2", "pi-b 2", "pi-shed 1"}, got, "a tie is broken by name")
		require.Zero(t, r.MoreCalls)
	}
	for _, n := range []string{"x", "y", "z"} {
		in.History = append(in.History, raise(n, time.Hour))
	}
	r := Build(in)
	require.Len(t, r.MostCalls, 5)
	require.Equal(t, 3, r.MoreCalls)
	s := section(t, r, "MOST CALLS")
	require.Equal(t, "pi-garage  6", s.Lines[0].Text)
	require.Equal(t, "and 3 more", s.Lines[5].Text)
}

func TestNoCallsRaisedIsSaid(t *testing.T) {
	require.Equal(t, []Line{{Text: "no calls raised"}}, section(t, Build(base()), "MOST CALLS").Lines)
}

func TestDeadAirIsTheMinutesDarkWhileSomebodyWasJudging(t *testing.T) {
	in := base()
	in.Nodes = []store.EdgeNode{node("pi-garage", false, nil), node("pi-attic", false, nil)}
	in.Samples = nil
	for i := 600; i > 0; i-- {
		st := edge.StateAir
		if i > 510 {
			st = edge.StateDark
		}
		in.Samples = append(in.Samples, edge.StateSample{At: ago(time.Duration(i)*time.Minute - 20*time.Second).Unix(),
			States: map[string]edge.UnitState{"n_pi-garage": st, "n_pi-attic": edge.StateAir}})
	}
	r := Build(in)
	require.Len(t, r.DeadAir, 1, "a device with no dead air is not listed")
	o := r.DeadAir[0]
	require.Equal(t, "pi-garage", o.Node)
	require.Equal(t, 90*60, o.DeadAirS)
	require.Equal(t, 85, *o.OnAirPct)
	require.Equal(t, "pi-garage  1h 30m  on the air 85% of the watched time", section(t, r, "DEAD AIR").Lines[0].Text)
}

func TestAGapInJudgingIsNotDeadAir(t *testing.T) {
	in := base()
	in.Nodes = []store.EdgeNode{node("pi-garage", false, nil)}
	dark := map[string]edge.UnitState{"n_pi-garage": edge.StateDark}
	in.Samples = []edge.StateSample{{At: ago(6 * time.Hour).Unix(), States: dark}, {At: ago(time.Hour).Unix(), States: dark}, {At: ago(20 * time.Second).Unix(), States: map[string]edge.UnitState{"n_pi-garage": edge.StateAir}}}
	r := Build(in)
	require.Equal(t, 120, r.DeadAir[0].DeadAirS, "two judged minutes, not five hours")
}

func TestNoDeadAirIsSaid(t *testing.T) {
	require.Equal(t, []Line{{Text: "no dead air"}}, section(t, Build(base()), "DEAD AIR").Lines)
}

func TestMoreThanFiveDarkDevicesAreCounted(t *testing.T) {
	in := base()
	st := map[string]edge.UnitState{}
	for i := 0; i < 7; i++ {
		in.Nodes = append(in.Nodes, node(fmt.Sprint("pi-", i), false, nil))
		st[fmt.Sprint("n_pi-", i)] = edge.StateDark
	}
	in.Samples = judged(10, st)
	r := Build(in)
	require.Len(t, r.DeadAir, 5)
	require.Equal(t, 2, r.MoreDeadAir)
	require.Equal(t, "pi-0", r.DeadAir[0].Node)
	require.Equal(t, "and 2 more", section(t, r, "DEAD AIR").Lines[5].Text)
}

func TestARemovedDeviceStillOwnsItsCalls(t *testing.T) {
	in := base()
	in.Nodes = []store.EdgeNode{node("pi-here", false, nil)}
	for i := 0; i < 4; i++ {
		in.History = append(in.History, raise("pi-old", time.Duration(i+1)*time.Hour))
	}
	in.History = append(in.History, raise("pi-here", time.Hour))
	r := Build(in)
	require.Equal(t, Offender{NodeID: "n_pi-old", Node: "pi-old", Calls: 4, Removed: true}, r.MostCalls[0])
	require.False(t, r.MostCalls[1].Removed)
	require.Equal(t, "pi-old  4  (removed)", section(t, r, "MOST CALLS").Lines[0].Text)
}

// §7 model coverage

func TestEachModelIsListedWithTheLiveDevicesThatCarryIt(t *testing.T) {
	in := base()
	in.Nodes = []store.EdgeNode{
		node("a", false, []string{"qwen3", "whisper"}), node("b", false, []string{"qwen3"}), node("c", false, []string{"qwen3", "qwen3"}),
		node("d", true, []string{"qwen3", "kokoro"}), node("e", true, []string{"kokoro"}),
	}
	in.Dark = map[string]bool{"n_d": true, "n_e": true}
	r := Build(in)
	require.Equal(t, []Model{
		{Name: "kokoro", Live: 0, Carriers: 2, Mark: "OFF AIR"},
		{Name: "whisper", Live: 1, Carriers: 1, Mark: "ONE DEVICE"},
		{Name: "qwen3", Live: 3, Carriers: 4},
	}, r.Models)
	s := section(t, r, "MODEL COVERAGE")
	require.Equal(t, Line{Text: "kokoro  0 of 2 devices  OFF AIR", Alarm: true}, s.Lines[0])
	require.Equal(t, Line{Text: "whisper  1 device  ONE DEVICE"}, s.Lines[1], "a risk, not an alarm")
	require.Equal(t, Line{Text: "qwen3  3 of 4 devices"}, s.Lines[2])
}

func TestAnEdgeWithNoModelSaysSo(t *testing.T) {
	require.Equal(t, []Line{{Text: "no models on the air"}}, section(t, Build(base()), "MODEL COVERAGE").Lines)
}

func TestALongListOfModelsIsCutAndTheOnesAtRiskKept(t *testing.T) {
	in := base()
	var all []string
	for i := 0; i < 38; i++ {
		all = append(all, fmt.Sprintf("model-%02d", i))
	}
	in.Nodes = []store.EdgeNode{node("a", false, append([]string{"solo-1", "solo-2"}, all...)), node("b", false, all)}
	r := Build(in)
	require.Len(t, r.Models, 10)
	require.Equal(t, "solo-1", r.Models[0].Name)
	require.Equal(t, "solo-2", r.Models[1].Name)
	require.Equal(t, 30, r.MoreModels)
	require.Equal(t, "and 30 more", section(t, r, "MODEL COVERAGE").Lines[10].Text)
}

func TestANameADeviceChoseCannotBreakTheReport(t *testing.T) {
	in := base()
	bad := "evil\n\x1b[31mred\x07" + strings.Repeat("x", 500)
	in.Nodes = []store.EdgeNode{node("a", false, []string{bad})}
	a := raise(bad, time.Hour)
	in.History = []edge.Alert{a}
	in.Standing = []edge.TroubleCall{call(bad, time.Hour)}
	r := Build(in)
	require.Len(t, []rune(r.Models[0].Name), 64)
	require.True(t, strings.HasPrefix(r.Models[0].Name, "evil[31mred"))
	for _, s := range r.Sections {
		for _, l := range s.Lines {
			require.NotRegexp(t, regexp.MustCompile(`[\x00-\x1f\x7f]`), l.Text)
		}
	}
	require.Len(t, []rune(r.Calls.Oldest.Node), 64)
	require.Len(t, []rune(r.MostCalls[0].Node), 64)
}

// §8 and §11: the shape every face draws

func TestTheSectionsComeInAFixedOrder(t *testing.T) {
	var got []string
	for _, s := range Build(base()).Sections {
		got = append(got, s.Title)
	}
	require.Equal(t, []string{"FRESHNESS", "STANDING CALLS", "ALERT HEALTH", "WHAT CHANGED", "MOST CALLS", "DEAD AIR", "MODEL COVERAGE"}, got)
}

func TestTheJSONIsTheSameReportAsData(t *testing.T) {
	in := base()
	in.History = []edge.Alert{raise("pi", time.Hour)}
	b, err := json.Marshal(Build(in))
	require.NoError(t, err)
	var m map[string]any
	require.NoError(t, json.Unmarshal(b, &m))
	require.EqualValues(t, 1, m["schema"])
	require.Equal(t, "2026-11-21T12:00:00Z", m["at"])
	require.Equal(t, "24h", m["window"])
	require.EqualValues(t, 86400, m["window_s"])
	for _, k := range []string{"freshness", "calls", "alert_health", "changed", "most_calls", "dead_air", "models", "sections"} {
		require.Contains(t, m, k)
	}
	require.EqualValues(t, 20, m["freshness"].(map[string]any)["age_s"])
	require.NotContains(t, m["alert_health"], "answer_s")
}

func TestTheReportAndTheSignOffAgree(t *testing.T) {
	in := base()
	in.Nodes = []store.EdgeNode{node("pi-a", false, nil), node("pi-b", false, nil)}
	in.Samples = judged(30, map[string]edge.UnitState{"n_pi-a": edge.StateDark, "n_pi-b": edge.StateAir})
	in.History = []edge.Alert{raise("pi-a", time.Hour), raise("pi-b", 2*time.Hour), raise("pi-b", 3*time.Hour), clear("pi-b", time.Hour)}
	r := Build(in)
	so := edge.SignOffOf(in.History, in.Samples, in.Now, in.Window)
	require.Equal(t, so.Raised, r.Health.Raised)
	require.Equal(t, so.Cleared, r.Health.Cleared)
	require.Equal(t, so.Loudest, r.MostCalls[0].Node)
	require.Equal(t, so.LoudestCount, r.MostCalls[0].Calls)
	require.Equal(t, int(so.DeadAir["n_pi-a"].Seconds()), r.DeadAir[0].DeadAirS)
}

func TestReadingAFullRecordStaysQuick(t *testing.T) {
	in := Input{Now: noon, Window: 24 * time.Hour}
	states := map[string]edge.UnitState{}
	for i := 0; i < 300; i++ {
		name := fmt.Sprint("pi-", i)
		in.Nodes = append(in.Nodes, node(name, false, []string{"qwen3", fmt.Sprint("m", i%40)}))
		states["n_"+name] = edge.StateAir
	}
	in.Samples = judged(1440, states)
	for i := 0; i < 10000; i++ {
		a := raise(fmt.Sprint("pi-", i%300), time.Duration(i)*8*time.Second)
		a.Firing = i%2 == 0
		in.History = append(in.History, a)
	}
	start := time.Now()
	r := Build(in)
	require.Less(t, time.Since(start), time.Second)
	require.Equal(t, 5000, r.Health.Raised)
}

func TestSpansReadTheWayAnOperatorSaysThem(t *testing.T) {
	for d, want := range map[time.Duration]string{0: "0s", 20 * time.Second: "20s", 119 * time.Second: "1m", 14 * time.Minute: "14m", 3 * time.Hour: "3h",
		90 * time.Minute: "1h 30m", 370 * time.Minute: "6h 10m", 30 * time.Hour: "30h", 72 * time.Hour: "3d", -time.Second: "0s"} {
		require.Equal(t, want, Span(d), d.String())
	}
}

func TestTwoDevicesOfOneNameKeepTheirOrderAndAZeroSpanIsNoDeadAir(t *testing.T) {
	in := base()
	a, b := raise("pi", time.Hour), raise("pi", time.Hour)
	a.NodeID, b.NodeID = "n_2", "n_1"
	in.History = []edge.Alert{a, b}
	// two samples in the same second: the first stands for no time at all
	dark := map[string]edge.UnitState{"n_x": edge.StateDark}
	in.Samples = []edge.StateSample{{At: ago(time.Minute).Unix(), States: dark}, {At: ago(time.Minute).Unix(), States: map[string]edge.UnitState{"n_x": edge.StateAir}}}
	r := Build(in)
	require.Equal(t, "n_1", r.MostCalls[0].NodeID)
	require.Equal(t, "n_2", r.MostCalls[1].NodeID)
	require.Empty(t, r.DeadAir)
}

// An event from another day carries its date: "22:00" under today's "20:58" reads as later today.
func TestAnEventFromAnotherDaySaysWhichDay(t *testing.T) {
	in := base()
	in.Nodes = []store.EdgeNode{node("pi", false, nil,
		store.EdgeEvent{At: ago(time.Hour).Unix(), What: "tagged"}, store.EdgeEvent{At: ago(14 * time.Hour).Unix(), What: "enrolled"})}
	s := section(t, Build(in), "WHAT CHANGED")
	require.Equal(t, "11:00  pi  tagged", s.Lines[1].Text)
	require.Equal(t, "Nov 20 22:00  pi  enrolled", s.Lines[2].Text)
}

// Review 2026-11-21: the newest sample stood for a whole minute, so an hour judged every minute
// read "watched 1h 1m of 1h".
func TestWatchedTimeNeverExceedsTheWindow(t *testing.T) {
	in := base()
	in.Window = time.Hour
	in.Samples = nil
	for i := 60; i >= 0; i-- {
		in.Samples = append(in.Samples, edge.StateSample{At: ago(time.Duration(i) * time.Minute).Unix(), States: map[string]edge.UnitState{"n_pi": edge.StateDark}})
	}
	r := Build(in)
	require.Equal(t, 3600, r.Fresh.WatchedS)
	require.Contains(t, text(r), "watched 1h of 1h")
	require.Equal(t, 3600, r.DeadAir[0].DeadAirS)
}

// Review 2026-11-21: the timeline folds a run of the same event into one line with a count, and
// the report dropped the count.
func TestARunOfTheSameEventKeepsItsCount(t *testing.T) {
	in := base()
	var ev []store.EdgeEvent
	for i := 0; i < 34; i++ {
		ev = append(ev, store.EdgeEvent{At: ago(time.Duration(i+1) * time.Minute).Unix(), What: "went dark"})
	}
	in.Nodes = []store.EdgeNode{node("pi", false, nil, ev...)}
	r := Build(in)
	s := section(t, r, "WHAT CHANGED")
	require.Equal(t, "34 went dark", s.Lines[0].Text)
	require.Equal(t, "11:59  pi  went dark  ×34", s.Lines[1].Text)
	require.Len(t, s.Lines, 2)
}

// Review 2026-11-21: a C1 control (U+009B is CSI on some terminals), a bidi override and a
// zero-width rune in a name reached the screen.
func TestCleanDropsEveryControlAndFormatRune(t *testing.T) {
	require.Equal(t, "ab[31mcdef", Clean("a\u009bb[31mc\u202ed\u200be\x7ff\x00"))
	require.Equal(t, "pi-garage", Clean("pi-garage"))
	require.Equal(t, "été 車", Clean("été 車"), "letters of any script stay")
}

// Review 2026-11-21: never judged, the JSON still carried zero counts.
func TestANeverJudgedReportCarriesNoFigureAsDataEither(t *testing.T) {
	b, err := json.Marshal(Build(Input{Now: noon, Window: time.Hour}))
	require.NoError(t, err)
	var m map[string]any
	require.NoError(t, json.Unmarshal(b, &m))
	for _, k := range []string{"calls", "alert_health", "changed", "most_calls", "dead_air", "models"} {
		require.NotContains(t, m, k)
	}
	require.Equal(t, map[string]any{"never": true, "stale": true}, m["freshness"])
	require.Contains(t, m, "sections")
	require.EqualValues(t, 1, m["schema"])
}

// Review 2026-11-21: a history of nothing but damaged lines is a record, not "never judged".
func TestAHistoryOfOnlyDamagedLinesIsNotNeverJudged(t *testing.T) {
	r := Build(Input{Now: noon, Window: time.Hour, Skipped: 3})
	require.False(t, r.Fresh.Never)
	require.Contains(t, text(r), "3 lines of the record could not be read")
}

// Review 2026-11-21: two devices of one name flapping on one rule swapped places between reads.
func TestFlappingTiesKeepTheirOrder(t *testing.T) {
	in := base()
	for i := 0; i < 3; i++ {
		for _, id := range []string{"n_2", "n_1"} {
			a := raise("pi", time.Duration(i+1)*time.Hour)
			a.NodeID = id
			in.History = append(in.History, a)
		}
	}
	for i := 0; i < 3; i++ { // and a second rule on one of them
		a := raise("pi", time.Duration(i+1)*time.Hour)
		a.NodeID, a.RuleID, a.Metric, a.Threshold = "n_1", "r_disk", edge.MetricDisk, 90
		in.History = append(in.History, a)
	}
	for i := 0; i < 20; i++ {
		f := Build(in).Health.Flapping
		require.Equal(t, []string{"n_1 cpu_temp > 85", "n_2 cpu_temp > 85", "n_1 disk > 90"},
			[]string{f[0].NodeID + " " + f[0].Rule, f[1].NodeID + " " + f[1].Rule, f[2].NodeID + " " + f[2].Rule})
	}
}

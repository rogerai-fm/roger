package edgeboard

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"rogerai.fm/roger/v7/internal/edge"
	"rogerai.fm/roger/v7/internal/edgescene"
	"rogerai.fm/roger/v7/internal/store"
)

func f(v float64) *float64 { return &v }

// fleet is a small Edge with one of everything the rules look at.
func fleet() []Device {
	return []Device{
		{ID: "hub", Name: "roggentoo", Kind: "machine", Hub: true, State: edgescene.Air, Model: "gemma-3", Seen: 900, Load: f(2), Temp: f(50)},
		{ID: "a", Name: "pi-01", Kind: "board", State: edgescene.Air, Tags: []string{"barn", "gate"}, Seen: 800, Load: f(1), Temp: f(85)},
		{ID: "b", Name: "pi-02", Kind: "board", State: edgescene.Dark, Tags: []string{"gate"}, Seen: 100},
		{ID: "c", Name: "mac", Kind: "machine", State: edgescene.Heard, Seen: 700, Model: "qwen"},
		{ID: "d", Name: "pixel", Kind: "phone", State: edgescene.Trouble, Seen: 850, Temp: f(91),
			Call: &edge.TroubleCall{NodeID: "d", RuleID: "r1", When: "cpu temp over 85", Since: time.Minute}},
		{ID: "e", Name: "pi-09", Kind: "board", State: edgescene.NewDark, Seen: 600,
			Call: &edge.TroubleCall{NodeID: "e", RuleID: "r2", When: "offline", Since: time.Hour}},
		{ID: "n", Name: "newcomer", Kind: "device", State: edgescene.Near},
		{Name: "hermes", Kind: "roger", Roger: true, State: edgescene.Air, Model: "gemma-3"},
	}
}

func names(devs []Device, order []int) []string {
	out := make([]string, len(order))
	for i, at := range order {
		out[i] = devs[at].Name
	}
	return out
}

func TestLargeIsMoreThanTwentyFourDevices(t *testing.T) {
	// members counts every device but this machine.
	for _, c := range []struct {
		members, nearby int
		want            bool
	}{{0, 0, false}, {23, 0, false}, {24, 0, true}, {256, 0, true}, {20, 3, false}, {20, 4, true}} {
		require.Equal(t, c.want, Large(c.members, c.nearby), "%d members, %d nearby", c.members, c.nearby)
	}
}

func TestParseTakesTheListedWordsAndNothingElse(t *testing.T) {
	s, err := ParseSort("")
	require.NoError(t, err)
	require.Equal(t, SortStatus, s)
	s, err = ParseSort("last seen")
	require.NoError(t, err)
	require.Equal(t, SortSeen, s)
	_, err = ParseSort("price")
	require.EqualError(t, err, "the sort is one of status, name, kind or last seen")

	g, err := ParseGroup("tag")
	require.NoError(t, err)
	require.Equal(t, GroupTag, g)
	_, err = ParseGroup("owner")
	require.EqualError(t, err, "the grouping is one of status, kind, tag or none")

	tint, err := ParseTint("heat")
	require.NoError(t, err)
	require.Equal(t, TintHeat, tint)
	_, err = ParseTint("rainbow")
	require.EqualError(t, err, "the tint is one of state, heat or load")

	for _, ok := range []string{"s", "m", "l"} {
		require.NoError(t, CheckSize(ok))
	}
	for _, bad := range []string{"", "xl", "0", "S;rm", "S", "auto"} {
		require.EqualError(t, CheckSize(bad), "the size is one of s, m or l", bad)
	}
	require.NoError(t, CheckFilter(strings.Repeat("a", MaxFilter)))
	require.EqualError(t, CheckFilter(strings.Repeat("a", MaxFilter+1)), "the filter is at most 200 characters")
	require.EqualError(t, CheckFilter(strings.Repeat("é", MaxFilter+1)), "the filter is at most 200 characters")
	require.NoError(t, CheckFilter(strings.Repeat("é", MaxFilter)), "characters are counted, not bytes")
}

func TestFilterWordsMatchNameKindStateTagAndModel(t *testing.T) {
	devs := fleet()
	for _, c := range []struct {
		filter string
		want   []string
	}{
		{"pi-0", []string{"pi-09", "pi-01", "pi-02"}},
		{"PI-0", []string{"pi-09", "pi-01", "pi-02"}},
		{"board", []string{"pi-09", "pi-01", "pi-02"}},
		{"dark", []string{"pi-09", "pi-02"}}, // "newly dark" holds the word too
		{"tag:barn", []string{"pi-01"}},
		{"tag:gate", []string{"pi-01", "pi-02"}},
		{"tag:ga", nil}, // a tag is matched whole
		{"gemma", []string{"roggentoo", "hermes"}},
		{"pi-0 dark", []string{"pi-09", "pi-02"}},
		{"zzz", nil},
		{".*(a+)+$", nil}, // text, never a pattern
		{"   ", []string{"pixel", "pi-09", "newcomer", "mac", "roggentoo", "pi-01", "pi-02", "hermes"}},
	} {
		got := names(devs, Arrange(devs, Options{Filter: c.filter}))
		if c.want == nil {
			require.Empty(t, got, c.filter)
			continue
		}
		require.Equal(t, c.want, got, c.filter)
	}
}

func TestEachSortHasItsOrderAndItsTieBreak(t *testing.T) {
	devs := fleet()
	for _, c := range []struct {
		sort Sort
		want []string
	}{
		{SortStatus, []string{"pixel", "pi-09", "newcomer", "mac", "roggentoo", "pi-01", "pi-02", "hermes"}},
		{SortName, []string{"mac", "newcomer", "pi-01", "pi-02", "pi-09", "pixel", "roggentoo", "hermes"}},
		{SortKind, []string{"roggentoo", "mac", "pi-01", "pi-02", "pi-09", "pixel", "newcomer", "hermes"}},
		{SortSeen, []string{"newcomer", "pi-02", "pi-09", "mac", "pi-01", "pixel", "roggentoo", "hermes"}},
	} {
		got := names(devs, Arrange(devs, Options{Sort: c.sort, Group: GroupNone}))
		require.Equal(t, c.want, got, SortWords[c.sort])
	}
}

func TestEachGroupingHasItsGroupsInOrder(t *testing.T) {
	devs := fleet()
	words := func(o Options, size string) []string {
		var out []string
		for _, r := range Runs(devs, Arrange(devs, o), o, size) {
			out = append(out, fmt.Sprintf("%s %d", r.Word, len(r.Items)))
		}
		return out
	}
	require.Equal(t, []string{"TROUBLE 1", "NEWLY DARK 1", "NEARBY 1", "HEARD 1", "ON AIR 2", "DARK 1", "ROGERS HERE 1"},
		words(Options{}, "m"))
	require.Equal(t, []string{"NEEDS YOU 2", "NEARBY 1", "HEARD 1", "ON AIR 2", "DARK 1", "ROGERS HERE 1"},
		words(Options{Large: true}, "l"))
	require.Equal(t, []string{"MACHINES 2", "BOARDS 3", "PHONES 1", "DEVICES 1", "ROGERS HERE 1"},
		words(Options{Group: GroupKind}, "m"))
	require.Equal(t, []string{"BARN 1", "GATE 1", "UNTAGGED 5", "ROGERS HERE 1"}, words(Options{Group: GroupTag}, "m"),
		"a device with two tags is drawn once, under its first")
	require.Equal(t, []string{" 8"}, words(Options{Group: GroupNone}, "m"))
	require.Equal(t, []string{" 8"}, words(Options{}, "s"), "size S is one wall")
	require.Empty(t, Runs(devs, nil, Options{}, "m"))
}

func TestCountsLeaveOutTheRogersAndTheNearbyAreNotDevices(t *testing.T) {
	devs := fleet()
	n := Counts(devs)
	require.Equal(t, 2, n[edgescene.Air], "the roger here is not counted")
	require.Equal(t, 1, n[edgescene.Near])
	require.Equal(t, 6, Devices(devs), "not the nearby one, not the roger")
	require.Equal(t, 0, Devices(nil))
}

func TestNumbersAreTheShareOnAirTheModelsAndTheLoad(t *testing.T) {
	n := NumbersOf(fleet())
	require.Equal(t, 33, n.Share) // 2 of 6
	require.Equal(t, 1, n.Models, "gemma-3 once: the heard machine's model is not on the air")
	require.True(t, n.HasLoad)
	require.InDelta(t, 1.5, n.Load, 0.001)
	require.Len(t, n.Loads, 2)
	require.Equal(t, Numbers{}, NumbersOf(nil))
	require.InDelta(t, 2.0, LoadMax(fleet()), 0.001)
	require.InDelta(t, 1.0, LoadMax(nil), 0.001, "never under one")
}

func TestLoudestIsTheFirstCallAndHowManyOthersNeedTheOwner(t *testing.T) {
	devs := fleet()
	at, more := Loudest(devs)
	require.GreaterOrEqual(t, at, 0)
	calls := []edge.TroubleCall{*devs[4].Call, *devs[5].Call}
	edge.SortCalls(calls)
	require.Equal(t, calls[0].NodeID, devs[at].ID)
	require.Equal(t, 1, more)
	at, more = Loudest(devs[:4])
	require.Equal(t, -1, at)
	require.Zero(t, more)
}

func TestTintStepsAReadingAndKeepsTroubleItsOwnColour(t *testing.T) {
	devs := fleet()
	require.Equal(t, TintOwn, TintStep(devs[1], TintState, 2))
	require.Equal(t, TintOwn, TintStep(devs[4], TintHeat, 2), "a firing device stays red under every tint")
	require.Equal(t, TintOwn, TintStep(devs[5], TintLoad, 2))
	require.Equal(t, 0, TintStep(devs[0], TintHeat, 2)) // 50°C
	require.Equal(t, 3, TintStep(devs[1], TintHeat, 2)) // 85°C
	require.Equal(t, 3, TintStep(devs[0], TintLoad, 2)) // the busiest
	require.Equal(t, 2, TintStep(devs[1], TintLoad, 2))
	require.Equal(t, TintNone, TintStep(devs[3], TintHeat, 2), "no reading is dim")
	require.Equal(t, TintNone, TintStep(devs[3], TintLoad, 2))
	cold := Device{State: edgescene.Air, Temp: f(10)}
	require.Equal(t, 0, TintStep(cold, TintHeat, 1), "under the scale is its first step")
}

func TestFormIsACellUnlessTheDeviceNeedsTheOwner(t *testing.T) {
	devs := fleet()
	for _, c := range []struct {
		size           string
		needs, healthy string
	}{{"s", "cell", "cell"}, {"m", "chip", "cell"}, {"l", "card", "cell"}} {
		require.Equal(t, c.needs, Form(devs[4], c.size), c.size)
		require.Equal(t, c.needs, Form(devs[5], c.size), c.size)
		require.Equal(t, c.healthy, Form(devs[1], c.size), c.size)
		require.Equal(t, c.healthy, Form(devs[2], c.size), c.size)
	}
}

func TestStepWalksAListBothWaysAndWraps(t *testing.T) {
	require.Equal(t, SortName, Step(SortStatus, 1, SortCount))
	require.Equal(t, SortSeen, Step(SortStatus, -1, SortCount))
	require.Equal(t, SortStatus, Step(SortSeen, 1, SortCount))
}

func TestArrangingTwoThousandDevicesIsQuick(t *testing.T) {
	devs := make([]Device, 2000)
	for i := range devs {
		devs[i] = Device{ID: fmt.Sprint(i), Name: fmt.Sprintf("pi-%04d", (i*7919)%2000), Kind: []string{"board", "machine", "phone"}[i%3],
			State: edgescene.State(i % int(edgescene.Count)), Tags: []string{[]string{"barn", "gate"}[i%2]}, Seen: int64(i)}
	}
	o := Options{Filter: "pi- tag:barn", Sort: SortName, Group: GroupKind}
	start := time.Now()
	order := Arrange(devs, o)
	runs := Runs(devs, order, o, "m")
	require.Less(t, time.Since(start), 100*time.Millisecond)
	require.Len(t, order, 1000)
	require.Len(t, runs, 3)
}

func TestWhyIsTheReadingThatCrossedOrHowLongDark(t *testing.T) {
	now := time.Unix(1000, 0)
	hot := Device{State: edgescene.Trouble, Call: &edge.TroubleCall{Metric: edge.MetricCPUTemp, Value: 91, When: "cpu_temp > 85"}}
	require.Equal(t, edge.FormatValue(edge.MetricCPUTemp, 91), Why(hot, now))
	worded := Device{State: edgescene.Trouble, Call: &edge.TroubleCall{When: "disk over 90"}}
	require.Equal(t, "disk over 90", Why(worded, now))
	require.Equal(t, "dark "+edge.Age(400*time.Second), Why(Device{State: edgescene.NewDark, Seen: 600}, now))
	require.Equal(t, "dark", Why(Device{State: edgescene.NewDark}, now))
	require.Equal(t, "", Why(Device{State: edgescene.Air}, now))
	require.Equal(t, "", Why(Device{State: edgescene.Trouble}, now), "no call, no reason")
}

func TestReadingIsWhatTheDeviceLastSaid(t *testing.T) {
	require.Equal(t, "load 1.00 · "+edge.FormatValue(edge.MetricCPUTemp, 85), Reading(fleet()[1]))
	require.Equal(t, edge.FormatValue(edge.MetricCPUTemp, 91), Reading(fleet()[4]))
	require.Equal(t, "load 0.50", Reading(Device{Load: f(0.5)}))
	require.Equal(t, "", Reading(Device{}))
}

func TestTheHeaderCountsEveryStateOnce(t *testing.T) {
	seen := map[edgescene.State]bool{}
	for _, st := range HeaderOrder {
		seen[st] = true
	}
	require.Len(t, seen, int(edgescene.Count))
	require.Equal(t, edgescene.Air, HeaderOrder[0])
	require.Equal(t, edgescene.Near, HeaderOrder[len(HeaderOrder)-1], "the nearby are said last: they are not on the Edge")
}

// Review 2026-11-22: the terminal and the console each worked out a device's model and reading in
// their own way, so a claimed serve matched a model filter in the console only. One definition.
func TestServedIsTheFirstVerifiedServeNeverAClaim(t *testing.T) {
	verified := []store.EdgeCap{{Name: string(edge.Serve), State: string(edge.Verified)}}
	claimed := []store.EdgeCap{{Name: string(edge.Serve), State: "CLAIMED"}}
	require.Equal(t, "", Served(nil))
	require.Equal(t, "", Served([]store.EdgeInstance{{Bands: []string{"gemma"}, Caps: claimed}}), "a claimed serve is not on air")
	require.Equal(t, "", Served([]store.EdgeInstance{{Caps: verified}}), "a serve with no model names none")
	require.Equal(t, "llama", Served([]store.EdgeInstance{{Bands: []string{"gemma"}, Caps: claimed}, {Bands: []string{"llama", "phi"}, Caps: verified}}))
}

func TestNewestIsTheLatestReading(t *testing.T) {
	old, late := &store.EdgeResources{ReadAt: 5}, &store.EdgeResources{ReadAt: 9}
	require.Nil(t, Newest(nil))
	require.Nil(t, Newest([]store.EdgeInstance{{}}))
	require.Same(t, late, Newest([]store.EdgeInstance{{Resources: old}, {Resources: late}, {}}))
}

// console_parity.feature section 5: the hottest device is the terminal's and the console's.
func TestHottestIsTheHighestTemperatureRead(t *testing.T) {
	a, b := 61.0, 88.5
	require.Equal(t, -1, Hottest(nil))
	require.Equal(t, -1, Hottest([]Device{{Name: "no reading"}}))
	require.Equal(t, 2, Hottest([]Device{{Temp: &a}, {}, {Temp: &b}, {Temp: &a}}))
}

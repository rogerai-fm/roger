package webui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"rogerai.fm/roger/v7/internal/edge"
	"rogerai.fm/roger/v7/internal/edgeboard"
	"rogerai.fm/roger/v7/internal/edgescene"
	"rogerai.fm/roger/v7/internal/store"
)

// features/edge/console_board.feature: a large Edge is the terminal's board in the console. The
// route arranges with internal/edgeboard, the rules the terminal arranges with, and the browser's
// script only lays out what it is sent.

// boardFleet enrolls n devices besides this machine ("hub"): boards named pi-001.., every tenth a
// machine, with a few dark, one hot and one newly dark, and tags on the first four.
func boardFleet(t *testing.T, n int) (EdgeHooks, time.Time) {
	t.Helper()
	now := time.Now()
	fleet := edge.NewFleet(store.NewMem(), "acct-1")
	lan := []store.EdgeTransport{{Kind: "lan", Addr: "10.0.0.2:8791", Fingerprint: strings.Repeat("ab", 32)}}
	enroll := func(node store.EdgeNode) {
		_, err := fleet.Enroll(node)
		require.NoError(t, err)
	}
	enroll(store.EdgeNode{ID: "n_hub", Name: "hub", Kind: "host", Presence: "VERIFIED", LastSeen: now.Unix(), Transports: lan})
	load, temp := 1.5, 62.0
	for i := 1; i <= n; i++ {
		node := store.EdgeNode{ID: fmt.Sprintf("n_%03d", i), Name: fmt.Sprintf("pi-%03d", i), Kind: "board", Presence: "VERIFIED",
			LastSeen: now.Unix() - 3, Transports: lan,
			Instances: []store.EdgeInstance{{Name: "roger", Bands: []string{"gemma-3-27b"},
				Caps: []store.EdgeCap{{Name: string(edge.Serve), State: string(edge.Verified)}}, Resources: &store.EdgeResources{CPULoad1: &load, CPUTempC: &temp, ReadAt: now.Unix()}}}}
		switch {
		case i%10 == 0:
			node.Kind, node.Name = "host", fmt.Sprintf("mac-%03d", i)
		case i%7 == 0:
			node.Presence, node.LastSeen = string(edge.PresenceDark), now.Add(-48*time.Hour).Unix()
		}
		switch i {
		case 1, 2:
			node.Tags = []string{"barn", "gate"}
		case 3, 4:
			node.Tags = []string{"gate"}
		case 5:
			node.Presence, node.LastSeen = string(edge.PresenceDark), now.Add(-9*time.Minute).Unix()
		}
		enroll(node)
	}
	calls := []edge.TroubleCall{{RuleID: "offline", NodeID: "n_005", Metric: edge.MetricOffline, When: "offline > 5", Value: 9, Since: 9 * time.Minute}}
	if n >= 6 {
		calls = append(calls, edge.TroubleCall{RuleID: "cpu_temp", NodeID: "n_006", Metric: edge.MetricCPUTemp, When: "cpu_temp > 85", Value: 91, Threshold: 85, Since: time.Minute})
	}
	return EdgeHooks{Fleet: fleet, Self: "hub", Floor: func(time.Time) EdgeFloor { return EdgeFloor{Calls: calls} }}, now
}

func boardGet(t *testing.T, h EdgeHooks, query string) (int, edgeBoardJSON, string) {
	t.Helper()
	srv, token := reportServer(t, h)
	code, body := reportDo(t, "GET", srv.URL+"/api/edge/board"+query, token)
	var b edgeBoardJSON
	if code == 200 {
		require.NoError(t, json.Unmarshal([]byte(body), &b), body)
	}
	return code, b, body
}

func boardNames(b edgeBoardJSON) []string {
	var out []string
	for _, g := range b.Groups {
		for _, d := range g.Devices {
			out = append(out, d.Name)
		}
	}
	return out
}

// §1: the console draws the board for the Edge the terminal draws it for.
func TestTheConsoleDrawsTheBoardForTheEdgeTheTerminalDrawsItFor(t *testing.T) {
	for _, c := range []struct {
		devices int // with this machine
		large   bool
	}{{1, false}, {24, false}, {25, true}, {257, true}} {
		h, _ := boardFleet(t, c.devices-1)
		sc := sceneOf(t, h)
		require.Equal(t, c.large, sc.Large, "%d devices", c.devices)
		require.Equal(t, edgeboard.Large(c.devices-1, 0), sc.Large, "one rule, the terminal's")
		if c.large {
			require.Empty(t, sc.Devices, "the board replaces the sprites: none is sent")
		} else {
			require.Len(t, sc.Devices, c.devices)
		}
		require.Equal(t, c.devices, sc.Total)
	}
}

// §1: the nearby and the rogers here. §2: the header is the terminal's.
func TestTheBoardsHeaderCountsTheWholeEdgeInTheTerminalsOrder(t *testing.T) {
	h, _ := boardFleet(t, 256)
	h.Candidates = func() []store.EdgeNode {
		return []store.EdgeNode{{ID: "c1", Name: "new-1", Kind: "board"}, {ID: "c2", Name: "new-2", Kind: "board"},
			{ID: "c3", Name: "new-3", Kind: "board"}, {ID: "c4", Name: "new-4", Kind: "board"}}
	}
	h.Household = func() []edge.Instance { return []edge.Instance{{Name: "roger-1"}, {Name: "scout", Agent: true}} }
	code, b, body := boardGet(t, h, "")
	require.Equal(t, 200, code, body)
	require.Equal(t, 257, b.Total, "the rogers and the nearby are not devices")
	require.Equal(t, "257 devices", b.TotalWords)
	require.Equal(t, "", b.ShownWords, "no filter, nothing to say")

	var states []string
	sum := 0
	for _, c := range b.Counts {
		states = append(states, c.State)
		st := edgescene.State(indexOf(edgescene.Names[:], c.State))
		require.Equal(t, st.Cell(false, false), c.Cell, "every count carries its state's shape")
		require.Equal(t, edgescene.Words[st], c.Word)
		require.Positive(t, c.N, "a state with no device is left out")
		if c.State != "near" {
			sum += c.N
		}
	}
	require.Equal(t, []string{"air", "trouble", "newdark", "dark", "near"}, states, "the terminal's order")
	require.Equal(t, 257, sum)

	last := b.Groups[len(b.Groups)-1]
	require.Equal(t, edgeboard.WordRogers, last.Word)
	require.Equal(t, 2, last.Count)
	var near *edgeBoardGroup
	for i := range b.Groups {
		if b.Groups[i].Word == "NEARBY" {
			near = &b.Groups[i]
		}
	}
	require.NotNil(t, near, "the nearby are drawn in their own group")
	require.Equal(t, 4, near.Count)
	require.Equal(t, "near", near.State)
}

func TestAFilterDoesNotChangeTheHeadersCounts(t *testing.T) {
	h, _ := boardFleet(t, 256)
	_, all, _ := boardGet(t, h, "")
	code, b, body := boardGet(t, h, "?filter=dark")
	require.Equal(t, 200, code, body)
	require.Equal(t, all.Counts, b.Counts)
	require.Equal(t, 257, b.Total)
	require.Less(t, b.Shown, 257)
	require.Equal(t, fmt.Sprintf("%d of 257", b.Shown), b.ShownWords)
	require.Equal(t, "dark", b.Filter)
}

// §3: the three sizes.
func TestEachSizeDrawsTheTerminalsVocabulary(t *testing.T) {
	h, _ := boardFleet(t, 256)
	forms := func(size string) map[string]int {
		code, b, body := boardGet(t, h, "?size="+size)
		require.Equal(t, 200, code, body)
		require.Equal(t, size, b.Size)
		out := map[string]int{}
		for _, g := range b.Groups {
			for _, d := range g.Devices {
				out[d.Form]++
			}
		}
		return out
	}
	require.Equal(t, map[string]int{"cell": 257}, forms("s"))
	require.Equal(t, map[string]int{"chip": 2, "cell": 255}, forms("m"))
	require.Equal(t, map[string]int{"card": 2, "cell": 255}, forms("l"))

	_, b, _ := boardGet(t, h, "?size=l")
	require.Equal(t, edgeboard.WordNeedsYou, b.Groups[0].Word)
	card := b.Groups[0].Devices
	require.Len(t, card, 2)
	by := map[string]edgeBoardDev{card[0].Name: card[0], card[1].Name: card[1]}
	require.Equal(t, edge.FormatValue(edge.MetricCPUTemp, 91), by["pi-006"].Why)
	require.Contains(t, by["pi-006"].Reading, "load 1.50", "a card carries its reading")
	require.Equal(t, "dark 9m", by["pi-005"].Why)
	require.Equal(t, "", by["pi-005"].Reading, "a reading from before it went dark is not a reading")
}

func TestTheSizeIsTheTerminalsSavedSize(t *testing.T) {
	h, _ := boardFleet(t, 30)
	saved := ""
	h.BoardSize = func() string { return saved }
	h.SaveBoardSize = func(size string) error {
		if size == "auto" {
			size = ""
		}
		saved = size
		return nil
	}
	srv, token := reportServer(t, h)
	post := func(body string) (int, string) {
		req, err := http.NewRequest("POST", srv.URL+"/api/edge/board/size", bytes.NewBufferString(body))
		require.NoError(t, err)
		req.Header.Set("X-Roger-Token", token)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer res.Body.Close()
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(res.Body)
		return res.StatusCode, buf.String()
	}
	get := func(query string) edgeBoardJSON {
		code, body := reportDo(t, "GET", srv.URL+"/api/edge/board"+query, token)
		require.Equal(t, 200, code, body)
		var b edgeBoardJSON
		require.NoError(t, json.Unmarshal([]byte(body), &b))
		return b
	}

	// No size saved: the console picks one from the page's width and says so.
	b := get("?size=m&auto=1")
	require.Equal(t, "", b.SavedSize)
	require.Equal(t, "size M · auto", b.SizeWords)
	b = get("")
	require.Equal(t, "m", b.Size, "with nothing asked and nothing saved it is M")

	code, body := post(`{"size":"s"}`)
	require.Equal(t, 200, code, body)
	require.Equal(t, "s", saved, "the terminal's [3] EDGE opens at this size")
	b = get("")
	require.Equal(t, "s", b.Size)
	require.Equal(t, "s", b.SavedSize)
	require.Equal(t, "size S", b.SizeWords)

	code, _ = post(`{"size":"auto"}`)
	require.Equal(t, 200, code)
	require.Equal(t, "", saved, "auto clears the saved size")

	for _, bad := range []string{`{"size":"xl"}`, `{"size":""}`, `{"size":"S;rm"}`, `{`, ``} {
		code, _ = post(bad)
		require.Equal(t, 400, code, bad)
	}
	require.Equal(t, "", saved, "a refused size saves nothing")

	// A read never saves, and a write is never a GET.
	code, _ = reportDo(t, "GET", srv.URL+"/api/edge/board/size", token)
	require.Equal(t, 405, code)
	req, err := http.NewRequest("POST", srv.URL+"/api/edge/board/size", bytes.NewBufferString(`{"size":"s"}`))
	require.NoError(t, err)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	res.Body.Close()
	require.Equal(t, 403, res.StatusCode, "no token, no write")

	h.SaveBoardSize = nil
	srv3, token3 := reportServer(t, h)
	code, _ = reportDo(t, "POST", srv3.URL+"/api/edge/board/size", token3)
	require.Equal(t, 501, code)
}

func TestASaveThatFailsSaysSo(t *testing.T) {
	h, _ := boardFleet(t, 30)
	h.SaveBoardSize = func(string) error { return errors.New("the config could not be written") }
	srv, token := reportServer(t, h)
	req, err := http.NewRequest("POST", srv.URL+"/api/edge/board/size", bytes.NewBufferString(`{"size":"m"}`))
	require.NoError(t, err)
	req.Header.Set("X-Roger-Token", token)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(res.Body)
	require.Equal(t, 500, res.StatusCode)
	require.Contains(t, buf.String(), "the config could not be written")
}

// §3, §5, §4 (@security): what is not on the list is refused before anything is read.
func TestTheBoardRefusesWhatIsNotOnItsLists(t *testing.T) {
	h, _ := boardFleet(t, 30)
	read := 0
	floor := h.Floor
	h.Floor = func(now time.Time) EdgeFloor { read++; return floor(now) }
	for _, q := range []string{"size=xl", "size=0", "size=" + url.QueryEscape("S;rm"), "sort=price", "group=owner", "tint=rainbow",
		"auto=yes", "filter=" + strings.Repeat("a", 201)} {
		code, _, body := boardGet(t, h, "?"+q)
		require.Equal(t, 400, code, q+": "+body)
	}
	require.Zero(t, read, "nothing is read for a request that is refused")
	code, _, _ := boardGet(t, h, "?filter="+strings.Repeat("a", 200))
	require.Equal(t, 200, code)
}

// §4, §5, §9: the console's board is the shared rules' arrangement of the same devices.
func TestTheConsoleArrangesWithTheTerminalsRules(t *testing.T) {
	h, now := boardFleet(t, 256)
	s := New(testCtrl(), Options{Edge: h})
	list, err := h.Fleet.List()
	require.NoError(t, err)
	_, devs := s.edgeDevices(list, now)
	require.Len(t, devs, 257)

	for _, filter := range []string{"", "pi-0", "board", "dark", "tag:barn", "gemma", "pi-0 dark", "PI-0", ".*(a+)+$"} {
		for sort := edgeboard.Sort(0); sort < edgeboard.SortCount; sort++ {
			for group := edgeboard.Group(0); group < edgeboard.GroupCount; group++ {
				o := edgeboard.Options{Filter: filter, Sort: sort, Group: group}
				var want []string
				var words []string
				for _, run := range edgeboard.Runs(devs, edgeboard.Arrange(devs, o), o, "m") {
					words = append(words, fmt.Sprintf("%s %d", run.Word, len(run.Items)))
					for _, at := range run.Items {
						want = append(want, devs[at].Name)
					}
				}
				q := url.Values{"filter": {filter}, "sort": {edgeboard.SortWords[sort]}, "group": {edgeboard.GroupWords[group]}}
				code, b, body := boardGet(t, h, "?"+q.Encode())
				require.Equal(t, 200, code, body)
				what := q.Encode()
				require.Equal(t, want, boardNames(b), what)
				var got []string
				for _, g := range b.Groups {
					got = append(got, fmt.Sprintf("%s %d", g.Word, g.Count))
				}
				require.Equal(t, words, got, what)
				require.Equal(t, len(want), b.Shown, what)
			}
		}
	}
}

func TestADeviceWithTwoTagsIsDrawnOnceUnderItsFirst(t *testing.T) {
	h, _ := boardFleet(t, 30)
	_, b, _ := boardGet(t, h, "?group=tag")
	where := map[string][]string{}
	for _, g := range b.Groups {
		for _, d := range g.Devices {
			where[d.Name] = append(where[d.Name], g.Word)
		}
	}
	require.Equal(t, []string{"BARN"}, where["pi-001"])
	require.Equal(t, []string{"GATE"}, where["pi-003"])
	require.Equal(t, []string{"UNTAGGED"}, where["pi-008"])
}

func TestAFilterThatMatchesNothingSaysSo(t *testing.T) {
	h, _ := boardFleet(t, 30)
	code, b, body := boardGet(t, h, "?filter=zzz")
	require.Equal(t, 200, code, body)
	require.Empty(t, b.Groups)
	require.Equal(t, "nothing matches · 31 devices are on your Edge · clear the filter to see them", b.Empty)
	evil := "<img src=x onerror=alert(1)>"
	code, b, body = boardGet(t, h, "?filter="+url.QueryEscape(evil))
	require.Equal(t, 200, code, body)
	require.Equal(t, evil, b.Filter, "the filter comes back as those characters, as JSON text")
	require.NotContains(t, b.Empty, "<img", "and is never put into a sentence")
}

// §6: tint and the numbers.
func TestATintStepsTheCellsAsTheTerminalDoes(t *testing.T) {
	h, now := boardFleet(t, 30)
	s := New(testCtrl(), Options{Edge: h})
	list, _ := h.Fleet.List()
	_, devs := s.edgeDevices(list, now)
	by := map[string]edgeboard.Device{}
	for _, d := range devs {
		by[d.Name] = d
	}
	for tint := edgeboard.Tint(0); tint < edgeboard.TintCount; tint++ {
		code, b, body := boardGet(t, h, "?tint="+edgeboard.TintWords[tint])
		require.Equal(t, 200, code, body)
		require.Equal(t, edgeboard.TintWords[tint], b.Tint)
		for _, g := range b.Groups {
			for _, d := range g.Devices {
				require.Equal(t, edgeboard.TintStep(by[d.Name], tint, edgeboard.LoadMax(devs)), d.Tint, d.Name)
				st := edgescene.State(indexOf(edgescene.Names[:], d.State))
				require.Equal(t, st.Cell(false, false), d.Cell, "each cell keeps its state's shape")
			}
		}
	}
}

func TestTheNumbersAreTheTerminalsThreeFigures(t *testing.T) {
	h, _ := boardFleet(t, 30)
	_, b, _ := boardGet(t, h, "")
	require.Regexp(t, `^\d+% on air$`, b.Numbers.Share)
	require.Equal(t, "1 model on air", b.Numbers.Models)
	require.Contains(t, b.Numbers.Loudest, "pi-00")
	require.Equal(t, "and 1 more", b.Numbers.More)

	quiet, _ := boardFleet(t, 30)
	quiet.Floor = func(time.Time) EdgeFloor { return EdgeFloor{} }
	_, b, _ = boardGet(t, quiet, "")
	require.Equal(t, "all quiet", b.Numbers.Loudest)
	require.Equal(t, "", b.Numbers.More)
}

// §8: the route.
func TestTheBoardRouteIsAReadBehindTheConsolesToken(t *testing.T) {
	h, _ := boardFleet(t, 30)
	srv, token := reportServer(t, h)
	code, _ := reportDo(t, "GET", srv.URL+"/api/edge/board", token)
	require.Equal(t, 200, code)
	code, _ = reportDo(t, "GET", srv.URL+"/api/edge/board", "")
	require.Equal(t, 403, code)
	code, _ = reportDo(t, "POST", srv.URL+"/api/edge/board", token)
	require.Equal(t, 405, code)
	code, _ = reportDo(t, "GET", srv.URL+"/api/edge/board", "", "Origin", "https://evil.example")
	require.Equal(t, 403, code, "another site's page has no token")

	none, tok := reportServer(t, EdgeHooks{})
	code, _ = reportDo(t, "GET", none.URL+"/api/edge/board", tok)
	require.Equal(t, 501, code, "a build with no fleet has no board")
}

type brokenStore struct{ store.Store }

func (brokenStore) EdgeNodesOfAccount(string) ([]store.EdgeNode, error) {
	return nil, errors.New("the fleet file is locked")
}

func TestAnEdgeThatCannotBeReadIsAnErrorNeverAnEmptyBoard(t *testing.T) {
	h := EdgeHooks{Fleet: edge.NewFleet(brokenStore{store.NewMem()}, "acct-1"), Self: "hub"}
	code, _, body := boardGet(t, h, "")
	require.Equal(t, 503, code)
	require.Contains(t, body, "the fleet file is locked", "the store's own words")
}

func TestNamesReachTheBrowserAsText(t *testing.T) {
	h, _ := boardFleet(t, 30)
	evil := "<img src=x onerror=alert(1)>"
	// A nearby device names itself: nobody on this Edge chose that name.
	h.Candidates = func() []store.EdgeNode {
		return []store.EdgeNode{{ID: "n_evil", Name: evil, Kind: "board", Tags: []string{"<b>"}}}
	}
	code, _, body := boardGet(t, h, "?group=tag")
	require.Equal(t, 200, code)
	require.NotContains(t, body, "<img", "JSON text: the angle brackets are escaped on the wire")
	var b edgeBoardJSON
	require.NoError(t, json.Unmarshal([]byte(body), &b))
	require.Contains(t, boardNames(b), evil)
}

// §3 "with no size chosen the console picks one from the page's width": the snapshot of a large
// Edge carries the sizes on offer, so the page holds no size of its own.
func TestTheSnapshotOfALargeEdgeCarriesTheSizesOnOffer(t *testing.T) {
	h, _ := boardFleet(t, 30)
	require.Equal(t, edgeboard.Sizes, sceneOf(t, h).Sizes)
	small, _ := boardFleet(t, 5)
	require.Empty(t, sceneOf(t, small).Sizes, "a small Edge is the scene and has no size")
}

// Review 2026-11-22: the console took a device's model and a roger's reading its own way. A serve
// that is only claimed is not on air in the terminal, so it is not in the console; a roger on this
// machine has its reading in both.
func TestTheConsoleTakesModelsAndReadingsAsTheTerminalDoes(t *testing.T) {
	h, _ := boardFleet(t, 30)
	_, err := h.Fleet.Enroll(store.EdgeNode{ID: "n_claim", Name: "claimer", Kind: "board", Presence: "VERIFIED", LastSeen: time.Now().Unix(),
		Transports: []store.EdgeTransport{{Kind: "lan", Addr: "10.0.0.9:8791", Fingerprint: strings.Repeat("cd", 32)}},
		Instances:  []store.EdgeInstance{{Name: "roger", Bands: []string{"zeta-claimed"}, Caps: []store.EdgeCap{{Name: string(edge.Serve), State: "CLAIMED"}}}}})
	require.NoError(t, err)
	load := 7.5
	h.Household = func() []edge.Instance {
		return []edge.Instance{{Name: "busy", Resources: &store.EdgeResources{CPULoad1: &load, ReadAt: time.Now().Unix()}}}
	}
	code, b, _ := boardGet(t, h, "?filter=zeta-claimed")
	require.Equal(t, 200, code)
	require.Empty(t, boardNames(b), "a claimed serve matches no model filter")
	require.Equal(t, "1 model on air", b.Numbers.Models)

	code, b, _ = boardGet(t, h, "?tint=load&filter=pi-001")
	require.Equal(t, 200, code)
	require.Equal(t, 0, b.Groups[0].Devices[0].Tint, "the busiest reading on the board is the roger's, so 1.5 is the coolest step")
}

// Review 2026-11-22: a filter that matched only a nearby device said "0 of 257" above a drawn cell.
func TestTheShownCountIsWhatIsDrawn(t *testing.T) {
	h, _ := boardFleet(t, 30)
	h.Candidates = func() []store.EdgeNode { return []store.EdgeNode{{ID: "n_near", Name: "passer-by", Kind: "board"}} }
	code, b, _ := boardGet(t, h, "?filter=passer-by")
	require.Equal(t, 200, code)
	require.Equal(t, []string{"passer-by"}, boardNames(b))
	require.Equal(t, "0 of 31 · 1 nearby", b.ShownWords, "the 30 and this machine; the passer-by is not on the Edge")
	code, b, _ = boardGet(t, h, "?filter=pi-00")
	require.Equal(t, 200, code)
	require.Equal(t, strconv.Itoa(len(boardNames(b)))+" of 31", b.ShownWords)
}

// console_parity.feature section 5: the numbers view carries the terminal's load, hottest and
// nearby figures, and says nothing about a reading nobody took.
func TestTheNumbersCarryLoadHottestAndNearby(t *testing.T) {
	h, _ := boardFleet(t, 30)
	h.Candidates = func() []store.EdgeNode { return []store.EdgeNode{{ID: "n_near", Name: "passer-by", Kind: "board"}} }
	code, b, _ := boardGet(t, h, "")
	require.Equal(t, 200, code)
	require.Equal(t, "load 1.50", b.Numbers.Load)
	require.Regexp(t, `^hottest \S+ 62\.0°C$`, b.Numbers.Hottest)
	require.Equal(t, "1 nearby waiting", b.Numbers.Nearby)

	bare := EdgeHooks{Fleet: edge.NewFleet(store.NewMem(), "acct-2"), Self: "hub"}
	code, b, _ = boardGet(t, bare, "")
	require.Equal(t, 200, code)
	require.Empty(t, b.Numbers.Load)
	require.Empty(t, b.Numbers.Hottest)
	require.Empty(t, b.Numbers.Nearby)
}

package webui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"rogerai.fm/roger/v7/internal/edge"
	"rogerai.fm/roger/v7/internal/edgescene"
	"rogerai.fm/roger/v7/internal/store"
)

// THE SCENE in the console (features/edge/board.feature section 17): the EDGE tab draws the same
// devices, states and sprites as the terminal's [3] EDGE, from the one definition in
// internal/edgescene. These pin both halves: what the server sends, and that the browser's script
// and stylesheet can draw every state and kind without deciding anything themselves.

func sceneOf(t *testing.T, h EdgeHooks) edgeSceneJSON {
	t.Helper()
	s := New(testCtrl(), Options{Edge: h})
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/api/edge?t=" + s.Token())
	require.NoError(t, err)
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	require.Equal(t, 200, resp.StatusCode, string(body))
	var snap struct {
		Scene *edgeSceneJSON `json:"scene"`
	}
	require.NoError(t, json.Unmarshal(body, &snap))
	require.NotNil(t, snap.Scene, "the snapshot carries no scene")
	return *snap.Scene
}

func TestTheConsoleSceneIsTheTerminalsScene(t *testing.T) {
	now := time.Now()
	fleet := edge.NewFleet(store.NewMem(), "acct-1")
	lan := []store.EdgeTransport{{Kind: "lan", Addr: "10.0.0.2:8791", Fingerprint: strings.Repeat("ab", 32)}}
	enroll := func(n store.EdgeNode) {
		_, err := fleet.Enroll(n)
		require.NoError(t, err)
	}
	serving := []store.EdgeInstance{{Name: "roger", Bands: []string{"gemma-3-27b"}}}
	enroll(store.EdgeNode{ID: "n_shed", Name: "shed", Kind: "host", Presence: "VERIFIED", LastSeen: now.Unix(), Transports: lan})
	enroll(store.EdgeNode{ID: "n_garage", Name: "garage", Kind: "host", Presence: "VERIFIED", LastSeen: now.Unix() - 3, Transports: lan, Instances: serving})
	enroll(store.EdgeNode{ID: "n_gate", Name: "pi-gate", Kind: "board", Presence: "VERIFIED", LastSeen: now.Unix() - 20})
	enroll(store.EdgeNode{ID: "n_hot", Name: "pi-hot", Kind: "board", Presence: "VERIFIED", LastSeen: now.Unix() - 3, Transports: lan})
	enroll(store.EdgeNode{ID: "n_phone", Name: "gentle-ibex-14", Kind: "mobile", Presence: "VERIFIED", LastSeen: now.Unix() - 3, Transports: lan})
	enroll(store.EdgeNode{ID: "n_barn", Name: "pi-barn", Kind: "board", Presence: string(edge.PresenceDark), LastSeen: now.Add(-9 * time.Minute).Unix(), Transports: lan})
	enroll(store.EdgeNode{ID: "n_work", Name: "workshop", Kind: "host", Presence: string(edge.PresenceDark), LastSeen: now.Add(-23 * 24 * time.Hour).Unix(), Transports: lan})
	calls := []edge.TroubleCall{
		{RuleID: "cpu_temp", NodeID: "n_hot", Metric: edge.MetricCPUTemp, When: "cpu_temp > 85", Value: 91, Threshold: 85},
		{RuleID: "offline", NodeID: "n_barn", Metric: edge.MetricOffline, When: "offline > 5", Value: 9},
		{RuleID: "offline", NodeID: "n_work", Metric: edge.MetricOffline, When: "offline > 5", Value: 9},
	}
	sc := sceneOf(t, EdgeHooks{Fleet: fleet, Self: "shed",
		Floor:     func(time.Time) EdgeFloor { return EdgeFloor{Calls: calls} },
		Household: func() []edge.Instance { return []edge.Instance{{Name: "roger-1"}, {Name: "scout", Agent: true}} },
		Candidates: func() []store.EdgeNode {
			return []store.EdgeNode{{ID: "n_new", Name: "pi-new", Kind: "board", Presence: "CANDIDATE"}}
		},
	})

	by := map[string]edgeSceneDev{}
	var order []string
	for _, d := range sc.Devices {
		by[d.Name] = d
		order = append(order, d.Name)
	}
	// This machine first, its rogers next, then the rest by state and name: the terminal's order.
	require.Equal(t, []string{"shed", "roger-1", "scout", "pi-hot", "pi-barn", "pi-new", "pi-gate", "garage", "gentle-ibex-14", "workshop"}, order)
	want := []struct{ name, kind, state, word, does, wire string }{
		{"shed", "mast", "air", "● you are here", "the authority", "solid"},
		{"roger-1", "roger", "air", "● on air", "roger", "solid"},
		{"scout", "agent", "air", "● on air", "agent", "solid"},
		{"pi-hot", "board", "trouble", "▲ 91.0°C", "board", "solid"},
		{"pi-barn", "board", "newdark", "○ newly dark 9m", "board", "broken"},
		{"pi-new", "board", "near", "◌ nearby", "board", "broken"},
		{"pi-gate", "board", "heard", "◐ heard", "board", "solid"},
		{"garage", "machine", "air", "● on air", "gemma-3-27b", "solid"},
		{"gentle-ibex-14", "phone", "air", "● on air", "phone", "solid"},
		{"workshop", "machine", "dark", "○ dark 23d", "machine", "broken"},
	}
	for _, w := range want {
		d := by[w.name]
		require.Equal(t, [5]string{w.kind, w.state, w.word, w.does, w.wire}, [5]string{d.Kind, d.State, d.Word, d.Does, d.Wire}, w.name)
		// The art is the shared definition's, byte for byte: nothing is redrawn for the web.
		st := edgescene.State(indexOf(edgescene.Names[:], d.State))
		require.Equal(t, edgescene.Sprite(d.Kind, st, edgescene.Opts{}), d.Art, w.name)
		require.Equal(t, edgescene.Sprite(d.Kind, st, edgescene.Opts{Big: true}), d.Big, w.name)
	}
	require.True(t, by["shed"].Hub)
	require.True(t, by["roger-1"].Roger)
	require.Len(t, by["shed"].Rings, 3)
	require.Len(t, by["shed"].BigRings, 3)
	require.Empty(t, by["garage"].Rings, "only the mast rings")
	// A roger is not a device and a nearby one is not on the Edge: neither is in the total.
	require.Equal(t, 7, sc.Total)
	require.Equal(t, map[string]int{"air": 3, "heard": 1, "trouble": 1, "newdark": 1, "dark": 1, "near": 1}, sc.Counts)
	// The legend is every state, in order, with the terminal's shapes and words.
	require.Len(t, sc.Legend, int(edgescene.Count))
	for st := edgescene.State(0); st < edgescene.Count; st++ {
		require.Equal(t, edgeSceneLegend{State: edgescene.Names[st], Cell: st.Cell(false, false), Word: edgescene.Words[st]}, sc.Legend[st])
	}
}

func indexOf(list []string, v string) int {
	for i, s := range list {
		if s == v {
			return i
		}
	}
	return -1
}

func TestTheConsoleSceneWithoutStandingCallsUsesWhatIsFiring(t *testing.T) {
	fleet := edge.NewFleet(store.NewMem(), "acct-1")
	_, err := fleet.Enroll(store.EdgeNode{ID: "n_hot", Name: "pi-hot", Kind: "board", Presence: "VERIFIED", LastSeen: time.Now().Unix(),
		Transports: []store.EdgeTransport{{Kind: "lan", Addr: "10.0.0.2:1", Fingerprint: "ab"}}})
	require.NoError(t, err)
	sc := sceneOf(t, EdgeHooks{Fleet: fleet, Self: "shed", Alerts: func() map[string][]string { return map[string][]string{"n_hot": {"cpu_temp > 85"}} }})
	require.Len(t, sc.Devices, 2)
	// This machine is not in its own fleet here: it is still the mast.
	require.Equal(t, "mast", sc.Devices[0].Kind)
	require.Equal(t, "shed", sc.Devices[0].Name)
	require.Equal(t, "trouble", sc.Devices[1].State)
	require.Equal(t, "▲ cpu_temp > 85", sc.Devices[1].Word)
	require.Equal(t, 2, sc.Total)
}

func TestTheConsoleSceneOfAnEdgeNobodyWiredIsAbsent(t *testing.T) {
	s := New(testCtrl(), Options{})
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/api/edge?t=" + s.Token())
	require.NoError(t, err)
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	require.NotContains(t, string(body), `"scene"`)
}

// THE GUARD that keeps the two surfaces in step: a state or a sprite kind added to
// internal/edgescene fails here until the console's stylesheet has a class for it, and the
// console's script may not carry art or state words of its own.
func TestTheConsoleCanDrawEveryStateAndKindAndDecidesNone(t *testing.T) {
	css, err := os.ReadFile("assets/console.css")
	require.NoError(t, err)
	for _, name := range edgescene.Names {
		require.Contains(t, string(css), ".scene-state-"+name+" ", "console.css has no class for the state %q", name)
	}
	for _, kind := range edgescene.Kinds {
		require.Contains(t, string(css), ".scene-kind-"+kind+" ", "console.css has no class for the sprite kind %q", kind)
	}
	for _, wire := range []string{"broken"} {
		require.Contains(t, string(css), ".scene-wire-"+wire)
	}
	js, err := os.ReadFile("assets/console-edge-scene.js")
	require.NoError(t, err)
	code := regexp.MustCompile(`(?m)^\s*//.*$`).ReplaceAllString(string(js), "")
	for _, r := range code {
		require.Less(t, r, rune(128), "console-edge-scene.js draws %q itself: art and shapes come from the server", string(r))
	}
	for _, word := range edgescene.Words {
		require.NotContains(t, code, `"`+word+`"`, "console-edge-scene.js words a state itself")
	}
	for _, name := range edgescene.Names {
		require.NotContains(t, strings.ReplaceAll(code, `"near"`, ""), `"`+name+`"`, "console-edge-scene.js branches on the state %q", name)
	}
	html, err := os.ReadFile("assets/console.html")
	require.NoError(t, err)
	require.Contains(t, string(html), `id="edge-scene"`)
	require.Contains(t, string(html), `/assets/console-edge-scene.js`)
	require.Contains(t, consoleJS(t), "window.RogerConsoleEdgeScene.render(")
}

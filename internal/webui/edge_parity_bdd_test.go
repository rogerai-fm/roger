package webui

// edge_parity_bdd_test.go runs features/edge/console_parity.feature under godog: the real server
// over httptest with its real token guard, the inspector script under node, and the page's own
// script for what a press sends.

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/cucumber/godog"
	"github.com/stretchr/testify/require"

	"rogerai.fm/roger/v7/internal/bddrun"
	"rogerai.fm/roger/v7/internal/store"
)

const inspectHarness = `
const r = require(process.argv[2]), arg = JSON.parse(process.argv[3]);
console.log(JSON.stringify(arg.fn === "rows" ? r.rows(arg.d, arg.n) : r.offline(arg.d)));`

type inspectRow struct {
	K, V, Cls string
	Copy      bool
}

type parityBDD struct {
	t      *testing.T
	d      map[string]any // what GET /api/edge sent, for the inspector
	rows   []inspectRow
	off    []struct{ Name, On string }
	rig    *parityRig
	code   int
	answer string
	snap   map[string]any
	pub    string
	priv   string
	agent  string // the agent the scenario names
}

func (s *parityBDD) inspect(ctx context.Context, n map[string]any) {
	runNode(godog.T(ctx), s.t.TempDir(), "assets/console-edge-inspect.js", inspectHarness, map[string]any{"fn": "rows", "d": s.d, "n": n}, &s.rows)
}

func (s *parityBDD) offline(ctx context.Context) {
	runNode(godog.T(ctx), s.t.TempDir(), "assets/console-edge-inspect.js", inspectHarness, map[string]any{"fn": "offline", "d": s.d}, &s.off)
}

// self checks this machine's controls (console-edge-self.js; its behaviour is driven by
// TestThisMachinesRenameAndAllowControls).
func (s *parityBDD) self(ctx context.Context, wants ...string) {
	b, err := os.ReadFile("assets/console-edge-self.js")
	require.NoError(godog.T(ctx), err)
	for _, w := range wants {
		require.Contains(godog.T(ctx), string(b), w)
	}
}

func (s *parityBDD) js(ctx context.Context, wants ...string) {
	js := consoleJS(godog.T(ctx))
	for _, w := range wants {
		require.Contains(godog.T(ctx), js, w)
	}
}

func TestConsoleParityFeature(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	s := &parityBDD{t: t}
	self := map[string]any{"id": "hub", "name": "shed"}
	suite := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			sc.Before(func(c context.Context, _ *godog.Scenario) (context.Context, error) {
				*s = parityBDD{t: t, rig: newParityRig(t, true)}
				return c, nil
			})

			// 1. The inspector is next to the board
			sc.Given(`^the board is shown and the owner clicks a device$`, func() {})
			sc.Then(`^its card is drawn directly under the board, above the report$`, func(ctx context.Context) {
				d := consoleFn(t, "edgeRenderDetail")
				require.Contains(godog.T(ctx), d, "edgeBoardOn(d)")
				require.Contains(godog.T(ctx), d, "board.parentNode.insertBefore(card, board.nextSibling)")
			})
			sc.Then(`^the card is scrolled into view$`, func(ctx context.Context) {
				require.Contains(godog.T(ctx), consoleFn(t, "edgeSelect"), `card.scrollIntoView({ block: "nearest" })`)
			})
			sc.Then(`^on a small Edge the card stays where it was$`, func(ctx context.Context) {
				require.Contains(godog.T(ctx), consoleFn(t, "edgeRenderDetail"), "stage.appendChild(card)")
			})

			// 2. This machine, once enrolled
			sc.Given(`^this machine is on an Edge and is selected$`, func() {
				s.d = map[string]any{"self": "shed", "self_status": map[string]any{"node_id": "hub"},
					"facts": map[string]any{"machine": "shed is the authority", "authority": []string{"root abc"}, "discovery": "scanning"}}
			})
			sc.Then(`^its card says the machine line, the authority lines and the discovery line, in the server's words$`, func(ctx context.Context) {
				s.inspect(ctx, self)
				require.Equal(godog.T(ctx), []inspectRow{{K: "this machine", V: "shed is the authority"}, {K: "authority", V: "root abc"}, {K: "discovery", V: "scanning"}}, s.rows)
			})
			sc.Given(`^this machine is selected and the server sent the line to enroll against$`, func() {
				s.d = map[string]any{"self": "shed", "self_status": map[string]any{"node_id": "hub"},
					"facts": map[string]any{"enroll_against": "roger edge enroll shed --code 1"}}
			})
			sc.Then(`^the card shows that line as text with a copy control$`, func(ctx context.Context) {
				s.inspect(ctx, self)
				require.Equal(godog.T(ctx), []inspectRow{{K: "add a device", V: "roger edge enroll shed --code 1", Copy: true}}, s.rows)
				require.Contains(godog.T(ctx), consoleFn(t, "edgeRenderDetail"), "copyText(r.v, copy)")
			})

			// 3. One device
			sc.Given(`^a device whose actuate capability was confirmed by "([^"]*)"$`, func(who string) { s.d = map[string]any{"who": who} })
			sc.Then(`^its card says "([^"]*)" beside the capability$`, func(ctx context.Context, want string) {
				s.inspect(ctx, map[string]any{"id": "n9", "name": "arm", "caps": []map[string]any{{"name": "actuate", "confirmed_by": s.d["who"]}}})
				require.Equal(godog.T(ctx), []inspectRow{{K: "actuate", V: want}}, s.rows)
			})
			sc.Given(`^the Edge expects "([^"]*)" on a device and found "([^"]*)"$`, func(exp, found string) {
				s.d = map[string]any{"drift": []map[string]any{
					{"node_id": "n1", "node": "pi-1", "expected": exp, "found": found},
					{"node_id": "n3", "node": "pi-3", "expected": "v7", "found": "", "unknown": true}}}
			})
			sc.Then(`^that device's card says what was expected and what was found, as an alert$`, func(ctx context.Context) {
				s.inspect(ctx, map[string]any{"id": "n1", "name": "pi-1"})
				require.Equal(godog.T(ctx), []inspectRow{{K: "drift", V: "expected gemma, found llama", Cls: "edge-alert"}}, s.rows)
				// a second device with the same name is not that device (closed 2026-11-24)
				s.inspect(ctx, map[string]any{"id": "n2", "name": "pi-1"})
				require.Empty(godog.T(ctx), s.rows)
			})
			sc.Then(`^a device with no drift says nothing about drift$`, func(ctx context.Context) {
				s.inspect(ctx, map[string]any{"id": "n8", "name": "plain"})
				require.Empty(godog.T(ctx), s.rows)
			})
			sc.Then(`^a fact the device has not reported is said as not reported, not as a difference$`, func(ctx context.Context) {
				s.inspect(ctx, map[string]any{"id": "n3", "name": "pi-3"})
				require.Equal(godog.T(ctx), []inspectRow{{K: "drift", V: "expected v7, not reported", Cls: "muted"}}, s.rows)
			})

			// 4. Agents that are not running
			sc.Given(`^a persistent agent "([^"]*)" whose roger is not running$`, func(ctx context.Context, name string) {
				// The host keeps it and runs scout; the browser is sent the same.
				s.agent = name
				s.rig.kept, s.rig.running = nil, []string{"roger"}
				s.rig.keep(name, false)
				s.rig.keep("scout", true)
				s.d = map[string]any{"nodes": []map[string]any{{"id": "n1", "name": "pi-1"}}, "self_instances": []map[string]any{{"name": "scout"}},
					"persistent_agents": []map[string]any{{"name": name, "node": "n1"}, {"name": "scout", "node": "hub"}}}
			})
			sc.Then(`^the Edge tab lists "([^"]*)" as offline, with the device it runs on$`, func(ctx context.Context, name string) {
				s.offline(ctx)
				require.Len(godog.T(ctx), s.off, 1)
				require.Equal(godog.T(ctx), name, s.off[0].Name)
				require.Equal(godog.T(ctx), "pi-1", s.off[0].On)
			})
			sc.Then(`^an agent that is running is not listed as offline$`, func(ctx context.Context) {
				s.offline(ctx)
				for _, a := range s.off {
					require.NotEqual(godog.T(ctx), "scout", a.Name)
				}
			})
			sc.Then(`^with none offline the list is not drawn$`, func(ctx context.Context) {
				s.d = map[string]any{}
				s.offline(ctx)
				require.Empty(godog.T(ctx), s.off)
				require.Contains(godog.T(ctx), consoleFn(t, "edgeRenderOffline"), "show(box, list.length > 0)")
			})

			// 5. The numbers
			var board edgeBoardJSON
			sc.Given(`^a large Edge with readings and a device nearby$`, func() {})
			sc.When(`^the owner picks the numbers view$`, func(ctx context.Context) {
				h, _ := boardFleet(t, 30)
				h.Candidates = func() []store.EdgeNode { return []store.EdgeNode{{ID: "n_near", Name: "passer-by", Kind: "board"}} }
				s.code, board, _ = boardGet(t, h, "")
			})
			sc.Then(`^it also says the average load, the hottest device with its temperature, and how many are nearby waiting$`, func(ctx context.Context) {
				T := godog.T(ctx)
				require.Equal(T, 200, s.code)
				require.Equal(T, "load 1.50", board.Numbers.Load)
				require.Regexp(T, `^hottest \S+ 62\.0°C$`, board.Numbers.Hottest)
				require.Equal(T, "1 nearby waiting", board.Numbers.Nearby)
			})
			sc.Then(`^an Edge with no reading says nothing about load or heat$`, func(ctx context.Context) {
				_, bare, _ := boardGet(t, EdgeHooks{Fleet: newParityRig(t, false).s.opts.Edge.Fleet, Self: "hub"}, "")
				require.Empty(godog.T(ctx), bare.Numbers.Load)
				require.Empty(godog.T(ctx), bare.Numbers.Hottest)
			})

			// 6. Three writes the terminal has
			sc.Then(`^the offline list offers (Resume|Remove) beside "([^"]*)"$`, func(ctx context.Context, act, name string) {
				s.snap = s.rig.snap(t)
				require.Equal(godog.T(ctx), true, s.snap["agents_manage"])
				s.offline(ctx)
				require.Equal(godog.T(ctx), name, s.off[0].Name)
				s.js(ctx, `if (d.agents_manage)`, `el("button", "btn small`+map[string]string{"Resume": `", "resume")`, "Remove": ` ghost", "remove")`}[act])
			})
			sc.When(`^the owner presses Resume$`, func(ctx context.Context) {
				s.js(ctx, `apiPost("/api/edge/agent/resume", { name: a.name })`)
				s.code, s.answer = s.rig.post(t, "/api/edge/agent/resume", `{"name":"`+s.agent+`"}`)
			})
			sc.Then(`^the console asks the host to (resume|remove) "([^"]*)", as the terminal's [ux] does$`, func(ctx context.Context, act, name string) {
				require.Equal(godog.T(ctx), 200, s.code, s.answer)
				require.Equal(godog.T(ctx), []string{act + " " + name}, s.rig.calls)
			})
			sc.Then(`^the console says it returns to the rogers here shortly$`, func(ctx context.Context) {
				s.js(ctx, `toast("resuming " + a.name + ": it returns to the rogers here shortly")`)
			})
			sc.When(`^the owner presses Remove$`, func(ctx context.Context) {
				s.js(ctx, `if (!window.confirm("Remove " + a.name + "?`)
			})
			sc.Then(`^the console asks first, and says that remove ends the persistence and stops nothing$`, func(ctx context.Context) {
				s.js(ctx, `It is no longer kept and will not be offered to resume. A roger that is running is not stopped.")) return;`)
				require.Empty(godog.T(ctx), s.rig.calls, "nothing is sent before the owner confirms")
			})
			sc.When(`^the owner confirms$`, func(ctx context.Context) {
				s.js(ctx, `apiPost("/api/edge/agent/remove", { name: a.name })`)
				s.code, s.answer = s.rig.post(t, "/api/edge/agent/remove", `{"name":"`+s.agent+`"}`)
			})
			sc.Then(`^"([^"]*)" is no longer listed$`, func(ctx context.Context, name string) {
				// The answer is the fresh Edge, and the page draws it at once.
				require.NoError(godog.T(ctx), json.Unmarshal([]byte(s.answer), &s.d))
				s.offline(ctx)
				for _, a := range s.off {
					require.NotEqual(godog.T(ctx), name, a.Name)
				}
				s.js(ctx, "edgeRender(d2);")
			})
			sc.When(`^the console is asked to (resume|remove) "([^"]*)"$`, func(act, name string) {
				s.code, s.answer = s.rig.post(t, "/api/edge/agent/"+act, `{"name":"`+name+`"}`)
			})
			sc.Then(`^it is refused with (\d+)(?:, because (.*))? and the host is not called$`, func(ctx context.Context, code int, why string) {
				T := godog.T(ctx)
				require.Equal(T, code, s.code, s.answer)
				switch {
				case strings.HasSuffix(why, "is running"):
					require.Contains(T, s.answer, "is running")
				case why != "":
					require.Contains(T, s.answer, "is kept here")
				}
				require.Empty(T, s.rig.calls)
			})
			sc.Given(`^this machine's roger is named "([^"]*)"$`, func(name string) {
				s.rig.s.opts.Edge.SelfInstance = func() string { return name }
			})
			sc.Then(`^this machine's controls offer Rename, filled with "([^"]*)"$`, func(ctx context.Context, name string) {
				s.snap = s.rig.snap(t)
				require.Equal(godog.T(ctx), true, s.snap["rename_self"])
				require.Equal(godog.T(ctx), name, s.snap["self_instance"])
				s.self(ctx, `if (d.rename_self) rename(doc, bar, d);`, `input.value = d.self_instance || "";`)
			})
			sc.When(`^the owner types "([^"]*)" and saves$`, func(ctx context.Context, name string) {
				s.self(ctx, `env.post("/api/edge/self/name", { name: name })`)
				s.code, s.answer = s.rig.post(t, "/api/edge/self/name", `{"name":"`+name+`"}`)
			})
			sc.Then(`^the console asks the host to rename this roger "([^"]*)", as the terminal's n does$`, func(ctx context.Context, name string) {
				require.Equal(godog.T(ctx), 200, s.code, s.answer)
				require.Equal(godog.T(ctx), []string{"rename " + name}, s.rig.calls)
			})
			sc.Then(`^an empty name or a name the terminal would refuse is refused with its reason, and nothing changes$`, func(ctx context.Context) {
				T := godog.T(ctx)
				s.rig.calls = nil
				for body, why := range map[string]string{`{"name":""}`: "needs a name", `{"name":"a/b"}`: "cannot contain '/'", `{"name":"` + strings.Repeat("a", 40) + `"}`: "at most"} {
					code, msg := s.rig.post(t, "/api/edge/self/name", body)
					require.Equal(T, 400, code, body)
					require.Contains(T, msg, why)
				}
				require.Empty(T, s.rig.calls)
			})
			sc.Given(`^this build knows this user's public key$`, func() {
				pub, priv, _ := ed25519.GenerateKey(nil)
				s.pub, s.priv = hex.EncodeToString(pub), hex.EncodeToString(priv)
				s.rig.s.opts.Edge.UserKey = func() string { return s.pub }
			})
			sc.Then(`^this machine's controls offer "allow a machine"$`, func(ctx context.Context) {
				s.self(ctx, `if (d.allow_line) allow(doc, bar, d);`, `"allow a machine"`)
			})
			sc.When(`^the owner presses it$`, func(ctx context.Context) { s.snap = s.rig.snap(t) })
			sc.Then(`^the console shows "roger edge authority allow <this user's public key>" with a copy control, as the terminal's y does$`, func(ctx context.Context) {
				require.Equal(godog.T(ctx), "roger edge authority allow "+s.pub, s.snap["allow_line"])
				s.self(ctx, `env.copy(d.allow_line, copy)`)
			})
			sc.Then(`^the key is read once with the Edge, behind the token, and is the public half only$`, func(ctx context.Context) {
				T := godog.T(ctx)
				resp, err := http.Get(s.rig.srv.URL + "/api/edge")
				require.NoError(T, err)
				resp.Body.Close()
				require.Equal(T, 403, resp.StatusCode, "no token, no Edge")
				code, body := reportDo(t, "GET", s.rig.srv.URL+"/api/edge", s.rig.s.Token())
				require.Equal(T, 200, code)
				require.Contains(T, body, s.pub)
				require.NotContains(T, body, s.priv)
			})
			sc.Given(`^a build with no hook for resume, remove, rename or the user's key$`, func() { s.rig = newParityRig(t, false) })
			sc.Then(`^the console offers none of them$`, func(ctx context.Context) {
				m := s.rig.snap(t)
				require.Equal(godog.T(ctx), false, m["agents_manage"])
				require.Equal(godog.T(ctx), false, m["rename_self"])
				require.Nil(godog.T(ctx), m["allow_line"])
			})
			sc.Then(`^each route answers 501$`, func(ctx context.Context) {
				for _, path := range parityRoutes {
					code, _ := s.rig.post(t, path, `{"name":"watcher"}`)
					require.Equal(godog.T(ctx), 501, code, path)
				}
			})
			sc.Then(`^each of the three routes refuses a request with no token$`, func(ctx context.Context) {
				for _, path := range parityRoutes {
					code, _ := themePost(t, s.rig.srv.URL+path, "", `{"name":"watcher"}`)
					require.Equal(godog.T(ctx), 403, code, path)
				}
			})
			sc.Then(`^refuses a GET$`, func(ctx context.Context) {
				for _, path := range parityRoutes {
					code, _ := reportDo(t, "GET", s.rig.srv.URL+path, s.rig.s.Token())
					require.Equal(godog.T(ctx), 405, code, path)
				}
			})
			sc.Then(`^refuses a body larger than the setting limit$`, func(ctx context.Context) {
				for _, path := range parityRoutes {
					code, _ := s.rig.post(t, path, `{"name":"watcher","pad":"`+strings.Repeat("x", maxSettingBody)+`"}`)
					require.Equal(godog.T(ctx), 400, code, path)
				}
				require.Empty(godog.T(ctx), s.rig.calls)
			})
		},
		Options: &godog.Options{Format: "progress", TestingT: t, Strict: true, Paths: []string{"../../features/edge/console_parity.feature"}},
	}
	if bddrun.Run(suite) != 0 {
		t.Fatal("the console parity scenarios failed")
	}
}

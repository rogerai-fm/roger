package webui

// features/edge/console_parity.feature section 6: resume and remove an offline agent, rename this
// roger, and the line that allows another machine. Real Server, real token guard, real fleet; the
// hooks record what they were asked.

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"time"

	"github.com/stretchr/testify/require"

	"rogerai.fm/roger/v7/internal/edge"
	"rogerai.fm/roger/v7/internal/store"
)

type parityRig struct {
	s       *Server
	srv     *httptest.Server
	calls   []string
	fail    error
	kept    []edge.PersistentAgent // the agents kept on this machine; remove drops one
	running []string               // the rogers running here
}

// keep says name is kept on this machine, and running or not.
func (p *parityRig) keep(name string, running bool) {
	p.kept = append(p.kept, edge.PersistentAgent{Name: name, Node: "n_self"})
	if running {
		p.running = append(p.running, name)
	}
}

func newParityRig(t *testing.T, wired bool) *parityRig {
	t.Helper()
	p := &parityRig{running: []string{"roger"}}
	// watcher is kept and not running: offline. scout is kept and running.
	p.keep("watcher", false)
	p.keep("scout", true)
	h := EdgeHooks{
		Self:             "workshop",
		Fleet:            edge.NewFleet(store.NewMem(), "acct-1"),
		PersistentAgents: func() []edge.PersistentAgent { return slices.Clone(p.kept) },
		Household: func() []edge.Instance {
			var out []edge.Instance
			for _, n := range p.running {
				out = append(out, edge.Instance{Name: n})
			}
			return out
		},
	}
	if wired {
		h.ResumeAgent = func(name string) error { p.calls = append(p.calls, "resume "+name); return p.fail }
		h.RemoveAgent = func(name string) error {
			p.calls = append(p.calls, "remove "+name)
			if p.fail == nil { // the host forgets the record, as edge.UnmarkPersistent does
				p.kept = slices.DeleteFunc(p.kept, func(a edge.PersistentAgent) bool { return a.Name == name })
			}
			return p.fail
		}
		h.RenameSelf = func(name string) error { p.calls = append(p.calls, "rename "+name); return p.fail }
		h.SelfInstance = func() string { return "roger" }
		h.UserKey = func() string { return "c0ffee" }
	}
	p.s = New(testCtrl(), Options{Edge: h})
	p.srv = httptest.NewServer(p.s.Handler())
	t.Cleanup(p.srv.Close)
	return p
}

func (p *parityRig) post(t *testing.T, path, body string) (int, string) {
	t.Helper()
	resp := postJSONTok(t, p.srv, p.s, path, body)
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func (p *parityRig) snap(t *testing.T) map[string]any {
	t.Helper()
	resp, err := http.Get(p.srv.URL + "/api/edge?t=" + p.s.Token())
	require.NoError(t, err)
	defer resp.Body.Close()
	var m map[string]any
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&m))
	return m
}

var parityRoutes = []string{"/api/edge/agent/resume", "/api/edge/agent/remove", "/api/edge/self/name"}

// "an offline agent can be resumed", "can be removed", "this roger can be renamed": each calls the
// host's own function with exactly what the owner asked, and answers with the fresh Edge.
func TestTheConsoleResumesRemovesAndRenamesThroughTheHost(t *testing.T) {
	p := newParityRig(t, true)
	for _, c := range []struct{ path, body, want string }{
		{"/api/edge/agent/resume", `{"name":"watcher"}`, "resume watcher"},
		{"/api/edge/agent/remove", `{"name":"watcher"}`, "remove watcher"},
		{"/api/edge/self/name", `{"name":"workbench"}`, "rename workbench"},
		{"/api/edge/self/name", `{"name":"  bench-2  "}`, "rename bench-2"},
	} {
		p.calls = nil
		code, body := p.post(t, c.path, c.body)
		require.Equal(t, 200, code, "%s %s: %s", c.path, c.body, body)
		require.Equal(t, []string{c.want}, p.calls)
		require.Contains(t, body, `"self":"workshop"`, "the answer is the fresh Edge")
	}
	p.fail = errors.New("the agent's files are locked")
	q := newParityRig(t, true)
	q.fail = p.fail
	for _, path := range parityRoutes {
		body := `{"name":"watcher"}`
		code, msg := q.post(t, path, body)
		require.Equal(t, 502, code, path)
		require.Contains(t, msg, "the agent's files are locked", "the host's own words come back")
	}
}

// Review 2026-11-24: a resumed agent reads as offline until it registers, so a second press would
// start a second roger under the same name. The server takes one resume per agent per while; one
// that failed to start may be asked again at once.
func TestASecondResumeWaitsForTheFirst(t *testing.T) {
	p := newParityRig(t, true)
	code, _ := p.post(t, "/api/edge/agent/resume", `{"name":"watcher"}`)
	require.Equal(t, 200, code)
	code, msg := p.post(t, "/api/edge/agent/resume", `{"name":"watcher"}`)
	require.Equal(t, 409, code)
	require.Contains(t, msg, "watcher is already starting")
	require.Equal(t, []string{"resume watcher"}, p.calls, "the host is asked once")
	clock := time.Now().Add(resumeWait + time.Second)
	p.s.opts.Edge.Now = func() time.Time { return clock }
	code, _ = p.post(t, "/api/edge/agent/resume", `{"name":"watcher"}`)
	require.Equal(t, 200, code, "after the wait it may be asked again")
	p.s.resumeMu.Lock()
	p.s.resumed["old"] = clock.Add(-2 * resumeWait)
	p.s.resumeMu.Unlock()
	p.s.resuming("other", clock)
	p.s.resumeMu.Lock()
	_, kept := p.s.resumed["old"]
	p.s.resumeMu.Unlock()
	require.False(t, kept, "a resume that has had its wait is forgotten")

	f := newParityRig(t, true)
	f.fail = errors.New("could not start")
	code, _ = f.post(t, "/api/edge/agent/resume", `{"name":"watcher"}`)
	require.Equal(t, 502, code)
	f.fail = nil
	code, _ = f.post(t, "/api/edge/agent/resume", `{"name":"watcher"}`)
	require.Equal(t, 200, code, "a resume that did not start may be asked again at once")
}

// Review 2026-11-24: a name another roger here already uses is the owner's to change, said as 409
// with the host's reason, not as a host failure.
func TestATakenNameIsTheOwnersToChange(t *testing.T) {
	p := newParityRig(t, true)
	p.fail = edge.ErrInstanceNameTaken
	code, msg := p.post(t, "/api/edge/self/name", `{"name":"scout"}`)
	require.Equal(t, 409, code)
	require.Contains(t, msg, "that name is taken")
}

// "resume and remove act only on an offline agent", and a rename the terminal would refuse.
func TestTheConsoleRefusesWhatTheTerminalWouldNotOffer(t *testing.T) {
	p := newParityRig(t, true)
	for _, c := range []struct {
		path, body string
		code       int
		says       string
	}{
		{"/api/edge/agent/resume", `{"name":"scout"}`, 409, "scout is running"},
		{"/api/edge/agent/remove", `{"name":"scout"}`, 409, "scout is running"},
		{"/api/edge/agent/resume", `{"name":"ghost"}`, 409, "no agent named ghost is kept here"},
		{"/api/edge/agent/remove", `{"name":"ghost"}`, 409, "no agent named ghost is kept here"},
		{"/api/edge/agent/resume", `{"name":""}`, 400, "an instance needs a name"},
		{"/api/edge/agent/remove", `{"name":"a/b"}`, 400, "cannot contain '/'"},
		{"/api/edge/agent/resume", `{}`, 400, "an instance needs a name"},
		{"/api/edge/agent/remove", `not json`, 400, `the body is {"name": "..."}`},
		{"/api/edge/self/name", `{"name":""}`, 400, "an instance needs a name"},
		{"/api/edge/self/name", `{"name":"   "}`, 400, "an instance needs a name"},
		{"/api/edge/self/name", `{"name":"../etc"}`, 400, "cannot contain '/'"},
		{"/api/edge/self/name", `{"name":"two words"}`, 400, ""},
		{"/api/edge/self/name", `{"name":"` + strings.Repeat("a", edge.MaxInstanceName+1) + `"}`, 400, "at most"},
		{"/api/edge/self/name", `{"name":"<b>"}`, 400, ""},
	} {
		code, msg := p.post(t, c.path, c.body)
		require.Equal(t, c.code, code, "%s %s: %s", c.path, c.body, msg)
		require.Contains(t, msg, c.says, "%s %s", c.path, c.body)
	}
	require.Empty(t, p.calls, "the host is never called for a refused request")
}

// "a build that cannot do one of these does not offer it", and the @security scenario.
func TestTheNewEdgeWritesAreGuarded(t *testing.T) {
	none := newParityRig(t, false)
	for _, path := range parityRoutes {
		code, _ := none.post(t, path, `{"name":"watcher"}`)
		require.Equal(t, 501, code, "%s: a build that cannot do it says so", path)
	}
	m := none.snap(t)
	require.Equal(t, false, m["agents_manage"])
	require.Equal(t, false, m["rename_self"])
	require.Nil(t, m["allow_line"], "no key, no line")

	p := newParityRig(t, true)
	for _, path := range parityRoutes {
		resp, err := http.Post(p.srv.URL+path, "application/json", strings.NewReader(`{"name":"watcher"}`))
		require.NoError(t, err)
		resp.Body.Close()
		require.Equal(t, 403, resp.StatusCode, "%s with no token", path)
		g, err := http.Get(p.srv.URL + path + "?t=" + p.s.Token())
		require.NoError(t, err)
		g.Body.Close()
		require.Equal(t, 405, g.StatusCode, "%s is POST only", path)
		code, msg := p.post(t, path, `{"name":"watcher","pad":"`+strings.Repeat("x", 2<<20)+`"}`)
		require.Equal(t, 400, code, "%s refuses a large body", path)
		require.Contains(t, msg, "at most 4 KiB", "and says why")
	}
	require.Empty(t, p.calls)
}

// What the browser needs to offer the three, read with the Edge: whether each is wired, this
// roger's own name, and the allow line with the public key.
func TestTheEdgeSnapshotOffersTheThreeWhenWired(t *testing.T) {
	m := newParityRig(t, true).snap(t)
	require.Equal(t, true, m["agents_manage"])
	require.Equal(t, true, m["rename_self"])
	require.Equal(t, "roger", m["self_instance"])
	require.Equal(t, "roger edge authority allow c0ffee", m["allow_line"])

	// a key hook that has no key draws no line
	p := newParityRig(t, true)
	p.s.opts.Edge.UserKey = func() string { return "" }
	require.Nil(t, p.snap(t)["allow_line"])
	// resume and remove are offered only when the server can tell an offline agent from a running one
	p.s.opts.Edge.Household = nil
	require.Equal(t, false, p.snap(t)["agents_manage"])
	code, _ := p.post(t, "/api/edge/agent/resume", `{"name":"watcher"}`)
	require.Equal(t, 501, code)
}

// The page: each new action is drawn only when the snapshot says it works, remove asks first, and
// the three post to their routes.
func TestThePageWiresTheThreeWrites(t *testing.T) {
	js := consoleJS(t)
	for _, want := range []string{
		`apiPost("/api/edge/agent/resume", { name: a.name })`,
		`apiPost("/api/edge/agent/remove", { name: a.name })`,
		`if (d.agents_manage)`,
		"edgeSelf.keep(bar, d)",
		"edgeSelf.draw(document, bar, d)",
		`window.confirm("Remove " + a.name + "?`,
		`it is no longer kept and will not be offered to resume. A roger that is running is not stopped.`,
		`resuming " + a.name + ": it returns to the rogers here shortly`,
		`if (edgeFormBusy(bar)) return;`,
	} {
		require.Contains(t, js, want)
	}
}

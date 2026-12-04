package webui

// console_bdd_test.go runs features/console/theme.feature and features/console/fold.feature under
// godog, against the real server and the real browser scripts (run by node over a small fake page).

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/cucumber/godog"
	"github.com/stretchr/testify/require"

	"rogerai.fm/roger/v7/internal/bddrun"
)

// runNode runs a harness against one of the console's scripts and decodes what it prints.
func runNode(t require.TestingT, dir, script, harness string, in, out any) {
	node, err := exec.LookPath("node")
	require.NoError(t, err, "node runs the console's scripts")
	h := filepath.Join(dir, "h.js")
	require.NoError(t, os.WriteFile(h, []byte(harness), 0o600))
	abs, err := filepath.Abs(script)
	require.NoError(t, err)
	arg, err := json.Marshal(in)
	require.NoError(t, err)
	b, err := exec.Command(node, h, abs, string(arg)).CombinedOutput()
	require.NoError(t, err, string(b))
	require.NoError(t, json.Unmarshal(b, out), string(b))
}

// ---- features/console/theme.feature ----

const themeHarness = `
const r = require(process.argv[2]), arg = JSON.parse(process.argv[3]);
function E() { this.attrs = {}; this.on = {}; }
E.prototype.setAttribute = function (k, v) { this.attrs[k] = v; };
E.prototype.getAttribute = function (k) { return this.attrs[k] === undefined ? null : this.attrs[k]; };
E.prototype.removeAttribute = function (k) { delete this.attrs[k]; };
E.prototype.addEventListener = function (n, f) { this.on[n] = f; };
(async function () {
  const root = new E(), btn = new E(), out = { steps: [], saved: [], errors: [] };
  if (arg.mark) root.setAttribute("data-theme", arg.mark);
  const say = function () { return { mark: root.getAttribute("data-theme") || "", text: btn.textContent, label: btn.attrs["aria-label"] }; };
  r.mount({ documentElement: root }, btn, {
    save: function (t) { out.saved.push(t); return arg.fail ? Promise.reject(new Error("the config is locked")) : Promise.resolve(); },
    error: function (e) { out.errors.push(e.message); } });
  out.start = say();
  for (let i = 0; i < arg.presses; i++) {
    btn.on.click(); out.steps.push(say());
    await new Promise(function (ok) { setImmediate(ok); });
  }
  out.end = say();
  console.log(JSON.stringify(out));
})();`

type themeLook struct{ Mark, Text, Label string }

type themeBDD struct {
	t       *testing.T
	saved   string // what roger's config holds
	fail    bool
	presses int
	page    string
	res     struct {
		Start, End    themeLook
		Steps         []themeLook
		Saved, Errors []string
	}
	reqCode  int
	reqSaved []string
}

func (s *themeBDD) serve() string {
	srv, _ := themeServer(s.t, Options{Theme: func() string { return s.saved }})
	_, body := reportDo(s.t, "GET", srv.URL+"/", "")
	return body
}

// mark is the theme the served page carries, as the browser would read it.
func (s *themeBDD) mark() string {
	m := regexp.MustCompile(`<html lang="en" data-theme="([^"]+)">`).FindStringSubmatch(s.serve())
	if m == nil {
		return ""
	}
	return m[1]
}

func (s *themeBDD) run(ctx context.Context) {
	runNode(godog.T(ctx), s.t.TempDir(), "assets/console-theme.js", themeHarness,
		map[string]any{"mark": s.mark(), "fail": s.fail, "presses": s.presses}, &s.res)
}

func (s *themeBDD) controlSays(ctx context.Context, want string) error {
	s.presses = 0
	s.run(ctx)
	require.Equal(godog.T(ctx), "theme "+want, s.res.Start.Text)
	return nil
}

func (s *themeBDD) servedPlain(ctx context.Context) error {
	require.Contains(godog.T(ctx), s.serve(), `<html lang="en">`, "no theme of its own")
	return nil
}

func (s *themeBDD) servedMarked(ctx context.Context, theme string) error {
	require.Equal(godog.T(ctx), theme, s.mark())
	return nil
}

func (s *themeBDD) request(ctx context.Context, req string) error {
	var saved []string
	srv, token := themeServer(s.t, Options{SaveTheme: func(th string) error { saved = append(saved, th); return nil }})
	if req == "POST /api/theme with a body that is not JSON" {
		s.reqCode, _ = themePost(s.t, srv.URL+"/api/theme", token, "not json")
		s.reqSaved = saved
		return nil
	}
	m := regexp.MustCompile(`^(POST|GET) (\S+)(?: (\{.*\}))? with (the token|no token)$`).FindStringSubmatch(req)
	if m == nil {
		return fmt.Errorf("a request this suite cannot send: %s", req)
	}
	tok := token
	if m[4] == "no token" {
		tok = ""
	}
	if m[1] == "GET" {
		s.reqCode, _ = reportDo(s.t, "GET", srv.URL+m[2], tok)
	} else {
		s.reqCode, _ = themePost(s.t, srv.URL+m[2], tok, m[3])
	}
	s.reqSaved = saved
	return nil
}

func TestThemeFeature(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	s := &themeBDD{t: t}
	suite := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			sc.Before(func(c context.Context, _ *godog.Scenario) (context.Context, error) {
				*s = themeBDD{t: t}
				return c, nil
			})
			sc.Given(`^no theme is saved$`, func() { s.saved = "" })
			sc.Given(`^the theme "([^"]*)" is saved$`, func(th string) { s.saved = th })
			sc.Given(`^the owner picked "([^"]*)"$`, func(ctx context.Context, th string) error {
				// The pick goes through the console's own save, into what the next start reads.
				srv, token := themeServer(s.t, Options{SaveTheme: func(v string) error { s.saved = v; return nil }})
				code, _ := themePost(s.t, srv.URL+"/api/theme", token, `{"theme":"`+th+`"}`)
				require.Equal(godog.T(ctx), 200, code)
				return nil
			})
			sc.When(`^the console is started again on another port$`, func() {})
			sc.Given(`^the config holds a theme of "(.*)"$`, func(v string) { s.saved = strings.ReplaceAll(v, `\"`, `"`) })
			sc.Given(`^saving fails$`, func() { s.fail = true })
			sc.Then(`^the page is served with no theme of its own$`, s.servedPlain)
			sc.Then(`^the page is served already marked "([^"]*)"$`, s.servedMarked)
			sc.Then(`^it is dark on a system set to dark and light on a system set to light$`, func(ctx context.Context) {
				themeCSSHolds(godog.T(ctx))
			})
			sc.Then(`^it is drawn (light|dark) whatever the system is set to$`, func(ctx context.Context, th string) error {
				require.Equal(godog.T(ctx), th, s.mark())
				themeCSSHolds(godog.T(ctx)) // a picked theme is a [data-theme] rule the system cannot undo
				return nil
			})
			sc.Step(`^the control says "([^"]*)"$`, s.controlSays)
			sc.When(`^the owner presses it three times$`, func(ctx context.Context) { s.presses = 3; s.run(ctx) })
			sc.When(`^the owner presses the control$`, func(ctx context.Context) { s.presses = 1; s.run(ctx) })
			sc.Then(`^it says "([^"]*)", then "([^"]*)", then "([^"]*)"$`, func(ctx context.Context, a, b, c string) {
				got := []string{}
				for _, st := range s.res.Steps {
					got = append(got, st.Text)
				}
				require.Equal(godog.T(ctx), []string{"theme " + a, "theme " + b, "theme " + c}, got)
			})
			sc.Then(`^each press changes the page at once, without a reload$`, func(ctx context.Context) {
				require.Equal(godog.T(ctx), []string{"light", "dark", ""},
					[]string{s.res.Steps[0].Mark, s.res.Steps[1].Mark, s.res.Steps[2].Mark})
			})
			sc.Then(`^each press saves the choice$`, func(ctx context.Context) {
				require.Equal(godog.T(ctx), []string{"light", "dark", "auto"}, s.res.Saved)
			})
			sc.Then(`^the error is shown$`, func(ctx context.Context) {
				require.Equal(godog.T(ctx), []string{"the config is locked"}, s.res.Errors)
			})
			sc.Then(`^the page and the control go back to the theme they had$`, func(ctx context.Context) {
				require.Equal(godog.T(ctx), s.res.Start, s.res.End)
			})
			sc.Then(`^it is a button in the header with a visible focus ring$`, func(ctx context.Context) {
				T := godog.T(ctx)
				html, err := os.ReadFile("assets/console.html")
				require.NoError(T, err)
				head := string(html)[strings.Index(string(html), `<header class="topbar">`):strings.Index(string(html), `</header>`)]
				require.Regexp(T, `<button[^>]*id="theme-btn"[^>]*type="button"`, head)
				css, err := os.ReadFile("assets/console.css")
				require.NoError(T, err)
				require.Contains(T, string(css), ".theme-btn:focus-visible { outline: 2px solid")
			})
			sc.Then(`^a screen reader hears "theme" and the choice in force$`, func(ctx context.Context) {
				s.run(ctx)
				require.Equal(godog.T(ctx), "theme: auto. press to change", s.res.Start.Label)
			})
			sc.When(`^"(.*)" is sent to the console$`, s.request)
			sc.Then(`^it is answered (\d+)$`, func(ctx context.Context, code int) {
				require.Equal(godog.T(ctx), code, s.reqCode)
				if code != 200 {
					require.Empty(godog.T(ctx), s.reqSaved, "a refused request saves nothing")
				}
			})
			sc.Then(`^every colour the console draws with is defined in the dark theme and in the light one$`, func(ctx context.Context) {
				themeCSSHolds(godog.T(ctx))
			})
			sc.Then(`^a dark page under a light system uses the same values as a dark page under a dark system$`, func(ctx context.Context) {
				themeCSSHolds(godog.T(ctx))
			})
		},
		Options: &godog.Options{Format: "progress", TestingT: t, Strict: true, Paths: []string{"../../features/console/theme.feature"}},
	}
	if bddrun.Run(suite) != 0 {
		t.Fatal("the console theme scenarios failed")
	}
}

// ---- features/console/fold.feature ----

// foldHarness mounts console-fold.js on a fake page holding the real page's sections, then plays
// the owner's actions: click:<name>, all, reload, show:<name> (a hidden section appears), and
// draw:<name>:<text> (the page fills a section).
const foldHarness = `
const r = require(process.argv[2]), arg = JSON.parse(process.argv[3]);
function E(tag) { this.tag = tag; this.attrs = {}; this.on = {}; this.kids = []; this.hidden = false; this.textContent = ""; this.parentNode = null; }
E.prototype.setAttribute = function (k, v) { this.attrs[k] = String(v); };
E.prototype.getAttribute = function (k) { return this.attrs[k] === undefined ? null : this.attrs[k]; };
E.prototype.addEventListener = function (n, f) { this.on[n] = f; };
E.prototype.appendChild = function (c) { this.kids.push(c); c.parentNode = this; return c; };
const out = { threw: "" };
let kept = arg.kept, watchers = [];
const store = arg.storage === "throw"
  ? function () { return { getItem: function () { throw new Error("denied"); }, setItem: function () { throw new Error("denied"); } }; }
  : function () { return { getItem: function () { return kept; }, setItem: function (k, v) { kept = v; } }; };
const panel = new E("section"); panel.setAttribute("role", "tabpanel");
const wraps = {}, bodies = {}, heads = [];
arg.sections.forEach(function (s) {
  const w = new E("div"); w.hidden = !s.shown; w.parentNode = panel; wraps[s.name] = w;
  bodies["fold-" + s.name] = new E("div");
});
let page, all;
function mount() {
  heads.length = 0; watchers = [];
  arg.sections.forEach(function (s) {
    const h = new E("h3"); h.setAttribute("data-fold", s.name); h.textContent = s.title; h.parentNode = wraps[s.name]; heads.push(h);
  });
  all = new E("button");
  page = { querySelectorAll: function () { return heads; }, getElementById: function (id) { return bodies[id] || null; },
    createElement: function (t) { return new E(t); } };
  r.mount(page, { store: store, all: all, watch: function (again) { watchers.push(again); } });
}
try {
  mount();
  (arg.actions || []).forEach(function (a) {
    const p = a.split(":");
    if (p[0] === "click") heads.filter(function (h) { return h.getAttribute("data-fold") === p[1]; })[0].kids[0].on.click();
    else if (p[0] === "all") all.on.click();
    else if (p[0] === "reload") mount();
    else if (p[0] === "show") { wraps[p[1]].hidden = false; watchers.forEach(function (w) { w(); }); }
    else if (p[0] === "draw") bodies["fold-" + p[1]].textContent = p.slice(2).join(":");
  });
} catch (e) { out.threw = String(e && e.message || e); }
out.sections = {};
heads.forEach(function (h) {
  const n = h.getAttribute("data-fold"), b = h.kids[0];
  out.sections[n] = { closed: bodies["fold-" + n].hidden, expanded: b ? b.getAttribute("aria-expanded") : "", button: b ? b.tag : "",
    words: b ? b.textContent : h.textContent, text: bodies["fold-" + n].textContent };
});
out.all = { text: all.textContent, hidden: !!all.hidden };
out.kept = kept;
console.log(JSON.stringify(out));`

type foldSection struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	Shown bool   `json:"shown"`
}

type foldState struct {
	Closed        bool
	Expanded      string
	Button, Words string
	Text          string
}

type foldBDD struct {
	t        *testing.T
	sections []foldSection
	kept     any
	storage  string
	actions  []string
	target   string
	res      struct {
		Threw    string
		Sections map[string]foldState
		All      struct {
			Text   string
			Hidden bool
		}
		Kept any
	}
}

// pageSections are the EDGE tab's foldable sections, read from the real page.
func pageSections(t require.TestingT) []foldSection {
	html, err := os.ReadFile("assets/console.html")
	require.NoError(t, err)
	var out []foldSection
	for _, m := range regexp.MustCompile(`<h3 class="sub-head" data-fold="([^"]+)">([^<]+)</h3>`).FindAllStringSubmatch(string(html), -1) {
		out = append(out, foldSection{Name: m[1], Title: m[2], Shown: true})
	}
	require.Len(t, out, 10)
	return out
}

func (s *foldBDD) run(ctx context.Context) {
	runNode(godog.T(ctx), s.t.TempDir(), "assets/console-fold.js", foldHarness,
		map[string]any{"kept": s.kept, "storage": s.storage, "sections": s.sections, "actions": s.actions}, &s.res)
}

func (s *foldBDD) act(a string) { s.actions = append(s.actions, a) }

func (s *foldBDD) closedNames(ctx context.Context) []string {
	s.run(ctx)
	var out []string
	for _, sec := range s.sections {
		if s.res.Sections[sec.Name].Closed {
			out = append(out, sec.Name)
		}
	}
	return out
}

func (s *foldBDD) hide(names ...string) {
	for i := range s.sections {
		for _, n := range names {
			if s.sections[i].Name == n {
				s.sections[i].Shown = false
			}
		}
	}
}

func (s *foldBDD) allOpen(ctx context.Context) {
	T := godog.T(ctx)
	s.run(ctx)
	require.Empty(T, s.res.Threw)
	for _, sec := range s.sections {
		st := s.res.Sections[sec.Name]
		require.False(T, st.Closed, sec.Name)
		require.Equal(T, "button", st.Button, "%s is a button", sec.Name)
		require.Equal(T, "true", st.Expanded, "%s says it is open", sec.Name)
		require.Equal(T, sec.Title, st.Words, "the button carries the heading's words, as text")
	}
}

func TestFoldFeature(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	s := &foldBDD{t: t}
	name := func(title string) string { return strings.ToLower(title) }
	suite := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			sc.Before(func(c context.Context, _ *godog.Scenario) (context.Context, error) {
				*s = foldBDD{t: t, storage: "ok", sections: pageSections(t)}
				return c, nil
			})
			sc.Given(`^the browser has kept no closed sections$`, func() { s.kept = nil })
			sc.Given(`^the browser has kept "([^"]*)" and "([^"]*)" as closed$`, func(a, b string) { s.kept = a + " " + b })
			sc.Given(`^the browser has kept "([^"]*)" and the page has no such section$`, func(a string) { s.kept = a })
			sc.Given(`^the browser's kept list holds markup$`, func() { s.kept = `<img src=x onerror=alert(1)> <b>events</b>` })
			sc.Given(`^the browser's storage cannot be read or written$`, func() { s.storage = "throw" })
			sc.Given(`^some sections are open$`, func() {})
			sc.Given(`^some sections are not shown on this machine$`, func() { s.hide("alarms", "alert-sinks", "grants") })
			sc.Given(`^every section that is shown is closed$`, func() {
				for _, sec := range s.sections {
					if sec.Shown {
						s.act("click:" + sec.Name)
					}
				}
			})
			sc.Given(`^the Edge shows no sections$`, func() {
				for i := range s.sections {
					s.sections[i].Shown = false
				}
			})
			sc.Given(`^the (\w+) section is closed$`, func(title string) { s.act("click:" + name(title)) })
			sc.When(`^the owner presses the "([^"]*)" heading$`, func(title string) { s.target = "click:" + name(title); s.act(s.target) })
			sc.When(`^the owner presses it( again)?$`, func(string) { s.act(s.target) })
			sc.When(`^the console's page is loaded again at the same address$`, func() { s.act("reload") })
			sc.When(`^a section that was not shown appears, open$`, func() { s.act("show:grants") })
			sc.When(`^a new call is raised$`, func() { s.act("draw:trouble:rack-b cpu_temp > 85") })
			sc.When(`^the owner opens (\w+)$`, func(title string) { s.act("click:" + name(title)) })
			sc.When(`^the owner closes a section$`, func() { s.act("click:events") })
			sc.Then(`^every section heading is a button that says it is open$`, s.allOpen)
			sc.Then(`^every section starts open$`, s.allOpen)
			sc.Then(`^every section is open$`, s.allOpen)
			sc.Then(`^the control (?:at the top )?says "([^"]*)"$`, func(ctx context.Context, want string) {
				s.run(ctx)
				require.Equal(godog.T(ctx), want, s.res.All.Text)
				require.False(godog.T(ctx), s.res.All.Hidden)
				s.target = "all"
			})
			sc.Then(`^the control is not shown$`, func(ctx context.Context) {
				s.run(ctx)
				require.True(godog.T(ctx), s.res.All.Hidden)
			})
			sc.Then(`^the Events section is hidden at once$`, func(ctx context.Context) {
				require.Equal(godog.T(ctx), []string{"events"}, s.closedNames(ctx))
			})
			sc.Then(`^the heading says it is closed$`, func(ctx context.Context) {
				s.run(ctx)
				require.Equal(godog.T(ctx), "false", s.res.Sections["events"].Expanded)
			})
			sc.Then(`^the browser keeps the closed list$`, func(ctx context.Context) {
				s.run(ctx)
				require.Equal(godog.T(ctx), "events", s.res.Kept)
			})
			sc.Then(`^the section is shown and the heading says it is open$`, func(ctx context.Context) {
				s.run(ctx)
				require.False(godog.T(ctx), s.res.Sections["events"].Closed)
				require.Equal(godog.T(ctx), "true", s.res.Sections["events"].Expanded)
			})
			sc.Then(`^both sections are closed$`, func(ctx context.Context) {
				require.Equal(godog.T(ctx), []string{"events", "grants"}, s.closedNames(ctx))
			})
			sc.Then(`^the others are open$`, func(ctx context.Context) {
				require.Len(godog.T(ctx), s.closedNames(ctx), 2)
			})
			sc.Then(`^every section is closed and the control says "([^"]*)"$`, func(ctx context.Context, want string) {
				require.Len(godog.T(ctx), s.closedNames(ctx), len(s.sections))
				require.Equal(godog.T(ctx), want, s.res.All.Text)
			})
			sc.Then(`^the call is there$`, func(ctx context.Context) {
				T := godog.T(ctx)
				s.run(ctx)
				require.False(T, s.res.Sections["trouble"].Closed)
				require.Equal(T, "rack-b cpu_temp > 85", s.res.Sections["trouble"].Text, "a closed section was filled all along")
				require.NotContains(T, string(must(os.ReadFile("assets/console.js"))), `"fold-`, "no drawing code skips a closed section")
			})
			sc.Then(`^it closes$`, func(ctx context.Context) {
				require.Equal(godog.T(ctx), []string{"events"}, s.closedNames(ctx))
			})
			sc.Then(`^nothing is reported as an error$`, func(ctx context.Context) {
				s.run(ctx)
				require.Empty(godog.T(ctx), s.res.Threw)
			})
			sc.Then(`^nothing is closed because of it$`, func(ctx context.Context) {
				require.Empty(godog.T(ctx), s.closedNames(ctx))
			})
			sc.Then(`^the next press keeps a list without "([^"]*)"$`, func(ctx context.Context, gone string) {
				s.act("click:events")
				s.run(ctx)
				require.Equal(godog.T(ctx), "events", s.res.Kept)
				require.NotContains(godog.T(ctx), s.res.Kept, gone)
			})
			sc.Then(`^no section is closed$`, func(ctx context.Context) {
				require.Empty(godog.T(ctx), s.closedNames(ctx))
			})
			sc.Then(`^none of it is written into the page$`, func(ctx context.Context) {
				s.allOpen(ctx) // every heading still carries only its own words
				require.NotContains(godog.T(ctx), string(must(os.ReadFile("assets/console-fold.js"))), "innerHTML")
			})
			sc.Then(`^the console has no route for folds$`, func(ctx context.Context) {
				srv, token := themeServer(t, Options{})
				code, _ := themePost(t, srv.URL+"/api/folds", token, `{"folded":["events"]}`)
				require.Equal(godog.T(ctx), 404, code)
			})
			sc.Then(`^the served page carries nothing about folds$`, func(ctx context.Context) {
				srv, _ := themeServer(t, Options{})
				_, body := reportDo(t, "GET", srv.URL+"/", "")
				require.NotContains(godog.T(ctx), body, "data-folded")
			})
			sc.Then(`^the page's script sends nothing when a section is closed$`, func(ctx context.Context) {
				js := string(must(os.ReadFile("assets/console-fold.js")))
				for _, banned := range []string{"fetch(", "XMLHttpRequest", "apiPost", "/api/", "sendBeacon"} {
					require.NotContains(godog.T(ctx), js, banned)
				}
			})
		},
		Options: &godog.Options{Format: "progress", TestingT: t, Strict: true, Paths: []string{"../../features/console/fold.feature"}},
	}
	if bddrun.Run(suite) != 0 {
		t.Fatal("the console fold scenarios failed")
	}
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}

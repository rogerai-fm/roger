package webui

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The page: every EDGE section heading names its fold, each fold has the body it closes, the
// names are ones the server accepts, and the page wires the script.
func TestEveryEdgeSectionCanBeFolded(t *testing.T) {
	b, err := os.ReadFile("assets/console.html")
	require.NoError(t, err)
	html := string(b)
	i, j := strings.Index(html, `id="panel-edge"`), strings.Index(html, `id="panel-settings"`)
	require.True(t, i > 0 && j > i)
	edge := html[i:j]
	heads := regexp.MustCompile(`<h3 class="sub-head"([^>]*)>([^<]+)</h3>`).FindAllStringSubmatch(edge, -1)
	var names, titles []string
	for _, h := range heads {
		m := regexp.MustCompile(`^ data-fold="([^"]+)"$`).FindStringSubmatch(h[1])
		require.NotNil(t, m, "the %q heading names its fold", h[2])
		names = append(names, m[1])
		titles = append(titles, h[2])
		require.Equal(t, 1, strings.Count(html, `<div class="fold-body" id="fold-`+m[1]+`">`), "one body for %q", m[1])
		// the body opens straight after its heading
		require.Regexp(t, `data-fold="`+m[1]+`">[^<]+</h3>\s*<div class="fold-body" id="fold-`+m[1]+`">`, edge)
	}
	require.Equal(t, []string{"Candidates", "Sessions", "Andon", "Trouble", "Events", "Expected", "Standing", "Alarms", "Where alerts go", "Grants"}, titles)
	seen := map[string]bool{}
	for _, n := range names {
		require.Regexp(t, `^[a-z0-9-]+$`, n, "a plain name: the kept list is split on spaces")
		require.False(t, seen[n], "no name twice: %s", n)
		seen[n] = true
	}
	require.Equal(t, len(names), strings.Count(html, `class="fold-body"`), "no body without a heading")
	// What each section holds is inside its body, and the next heading is not: closing a body
	// hides its own section and nothing else. The body's end is found by counting its divs.
	tag := regexp.MustCompile(`<div\b|</div>`)
	for name, id := range map[string]string{
		"candidates": "edge-candidates", "sessions": "edge-sessions", "andon": "edge-andon", "trouble": "edge-trouble",
		"events": "edge-events", "expected": "edge-drift", "standing": "edge-schedule", "alarms": "edge-rules",
		"alert-sinks": "edge-sinks", "grants": "edge-grants",
	} {
		at := strings.Index(html, `<div class="fold-body" id="fold-`+name+`">`)
		require.True(t, at > 0, name)
		depth, end := 0, -1
		for _, m := range tag.FindAllStringIndex(html[at:], -1) {
			if html[at+m[0]:at+m[1]] == "</div>" {
				depth--
			} else {
				depth++
			}
			if depth == 0 {
				end = at + m[1]
				break
			}
		}
		require.True(t, end > at, "the %s body is closed", name)
		body := html[at:end]
		require.Contains(t, body, `id="`+id+`"`, "%s is inside the %s section", id, name)
		require.NotContains(t, body, "data-fold=", "no other heading is inside the %s section", name)
		require.Equal(t, 1, strings.Count(body, `class="fold-body"`), "no body inside the %s body", name)
	}
	require.Regexp(t, `<button[^>]*id="edge-fold-all"[^>]*type="button" hidden>`, edge, "one control for them all, not shown until the script has named it")
	// "a closed section keeps up": the page fills a section without asking whether it is closed
	require.NotContains(t, consoleJS(t), `"fold-`, "no drawing code looks at a section's body")
	require.Regexp(t, `new MutationObserver\(again\)\.observe\(\$\("panel-edge"\), \{ attributes: true, attributeFilter: \["hidden"\], subtree: true \}\)`, consoleJS(t), "the control is named again when the tab shows or hides a section")
	require.Contains(t, html, `/assets/console-fold.js`)
	require.Contains(t, consoleJS(t), "window.RogerConsoleFold.mount(")
	require.Regexp(t, `RogerConsoleFold\.mount\(document, \{[^}]*store: function \(\) \{ return window\.localStorage; \}`, consoleJS(t), "the list is kept in the browser")
	css, err := os.ReadFile("assets/console.css")
	require.NoError(t, err)
	require.Contains(t, string(css), `.fold-btn[aria-expanded="false"]`)
	require.Contains(t, string(css), ".fold-btn:focus-visible")
}

// @security "folding adds no way to write to the machine": no route, nothing on the served page,
// and the script has no way to send anything.
func TestFoldingIsKeptInTheBrowserOnly(t *testing.T) {
	srv, token := themeServer(t, Options{})
	code, _ := themePost(t, srv.URL+"/api/folds", token, `{"folded":["events"]}`)
	require.Equal(t, 404, code, "there is no route for folds")
	_, body := reportDo(t, "GET", srv.URL+"/", "")
	require.NotContains(t, body, "data-folded", "the served page carries nothing about folds")
	js, err := os.ReadFile("assets/console-fold.js")
	require.NoError(t, err)
	for _, banned := range []string{"fetch(", "XMLHttpRequest", "apiPost", "/api/", "innerHTML", "sendBeacon"} {
		require.NotContains(t, string(js), banned, "the fold script sends nothing and draws no markup")
	}
	require.NotContains(t, consoleJS(t), "/api/folds")
}

// The script: presses, the control for all, what the browser keeps, a browser that keeps nothing,
// a stale name. It runs under node.
func TestTheFoldControlClosesOpensAndKeeps(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	const harness = `
const r = require(process.argv[2]);
function E(tag) { this.tag = tag; this.attrs = {}; this.on = {}; this.kids = []; this.hidden = false; this.textContent = ""; }
E.prototype.setAttribute = function (k, v) { this.attrs[k] = String(v); };
E.prototype.getAttribute = function (k) { return this.attrs[k] === undefined ? null : this.attrs[k]; };
E.prototype.addEventListener = function (n, f) { this.on[n] = f; };
E.prototype.appendChild = function (c) { this.kids.push(c); return c; };
function page(names) {
  const heads = [], bodies = {};
  names.forEach(function (n) {
    const h = new E("h3"); h.setAttribute("data-fold", n); h.textContent = n.toUpperCase(); heads.push(h);
    if (n !== "nobody") { bodies["fold-" + n] = new E("div"); }
  });
  return { heads: heads, bodies: bodies,
    querySelectorAll: function (q) { if (q !== "[data-fold]") throw new Error(q); return heads; },
    getElementById: function (id) { return bodies[id] || null; },
    createElement: function (t) { return new E(t); } };
}
function box(v) { const b = { v: v, sets: [], keys: {} };
  b.getItem = function (k) { b.keys[k] = true; return b.v; };
  b.setItem = function (k, x) { b.keys[k] = true; b.v = x; b.sets.push(x); };
  return b; }
const btnOf = function (h) { return h.kids[0]; };
const say = function (d) { return d.heads.map(function (h) {
  const b = btnOf(h); if (!b) return h.attrs["data-fold"] + ":none";
  const body = d.bodies[b.attrs["aria-controls"]];
  return h.attrs["data-fold"] + ":" + (body.hidden ? "closed" : "open") + ":" + b.attrs["aria-expanded"]; }).join(" "); };
const out = {};
let st = box(null), d = page(["events", "grants", "andon"]), all = new E("button");
r.mount(d, { store: function () { return st; }, all: all });
out.start = say(d) + " | " + all.textContent;
const b = btnOf(d.heads[0]);
out.button = [b.tag, b.attrs.type, b.textContent, d.heads[0].textContent, b.attrs["aria-controls"], b.className].join("|");
b.on.click(); out.closed = say(d) + " | " + all.textContent;
b.on.click(); out.opened = say(d);
all.on.click(); out.allClosed = say(d) + " | " + all.textContent;
all.on.click(); out.allOpen = say(d) + " | " + all.textContent;
btnOf(d.heads[1]).on.click(); btnOf(d.heads[0]).on.click();
out.sets = st.sets; out.keys = Object.keys(st.keys);
// the same browser, the page loaded again: what was kept is closed
d = page(["events", "grants", "andon"]); all = new E("button");
r.mount(d, { store: function () { return st; }, all: all });
out.again = say(d) + " | " + all.textContent;
// a kept name the page does not have is dropped at the next press; a heading with no body is left alone
st = box("events gone nobody"); d = page(["events", "grants", "nobody"]);
r.mount(d, { store: function () { return st; } });
out.stale = say(d);
btnOf(d.heads[1]).on.click(); out.staleKept = st.v;
// tampered: markup in the kept list closes nothing and is never drawn
st = box('<img src=x onerror=alert(1)> "events"'); d = page(["events"]);
r.mount(d, { store: function () { return st; } });
out.tampered = say(d) + " | " + btnOf(d.heads[0]).textContent;
// storage that throws when named, when read, when written
const broken = [ function () { throw new Error("denied"); },
  function () { return { getItem: function () { throw new Error("no read"); }, setItem: function () { throw new Error("no write"); } }; },
  function () { return null; } ];
out.broken = broken.map(function (store) {
  const p = page(["events", "grants"]), a = new E("button");
  r.mount(p, { store: store, all: a });
  const first = say(p); btnOf(p.heads[0]).on.click(); a.on.click();
  return first + " -> " + say(p) + " | " + a.textContent; });
d = page([]); all = new E("button"); r.mount(d, { store: function () { return box(null); }, all: all });
out.empty = all.hidden;
// sections the owner cannot see do not count: grants sits in a wrapper that is hidden, and the
// tab's own panel being hidden (another tab is up) hides nothing from the count
const panel = { hidden: true, getAttribute: function (k) { return k === "role" ? "tabpanel" : null; } };
const wrap = { hidden: true, parentNode: panel, getAttribute: function () { return null; } };
d = page(["events", "grants"]); d.heads[0].parentNode = panel; d.heads[1].parentNode = wrap; all = new E("button");
const ui = {};
r.mount(d, { store: function () { return box(null); }, all: all, watch: function (again) { ui.refresh = again; } });
out.unseen = [all.textContent];
btnOf(d.heads[0]).on.click(); out.unseen.push(all.textContent);
wrap.hidden = false; ui.refresh(); out.unseen.push(all.textContent);
all.on.click(); out.unseen.push(say(d) + " | " + all.textContent);
wrap.hidden = true; d.heads[0].parentNode = wrap; ui.refresh(); out.unseen.push(String(all.hidden));
console.log(JSON.stringify(out));`
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "h.js"), []byte(harness), 0o600))
	script, err := filepath.Abs("assets/console-fold.js")
	require.NoError(t, err)
	b, err := exec.Command(node, filepath.Join(dir, "h.js"), script).CombinedOutput()
	require.NoError(t, err, string(b))
	var out struct {
		Start, Button, Closed, Opened, AllClosed, AllOpen, Again, Stale, StaleKept, Tampered string
		Empty                                                                                bool
		Sets, Keys, Broken, Unseen                                                           []string
	}
	require.NoError(t, json.Unmarshal(b, &out), string(b))
	require.Equal(t, "events:open:true grants:open:true andon:open:true | collapse all", out.Start)
	require.Equal(t, "button|button|EVENTS||fold-events|fold-btn", out.Button, "the heading's words move into a button")
	require.Equal(t, "events:closed:false grants:open:true andon:open:true | collapse all", out.Closed)
	require.Equal(t, "events:open:true grants:open:true andon:open:true", out.Opened)
	require.Equal(t, "events:closed:false grants:closed:false andon:closed:false | expand all", out.AllClosed)
	require.Equal(t, "events:open:true grants:open:true andon:open:true | collapse all", out.AllOpen)
	require.Equal(t, []string{"events", "", "events grants andon", "", "grants", "events grants"}, out.Sets, "every press is kept, in the page's order")
	require.Equal(t, []string{"roger.console.folded"}, out.Keys, "one key")
	require.Equal(t, "events:closed:false grants:closed:false andon:open:true | collapse all", out.Again, "what was kept is closed on the next load")
	require.Equal(t, "events:closed:false grants:open:true nobody:none", out.Stale)
	require.Equal(t, "events grants", out.StaleKept, "names the page does not have are dropped")
	require.Equal(t, "events:open:true | EVENTS", out.Tampered, "markup in the kept list closes nothing and is not drawn")
	for _, got := range out.Broken {
		require.Equal(t, "events:open:true grants:open:true -> events:closed:false grants:closed:false | expand all", got, "a browser that keeps nothing still folds")
	}
	require.True(t, out.Empty, "with no sections there is nothing to collapse")
	require.Equal(t, []string{"collapse all", "expand all", "collapse all",
		"events:closed:false grants:closed:false | expand all", "true"}, out.Unseen, "the control speaks for the sections on show")
}

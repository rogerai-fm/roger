package webui

// edge_self_test.go holds this machine's rename and allow controls (console-edge-self.js) to
// features/edge/console_parity.feature section 6, under node over a small fake page.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

const selfHarness = `
const r = require(process.argv[2]);
function E(doc, tag) { this.doc = doc; this.tag = tag; this.kids = []; this.attrs = {}; this.on = {}; this.value = ""; this.textContent = ""; this.className = ""; this.parentNode = null; }
E.prototype.appendChild = function (c) { this.kids.push(c); c.parentNode = this; return c; };
E.prototype.setAttribute = function (k, v) { this.attrs[k] = String(v); };
E.prototype.getAttribute = function (k) { return this.attrs[k] === undefined ? null : this.attrs[k]; };
E.prototype.addEventListener = function (n, f) { this.on[n] = f; };
E.prototype.focus = function () { this.doc.activeElement = this; };
E.prototype.blur = function () { if (this.doc.activeElement === this) this.doc.activeElement = this.doc.body; };
E.prototype.select = function () {};
E.prototype.all = function () { let out = []; this.kids.forEach(function (k) { out.push(k); out = out.concat(k.all()); }); return out; };
E.prototype.querySelector = function (q) {
  return this.all().filter(function (e) {
    if (q === "input.edge-rename-input") return e.tag === "input" && /\bedge-rename-input\b/.test(e.className);
    if (q === '[data-act="allow"]') return e.attrs["data-act"] === "allow";
    throw new Error("selector " + q);
  })[0] || null;
};
E.prototype.text = function () { return this.textContent + this.kids.map(function (k) { return k.text(); }).join(""); };
const doc = { createElement: function (t) { return new E(doc, t); } };
doc.body = new E(doc, "body"); doc.activeElement = doc.body;
const flush = function () { return new Promise(function (ok) { setImmediate(ok); }); };
(async function () {
  const out = { posts: [], toasts: [], errors: [], copies: [] };
  let answer = null, later = [];
  const bar = new E(doc, "div");
  const ui = r.create({
    post: function (path, body) { out.posts.push(path + " " + JSON.stringify(body)); return new Promise(function (ok, no) { answer = { ok: ok, no: no }; }); },
    redraw: function (d) { poll(d); },
    toast: function (m) { out.toasts.push(m); },
    error: function (e) { out.errors.push(e.message); },
    copy: function (text) { out.copies.push(text); },
    later: function (f) { later.push(f); }
  });
  // poll is the page's one-second redraw: it leaves the bar alone when the module says so.
  function poll(d) { if (ui.keep(bar, d)) return "kept"; bar.kids = []; ui.draw(doc, bar, d); return "drawn"; }
  const words = function () { return bar.all().filter(function (e) { return e.tag === "button"; }).map(function (e) { return e.textContent; }); };
  const input = function () { return bar.querySelector("input.edge-rename-input"); };
  const btn = function (w) { return bar.all().filter(function (e) { return e.tag === "button" && e.textContent === w; })[0]; };
  const d = { self_instance: "roger", rename_self: true, allow_line: "roger edge authority allow c0ffee" };

  poll(d);
  out.start = words();
  btn("rename roger").on.click();
  later.forEach(function (f) { f(); }); later = [];
  out.opened = { value: input().value, focused: doc.activeElement === input(), label: input().attrs["aria-label"], words: words() };
  // the owner types, then clicks somewhere else; two polls go by
  const box = input();
  box.value = "workbench";
  doc.body.focus();
  out.polls = [poll(d), poll(d)];
  out.kept = { same: input() === box, value: input().value, focused: doc.activeElement === box };
  // Enter twice, fast: one request
  box.on.keydown({ key: "Enter", preventDefault: function () {} });
  box.on.keydown({ key: "Enter", preventDefault: function () {} });
  out.postsAfterTwoEnters = out.posts.slice();
  // refused: the box stays, with what was typed, and may be sent again
  answer.no(new Error("that name is taken by another running instance on this node")); await flush();
  out.refused = { errors: out.errors.slice(), still: input() === box, value: box.value };
  box.on.keydown({ key: "Enter", preventDefault: function () {} });
  out.postsAfterRetry = out.posts.length;
  answer.ok({ self_instance: "workbench", rename_self: true, allow_line: d.allow_line }); await flush();
  out.saved = { toasts: out.toasts.slice(), open: !!input(), words: words() };
  // Escape closes without sending
  btn("rename workbench").on.click(); later.forEach(function (f) { f(); }); later = [];
  const n = out.posts.length;
  input().on.keydown({ key: "Escape", preventDefault: function () {} });
  out.escaped = { open: !!input(), sent: out.posts.length - n };
  // allow: shown, kept through a poll, copied, focus stays on the button, hidden again
  const dd = { self_instance: "workbench", rename_self: true, allow_line: d.allow_line };
  poll(dd);
  bar.querySelector('[data-act="allow"]').on.click();
  const allow = bar.querySelector('[data-act="allow"]');
  out.allow = { text: bar.text(), expanded: allow.attrs["aria-expanded"], focused: doc.activeElement === allow, word: allow.textContent };
  poll(dd);
  out.allowAfterPoll = bar.text().indexOf("roger edge authority allow c0ffee") >= 0;
  btn("copy").on.click();
  bar.querySelector('[data-act="allow"]').on.click();
  out.allowHidden = bar.text().indexOf("c0ffee") < 0;
  // a build that offers neither draws nothing
  bar.kids = []; ui.draw(doc, bar, { self_instance: "x" });
  out.none = bar.kids.length;
  // a name is text
  bar.kids = []; ui.draw(doc, bar, { self_instance: "<img src=x onerror=alert(1)>", rename_self: true });
  out.evil = words()[0];
  console.log(JSON.stringify(out));
})();`

func TestThisMachinesRenameAndAllowControls(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "h.js"), []byte(selfHarness), 0o600))
	script, err := filepath.Abs("assets/console-edge-self.js")
	require.NoError(t, err)
	b, err := exec.Command(node, filepath.Join(dir, "h.js"), script).CombinedOutput()
	require.NoError(t, err, string(b))
	var out struct {
		Start, PostsAfterTwoEnters, Toasts, Errors, Copies, Polls []string
		Opened                                                    struct {
			Value, Label string
			Focused      bool
			Words        []string
		}
		Kept struct {
			Same, Focused bool
			Value         string
		}
		Refused struct {
			Errors []string
			Still  bool
			Value  string
		}
		PostsAfterRetry int
		Saved           struct {
			Toasts, Words []string
			Open          bool
		}
		Escaped struct {
			Open bool
			Sent int
		}
		Allow struct {
			Text, Expanded, Word string
			Focused              bool
		}
		AllowAfterPoll, AllowHidden bool
		None                        int
		Evil                        string
	}
	require.NoError(t, json.Unmarshal(b, &out), string(b))
	require.Equal(t, []string{"rename roger", "allow a machine"}, out.Start)
	require.Equal(t, "roger", out.Opened.Value, "the box is filled with this roger's name")
	require.True(t, out.Opened.Focused, "and has the focus")
	require.Equal(t, "this roger's new name", out.Opened.Label)
	require.Equal(t, []string{"save", "cancel", "allow a machine"}, out.Opened.Words)
	// Review 2026-11-24: the poll wiped what was typed once the focus left the box.
	require.Equal(t, []string{"kept", "kept"}, out.Polls, "an open rename is left alone by the poll")
	require.True(t, out.Kept.Same)
	require.Equal(t, "workbench", out.Kept.Value, "what was typed stays")
	require.False(t, out.Kept.Focused, "and the focus is not pulled back")
	require.Equal(t, []string{`/api/edge/self/name {"name":"workbench"}`}, out.PostsAfterTwoEnters, "a double Enter sends once")
	require.Equal(t, []string{"that name is taken by another running instance on this node"}, out.Refused.Errors)
	require.True(t, out.Refused.Still, "a refused name leaves the box open")
	require.Equal(t, "workbench", out.Refused.Value)
	require.Equal(t, 2, out.PostsAfterRetry, "and it may be sent again")
	require.Equal(t, []string{"this roger is now workbench"}, out.Saved.Toasts)
	require.False(t, out.Saved.Open)
	require.Equal(t, []string{"rename workbench", "allow a machine"}, out.Saved.Words, "drawn from the answer")
	require.False(t, out.Escaped.Open)
	require.Zero(t, out.Escaped.Sent, "Escape closes without sending")
	require.Contains(t, out.Allow.Text, "run this on the authority that should allow you: roger edge authority allow c0ffee")
	require.Equal(t, "true", out.Allow.Expanded)
	require.True(t, out.Allow.Focused, "the keyboard keeps its place on the redrawn button")
	require.Equal(t, "hide allow line", out.Allow.Word)
	require.True(t, out.AllowAfterPoll, "the poll keeps the line open")
	require.Equal(t, []string{"roger edge authority allow c0ffee"}, out.Copies)
	require.True(t, out.AllowHidden)
	require.Zero(t, out.None, "a build that offers neither draws nothing")
	require.Equal(t, "rename <img src=x onerror=alert(1)>", out.Evil, "a name is text")

	js, err := os.ReadFile("assets/console-edge-self.js")
	require.NoError(t, err)
	require.NotContains(t, string(js), "innerHTML")
	require.Contains(t, consoleJS(t), "window.RogerConsoleEdgeSelf.create(")
	html, err := os.ReadFile("assets/console.html")
	require.NoError(t, err)
	require.Contains(t, string(html), `/assets/console-edge-self.js`)
}

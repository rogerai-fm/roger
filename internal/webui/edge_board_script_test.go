package webui

// edge_board_script_test.go holds the browser's half of THE BOARD to
// features/edge/console_board.feature: the script decides nothing, draws every name as text, and
// offers every control as a visible control and as the terminal's letter. The page asks the server
// for each change, after a pause in typing, and the newest answer wins.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"rogerai.fm/roger/v7/internal/edgeboard"
	"rogerai.fm/roger/v7/internal/edgescene"
)

func boardScript(t *testing.T) string {
	t.Helper()
	js, err := os.ReadFile("assets/console-edge-board.js")
	require.NoError(t, err)
	return regexp.MustCompile(`(?m)^\s*//.*$`).ReplaceAllString(string(js), "")
}

// §9 "the console's script decides nothing": no state name, no sort rule, no filter rule and no
// shape of its own. The lists it shows are the server's.
func TestTheConsoleBoardScriptDecidesNothing(t *testing.T) {
	code := boardScript(t)
	for _, r := range code {
		require.Less(t, r, rune(128), "console-edge-board.js draws %q itself: shapes and separators come from the server", string(r))
	}
	for _, banned := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval("} {
		require.NotContains(t, code, banned, "names are drawn as text, never as markup")
	}
	for _, rule := range []string{".sort(", ".filter(", "localeCompare", "RegExp", ".match(", ".test(", ".search(", "toLowerCase", ".reduce("} {
		require.NotContains(t, code, rule, "console-edge-board.js arranges the Edge itself")
	}
	var words []string
	words = append(words, edgescene.Names[:]...)
	words = append(words, edgescene.Words[:]...)
	words = append(words, edgeboard.SortWords[:]...)
	words = append(words, edgeboard.GroupWords[:]...)
	words = append(words, edgeboard.TintWords[:]...)
	words = append(words, edgeboard.Forms...)
	for _, w := range words {
		require.NotContains(t, code, `"`+w+`"`, "console-edge-board.js holds the word %q itself", w)
	}
	require.NotRegexp(t, `\b\d{2,}\b`, code, "no threshold lives in the script")
}

// §9: a state, a form or a tint step added to the shared definition fails here until the
// stylesheet can draw it. The page loads the script and has a place for the board.
func TestTheConsoleCanDrawEveryFormAndTintOfTheBoard(t *testing.T) {
	b, err := os.ReadFile("assets/console.css")
	require.NoError(t, err)
	css := string(b)
	for _, form := range edgeboard.Forms {
		require.Contains(t, css, ".board-"+form+" ", "console.css has no class for the form %q", form)
	}
	for step := 0; step < edgeboard.Steps; step++ {
		require.Contains(t, css, ".board-tint-"+strconv.Itoa(step)+" ", "console.css has no class for tint step %d", step)
	}
	require.Contains(t, css, ".board-tint-"+strconv.Itoa(edgeboard.TintNone)+" ", "a device with no reading is drawn dim")
	for _, size := range edgeboard.Sizes {
		require.Contains(t, css, ".board-size-"+size+" ", "console.css has no class for size %q", size)
	}
	for _, class := range []string{".edgeboard ", ".board-bar ", ".board-dev ", ".board-selected", ".board-dev:focus-visible", ".board-btn:focus-visible",
		".board-filter:focus-visible", ".board-select:focus-visible", ".board-numbers ", ".board-empty ", ".board-group-head "} {
		require.Contains(t, css, class)
	}
	// The ramp is ink, never the alarm colour: a hot healthy device is not an alarm.
	for _, line := range strings.Split(css, "\n") {
		if strings.Contains(line, ".board-tint-") {
			require.NotContains(t, line, "--live", "a tint never uses the alarm colour: %s", line)
		}
	}
	html, err := os.ReadFile("assets/console.html")
	require.NoError(t, err)
	require.Contains(t, string(html), `id="edge-board"`)
	require.Contains(t, string(html), `/assets/console-edge-board.js`)
	require.Contains(t, consoleJS(t), "window.RogerConsoleEdgeBoard.render(")
}

func TestEveryFormTheRulesGiveIsOnTheList(t *testing.T) {
	for _, size := range edgeboard.Sizes {
		for _, st := range []edgescene.State{edgescene.Air, edgescene.Trouble, edgescene.Dark} {
			require.Contains(t, edgeboard.Forms, edgeboard.Form(edgeboard.Device{State: st}, size))
		}
	}
}

const boardHarness = `
const r = require(process.argv[2]);
function E(tag) { this.tag = tag; this.kids = []; this.attrs = {}; this.on = {}; this.hidden = false; this.style = {}; this.value = ""; }
E.prototype.appendChild = function (k) { this.kids.push(k); k.parent = this; return k; };
E.prototype.setAttribute = function (k, v) { this.attrs[k] = v; };
E.prototype.getAttribute = function (k) { return this.attrs[k] === undefined ? null : this.attrs[k]; };
E.prototype.addEventListener = function (n, f) { this.on[n] = f; };
E.prototype.replaceChildren = function () { this.kids.forEach(function (k) { k.parent = null; }); this.kids = []; };
// As in a browser: an element that is not on the page cannot take the focus.
E.prototype.focus = function () { if (host.contains(this)) doc.activeElement = this; };
E.prototype.contains = function (o) { for (; o; o = o.parent) if (o === this) return true; return false; };
function all(e, cls, out) { out = out || []; if ((" " + (e.className || "") + " ").indexOf(" " + cls + " ") >= 0) out.push(e);
  e.kids.forEach(function (k) { all(k, cls, out); }); return out; }
function text(e) { return (e.textContent || "") + e.kids.map(text).join(""); }
const made = [];
const doc = { activeElement: null, createElement: function (t) { made.push(t); return new E(t); } };
const host = new E("div");
const evil = "<img src=x onerror=alert(1)>";
const log = [];
const opts = { selected: "n2", numbersOn: false,
  select: function (id) { log.push("select " + id); },
  change: function (p) { log.push("change " + JSON.stringify(p)); },
  size: function (v) { log.push("size [" + v + "]"); },
  numbers: function () { log.push("numbers"); },
  report: function () { log.push("report"); } };
function res(over) {
  const base = { size: "B", saved_size: "", size_words: "size words", sort: "two", group: "g1", tint: "t1", filter: "",
    sizes: ["A", "B", "C"], sorts: ["one", "two", "three"], groupings: ["g1", "g2"], tints: ["t1", "t2"], max_filter: 7,
    total_words: "3 things", shown_words: "", counts: [{ state: "st1", cell: "#", word: "w1", n: 2, bar: true }, { state: "st2", cell: "+", word: "w2", n: 1, bar: false }],
    groups: [{ word: "G", state: "st1", cell: "#", count: 3, devices: [
      { id: "n1", name: evil, state: "st1", cell: "#", form: "f1", tint: -1, word: "ww", does: "dd" },
      { id: "n2", name: "two", state: "st1", cell: "#", form: "f2", tint: 2, word: "ww", does: "dd", why: "because", reading: "reads" },
      { name: "nobody", state: "st2", cell: "+", form: "f1", tint: -2, word: "ww", does: "dd" }] }],
    numbers: { share: "N1", models: "N2", loudest: evil, more: "N4" }, legend: [{ state: "st1", cell: "#", word: "w1" }] };
  Object.keys(over || {}).forEach(function (k) { base[k] = over[k]; });
  return base;
}
const out = {};
r.render(doc, host, res(), opts);
out.hidden = host.hidden;
const ui = host.boardUI;
let devs = all(host, "board-dev");
out.devs = devs.map(function (d) { return d.tag + "|" + d.className + "|" + (d.attrs["data-id"] || ""); });
out.labels = devs.map(function (d) { return d.attrs["aria-label"]; });
out.evilShown = text(devs[1]).indexOf("two") >= 0 && devs[0].attrs["aria-label"].indexOf(evil) === 0;
out.card = text(devs[1]);
out.head = text(ui.head);
out.segs = all(host, "scene-seg").length;
out.sortValue = ui.sort.value; out.sortOptions = ui.sort.kids.map(function (o) { return o.value; });
out.maxlength = ui.filter.attrs.maxlength;
out.sizes = ui.sizes.kids.map(function (b) { return b.textContent + "=" + b.attrs["aria-pressed"]; });
out.controls = [ui.filter.tag, ui.wipe.tag, ui.sort.tag, ui.group.tag, ui.tint.tag, ui.numbers.tag];

devs[0].on.click();
ui.sizes.kids[1].on.click(); ui.sizes.kids[0].on.click();
ui.sort.value = "three"; ui.sort.on.change();
ui.numbers.on.click();
function key(k, target, mod) { const e = { key: k, target: target || host, prevented: false, preventDefault: function () { this.prevented = true; } };
  Object.keys(mod || {}).forEach(function (m) { e[m] = mod[m]; }); host.on.keydown(e); return e.prevented; }
out.prevented = [">", "<", "w", "t", "z", "m", "d"].map(function (k) { return key(k); });
out.slash = key("/"); out.slashFocus = doc.activeElement === ui.filter;
out.other = key("x");
out.ctrl = key("w", host, { ctrlKey: true });
out.afterKeys = log.length;
// a letter typed into the filter box is a letter
ui.filter.value = "wzm";
out.inBox = [key("w", ui.filter), key("z", ui.filter), key("m", ui.filter)];
out.inList = key("w", ui.sort);
ui.filter.on.input();
out.afterBox = log.slice(out.afterKeys);
// a read while the box is being typed in never overwrites it; a read after does
r.render(doc, host, res({ filter: "old" }), opts);
out.typing = ui.filter.value;
doc.activeElement = null;
r.render(doc, host, res({ filter: "old" }), opts);
out.settled = ui.filter.value;
ui.wipe.on.click();
out.wiped = ui.filter.value + "|" + log[log.length - 1];
// the device that had the focus keeps it across a redraw
devs = all(host, "board-dev"); devs[1].focus();
r.render(doc, host, res(), opts);
devs = all(host, "board-dev");
out.focusKept = doc.activeElement === devs[1];
out.bars = all(host, "board-bar").length;
// a read that changes nothing redraws nothing: the buttons under the owner's hands stay put
const sameDev = devs[1], sameSize = ui.sizes.kids[2];
r.render(doc, host, res(), opts);
out.untouched = all(host, "board-dev")[1] === sameDev && ui.sizes.kids[2] === sameSize;
// a size button with the focus keeps it when the board does change
ui.sizes.kids[2].focus();
r.render(doc, host, res({ total_words: "4 things" }), opts);
out.sizeFocus = doc.activeElement === ui.sizes.kids[2] && ui.sizes.kids[2] !== sameSize;
doc.activeElement = null;
// the box shows what the owner asked for, not what an older answer was for
const asked = {}; Object.keys(opts).forEach(function (k) { asked[k] = opts[k]; }); asked.filter = "newer";
r.render(doc, host, res({ filter: "older" }), asked);
out.askedFilter = ui.filter.value;
r.render(doc, host, res(), opts);
// the numbers view draws the figures and no device
const on = {}; Object.keys(opts).forEach(function (k) { on[k] = opts[k]; }); on.numbersOn = true;
r.render(doc, host, res({ numbers: { share: "N1", models: "N2", load: "N5", hottest: "N6", loudest: evil, more: "N4", nearby: "N7" } }), on);
out.numDevs = all(host, "board-dev").length;
out.nums = all(host, "board-number").map(text);
out.numPressed = ui.numbers.attrs["aria-pressed"];
r.render(doc, host, res({ groups: [], empty: "nothing here", shown_words: "0 of 3", saved_size: "C" }), opts);
out.empty = all(host, "board-empty").map(text);
out.shown = text(ui.head).indexOf("0 of 3") >= 0;
out.savedSizes = ui.sizes.kids.map(function (b) { return b.textContent + "=" + b.attrs["aria-pressed"]; });
r.fail(doc, host, "could not read");
out.failed = all(host, "report-error").map(text);
out.failDevs = all(host, "board-dev").length;
out.failHead = text(ui.head);
const before = log.length; key("w"); out.failKeys = log.length - before;
r.render(doc, host, null, opts);
out.noneHidden = host.hidden;
const fresh = new E("div");
r.fail(doc, fresh, "broken first");
out.freshFail = all(fresh, "report-error").map(text); out.freshHidden = fresh.hidden;
out.tags = made.slice();
out.log = log;
console.log(JSON.stringify(out));`

// §4, §6, §7 and §8 in the browser: names are text, every control is a control and a letter, a
// letter in the filter box is a letter, focus and typing survive a read. The script runs under
// node against a document that records what was done to it.
func TestTheConsoleBoardScriptDrawsTextAndReportsWhatTheOwnerPicked(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "h.js"), []byte(boardHarness), 0o600))
	script, err := filepath.Abs("assets/console-edge-board.js")
	require.NoError(t, err)
	b, err := exec.Command(node, filepath.Join(dir, "h.js"), script).CombinedOutput()
	require.NoError(t, err, string(b))
	var out struct {
		Hidden, EvilShown, Slash, SlashFocus, Other, Ctrl, InList, FocusKept, Shown, NoneHidden, FreshHidden        bool
		Devs, Labels, SortOptions, Sizes, Controls, AfterBox, Nums, Empty, SavedSizes, Failed, FreshFail, Tags, Log []string
		Prevented, InBox                                                                                            []bool
		Card, Head, SortValue, Maxlength, Typing, Settled, Wiped, NumPressed                                        string
		Untouched, SizeFocus                                                                                        bool
		AskedFilter, FailHead                                                                                       string
		FailKeys                                                                                                    int
		Segs, Bars, NumDevs, FailDevs                                                                               int
	}
	require.NoError(t, json.Unmarshal(b, &out), string(b))
	evil := "<img src=x onerror=alert(1)>"

	require.False(t, out.Hidden)
	require.Equal(t, []string{
		"button|board-dev board-f1 scene-state-st1 board-tint--1|n1",
		"button|board-dev board-f2 scene-state-st1 board-tint-2 board-selected|n2",
		"span|board-dev board-f1 scene-state-st2 board-tint--2|",
	}, out.Devs, "the form, the state and the tint step are the server's; a roger cannot be picked")
	require.True(t, out.EvilShown, "the name is shown as those characters")
	require.NotContains(t, out.Tags, "img", "no element is created from a name")
	require.Equal(t, evil+", ww", out.Labels[0], "a cell says its name and its state to a screen reader")
	require.Contains(t, out.Card, "because")
	require.Contains(t, out.Head, "3 things")
	require.Contains(t, out.Head, "#2")
	require.Contains(t, out.Head, "+1", "each count carries its shape")
	require.Contains(t, out.Head, "size words")
	require.Equal(t, 1, out.Segs, "the nearby have no segment of the bar")
	require.Equal(t, "two", out.SortValue)
	require.Equal(t, []string{"one", "two", "three"}, out.SortOptions, "the list is the server's")
	require.Equal(t, "7", out.Maxlength)
	require.Equal(t, []string{"auto=true", "A=false", "B=false", "C=false"}, out.Sizes, "no saved size is auto")
	require.Equal(t, []string{"input", "button", "select", "select", "select", "button"}, out.Controls, "every control is a visible control")

	require.Equal(t, []string{
		"select n1", "size [A]", "size []", `change {"sort":"three"}`, "numbers",
		`change {"sort":"three"}`, `change {"sort":"one"}`, `change {"group":"g2"}`, `change {"tint":"t2"}`, "size [A]", "numbers", "report",
	}, out.Log[:12], "a click and the terminal's letter ask for the same thing")
	require.Equal(t, []bool{true, true, true, true, true, true, true}, out.Prevented)
	require.True(t, out.Slash)
	require.True(t, out.SlashFocus, "/ puts the focus in the filter box")
	require.False(t, out.Other, "any other key is the browser's")
	require.False(t, out.Ctrl, "ctrl+w is the browser's")
	require.Equal(t, []bool{false, false, false}, out.InBox, "a letter typed into the filter box is a letter")
	require.False(t, out.InList, "a letter in a list picks from that list")
	require.Equal(t, []string{`change {"filter":"wzm"}`}, out.AfterBox, "the grouping, the size and the view have not changed")
	require.Equal(t, "wzm", out.Typing, "a read never overwrites the box being typed in")
	require.Equal(t, "old", out.Settled)
	require.Equal(t, `|change {"filter":""}`, out.Wiped, "clear empties the filter")
	require.True(t, out.FocusKept, "the device with the focus keeps it across a read")
	require.Equal(t, 1, out.Bars, "the controls are built once")
	require.True(t, out.Untouched, "a read that changes nothing redraws nothing")
	require.True(t, out.SizeFocus, "a size button with the focus keeps it across a redraw")
	require.Equal(t, "newer", out.AskedFilter, "the box shows what was asked for, not an older answer's filter")

	require.Zero(t, out.NumDevs, "the numbers view draws no device")
	require.Equal(t, []string{"N1", "N2", "N5", "N6", evil, "N4", "N7"}, out.Nums, "load and hottest with the figures, nearby last")
	require.Equal(t, "true", out.NumPressed)
	require.Equal(t, []string{"nothing here"}, out.Empty)
	require.True(t, out.Shown)
	require.Equal(t, []string{"auto=false", "A=false", "B=false", "C=true"}, out.SavedSizes)
	require.Equal(t, []string{"could not read"}, out.Failed)
	require.Zero(t, out.FailDevs, "an Edge that could not be read is never drawn as a board")
	require.Empty(t, out.FailHead, "counts from before the failure are not left standing")
	require.Zero(t, out.FailKeys, "a letter does nothing while there is no board")
	require.True(t, out.NoneHidden, "no answer hides the board")
	require.Equal(t, []string{"broken first"}, out.FreshFail)
	require.False(t, out.FreshHidden)
}

const boardCtlHarness = `
const r = require(process.argv[2]);
let clock = 100000, timers = [], gets = [], posts = [], drawn = [], fails = [], hides = 0, width = 900;
const env = {
  every: 2000, pause: 250, narrow: 700, wide: 1100,
  now: function () { return clock; },
  width: function () { return width; },
  setTimeout: function (f, ms) { const t = { f: f, at: clock + ms }; timers.push(t); return t; },
  clearTimeout: function (t) { timers = timers.filter(function (x) { return x !== t; }); },
  get: function (url) { return new Promise(function (ok, no) { gets.push({ url: url, ok: ok, no: no }); }); },
  post: function (url, body) { return new Promise(function (ok, no) { posts.push({ url: url, body: body, ok: ok, no: no }); }); },
  draw: function (res, view) { drawn.push({ res: res, view: view }); },
  fail: function (m) { fails.push(m); },
  hide: function () { hides++; },
  error: function (e) { fails.push("post: " + e.message); }
};
function pass(ms) { clock += ms; const due = timers.filter(function (t) { return t.at <= clock; });
  timers = timers.filter(function (t) { return t.at > clock; }); due.forEach(function (t) { t.f(); }); }
const flush = function () { return new Promise(function (ok) { setImmediate(ok); }); };
const large = function (saved) { return { scene: { large: true, saved_size: saved || "", sizes: ["A", "B", "C"] } }; };
const last = function () { return gets[gets.length - 1]; };
(async function () {
  const out = {};
  let c = r.controller(env);
  // a small Edge keeps the scene and asks for no board
  c.load({ scene: { devices: [{}] } }); c.load(null);
  out.smallGets = gets.length; out.smallHides = hides;
  // the page's width picks the size when none is saved; a saved size is the server's to apply
  const d = large();
  width = 500; c.load(d); out.narrow = last().url; last().ok({ n: 1 }); await flush();
  out.firstDraw = drawn.length + ":" + drawn[0].res.n + ":" + drawn[0].view.numbersOn + ":" + drawn[0].view.filter;
  pass(2000); width = 900; c.load(d); out.medium = last().url; last().ok({ n: 2 }); await flush();
  pass(2000); width = 1300; c.load(d); out.wide = last().url; last().ok({ n: 3 }); await flush();
  pass(2000); c.load(large("B")); out.saved = last().url; last().ok({ n: 4 }); await flush();
  // between reads the last answer is drawn again and nothing is asked
  let before = gets.length, draws = drawn.length;
  pass(1000); c.load(d); pass(999); c.load(d);
  out.betweenGets = gets.length - before; out.betweenDraws = drawn.length - draws;
  pass(1); c.load(d); out.keepsUp = gets.length - before;
  // a slow answer is waited for, not asked for again
  pass(5000); c.load(d); pass(5000); c.load(d);
  out.slow = gets.length - before; last().ok({ n: 5 }); await flush();
  // typing quickly asks once, after the pause, for the last word typed
  before = gets.length;
  const view = drawn[drawn.length - 1].view;
  ["p", "pi", "pi-", "pi-0 &x=1#"].forEach(function (f) { view.change({ filter: f }); pass(100); c.load(d); });
  out.typingGets = gets.length - before;
  pass(149); out.beforePause = gets.length - before;
  pass(1); out.afterPause = gets.length - before; out.typed = last().url;
  // the newest answer wins: an older one arriving late is dropped
  const older = last();
  view.change({ sort: "two" }); pass(0); const newer = last();
  out.changeAsksAtOnce = newer !== older && newer.url.indexOf("sort=two") >= 0;
  draws = drawn.length;
  newer.ok({ n: "newer" }); await flush(); older.ok({ n: "older" }); await flush();
  out.newest = drawn.slice(draws).map(function (x) { return x.res.n; });
  out.filterShown = drawn[drawn.length - 1].view.filter;
  // the numbers view is the page's: no read
  before = gets.length; view.numbers();
  out.numbers = (gets.length - before) + ":" + drawn[drawn.length - 1].view.numbersOn;
  view.numbers(); out.numbersBack = drawn[drawn.length - 1].view.numbersOn;
  // the size is saved through the server, then the board is read again with it
  view.size("A"); view.size("");
  out.posts = posts.map(function (p) { return p.url + " " + JSON.stringify(p.body); });
  before = gets.length; posts[0].ok({ saved_size: "A" }); await flush();
  out.afterSave = (gets.length - before) + ":" + d.scene.saved_size + ":" + (last().url.indexOf("size=") < 0);
  posts[1].no(new Error("disk full")); await flush();
  last().ok({ n: 6 }); await flush();
  // an Edge that cannot be read is an error, and the next read tries again
  pass(2000); c.load(d); last().no(new Error("the fleet file is locked")); await flush();
  draws = drawn.length; pass(500); c.load(d);
  out.afterFail = drawn.length - draws;
  before = gets.length; pass(1500); c.load(d); out.retry = gets.length - before;
  // an answer that arrives after the Edge shrank is dropped
  const pending = last(); hides = 0; draws = drawn.length;
  c.load({ scene: {} }); pending.ok({ n: "late" }); await flush();
  out.shrunk = hides + ":" + (drawn.length - draws);
  // a page opened again starts from the server's defaults: nothing was saved by the page
  c = r.controller(env); pass(2000); c.load(large("B")); out.fresh = last().url;
  out.fails = fails;
  console.log(JSON.stringify(out));
})();`

// §1, §3, §4 and §8 on the page, run under node with a clock the test moves: the board is asked for
// only on a large Edge, typing waits for a pause, the newest answer wins, and the board keeps up.
func TestTheConsoleBoardControllerAsksTheServer(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "h.js"), []byte(boardCtlHarness), 0o600))
	script, err := filepath.Abs("assets/console-edge-board.js")
	require.NoError(t, err)
	b, err := exec.Command(node, filepath.Join(dir, "h.js"), script).CombinedOutput()
	require.NoError(t, err, string(b))
	var out struct {
		SmallGets, SmallHides, BetweenGets, BetweenDraws, KeepsUp, Slow, TypingGets, BeforePause, AfterPause, AfterFail, Retry int
		Narrow, Medium, Wide, Saved, FirstDraw, Typed, FilterShown, Numbers, AfterSave, Shrunk, Fresh                          string
		ChangeAsksAtOnce, NumbersBack                                                                                          bool
		Newest, Posts, Fails                                                                                                   []string
	}
	require.NoError(t, json.Unmarshal(b, &out), string(b))
	const base = "/api/edge/board?filter=&sort=&group=&tint="
	require.Zero(t, out.SmallGets, "a small Edge asks for no board")
	require.Equal(t, 2, out.SmallHides)
	require.Equal(t, base+"&size=A&auto=1", out.Narrow, "a narrow page draws the smallest size, and says auto")
	require.Equal(t, base+"&size=B&auto=1", out.Medium)
	require.Equal(t, base+"&size=C&auto=1", out.Wide)
	require.Equal(t, base, out.Saved, "a saved size is the server's to apply")
	require.Equal(t, "1:1:false:", out.FirstDraw)
	require.Zero(t, out.BetweenGets, "the board is not read on every tick")
	require.Equal(t, 2, out.BetweenDraws, "between reads the last answer is drawn again, so a selection shows at once")
	require.Equal(t, 1, out.KeepsUp, "the board keeps up")
	require.Equal(t, 1, out.Slow, "a slow answer is waited for")
	require.Zero(t, out.TypingGets, "nothing is asked while the owner types")
	require.Zero(t, out.BeforePause)
	require.Equal(t, 1, out.AfterPause, "typing quickly asks once")
	require.Equal(t, "/api/edge/board?filter=pi-0%20%26x%3D1%23&sort=&group=&tint=&size=C&auto=1", out.Typed, "the filter is sent as text")
	require.True(t, out.ChangeAsksAtOnce, "a pick is not a pause")
	require.Equal(t, []string{"newer"}, out.Newest, "an older answer arriving late does not replace a newer one")
	require.Equal(t, "pi-0 &x=1#", out.FilterShown, "the owner's filter is kept")
	require.Equal(t, "0:true", out.Numbers)
	require.False(t, out.NumbersBack)
	require.Equal(t, []string{`/api/edge/board/size {"size":"A"}`, `/api/edge/board/size {"size":"auto"}`}, out.Posts)
	require.Equal(t, "1:A:true", out.AfterSave, "the saved size is read back at once")
	require.Equal(t, []string{"post: disk full", "the fleet file is locked"}, out.Fails, "a failure is shown in the server's words")
	require.Zero(t, out.AfterFail, "a board that could not be read is not drawn again from an older answer")
	require.Equal(t, 1, out.Retry)
	require.Equal(t, "1:0", out.Shrunk)
	require.Equal(t, base, out.Fresh, "sort, grouping and filter are not saved")
}

func consoleFn(t *testing.T, name string) string {
	t.Helper()
	main := consoleJS(t)
	i := strings.Index(main, "function "+name+"(")
	require.Greater(t, i, 0, "console.js has no %s", name)
	return main[i : i+strings.Index(main[i:], "\n  }\n")]
}

// The page hands the controller its own reads, writes and clock, and lets the board replace the
// picture and the long list.
func TestTheConsolePageWiresTheBoard(t *testing.T) {
	main := consoleJS(t)
	load := consoleFn(t, "edgeLoadBoard")
	require.Contains(t, load, "window.RogerConsoleEdgeBoard.controller(")
	require.Contains(t, load, "get: apiGet")
	require.Contains(t, load, "post: apiPost")
	require.Contains(t, load, "window.RogerConsoleEdgeBoard.render(")
	require.Contains(t, load, "window.RogerConsoleEdgeBoard.fail(", "an Edge that could not be read is an error where the board would be")
	require.Contains(t, load, "view.selected = edgeSel")
	require.Contains(t, load, "clientWidth", "with no size chosen the page's width picks one")
	require.Regexp(t, `var EDGE_BOARD_EVERY_MS = (\d{4,});`, main)
	require.Regexp(t, `var EDGE_BOARD_PAUSE_MS = (\d{3});`, main)
	require.Contains(t, consoleFn(t, "edgeBoardOn"), "d.scene.large", "the rule that picks the board is the server's")
	render := consoleFn(t, "edgeRender")
	require.Contains(t, render, "edgeBoardOn(d)", "the board replaces the long list, it is not drawn above it")
	require.Contains(t, render, "edgeLoadBoard(d)")
	require.NotContains(t, main, "edge_board", "the page saves nothing about the board itself")
}

// console_board.feature §1 "the page's EDGE section is shorter than 3 screens at size S" (founder
// 2026-11-22: fold the floor on a large Edge): under the board the rack draws a tile only for a
// unit in trouble, still counts every unit, and says where the rest are.
func TestTheRackFoldsUnderTheBoard(t *testing.T) {
	floor := consoleFn(t, "edgeRenderFloor")
	require.Contains(t, floor, "var folded = edgeBoardOn(d);", "the fold follows the rule that picks the board")
	count := strings.Index(floor, `if (cls === "air") on++;`)
	skip := strings.Index(floor, `if (folded && cls !== "trouble") return;`)
	tile := strings.Index(floor, `el("div", "edge-tile edge-tile--"`)
	require.True(t, count > 0 && skip > count && tile > skip, "every unit is counted, then only trouble is drawn")
	require.Contains(t, floor, `"the board above draws the rest"`)
}

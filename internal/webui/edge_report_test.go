package webui

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"rogerai.fm/roger/v7/internal/edgereport"
)

// features/edge/report.feature §10 (@web): the console's REPORT section is the same report the
// command prints. The route hands on what the hook returns; the script only lays it out.

func reportServer(t *testing.T, h EdgeHooks) (*httptest.Server, string) {
	t.Helper()
	s := New(testCtrl(), Options{Edge: h})
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return srv, s.token
}

func reportDo(t *testing.T, method, url, token string, hdr ...string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, nil)
	require.NoError(t, err)
	if token != "" {
		req.Header.Set("X-Roger-Token", token)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func TestTheConsoleReportIsTheCommandsReport(t *testing.T) {
	var asked []time.Duration
	want := edgereport.Build(edgereport.Input{Now: time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC), Window: 8 * time.Hour})
	srv, token := reportServer(t, EdgeHooks{Report: func(w time.Duration, now time.Time) (edgereport.Report, error) {
		asked = append(asked, w)
		return want, nil
	}})

	code, body := reportDo(t, "GET", srv.URL+"/api/edge/report?window=8h", token)
	require.Equal(t, 200, code, body)
	var got struct {
		Windows []string          `json:"windows"`
		Report  edgereport.Report `json:"report"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &got))
	require.Equal(t, []string{"1h", "8h", "24h"}, got.Windows, "the buttons are the server's three")
	b1, _ := json.Marshal(want)
	b2, _ := json.Marshal(got.Report)
	require.JSONEq(t, string(b1), string(b2), "every figure is the one the command gives")

	code, _ = reportDo(t, "GET", srv.URL+"/api/edge/report", token)
	require.Equal(t, 200, code)
	require.Equal(t, []time.Duration{8 * time.Hour, 24 * time.Hour}, asked, "no window is 24 hours")
}

func TestTheReportRouteIsAReadBehindTheConsolesToken(t *testing.T) {
	called := 0
	srv, token := reportServer(t, EdgeHooks{Report: func(time.Duration, time.Time) (edgereport.Report, error) {
		called++
		return edgereport.Report{}, nil
	}})
	for _, tc := range []struct {
		name, method, path, token string
		hdr                       []string
		want                      int
	}{
		{"no token", "GET", "/api/edge/report", "", nil, 403},
		{"a wrong token", "GET", "/api/edge/report", "nope", nil, 403},
		{"another site's page", "GET", "/api/edge/report", "", []string{"Origin", "https://evil.example"}, 403},
		{"a write", "POST", "/api/edge/report", token, nil, 405},
		{"a delete", "DELETE", "/api/edge/report", token, nil, 405},
		{"a window that is not one of the three", "GET", "/api/edge/report?window=48h", token, nil, 400},
		{"a window with a command in it", "GET", "/api/edge/report?window=1h%3Bls", token, nil, 400},
	} {
		code, body := reportDo(t, tc.method, srv.URL+tc.path, tc.token, tc.hdr...)
		require.Equal(t, tc.want, code, tc.name)
		require.NotContains(t, body, "schema", tc.name)
	}
	require.Zero(t, called, "a refused request reads nothing")
}

func TestAReportThatCannotBeReadIsAnErrorNeverAnEmptyReport(t *testing.T) {
	srv, token := reportServer(t, EdgeHooks{Report: func(time.Duration, time.Time) (edgereport.Report, error) {
		return edgereport.Report{}, errors.New("the Edge's record could not be read: disk gone")
	}})
	code, body := reportDo(t, "GET", srv.URL+"/api/edge/report", token)
	require.Equal(t, 503, code)
	require.Contains(t, body, "the Edge's record could not be read")
	require.NotContains(t, body, "schema")

	srv, token = reportServer(t, EdgeHooks{})
	code, _ = reportDo(t, "GET", srv.URL+"/api/edge/report", token)
	require.Equal(t, 501, code, "a build with no report wired says so")
}

// THE GUARD that keeps the console's report the command's report: the script may carry no figure
// and no wording of its own, and may only ever write text.
func TestTheConsoleReportScriptOnlyLaysOut(t *testing.T) {
	js, err := os.ReadFile("assets/console-edge-report.js")
	require.NoError(t, err)
	code := regexp.MustCompile(`(?m)^\s*//.*$`).ReplaceAllString(string(js), "")
	for _, r := range code {
		require.Less(t, r, rune(128), "console-edge-report.js draws %q itself", string(r))
	}
	for _, banned := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval("} {
		require.NotContains(t, code, banned, "names are drawn as text, never as markup")
	}
	for _, word := range []string{"STALE", "FRESHNESS", "unanswered", "flapping", edgereport.MarkOffAir, edgereport.MarkOneDevice, "24h"} {
		require.NotContains(t, code, word, "console-edge-report.js words the report itself")
	}
	html, err := os.ReadFile("assets/console.html")
	require.NoError(t, err)
	require.Contains(t, string(html), `id="edge-report"`)
	require.Contains(t, string(html), `/assets/console-edge-report.js`)
	main := consoleJS(t)
	require.Contains(t, main, "window.RogerConsoleEdgeReport.render(")
	require.Contains(t, main, `"/api/edge/report?window="`)
	css, err := os.ReadFile("assets/console.css")
	require.NoError(t, err)
	for _, class := range []string{".edgereport ", ".report-section ", ".report-alarm ", ".report-window", ".report-error "} {
		require.Contains(t, string(css), class)
	}
	require.True(t, strings.Contains(code, "textContent"))
}

// report.feature §10: a name is drawn as those characters and no element is made from it; a window
// button asks for that window; a failure is shown in the server's words. The script runs under node
// against a document that records what was done to it.
func TestTheConsoleReportScriptDrawsTextAndAsksForTheWindowPicked(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	const harness = `
const r = require(process.argv[2]);
function E(tag) { this.tag = tag; this.kids = []; this.attrs = {}; this.hidden = false; }
E.prototype.appendChild = function (k) { this.kids.push(k); return k; };
E.prototype.setAttribute = function (k, v) { this.attrs[k] = v; };
E.prototype.addEventListener = function (n, f) { this.on = f; };
E.prototype.replaceChildren = function () { this.kids = []; };
const made = [];
const doc = { createElement: function (t) { made.push(t); return new E(t); } };
const host = new E("div");
let picked = "";
const evil = "<img src=x onerror=alert(1)>";
r.render(doc, host, { windows: ["1h", "8h"], report: { window: "8h", sections: [{ title: "T", lines: [{ text: evil, alarm: true }, { text: "plain" }] }] } },
  { pick: function (w) { picked = w; } });
const head = host.kids[0], sec = host.kids[1].kids[0];
head.kids[1].on();
const out = { hidden: host.hidden, tags: made.slice(), picked: picked,
  pressed: head.kids.slice(1).map(function (b) { return b.textContent + "=" + b.attrs["aria-pressed"]; }),
  line: sec.kids[1].textContent, lineClass: sec.kids[1].className, plainClass: sec.kids[2].className };
r.fail(doc, host, "could not read");
out.failed = host.kids[host.kids.length - 1].textContent;
out.failClass = host.kids[host.kids.length - 1].className;
r.render(doc, host, {}, {});
out.emptyHidden = host.hidden; out.emptyKids = host.kids.length;
console.log(JSON.stringify(out));`
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "h.js"), []byte(harness), 0o600))
	script, err := filepath.Abs("assets/console-edge-report.js")
	require.NoError(t, err)
	b, err := exec.Command(node, filepath.Join(dir, "h.js"), script).CombinedOutput()
	require.NoError(t, err, string(b))
	var out struct {
		Hidden, EmptyHidden                                    bool
		Tags, Pressed                                          []string
		Picked, Line, LineClass, PlainClass, Failed, FailClass string
		EmptyKids                                              int
	}
	require.NoError(t, json.Unmarshal(b, &out), string(b))
	require.False(t, out.Hidden)
	require.Equal(t, "<img src=x onerror=alert(1)>", out.Line, "the name is shown as those characters")
	require.NotContains(t, out.Tags, "img", "no element is created from a name")
	require.Contains(t, out.LineClass, "report-alarm")
	require.NotContains(t, out.PlainClass, "report-alarm")
	require.Equal(t, []string{"1h=false", "8h=true"}, out.Pressed, "the window in force is the pressed one")
	require.Equal(t, "1h", out.Picked, "a click asks for that window")
	require.Equal(t, "could not read", out.Failed)
	require.Contains(t, out.FailClass, "report-error")
	require.True(t, out.EmptyHidden, "no report hides the section")
	require.Zero(t, out.EmptyKids)
}

// Review 2026-11-21: the console read the whole record every second, on every tick of the Edge tab.
func TestTheConsoleReadsTheReportSlowlyAndOnlyOnTheAuthority(t *testing.T) {
	main := consoleJS(t)
	i := strings.Index(main, "function edgeLoadReport(")
	require.Greater(t, i, 0)
	fn := main[i : i+strings.Index(main[i:], "\n  }\n")]
	require.Contains(t, fn, "authority_here", "a member machine has no report to read")
	require.Contains(t, fn, "EDGE_REPORT_EVERY_MS", "it is not read on every tick")
	require.Contains(t, fn, "seq !== edgeReportSeq", "an older answer never overwrites a newer one")
	require.Regexp(t, `var EDGE_REPORT_EVERY_MS = (\d{5,});`, main, "ten seconds or slower")
}

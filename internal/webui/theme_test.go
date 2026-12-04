package webui

// theme_test.go holds the console's theme control to features/console/theme.feature.

import (
	"bytes"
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

	"github.com/stretchr/testify/require"
)

func themeServer(t *testing.T, o Options) (*httptest.Server, string) {
	t.Helper()
	s := New(testCtrl(), o)
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return srv, s.token
}

func themePost(t *testing.T, url, token, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest("POST", url, strings.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("X-Roger-Token", token)
	}
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

// "with no choice saved the console follows the system", "a saved choice wins", and the security
// scenario: a saved value that is not a theme is never written into the page.
func TestThePageIsServedAlreadyMarkedWithTheSavedTheme(t *testing.T) {
	const plain = `<html lang="en">`
	for saved, want := range map[string]string{
		"":                            plain,
		"light":                       `<html lang="en" data-theme="light">`,
		"dark":                        `<html lang="en" data-theme="dark">`,
		"auto":                        plain,
		"DARK":                        plain,
		`"><script>alert(1)</script>`: plain,
	} {
		srv, _ := themeServer(t, Options{Theme: func() string { return saved }})
		for _, path := range []string{"/", "/console.html"} {
			code, body := reportDo(t, "GET", srv.URL+path, "")
			require.Equal(t, 200, code, "the shell needs no token")
			require.Contains(t, body, want, "saved %q, %s", saved, path)
			require.Equal(t, 1, strings.Count(body, "<html "), "one html tag")
			require.NotContains(t, body, "alert(1)")
		}
	}
	srv, _ := themeServer(t, Options{})
	_, body := reportDo(t, "GET", srv.URL+"/", "")
	require.Contains(t, body, plain, "a build with no theme wired follows the system")
	res, err := http.Get(srv.URL + "/")
	require.NoError(t, err)
	defer res.Body.Close()
	require.Contains(t, res.Header.Get("Content-Type"), "text/html")
	require.Equal(t, "no-store", res.Header.Get("Cache-Control"), "a page that carries a setting is not served from a cache")
}

// @security "saving the theme is a write behind the console's token".
func TestSavingTheThemeIsAGuardedWrite(t *testing.T) {
	var saved []string
	srv, token := themeServer(t, Options{SaveTheme: func(th string) error { saved = append(saved, th); return nil }})
	url := srv.URL + "/api/theme"
	for _, c := range []struct {
		token, body string
		want        int
	}{
		{token, `{"theme":"dark"}`, 200},
		{token, `{"theme":"light"}`, 200},
		{token, `{"theme":"auto"}`, 200},
		{"", `{"theme":"dark"}`, 403},
		{token, `{"theme":"blue"}`, 400},
		{token, `{"theme":""}`, 400},
		{token, `{"theme":"dark\"><script>"}`, 400},
		{token, `not json`, 400},
		{token, ``, 400},
	} {
		code, _ := themePost(t, url, c.token, c.body)
		require.Equal(t, c.want, code, c.body)
	}
	require.Equal(t, []string{"dark", "light", "auto"}, saved, "only a theme is ever saved")
	code, _ := reportDo(t, "GET", url, token)
	require.Equal(t, 405, code)
	code, body := themePost(t, url, token, `{"theme":"dark"}`)
	require.Equal(t, 200, code)
	require.JSONEq(t, `{"theme":"dark"}`, body)

	failing, tok := themeServer(t, Options{SaveTheme: func(string) error { return errors.New("the config is locked") }})
	code, body = themePost(t, failing.URL+"/api/theme", tok, `{"theme":"dark"}`)
	require.Equal(t, 500, code)
	require.Contains(t, body, "the config is locked")
	none, tok := themeServer(t, Options{})
	code, _ = themePost(t, none.URL+"/api/theme", tok, `{"theme":"dark"}`)
	require.Equal(t, 501, code, "a build that cannot save says so")
}

// Review 2026-11-22: a write's body had no bound.
func TestAWriteWithAnOversizedBodyIsRefused(t *testing.T) {
	srv, token := themeServer(t, Options{SaveTheme: func(string) error { return nil }})
	big := `{"theme":"dark","pad":"` + strings.Repeat("x", 2<<20) + `"}`
	code, _ := themePost(t, srv.URL+"/api/theme", token, big)
	require.Equal(t, 400, code)
}

func cssBlock(t require.TestingT, css, open string) map[string]string {
	i := strings.Index(css, open)
	require.GreaterOrEqual(t, i, 0, "no %q", open)
	rest := css[i+len(open):]
	rest = rest[:strings.Index(rest, "}")]
	vars := map[string]string{}
	for _, m := range regexp.MustCompile(`(--[a-z0-9-]+):\s*([^;]+);`).FindAllStringSubmatch(rest, -1) {
		vars[m[1]] = strings.TrimSpace(m[2])
	}
	return vars
}

// "both themes draw every state": a dark page the owner picked uses the same values as a dark page
// the system picked, and an owner's "light" beats a dark system.
func TestAPickedThemeUsesTheSystemThemesValues(t *testing.T) { themeCSSHolds(t) }

// themeCSSHolds is "both themes draw every state of the Edge", shared with the godog binding.
func themeCSSHolds(t require.TestingT) {
	b, err := os.ReadFile("assets/console.css")
	require.NoError(t, err)
	css := string(b)
	tok, err := os.ReadFile("assets/tokens.css")
	require.NoError(t, err)
	const system = `:root:not([data-theme="light"]) {`
	require.Contains(t, css, "@media (prefers-color-scheme: dark) {\n  "+system, "a picked light theme beats a dark system")
	sys, picked := cssBlock(t, css, system), cssBlock(t, string(tok), `:root[data-theme="dark"] {`)
	require.NotEmpty(t, sys)
	for name, value := range sys {
		require.True(t, strings.EqualFold(value, picked[name]), "dark %s is %q for the system and %q when picked", name, value, picked[name])
	}
	// Review 2026-11-22: and the other way, so a value only the picked theme had (the shadows) is
	// not left light on a dark system.
	for name := range picked {
		require.Contains(t, sys, name, "the system's dark block has no %s", name)
	}
	// Review 2026-11-24: and every colour the dark theme sets is set for light too, on bare :root.
	light := cssBlock(t, string(tok), ":root {")
	for name := range picked {
		require.Contains(t, light, name, "the light theme has no %s", name)
	}
	require.Regexp(t, `:root\[data-theme="dark"\] \{[^}]*color-scheme: dark`, css)
	require.Regexp(t, `:root\[data-theme="light"\] \{[^}]*color-scheme: light`, css)
	for _, class := range []string{".theme-btn ", ".theme-btn:focus-visible"} {
		require.Contains(t, css, class)
	}
	html, err := os.ReadFile("assets/console.html")
	require.NoError(t, err)
	require.Regexp(t, `<button[^>]*id="theme-btn"[^>]*type="button"`, string(html), "a button in the header")
	require.Contains(t, string(html), `/assets/console-theme.js`)
	i, j := bytes.Index(html, []byte(`<header class="topbar">`)), bytes.Index(html, []byte(`id="theme-btn"`))
	require.True(t, i > 0 && j > i && j < bytes.Index(html, []byte(`</header>`)), "the control is in the header")
	js, err := os.ReadFile("assets/console.js")
	require.NoError(t, err)
	require.Contains(t, string(js), "window.RogerConsoleTheme.mount(")
	require.Contains(t, string(js), `apiPost("/api/theme"`)
}

// "the control steps auto, light, dark and round again", "a choice that could not be saved", and
// what a screen reader hears. The script runs under node.
func TestTheThemeControlStepsAndSaves(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	const harness = `
const r = require(process.argv[2]);
function E() { this.attrs = {}; this.on = {}; }
E.prototype.setAttribute = function (k, v) { this.attrs[k] = v; };
E.prototype.getAttribute = function (k) { return this.attrs[k] === undefined ? null : this.attrs[k]; };
E.prototype.removeAttribute = function (k) { delete this.attrs[k]; };
E.prototype.addEventListener = function (n, f) { this.on[n] = f; };
const flush = function () { return new Promise(function (ok) { setImmediate(ok); }); };
(async function () {
  const out = { steps: [], saved: [], errors: [] };
  let fail = false;
  const env = { save: function (t) { out.saved.push(t); return fail ? Promise.reject(new Error("locked")) : Promise.resolve(); },
    error: function (e) { out.errors.push(e.message); } };
  const say = function (root, btn) { return (root.getAttribute("data-theme") || "none") + "|" + btn.textContent + "|" + btn.attrs["aria-label"]; };
  let root = new E(), btn = new E();
  r.mount({ documentElement: root }, btn, env);
  out.start = say(root, btn);
  for (let i = 0; i < 3; i++) { btn.on.click(); out.steps.push(say(root, btn)); await flush(); }
  // a second press while the first is still being saved does nothing: two saves cannot cross
  btn.on.click(); btn.on.click(); out.twice = say(root, btn) + " saves " + out.saved.length; await flush();
  btn.on.click(); await flush(); btn.on.click(); await flush();
  fail = true; btn.on.click(); out.beforeFail = say(root, btn); await flush(); out.afterFail = say(root, btn);
  root = new E(); root.setAttribute("data-theme", "dark"); btn = new E();
  r.mount({ documentElement: root }, btn, env);
  out.served = say(root, btn);
  root = new E(); root.setAttribute("data-theme", "<b>"); btn = new E();
  r.mount({ documentElement: root }, btn, env);
  out.odd = say(root, btn);
  r.mount({ documentElement: root }, null, env);
  console.log(JSON.stringify(out));
})();`
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "h.js"), []byte(harness), 0o600))
	script, err := filepath.Abs("assets/console-theme.js")
	require.NoError(t, err)
	b, err := exec.Command(node, filepath.Join(dir, "h.js"), script).CombinedOutput()
	require.NoError(t, err, string(b))
	var out struct {
		Start, BeforeFail, AfterFail, Served, Odd, Twice string
		Steps, Saved, Errors                             []string
	}
	require.NoError(t, json.Unmarshal(b, &out), string(b))
	require.Equal(t, "none|theme auto|theme: auto. press to change", out.Start)
	require.Equal(t, []string{
		"light|theme light|theme: light. press to change",
		"dark|theme dark|theme: dark. press to change",
		"none|theme auto|theme: auto. press to change",
	}, out.Steps, "each press changes the page at once")
	require.Equal(t, "light|theme light|theme: light. press to change saves 4", out.Twice, "a press during a save is ignored")
	require.Equal(t, []string{"light", "dark", "auto", "light", "dark", "auto", "light"}, out.Saved, "each press saves the choice")
	require.Equal(t, "light|theme light|theme: light. press to change", out.BeforeFail)
	require.Equal(t, out.Steps[2], out.AfterFail, "a choice that could not be saved goes back")
	require.Equal(t, []string{"locked"}, out.Errors)
	require.Equal(t, "dark|theme dark|theme: dark. press to change", out.Served, "the control says the theme the page was served with")
	require.Equal(t, "<b>|theme auto|theme: auto. press to change", out.Odd, "a mark that is not a theme reads as auto")
}

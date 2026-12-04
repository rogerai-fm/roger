package webui

// edge_inspect_test.go holds the console's inspector to features/edge/console_parity.feature.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTheInspectorShowsWhatTheTerminalsPagesShow(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	const harness = `
const r = require(process.argv[2]);
const evil = "<img src=x onerror=alert(1)>";
const d = { self: "shed",
  facts: { machine: "shed is the authority", authority: ["root abc", "since monday"], discovery: "scanning", enroll_against: "roger edge enroll shed --code 1" },
  drift: [{ node: "pi-1", expected: "gemma", found: "llama" }, { node: "pi-2", expected: "v7", found: "", unknown: true }, { node: "other", expected: "x", found: "y" }],
  nodes: [{ id: "n1", name: "pi-1", instances: [{ name: "watcher" }] }, { id: "n2", name: "pi-2" }, { id: "hub", name: "shed" }],
  self_instances: [{ name: "local-agent" }],
  persistent_agents: [{ name: "watcher", node: "n1" }, { name: "sleeper", node: "n2" }, { name: "local-agent", node: "hub" }, { name: evil, node: "gone" }] };
const out = {};
out.hub = r.rows(d, d.nodes[2]);
out.drift = r.rows(d, d.nodes[0]);
out.unknown = r.rows(d, d.nodes[1]);
out.confirmed = r.rows(d, { id: "n9", name: "arm", caps: [{ name: "actuate", state: "VERIFIED", confirmed_by: "ana" }, { name: "serve", state: "VERIFIED" }] });
out.plain = r.rows(d, { id: "n8", name: "plain" });
out.noFacts = r.rows({ self: "shed" }, { id: "hub", name: "shed" });
// Two devices named alike: this machine and drift are matched by id when the server sent one.
const twin = { self: "shed", self_status: { node_id: "hub" }, facts: d.facts,
  drift: [{ node_id: "n2", node: "pi", expected: "gemma", found: "llama" }],
  nodes: [{ id: "n1", name: "pi" }, { id: "n2", name: "pi" }, { id: "hub", name: "shed" }, { id: "fake", name: "shed" }] };
out.twinSelf = r.rows(twin, twin.nodes[2]).length;
out.twinNotSelf = r.rows(twin, twin.nodes[3]).length;
out.twinDrift = r.rows(twin, twin.nodes[1]).length;
out.twinNoDrift = r.rows(twin, twin.nodes[0]).length;
out.offline = r.offline(d);
out.hubNotListed = r.offline({ self: "shed", nodes: [], self_instances: [{ name: "local-agent" }], persistent_agents: [{ name: "local-agent", node: "" }] }).length;
out.noneOffline = r.offline({ nodes: [], persistent_agents: [] }).length + r.offline({}).length;
console.log(JSON.stringify(out));`
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "h.js"), []byte(harness), 0o600))
	script, err := filepath.Abs("assets/console-edge-inspect.js")
	require.NoError(t, err)
	b, err := exec.Command(node, filepath.Join(dir, "h.js"), script).CombinedOutput()
	require.NoError(t, err, string(b))
	type row struct {
		K, V, Cls string
		Copy      bool
	}
	var out struct {
		Hub, Drift, Unknown, Confirmed, Plain, NoFacts []row
		Offline                                        []struct{ Name, On string }
		NoneOffline, HubNotListed                      int
		TwinSelf, TwinNotSelf, TwinDrift, TwinNoDrift  int
	}
	require.NoError(t, json.Unmarshal(b, &out), string(b))
	require.Equal(t, []row{
		{K: "this machine", V: "shed is the authority"},
		{K: "authority", V: "root abc"}, {K: "", V: "since monday"},
		{K: "discovery", V: "scanning"},
		{K: "add a device", V: "roger edge enroll shed --code 1", Copy: true},
	}, out.Hub, "the machine page's facts, in the server's words")
	require.Equal(t, []row{{K: "drift", V: "expected gemma, found llama", Cls: "edge-alert"}}, out.Drift)
	require.Equal(t, []row{{K: "drift", V: "expected v7, not reported", Cls: "muted"}}, out.Unknown, "a fact not reported is not a difference")
	require.Equal(t, []row{{K: "actuate", V: "confirmed by ana"}}, out.Confirmed)
	require.Empty(t, out.Plain)
	require.Empty(t, out.NoFacts)
	// Closing the gap the 2026-11-22 report named: two devices with one name no longer cross.
	require.Equal(t, 5, out.TwinSelf, "this machine is known by its node id")
	require.Zero(t, out.TwinNotSelf, "another device with this machine's name is not this machine")
	require.Equal(t, 1, out.TwinDrift, "a drift row is matched by its device's id")
	require.Zero(t, out.TwinNoDrift, "a device that only shares the name has no drift")
	// Review 2026-11-22: the terminal's rule is the only rule. An agent is offline when no roger of
	// that name runs on THIS machine, whatever a member last reported and whether or not this
	// machine is in the list of nodes.
	require.Len(t, out.Offline, 3, "only an agent running on this machine is not offline")
	require.Equal(t, "watcher", out.Offline[0].Name, "a member's old report does not make it running")
	require.Equal(t, "pi-1", out.Offline[0].On)
	require.Equal(t, "sleeper", out.Offline[1].Name)
	require.Equal(t, "<img src=x onerror=alert(1)>", out.Offline[2].Name, "a name is data")
	require.Equal(t, "", out.Offline[2].On, "a device that is gone is not named")
	require.Zero(t, out.HubNotListed, "an agent running here is running, with this machine listed or not")
	require.Zero(t, out.NoneOffline)
}

func TestThePageDrawsTheInspectorUnderTheBoard(t *testing.T) {
	js, err := os.ReadFile("assets/console-edge-inspect.js")
	require.NoError(t, err)
	for _, banned := range []string{"innerHTML", "document", "createElement"} {
		require.NotContains(t, string(js), banned, "the module returns data; the page draws it as text")
	}
	html, err := os.ReadFile("assets/console.html")
	require.NoError(t, err)
	require.Contains(t, string(html), `/assets/console-edge-inspect.js`)
	require.Contains(t, string(html), `id="edge-offline"`)
	detail := consoleFn(t, "edgeRenderDetail")
	require.Contains(t, detail, "edgeBoardOn(d)", "on a large Edge the card is under the board")
	require.Contains(t, detail, "window.RogerConsoleEdgeInspect.rows(d, n)")
	require.Contains(t, consoleFn(t, "edgeSelect"), "scrollIntoView", "a picked device's card is brought into view")
	require.Contains(t, consoleFn(t, "edgeRenderOffline"), "window.RogerConsoleEdgeInspect.offline(d)")
	render := consoleFn(t, "edgeRender")
	require.Contains(t, render, "edgeRenderOffline(d)")
	// Review 2026-11-22: the card left the stage, so an Edge that stops being readable hides it too.
	gone := render[:strings.Index(render, "return;")]
	require.Contains(t, gone, `show($("edge-detail"), false)`)
	require.Contains(t, gone, `show($("edge-board"), false)`)
}

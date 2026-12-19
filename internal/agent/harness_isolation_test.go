package agent

// The node and sharing path must never link the tool-executing harness (internal/harness). A
// shared station forwards a request to its upstream and nothing else, so no code that can run a
// tool may sit on that path. The web page web/test/broadcast-gpu-isolation.test.mjs makes the
// same claim; this test holds it from the Go side, through the real dependency graph, for every
// package under internal/agent, internal/node and internal/station (docs/media-api.md RR12).

import (
	"strings"
	"testing"

	"rogerai.fm/roger/v7/internal/structural"
)

const harnessPkg = "rogerai.fm/roger/v7/internal/harness"

func TestNodeAndSharingPathNeverLinkTheHarness(t *testing.T) {
	// Positive control: the matcher must still find the harness where it really is linked.
	found := false
	for _, d := range structural.Deps(t, "rogerai.fm/roger/v7/internal/tui") {
		if d == harnessPkg {
			found = true
		}
	}
	if !found {
		t.Fatal("internal/tui no longer lists internal/harness: the scan below would prove nothing")
	}
	for _, root := range []string{"internal/agent/...", "internal/node/...", "internal/station/..."} {
		pattern := "rogerai.fm/roger/v7/" + root
		var hits []string
		for _, d := range structural.Deps(t, pattern) {
			if d == harnessPkg || strings.HasPrefix(d, harnessPkg+"/") {
				hits = append(hits, d)
			}
		}
		if len(hits) > 0 {
			t.Errorf("%s links %s: the tool-executing harness is on the node and sharing path", root, strings.Join(hits, ", "))
		}
	}
}

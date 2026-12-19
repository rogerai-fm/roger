package tui

// media_off_chat_test.go: features/media/media_discovery.feature, "The chat pickers never offer a
// media station as a chat partner" (fix list of 2026-12-13). /discover without ?modality= lists
// image and video offers beside chat; the dial and the agent picker set them aside by modality,
// the same allow-list the broker's chat routing and the local picker rows use.

import (
	"testing"

	"github.com/stretchr/testify/require"

	"rogerai.fm/roger/v7/internal/protocol"
)

func TestMediaBandsAreNeverChatPartners(t *testing.T) {
	st := &specState{}
	st.add(offer{Model: "llama3.2", Modality: protocol.ModalityChat})
	st.add(offer{Model: "qwen/qwen-image-3", Modality: protocol.ModalityImage})
	st.add(offer{Model: "x-ai/grok-imagine-video-1.5", Modality: protocol.ModalityVideo})
	// One id served as chat by one station and as image by another: only its chat band is a partner.
	st.add(offer{Model: "acme/dual", Modality: protocol.ModalityChat})
	st.add(offer{Model: "acme/dual", Modality: protocol.ModalityImage})
	for _, surface := range []string{"TUI dial chat section", "TUI agent picker"} {
		require.NoError(t, st.builds(surface))
		require.NoError(t, st.in("llama3.2"), surface)
		require.NoError(t, st.notIn("qwen/qwen-image-3"), surface)
		require.NoError(t, st.notIn("x-ai/grok-imagine-video-1.5"), surface)
	}
	m := st.model()
	// RR11 (re-review 2026-12-13): each filter is checked on its own, so removing either fails.
	// 1. The dial builds no band from a media offer (view_band.go): no media band exists, and the
	// image offer of acme/dual never folds into its chat band.
	for _, b := range m.bands {
		require.False(t, protocol.IsMedia(b.modality), "a band was built from a media offer: %s", b.model)
		require.NotEqual(t, "qwen/qwen-image-3", b.model)
		require.NotEqual(t, "x-ai/grok-imagine-video-1.5", b.model)
	}
	// 2. A media model the person tuned earlier (or last connected to) is not offered to the
	// agent, though no band names it (agent.go reads the offers' modality itself).
	m.recentBands = map[string]bool{"qwen/qwen-image-3": true, "x-ai/grok-imagine-video-1.5": true}
	got := map[string]bool{}
	for _, r := range m.agentPickerCandidates() {
		got[r.model] = true
	}
	require.False(t, got["qwen/qwen-image-3"])
	require.False(t, got["x-ai/grok-imagine-video-1.5"])
	require.True(t, got["acme/dual"], "a model with a chat offer stays a partner")
}

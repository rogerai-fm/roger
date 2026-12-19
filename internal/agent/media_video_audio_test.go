package agent

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// N10: the always-audio list is exact, case-sensitive and keyed on the full model id.
func TestAlwaysAudioVideo(t *testing.T) {
	require.True(t, AlwaysAudioVideo("x-ai/grok-imagine-video-1.5-lite"))
	for _, m := range []string{"X-AI/grok-imagine-video-1.5-lite", "x-ai/grok-imagine-video-1.5", "grok-imagine-video-1.5-lite", ""} {
		require.False(t, AlwaysAudioVideo(m), m)
	}
}

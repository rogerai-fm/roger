package store

// media_review3_test.go: docs/media-api.md "Third review fixes (2026-12-13)", the store side.

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// T3: the fingerprint a job stores is keyed; without the key it cannot be recomputed.
func TestMediaFingerprintKeyed(t *testing.T) {
	a := MediaFingerprintKeyed([]byte("k1"), "m", "a cat")
	require.Equal(t, a, MediaFingerprintKeyed([]byte("k1"), "m", "a cat"), "stable for one key")
	require.NotEqual(t, a, MediaFingerprintKeyed([]byte("k2"), "m", "a cat"), "another key, another fingerprint")
	require.NotEqual(t, a, MediaFingerprint("m", "a cat"), "never the unsalted hash")
	require.NotEqual(t, MediaFingerprintKeyed([]byte("k1"), "a", "bc"), MediaFingerprintKeyed([]byte("k1"), "ab", "c"), "length-prefixed parts")
	require.Len(t, a, 64)
}

package client

// grant_media_test.go: a grant's own media prices in the CLI (founder ruling 2026-12-10, M10):
// `roger grant create --price-per-mp --price-per-second`, and `roger grant show` and `list`
// print them. A loopback broker stand-in; no mocks.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGrantCreateMediaPrices(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		_ = json.NewEncoder(w).Encode(map[string]any{"grant": map[string]any{"name": "pics",
			"price": "$0.004 per megapixel", "price_per_mp": 0.004}, "secret": "rog-grant_TESTONLYm"})
	}))
	defer srv.Close()
	mp, sec := 0.004, 0.02
	out := captureStdoutT(t, func() {
		require.NoError(t, GrantCreate(srv.URL, GrantCreateOpts{Name: "pics", PricePerMP: &mp, PricePerSecond: &sec}))
	})
	require.Equal(t, 0.004, got["price_per_mp"])
	require.Equal(t, 0.02, got["price_per_second"])
	require.Equal(t, false, got["free"], "a media price makes the grant priced")
	require.Contains(t, out, "priced $0.004 per megapixel")

	got = nil
	_ = captureStdoutT(t, func() { require.NoError(t, GrantCreate(srv.URL, GrantCreateOpts{Name: "chat", PriceOut: 0.5})) })
	require.NotContains(t, got, "price_per_mp", "no media price is sent when none is set")
	require.NotContains(t, got, "price_per_second")
}

func TestGrantShowAndListMediaPrices(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"grants": []map[string]any{{
			"id": "grant_1", "name": "club", "status": "active", "price": "$0/$0.5, $0.004 per megapixel, $0.02 per second",
			"price_out": 0.5, "price_per_mp": 0.004, "price_per_second": 0.02,
		}}})
	}))
	defer srv.Close()
	out := captureStdoutT(t, func() { require.NoError(t, GrantShow(srv.URL, "club")) })
	require.Contains(t, out, "image     $0.004 per megapixel")
	require.Contains(t, out, "video     $0.02 per second")
	out = captureStdoutT(t, func() { require.NoError(t, GrantList(srv.URL)) })
	require.Contains(t, out, "$0.004 per megapixel")
}

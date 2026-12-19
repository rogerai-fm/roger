package main

// grant_media_cli_test.go: `roger grant create --price-per-mp --price-per-second` (founder ruling
// 2026-12-10, M10). The flags send the grant's own media prices, per megapixel and per second,
// read by the same price reader as --price-out.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCmdGrantCreateMediaPrices(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		_ = json.NewEncoder(w).Encode(map[string]any{"grant": map[string]any{"name": "pics", "price": "$0.004 per megapixel"}, "secret": "rog-grant_TESTONLYcli"})
	}))
	defer srv.Close()
	cfg := config{Broker: srv.URL, User: "u_gh_1"}
	require.NoError(t, cmdGrantCreate(cfg, []string{"--name", "pics", "--price-per-mp", "0.004", "--price-per-second", "$0.02"}))
	require.Equal(t, 0.004, got["price_per_mp"])
	require.Equal(t, 0.02, got["price_per_second"])
	require.Equal(t, false, got["free"])

	require.Error(t, cmdGrantCreate(cfg, []string{"--name", "pics", "--price-per-mp", "cheap"}), "the same price reader as --price-out")
	require.Error(t, cmdGrantCreate(cfg, []string{"--name", "pics", "--price-per-second", "-1"}))
}

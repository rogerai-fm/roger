package main

// grant_set_media_test.go: `roger grant set` and `roger grant reprice` take --price-per-mp and
// --price-per-second (founder ruling 2026-12-11). `set` keeps the secret and only lowers; the
// broker refuses a raise, naming reprice. `reprice` issues a new secret.

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGrantSetMediaPrices(t *testing.T) {
	s := newGrantStandIn(t, true)
	s.made = `[{"id":"m1","name":"club","price_out":0.05,"price_per_mp":0.004,"price_per_second":0.02,"added_by":3,"status":"active"}]`
	_, err := runGrant(t, s, "", "set", "club", "--price-per-mp", "0.003")
	require.NoError(t, err)
	require.Equal(t, map[string]any{"price_per_mp": 0.003}, s.body, "only what is stated is sent")
	_, err = runGrant(t, s, "", "set", "club", "--price-per-second", "$0.01")
	require.NoError(t, err)
	require.Equal(t, map[string]any{"price_per_second": 0.01}, s.body)
	for _, bad := range [][]string{
		{"set", "club", "--price-per-mp", "cheap"},
		{"set", "club", "--price-per-second", "NaN"},
	} {
		_, err := runGrant(t, s, "", bad...)
		require.EqualError(t, err, `state a price in dollars per 1M tokens, or "free"`, bad)
	}
	_, err = runGrant(t, s, "", "set", "club", "--price-per-mp", "-1")
	require.EqualError(t, err, "price cannot be negative")
	require.Contains(t, grantSetUsage, "--price-per-mp")
	require.Contains(t, grantSetUsage, "--price-per-second")
}

func TestGrantRepriceMediaPrices(t *testing.T) {
	s := newGrantStandIn(t, true)
	s.made = `[{"id":"m1","name":"club","price_out":0.05,"price_per_mp":0.004,"added_by":2,"status":"active"}]`
	out, err := runGrant(t, s, "", "reprice", "club", "--price-per-mp", "0.006", "--yes")
	require.NoError(t, err, out)
	require.Equal(t, 1, strings.Count(out, "rog-grant_new"))
	require.Equal(t, 0.006, s.body["price_per_mp"])
	require.Equal(t, 0.05, s.body["price_out"], "the chat price not stated keeps its value")
	_, has := s.body["price_per_second"]
	require.False(t, has, "a media price not stated is not sent, so the broker keeps it")

	out, err = runGrant(t, s, "", "reprice", "club", "--price-per-second", "0.02", "--yes")
	require.NoError(t, err, "adding a video price is a reprice: %s", out)
	require.Equal(t, 0.02, s.body["price_per_second"])

	s.calls = nil
	_, err = runGrant(t, s, "", "reprice", "club", "--price-per-mp", "0.003", "--yes")
	require.Error(t, err, "a media price cut keeps the secret: it is not a reprice")
	require.ErrorContains(t, err, "--price-per-mp 0.003")
	require.NotContains(t, s.calls, "POST /grants/m1/reprice")

	_, err = runGrant(t, s, "", "reprice", "club", "--price-per-mp", "abc")
	require.EqualError(t, err, `state a price in dollars per 1M tokens, or "free"`)
	require.Contains(t, grantRepriceUsage, "--price-per-mp")
	require.Contains(t, grantRepriceUsage, "--price-per-second")
}

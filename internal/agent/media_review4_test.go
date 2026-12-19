package agent

// media_review4_test.go: regressions for the fresh review of media slice 4 (f28b504d7). Each
// test reproduces the reviewer's probe.

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"rogerai.fm/roger/v7/internal/protocol"
)

// Finding 1: four jobs at once against a budget that fits one worst case make exactly one
// upstream call (the worst case is reserved at admission, not counted after the call).
func TestMediaBudgetReservesAtAdmission(t *testing.T) {
	var calls atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		time.Sleep(200 * time.Millisecond)
		writeImages(w, 1, nil)
	}))
	defer up.Close()
	cfg, priv := imageNode(t, up.URL)
	cfg.MediaBudget = NewMediaBudget(0.03) // the worst case of one job is max(0.03, 0.007 x 1.048576) = 0.03
	var wg sync.WaitGroup
	statuses := make([]int, 4)
	for i := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res := serveImage(context.Background(), cfg, offerOf(cfg), priv, protocol.Job{ID: newJobID(), Body: imageJobBody(t)})
			statuses[i] = res.Status
		}()
	}
	wg.Wait()
	require.EqualValues(t, 1, calls.Load(), "statuses %v", statuses)
	require.InDelta(t, 0.03, cfg.MediaBudget.Spent(), 1e-9)
}

// Finding 1: a job that fails without a reported cost releases its reservation, and a reported
// cost replaces the worst case.
func TestMediaBudgetSettlesTheReservation(t *testing.T) {
	b := NewMediaBudget(1)
	r, ok := b.Reserve(0.4)
	require.True(t, ok)
	_, ok = b.Reserve(0.7)
	require.False(t, ok, "0.4 reserved plus 0.7 is over 1")
	b.Settle(r, 0.1)
	require.InDelta(t, 0.1, b.Spent(), 1e-12)
	r2, ok := b.Reserve(0.9)
	require.True(t, ok)
	b.Settle(r2, 0)
	require.InDelta(t, 0.1, b.Spent(), 1e-12)
	// A reservation made yesterday settles into today's spend, never below zero.
	day := time.Date(2026, 12, 9, 23, 59, 0, 0, time.UTC)
	b2 := NewMediaBudget(1)
	b2.now = func() time.Time { return day }
	r3, ok := b2.Reserve(0.5)
	require.True(t, ok)
	day = day.Add(2 * time.Minute)
	b2.Settle(r3, 0.2)
	require.InDelta(t, 0.2, b2.Spent(), 1e-12)
}

// Finding 2 (agent side): a curated station whose upstream reports no cost counts its declared
// upstream list and floor, so five jobs stop at the budget.
func TestCuratedMediaBudgetCountsTheDeclaredCost(t *testing.T) {
	var calls atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		writeImages(w, 1, nil)
	}))
	defer up.Close()
	cfg, priv := imageNode(t, up.URL)
	cfg.Curated, cfg.CuratedProvider = true, "openrouter"
	cfg.UpstreamPriceOut, cfg.UpstreamMinPerImage = 7000, 0.004 // worst case 0.00734 per image
	cfg.MediaBudget = NewMediaBudget(0.01)
	for range 5 {
		serveImage(context.Background(), cfg, offerOf(cfg), priv, protocol.Job{ID: newJobID(), Body: imageJobBody(t)})
	}
	require.EqualValues(t, 1, calls.Load())
	off := offerOf(cfg)
	require.NotNil(t, off.UpstreamMinPerImage)
	require.InDelta(t, 0.004, *off.UpstreamMinPerImage, 1e-12)
	require.InDelta(t, 7000, off.UpstreamOut, 1e-9)
}

// Finding 3: the key is redacted before the error body is cut, so no prefix of it survives.
func TestUpstreamErrorRedactsBeforeCutting(t *testing.T) {
	const key = "sk-or-TESTKEY-123"
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(strings.Repeat("x", 292) + key + " trailing"))
	}))
	defer up.Close()
	cfg, priv := imageNode(t, up.URL)
	res := serveImage(context.Background(), cfg, offerOf(cfg), priv, protocol.Job{ID: newJobID(), Body: imageJobBody(t)})
	require.Equal(t, http.StatusBadGateway, res.Status)
	require.NotContains(t, string(res.Body), key[:8], "a prefix of the key survived the cut")
	// Defense in depth: a bare 8+ character prefix of the key is redacted too.
	require.NotContains(t, redactKeyPrefixes("abc "+key[:9]+" def", key), key[:8])
	require.Equal(t, "abc sk-or def", redactKeyPrefixes("abc sk-or def", key), "a prefix under 8 characters is ordinary text")
}

// Finding 4: the upstream POST follows no redirect, so the key never goes to a plain-http hop.
func TestUpstreamPostFollowsNoRedirect(t *testing.T) {
	var sawAuth atomic.Bool
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			sawAuth.Store(true)
		}
		writeImages(w, 1, nil)
	}))
	defer plain.Close()
	tlsUp := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plain.URL+"/api/v1/images", http.StatusTemporaryRedirect)
	}))
	defer tlsUp.Close()
	orig := mediaUpClient.Transport
	mediaUpClient.Transport = tlsUp.Client().Transport
	t.Cleanup(func() { mediaUpClient.Transport = orig })
	cfg, priv := imageNode(t, tlsUp.URL+"/api/v1/images")
	res := serveImage(context.Background(), cfg, offerOf(cfg), priv, protocol.Job{ID: newJobID(), Body: imageJobBody(t)})
	require.False(t, sawAuth.Load(), "the key went to the plain-http hop")
	require.Equal(t, http.StatusBadGateway, res.Status, string(res.Body))
}

// Finding 9: a streaming job on a media path never reaches a chat share's upstream (N2).
func TestStreamingMediaPathNeverReachesChat(t *testing.T) {
	var upCalls atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upCalls.Add(1)
		w.WriteHeader(200)
	}))
	defer up.Close()
	broker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	defer broker.Close()
	cfg, priv := imageNode(t, up.URL)
	cfg.Modality, cfg.Broker = "", broker.URL
	body, _ := json.Marshal(map[string]any{"model": cfg.Model, "prompt": "a cat", "n": 1, "size": "1024x1024", "stream": true})
	for _, p := range []string{"/v1/images/generations", "/v1/videos", "//v1/images/generations"} {
		serveJob(context.Background(), cfg, offerOf(cfg), priv, http.DefaultClient, http.DefaultClient, "tok",
			protocol.Job{ID: newJobID(), Body: body, Path: p})
		require.EqualValues(t, 0, upCalls.Load(), "%s reached the chat upstream", p)
	}
}

// Finding 10: a file address must use port 443 and carry no user info.
func TestFileFetchRefusesOtherPortsAndUserinfo(t *testing.T) {
	f := upstreamFetcher{resolve: func(context.Context, string) ([]net.IP, error) { return []net.IP{publicIP}, nil }}
	for _, raw := range []string{"https://8.8.8.8:22/x", "https://cdn.example:8443/x", "https://u:pw@cdn.example/x", "https://u@cdn.example/x"} {
		u, _ := url.Parse(raw)
		_, err := f.vet(context.Background(), u)
		require.ErrorIs(t, err, errBadFileURL, raw)
	}
	for _, raw := range []string{"https://cdn.example/x", "https://cdn.example:443/x"} {
		u, _ := url.Parse(raw)
		_, err := f.vet(context.Background(), u)
		require.NoError(t, err, raw)
	}
}

// Finding 11: the xAI tiers are N9's list, and a declared size whose aspect ratio the family
// does not accept is refused at share time.
func TestSizeMappingFollowsN9(t *testing.T) {
	_, _, _, err := imageSizeFields("x-ai/grok-imagine-image-2.0", "2560x2560")
	require.ErrorContains(t, err, "512, 768, 1K, 1.5K, 2K, 4K")
	err = CheckImageSizes("x-ai/grok-imagine-image-2.0", []string{"1024x1000"})
	require.ErrorContains(t, err, "1024x1000")
	require.ErrorContains(t, err, "aspect ratio")
	err = CheckImageSizes("black-forest-labs/flux-3-image", []string{"1024x1000"})
	require.ErrorContains(t, err, "aspect ratio")
	require.NoError(t, CheckImageSizes("x-ai/grok-imagine-image-2.0", []string{"1024x1024", "1536x1024", "768x1024", "1024x576"}))
	// Families with no tier table still take any valid pixel size.
	require.NoError(t, CheckImageSizes("qwen/qwen-image-3", []string{"1024x1000"}))
}

// spendBudget records spent dollars of today's upstream spend, for test setups.
func spendBudget(b *MediaBudget, spent float64) {
	r, _ := b.Reserve(0)
	b.Settle(r, spent)
}

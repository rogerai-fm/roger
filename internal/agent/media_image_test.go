package agent

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"rogerai.fm/roger/v7/internal/protocol"
)

func imageNode(t *testing.T, up string) (Config, ed25519.PrivateKey) {
	t.Helper()
	store, err := OpenMediaStore(filepath.Join(t.TempDir(), "media"), 1<<30)
	require.NoError(t, err)
	_, priv, _ := ed25519.GenerateKey(nil)
	min := 0.03
	return Config{Model: "qwen/qwen-image-3", Modality: protocol.ModalityImage, MediaSizes: []string{"1024x1024"},
		MinPerImage: &min, PriceOut: 7000, Upstream: up, UpstreamKey: "sk-or-TESTKEY-123", NodeID: "n-media", Media: store}, priv
}

func imageJobBody(t *testing.T) []byte {
	b, _ := json.Marshal(protocol.MediaImageJob{Model: "qwen/qwen-image-3", Prompt: "a cat", N: 1, Size: "1024x1024"})
	return b
}

// TestMediaPathsBoundToModality is the image rows of node_share.feature's "The media paths join
// the node's allowlist, bound to the share's modality".
func TestMediaPathsBoundToModality(t *testing.T) {
	calls := 0
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		writeImages(w, 1, nil)
	}))
	defer up.Close()
	for _, tc := range []struct {
		modality, path string
		status         int
	}{
		{protocol.ModalityImage, "/v1/images/generations", 200},
		{protocol.ModalityImage, "/v1/videos", 404},
		{protocol.ModalityImage, "/v1/chat/completions", 404},
		{protocol.ModalityImage, "/v1/audio/speech", 404},
		{protocol.ModalityImage, "/v1/search", 404},
		{protocol.ModalityImage, "/v1/images/edits", 404},
		{protocol.ModalityImage, "/v1/images/variations", 404},
		{protocol.ModalityVideo, "/v1/videos", 400}, // reaches the video adapter, which refuses an image job body
		{protocol.ModalityVideo, "/v1/images/generations", 404},
		{"", "/v1/images/generations", 404},
		{"", "/v1/videos", 404},
		{protocol.ModalityTTS, "/v1/images/generations", 404},
		{protocol.ModalitySearch, "/v1/videos", 404},
	} {
		cfg, priv := imageNode(t, up.URL)
		cfg.Modality = tc.modality
		before := calls
		job := protocol.Job{ID: newJobID(), Body: imageJobBody(t), Path: tc.path}
		res := serveCtx(context.Background(), cfg, offerOf(cfg), priv, http.DefaultClient, job)
		require.Equal(t, tc.status, res.Status, "%s %s: %s", tc.modality, tc.path, res.Body)
		if tc.status != 200 {
			require.Equal(t, before, calls, "%s %s called the upstream", tc.modality, tc.path)
		}
	}
}

// TestImageAdapterPostsToItsEndpoint is the image rows of "The node posts to exactly the
// endpoint it was given".
func TestImageAdapterPostsToItsEndpoint(t *testing.T) {
	for _, path := range []string{"/api/v1/images", "/v1/images/generations"} {
		var got []string
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got = append(got, r.Method+" "+r.URL.Path)
			writeImages(w, 1, nil)
		}))
		cfg, priv := imageNode(t, up.URL+path)
		res := serveImage(context.Background(), cfg, offerOf(cfg), priv, protocol.Job{ID: newJobID(), Body: imageJobBody(t)})
		up.Close()
		require.Equal(t, 200, res.Status, string(res.Body))
		require.Equal(t, []string{"POST " + path}, got)
	}
}

// TestKeyNeverInMediaResult is the job-result and receipt rows of "The key appears nowhere
// outside the upstream request".
func TestKeyNeverInMediaResult(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { writeImages(w, 2, nil) }))
	defer up.Close()
	cfg, priv := imageNode(t, up.URL)
	b, _ := json.Marshal(protocol.MediaImageJob{Model: cfg.Model, Prompt: "a cat", N: 2, Size: "1024x1024"})
	res := serveImage(context.Background(), cfg, offerOf(cfg), priv, protocol.Job{ID: newJobID(), Body: b})
	require.Equal(t, 200, res.Status)
	all, _ := json.Marshal(res)
	require.NotContains(t, string(all), cfg.UpstreamKey)
	entries, _ := os.ReadDir(filepath.Join(cfg.Media.dir, res.ID))
	for _, e := range entries {
		require.NotContains(t, e.Name(), cfg.UpstreamKey)
	}
}

func TestImageSizeFieldsAndCheck(t *testing.T) {
	size, res, aspect, err := imageSizeFields("x-ai/grok-imagine-image-2.0", "768x1024")
	require.NoError(t, err)
	require.Equal(t, []string{"", "1K", "3:4"}, []string{size, res, aspect})
	_, _, _, err = imageSizeFields("x-ai/grok-imagine-image-2.0", "1000x1000")
	require.ErrorContains(t, err, "512, 768, 1K, 1.5K, 2K, 4K")
	_, _, _, err = imageSizeFields("m", "13x13")
	require.Error(t, err)
	require.NoError(t, CheckImageSizes("black-forest-labs/flux-3-image", []string{"1024x1024", "4096x4096"}))
	require.ErrorContains(t, CheckImageSizes("black-forest-labs/flux-3-image", []string{"512x512"}), "768, 1K, 1.5K, 2K, 4K")
}

func TestBuildImageBodyRefusals(t *testing.T) {
	offer := protocol.ModelOffer{Model: "m", Sizes: []string{"1024x1024"}}
	_, err := buildImageUpstreamBody(offer, protocol.MediaImageJob{Prompt: "  ", N: 1, Size: "1024x1024"})
	require.ErrorContains(t, err, "prompt")
	offer.Sizes = []string{"1000x1000"}
	offer.Model = "x-ai/grok-imagine-image-2.0"
	_, err = buildImageUpstreamBody(offer, protocol.MediaImageJob{Prompt: "a", N: 1, Size: "1000x1000"})
	require.Error(t, err)
}

func TestServeImageEdgeCases(t *testing.T) {
	// A body that is not JSON is refused; no store or a full budget is unavailable.
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { writeImages(w, 1, nil) }))
	defer up.Close()
	cfg, priv := imageNode(t, up.URL)
	res := serveImage(context.Background(), cfg, offerOf(cfg), priv, protocol.Job{ID: newJobID(), Body: []byte("nope")})
	require.Equal(t, http.StatusBadRequest, res.Status)
	cfg.Media = nil
	res = serveImage(context.Background(), cfg, offerOf(cfg), priv, protocol.Job{ID: newJobID(), Body: imageJobBody(t)})
	require.Equal(t, http.StatusServiceUnavailable, res.Status)

	// An unusable upstream address, an empty image entry, a non-image file, an empty file, and a
	// job id the store cannot name are all station errors.
	cfg, _ = imageNode(t, "http://[::1")
	res = serveImage(context.Background(), cfg, offerOf(cfg), priv, protocol.Job{ID: newJobID(), Body: imageJobBody(t)})
	require.Equal(t, http.StatusBadGateway, res.Status)
	for _, reply := range []string{`{"data":[{}]}`, `{"data":[{"b64_json":"aGVsbG8gd29ybGQgdGhpcyBpcyB0ZXh0"}]}`, `{"data":[{"b64_json":""},{"b64_json":"x"}]}`} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(reply)) }))
		cfg, _ = imageNode(t, srv.URL)
		res = serveImage(context.Background(), cfg, offerOf(cfg), priv, protocol.Job{ID: newJobID(), Body: imageJobBody(t)})
		srv.Close()
		require.Equal(t, http.StatusBadGateway, res.Status, reply)
	}
	cfg, _ = imageNode(t, up.URL)
	res = serveImage(context.Background(), cfg, offerOf(cfg), priv, protocol.Job{ID: "not-a-media-id", Body: imageJobBody(t)})
	require.Equal(t, http.StatusBadGateway, res.Status)
	require.Contains(t, string(res.Body), "not a media job id")
}

func TestImageReplyByURLUsesTheVettedFetch(t *testing.T) {
	// A reply naming its file by URL goes through the vetted fetch: a loopback address is refused.
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"url":"https://127.0.0.1/x.png"}]}`))
	}))
	defer up.Close()
	cfg, priv := imageNode(t, up.URL)
	res := serveImage(context.Background(), cfg, offerOf(cfg), priv, protocol.Job{ID: newJobID(), Body: imageJobBody(t)})
	require.Equal(t, http.StatusBadGateway, res.Status)
}

func TestMediaTypes(t *testing.T) {
	require.Equal(t, "image/png", imageMediaType([]byte("\x89PNG\r\n\x1a\nxxxx")))
	require.Equal(t, "image/jpeg", imageMediaType([]byte{0xff, 0xd8, 0xff, 0xe0}))
	require.Equal(t, "image/webp", imageMediaType([]byte("RIFF\x00\x00\x00\x00WEBPVP8 ")))
	require.Equal(t, "", imageMediaType([]byte("GIF89a")))
}

func TestStoreErrWords(t *testing.T) {
	require.Contains(t, storeErrWords(ErrMediaFull), "full")
	require.Contains(t, storeErrWords(ErrMediaName), "job id")
	require.Contains(t, storeErrWords(os.ErrPermission), "could not be written")
}

func TestMediaBudgetRollsAtUTCMidnight(t *testing.T) {
	now := time.Date(2026, 12, 9, 23, 59, 0, 0, time.UTC)
	b := NewMediaBudget(1)
	b.now = func() time.Time { return now }
	r, ok := b.Reserve(1)
	require.True(t, ok)
	b.Settle(r, 1)
	_, ok = b.Reserve(0.01)
	require.False(t, ok)
	require.Equal(t, 1.0, b.Limit())
	now = now.Add(2 * time.Minute)
	require.Equal(t, 0.0, b.Spent())
	_, ok = b.Reserve(1)
	require.True(t, ok)
}

func TestReportedCost(t *testing.T) {
	for _, v := range []float64{math.NaN(), math.Inf(1), -1} {
		_, ok := reportedCost(&v)
		require.False(t, ok)
	}
	_, ok := reportedCost(nil)
	require.False(t, ok)
	v := 0.5
	c, ok := reportedCost(&v)
	require.True(t, ok)
	require.Equal(t, 0.5, c)
}

func TestImageFallbackCostCurated(t *testing.T) {
	cfg := Config{Curated: true, UpstreamPriceOut: 20000, UpstreamMinPerImage: 0.018}
	got := imageFallbackCost(cfg, protocol.ModelOffer{}, protocol.MediaImageJob{N: 2, Size: "1024x1024"})
	require.InDelta(t, 2*math.Max(0.018, 0.02*1.048576), got, 1e-12)
	got = imageFallbackCost(Config{}, protocol.ModelOffer{PriceOut: 7000}, protocol.MediaImageJob{N: 1, Size: "1024x1024"})
	require.InDelta(t, 0.007*1.048576, got, 1e-12)
}

func TestStoreOwnedByThisUser(t *testing.T) {
	cfg, priv := imageNode(t, "")
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { writeImages(w, 1, nil) }))
	defer up.Close()
	cfg.Upstream = up.URL
	res := serveImage(context.Background(), cfg, offerOf(cfg), priv, protocol.Job{ID: newJobID(), Body: imageJobBody(t)})
	require.Equal(t, 200, res.Status)
	fi, err := os.Stat(filepath.Join(cfg.Media.dir, res.ID, "0"))
	require.NoError(t, err)
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		require.Equal(t, uint32(os.Getuid()), st.Uid)
	}
}

func TestUpstreamFetcherEdges(t *testing.T) {
	f := upstreamFetcher{resolve: func(context.Context, string) ([]net.IP, error) { return nil, nil }}
	for _, raw := range []string{"", "::", "https:opaque", "https:///nohost"} {
		_, err := f.fetch(context.Background(), raw, "", "", 10)
		require.Error(t, err, raw)
	}
	_, err := f.fetch(context.Background(), "https://empty.example/x", "", "", 10)
	require.ErrorContains(t, err, "does not resolve")
	a, _ := url.Parse("https://a.example")
	b, _ := url.Parse("https://a.example:443/x")
	c, _ := url.Parse("http://a.example")
	require.True(t, sameOrigin(a, b))
	require.False(t, sameOrigin(a, c))
	require.False(t, isMediaRedirect(200))
	// The production fetcher refuses a loopback file host before dialing.
	_, err = defaultUpstreamFetcher.fetch(context.Background(), "https://127.0.0.1/x", "", "", 10)
	require.Error(t, err)
	// A bad redirect target and a non-200 answer are errors.
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bad" {
			w.Header().Set("Location", "http://[::1")
			w.WriteHeader(http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	pf := upstreamFetcher{
		resolve: func(context.Context, string) ([]net.IP, error) { return []net.IP{publicIP}, nil },
		dial: func(ctx context.Context, n, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, n, srv.Listener.Addr().String())
		},
		tls: srv.Client().Transport.(*http.Transport).TLSClientConfig,
	}
	pf.tls.ServerName = "example.com"
	_, err = pf.fetch(context.Background(), "https://cdn.example/bad", "", "", 10)
	require.Error(t, err)
	_, err = pf.fetch(context.Background(), "https://cdn.example/missing", "", "", 10)
	require.ErrorContains(t, err, "404")
	require.True(t, bytes.HasPrefix(pngBytes(20), []byte("\x89PNG")))
	require.True(t, strings.HasPrefix(newJobID(), "img_"))
}

func TestRemoveJobIgnoresBadNames(t *testing.T) {
	store, err := OpenMediaStore(filepath.Join(t.TempDir(), "m"), 1<<20)
	require.NoError(t, err)
	store.RemoveJob("../etc") // not a media job id: nothing is touched
	require.True(t, store.Room(1))
}

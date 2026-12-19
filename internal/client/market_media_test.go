package client

// market_media_test.go: image and video offers in the full listing get their own IMAGES and
// VIDEOS sections, priced per megapixel and per second (docs/media-api.md SB10), never the
// "kinds this copy of roger does not know yet" of OTHER.

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMarketListsImagesAndVideos(t *testing.T) {
	t.Setenv("COLUMNS", "100")
	offers := append(everyKind(),
		map[string]any{"model": "acme/img-1", "modality": "image", "online": true, "node_id": "n-img",
			"price_out": 40000, "min_per_image": 0.03, "sizes": []string{"1024x1024", "1536x1024"}},
		map[string]any{"model": "acme/vid-1", "modality": "video", "online": false, "node_id": "n-vid",
			"price_out": 50000, "min_per_clip": 0.15, "resolution": "480p", "audio": true, "max_seconds": 15},
	)
	out, err := listOut(t, func() error { return Market(fakeMarket(t, offers, nil), ListOptions{}) })
	require.NoError(t, err)
	at := func(s string) int {
		i := strings.Index(out, s)
		require.GreaterOrEqual(t, i, 0, "missing %q:\n%s", s, out)
		return i
	}
	require.Less(t, at("SEARCH"), at("IMAGES"))
	require.Less(t, at("IMAGES"), at("VIDEOS"))
	require.Less(t, at("VIDEOS"), at("OTHER"))
	images := out[at("IMAGES"):at("VIDEOS")]
	require.Contains(t, images, "acme/img-1")
	require.Contains(t, images, "0.04")      // per megapixel
	require.Contains(t, images, "0.03")      // the minimum per image
	require.Contains(t, images, "1024x1024") // its sizes
	videos := out[at("VIDEOS"):at("OTHER")]
	require.Contains(t, videos, "acme/vid-1")
	require.Contains(t, videos, "0.05") // per second
	require.Contains(t, videos, "480p")
	other := out[at("OTHER"):]
	require.NotContains(t, other, "acme/img-1")
	require.NotContains(t, other, "acme/vid-1")
	require.NotContains(t, out[:at("IMAGES")], "acme/", "media never lists as a chat model")

	js, err := listOut(t, func() error { return Market(fakeMarket(t, offers, nil), ListOptions{JSON: true}) })
	require.NoError(t, err)
	require.Contains(t, js, `"images"`)
	require.Contains(t, js, `"videos"`)
}

package client

// media_list_test.go: `roger models --modality image|video` (docs/media-api.md L3, media slice 5).

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

const mediaFeed = `{"offers":[
 {"node_id":"node-acme","model":"qwen/qwen-image-3","modality":"image","unit":"megapixel","online":true,
  "sizes":["1024x1024","1536x1024"],"default_size":"1024x1024","price_per_megapixel":0.007,"min_per_image":0.003,"price_per_image_1024":0.007340032},
 {"node_id":"node-vid","model":"alibaba/wan-3.0","modality":"video","unit":"second","online":false,
  "resolution":"720p","audio":false,"max_seconds":10,"price_per_second":0.14,"min_per_clip":0.5,"price_per_clip_5s":0.7}]}`

func mediaBroker(t *testing.T, seen *string) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*seen = r.URL.RequestURI()
		_, _ = w.Write([]byte(mediaFeed))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestMediaMarketImage(t *testing.T) {
	var seen string
	srv := mediaBroker(t, &seen)
	var out bytes.Buffer
	require.NoError(t, MediaMarket(srv.URL, "image", false, &out))
	require.Equal(t, "/discover?modality=image", seen)
	s := out.String()
	require.Contains(t, s, "IMAGE")
	require.Contains(t, s, "qwen/qwen-image-3")
	require.Contains(t, s, "1024x1024, 1536x1024")
	require.Contains(t, s, "0.007340032 per 1024x1024 image")
	require.Contains(t, s, "min 0.003")
	require.NotContains(t, s, "wan-3.0", "only the asked modality is printed")
}

func TestMediaMarketVideo(t *testing.T) {
	var seen string
	srv := mediaBroker(t, &seen)
	var out bytes.Buffer
	require.NoError(t, MediaMarket(srv.URL, "video", false, &out))
	require.Equal(t, "/discover?modality=video", seen)
	s := out.String()
	require.Contains(t, s, "alibaba/wan-3.0")
	require.Contains(t, s, "720p, no sound, up to 10 s")
	require.Contains(t, s, "0.14 per second")
	require.Contains(t, s, "0.70 per 5 s clip")
	require.Contains(t, s, "off air")
}

func TestMediaMarketJSONAndEmpty(t *testing.T) {
	var seen string
	srv := mediaBroker(t, &seen)
	var out bytes.Buffer
	require.NoError(t, MediaMarket(srv.URL, "image", true, &out))
	var v map[string][]map[string]any
	require.NoError(t, json.Unmarshal(out.Bytes(), &v))
	require.Len(t, v["image"], 1)
	require.Equal(t, "qwen/qwen-image-3", v["image"][0]["model"])

	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"offers":[]}`))
	}))
	defer empty.Close()
	out.Reset()
	require.NoError(t, MediaMarket(empty.URL, "video", false, &out))
	require.Contains(t, out.String(), "no video stations on the air right now")

	require.ErrorIs(t, MediaMarket(srv.URL, "music", false, &out), ErrBadModality)
}

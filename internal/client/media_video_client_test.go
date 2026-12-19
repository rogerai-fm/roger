package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

// SubmitVideo posts the video request (V1): omitted fields are left out, so the broker applies its
// own defaults (5 seconds, 16:9, no preference on tier or sound, max_price 10.00).
func TestSubmitVideo(t *testing.T) {
	var bodies []map[string]any
	var keys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/videos", r.URL.Path)
		require.Equal(t, http.MethodPost, r.Method)
		var m map[string]any
		raw, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(raw, &m))
		bodies = append(bodies, m)
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		if len(bodies) == 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":{"code":"no_station_aspect","message":"no video station for m makes 1:1 clips right now"}}`))
			return
		}
		if len(bodies) == 4 {
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(MediaJob{ID: tImg, Status: "queued"}) // an image id on a video submit
			return
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"id":"` + tVid + `","object":"video.job","status":"queued","model":"m","seconds":5,"aspect":"9:16","resolution":"480p","audio":true,"hold":0.25}`))
	}))
	defer srv.Close()
	c := MediaClient{Broker: srv.URL, Sign: func(*http.Request, []byte) {}}
	ctx := context.Background()

	j, err := c.SubmitVideo(ctx, VideoRequest{Prompt: "waves"}, "k1")
	require.NoError(t, err)
	require.Equal(t, tVid, j.ID)
	require.Equal(t, map[string]any{"prompt": "waves"}, bodies[0])
	require.Equal(t, "k1", keys[0])
	require.Equal(t, 5, j.Seconds)
	require.Equal(t, "9:16", j.Aspect)
	require.Equal(t, "480p", j.Resolution)
	require.NotNil(t, j.Audio)
	require.True(t, *j.Audio)

	no, max := false, 1.0
	_, err = c.SubmitVideo(ctx, VideoRequest{Model: "m", Prompt: "waves", Seconds: 10, Aspect: "1:1", Resolution: "720p", Audio: &no, MaxPrice: &max}, "k2")
	require.NoError(t, err)
	require.Equal(t, map[string]any{"model": "m", "prompt": "waves", "seconds": 10.0, "aspect": "1:1", "resolution": "720p", "audio": false, "max_price": 1.0}, bodies[1])

	_, err = c.SubmitVideo(ctx, VideoRequest{Prompt: "waves"}, "k3")
	var me *MediaError
	require.ErrorAs(t, err, &me)
	require.Equal(t, http.StatusServiceUnavailable, me.Status)
	require.Equal(t, "no_station_aspect", me.Code)

	_, err = c.SubmitVideo(ctx, VideoRequest{Prompt: "waves"}, "k4")
	require.ErrorIs(t, err, errForeignJob)
}

func TestVideoStatusFields(t *testing.T) {
	var j MediaJob
	require.NoError(t, json.Unmarshal([]byte(`{"id":"`+tVid+`","status":"ready","files":[{"index":0,"media_type":"video/mp4","bytes":9,"sha256":"x","width":848,"height":480,"duration_ms":5041,"content":"/v1/videos/`+tVid+`/content"}]}`), &j))
	require.Equal(t, int64(5041), j.Files[0].DurationMs)
	require.Equal(t, 848, j.Files[0].Width)
}

package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// The ids in this test are well-formed (J2): the client refuses anything else before a request.
var (
	tImg = "img_" + strings.Repeat("a", 32)
	tVid = "vid_" + strings.Repeat("b", 32)
	tBad = "img_" + strings.Repeat("c", 32) // answers something that is not JSON
)

func TestMediaClientRoutes(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.RequestURI()+" key="+r.Header.Get("Idempotency-Key")+" range="+r.Header.Get("Range"))
		switch {
		case r.URL.Path == "/v1/images/generations":
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(MediaJob{ID: tImg, Status: "queued"})
		case r.URL.Path == "/v1/videos/"+tVid+"/content":
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":{"message":"offline"}}`))
		case r.URL.Path == "/v1/images/"+tImg+"/content/1":
			_, _ = w.Write([]byte("png"))
		case r.URL.Path == "/v1/images/"+tBad:
			_, _ = w.Write([]byte("not json"))
		default:
			_ = json.NewEncoder(w).Encode(MediaJob{ID: tImg, Status: "running", Failure: &struct {
				Reason string `json:"reason"`
			}{"run_timeout"}})
		}
	}))
	defer srv.Close()
	c := MediaClient{Broker: srv.URL, Sign: func(*http.Request, []byte) {}}
	ctx := context.Background()
	j, err := c.SubmitImage(ctx, ImageRequest{Prompt: "a fox"}, "k1")
	require.NoError(t, err)
	require.Equal(t, tImg, j.ID)
	j, err = c.Status(ctx, tImg, 99)
	require.NoError(t, err)
	require.Equal(t, "run_timeout", j.Reason())
	_, err = c.Status(ctx, tBad, 0)
	require.Error(t, err)
	resp, err := c.Content(ctx, tImg, 1)
	require.NoError(t, err)
	resp.Body.Close()
	_, err = c.Content(ctx, tVid, 0)
	var me *MediaError
	require.ErrorAs(t, err, &me)
	require.Equal(t, 7*time.Second, me.RetryAfter)
	require.Equal(t, "offline", me.Message)
	_, err = c.Cancel(ctx, tImg)
	require.NoError(t, err)
	require.Equal(t, []string{
		"POST /v1/images/generations key=k1 range=",
		"GET /v1/images/" + tImg + "?wait=25 key= range=",
		"GET /v1/images/" + tBad + " key= range=",
		"GET /v1/images/" + tImg + "/content/1 key= range=",
		"GET /v1/videos/" + tVid + "/content key= range=",
		"DELETE /v1/images/" + tImg + " key= range=",
	}, seen)
	require.Equal(t, "", MediaJob{}.Reason())

	// The default signer and client still reach the broker; a bad URL is an error.
	_, err = MediaClient{Broker: srv.URL}.Status(ctx, tImg, 0)
	require.NoError(t, err)
	_, err = MediaClient{Broker: "http://[::1"}.Status(ctx, tImg, 0)
	require.Error(t, err)
	_, err = MediaClient{Broker: "http://127.0.0.1:1"}.Content(ctx, tImg, 0)
	require.Error(t, err)
	_, err = MediaClient{Broker: "http://127.0.0.1:1"}.Cancel(ctx, tImg)
	require.Error(t, err)
	_, err = MediaClient{Broker: "http://127.0.0.1:1"}.SubmitImage(ctx, ImageRequest{}, "k")
	require.Error(t, err)
	require.True(t, MediaJobIDRe.MatchString("vid_0123456789abcdef0123456789abcdef"))
}

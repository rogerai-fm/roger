package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

// A job id the broker returns is checked before any use: it becomes a file name on disk.
func TestMediaClientRefusesForeignJobIDs(t *testing.T) {
	var answer atomic.Value
	answer.Store("img_x/../../../escaped")
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_ = json.NewEncoder(w).Encode(MediaJob{ID: answer.Load().(string), Status: "queued"})
	}))
	defer srv.Close()
	c := MediaClient{Broker: srv.URL, Sign: func(*http.Request, []byte) {}}
	ctx := context.Background()
	_, err := c.SubmitImage(ctx, ImageRequest{Prompt: "a"}, "k")
	require.ErrorIs(t, err, errForeignJob)
	answer.Store("vid_" + strings.Repeat("a", 32)) // a video id answering an image submit
	_, err = c.SubmitImage(ctx, ImageRequest{Prompt: "a"}, "k")
	require.ErrorIs(t, err, errForeignJob)
	other := "img_" + strings.Repeat("e", 32)
	answer.Store(other)
	_, err = c.Status(ctx, "img_"+strings.Repeat("f", 32), 0)
	require.ErrorIs(t, err, errForeignJob)
	_, err = c.Cancel(ctx, "img_"+strings.Repeat("f", 32))
	require.ErrorIs(t, err, errForeignJob)
	before := calls.Load()
	for _, bad := range []string{"img_x/../../y", "img_1", "", "img_" + strings.Repeat("A", 32)} {
		_, err = c.Status(ctx, bad, 0)
		require.ErrorIs(t, err, errBadJobID, bad)
		_, err = c.Content(ctx, bad, 0)
		require.ErrorIs(t, err, errBadJobID, bad)
		_, err = c.Cancel(ctx, bad)
		require.ErrorIs(t, err, errBadJobID, bad)
	}
	require.Equal(t, before, calls.Load(), "a malformed id reached the broker")
}

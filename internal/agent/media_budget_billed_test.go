package agent

// media_budget_billed_test.go: the station's daily budget on billed failures (N8, FB1, fix list of
// 2026-12-13). A job that failed after the upstream accepted it counts the upstream's reported
// cost, else the whole reservation. A job the upstream never accepted counts 0.

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"rogerai.fm/roger/v7/internal/protocol"
)

// imageWorst is the worst case imageNode reserves for one 1024x1024 image: max(0.03, 0.007 x 1.048576).
const imageWorst = 0.03

func runBudgetImage(t *testing.T, h http.HandlerFunc) (protocol.JobResult, *MediaBudget) {
	t.Helper()
	up := httptest.NewServer(h)
	defer up.Close()
	cfg, priv := imageNode(t, up.URL)
	cfg.MediaBudget = NewMediaBudget(10)
	res := serveImage(context.Background(), cfg, offerOf(cfg), priv, protocol.Job{ID: newJobID(), Body: imageJobBody(t)})
	return res, cfg.MediaBudget
}

func TestMediaBudgetImageBilledFailureCountsTheReservation(t *testing.T) {
	// The upstream answered 200 (it ran the job) but the file is unusable and it named no cost.
	res, b := runBudgetImage(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"b64_json":"bm90IGFuIGltYWdl"}]}`))
	})
	require.Equal(t, http.StatusBadGateway, res.Status, string(res.Body))
	require.InDelta(t, imageWorst, b.Spent(), 1e-12, "a failure after the upstream accepted the job counts the reservation")
}

func TestMediaBudgetImageBilledFailureCountsTheReportedCost(t *testing.T) {
	res, b := runBudgetImage(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{}],"usage":{"cost":0.012}}`))
	})
	require.Equal(t, http.StatusBadGateway, res.Status)
	require.InDelta(t, 0.012, b.Spent(), 1e-12)
}

func TestMediaBudgetImageRefusalCountsNothing(t *testing.T) {
	// An error answer is a refusal: the upstream did not take the job.
	res, b := runBudgetImage(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"no"}}`))
	})
	require.Equal(t, http.StatusBadGateway, res.Status)
	require.Zero(t, b.Spent())
	// Nothing listening: the request never reached the upstream.
	dead := httptest.NewServer(http.NotFoundHandler())
	addr := dead.URL
	dead.Close()
	cfg, priv := imageNode(t, addr)
	cfg.MediaBudget = NewMediaBudget(10)
	res = serveImage(context.Background(), cfg, offerOf(cfg), priv, protocol.Job{ID: newJobID(), Body: imageJobBody(t)})
	require.Equal(t, http.StatusBadGateway, res.Status)
	require.Zero(t, cfg.MediaBudget.Spent())
}

func TestMediaBudgetImageTimeoutAfterSendCountsTheReservation(t *testing.T) {
	// The upstream took the request and the run deadline passed while it was working.
	prev := imageRunContext
	imageRunContext = func(parent context.Context, _ time.Duration) (context.Context, context.CancelFunc) {
		return context.WithTimeout(parent, 200*time.Millisecond)
	}
	t.Cleanup(func() { imageRunContext = prev })
	res, b := runBudgetImage(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) // the server notices the hang-up only once the body is read
		<-r.Context().Done()
	})
	require.Equal(t, http.StatusBadGateway, res.Status, string(res.Body))
	require.InDelta(t, imageWorst, b.Spent(), 1e-12)
}

// videoWorst is the worst case of a 5 s clip on videoNode: max(0.15, 0.05 x 5) = 0.25.
const videoWorst = 0.25

func TestMediaBudgetVideoBilledFailureCountsTheReservation(t *testing.T) {
	fastVideoPolls(t, time.Minute)
	// The upstream took the job and then said it failed, naming no cost.
	up := newFakeVideoUp(t)
	up.finalStatus, up.cost = "failed", ""
	cfg, priv := videoNode(t, up.upstream())
	cfg.MediaBudget = NewMediaBudget(10)
	res, _ := runVideo(cfg, priv, videoJob(5, "16:9", "480p", true))
	require.Equal(t, http.StatusBadGateway, res.Status)
	require.InDelta(t, videoWorst, cfg.MediaBudget.Spent(), 1e-12)

	// The clip came back unusable, the upstream named its cost: the cost counts.
	up2 := newFakeVideoUp(t)
	up2.contentStatus, up2.cost = http.StatusNotFound, "0.07"
	cfg2, priv2 := videoNode(t, up2.upstream())
	cfg2.MediaBudget = NewMediaBudget(10)
	res, _ = runVideo(cfg2, priv2, videoJob(5, "16:9", "480p", true))
	require.Equal(t, http.StatusBadGateway, res.Status)
	require.InDelta(t, 0.07, cfg2.MediaBudget.Spent(), 1e-12)

	// The upstream never finished within the give-up: the reservation counts.
	fastVideoPolls(t, 50*time.Millisecond)
	up3 := newFakeVideoUp(t)
	up3.pendingPolls, up3.cost = 1<<30, ""
	cfg3, priv3 := videoNode(t, up3.upstream())
	cfg3.MediaBudget = NewMediaBudget(10)
	res, _ = runVideo(cfg3, priv3, videoJob(5, "16:9", "480p", true))
	require.Equal(t, http.StatusBadGateway, res.Status)
	require.InDelta(t, videoWorst, cfg3.MediaBudget.Spent(), 1e-12)
}

func TestMediaBudgetVideoRefusalCountsNothing(t *testing.T) {
	fastVideoPolls(t, time.Minute)
	up := newFakeVideoUp(t)
	up.createStatus = http.StatusPaymentRequired
	cfg, priv := videoNode(t, up.upstream())
	cfg.MediaBudget = NewMediaBudget(10)
	res, _ := runVideo(cfg, priv, videoJob(5, "16:9", "480p", true))
	require.Equal(t, http.StatusBadGateway, res.Status)
	require.Zero(t, cfg.MediaBudget.Spent())
	// The budget itself refuses: station_unavailable, nothing reserved, nothing counted.
	cfg.MediaBudget = NewMediaBudget(0.1)
	res, body := runVideo(cfg, priv, videoJob(5, "16:9", "480p", true))
	require.Equal(t, http.StatusServiceUnavailable, res.Status)
	require.Equal(t, protocol.MediaReasonUnavailable, body.Reason)
	require.Zero(t, cfg.MediaBudget.Spent())
}

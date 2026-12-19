package agent

// media_upstream_cost_test.go: the station carries the upstream's reported cost to the broker in
// the job result, outside the node-signed receipt (C2, curated_media.feature "The reported cost
// travels outside the signed receipt and is never billed"). An unusable report is left out.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"rogerai.fm/roger/v7/internal/protocol"
)

func TestImageResultCarriesTheReportedCostOutsideTheReceipt(t *testing.T) {
	c := 0.03
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { writeImages(w, 1, &c) }))
	defer up.Close()
	cfg, priv := imageNode(t, up.URL)
	res := serveImage(context.Background(), cfg, offerOf(cfg), priv, protocol.Job{ID: newJobID(), Body: imageJobBody(t)})
	require.Equal(t, 200, res.Status, string(res.Body))
	var got protocol.MediaJobResult
	require.NoError(t, json.Unmarshal(res.Body, &got))
	require.NotNil(t, got.UpstreamCost)
	require.Equal(t, 0.03, *got.UpstreamCost)
	rec, _ := json.Marshal(res.Receipt)
	require.NotContains(t, string(rec), "upstream_cost", "the receipt never carries it")
}

func TestImageResultLeavesOutAnUnusableReport(t *testing.T) {
	for _, usage := range []string{`"0.03"`, `null`, `-1`, `"NaN"`} {
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"data":[{"b64_json":"` + b64png() + `"}],"usage":{"cost":` + usage + `}}`))
		}))
		cfg, priv := imageNode(t, up.URL)
		res := serveImage(context.Background(), cfg, offerOf(cfg), priv, protocol.Job{ID: newJobID(), Body: imageJobBody(t)})
		up.Close()
		require.Equal(t, 200, res.Status, string(res.Body))
		require.NotContains(t, string(res.Body), "upstream_cost", usage)
	}
}

func TestFailedImageJobCarriesTheReportedCost(t *testing.T) {
	// The upstream billed and then sent nothing usable: the station error says what it cost.
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{}],"usage":{"cost":0.03}}`))
	}))
	defer up.Close()
	cfg, priv := imageNode(t, up.URL)
	res := serveImage(context.Background(), cfg, offerOf(cfg), priv, protocol.Job{ID: newJobID(), Body: imageJobBody(t)})
	require.Equal(t, http.StatusBadGateway, res.Status)
	var got protocol.MediaJobResult
	require.NoError(t, json.Unmarshal(res.Body, &got))
	require.Equal(t, protocol.MediaReasonStationError, got.Reason)
	require.NotNil(t, got.UpstreamCost)
	require.Equal(t, 0.03, *got.UpstreamCost)
}

func b64png() string { return base64.StdEncoding.EncodeToString(pngBytes(100)) }

// A null usage.cost is no report: the daily budget counts the worst case, not 0 (N8).
func TestNullReportedCostCountsTheWorstCase(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"b64_json":"` + b64png() + `"}],"usage":{"cost":null}}`))
	}))
	defer up.Close()
	cfg, priv := imageNode(t, up.URL)
	cfg.MediaBudget = NewMediaBudget(10)
	res := serveImage(context.Background(), cfg, offerOf(cfg), priv, protocol.Job{ID: newJobID(), Body: imageJobBody(t)})
	require.Equal(t, 200, res.Status, string(res.Body))
	require.Greater(t, cfg.MediaBudget.Spent(), 0.0, "a null cost is counted as the worst case")
}

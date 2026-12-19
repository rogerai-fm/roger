package main

// media_sizes_test.go: the `roger image` size hint reads the listing's final shape (media slice 5).

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestImageSizesOnAirReadsTheListing(t *testing.T) {
	var seen string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.URL.RequestURI()
		_, _ = w.Write([]byte(`{"offers":[{"model":"a","modality":"image","sizes":["1024x1024","1536x1024"]},
			{"model":"b","modality":"image","sizes":["1536x1024","2048x2048"]}]}`))
	}))
	defer srv.Close()
	require.Equal(t, []string{"1024x1024", "1536x1024", "2048x2048"}, imageSizesOnAir(srv.URL))
	require.Equal(t, "/discover?modality=image", seen)
}

func TestModelsModalityFlag(t *testing.T) {
	require.ErrorContains(t, cmdMarketList("models", "http://127.0.0.1:1", []string{"--modality", "music"}), "--modality must be chat, image or video")
	require.ErrorContains(t, cmdMarketList("models", "http://127.0.0.1:1", []string{"--modality"}), "--modality must be chat, image or video")
}

// A media cost below a cent-multiple prints exactly: a $0.015 image never reads $0.01.
func TestImageCostPrintsExactly(t *testing.T) {
	s := &mediaCLIState{t: t}
	wd, _ := os.Getwd()
	t.Cleanup(func() { _ = os.Chdir(wd) })
	s.reset()
	t.Cleanup(func() { s.b.srv.Close() })
	s.b.unitCost = 0.015
	s.run(`roger image "a fox"`)
	require.NoError(t, s.err, s.out.String())
	require.Contains(t, s.out.String(), "cost $0.015", s.out.String())
	s.run("roger media status " + s.lastJob)
	require.Contains(t, s.out.String(), "cost $0.015", s.out.String())
}

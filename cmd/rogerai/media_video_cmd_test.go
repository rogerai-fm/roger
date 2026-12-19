package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"rogerai.fm/roger/v7/internal/client"

	"github.com/stretchr/testify/require"
)

// newVideoCLIState is the cli_media harness for one test; it puts the working directory back,
// so a later test's relative feature paths still resolve.
func newVideoCLIState(t *testing.T) *mediaCLIState {
	wd, err := os.Getwd()
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.Chdir(wd) })
	s := &mediaCLIState{t: t}
	s.reset()
	return s
}

// roger video's local checks (V1 field rules, the CLI side): refused before any request.
func TestVideoFlagsRefusedLocally(t *testing.T) {
	s := newVideoCLIState(t)
	defer s.b.srv.Close()
	for _, line := range []string{
		`roger video`,
		`roger video "  "`,
		`roger video "waves" --seconds 0`,
		`roger video "waves" --seconds 61`,
		`roger video "waves" --seconds 2.5`,
		`roger video "waves" --seconds ten`,
		`roger video "waves" --aspect 4:3`,
		`roger video "waves" --aspect 16:09`,
		`roger video "waves" --resolution 4k`,
		`roger video "waves" --resolution 720P`,
		`roger video "waves" --audio --no-audio`,
		`roger video "waves" --max -1`,
		`roger video "waves" --unknown`,
	} {
		s.run(line)
		require.Equal(t, 1, s.exit(), line)
		require.Empty(t, s.b.submits, line)
	}
}

// The request carries exactly what was asked: aspect, tier, sound and max_price, and nothing for
// an omitted field (the broker's defaults apply).
func TestVideoRequestFields(t *testing.T) {
	s := newVideoCLIState(t)
	defer s.b.srv.Close()
	s.run(`roger video "waves" -m acme/v --seconds 3 --aspect 9:16 --resolution 480p --no-audio --max-price 1.5`)
	require.NoError(t, s.err, s.out.String())
	require.Equal(t, map[string]any{"model": "acme/v", "prompt": "waves", "seconds": 3.0, "aspect": "9:16",
		"resolution": "480p", "audio": false, "max_price": 1.5}, s.b.submits[0])
	require.Contains(t, s.out.String(), s.lastJob+".mp4")
	require.Contains(t, s.out.String(), "5.041 s")

	s.reset()
	s.run(`roger video "waves" --audio`)
	require.NoError(t, s.err, s.out.String())
	require.Equal(t, map[string]any{"model": "x-ai/grok-imagine-video-1.5", "prompt": "waves", "audio": true}, s.b.submits[0])
}

// Q18: with no -m, exactly one listed video model is used; none or several refuse and say so.
func TestVideoDefaultModel(t *testing.T) {
	s := newVideoCLIState(t)
	defer s.b.srv.Close()
	s.b.videoModels = []string{"acme/a", "acme/b"}
	s.run(`roger video "waves"`)
	require.Equal(t, 1, s.exit())
	require.Empty(t, s.b.submits)
	require.Contains(t, s.out.String(), "acme/a, acme/b")
	require.Contains(t, s.out.String(), "-m")

	s.b.videoModels = nil
	s.run(`roger video "waves"`)
	require.Equal(t, 1, s.exit())
	require.Empty(t, s.b.submits)
	require.Contains(t, s.out.String(), "no station can make video right now")
}

// --detach submits and prints the id without waiting.
func TestVideoDetachFlag(t *testing.T) {
	s := newVideoCLIState(t)
	defer s.b.srv.Close()
	s.run(`roger video "waves" --detach`)
	require.NoError(t, s.err)
	require.Contains(t, s.out.String(), "roger media get "+s.lastJob)
	require.Empty(t, s.b.statusAt)
}

// The video refusal codes read plainly (V2), and a broker without video says so.
func TestVideoRefusalWords(t *testing.T) {
	o := mediaOpts{model: "acme/v", resolution: "1080p", aspect: "1:1", audio: "true"}
	for code, want := range map[string]string{
		"no_station_resolution": "no station makes 1080p video of acme/v right now",
		"no_station_audio":      "no station makes acme/v video with sound right now",
		"no_station_aspect":     "no station makes 1:1 video of acme/v right now",
		"seconds_too_long":      "no station makes acme/v clips that long",
		"invalid_aspect":        "--aspect must be 16:9, 9:16 or 1:1",
		"only_blocked":          "only stations you blocked serve this model right now",
	} {
		words := mediaIO{}.videoRefusalWords(&client.MediaError{Status: 503, Code: code, Message: "x"}, o)
		require.Contains(t, words, want, code)
	}
	o.audio = "false"
	require.Contains(t, mediaIO{}.videoRefusalWords(&client.MediaError{Status: 503, Code: "no_station_audio"}, o), "silent acme/v video")
	require.Contains(t, mediaIO{}.videoRefusalWords(&client.MediaError{Status: 404}, o), "video generation is not available on this broker")
	require.Contains(t, mediaIO{}.videoRefusalWords(&client.MediaError{Status: 402, Message: "this job holds 0.7 credits, above max_price 0.5"}, o), "this would hold $0.70, above the $0.50 limit")
	require.Contains(t, mediaIO{}.videoRefusalWords(&client.MediaError{Status: 503, Message: "no video station on air for acme/v"}, o), "that model does not make video")

	// end to end: a broker with no video route
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	s := newVideoCLIState(t)
	defer s.b.srv.Close()
	m := s.mio()
	m.mc.Broker = srv.URL
	s.err = cmdVideo(config{Broker: srv.URL}, []string{"waves", "-m", "acme/v"}, m)
	require.Equal(t, 1, exitCode(s.err))
	require.Contains(t, s.out.String(), "video generation is not available on this broker")
}

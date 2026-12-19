package main

// media_fixb_cmd_test.go: the CLI items of the fix list of 2026-12-13 (features/media/cli_media.feature
// C1, C3, C7, C9): `roger media cancel --json`, a wait that rides out network blips until the job's
// own deadline, `--kind images|videos`, and `roger image` with no -m.

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func addFakeJob(b *fakeMediaBroker, prefix, status string) *fakeMediaJob {
	b.mu.Lock()
	defer b.mu.Unlock()
	j := &fakeMediaJob{owner: "me"}
	j.ID, j.Status, j.Model = fakeID(prefix), status, "qwen/qwen-image-3"
	b.jobs[j.ID] = j
	b.order = append(b.order, j.ID)
	return j
}

func oneJSON(t *testing.T, s string) map[string]any {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(s), "\n")
	require.Len(t, lines, 1, "one JSON object on stdout: %q", s)
	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(lines[0]), &got), s)
	return got
}

func TestMediaCancelJSON(t *testing.T) {
	clock := time.Now()
	b := newFakeMediaBroker(func() time.Time { return clock })
	defer b.srv.Close()
	cfg := config{Broker: b.srv.URL}
	for _, prefix := range []string{"img_", "vid_"} {
		j := addFakeJob(b, prefix, "queued")
		mio := fakeClockIO(t, b, &clock, nil)
		require.NoError(t, cmdMedia(cfg, []string{"cancel", j.ID, "--json"}, mio))
		got := oneJSON(t, mio.out.(*strings.Builder).String())
		require.Equal(t, j.ID, got["id"])
		require.Equal(t, "cancelled", got["status"])
		require.Equal(t, true, got["refunded"])

		mio = fakeClockIO(t, b, &clock, nil)
		require.NoError(t, cmdMedia(cfg, []string{"cancel", j.ID, "--json"}, mio))
		got = oneJSON(t, mio.out.(*strings.Builder).String())
		require.Equal(t, "cancelled", got["status"])
		require.Equal(t, true, got["already"])

		r := addFakeJob(b, prefix, "running")
		mio = fakeClockIO(t, b, &clock, nil)
		require.Error(t, cmdMedia(cfg, []string{"cancel", r.ID, "--json"}, mio))
		got = oneJSON(t, mio.out.(*strings.Builder).String())
		require.Contains(t, got, "error")
	}
}

func TestMediaWaitRidesOutNetworkBlips(t *testing.T) {
	for _, kind := range []string{"image", "video"} {
		t.Run(kind, func(t *testing.T) {
			t.Chdir(t.TempDir())
			clock := time.Now()
			b := newFakeMediaBroker(func() time.Time { return clock })
			defer b.srv.Close()
			b.takes = 2 * time.Minute
			b.statusDrop, b.status502 = 2, 2
			mio := fakeClockIO(t, b, &clock, nil)
			var err error
			if kind == "image" {
				err = cmdImage(config{Broker: b.srv.URL}, []string{"a fox", "-o", "out.png"}, mio)
			} else {
				err = cmdVideo(config{Broker: b.srv.URL}, []string{"waves", "-o", "out.mp4"}, mio)
			}
			require.NoError(t, err, mio.out.(*strings.Builder).String())
			_, statErr := os.Stat("out." + map[string]string{"image": "png", "video": "mp4"}[kind])
			require.NoError(t, statErr)
		})
	}
}

func TestMediaWaitGivesUpAtTheJobDeadline(t *testing.T) {
	cases := map[string]time.Duration{"img_": 7 * time.Minute, "vid_": 20 * time.Minute}
	for prefix, deadline := range cases {
		clock := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
		start := clock
		b := newFakeMediaBroker(func() time.Time { return clock })
		j := addFakeJob(b, prefix, "queued")
		b.statusDrop = 1 << 30
		mio := fakeClockIO(t, b, &clock, nil)
		_, err := mio.wait(mediaOpts{}, j.MediaJob)
		b.srv.Close()
		require.Error(t, err, prefix)
		waited := clock.Sub(start)
		require.GreaterOrEqual(t, waited, deadline, "%s gave up after %s", prefix, waited)
		require.Less(t, waited, deadline+3*time.Minute, "%s kept trying past its deadline: %s", prefix, waited)
	}
	// A refusal that is not transient still ends the wait at once.
	clock := time.Now()
	b := newFakeMediaBroker(func() time.Time { return clock })
	defer b.srv.Close()
	j := addFakeJob(b, "img_", "queued")
	j.owner = "someone else" // the fake answers 404
	start := clock
	_, err := fakeClockIO(t, b, &clock, nil).wait(mediaOpts{}, j.MediaJob)
	require.Error(t, err)
	require.Equal(t, start, clock)
}

func TestSearchKindImagesAndVideos(t *testing.T) {
	clock := time.Now()
	b := newFakeMediaBroker(func() time.Time { return clock })
	defer b.srv.Close()
	out, err := captureCtxStdout(func() error { return cmdMarketList("search", b.srv.URL, []string{"--kind", "images"}) })
	require.NoError(t, err)
	require.Contains(t, out, "IMAGE")
	require.Contains(t, out, "qwen/qwen-image-3")
	out, err = captureCtxStdout(func() error { return cmdMarketList("search", b.srv.URL, []string{"--kind=videos"}) })
	require.NoError(t, err)
	require.Contains(t, out, "VIDEO")
	require.Contains(t, out, "x-ai/grok-imagine-video-1.5")
	err = cmdMarketList("search", b.srv.URL, []string{"--kind", "pictures"})
	require.ErrorContains(t, err, "images")
	require.ErrorContains(t, err, "videos")
}

func TestImageWithoutModelUsesTheOnlyImageModel(t *testing.T) {
	t.Chdir(t.TempDir())
	clock := time.Now()
	b := newFakeMediaBroker(func() time.Time { return clock })
	defer b.srv.Close()
	cfg := config{Broker: b.srv.URL}
	mio := fakeClockIO(t, b, &clock, nil)
	require.NoError(t, cmdImage(cfg, []string{"a fox", "-o", "one.png"}, mio))
	require.Equal(t, "qwen/qwen-image-3", b.submits[0]["model"])

	b.imageModels = []string{"acme/one", "acme/two"}
	mio = fakeClockIO(t, b, &clock, nil)
	err := cmdImage(cfg, []string{"a fox", "-o", "two.png"}, mio)
	require.Error(t, err)
	out := mio.out.(*strings.Builder).String()
	require.Contains(t, out, "acme/one")
	require.Contains(t, out, "acme/two")
	require.Contains(t, out, "-m")
	require.Len(t, b.submits, 1, "nothing is submitted when the model is not clear")

	b.imageModels = []string{}
	mio = fakeClockIO(t, b, &clock, nil)
	require.Error(t, cmdImage(cfg, []string{"a fox", "-o", "three.png"}, mio))
	require.Contains(t, mio.out.(*strings.Builder).String(), "no station can make images right now")
	require.Len(t, b.submits, 1)
	_ = http.StatusOK
}

package main

// media_review2b_cmd_test.go: the second review's CLI findings (docs/media-api.md, "Second
// review fixes B (2026-12-13)", SB9): downloads checked against their sha256, models off air
// never picked, a 429 that respects the job's deadline, the same words for an unreadable listing,
// usage errors as JSON, and no more than 2 retries of a whole download.

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func runMedia(t *testing.T, kind string, b *fakeMediaBroker, clock *time.Time, args ...string) (string, error) {
	t.Helper()
	mio := fakeClockIO(t, b, clock, nil)
	var err error
	switch kind {
	case "image":
		err = cmdImage(config{Broker: b.srv.URL}, args, mio)
	case "video":
		err = cmdVideo(config{Broker: b.srv.URL}, args, mio)
	default:
		err = cmdMedia(config{Broker: b.srv.URL}, args, mio)
	}
	return mio.out.(*strings.Builder).String(), err
}

func TestMediaDownloadChecksSHA256(t *testing.T) {
	for _, kind := range []string{"image", "video"} {
		for name, set := range map[string]func(*fakeMediaBroker){
			"bytes that are not the file":  func(b *fakeMediaBroker) { b.corrupt = 100 },
			"a header naming another hash": func(b *fakeMediaBroker) { b.badHeader = true },
		} {
			t.Run(kind+" "+name, func(t *testing.T) {
				t.Chdir(t.TempDir())
				clock := time.Now()
				b := newFakeMediaBroker(func() time.Time { return clock })
				defer b.srv.Close()
				set(b)
				out, err := runMedia(t, kind, b, &clock, "a fox", "-o", "out.bin")
				require.Error(t, err, out)
				require.Contains(t, out, "sha256")
				_, serr := os.Stat("out.bin")
				require.True(t, os.IsNotExist(serr), "a file that does not match is not kept")
				left, _ := os.ReadDir(".")
				require.Empty(t, left, "no temp file is left behind")
			})
		}
	}
}

func TestMediaPickSkipsModelsOffAir(t *testing.T) {
	clock := time.Now()
	b := newFakeMediaBroker(func() time.Time { return clock })
	defer b.srv.Close()
	b.imageModels = []string{"acme/img-off", "acme/img-on"}
	b.videoModels = []string{"acme/vid-off", "acme/vid-on"}
	b.offline = map[string]bool{"acme/img-off": true, "acme/vid-off": true}
	require.Equal(t, []string{"acme/img-on"}, imageModelsOnAir(b.srv.URL))
	require.Equal(t, []string{"acme/vid-on"}, videoModelsOnAir(b.srv.URL))
}

func TestMedia429RespectsTheJobDeadline(t *testing.T) {
	for prefix, deadline := range map[string]time.Duration{"img_": 7 * time.Minute, "vid_": 20 * time.Minute} {
		clock := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
		start := clock
		b := newFakeMediaBroker(func() time.Time { return clock })
		j := addFakeJob(b, prefix, "queued")
		b.n429, b.retryAfter = 1<<30, "30"
		_, err := fakeClockIO(t, b, &clock, nil).wait(mediaOpts{}, j.MediaJob)
		b.srv.Close()
		require.Error(t, err, prefix)
		require.Less(t, clock.Sub(start), deadline+2*time.Minute, "%s waited on 429s past its deadline", prefix)
	}
}

func TestMediaUnreadableListingWords(t *testing.T) {
	for _, kind := range []string{"image", "video"} {
		t.Chdir(t.TempDir())
		clock := time.Now()
		b := newFakeMediaBroker(func() time.Time { return clock })
		b.discoverBad = true
		out, err := runMedia(t, kind, b, &clock, "a fox")
		b.srv.Close()
		require.Error(t, err)
		require.Contains(t, out, "could not reach the broker", kind)
	}
}

func TestMediaUsageErrorsAreJSON(t *testing.T) {
	clock := time.Now()
	b := newFakeMediaBroker(func() time.Time { return clock })
	defer b.srv.Close()
	for _, c := range []struct {
		kind string
		args []string
	}{
		{"image", []string{"--bogus", "--json", "a fox"}},
		{"image", []string{"a fox", "--json", "-n"}},
		{"video", []string{"--bogus", "--json", "waves"}},
		{"media", []string{"--json"}},
		{"media", []string{"status", "--json"}},
		{"media", []string{"get", "img_x", "--bogus", "--json"}},
	} {
		out, err := runMedia(t, c.kind, b, &clock, c.args...)
		require.Error(t, err, "%v", c.args)
		got := oneJSON(t, out)
		require.Contains(t, got, "error", "%v", c.args)
	}
}

func TestMediaDownloadRetriesAtMostTwice(t *testing.T) {
	t.Chdir(t.TempDir())
	clock := time.Now()
	b := newFakeMediaBroker(func() time.Time { return clock })
	defer b.srv.Close()
	b.breaks = 100
	out, err := runMedia(t, "image", b, &clock, "a fox", "-o", "out.png")
	require.Error(t, err, out)
	b.mu.Lock()
	defer b.mu.Unlock()
	require.Equal(t, 3, b.contents, "one full fetch and 2 retries, never all 5 of the file's fetches")
}

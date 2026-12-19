package main

import (
	"bufio"
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"rogerai.fm/roger/v7/internal/client"
)

// TestParseMembers is the image and refusal rows of node_share.feature's "--media accepts only
// known members, each at most once" (its video rows wait for the video slice).
func TestParseMembers(t *testing.T) {
	for v, want := range map[string]string{
		"image": "image", "image,video": "image,video", "video,image": "image,video",
		"text,image": "text,image", "text,image,video": "text,image,video", "none": "none",
	} {
		got, err := parseMembers(v)
		require.NoError(t, err, v)
		require.Equal(t, want, strings.Join(got, ","))
	}
	for v, says := range map[string]string{
		"Image": `"Image"`, "images": `"images"`, "image,image": "image is listed twice",
		"text": "--media text alone is a plain share, drop --media", "audio": `"audio"`,
		"image,none": "none cannot be combined", "": "--media needs a value", "image, video": `" video"`,
	} {
		_, err := parseMembers(v)
		require.ErrorContains(t, err, strings.TrimPrefix(says, ""), v)
	}
}

func TestShareMediaHelpers(t *testing.T) {
	require.Equal(t, "", joinNames(nil))
	require.Equal(t, "a", joinNames([]string{"a"}))
	require.Equal(t, "a, b and c", joinNames([]string{"a", "b", "c"}))
	require.Equal(t, []string{"--a"}, dashed([]string{"a"}))
	for v, want := range map[float64]string{0.5: "0.50", 3: "3.00", 0.007: "0.007", 0.06: "0.06"} {
		require.Equal(t, want, money(v))
	}
	require.Equal(t, "0 (free)", costLine(0))
	for _, bad := range []string{"0", "-1GiB", "lots", "1TiB", "xGiB", "NaNGiB"} {
		_, err := parseDiskCap(bad)
		require.Error(t, err, bad)
	}
	n, err := parseDiskCap("512MiB")
	require.NoError(t, err)
	require.Equal(t, int64(512<<20), n)
	_, err = checkSizes("4096x4104")
	require.ErrorContains(t, err, "256 to 4096")
	require.Equal(t, "generated images and video", mediaNoun(MediaDecl{Members: []string{"image", "video"}}))
	require.Equal(t, "generated video", mediaNoun(MediaDecl{Members: []string{"video"}}))
	m := splitMediaArgs([]string{"--model=x", "--media=image", "--audio=false", "--yes=true", "--upstream", "u"})
	require.Equal(t, "x", m.model)
	require.Equal(t, "false", m.set["audio"])
	require.True(t, m.yes)
	v, ok := restValue([]string{"--upstream=u"}, "upstream")
	require.True(t, ok)
	require.Equal(t, "u", v)
	_, ok = restValue([]string{"--upstream"}, "upstream")
	require.True(t, ok)
	require.Equal(t, []string{"a"}, dropRest([]string{"a", "--x=1"}, "x", true))
	require.Equal(t, "b", firstNonEmpty(" ", "b"))
	require.ErrorContains(t, checkMediaUpstream(MediaDecl{Members: []string{"video"}}), "a video station needs")
}

func TestShareMediaRefusalsBeforeLogin(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	mio := mediaShareIO{in: bufio.NewReader(strings.NewReader("")), out: &strings.Builder{}}
	err := shareMedia(config{}, []string{"m", "--daily-budget", "5"}, mio)
	require.ErrorContains(t, err, "--daily-budget is a media setting")
	writeAuth(t)
	err = shareMedia(config{}, []string{"--media", "image"}, mio)
	require.ErrorContains(t, err, "name the model")
	err = shareMedia(config{}, []string{"m", "--media", "image", "--sizes", "1024x1024", "--price-per-mp", "0.01",
		"--min-per-image", "0.01", "--upstream", "https://u/i", "--upstream-key", "short", "--yes"}, mio)
	require.Error(t, err)
}

// fakeClockIO is a mediaIO on a fake clock against a fake broker, for the unit tests below.
func fakeClockIO(t *testing.T, b *fakeMediaBroker, clock *time.Time, interrupt context.Context) mediaIO {
	t.Helper()
	return mediaIO{
		out: &strings.Builder{}, in: bufio.NewReader(strings.NewReader("")),
		now: func() time.Time { return *clock },
		sleep: func(ctx context.Context, d time.Duration) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			*clock = clock.Add(d)
			return nil
		},
		interrupted: interrupt,
		mc:          client.MediaClient{Broker: b.srv.URL, Sign: func(*http.Request, []byte) {}},
		newKey:      newIdempotencyKey,
	}
}

// TestImageCtrlCWhileWaiting is cli_media.feature's "Ctrl-C while waiting prints how to come
// back", on roger image: the job keeps running, the way back is printed, exit 130, no cancel.
func TestImageCtrlCWhileWaiting(t *testing.T) {
	t.Chdir(t.TempDir())
	clock := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	b := newFakeMediaBroker(func() time.Time { return clock })
	defer b.srv.Close()
	b.takes = time.Hour
	ctx, press := context.WithCancel(context.Background())
	mio := fakeClockIO(t, b, &clock, ctx)
	inner := mio.sleep
	mio.sleep = func(c context.Context, d time.Duration) error {
		press()
		return inner(c, d)
	}
	err := cmdImage(config{Broker: b.srv.URL}, []string{"a fox"}, mio)
	var d *mediaDetached
	require.True(t, errors.As(err, &d))
	require.Equal(t, 130, exitCode(err))
	require.Contains(t, mio.out.(*strings.Builder).String(), "roger media get "+b.order[0])
	require.Equal(t, "queued", firstStatus(b))
	require.NotContains(t, d.Error(), "cancel")
	// --json prints the detached job as one object.
	b2 := newFakeMediaBroker(func() time.Time { return clock })
	defer b2.srv.Close()
	b2.takes = time.Hour
	ctx2, press2 := context.WithCancel(context.Background())
	mio2 := fakeClockIO(t, b2, &clock, ctx2)
	inner2 := mio2.sleep
	mio2.sleep = func(c context.Context, d time.Duration) error { press2(); return inner2(c, d) }
	err = cmdImage(config{Broker: b2.srv.URL}, []string{"a fox", "--json"}, mio2)
	require.Equal(t, 130, exitCode(err))
	require.Contains(t, mio2.out.(*strings.Builder).String(), `"status":"detached"`)
}

func firstStatus(b *fakeMediaBroker) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, j := range b.jobs {
		if j.Status == "cancelled" {
			return "cancelled"
		}
	}
	return "queued"
}

func TestMediaCommandEdges(t *testing.T) {
	t.Chdir(t.TempDir())
	clock := time.Now()
	b := newFakeMediaBroker(func() time.Time { return clock })
	defer b.srv.Close()
	mio := fakeClockIO(t, b, &clock, nil)
	require.ErrorContains(t, cmdMedia(config{}, []string{"nope"}, mio), "usage")
	require.Error(t, cmdMedia(config{}, []string{"get", "img_" + strings.Repeat("a", 32), "--bogus"}, mio))
	require.Error(t, cmdMedia(config{}, []string{"get", "img_" + strings.Repeat("a", 32), "-o", "missing/"}, mio))
	require.NoError(t, cmdImage(config{}, []string{"--help"}, mio))
	require.Error(t, cmdImage(config{}, []string{"a", "b"}, mio))
	require.Error(t, cmdImage(config{}, []string{"-n", "1", "a", "b"}, mio))
	require.Error(t, cmdImage(config{}, []string{"a", "--size", "x1024"}, mio))
	// An unreachable broker reads plainly.
	bad := mio
	bad.mc = client.MediaClient{Broker: "http://127.0.0.1:1", Sign: func(*http.Request, []byte) {}}
	err := cmdImage(config{}, []string{"a fox"}, bad)
	require.ErrorContains(t, err, "could not reach the broker")
	require.Equal(t, "the job failed; you were refunded", reasonWords(client.MediaJob{Status: "failed"}))
	require.Equal(t, ".mp4", extFor("video/mp4"))
	require.Equal(t, ".bin", extFor("text/plain"))
	require.Equal(t, "name-2.png", numbered("name.png", 1, 3))
	require.True(t, isDir("."))
	require.Contains(t, (&mediaDetached{}).Error(), "may have been created")
	require.NoError(t, sleepCtx(context.Background(), 0))
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.Error(t, sleepCtx(cctx, time.Hour))
	require.Len(t, newIdempotencyKey(), 32)
	io := defaultMediaIO(config{Broker: "x"}, context.Background())
	require.NotNil(t, io.mc)
	require.NotNil(t, defaultMediaShareIO().in)
	_ = os.Getenv
}

func TestRefusalWordsFamilies(t *testing.T) {
	mio := mediaIO{}
	for status, want := range map[int]string{400: "malformed", 404: "does not exist", 418: "(418)"} {
		got := mio.refusalWords(config{}, &client.MediaError{Status: status}, mediaOpts{})
		require.Contains(t, got, want)
	}
	for msg, want := range map[string]string{"image generation is paused": "image generation is paused right now",
		"video generation is paused": "video generation is paused right now", "media is paused for this model": "this model's media is paused"} {
		require.Contains(t, mio.refusalWords(config{}, &client.MediaError{Status: 503, Message: msg}, mediaOpts{}), want)
	}
	require.Contains(t, (&client.MediaError{Status: 402, Message: "x"}).Error(), "402")
}

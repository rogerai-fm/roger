package main

// media_review4_cmd_test.go: regressions for the fresh review of media slice 4 (f28b504d7), CLI
// side. Each test reproduces the reviewer's probe.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"rogerai.fm/roger/v7/internal/agent"
	"rogerai.fm/roger/v7/internal/client"
	"rogerai.fm/roger/v7/internal/protocol"
)

const longTestKey = "sk-or-v1-0123456789abcdef0123456789abcdef"

// curatedShare runs a curated image share with the agent seams stubbed and returns the media
// config it would have started.
func curatedShare(t *testing.T, extra string) (agent.Config, error) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	writeAuth(t)
	var got agent.Config
	origStart, origBlock := agentStart, shareBlock
	agentStart = func(c agent.Config) (*agent.Session, error) { got = c; return &agent.Session{}, nil }
	shareBlock = func() {}
	t.Cleanup(func() { agentStart, shareBlock = origStart, origBlock })
	args := strings.Fields("qwen/qwen-image-3 --media image --sizes 1024x1024 --price-per-mp 0.01 --min-per-image 0.04 " +
		"--upstream https://openrouter.ai/api/v1/images --upstream-key " + longTestKey + " --curated openrouter --daily-budget 0.01 --yes " + extra)
	err := shareMedia(config{Broker: "https://b"}, args, mediaShareIO{in: bufio.NewReader(strings.NewReader("")), out: io.Discard})
	return got, err
}

// Finding 2: a curated media share declares the upstream list and floor it pays, sends them in
// its offer, and the station's budget counts them.
func TestCuratedMediaShareDeclaresTheUpstreamCost(t *testing.T) {
	cfg, err := curatedShare(t, "--upstream-price-per-mp 0.007 --upstream-min-per-image 0.03")
	require.NoError(t, err)
	require.InDelta(t, 7000, cfg.UpstreamPriceOut, 1e-9)
	require.InDelta(t, 0.03, cfg.UpstreamMinPerImage, 1e-12)
	require.True(t, cfg.Curated)
}

// Finding 2: a curated media share without the upstream pair, or with the token lists instead,
// is refused naming the flag (curated_media.feature S2).
func TestCuratedMediaShareNeedsTheUpstreamPair(t *testing.T) {
	_, err := curatedShare(t, "--upstream-price-per-mp 0.007")
	require.ErrorContains(t, err, "--upstream-min-per-image")
	_, err = curatedShare(t, "--upstream-min-per-image 0.03")
	require.ErrorContains(t, err, "--upstream-price-per-mp")
	_, err = curatedShare(t, "--upstream-price-in 1 --upstream-price-out 5")
	require.ErrorContains(t, err, "a media share needs the media list and floor")
	_, err = curatedShare(t, "--upstream-price-per-mp 0.007 --upstream-min-per-image 0.03 --upstream-min-per-clip 0.5")
	require.ErrorContains(t, err, "--upstream-min-per-clip is a video setting")
}

// Finding 5: a job id the broker returns that is not a media job id, or not the one asked for,
// is refused before any file name is built from it.
func TestImageRefusesAForeignJobID(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "w", "x")
	require.NoError(t, os.MkdirAll(filepath.Join(work, "a", "b"), 0o755))
	t.Chdir(work)
	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{1}, 64)...)
	bad := "img_x/../../../escaped"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost:
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": bad, "status": "queued"})
		case strings.Contains(r.URL.Path, "/content"):
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(png)
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"id": bad, "status": "ready",
				"files": []map[string]any{{"index": 0, "media_type": "image/png", "bytes": len(png)}}})
		}
	}))
	defer srv.Close()
	clock := time.Now()
	mio := fakeClockIO(t, &fakeMediaBroker{srv: srv}, &clock, nil)
	err := cmdImage(config{Broker: srv.URL}, []string{"a fox", "-o", "a/b/"}, mio)
	require.Error(t, err)
	_, statErr := os.Stat(filepath.Join(root, "w", "escaped-1.png"))
	require.True(t, os.IsNotExist(statErr), "a file was written outside the output directory")
	// The client refuses a status for another id too.
	mc := client.MediaClient{Broker: srv.URL, Sign: func(*http.Request, []byte) {}}
	_, err = mc.Status(context.Background(), "img_"+strings.Repeat("a", 32), 0)
	require.Error(t, err)
}

// Finding 6: more files than were asked for is an error, and nothing is written.
func TestImageRefusesMoreFilesThanAsked(t *testing.T) {
	t.Chdir(t.TempDir())
	clock := time.Now()
	b := newFakeMediaBroker(func() time.Time { return clock })
	defer b.srv.Close()
	mio := fakeClockIO(t, b, &clock, nil)
	b.extraFiles = 1
	err := cmdImage(config{Broker: b.srv.URL}, []string{"a fox", "-o", "out.png"}, mio)
	require.ErrorContains(t, err, "more files than")
	entries, _ := os.ReadDir(".")
	require.Empty(t, entries)
}

// Finding 6: a download larger than the spec's cap for its kind is refused.
func TestImageDownloadIsCapped(t *testing.T) {
	t.Chdir(t.TempDir())
	clock := time.Now()
	b := newFakeMediaBroker(func() time.Time { return clock })
	defer b.srv.Close()
	b.bigFile = protocol.MaxImageFileBytes + 1
	mio := fakeClockIO(t, b, &clock, nil)
	err := cmdImage(config{Broker: b.srv.URL}, []string{"a fox", "-o", "out.png"}, mio)
	require.ErrorContains(t, err, "larger than")
	_, statErr := os.Stat("out.png")
	require.True(t, os.IsNotExist(statErr))
}

// Finding 7: Ctrl-C at the overwrite prompt exits 130 without submitting.
func TestCtrlCAtTheOverwritePrompt(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.WriteFile("out.png", []byte("old"), 0o644))
	clock := time.Now()
	b := newFakeMediaBroker(func() time.Time { return clock })
	defer b.srv.Close()
	ctx, press := context.WithCancel(context.Background())
	mio := fakeClockIO(t, b, &clock, ctx)
	pr, pw := io.Pipe() // the person never answers
	defer pw.Close()
	mio.in = bufio.NewReader(pr)
	mio.interactive = true
	time.AfterFunc(50*time.Millisecond, press)
	done := make(chan error, 1)
	go func() { done <- cmdImage(config{Broker: b.srv.URL}, []string{"a fox", "-o", "out.png"}, mio) }()
	select {
	case err := <-done:
		require.Equal(t, 130, exitCode(err))
		require.Empty(t, b.submits)
	case <-time.After(5 * time.Second):
		t.Fatal("Ctrl-C at the overwrite prompt did nothing")
	}
}

// Finding 7: Ctrl-C during the first status read of roger media status ends at once.
func TestCtrlCDuringMediaStatus(t *testing.T) {
	hang := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-hang:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(hang)
	clock := time.Now()
	ctx, press := context.WithCancel(context.Background())
	mio := fakeClockIO(t, &fakeMediaBroker{srv: srv}, &clock, ctx)
	time.AfterFunc(50*time.Millisecond, press)
	done := make(chan error, 1)
	go func() {
		done <- cmdMedia(config{}, []string{"status", "img_" + strings.Repeat("a", 32)}, mio)
	}()
	select {
	case err := <-done:
		require.Equal(t, 130, exitCode(err))
	case <-time.After(5 * time.Second):
		t.Fatal("Ctrl-C during the status read did nothing")
	}
}

// Finding 7: the media HTTP clients have timeouts.
func TestMediaHTTPClientsHaveTimeouts(t *testing.T) {
	tr, ok := client.MediaHTTPClient().Transport.(*http.Transport)
	require.True(t, ok)
	require.Positive(t, tr.ResponseHeaderTimeout)
	require.Positive(t, tr.TLSHandshakeTimeout)
	require.Positive(t, mediaDiscoverClient.Timeout)
}

// Finding 8: an error the command already printed is not printed again by main.
func TestMediaErrorsPrintOnce(t *testing.T) {
	var out bytes.Buffer
	mio := mediaIO{out: &out}
	err := mio.fail(mediaOpts{json: true}, "bad_argument", "nope")
	var stderr bytes.Buffer
	printCommandError(&stderr, err)
	require.Empty(t, stderr.String(), "a reported error was printed twice")
	require.Equal(t, 1, exitCode(err))
	var obj map[string]any
	require.NoError(t, json.Unmarshal(out.Bytes(), &obj), "--json prints only JSON on stdout")
	printCommandError(&stderr, &mediaDetached{id: "img_" + strings.Repeat("a", 32)})
	require.Empty(t, stderr.String(), "a detach was printed twice")
	printCommandError(&stderr, errors.New("plain"))
	require.Equal(t, "error: plain\n", stderr.String())
}

// RR9 (re-review 2026-12-13): the submit resends only a blip. A name that does not resolve and a
// certificate that does not verify are sent once; a dropped connection is resent with the same key.
func TestMediaSubmitResendsOnlyBlips(t *testing.T) {
	wrap := func(err error) error { return &url.Error{Op: "Post", URL: "https://broker", Err: err} }
	for name, c := range map[string]struct {
		err   error
		sends int
	}{
		"no such host":     {&net.DNSError{Err: "no such host", Name: "broker", IsNotFound: true}, 1},
		"an unknown CA":    {x509.UnknownAuthorityError{}, 1},
		"a wrong hostname": {x509.HostnameError{Host: "broker"}, 1},
		"a DNS timeout":    {&net.DNSError{Err: "i/o timeout", Name: "broker", IsTimeout: true}, 3},
		"a refused dial":   {&net.OpError{Op: "dial", Err: errors.New("connection refused")}, 3},
	} {
		var keys []string
		mio := mediaIO{newKey: newIdempotencyKey}
		_, err := mio.submit(func(_ contextT, key string) (client.MediaJob, error) {
			keys = append(keys, key)
			return client.MediaJob{}, wrap(c.err)
		})
		require.Error(t, err, name)
		require.Len(t, keys, c.sends, name)
		for _, k := range keys {
			require.Equal(t, keys[0], k, "%s: one Idempotency-Key", name)
		}
	}
}

// RR10 (re-review 2026-12-13): a 429 with a long Retry-After sleeps no further than the job's
// deadline. The clock is fake, so a sleep past it shows as the clock jumping, never a hang.
func TestMedia429SleepStopsAtTheDeadline(t *testing.T) {
	t.Chdir(t.TempDir())
	start := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	clock := start
	b := newFakeMediaBroker(func() time.Time { return clock })
	defer b.srv.Close()
	b.takes = time.Hour
	b.n429, b.retryAfter = 1000, "3600"
	mio := fakeClockIO(t, b, &clock, nil)
	var sleeps []time.Duration
	inner := mio.sleep
	mio.sleep = func(ctx context.Context, d time.Duration) error {
		sleeps = append(sleeps, d)
		return inner(ctx, d)
	}
	err := cmdImage(config{Broker: b.srv.URL}, []string{"a fox", "-o", "out.png"}, mio)
	require.Error(t, err)
	deadline := start.Add(2*time.Minute + 5*time.Minute + mediaWaitGrace)
	require.False(t, clock.After(deadline), "slept to %s, past the deadline %s (sleeps %v)", clock, deadline, sleeps)
	require.NotEmpty(t, sleeps)
}

// RR11 (re-review 2026-12-13): the status hash alone catches a bad file when the header is
// missing, and a file with no hash anywhere is not kept.
func TestMediaDownloadHashes(t *testing.T) {
	run := func(t *testing.T, setup func(b *fakeMediaBroker)) error {
		t.Chdir(t.TempDir())
		clock := time.Now()
		b := newFakeMediaBroker(func() time.Time { return clock })
		defer b.srv.Close()
		setup(b)
		mio := fakeClockIO(t, b, &clock, nil)
		err := cmdImage(config{Broker: b.srv.URL}, []string{"a fox", "-o", "out.png"}, mio)
		entries, _ := os.ReadDir(".")
		require.Empty(t, entries, "nothing is kept, not even the temp file")
		return err
	}
	t.Run("only the status hash", func(t *testing.T) {
		err := run(t, func(b *fakeMediaBroker) { b.noHeader, b.corrupt = true, 5 })
		require.ErrorContains(t, err, "does not match its sha256")
	})
	t.Run("no hash anywhere", func(t *testing.T) {
		err := run(t, func(b *fakeMediaBroker) { b.noHeader, b.noStatusSum = true, true })
		require.ErrorContains(t, err, "no sha256")
	})
}

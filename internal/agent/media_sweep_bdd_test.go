package agent

// media_sweep_bdd_test.go: the node_share.feature scenarios for the idle sweep (N7, D2, merge
// fix 3, 2026-12-12). A real Start against a stub broker, a media store on a hand-set clock and a
// sweep ticker ticked by hand: no real sleep, and each wait for the sweeper is bounded at 1 s.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/cucumber/godog"
	"rogerai.fm/roger/v7/internal/protocol"
)

type sweepRig struct {
	sess    *Session
	store   *MediaStore
	clock   atomic.Int64 // the store's now, unix nanoseconds
	tick    chan time.Time
	every   atomic.Int64  // the interval the sweep asked for
	ticking chan struct{} // closed once the sweep, past its first pass, waits for its interval
	stopped chan struct{}
	file    string
	t0      time.Time // when the file became ready (its mtime)
	restore func()
}

func (s *mediaNodeState) sweepStore() error {
	r := &sweepRig{tick: make(chan time.Time), ticking: make(chan struct{}), stopped: make(chan struct{})}
	s.sweep = r
	store, err := OpenMediaStore(filepath.Join(s.t.TempDir(), "media"), 1<<30)
	if err != nil {
		return err
	}
	r.clock.Store(time.Now().UnixNano())
	store.now = func() time.Time { return time.Unix(0, r.clock.Load()) }
	r.store = store
	job := newJobID()
	if _, _, err := store.Put(job, 0, bytes.NewReader(pngBytes(64))); err != nil {
		return err
	}
	r.file = filepath.Join(store.dir, job, "0")
	fi, err := os.Stat(r.file)
	if err != nil {
		return err
	}
	r.t0 = fi.ModTime()
	old := mediaSweepTicker
	mediaSweepTicker = func(d time.Duration) (<-chan time.Time, func()) {
		r.every.Store(int64(d))
		close(r.ticking)
		var once atomic.Bool
		return r.tick, func() {
			if once.CompareAndSwap(false, true) {
				close(r.stopped)
			}
		}
	}
	r.restore = func() { mediaSweepTicker = old }
	return nil
}

// goOnAir starts a real media share against a stub broker that registers it and hands out no job.
func (s *mediaNodeState) goOnAir() error {
	r := s.sweep
	tmp := s.t.TempDir()
	s.t.Setenv("XDG_CONFIG_HOME", tmp)
	s.t.Setenv("HOME", tmp)
	broker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if strings.HasPrefix(req.URL.Path, "/agent/poll") {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	}))
	s.t.Cleanup(broker.Close)
	min := 0.03
	sess, err := Start(Config{Broker: broker.URL, Upstream: "http://127.0.0.1:1/api/v1/images", NodeID: "n-sweep-media",
		Model: "m", Modality: protocol.ModalityImage, MediaSizes: []string{"1024x1024"}, MinPerImage: &min,
		PriceOut: 7000, Parallel: 1, Media: r.store})
	if err != nil {
		return err
	}
	r.sess = sess
	return nil
}

func (s *mediaNodeState) onAirWithFile() error {
	if err := s.sweepStore(); err != nil {
		return err
	}
	if err := s.goOnAir(); err != nil {
		return err
	}
	// The first pass ran at T (nothing to delete); from here only an interval sweeps.
	select {
	case <-s.sweep.ticking:
		return nil
	case <-time.After(time.Second):
		return fmt.Errorf("the share started no sweep")
	}
}

func (s *mediaNodeState) storeWithExpiredFile() error {
	if err := s.sweepStore(); err != nil {
		return err
	}
	s.sweep.clock.Store(s.sweep.t0.Add(25 * time.Hour).UnixNano())
	return nil
}

func (s *mediaNodeState) idlePast24h() error {
	r := s.sweep
	r.clock.Store(r.t0.Add(MediaRetention).UnixNano())
	if _, err := os.Stat(r.file); err != nil {
		return fmt.Errorf("the file went before any sweep ran at T + 24 hours: %v", err)
	}
	return nil
}

func (s *mediaNodeState) gone(within time.Duration) error {
	deadline := time.Now().Add(within)
	for {
		if _, err := os.Stat(s.sweep.file); os.IsNotExist(err) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the file is still in the media store")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (s *mediaNodeState) sweptWithin10Min() error {
	r := s.sweep
	if got := time.Duration(r.every.Load()); got != 10*time.Minute {
		return fmt.Errorf("the sweep runs every %v, want 10m", got)
	}
	select {
	case r.tick <- r.t0.Add(MediaRetention + 10*time.Minute):
	case <-time.After(time.Second):
		return fmt.Errorf("no sweep is waiting for its interval")
	}
	return s.gone(time.Second)
}

func (s *mediaNodeState) sweepStopsWithShare() error {
	s.sweep.sess.Stop()
	select {
	case <-s.sweep.stopped:
		return nil
	case <-time.After(time.Second):
		return fmt.Errorf("the sweep kept running after the share stopped")
	}
}

func (s *mediaNodeState) deletedAtOnce() error { return s.gone(time.Second) }

func (s *mediaNodeState) sweepTeardown() {
	if r := s.sweep; r != nil {
		if r.sess != nil {
			r.sess.Stop()
			select {
			case <-r.stopped:
			case <-time.After(time.Second):
			}
		}
		if r.restore != nil {
			r.restore()
		}
		s.sweep = nil
	}
}

func mediaSweepSteps(sc *godog.ScenarioContext, s *mediaNodeState) {
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		s.sweepTeardown()
		return ctx, nil
	})
	sc.Step(`^a media share on air whose media store holds a file that became ready at T$`, s.onAirWithFile)
	sc.Step(`^no job and no fetch arrives and the time passes T \+ 24 hours$`, s.idlePast24h)
	sc.Step(`^the node's own sweep deletes the file within 10 minutes$`, s.sweptWithin10Min)
	sc.Step(`^the sweep stops when the share stops$`, s.sweepStopsWithShare)
	sc.Step(`^a media store holding a file that became ready more than 24 hours ago$`, s.storeWithExpiredFile)
	sc.Step(`^the node's media share goes on air$`, s.goOnAir)
	sc.Step(`^the file is deleted before any job or sweep interval$`, s.deletedAtOnce)
}

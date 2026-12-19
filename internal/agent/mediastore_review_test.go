package agent

// mediastore_review_test.go: the slice 2 review's station-side findings. A slow Put must not
// block reads of other files, a symlink planted where a file belongs is never served, and the
// disk cap still holds when Puts overlap.

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// gatedReader yields data only after gate is closed.
type gatedReader struct {
	gate <-chan struct{}
	r    io.Reader
}

func (g *gatedReader) Read(p []byte) (int, error) {
	<-g.gate
	return g.r.Read(p)
}

func TestMediaStoreSlowPutDoesNotBlockOpen(t *testing.T) {
	s, err := OpenMediaStore(t.TempDir(), 1<<20)
	require.NoError(t, err)
	_, _, err = s.Put(testJob, 0, bytes.NewReader([]byte("ready file")))
	require.NoError(t, err)

	gate := make(chan struct{})
	putDone := make(chan error, 1)
	go func() {
		_, _, err := s.Put(testJob, 1, &gatedReader{gate: gate, r: bytes.NewReader([]byte("slow upstream"))})
		putDone <- err
	}()
	time.Sleep(50 * time.Millisecond) // the Put is now copying from a stalled upstream

	opened := make(chan error, 1)
	go func() {
		f, _, err := s.Open(testJob, 0)
		if f != nil {
			f.Close()
		}
		opened <- err
	}()
	select {
	case err := <-opened:
		require.NoError(t, err)
	case <-time.After(time.Second):
		close(gate)
		t.Fatal("Open of a stored file waited on another file's Put")
	}
	close(gate)
	require.NoError(t, <-putDone)
}

func TestMediaStoreRefusesSymlink(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenMediaStore(filepath.Join(dir, "media"), 1<<20)
	require.NoError(t, err)
	_, _, err = s.Put(testJob, 0, bytes.NewReader([]byte("real")))
	require.NoError(t, err)
	secret := filepath.Join(dir, "secret")
	require.NoError(t, os.WriteFile(secret, []byte("not media"), 0o600))
	p := filepath.Join(dir, "media", testJob, "0")
	require.NoError(t, os.Remove(p))
	require.NoError(t, os.Symlink(secret, p))
	f, _, err := s.Open(testJob, 0)
	if f != nil {
		f.Close()
	}
	require.True(t, errors.Is(err, ErrMediaGone), "a symlink in the store is never served: %v", err)
}

func TestMediaStoreCapHoldsWithOverlappingPuts(t *testing.T) {
	s, err := OpenMediaStore(t.TempDir(), 1000)
	require.NoError(t, err)
	gate := make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, 3)
	for i := range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, errs[i] = s.Put(testJob, i, &gatedReader{gate: gate, r: bytes.NewReader(bytes.Repeat([]byte("x"), 400))})
		}()
	}
	time.Sleep(50 * time.Millisecond)
	close(gate)
	wg.Wait()
	ok := 0
	for _, e := range errs {
		if e == nil {
			ok++
		} else {
			require.ErrorIs(t, e, ErrMediaFull)
		}
	}
	require.Equal(t, 2, ok, "three 400-byte files under a 1000-byte cap: two fit")
	var used int64
	_ = filepath.WalkDir(s.dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			fi, _ := d.Info()
			used += fi.Size()
		}
		return nil
	})
	require.LessOrEqual(t, used, int64(1000))
}

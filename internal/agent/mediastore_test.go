package agent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"rogerai.fm/roger/v7/internal/protocol"
)

const testJob = "img_0123456789abcdef0123456789abcdef"

func TestMediaStorePutOpenPermissions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "media")
	s, err := OpenMediaStore(dir, 1<<20)
	require.NoError(t, err)
	data := bytes.Repeat([]byte("png"), 1000)
	sha, n, err := s.Put(testJob, 0, bytes.NewReader(data))
	require.NoError(t, err)
	want := sha256.Sum256(data)
	require.Equal(t, hex.EncodeToString(want[:]), sha)
	require.Equal(t, int64(len(data)), n)

	fi, err := os.Stat(dir)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o700), fi.Mode().Perm(), "the media directory is the station's alone")
	fi, err = os.Stat(filepath.Join(dir, testJob, "0"))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), fi.Mode().Perm(), "each file is 0600")

	f, size, err := s.Open(testJob, 0)
	require.NoError(t, err)
	got, _ := io.ReadAll(f)
	f.Close()
	require.Equal(t, int64(len(data)), size)
	require.Equal(t, data, got)

	// nothing but the file itself is left behind (no temp parts)
	es, _ := os.ReadDir(filepath.Join(dir, testJob))
	require.Len(t, es, 1)
}

func TestMediaStoreRefusesBadNames(t *testing.T) {
	s, err := OpenMediaStore(t.TempDir(), 1<<20)
	require.NoError(t, err)
	for _, job := range []string{"../etc", "img_1", "IMG_0123456789abcdef0123456789abcdef", "img_0123456789abcdef0123456789abcdef/../x", ""} {
		_, _, err := s.Put(job, 0, strings.NewReader("x"))
		require.ErrorIs(t, err, ErrMediaName, job)
		_, _, err = s.Open(job, 0)
		require.ErrorIs(t, err, ErrMediaGone, job)
	}
	for _, i := range []int{-1, 1000} {
		_, _, err := s.Put(testJob, i, strings.NewReader("x"))
		require.ErrorIs(t, err, ErrMediaName)
	}
	_, err = OpenMediaStore(t.TempDir(), 0)
	require.Error(t, err)
}

func TestMediaStoreDiskCap(t *testing.T) {
	s, err := OpenMediaStore(t.TempDir(), 1000)
	require.NoError(t, err)
	_, _, err = s.Put(testJob, 0, bytes.NewReader(make([]byte, 600)))
	require.NoError(t, err)
	_, _, err = s.Put(testJob, 1, bytes.NewReader(make([]byte, 401)))
	require.ErrorIs(t, err, ErrMediaFull, "a file that would pass the cap is refused")
	_, _, err = s.Open(testJob, 1)
	require.ErrorIs(t, err, ErrMediaGone, "a refused file is not kept")
	_, _, err = s.Put(testJob, 1, bytes.NewReader(make([]byte, 400)))
	require.NoError(t, err, "a file that fits exactly is stored")
}

func TestMediaStoreRetention(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenMediaStore(dir, 1<<20)
	require.NoError(t, err)
	_, _, err = s.Put(testJob, 0, strings.NewReader("a"))
	require.NoError(t, err)
	_, _, err = s.Put(testJob, 1, strings.NewReader("b"))
	require.NoError(t, err)
	written := time.Now()

	s.now = func() time.Time { return written.Add(MediaRetention - time.Minute) }
	f, _, err := s.Open(testJob, 0)
	require.NoError(t, err, "23h59m after it was written the file is still here")
	f.Close()

	s.now = func() time.Time { return written.Add(MediaRetention + time.Second) }
	_, _, err = s.Open(testJob, 0)
	require.ErrorIs(t, err, ErrMediaGone, "at 24 hours the file is gone")
	_, err = os.Stat(filepath.Join(dir, testJob, "0"))
	require.True(t, os.IsNotExist(err), "and deleted from disk")

	require.Equal(t, 1, s.Sweep(), "the sweep deletes the other expired file")
	_, err = os.Stat(filepath.Join(dir, testJob))
	require.True(t, os.IsNotExist(err), "and the empty job directory")

	// an expired file frees its room for a new one
	s2, err := OpenMediaStore(t.TempDir(), 10)
	require.NoError(t, err)
	_, _, err = s2.Put(testJob, 0, bytes.NewReader(make([]byte, 10)))
	require.NoError(t, err)
	s2.now = func() time.Time { return time.Now().Add(MediaRetention + time.Second) }
	_, _, err = s2.Put(testJob, 1, bytes.NewReader(make([]byte, 10)))
	require.NoError(t, err)
}

// chunkLog is a broker stand-in for the chunk route: it records every POST and lets a test hold
// one open to prove the station never sends the next chunk before the last is answered.
type chunkLog struct {
	mu      sync.Mutex
	offsets []int64
	sizes   []int
	flags   []string
	auth    []string
	body    bytes.Buffer
	open    int
	maxOpen int
	status  int
}

func (c *chunkLog) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, protocol.MediaChunkPath, r.URL.Path)
		c.mu.Lock()
		c.open++
		c.maxOpen = max(c.maxOpen, c.open)
		c.mu.Unlock()
		b, _ := io.ReadAll(r.Body)
		time.Sleep(5 * time.Millisecond) // a slow caller: the answer comes late
		q := r.URL.Query()
		off, _ := strconv.ParseInt(q.Get("offset"), 10, 64)
		flag := ""
		if q.Get("last") == "1" {
			flag = "last"
		}
		if q.Get("gone") == "1" {
			flag = "gone"
		}
		c.mu.Lock()
		c.offsets = append(c.offsets, off)
		c.sizes = append(c.sizes, len(b))
		c.flags = append(c.flags, flag)
		c.auth = append(c.auth, r.Header.Get("Authorization")+" "+q.Get("node")+" "+q.Get("fetch"))
		c.body.Write(b)
		c.open--
		st := c.status
		c.mu.Unlock()
		if st == 0 {
			st = http.StatusOK
		}
		w.WriteHeader(st)
	})
}

func fetchJob(t *testing.T, f protocol.MediaFetch) protocol.Job {
	b, err := json.Marshal(f)
	require.NoError(t, err)
	return protocol.Job{ID: f.Fetch, Path: protocol.PathMediaFetch, Body: b}
}

func TestServeMediaFetchSendsOrderedChunks(t *testing.T) {
	s, err := OpenMediaStore(t.TempDir(), 64<<20)
	require.NoError(t, err)
	data := make([]byte, 20<<20)
	for i := range data {
		data[i] = byte(i * 7)
	}
	_, _, err = s.Put(testJob, 0, bytes.NewReader(data))
	require.NoError(t, err)
	log := &chunkLog{}
	srv := httptest.NewServer(log.handler(t))
	defer srv.Close()

	err = ServeMediaFetch(context.Background(), srv.Client(), srv.URL, "node-a", "tok", s,
		fetchJob(t, protocol.MediaFetch{Fetch: "mf_1", Job: testJob, Index: 0, Offset: 0, Length: int64(len(data))}))
	require.NoError(t, err)
	require.Equal(t, []int64{0, 8 << 20, 16 << 20}, log.offsets)
	require.Equal(t, []int{8 << 20, 8 << 20, 4 << 20}, log.sizes, "no chunk is larger than 8 MiB")
	require.Equal(t, []string{"", "", "last"}, log.flags)
	require.Equal(t, 1, log.maxOpen, "the next chunk waits for the broker's answer")
	require.Equal(t, data, log.body.Bytes())
	require.Equal(t, "Bearer tok node-a mf_1", log.auth[0])
}

func TestServeMediaFetchRangeAndEdges(t *testing.T) {
	s, err := OpenMediaStore(t.TempDir(), 1<<20)
	require.NoError(t, err)
	data := []byte("0123456789")
	_, _, err = s.Put(testJob, 0, bytes.NewReader(data))
	require.NoError(t, err)
	run := func(f protocol.MediaFetch) (*chunkLog, error) {
		log := &chunkLog{}
		srv := httptest.NewServer(log.handler(t))
		defer srv.Close()
		f.Fetch, f.Job = "mf_x", testJob
		return log, ServeMediaFetch(context.Background(), srv.Client(), srv.URL, "n", "t", s, fetchJob(t, f))
	}
	log, err := run(protocol.MediaFetch{Index: 0, Offset: 3, Length: 4})
	require.NoError(t, err)
	require.Equal(t, "3456", log.body.String(), "a range read sends just that range")
	require.Equal(t, []int64{3}, log.offsets)
	require.Equal(t, []string{"last"}, log.flags)

	log, err = run(protocol.MediaFetch{Index: 1, Length: 4})
	require.NoError(t, err)
	require.Equal(t, []string{"gone"}, log.flags, "a file the station does not have is reported gone")
	require.Equal(t, []int{0}, log.sizes)

	log, err = run(protocol.MediaFetch{Index: 0, Offset: 11, Length: 1})
	require.NoError(t, err)
	require.Equal(t, []string{"gone"}, log.flags, "an offset past the end is gone too")

	log, err = run(protocol.MediaFetch{Index: 0, Offset: 10, Length: 0})
	require.NoError(t, err)
	require.Equal(t, []string{"last"}, log.flags, "an empty range ends at once")

	// a refused chunk stops the station
	big := make([]byte, 9<<20)
	s2, _ := OpenMediaStore(t.TempDir(), 16<<20)
	_, _, _ = s2.Put(testJob, 0, bytes.NewReader(big))
	stop := &chunkLog{status: http.StatusConflict}
	srv := httptest.NewServer(stop.handler(t))
	defer srv.Close()
	err = ServeMediaFetch(context.Background(), srv.Client(), srv.URL, "n", "t", s2,
		fetchJob(t, protocol.MediaFetch{Fetch: "mf_y", Job: testJob, Length: int64(len(big))}))
	require.Error(t, err)
	require.Len(t, stop.offsets, 1, "no chunk follows a refusal")

	err = ServeMediaFetch(context.Background(), srv.Client(), srv.URL, "n", "t", s2, protocol.Job{Path: protocol.PathMediaFetch, Body: []byte("{")})
	require.Error(t, err)
	err = ServeMediaFetch(context.Background(), srv.Client(), "http://127.0.0.1:1", "n", "t", s2,
		fetchJob(t, protocol.MediaFetch{Fetch: "mf_z", Job: testJob, Length: 1}))
	require.Error(t, err, "an unreachable broker is an error")
}

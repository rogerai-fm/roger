package agent

// mediastore.go: where a station keeps the media files it generated (media slice 2,
// docs/media-api.md D2 and N, features/media/node_share.feature). Founder ruling 2026-12-09: the
// broker does not host media, the station does. Files live in one directory the station owns
// (0700), each file 0600, for 24 hours after they are written; a disk cap refuses a new file
// rather than letting generated media fill the disk. The broker asks for a file by job id and
// index; ServeMediaFetch (mediafetch.go) sends it back.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// MediaRetention is how long a station keeps a generated file (D2, SB11 2026-12-13): 24 hours
// and 10 minutes from the moment the station answers the job (MarkReady), so its copy outlives
// the broker's 24 hours from ready.
const MediaRetention = 24*time.Hour + 10*time.Minute

// MediaSweepEvery is how often a share with a media store sweeps it, idle or not (N7, D2).
const MediaSweepEvery = 10 * time.Minute

// mediaSweepTicker starts the sweep's interval clock. A var so a test can tick it by hand.
var mediaSweepTicker = func(d time.Duration) (<-chan time.Time, func()) {
	t := time.NewTicker(d)
	return t.C, t.Stop
}

var (
	// ErrMediaGone: the file is not here (never stored, expired, or deleted).
	ErrMediaGone = errors.New("media file gone")
	// ErrMediaFull: storing the file would pass the station's disk cap.
	ErrMediaFull = errors.New("media store full")
	// ErrMediaName: a job id or index that is not a media file name.
	ErrMediaName = errors.New("bad media file name")
)

var mediaJobRe = regexp.MustCompile(`^(img|vid)_[0-9a-f]{32}$`)

// MediaStore is a station's generated-file directory.
type MediaStore struct {
	dir      string
	capBytes int64
	now      func() time.Time
	mu       sync.Mutex
	// SB8 (2026-12-13): the disk space each running job holds against the cap, by job id.
	holds     map[string]int64
	heldTotal int64
}

// DiskHold is the worst-case space one job holds on the store's cap until it ends (SB8).
type DiskHold struct {
	s    *MediaStore
	job  string
	once sync.Once
}

// Hold reserves need bytes for job when the kept files plus every hold still fit the cap. The
// caller always Releases it. The job's own files count against its hold as they are kept.
func (s *MediaStore) Hold(job string, need int64) (*DiskHold, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked()
	if need < 0 || s.holds[job] != 0 || s.usedLocked()+s.heldTotal+need > s.capBytes {
		return nil, false
	}
	if s.holds == nil {
		s.holds = map[string]int64{}
	}
	s.holds[job] = need
	s.heldTotal += need
	return &DiskHold{s: s, job: job}, true
}

// Release gives back what is left of the hold. Safe to call more than once.
func (h *DiskHold) Release() {
	if h == nil {
		return
	}
	h.once.Do(func() {
		h.s.mu.Lock()
		defer h.s.mu.Unlock()
		h.s.heldTotal -= h.s.holds[h.job]
		delete(h.s.holds, h.job)
	})
}

// MarkReady starts a job's retention now: the moment the station answers it (SB11).
func (s *MediaStore) MarkReady(job string) {
	p, err := s.path(job, 0)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.now()
	files, _ := os.ReadDir(filepath.Dir(p))
	for _, f := range files {
		if f.Type().IsRegular() && !strings.HasPrefix(f.Name(), mediaPartPrefix) {
			_ = os.Chtimes(filepath.Join(filepath.Dir(p), f.Name()), t, t)
		}
	}
}

// othersHeldLocked is the space every job but job holds.
func (s *MediaStore) othersHeldLocked(job string) int64 {
	return s.heldTotal - s.holds[job]
}

// OpenMediaStore opens (creating, 0700) the station's media directory with a disk cap in bytes.
func OpenMediaStore(dir string, capBytes int64) (*MediaStore, error) {
	if capBytes <= 0 {
		return nil, fmt.Errorf("media store: the disk cap must be positive")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, err
	}
	return &MediaStore{dir: dir, capBytes: capBytes, now: time.Now}, nil
}

func (s *MediaStore) path(job string, index int) (string, error) {
	if !mediaJobRe.MatchString(job) || index < 0 || index > 999 {
		return "", ErrMediaName
	}
	return filepath.Join(s.dir, job, strconv.Itoa(index)), nil
}

// Put stores one file, returning its sha256 and size. It refuses a file that would pass the cap.
//
// The copy runs without the store's lock, into a private temp file, so a slow upstream never
// blocks Open of other files (a broker fetch must start within its first-chunk window). The cap
// is checked again under the lock against the finished files alone, just before the rename:
// overlapping Puts are admitted in the order they finish and none can take the store past the
// cap. In-progress temp files are not counted, so the disk can briefly hold more than the cap
// while copies are running; each copy is still bounded by the cap.
func (s *MediaStore) Put(job string, index int, r io.Reader) (sha string, n int64, err error) {
	p, err := s.path(job, index)
	if err != nil {
		return "", 0, err
	}
	// The job directory and the temp file are both made under the lock: a sweep deletes a job
	// directory with nothing in it, so an empty directory must never be visible to another
	// Put's sweep. Once the temp file exists the directory is not empty and survives.
	s.mu.Lock()
	s.sweepLocked()
	room := s.capBytes - s.usedLocked() - s.othersHeldLocked(job)
	tmp, err := s.createPartLocked(filepath.Dir(p))
	s.mu.Unlock()
	if err != nil {
		return "", 0, err
	}
	defer os.Remove(tmp.Name()) // a no-op once renamed
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return "", 0, err
	}
	h := sha256.New()
	n, err = io.Copy(io.MultiWriter(tmp, h), io.LimitReader(r, max(room, 0)+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", 0, err
	}
	if n > room {
		return "", 0, ErrMediaFull
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.usedLocked()+s.othersHeldLocked(job)+n > s.capBytes { // another Put finished first
		return "", 0, ErrMediaFull
	}
	if err := os.Rename(tmp.Name(), p); err != nil {
		return "", 0, err
	}
	if h, ok := s.holds[job]; ok { // the kept file now counts as used, not as held (SB8)
		use := min(h, n)
		s.holds[job] -= use
		s.heldTotal -= use
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// Open returns a stored file and its size, or ErrMediaGone once it has expired (and deletes it).
// Only a regular file is served: a symlink or anything else planted in the store is refused, and
// the file opened must be the one checked (no swap between the check and the open).
func (s *MediaStore) Open(job string, index int) (*os.File, int64, error) {
	p, err := s.path(job, index)
	if err != nil {
		return nil, 0, ErrMediaGone
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return nil, 0, ErrMediaGone
	}
	if s.expired(fi) {
		_ = os.Remove(p)
		return nil, 0, ErrMediaGone
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, 0, ErrMediaGone
	}
	if ofi, err := f.Stat(); err != nil || !os.SameFile(fi, ofi) {
		f.Close()
		return nil, 0, ErrMediaGone
	}
	return f, fi.Size(), nil
}

func (s *MediaStore) expired(fi fs.FileInfo) bool {
	return !s.now().Before(fi.ModTime().Add(MediaRetention))
}

// Sweep deletes every file older than the retention window and returns how many it removed.
func (s *MediaStore) Sweep() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sweepLocked()
}

// sweepUntil sweeps the store at once and then every interval until stop closes, so a file is
// deleted at 24 hours even when the station takes no job and serves no fetch (N7, D2). Start runs
// it for the life of a share with a media store; it returns when the share stops.
func (s *MediaStore) sweepUntil(stop <-chan struct{}, every time.Duration) {
	s.Sweep()
	tick, halt := mediaSweepTicker(every)
	defer halt()
	for {
		select {
		case <-stop:
			return
		case <-tick:
			s.Sweep()
		}
	}
}

func (s *MediaStore) sweepLocked() int {
	removed := 0
	jobs, _ := os.ReadDir(s.dir)
	for _, j := range jobs {
		if !j.IsDir() {
			continue
		}
		jd := filepath.Join(s.dir, j.Name())
		files, _ := os.ReadDir(jd)
		left := 0
		for _, f := range files {
			fi, err := f.Info()
			if err == nil && fi.Mode().IsRegular() && s.expired(fi) && os.Remove(filepath.Join(jd, f.Name())) == nil {
				removed++
				continue
			}
			left++
		}
		if left == 0 {
			_ = os.Remove(jd)
		}
	}
	return removed
}

func (s *MediaStore) createPartLocked(dir string) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return os.CreateTemp(dir, mediaPartPrefix+"*")
}

// mediaPartPrefix names a file still being copied in; usedLocked does not count it.
const mediaPartPrefix = ".part-"

func (s *MediaStore) usedLocked() int64 {
	var used int64
	_ = filepath.WalkDir(s.dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && !strings.HasPrefix(d.Name(), mediaPartPrefix) {
			if fi, ierr := d.Info(); ierr == nil {
				used += fi.Size()
			}
		}
		return nil
	})
	return used
}

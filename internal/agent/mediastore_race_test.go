package agent

// mediastore_race_test.go: the second slice 2 review. A Put made its job directory, let go of
// the store's lock, and only then created its temp file; another Put's sweep could delete the
// still-empty directory in that gap, so the file was lost. Distinct jobs stored at once must all
// land.

import (
	"bytes"
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMediaStoreConcurrentPutsToDistinctJobsAllLand(t *testing.T) {
	s, err := OpenMediaStore(t.TempDir(), 1<<30)
	require.NoError(t, err)
	const workers, perWorker = 16, 40
	var wg sync.WaitGroup
	errs := make(chan error, workers*perWorker)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				job := fmt.Sprintf("img_%032x", w*perWorker+i+1)
				if _, _, err := s.Put(job, 0, bytes.NewReader([]byte("x"))); err != nil {
					errs <- fmt.Errorf("%s: %w", job, err)
				}
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	var failed []error
	for err := range errs {
		failed = append(failed, err)
	}
	require.Empty(t, failed, "every Put to a distinct job must land")
}

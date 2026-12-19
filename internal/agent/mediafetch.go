package agent

// mediafetch.go: a station answering the broker's request for one of its stored files (media
// slice 2, docs/media-api.md Z2, features/media/media_delivery.feature). The file goes back as
// ordered chunk POSTs of at most 8 MiB, each carrying its byte offset; the next chunk is sent
// only after the broker has answered the last one, which it does only once the bytes are written
// to the caller, so a slow caller slows the station. The final chunk says so (last=1); a file
// the station no longer has is reported with gone=1 and no bytes.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"rogerai.fm/roger/v7/internal/protocol"
)

// ServeMediaFetch sends the file a PathMediaFetch job asks for. It returns when the file has
// been sent, the broker refused a chunk, or ctx ended.
func ServeMediaFetch(ctx context.Context, client *http.Client, broker, nodeID, token string, store *MediaStore, job protocol.Job) error {
	var f protocol.MediaFetch
	if err := json.Unmarshal(job.Body, &f); err != nil {
		return fmt.Errorf("media fetch: %w", err)
	}
	post := func(off int64, body io.Reader, n int64, flag string) error {
		q := url.Values{"node": {nodeID}, "fetch": {f.Fetch}, "offset": {fmt.Sprint(off)}}
		if flag != "" {
			q.Set(flag, "1")
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, broker+protocol.MediaChunkPath+"?"+q.Encode(), body)
		if err != nil {
			return err
		}
		req.ContentLength = n
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/octet-stream")
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("media fetch: the broker answered %d", resp.StatusCode)
		}
		return nil
	}
	file, size, err := store.Open(f.Job, f.Index)
	if err != nil {
		return post(0, http.NoBody, 0, "gone")
	}
	defer file.Close()
	if f.Offset < 0 || f.Length < 0 || f.Offset > size {
		return post(0, http.NoBody, 0, "gone")
	}
	end := min(f.Offset+f.Length, size)
	off := f.Offset
	for {
		n := min(int64(protocol.MediaChunkMax), end-off)
		flag := ""
		if off+n == end {
			flag = "last"
		}
		var body io.Reader = http.NoBody
		if n > 0 {
			body = io.NewSectionReader(file, off, n)
		}
		if err := post(off, body, n, flag); err != nil {
			return err
		}
		off += n
		if flag == "last" {
			return nil
		}
	}
}

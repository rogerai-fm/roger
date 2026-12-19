package client

// media.go is the consumer's side of the media job API (media slice 4, docs/media-api.md Shape,
// J1-J9, Z1, Z4; features/media/cli_media.feature): submit an image job, read its status with a
// long-poll, fetch each finished file whole, cancel a queued job. Every request is signed like
// any other wallet call; the broker decides everything about money (max_price, holds, cost).

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// MediaJobIDRe is a well-formed media job id: img_ or vid_ and 32 lowercase hex (J2).
var MediaJobIDRe = regexp.MustCompile(`^(img|vid)_[0-9a-f]{32}$`)

// ImageRequest is the body of POST /v1/images/generations. Empty fields are left out, so the
// broker picks the model and applies its own max_price default when none is given (C2).
type ImageRequest struct {
	Model    string   `json:"model,omitempty"`
	Prompt   string   `json:"prompt"`
	N        int      `json:"n,omitempty"`
	Size     string   `json:"size,omitempty"`
	MaxPrice *float64 `json:"max_price,omitempty"`
}

// VideoRequest is the body of POST /v1/videos (V1). Empty fields are left out, so the broker
// applies its own defaults: 5 seconds (capped at what the stations take), 16:9, no preference on
// tier or sound (the cheapest matching tier wins), and max_price 10.00.
type VideoRequest struct {
	Model      string   `json:"model,omitempty"`
	Prompt     string   `json:"prompt"`
	Seconds    int      `json:"seconds,omitempty"`
	Aspect     string   `json:"aspect,omitempty"`
	Resolution string   `json:"resolution,omitempty"`
	Audio      *bool    `json:"audio,omitempty"`
	MaxPrice   *float64 `json:"max_price,omitempty"`
}

// MediaJobFile is one finished file on a job status.
type MediaJobFile struct {
	Index     int    `json:"index"`
	MediaType string `json:"media_type"`
	Bytes     int64  `json:"bytes"`
	SHA256    string `json:"sha256"`
	Width     int    `json:"width,omitempty"`
	Height    int    `json:"height,omitempty"`
	// DurationMs is a video's duration as the broker measured it (R4), once known.
	DurationMs int64  `json:"duration_ms,omitempty"`
	Content    string `json:"content,omitempty"`
}

// MediaJob is a job's status as the broker reports it.
type MediaJob struct {
	ID           string         `json:"id"`
	Status       string         `json:"status"`
	Model        string         `json:"model"`
	Station      string         `json:"station,omitempty"`
	N            int            `json:"n,omitempty"`
	Size         string         `json:"size,omitempty"`
	Seconds      int            `json:"seconds,omitempty"`
	Aspect       string         `json:"aspect,omitempty"`
	Resolution   string         `json:"resolution,omitempty"`
	Audio        *bool          `json:"audio,omitempty"`
	Hold         float64        `json:"hold"`
	Created      int64          `json:"created,omitempty"`
	Files        []MediaJobFile `json:"files,omitempty"`
	Cost         *float64       `json:"cost,omitempty"`
	SettledFiles []int          `json:"settled_files,omitempty"`
	Failure      *struct {
		Reason string `json:"reason"`
	} `json:"failure,omitempty"`
	Disclosure string `json:"disclosure,omitempty"`
}

// Reason is a failed job's reason code, or "".
func (j MediaJob) Reason() string {
	if j.Failure == nil {
		return ""
	}
	return j.Failure.Reason
}

// MediaError is a broker refusal: its status, its own message, and any Retry-After.
type MediaError struct {
	Status     int
	Code       string // the broker's machine code (error.code), "" when none
	Message    string
	RetryAfter time.Duration
}

func (e *MediaError) Error() string {
	return fmt.Sprintf("the broker answered %d: %s", e.Status, e.Message)
}

// MediaClient talks to one broker's media routes.
type MediaClient struct {
	Broker string
	HTTP   *http.Client
	// Sign signs a request (nil: the device identity, as every wallet call).
	Sign func(req *http.Request, body []byte)
}

// mediaHTTP is the default media client. It has no overall timeout, because a status read
// long-polls for 25 s and a video download may take minutes; the request's context bounds the
// call, and the transport bounds each stage that can hang on a silent broker.
var mediaHTTP = &http.Client{Transport: &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	DialContext:           (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	TLSHandshakeTimeout:   15 * time.Second,
	ResponseHeaderTimeout: 60 * time.Second, // above the 25 s long-poll window (J4)
	IdleConnTimeout:       90 * time.Second,
	ForceAttemptHTTP2:     true,
}}

// MediaHTTPClient is the client media calls use when MediaClient.HTTP is unset.
func MediaHTTPClient() *http.Client { return mediaHTTP }

func (c MediaClient) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return mediaHTTP
}

// errForeignJob is a broker answer naming a job id that is malformed or not the one asked for.
// A media job id becomes a file name on the caller's disk, so it is checked before any use.
var errForeignJob = errors.New("the broker answered with a job id that is not the one asked for")

// errBadJobID is a job id that is not a media job id (J2), refused before any request.
var errBadJobID = errors.New("not a media job id (img_ or vid_ and 32 hex characters)")

// sameJob checks a decoded job against the id asked for, or on a submit (want "img_" or
// "vid_") against the kind of job submitted.
func sameJob(j MediaJob, err error, want string) (MediaJob, error) {
	if err != nil {
		return j, err
	}
	submit := want == "img_" || want == "vid_"
	if !MediaJobIDRe.MatchString(j.ID) || (submit && !strings.HasPrefix(j.ID, want)) || (!submit && j.ID != want) {
		return MediaJob{}, errForeignJob
	}
	return j, nil
}

func (c MediaClient) do(ctx context.Context, method, path string, body []byte, hdr map[string]string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.Broker+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if body == nil {
		req.Body = http.NoBody
	} else {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	if c.Sign != nil {
		c.Sign(req, body)
	} else {
		signRequest(req, body)
	}
	return c.http().Do(req)
}

// refusal reads a non-2xx answer into a MediaError.
func refusal(resp *http.Response) *MediaError {
	e := &MediaError{Status: resp.StatusCode}
	if s := resp.Header.Get("Retry-After"); s != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil && n > 0 {
			e.RetryAfter = time.Duration(n) * time.Second
		}
	}
	var b struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if json.Unmarshal(raw, &b) == nil {
		e.Code, e.Message = b.Error.Code, b.Error.Message
	}
	return e
}

// errUnreadableAnswer is a 2xx answer whose body broke off or is not a job.
var errUnreadableAnswer = errors.New("the broker's answer could not be read")

func decodeJob(resp *http.Response) (MediaJob, error) {
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return MediaJob{}, refusal(resp)
	}
	var j MediaJob
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&j); err != nil {
		return MediaJob{}, errUnreadableAnswer
	}
	return j, nil
}

// IsTransient reports an error a status read may try again (C3): no answer came (a network
// error, a dropped connection, a body that broke off) or the broker answered 500, 502, 503 or
// 504. A refusal (4xx) or an answer naming another job is not transient.
func IsTransient(err error) bool {
	var me *MediaError
	if errors.As(err, &me) {
		switch me.Status {
		case http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
			return true
		}
		return false
	}
	// SB9: a name that does not resolve and a certificate that does not verify are not blips;
	// trying again cannot help, and a certificate error may be someone in the middle. A resolver
	// that timed out or failed for a while is a blip: only "not found" is final (RR9).
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return !dns.IsNotFound
	}
	var unknownCA x509.UnknownAuthorityError
	var host x509.HostnameError
	var invalid x509.CertificateInvalidError
	var verify *tls.CertificateVerificationError
	if errors.As(err, &unknownCA) || errors.As(err, &host) || errors.As(err, &invalid) || errors.As(err, &verify) {
		return false
	}
	var ue *url.Error
	return errors.As(err, &ue) || errors.Is(err, errUnreadableAnswer)
}

// SubmitImage submits an image job with the run's Idempotency-Key (C12).
func (c MediaClient) SubmitImage(ctx context.Context, r ImageRequest, idemKey string) (MediaJob, error) {
	body, _ := json.Marshal(r)
	resp, err := c.do(ctx, http.MethodPost, "/v1/images/generations", body, map[string]string{"Idempotency-Key": idemKey})
	if err != nil {
		return MediaJob{}, err
	}
	j, err := decodeJob(resp)
	return sameJob(j, err, "img_")
}

// SubmitVideo submits a video job with the run's Idempotency-Key (C12).
func (c MediaClient) SubmitVideo(ctx context.Context, r VideoRequest, idemKey string) (MediaJob, error) {
	body, _ := json.Marshal(r)
	resp, err := c.do(ctx, http.MethodPost, "/v1/videos", body, map[string]string{"Idempotency-Key": idemKey})
	if err != nil {
		return MediaJob{}, err
	}
	j, err := decodeJob(resp)
	return sameJob(j, err, "vid_")
}

// kindPath is the route family of a job id.
func kindPath(id string) string {
	if strings.HasPrefix(id, "vid_") {
		return "/v1/videos/"
	}
	return "/v1/images/"
}

// Status reads a job, long-polling up to wait seconds (0: answer at once; at most 25, J4).
func (c MediaClient) Status(ctx context.Context, id string, wait int) (MediaJob, error) {
	if !MediaJobIDRe.MatchString(id) {
		return MediaJob{}, errBadJobID
	}
	p := kindPath(id) + id
	if wait > 0 {
		p += "?wait=" + strconv.Itoa(min(wait, 25))
	}
	resp, err := c.do(ctx, http.MethodGet, p, nil, nil)
	if err != nil {
		return MediaJob{}, err
	}
	j, err := decodeJob(resp)
	return sameJob(j, err, id)
}

// Content opens one finished file, whole: never a Range request (C11). The caller closes it.
func (c MediaClient) Content(ctx context.Context, id string, index int) (*http.Response, error) {
	if !MediaJobIDRe.MatchString(id) {
		return nil, errBadJobID
	}
	p := kindPath(id) + id + "/content"
	if strings.HasPrefix(id, "img_") {
		p += "/" + strconv.Itoa(index)
	}
	resp, err := c.do(ctx, http.MethodGet, p, nil, nil)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		return nil, refusal(resp)
	}
	return resp, nil
}

// Cancel cancels a queued job (J7).
func (c MediaClient) Cancel(ctx context.Context, id string) (MediaJob, error) {
	if !MediaJobIDRe.MatchString(id) {
		return MediaJob{}, errBadJobID
	}
	resp, err := c.do(ctx, http.MethodDelete, kindPath(id)+id, nil, nil)
	if err != nil {
		return MediaJob{}, err
	}
	j, err := decodeJob(resp)
	return sameJob(j, err, id)
}

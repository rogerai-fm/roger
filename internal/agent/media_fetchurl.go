package agent

// media_fetchurl.go fetches a generated file the upstream names by URL instead of returning it
// inline (media slice 4, docs/media-api.md N5 and N6; features/media/node_share.feature). The
// address is vetted by netpriv.VetIP, the guard the harness web fetch uses too, so the blocked
// address classes cannot drift apart: https only, every resolved address public, the dial pinned
// to the vetted address, at most 3 redirects with each hop vetted the same way, and a size cap.
// The upstream key goes only to the upstream's own origin, never to a file host, never in a URL.

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"

	"rogerai.fm/roger/v7/internal/netpriv"
)

// maxMediaRedirects is how many redirects a file fetch follows (N5).
const maxMediaRedirects = 3

// upstreamFetcher is the vetted file fetch. resolve and dial are seams: production resolves with
// the system resolver and dials the pinned address itself.
type upstreamFetcher struct {
	resolve func(ctx context.Context, host string) ([]net.IP, error)
	dial    func(ctx context.Context, network, addr string) (net.Conn, error)
	tls     *tls.Config
}

var defaultUpstreamFetcher = upstreamFetcher{
	resolve: func(ctx context.Context, host string) ([]net.IP, error) {
		addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		ips := make([]net.IP, 0, len(addrs))
		for _, a := range addrs {
			ips = append(ips, a.IP)
		}
		return ips, err
	},
	dial: (&net.Dialer{}).DialContext,
}

// errBadFileURL is a file address the station refuses before any connection.
var errBadFileURL = errors.New("the upstream named a file address the station does not fetch")

// vet checks one hop and returns the address to dial.
func (f upstreamFetcher) vet(ctx context.Context, u *url.URL) (string, error) {
	if u.Scheme != "https" || u.Host == "" || u.Opaque != "" || u.User != nil {
		return "", errBadFileURL
	}
	if port := u.Port(); port != "" && port != "443" {
		return "", fmt.Errorf("%w: a file address must use port 443", errBadFileURL)
	}
	host := u.Hostname()
	if host == "" {
		return "", errBadFileURL
	}
	var ips []net.IP
	if ip := netpriv.ParseLooseIP(host); ip != nil {
		ips = []net.IP{ip}
	} else {
		resolved, err := f.resolve(ctx, host)
		if err != nil || len(resolved) == 0 {
			return "", fmt.Errorf("%w: %s does not resolve", errBadFileURL, host)
		}
		ips = resolved
	}
	for _, ip := range ips {
		if err := netpriv.VetIP(ip); err != nil {
			return "", fmt.Errorf("%w: %v", errBadFileURL, err)
		}
	}
	return net.JoinHostPort(ips[0].String(), "443"), nil
}

// sameOrigin reports whether a and b share scheme, host and port.
func sameOrigin(a, b *url.URL) bool {
	port := func(u *url.URL) string {
		if p := u.Port(); p != "" {
			return p
		}
		return map[string]string{"https": "443", "http": "80"}[u.Scheme]
	}
	return a.Scheme == b.Scheme && strings.EqualFold(a.Hostname(), b.Hostname()) && port(a) == port(b)
}

// fetch downloads rawURL, at most max bytes. key is sent, as a bearer header only, when a hop
// is on the upstream's own origin (upstream); every other host gets no Authorization.
func (f upstreamFetcher) fetch(ctx context.Context, rawURL, key, upstream string, max int64) ([]byte, error) {
	var buf bytes.Buffer
	if _, err := f.fetchTo(ctx, rawURL, key, upstream, max, &buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// fetchTo is fetch streaming into w instead of memory (a clip may be 256 MiB), with the same
// vetting, redirect and key rules. It writes at most max+1 bytes and then refuses the file.
func (f upstreamFetcher) fetchTo(ctx context.Context, rawURL, key, upstream string, max int64, w io.Writer) (int64, error) {
	cur, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || rawURL == "" {
		return 0, errBadFileURL
	}
	up, _ := url.Parse(upstream)
	for hop := 0; ; hop++ {
		if hop > maxMediaRedirects {
			return 0, fmt.Errorf("the file address redirected more than %d times", maxMediaRedirects)
		}
		addr, err := f.vet(ctx, cur)
		if err != nil {
			return 0, err
		}
		resp, err := f.once(ctx, cur, addr, key != "" && up != nil && sameOrigin(cur, up), key)
		if err != nil {
			return 0, errors.New("the file could not be fetched from the upstream")
		}
		if isMediaRedirect(resp.StatusCode) {
			loc := strings.TrimSpace(resp.Header.Get("Location"))
			resp.Body.Close()
			if loc == "" {
				return 0, errors.New("the file address redirected nowhere")
			}
			next, err := cur.Parse(loc)
			if err != nil {
				return 0, errBadFileURL
			}
			cur = next
			continue
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return 0, fmt.Errorf("the file address answered %d", resp.StatusCode)
		}
		n, err := io.Copy(w, io.LimitReader(resp.Body, max+1))
		if err != nil {
			return n, errors.New("the file download broke off")
		}
		if n > max {
			return n, fmt.Errorf("the file is larger than %d MiB", max>>20)
		}
		return n, nil
	}
}

// once makes one request with the dial pinned to addr and no automatic redirects.
func (f upstreamFetcher) once(ctx context.Context, u *url.URL, addr string, withKey bool, key string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	if withKey {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	tr := &http.Transport{
		DialContext:       func(ctx context.Context, network, _ string) (net.Conn, error) { return f.dial(ctx, network, addr) },
		TLSClientConfig:   f.tls,
		DisableKeepAlives: true,
	}
	defer tr.CloseIdleConnections()
	c := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return c.Do(req)
}

func isMediaRedirect(status int) bool {
	switch status {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return true
	}
	return false
}

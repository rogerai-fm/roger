package harness

// fetch.go is the ONE guarded network path for model-supplied URLs (web_fetch). The URL
// is chosen by the MODEL, which may be steered by a hostile page or search snippet, so it
// is treated as attacker-controlled: the address is vetted BEFORE any dial, the dial is
// pinned to the vetted IP, every redirect hop is re-vetted, and only readable text comes
// back. Spec: features/answers/fetch_hardening.feature.

import (
	"context"
	"fmt"
	"html"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"rogerai.fm/roger/v7/internal/netpriv"
)

// maxFetchBytes caps a web_fetch body read.
const maxFetchBytes = 256 << 10

// maxRedirects bounds a redirect chain; each hop is vetted like a fresh URL.
const maxRedirects = 5

// fetchTimeout bounds a whole web_fetch (DNS, all hops, the body read) so a slow URL can't
// hang the turn. A var (the shellTimeout precedent) only so a test can shorten it;
// production is unchanged.
var fetchTimeout = 20 * time.Second

// resolveHost is the DNS seam: it turns a hostname into the addresses that will be vetted.
// A var so a test can exercise DNS-based SSRF and rebinding without real DNS. Production
// never reassigns it. It takes the fetch's ctx so a hostile domain whose nameserver never
// answers is bounded by fetchTimeout like everything else.
var resolveHost = func(ctx context.Context, host string) ([]net.IP, error) {
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	ips := make([]net.IP, 0, len(addrs))
	for _, a := range addrs {
		ips = append(ips, a.IP)
	}
	return ips, nil
}

// fetchVetIP is the address-vetting seam, defaulting to the one address guard,
// netpriv.VetIP (the same guard a media station uses for a generated file, so the blocked
// classes cannot drift apart). A var so a test that needs a reachable stand-in for a
// "public" server (every local listener is loopback) can permit 127.0.0.1 while delegating
// everything else to the real policy. Production never reassigns it.
var fetchVetIP = netpriv.VetIP

// vetAndPin resolves and vets rawurl, returning the exact "ip:port" to dial. Pinning the
// dial to the vetted IP is what closes DNS rebinding: a re-resolution between the check
// and the connection cannot move the target.
func vetAndPin(ctx context.Context, rawurl string) (string, error) {
	u, err := url.Parse(rawurl)
	if err != nil {
		return "", fmt.Errorf("unfetchable URL %q: %w", rawurl, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("only http(s) URLs are supported: %q", rawurl)
	}
	host := u.Hostname()
	if strings.TrimSpace(host) == "" {
		return "", fmt.Errorf("unfetchable URL %q: no host", rawurl)
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[scheme]
	}

	var ips []net.IP
	if ip := netpriv.ParseLooseIP(host); ip != nil {
		ips = []net.IP{ip}
	} else {
		resolved, err := resolveHost(ctx, host)
		if err != nil {
			return "", fmt.Errorf("cannot resolve %q: %w", host, err)
		}
		ips = resolved
	}
	if len(ips) == 0 {
		return "", fmt.Errorf("cannot resolve %q: no addresses", host)
	}
	// EVERY answer must vet clean: a name that resolves to one public and one private
	// address must not be fetchable via the public one. The dial then pins ips[0] - we
	// deliberately do NOT fall back to a later answer, since "try the next address" is
	// exactly the retry loop that would make the vetting racy.
	for _, ip := range ips {
		if err := fetchVetIP(ip); err != nil {
			return "", err
		}
	}
	return net.JoinHostPort(ips[0].String(), port), nil
}

// webFetch GETs a model-supplied URL through the guard and returns readable text. It
// follows redirects MANUALLY (http.Client's own follower would dial the next hop before
// we could vet it), re-vetting and re-pinning every hop.
//
// Known, deliberate omission: there is no port allowlist. A redirect to a non-web port on
// a genuinely public host is vetted clean and dialed. GET-only cross-protocol smuggling is
// weak, and a port allowlist would break legitimate services on odd ports.
func webFetch(ctx context.Context, rawurl string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	// The turn's context is the PARENT: fetchTimeout bounds a slow host, and cancelling
	// the turn (esc) abandons the request in flight rather than waiting it out.
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()

	cur := strings.TrimSpace(rawurl)
	for hop := 0; ; hop++ {
		if hop > maxRedirects {
			return "", fmt.Errorf("too many redirects (over %d hops) starting at %q", maxRedirects, rawurl)
		}
		dial, err := vetAndPin(ctx, cur)
		if err != nil {
			return "", err
		}
		resp, err := fetchOnce(ctx, cur, dial)
		if err != nil {
			return "", err
		}
		if isRedirect(resp.StatusCode) && strings.TrimSpace(resp.Header.Get("Location")) == "" {
			resp.Body.Close()
			// Readable body or not, there is no page here anyone could go and check.
			return "", fmt.Errorf("unusable redirect: HTTP %d with no Location header at %q", resp.StatusCode, cur)
		}
		if loc := redirectTarget(resp); loc != "" {
			resp.Body.Close()
			next, err := url.Parse(loc)
			if err != nil {
				return "", fmt.Errorf("bad redirect target %q: %w", loc, err)
			}
			base, _ := url.Parse(cur)
			cur = base.ResolveReference(next).String()
			continue
		}
		ctype := resp.Header.Get("Content-Type")
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxFetchBytes))
		resp.Body.Close()

		text, err := extractText(ctype, body)
		if err != nil {
			return "", err
		}
		if resp.StatusCode >= 400 {
			return fmt.Sprintf("HTTP %d\n%s", resp.StatusCode, clip(text)), nil
		}
		if strings.TrimSpace(text) == "" {
			return fmt.Sprintf("HTTP %d (empty body)", resp.StatusCode), nil
		}
		// A page we really read: wrap it here, where the FINAL url after redirects is known
		// and already normalized. Doing this in the loop instead would cite the model's raw
		// argument, so "https://x " and "https://x" would read as two different sources and a
		// redirect would cite the entry URL rather than the page actually quoted.
		// Clip the WRAPPED result so the marker counts against the tool-output cap too: the
		// model's context budget does not care that some of the bytes are metadata.
		return clip(wrapRetrieved(cur, text)), nil
	}
}

// fetchOnce performs ONE request with the dial pinned to the vetted address. The URL is
// unchanged, so the Host header and the TLS server name still carry the original hostname.
func fetchOnce(ctx context.Context, rawurl, dialAddr string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawurl, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "RogerAI/web_fetch")
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			// Ignore the caller-supplied address: only the vetted, pinned one is dialed.
			return (&net.Dialer{}).DialContext(ctx, network, dialAddr)
		},
		DisableKeepAlives: true,
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{
		Transport: tr,
		// Never auto-follow: webFetch vets each hop itself.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return client.Do(req)
}

// redirectTarget returns the Location of a redirect response, or "".
func redirectTarget(resp *http.Response) string {
	if isRedirect(resp.StatusCode) {
		return resp.Header.Get("Location")
	}
	return ""
}

// isRedirect reports whether status is one of the statuses webFetch follows.
func isRedirect(status int) bool {
	switch status {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return true
	}
	return false
}

// extractText turns a fetched body into readable UTF-8 text: HTML is reduced to its text
// (script/style dropped), text-ish types pass through, binary is refused rather than
// spent as context, and control bytes are stripped.
func extractText(ctype string, body []byte) (string, error) {
	mediaType, params, err := mime.ParseMediaType(ctype)
	if err != nil {
		mediaType = strings.TrimSpace(strings.ToLower(strings.SplitN(ctype, ";", 2)[0]))
		params = map[string]string{}
	}
	if mediaType == "" {
		mediaType = "text/plain"
	}
	if !textual(mediaType) {
		return "", fmt.Errorf("unsupported content type %q (web_fetch returns text only)", mediaType)
	}
	// Sniff the RAW bytes: decodeCharset's latin-1 fallback would happily manufacture
	// valid UTF-8 out of arbitrary binary, so "it decoded" is not evidence of text.
	if err := sniffBinary(mediaType, body); err != nil {
		return "", err
	}
	text := decodeCharset(body, params["charset"])
	if mediaType == "text/html" || mediaType == "application/xhtml+xml" {
		text = htmlToText(text)
	}
	return stripControls(text), nil
}

// textual reports whether a media type carries text we can hand to a model.
func textual(mediaType string) bool {
	if strings.HasPrefix(mediaType, "text/") {
		return true
	}
	switch mediaType {
	case "application/json", "application/xml", "application/xhtml+xml", "application/javascript":
		return true
	}
	return strings.HasSuffix(mediaType, "+json") || strings.HasSuffix(mediaType, "+xml")
}

// sniffBinary rejects a body that is binary whatever its declared type: a NUL byte is
// decisive, and so is a high proportion of C0 control bytes in the leading window.
func sniffBinary(mediaType string, body []byte) error {
	window := body
	if len(window) > 1024 {
		window = window[:1024]
	}
	controls := 0
	for i, c := range window {
		if c == 0 {
			return fmt.Errorf("refusing binary body declared as %q (NUL byte at offset %d)", mediaType, i)
		}
		if c < 0x20 && c != '\n' && c != '\r' && c != '\t' && c != '\f' {
			controls++
		}
	}
	// 20%: a real page carrying a few ANSI escapes stays well under this (those get
	// stripped, not refused); a body that is a fifth control bytes is not text.
	if len(window) > 0 && controls*100/len(window) > 20 {
		return fmt.Errorf("refusing binary body declared as %q (%d%% control bytes)", mediaType, controls*100/len(window))
	}
	return nil
}

// stripControls removes C0 control bytes and DEL, keeping only newline and tab. A fetched
// page is untrusted text that lands in the TUI transcript: raw ANSI escapes would repaint
// or retitle the user's terminal, and \x1e is the transcript's own tool-output marker.
func stripControls(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r < 0x20 || r == 0x7f:
			return -1
		}
		return r
	}, s)
}

// decodeCharset converts a declared legacy charset to UTF-8. Already-valid UTF-8 (and
// anything unrecognized that happens to be valid UTF-8) passes through untouched;
// otherwise a latin-1 reading beats emitting invalid UTF-8 at the model.
func decodeCharset(body []byte, charset string) string {
	switch strings.ToLower(strings.TrimSpace(charset)) {
	case "iso-8859-1", "latin-1", "latin1", "iso8859-1":
		out, err := charmap.ISO8859_1.NewDecoder().Bytes(body)
		if err == nil {
			return string(out)
		}
	case "windows-1252", "cp1252":
		out, err := charmap.Windows1252.NewDecoder().Bytes(body)
		if err == nil {
			return string(out)
		}
	}
	if utf8.Valid(body) {
		return string(body)
	}
	out, err := charmap.ISO8859_1.NewDecoder().Bytes(body)
	if err != nil {
		return strings.ToValidUTF8(string(body), "")
	}
	return string(out)
}

// htmlToText reduces an HTML document to readable text: script/style/comment content is
// dropped entirely (it is noise the model would pay for, and a place to hide text), tags
// become line breaks, entities are unescaped, and runs of blank space collapse.
func htmlToText(src string) string {
	var b strings.Builder
	b.Grow(len(src) / 2)
	for i := 0; i < len(src); {
		c := src[i]
		if c != '<' {
			b.WriteByte(c)
			i++
			continue
		}
		if strings.HasPrefix(src[i:], "<!--") {
			if end := strings.Index(src[i+4:], "-->"); end >= 0 {
				i += 4 + end + 3
				continue
			}
			break
		}
		if skipTo, ok := skipElement(src, i, "script"); ok {
			i = skipTo
			b.WriteByte('\n')
			continue
		}
		if skipTo, ok := skipElement(src, i, "style"); ok {
			i = skipTo
			b.WriteByte('\n')
			continue
		}
		end := strings.IndexByte(src[i:], '>')
		if end < 0 {
			break
		}
		i += end + 1
		b.WriteByte('\n')
	}
	return collapse(html.UnescapeString(b.String()))
}

// skipElement reports whether src at i opens <name ...> and, if so, returns the offset
// just past its closing tag (or the end of input for an unterminated element).
func skipElement(src string, i int, name string) (int, bool) {
	if !strings.HasPrefix(strings.ToLower(src[i:min(i+len(name)+2, len(src))]), "<"+name) {
		return 0, false
	}
	rest := src[i+len(name)+1:]
	if rest != "" && !isTagBoundary(rest[0]) {
		return 0, false // <scriptfoo> is a different element
	}
	closeTag := "</" + name
	if end := strings.Index(strings.ToLower(src[i:]), closeTag); end >= 0 {
		if gt := strings.IndexByte(src[i+end:], '>'); gt >= 0 {
			return i + end + gt + 1, true
		}
	}
	return len(src), true
}

// isTagBoundary reports whether c ends a tag name.
func isTagBoundary(c byte) bool {
	return c == '>' || c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '/'
}

// collapse trims each line and drops empty ones, so tag-derived breaks don't leave a page
// of whitespace.
func collapse(s string) string {
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, ln := range lines {
		ln = strings.TrimSpace(strings.ReplaceAll(ln, "\r", ""))
		if ln != "" {
			out = append(out, ln)
		}
	}
	return strings.Join(out, "\n")
}

package edgemetrics

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The limits of the read-only face.
const (
	// Fresh is how long one read of the Edge serves every scraper: ten scrapers in a second read
	// the Edge's record once.
	Fresh = time.Second
	// WrongLimit wrong tokens from one address inside WrongWindow slow that address for Slowed.
	WrongLimit  = 20
	WrongWindow = time.Minute
	Slowed      = time.Minute
	// maxAddrs bounds the table of addresses that sent a wrong token.
	maxAddrs = 4096
	// maxLabel bounds a label value, in runes: a device cannot grow a series name without limit.
	maxLabel = 64
)

// HashToken is how a token is kept at rest and compared: its SHA-256, in hex. The token itself is
// printed once to the owner and never stored.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Server is the endpoint: one path, GET and HEAD, a token for every request off this machine.
type Server struct {
	// Read is the Edge as it is now. An error is answered 503: an Edge that cannot be read is not
	// an empty Edge.
	Read func(now time.Time) (Snapshot, error)
	// TokenHash is HashToken of the token in force now, or "" when none is set (every request off
	// this machine is then refused). It is asked on every request, so a replaced token stops
	// working at once.
	TokenHash func() string
	// Refused is told, once per slowing, the address that sent too many wrong tokens.
	Refused func(addr string)
	// NoToken is told when a request a proxy on this machine forwarded is refused because no token
	// is set, so the owner can see why their proxy gets 401. The host decides how often to record it.
	NoToken func(addr string)
	// Served is told who read the metrics and when.
	Served func(addr string, at time.Time)
	Now    func() time.Time

	mu     sync.Mutex
	body   []byte
	failed bool
	at     time.Time
	wrong  map[string]*wrong
}

type wrong struct {
	n      int
	first  time.Time
	slowed time.Time // answered 429 until then
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// remote is the address a request came from, without its port.
func remote(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// offender is what the wrong-token table is keyed by: the address, or for IPv6 its /64, because one
// host owns a whole /64 and could otherwise take twenty tries from each of its addresses.
func offender(addr string) string {
	ip := net.ParseIP(addr)
	if ip == nil || ip.To4() != nil {
		return addr
	}
	return ip.Mask(net.CIDRMask(64, 128)).String() + "/64"
}

// named reports whether the request was addressed to this endpoint by an IP address or as
// localhost. A web page that points its own hostname at 127.0.0.1 (DNS rebinding) reaches this
// listener with that hostname in Host, and would otherwise read the metrics from the owner's
// browser with no token.
func named(r *http.Request) bool {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	return strings.EqualFold(host, "localhost") || net.ParseIP(host) != nil
}

// local reports whether a request came from this machine.
func local(addr string) bool {
	ip := net.ParseIP(addr)
	return ip != nil && ip.IsLoopback()
}

// forwarded reports whether a request carries a header a proxy adds. A reverse proxy on this machine
// connects from loopback, so without this it would hand the metrics to anyone who can reach it. A
// header that is present counts even when empty, and its value is never believed as an address: it
// only takes away the loopback pass. A tunnel that adds no header cannot be told apart. Go's server
// has already put every header name in canonical form.
func forwarded(r *http.Request) bool {
	for name := range r.Header {
		switch {
		case strings.HasPrefix(name, "X-Forwarded-"),
			name == "Forwarded", name == "Via", name == "X-Real-Ip",
			name == "Cf-Connecting-Ip", name == "True-Client-Ip":
			return true
		}
	}
	return false
}

// presented is the token a request carries: a bearer token, or the password of basic auth (what a
// scraper that only speaks basic auth can send). A token in the query string is never read: a URL
// ends up in logs and histories.
func presented(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	if _, pass, ok := r.BasicAuth(); ok {
		return pass
	}
	return ""
}

// allowed checks the token in constant time. Both sides are hashed first, so neither the length nor
// a prefix of the right token is learned from timing.
func (s *Server) allowed(r *http.Request) bool {
	want := ""
	if s.TokenHash != nil {
		want = s.TokenHash()
	}
	got := presented(r)
	if want == "" || got == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(HashToken(got)), []byte(want)) == 1
}

// slowed reports whether addr's wrong tokens are being answered 429, and miss records one wrong token from it.
func (s *Server) slowed(addr string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.wrong[addr]
	return w != nil && now.Before(w.slowed)
}

func (s *Server) miss(addr string, now time.Time) {
	s.mu.Lock()
	if s.wrong == nil {
		s.wrong = map[string]*wrong{}
	}
	if len(s.wrong) >= maxAddrs {
		for a, w := range s.wrong {
			if now.After(w.slowed) && now.Sub(w.first) > WrongWindow {
				delete(s.wrong, a)
			}
		}
	}
	w := s.wrong[addr]
	if w == nil || now.Sub(w.first) > WrongWindow {
		if w == nil && len(s.wrong) >= maxAddrs {
			s.mu.Unlock()
			return // the table is full of live offenders: this one is refused all the same
		}
		w = &wrong{first: now}
		s.wrong[addr] = w
	}
	w.n++
	tell := false
	if w.n >= WrongLimit && !now.Before(w.slowed) {
		w.slowed, w.n, w.first = now.Add(Slowed), 0, now
		tell = true
	}
	s.mu.Unlock()
	if tell && s.Refused != nil {
		s.Refused(addr)
	}
}

// page is the response body, read from the Edge at most once per Fresh.
func (s *Server) page(now time.Time) ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.at.IsZero() && now.Sub(s.at) < Fresh && now.Sub(s.at) >= 0 {
		return s.body, !s.failed
	}
	snap, err := s.Read(now)
	s.at, s.failed, s.body = now, err != nil, nil
	if err == nil {
		if snap.At.IsZero() {
			snap.At = now
		}
		s.body = Render(snap)
	}
	return s.body, !s.failed
}

// ServeHTTP answers one request. A refused request is given no metric and no hint of what was wrong
// with its token; nothing here logs, so no token can reach a log.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	now, addr := s.now(), remote(r)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if !named(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if proxied := forwarded(r); proxied || !local(addr) {
		if proxied && local(addr) && s.NoToken != nil && (s.TokenHash == nil || s.TokenHash() == "") {
			s.NoToken(addr)
		}
		addr := offender(addr)
		// The right token is heard even from a slowed address: the slowing is for guesses, and
		// making a right token wait would let anyone sharing the collector's address shut it out.
		if !s.allowed(r) {
			if s.slowed(addr, now) {
				w.Header().Set("Retry-After", strconv.Itoa(int(Slowed.Seconds())))
				http.Error(w, "too many requests", http.StatusTooManyRequests)
				return
			}
			s.miss(addr, now)
			w.Header().Set("WWW-Authenticate", `Bearer realm="roger edge metrics"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
	}
	if r.URL.Path != "/metrics" {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	body, ok := s.page(now)
	if !ok {
		http.Error(w, "the Edge's record could not be read", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", ContentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	if s.Served != nil {
		s.Served(addr, now)
	}
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(body)
}

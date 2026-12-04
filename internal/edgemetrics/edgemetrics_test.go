package edgemetrics

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"rogerai.fm/roger/v7/internal/edgescene"
)

func f(v float64) *float64 { return &v }
func n(v int) *int         { return &v }

var (
	sampleLine = regexp.MustCompile(`^[a-z_][a-z0-9_]*(\{([a-z_]+="(\\\\|\\"|\\n|[^"\\\n])*",?)*\})? -?[0-9.e+-]+$`)
	t0         = time.Unix(1_800_000_000, 0)
)

// parse checks every line against the text format and returns sample line by metric name.
func parse(t *testing.T, body string) map[string][]string {
	t.Helper()
	out, help, typ := map[string][]string{}, map[string]bool{}, map[string]bool{}
	require.True(t, strings.HasSuffix(body, "\n"), "the response ends with a newline")
	for _, l := range strings.Split(strings.TrimSuffix(body, "\n"), "\n") {
		switch {
		case strings.HasPrefix(l, "# HELP "):
			help[strings.Fields(l)[2]] = true
		case strings.HasPrefix(l, "# TYPE "):
			p := strings.Fields(l)
			require.Len(t, p, 4, l)
			require.Contains(t, []string{"gauge", "counter"}, p[3])
			require.True(t, help[p[2]], "HELP comes before TYPE for %s", p[2])
			typ[p[2]] = true
		default:
			require.Regexp(t, sampleLine, l)
			name := l[:strings.IndexAny(l, "{ ")]
			require.True(t, strings.HasPrefix(name, "roger_edge_"), name)
			require.True(t, typ[name], "TYPE comes before the samples of %s", name)
			out[name] = append(out[name], l)
		}
	}
	return out
}

func fleet() Snapshot {
	return Snapshot{At: t0, Devices: []Device{
		{Label: "d2", Kind: "board", State: edgescene.Trouble, LastSeen: t0.Add(-time.Minute), CPUTempC: f(91)},
		{Label: "d1", Kind: "machine", Version: "7.1.0", State: edgescene.Air, LastSeen: t0, CPUTempC: f(61.5), Load1: f(0.42),
			DiskUsed: f(0.4), MemUsed: f(0.5), Battery: f(1), Models: n(2)},
		{Label: "d3", Kind: "phone", State: edgescene.Dark, LastSeen: t0.Add(-time.Hour), CPUTempC: f(70), Load1: f(1),
			DiskUsed: f(0.1), MemUsed: f(0.2), Battery: f(0.3), Models: n(1)},
		{Label: "d4", Kind: "board", State: edgescene.NewDark, CPUTempC: f(70)},
		{Label: "d5", Kind: "board", State: edgescene.Heard, Models: n(0)},
	},
		Standing: map[StandingKey]int{{"cpu_temp", false}: 2, {"offline", true}: 1, {"cpu_temp", true}: 1},
		Raised:   map[string]uint64{"offline": 4, "cpu_temp": 7},
		Sessions: map[SessionKey]uint64{{"gemma", "served"}: 9, {"gemma", "refused"}: 1, {"aya", "served"}: 2},
	}
}

func TestRenderIsTheTextFormatWithEveryFamilyDescribed(t *testing.T) {
	m := parse(t, string(Render(fleet())))
	require.Equal(t, []string{
		`roger_edge_device_info{device="d1",kind="machine",roger_version="7.1.0"} 1`,
		`roger_edge_device_info{device="d2",kind="board",roger_version=""} 1`,
		`roger_edge_device_info{device="d3",kind="phone",roger_version=""} 1`,
		`roger_edge_device_info{device="d4",kind="board",roger_version=""} 1`,
		`roger_edge_device_info{device="d5",kind="board",roger_version=""} 1`,
	}, m["roger_edge_device_info"])
	require.Equal(t, []string{`roger_edge_scrape_timestamp_seconds 1800000000`}, m["roger_edge_scrape_timestamp_seconds"])

	// an empty Edge still describes every metric, and counts five zeros it really read
	empty := string(Render(Snapshot{At: t0}))
	require.Equal(t, 14, strings.Count(empty, "# TYPE "))
	require.Len(t, parse(t, empty)["roger_edge_devices"], 5)
}

func TestEveryDeviceHasOneStateSetWithExactlyOneOn(t *testing.T) {
	m := parse(t, string(Render(fleet())))
	names := map[string]bool{}
	for _, nm := range edgescene.Names {
		names[nm] = true
	}
	on := map[string]int{}
	for _, l := range m["roger_edge_device_state"] {
		g := regexp.MustCompile(`device="(\w+)",state="(\w+)"\} ([01])$`).FindStringSubmatch(l)
		require.NotNil(t, g, l)
		require.True(t, names[g[2]], "state %q is one of edgescene's", g[2])
		if g[3] == "1" {
			on[g[1]]++
		}
	}
	require.Len(t, m["roger_edge_device_state"], 5*int(edgescene.Count))
	require.Equal(t, map[string]int{"d1": 1, "d2": 1, "d3": 1, "d4": 1, "d5": 1}, on)
	require.Contains(t, m["roger_edge_device_state"], `roger_edge_device_state{device="d3",state="dark"} 1`)
}

func TestReadingsAreBaseUnitsAbsentWhenMissingAndGoneWhenDark(t *testing.T) {
	m := parse(t, string(Render(fleet())))
	require.Equal(t, []string{
		`roger_edge_device_cpu_temperature_celsius{device="d1"} 61.5`,
		`roger_edge_device_cpu_temperature_celsius{device="d2"} 91`,
	}, m["roger_edge_device_cpu_temperature_celsius"])
	require.Equal(t, []string{`roger_edge_device_load1{device="d1"} 0.42`}, m["roger_edge_device_load1"])
	require.Equal(t, []string{`roger_edge_device_disk_used_ratio{device="d1"} 0.4`}, m["roger_edge_device_disk_used_ratio"])
	require.Equal(t, []string{`roger_edge_device_memory_used_ratio{device="d1"} 0.5`}, m["roger_edge_device_memory_used_ratio"])
	require.Equal(t, []string{`roger_edge_device_battery_ratio{device="d1"} 1`}, m["roger_edge_device_battery_ratio"])
	require.Equal(t, []string{
		`roger_edge_device_models_on_air{device="d1"} 2`,
		`roger_edge_device_models_on_air{device="d5"} 0`,
	}, m["roger_edge_device_models_on_air"])
	// the dark keep their state and last-seen; a device never heard has no last-seen at all
	require.Equal(t, []string{
		`roger_edge_device_last_seen_timestamp_seconds{device="d1"} 1800000000`,
		`roger_edge_device_last_seen_timestamp_seconds{device="d2"} 1799999940`,
		`roger_edge_device_last_seen_timestamp_seconds{device="d3"} 1799996400`,
	}, m["roger_edge_device_last_seen_timestamp_seconds"])
}

func TestCountsAlertsAndSessions(t *testing.T) {
	m := parse(t, string(Render(fleet())))
	require.Equal(t, []string{
		`roger_edge_devices{state="trouble"} 1`, `roger_edge_devices{state="newdark"} 1`, `roger_edge_devices{state="heard"} 1`,
		`roger_edge_devices{state="air"} 1`, `roger_edge_devices{state="dark"} 1`,
	}, m["roger_edge_devices"])
	require.Equal(t, []string{
		`roger_edge_alerts_standing{rule="cpu_temp",answered="false"} 2`,
		`roger_edge_alerts_standing{rule="cpu_temp",answered="true"} 1`,
		`roger_edge_alerts_standing{rule="offline",answered="true"} 1`,
	}, m["roger_edge_alerts_standing"])
	require.Equal(t, []string{
		`roger_edge_alerts_raised_total{rule="cpu_temp"} 7`, `roger_edge_alerts_raised_total{rule="offline"} 4`,
	}, m["roger_edge_alerts_raised_total"])
	require.Equal(t, []string{
		`roger_edge_sessions_total{model="aya",outcome="served"} 2`,
		`roger_edge_sessions_total{model="gemma",outcome="refused"} 1`,
		`roger_edge_sessions_total{model="gemma",outcome="served"} 9`,
	}, m["roger_edge_sessions_total"])
}

func TestALabelValueCannotBreakTheFormat(t *testing.T) {
	body := string(Render(Snapshot{At: t0, Devices: []Device{{Label: "a\"b\\c\nd\x00\x1b[31m\xff", Kind: "board", State: edgescene.Air}}}))
	m := parse(t, body)
	require.Contains(t, m["roger_edge_device_info"][0], `device="a\"b\\c\nd[31m"`)
	require.NotContains(t, body, "\x00")
	require.NotContains(t, body, "\x1b")
	// and a device cannot grow a label without limit
	long := string(Render(Snapshot{At: t0, Devices: []Device{{Label: "d", Version: strings.Repeat("é", 500), State: edgescene.Air}}}))
	require.Contains(t, long, `roger_version="`+strings.Repeat("é", 64)+`"`)
}

// --- the server ---------------------------------------------------------------------------------

type rig struct {
	*Server
	mu      sync.Mutex
	now     time.Time
	reads   int
	err     error
	token   string
	refused []string
	served  []string
	bare    []string // forwarded requests refused because no token is set
}

func newRig() *rig {
	r := &rig{now: t0, token: "right"}
	r.Server = &Server{
		Read: func(time.Time) (Snapshot, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.reads++
			return fleet(), r.err
		},
		TokenHash: func() string {
			if r.token == "" {
				return ""
			}
			return HashToken(r.token)
		},
		Refused: func(a string) { r.mu.Lock(); defer r.mu.Unlock(); r.refused = append(r.refused, a) },
		NoToken: func(a string) { r.mu.Lock(); defer r.mu.Unlock(); r.bare = append(r.bare, a) },
		Served:  func(a string, _ time.Time) { r.mu.Lock(); defer r.mu.Unlock(); r.served = append(r.served, a) },
		Now:     func() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.now },
	}
	return r
}

func (r *rig) do(method, target, from string, hdr ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "http://127.0.0.1:9817"+target, nil)
	req.RemoteAddr = from
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

const lan, me = "192.168.0.44:5000", "127.0.0.1:5000"

func TestTheEndpointIsReadOnlyAndHasOnePath(t *testing.T) {
	r := newRig()
	for _, c := range []struct {
		method, target string
		want           int
	}{
		{"GET", "/metrics", 200}, {"HEAD", "/metrics", 200}, {"POST", "/metrics", 405}, {"DELETE", "/metrics", 405},
		{"PUT", "/metrics", 405}, {"GET", "/", 404}, {"GET", "/metrics/../x", 404}, {"GET", "/debug/pprof", 404},
		{"GET", "/metrics/", 404}, {"GET", "/METRICS", 404},
	} {
		w := r.do(c.method, c.target, me)
		require.Equal(t, c.want, w.Code, "%s %s", c.method, c.target)
		if c.want != 200 {
			require.NotContains(t, w.Body.String(), "roger_edge_")
		}
	}
	w := r.do("GET", "/metrics", me)
	require.Equal(t, ContentType, w.Header().Get("Content-Type"))
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	parse(t, w.Body.String())
	h := r.do("HEAD", "/metrics", "[::1]:9")
	require.Empty(t, h.Body.String())
	require.Equal(t, w.Header().Get("Content-Length"), h.Header().Get("Content-Length"))
	require.Equal(t, "GET, HEAD", r.do("POST", "/metrics", me).Header().Get("Allow"))
}

func TestARequestOffThisMachineNeedsTheToken(t *testing.T) {
	r := newRig()
	for _, c := range []struct {
		name   string
		target string
		hdr    []string
		want   int
	}{
		{"no header", "/metrics", nil, 401},
		{"wrong bearer", "/metrics", []string{"Authorization", "Bearer wrong"}, 401},
		{"empty bearer", "/metrics", []string{"Authorization", "Bearer "}, 401},
		{"query parameter", "/metrics?token=right&access_token=right", nil, 401},
		{"another scheme", "/metrics", []string{"Authorization", "Token right"}, 401},
		{"wrong basic", "/metrics", []string{"Authorization", "Basic " + "dTp3cm9uZw=="}, 401},
		{"right bearer", "/metrics", []string{"Authorization", "Bearer right"}, 200},
		{"right bearer, any case", "/metrics", []string{"Authorization", "bearer right"}, 200},
		{"right basic password", "/metrics", []string{"Authorization", "Basic " + "dTpyaWdodA=="}, 200},
		{"wrong token on a missing path", "/", []string{"Authorization", "Bearer wrong"}, 401},
		{"right token on a missing path", "/", []string{"Authorization", "Bearer right"}, 404},
	} {
		w := r.do("GET", c.target, lan, c.hdr...)
		require.Equal(t, c.want, w.Code, c.name)
		if c.want == 401 {
			require.Equal(t, "unauthorized\n", w.Body.String(), "a refusal says nothing about the token")
			require.NotEmpty(t, w.Header().Get("WWW-Authenticate"))
		}
	}
	// with no token set nothing off this machine is served, and this machine still is
	r.token = ""
	require.Equal(t, 401, r.do("GET", "/metrics", lan, "Authorization", "Bearer right").Code)
	require.Equal(t, 401, r.do("GET", "/metrics", lan, "Authorization", "Bearer ").Code)
	require.Equal(t, 200, r.do("GET", "/metrics", me).Code)
	r.TokenHash = nil
	require.Equal(t, 401, r.do("GET", "/metrics", "not-an-address").Code)
	// a replaced token stops working at once
	r = newRig()
	require.Equal(t, 200, r.do("GET", "/metrics", lan, "Authorization", "Bearer right").Code)
	r.token = "newer"
	require.Equal(t, 401, r.do("GET", "/metrics", lan, "Authorization", "Bearer right").Code)
	require.Equal(t, 200, r.do("GET", "/metrics", lan, "Authorization", "Bearer newer").Code)
	require.Equal(t, []string{"192.168.0.44", "192.168.0.44"}, r.served)
}

// A reverse proxy on this machine connects from loopback. Its forwarding headers take away the
// loopback pass, so what it forwards needs the token (metrics_export.feature, 2026-11-26).
func TestARequestAProxyForwardedNeedsTheToken(t *testing.T) {
	for _, h := range [][]string{
		{"X-Forwarded-For", "203.0.113.7"}, {"X-Forwarded-Host", "metrics.example"},
		{"X-Forwarded-Proto", "https"}, {"x-forwarded-port", "443"}, {"X-Forwarded-For", ""},
		{"Forwarded", "for=203.0.113.7"}, {"Via", "1.1 proxy"}, {"X-Real-IP", "203.0.113.7"},
		{"CF-Connecting-IP", "203.0.113.7"}, {"True-Client-IP", "203.0.113.7"},
	} {
		for _, from := range []string{me, "[::1]:5000"} {
			r := newRig()
			req := httptest.NewRequest("GET", "http://127.0.0.1:9817/metrics", nil)
			req.RemoteAddr = from
			req.Header[http.CanonicalHeaderKey(h[0])] = []string{h[1]} // present even when empty
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			require.Equal(t, 401, w.Code, "%s from %s", h[0], from)
			require.Equal(t, "unauthorized\n", w.Body.String())
			req.Header.Set("Authorization", "Bearer right")
			w = httptest.NewRecorder()
			r.ServeHTTP(w, req)
			require.Equal(t, 200, w.Code, "%s with the token", h[0])
		}
	}
	r := newRig()
	// a header that only looks like one is not one
	require.Equal(t, 200, r.do("GET", "/metrics", me, "X-Forwarded", "x", "Viaduct", "x", "Real-IP", "x").Code)
	// a forwarded address is never believed, from either side
	require.Equal(t, 401, r.do("GET", "/metrics", me, "X-Forwarded-For", "127.0.0.1").Code)
	require.Equal(t, 401, r.do("GET", "/metrics", lan, "X-Forwarded-For", "127.0.0.1").Code)
	require.Empty(t, r.bare, "a token is set, so nothing is told")
}

func TestWrongTokensThroughAProxyAreSlowedByTheConnection(t *testing.T) {
	r := newRig()
	for i := 0; i < WrongLimit; i++ {
		ip := "203.0.113." + strconv.Itoa(i+1)
		require.Equal(t, 401, r.do("GET", "/metrics", me, "X-Forwarded-For", ip, "Authorization", "Bearer no").Code)
	}
	require.Equal(t, 429, r.do("GET", "/metrics", me, "X-Forwarded-For", "198.51.100.1", "Authorization", "Bearer no").Code)
	require.Equal(t, []string{"127.0.0.1"}, r.refused)
	require.Equal(t, 200, r.do("GET", "/metrics", me, "X-Forwarded-For", "198.51.100.1", "Authorization", "Bearer right").Code)
	require.Equal(t, 200, r.do("GET", "/metrics", me).Code, "a local scraper is not slowed")
}

func TestAForwardedRequestWithNoTokenSetIsRefusedAndTold(t *testing.T) {
	r := newRig()
	r.token = ""
	require.Equal(t, 401, r.do("GET", "/metrics", me, "X-Forwarded-For", "203.0.113.7").Code)
	require.Equal(t, 401, r.do("GET", "/metrics", me, "Via", "1.1 proxy", "Authorization", "Bearer right").Code)
	require.Equal(t, []string{"127.0.0.1", "127.0.0.1"}, r.bare, "the host decides how often to record it")
	require.Equal(t, 200, r.do("GET", "/metrics", me).Code)
	// a request from another machine with no token set is not a proxy's: nothing is told
	require.Equal(t, 401, r.do("GET", "/metrics", lan).Code)
	require.Len(t, r.bare, 2)
	r.NoToken = nil
	require.Equal(t, 401, r.do("GET", "/metrics", me, "X-Real-IP", "203.0.113.7").Code)
}

func TestRepeatedWrongTokensAreSlowedAndToldOnce(t *testing.T) {
	r := newRig()
	for i := 0; i < WrongLimit; i++ {
		require.Equal(t, 401, r.do("GET", "/metrics", lan).Code)
	}
	w := r.do("GET", "/metrics", lan, "Authorization", "Bearer wrong")
	require.Equal(t, 429, w.Code)
	require.Equal(t, "60", w.Header().Get("Retry-After"))
	require.Equal(t, 429, r.do("GET", "/metrics", lan).Code)
	// the right token is still heard: whoever shares the collector's address cannot shut it out
	require.Equal(t, 200, r.do("GET", "/metrics", lan, "Authorization", "Bearer right").Code)
	require.Equal(t, 429, r.do("GET", "/metrics", lan).Code, "and a right token does not lift the slowing")
	require.Equal(t, []string{"192.168.0.44"}, r.refused)
	// another address and this machine are not slowed
	require.Equal(t, 200, r.do("GET", "/metrics", "192.168.0.45:1", "Authorization", "Bearer right").Code)
	require.Equal(t, 200, r.do("GET", "/metrics", me).Code)
	// a minute later it is heard again
	r.now = r.now.Add(Slowed)
	require.Equal(t, 200, r.do("GET", "/metrics", lan, "Authorization", "Bearer right").Code)
	// wrong tokens spread over more than the window never add up
	for i := 0; i < WrongLimit*2; i++ {
		r.now = r.now.Add(WrongWindow/WrongLimit + time.Second)
		require.Equal(t, 401, r.do("GET", "/metrics", lan).Code)
	}
	require.Len(t, r.refused, 1)
}

func TestTheTableOfOffendersIsBounded(t *testing.T) {
	r := newRig()
	addr := func(i int) string {
		return "10." + itoa(i>>16&255) + "." + itoa(i>>8&255) + "." + itoa(i&255) + ":1"
	}
	for i := 0; i < maxAddrs+10; i++ {
		require.Equal(t, 401, r.do("GET", "/metrics", addr(i)).Code)
	}
	require.Len(t, r.wrong, maxAddrs)
	r.now = r.now.Add(WrongWindow + time.Second)
	require.Equal(t, 401, r.do("GET", "/metrics", addr(maxAddrs+20)).Code)
	require.Len(t, r.wrong, 1, "the expired are dropped to make room")
}

func TestOnlyARequestAddressedByIPOrLocalhostIsAnswered(t *testing.T) {
	r := newRig()
	for host, want := range map[string]int{
		"127.0.0.1:9817": 200, "localhost:9817": 200, "LOCALHOST": 200, "[::1]:9817": 200, "192.168.0.10:9817": 200, "::1": 200,
		"evil.example:9817": 403, "evil.example": 403, "127.0.0.1.evil.example:9817": 403, "": 403,
	} {
		req := httptest.NewRequest("GET", "/metrics", nil)
		req.Host, req.RemoteAddr = host, me
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, want, w.Code, "Host %q", host)
		if want == 403 {
			require.Equal(t, "forbidden\n", w.Body.String())
		}
	}
}

func TestAnIPv6HostIsSlowedAsOneAcrossItsAddresses(t *testing.T) {
	r := newRig()
	for i := 0; i < WrongLimit; i++ {
		require.Equal(t, 401, r.do("GET", "/metrics", "[2001:db8:1:2::"+itoa(i)+"]:1").Code)
	}
	require.Equal(t, 429, r.do("GET", "/metrics", "[2001:db8:1:2:ffff::9]:1", "Authorization", "Bearer wrong").Code)
	require.Equal(t, 200, r.do("GET", "/metrics", "[2001:db8:1:3::1]:1", "Authorization", "Bearer right").Code, "another /64 is another host")
	require.Equal(t, []string{"2001:db8:1:2::/64"}, r.refused)
}

func itoa(i int) string {
	return string(rune('0'+i/100)) + string(rune('0'+i/10%10)) + string(rune('0'+i%10))
}

func TestAScrapeReadsTheEdgeOnceAndAnUnreadableEdgeIsAnError(t *testing.T) {
	r := newRig()
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); r.do("GET", "/metrics", me) }()
	}
	wg.Wait()
	require.Equal(t, 1, r.reads)
	r.now = r.now.Add(Fresh)
	r.err = errors.New("unreadable")
	w := r.do("GET", "/metrics", me)
	require.Equal(t, http.StatusServiceUnavailable, w.Code)
	require.NotContains(t, w.Body.String(), "roger_edge_")
	require.NotContains(t, w.Body.String(), "unreadable", "the reason stays on this machine")
	require.Equal(t, 503, r.do("HEAD", "/metrics", me).Code)
	require.Equal(t, 2, r.reads, "the failure is not retried for every scraper either")
	// a clock that stepped back does not pin a stale page forever
	r.err = nil
	r.now = r.now.Add(-time.Hour)
	require.Equal(t, 200, r.do("GET", "/metrics", me).Code)

	// with no clock given it uses the real one, and stamps the scrape itself
	s := &Server{Read: func(time.Time) (Snapshot, error) { return Snapshot{}, nil }}
	req := httptest.NewRequest("GET", "http://localhost:9817/metrics", nil)
	req.RemoteAddr = me
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	require.Equal(t, 200, rec.Code)
	require.NotContains(t, rec.Body.String(), "roger_edge_scrape_timestamp_seconds -")
}

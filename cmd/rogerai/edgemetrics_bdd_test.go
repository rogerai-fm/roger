package main

// Executable pins for features/edge/metrics_export.feature: the /metrics endpoint an outside
// dashboard reads. Every scenario runs the real command, the real host and the real handler; a
// request "from another machine" is the same handler given that machine's address.

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cucumber/godog"

	"rogerai.fm/roger/v7/internal/bddrun"
	"rogerai.fm/roger/v7/internal/edge"
	"rogerai.fm/roger/v7/internal/edgemetrics"
	"rogerai.fm/roger/v7/internal/edgescene"
	"rogerai.fm/roger/v7/internal/netbind"
	"rogerai.fm/roger/v7/internal/protocol"
	"rogerai.fm/roger/v7/internal/store"
)

var (
	mxToken  = regexp.MustCompile(`rgm_[0-9a-f]{48}`)
	mxSample = regexp.MustCompile(`^(roger_edge_[a-z0-9_]+)(\{([a-z_]+="(\\\\|\\"|\\n|[^"\\\n])*",?)*\})? -?[0-9.e+-]+$`)
)

const mxLAN = "192.168.0.44:50000"

type mx struct {
	t          *testing.T
	h          *edgeHost
	out        string
	code       int
	token, old string
	resp       *httptest.ResponseRecorder
	all        []*httptest.ResponseRecorder
	logs       bytes.Buffer
	now        time.Time
	step       time.Duration
	reads      atomic.Int64
	took       time.Duration
	before     map[string]float64
	phone      string
	dialErr    error
	dialed     bool
	wantCounts map[string]int
	fwd        []string // the forwarding header a scenario's proxy sends
}

// --- the machine --------------------------------------------------------------------------------

func (s *mx) authority() error {
	offline(s.t)
	s.t.Setenv(edge.EnvDiscovery, "0")
	if out, code := edgeRun(s.t, "edge", "authority", "local", "shed"); code != 0 {
		return errf("could not make the authority: %s", out)
	}
	if out, code := edgeRun(s.t, "edge", "enroll", "shed"); code != 0 {
		return errf("could not enroll the authority: %s", out)
	}
	return s.boot()
}

func (s *mx) boot() error {
	if s.h != nil {
		s.h.stopMetrics()
		s.h.closeListeners()
	}
	h, err := newEdgeHost("roger-desk")
	if err != nil {
		return err
	}
	h.startAuthority()
	s.t.Cleanup(func() { h.stopMetrics(); h.closeListeners() })
	s.h = h
	return s.sync()
}

// sync is the host's next pass, and gives the endpoint a clock the scenario steps.
func (s *mx) sync() error {
	s.h.syncMetrics()
	if m := s.serving(); m != nil {
		m.srv.Handler.(*edgemetrics.Server).Now = func() time.Time { return s.now }
	}
	return nil
}

func (s *mx) serving() *edgeMetricsServing {
	s.h.mu.Lock()
	defer s.h.mu.Unlock()
	return s.h.metrics
}

func (s *mx) member() error {
	offline(s.t) // a machine with no root of its own
	s.h = nil
	return nil
}

func (s *mx) run(args string) error {
	s.out, s.code = edgeRun(s.t, append([]string{"edge", "metrics"}, strings.Fields(args)...)...)
	if tok := mxToken.FindString(s.out); tok != "" {
		s.old, s.token = s.token, tok
	}
	if s.h == nil {
		return nil
	}
	return s.sync()
}

func (s *mx) onLAN() error {
	if err := s.run("on --to-lan"); err != nil {
		return err
	}
	if s.code != 0 || s.token == "" || s.serving() == nil {
		return errf("metrics did not come up for the LAN:\n%s", s.out)
	}
	return nil
}

func (s *mx) on() error {
	if err := s.run("on"); err != nil {
		return err
	}
	if s.serving() == nil {
		return errf("metrics did not come up:\n%s", s.out)
	}
	return nil
}

// --- requests -----------------------------------------------------------------------------------

func (s *mx) do(method, target, from string, hdr ...string) *httptest.ResponseRecorder {
	s.now = s.now.Add(s.step)
	req := httptest.NewRequest(method, "http://127.0.0.1:9817"+target, nil)
	req.RemoteAddr = from
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	s.serving().srv.Handler.ServeHTTP(w, req)
	s.resp = w
	s.all = append(s.all, w)
	return w
}

func (s *mx) scrape() error {
	if s.serving() == nil {
		if err := s.on(); err != nil {
			return err
		}
	}
	s.do("GET", "/metrics", "127.0.0.1:40000")
	return nil
}

func (s *mx) body() string { return s.resp.Body.String() }

// samples are the response's sample lines by metric, after checking every line parses.
func (s *mx) samples() (map[string][]string, error) {
	if s.resp.Code != 200 {
		return nil, errf("the scrape was answered %d: %s", s.resp.Code, s.body())
	}
	return mxParse(s.body())
}

func mxParse(body string) (map[string][]string, error) {
	out, typed := map[string][]string{}, map[string]bool{}
	helped := ""
	for _, l := range strings.Split(strings.TrimSuffix(body, "\n"), "\n") {
		switch {
		case strings.HasPrefix(l, "# HELP roger_edge_"):
			helped = strings.Fields(l)[2]
		case strings.HasPrefix(l, "# TYPE "):
			f := strings.Fields(l)
			if len(f) != 4 || f[2] != helped {
				return nil, errf("a TYPE line without its HELP line before it: %q", l)
			}
			typed[f[2]] = true
		default:
			g := mxSample.FindStringSubmatch(l)
			if g == nil {
				return nil, errf("a line does not parse: %q", l)
			}
			if !typed[g[1]] {
				return nil, errf("%s has a sample before its TYPE line", g[1])
			}
			out[g[1]] = append(out[g[1]], l)
		}
	}
	return out, nil
}

func (s *mx) value(metric, labels string) (float64, bool) {
	m, err := s.samples()
	if err != nil {
		return 0, false
	}
	for _, l := range m[metric] {
		if strings.HasPrefix(l, metric+labels+" ") || (!strings.HasSuffix(labels, "}") && strings.HasPrefix(l, metric+labels)) {
			v, _ := strconv.ParseFloat(l[strings.LastIndex(l, " ")+1:], 64)
			return v, true
		}
	}
	return 0, false
}

func (s *mx) must(want ...string) error {
	for _, w := range want {
		if !strings.Contains(s.out, w) {
			return errf("the output does not say %q:\n%s", w, s.out)
		}
	}
	return nil
}

// --- the Edge under test ------------------------------------------------------------------------

func mxF(v float64) *float64 { return &v }

// mxNode is a device in one of the states the board draws.
func mxNode(i int, name, kind, state string, now time.Time) store.EdgeNode {
	n := store.EdgeNode{ID: fmt.Sprintf("n_%040x", i+1000), Name: name, Kind: kind,
		Presence: string(edge.PresenceVerified), LastSeen: now.Unix()}
	res := &store.EdgeResources{CPUTempC: mxF(50), CPULoad1: mxF(0.5), RAMUsedGB: 4, RAMTotalGB: 8, ReadAt: now.Unix(),
		Disks: []store.EdgeDisk{{UsedGB: 10, TotalGB: 100}}}
	lan := []store.EdgeTransport{{Kind: "lan", Addr: fmt.Sprintf("10.9.%d.%d:7000", i/250, i%250+1), Fingerprint: fmt.Sprintf("%064x", i+1)}}
	switch state {
	case "air":
		n.Transports = lan
		n.Instances = []store.EdgeInstance{{Name: "roger", Bands: []string{"gemma-3n"}, Resources: res,
			Software: &store.EdgeSoftware{Roger: "7.1.0", Hostname: "host-" + name}}}
	case "heard":
	case "trouble":
		n.Transports = lan
		res.CPUTempC = mxF(95)
		n.Instances = []store.EdgeInstance{{Name: "roger", Resources: res}}
	case "newdark":
		n.Presence, n.LastSeen = string(edge.PresenceDark), now.Add(-time.Hour).Unix()
		res.CPUTempC, res.ReadAt = mxF(70), n.LastSeen
		n.Instances = []store.EdgeInstance{{Name: "roger", Bands: []string{"gemma-3n"}, Resources: res}}
	case "dark":
		n.Presence, n.LastSeen = string(edge.PresenceDark), now.Add(-9*24*time.Hour).Unix()
	}
	return n
}

// seed puts devices on the Edge and lets the authority judge them once.
func (s *mx) seed(nodes ...store.EdgeNode) error {
	for _, n := range nodes {
		if _, err := s.h.st.fleet.Enroll(n); err != nil {
			return err
		}
	}
	if err := s.h.st.save(); err != nil {
		return err
	}
	hs, err := edge.FleetHealth(s.h.st.fleet, time.Now())
	if err != nil {
		return err
	}
	_, alerts, err := edgeEvaluateAlerts(hs, time.Now())
	if err != nil {
		return err
	}
	return edgeMetricsCount(alerts, nil, time.Now())
}

func (s *mx) fleetOf(counts map[string]int) error {
	var nodes []store.EdgeNode
	i := 0
	for _, st := range []string{"air", "heard", "trouble", "newdark", "dark"} {
		for k := 0; k < counts[st]; k++ {
			kind := []string{"board", "host", "mobile"}[i%3]
			nodes = append(nodes, mxNode(i, fmt.Sprintf("%s-%04d", st, i), kind, st, time.Now()))
			i++
		}
	}
	return s.seed(nodes...)
}

func (s *mx) threeDevices() error {
	now := time.Now()
	return s.seed(mxNode(1, "garage", "host", "air", now), mxNode(2, "pi-barn", "board", "trouble", now), mxNode(3, "pocket", "mobile", "dark", now))
}

func (s *mx) label(name string) string {
	nodes, _ := s.h.st.fleet.List()
	for _, n := range nodes {
		if n.Name == name {
			return edgeMetricsLabel(n.ID)
		}
	}
	return ""
}

// --- the steps ----------------------------------------------------------------------------------

func (s *mx) nothingListening() error {
	if s.h == nil {
		return nil
	}
	if err := s.sync(); err != nil {
		return err
	}
	if m := s.serving(); m != nil {
		return errf("the endpoint is listening on %s", m.ln.Addr())
	}
	return nil
}

func (s *mx) statusSays(want string) error {
	if err := s.run("status"); err != nil {
		return err
	}
	return s.must(want)
}

func (s *mx) loopbackOnly() error {
	m := s.serving()
	if m == nil {
		return errf("nothing is listening:\n%s", s.out)
	}
	host, _, _ := net.SplitHostPort(m.ln.Addr().String())
	if host != "127.0.0.1" || len(netbind.Addrs(m.ln)) > 1 {
		return errf("the endpoint listens on %v", m.ln.Addr())
	}
	return nil
}

func (s *mx) survivesRestart() error {
	if err := s.boot(); err != nil {
		return err
	}
	return s.loopbackOnly()
}

func (s *mx) lanAddress() error {
	m := s.serving()
	if m == nil || !m.conf.LAN {
		return errf("the endpoint is not up for the LAN:\n%s", s.out)
	}
	for _, a := range netbind.Addrs(m.ln) {
		ip := a.(*net.TCPAddr).IP
		if !edgeIsLoopback(ip) && !edgeIsPrivate(ip) {
			return errf("the endpoint listens on %s, which is not this machine or its LAN", ip)
		}
	}
	return nil
}

func (s *mx) tokenStoredAndPrintedOnce() error {
	if s.token == "" || strings.Count(s.out, s.token) != 1 {
		return errf("the token was not printed exactly once:\n%s", s.out)
	}
	fi, err := os.Stat(edgeMetricsFile("metrics-token"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		return errf("the token file is not owner-only: %v %v", fi, err)
	}
	for _, name := range []string{"metrics-token", "metrics.json"} {
		if b, _ := os.ReadFile(edgeMetricsFile(name)); bytes.Contains(b, []byte(s.token)) {
			return errf("%s holds the token itself", name)
		}
	}
	for _, again := range []string{"status", "token", "on --to-lan"} {
		if out, _ := edgeRun(s.t, append([]string{"edge", "metrics"}, strings.Fields(again)...)...); strings.Contains(out, s.token) {
			return errf("`roger edge metrics %s` printed the token again", again)
		}
	}
	return nil
}

func (s *mx) refusesNotAuthority() error {
	if s.code == 0 {
		return errf("the command did not refuse:\n%s", s.out)
	}
	if edgeMetricsLoad().On {
		return errf("a refused command turned metrics on")
	}
	return s.must("the authority serves the Edge's metrics")
}

func (s *mx) sameTokenAgain() error {
	tok := s.token
	if err := s.run("on --to-lan"); err != nil {
		return err
	}
	if mxToken.MatchString(s.out) {
		return errf("turning it on again made a new token:\n%s", s.out)
	}
	if w := s.do("GET", "/metrics", mxLAN, "Authorization", "Bearer "+tok); w.Code != 200 {
		return errf("the kept token was answered %d", w.Code)
	}
	return nil
}

func (s *mx) withToken(tok string, want int) error {
	if w := s.do("GET", "/metrics", mxLAN, "Authorization", "Bearer "+tok); w.Code != want {
		return errf("answered %d, not %d", w.Code, want)
	}
	return nil
}

func (s *mx) oldRefused() error { return s.withToken(s.old, 401) }
func (s *mx) newServed() error  { return s.withToken(s.token, 200) }

func (s *mx) remoteWith(credential string) error {
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte("scraper:"+s.token))
	switch credential {
	case "no Authorization header":
		s.do("GET", "/metrics", mxLAN)
	case "a wrong bearer token":
		s.do("GET", "/metrics", mxLAN, "Authorization", "Bearer rgm_"+strings.Repeat("0", 48))
	case "the token as a query parameter":
		s.do("GET", "/metrics?token="+s.token+"&access_token="+s.token, mxLAN)
	case "the right bearer token":
		s.do("GET", "/metrics", mxLAN, "Authorization", "Bearer "+s.token)
	case "the right token as basic-auth password":
		s.do("GET", "/metrics", mxLAN, "Authorization", basic)
	default:
		return godog.ErrPending
	}
	return nil
}

func (s *mx) answered(status int) error {
	if s.resp.Code != status {
		return errf("answered %d, not %d: %s", s.resp.Code, status, s.body())
	}
	return nil
}

func (s *mx) refusedSaysNothing() error {
	if s.resp.Code == 200 {
		return nil
	}
	if strings.Contains(s.body(), "roger_edge_") || s.body() != "unauthorized\n" {
		return errf("a refusal said %q", s.body())
	}
	return nil
}

func (s *mx) rightAndWrong() error {
	prev := log.Writer()
	log.SetOutput(&s.logs)
	defer log.SetOutput(prev)
	s.all = nil
	wrong := "rgm_" + strings.Repeat("f", 48)
	s.do("GET", "/metrics", mxLAN, "Authorization", "Bearer "+wrong)
	s.do("GET", "/metrics?token="+wrong, mxLAN)
	s.do("GET", "/metrics", mxLAN, "Authorization", "Bearer "+s.token)
	s.do("POST", "/metrics", mxLAN, "Authorization", "Bearer "+s.token)
	s.old = wrong
	return nil
}

func (s *mx) noTokenAnywhere() error {
	seen := s.logs.String()
	for _, w := range s.all {
		seen += w.Body.String() + fmt.Sprint(w.Header())
	}
	if b, err := os.ReadFile(edgeMetricsFile("metrics-read.json")); err == nil {
		seen += string(b)
	}
	for _, tok := range []string{s.token, s.old} {
		if strings.Contains(seen, tok) || strings.Contains(seen, edgemetrics.HashToken(tok)) {
			return errf("a token reached a log line or a response")
		}
	}
	return nil
}

func (s *mx) lanConnects() error {
	m := s.serving()
	_, port, _ := net.SplitHostPort(m.ln.Addr().String())
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		ipn, ok := a.(*net.IPNet)
		if !ok || ipn.IP.IsLoopback() || ipn.IP.To4() == nil {
			continue
		}
		s.dialed = true
		c, err := net.DialTimeout("tcp", net.JoinHostPort(ipn.IP.String(), port), time.Second)
		if err == nil {
			_ = c.Close()
			return errf("the port answered on %s", ipn.IP)
		}
		s.dialErr = err
	}
	return nil
}

func (s *mx) connectionRefused() error {
	if s.dialed && s.dialErr == nil {
		return errf("the connection was not refused")
	}
	return s.loopbackOnly() // and on a machine with no LAN address at all, the bind is the proof
}

func (s *mx) requestIs(method, path string) error {
	s.do(method, path, "127.0.0.1:40000")
	return nil
}

func (s *mx) wrongBurst(n int) error {
	s.step = time.Second
	for i := 0; i < n; i++ {
		if w := s.do("GET", "/metrics", mxLAN, "Authorization", "Bearer nope"); w.Code != 401 {
			return errf("wrong token %d was answered %d", i+1, w.Code)
		}
	}
	return nil
}

func (s *mx) slowedForAMinute() error {
	if w := s.do("GET", "/metrics", mxLAN, "Authorization", "Bearer nope"); w.Code != 429 {
		return errf("the next wrong token was answered %d", w.Code)
	}
	return nil
}

func (s *mx) rightTokenStillHeard() error {
	if w := s.do("GET", "/metrics", mxLAN, "Authorization", "Bearer "+s.token); w.Code != 200 {
		return errf("the right token was answered %d", w.Code)
	}
	if w := s.do("GET", "/metrics", mxLAN, "Authorization", "Bearer nope"); w.Code != 429 {
		return errf("after the right token, a wrong one was answered %d", w.Code)
	}
	s.now = s.now.Add(edgemetrics.Slowed)
	if w := s.do("GET", "/metrics", mxLAN, "Authorization", "Bearer nope"); w.Code != 401 {
		return errf("a minute later a wrong token was answered %d", w.Code)
	}
	return nil
}

func (s *mx) refusedRecordedOnce() error {
	id, _, _, _ := edgeIdentityStore().LoadIdentity()
	n, _, err := s.h.st.fleet.Get(id.NodeID)
	if err != nil {
		return err
	}
	got := 0
	for _, e := range n.History {
		if e.What == "metrics refused" && strings.Contains(e.Detail, "192.168.0.44") {
			got++
		}
	}
	if got != 1 {
		return errf("the events record the refusal %d times", got)
	}
	return nil
}

// --- a proxy on this machine (approved 2026-11-26) ----------------------------------------------

const mxMe = "127.0.0.1:40000"

func (s *mx) tokenSet() error {
	if err := s.run("token --new"); err != nil {
		return err
	}
	if s.token == "" {
		return errf("no token was made:\n%s", s.out)
	}
	return nil
}

// forwardedBy splits "Name: value" into a header pair. A header with no value is still sent.
func forwardedBy(line string) ([]string, error) {
	name, value, ok := strings.Cut(line, ":")
	if !ok || strings.TrimSpace(name) == "" {
		return nil, errf("%q is not a header", line)
	}
	return []string{strings.TrimSpace(name), strings.TrimSpace(value)}, nil
}

func (s *mx) carriesHeader(line string) error {
	h, err := forwardedBy(line)
	s.fwd = h
	if err == nil {
		s.do("GET", "/metrics", mxMe, h...)
	}
	return err
}

func (s *mx) refusedWithoutToken() error {
	if err := s.answered(401); err != nil {
		return err
	}
	return s.refusedSaysNothing()
}

func (s *mx) forwardedWithToken() error {
	if w := s.do("GET", "/metrics", mxMe, append(s.fwd, "Authorization", "Bearer "+s.token)...); w.Code != 200 {
		return errf("with the right token it was answered %d", w.Code)
	}
	return nil
}

func (s *mx) localNoHeader() error {
	s.do("GET", "/metrics", mxMe)
	return nil
}

func (s *mx) fromCarries(where, line string) error {
	h, err := forwardedBy(line)
	if err != nil {
		return err
	}
	from := mxMe
	if where == "another" {
		from = mxLAN
	}
	s.fwd = h
	s.do("GET", "/metrics", from, h...)
	return nil
}

func (s *mx) wrongThroughProxy(n int) error {
	s.step = time.Second
	for i := 0; i < n; i++ {
		ip := fmt.Sprintf("203.0.113.%d", i+1)
		if w := s.do("GET", "/metrics", mxMe, "X-Forwarded-For", ip, "Authorization", "Bearer nope"); w.Code != 401 {
			return errf("wrong token %d through the proxy was answered %d", i+1, w.Code)
		}
	}
	return nil
}

func (s *mx) nextWrongThroughProxy() error {
	if w := s.do("GET", "/metrics", mxMe, "X-Forwarded-For", "198.51.100.9", "Authorization", "Bearer nope"); w.Code != 429 {
		return errf("the next wrong token through the proxy was answered %d", w.Code)
	}
	return nil
}

func (s *mx) rightThroughProxy() error {
	if w := s.do("GET", "/metrics", mxMe, "X-Forwarded-For", "198.51.100.9", "Authorization", "Bearer "+s.token); w.Code != 200 {
		return errf("the right token through the proxy was answered %d", w.Code)
	}
	return nil
}

func (s *mx) localStillServed() error {
	if w := s.do("GET", "/metrics", mxMe); w.Code != 200 {
		return errf("a local scraper was answered %d", w.Code)
	}
	return nil
}

func (s *mx) onNoToken() error {
	if err := s.on(); err != nil {
		return err
	}
	if edgeMetricsTokenHash() != "" {
		return errf("a token is set")
	}
	return nil
}

func (s *mx) bareRecordedOnce() error {
	s.do("GET", "/metrics", mxMe, s.fwd...) // a second one inside the minute is not recorded again
	id, _, _, _ := edgeIdentityStore().LoadIdentity()
	n, _, err := s.h.st.fleet.Get(id.NodeID)
	if err != nil {
		return err
	}
	got := 0
	for _, e := range n.History {
		if e.What == "metrics refused" && strings.Contains(e.Detail, "proxy") && strings.Contains(e.Detail, "no token is set") {
			got++
		}
	}
	if got != 1 {
		return errf("the events record the forwarded refusal %d times", got)
	}
	return nil
}

func mxGuide() (string, error) {
	b, err := os.ReadFile("../../docs/edge-metrics.md")
	return strings.Join(strings.Fields(strings.ToLower(string(b))), " "), err
}

func (s *mx) guideCovers() error {
	g, err := mxGuide()
	if err != nil {
		return err
	}
	if !strings.Contains(g, "a request that carries a forwarding header needs the token") {
		return errf("the guide does not say a forwarded request needs the token")
	}
	return nil
}

func (s *mx) guideLimits() error {
	g, err := mxGuide()
	if err != nil {
		return err
	}
	for _, want := range []string{"tunnel", "sends no forwarding header", "still looks like this machine"} {
		if !strings.Contains(g, want) {
			return errf("the guide does not say %q", want)
		}
	}
	return nil
}

func (s *mx) contentType(want string) error {
	if got := s.resp.Header().Get("Content-Type"); got != want {
		return errf("Content-Type is %q", got)
	}
	return nil
}

func (s *mx) everyMetricDescribed() error {
	_, err := s.samples()
	if err == nil && strings.Count(s.body(), "# TYPE ") != strings.Count(s.body(), "# HELP ") {
		err = errf("HELP and TYPE lines do not pair up")
	}
	return err
}

func (s *mx) eachDeviceInfo() error {
	for name, kind := range map[string]string{"garage": "machine", "pi-barn": "board", "pocket": "phone"} {
		if v, ok := s.value("roger_edge_device_info", fmt.Sprintf(`{device="%s",kind="%s",roger_version="`, s.label(name), kind)); !ok || v != 1 {
			return errf("%s has no info series of kind %s:\n%s", name, kind, s.body())
		}
	}
	return nil
}

func (s *mx) eachDeviceOneState() error {
	want := map[string]string{"garage": "air", "pi-barn": "trouble", "pocket": "dark"}
	for name, st := range want {
		on := 0
		for _, nm := range edgescene.Names {
			v, ok := s.value("roger_edge_device_state", fmt.Sprintf(`{device="%s",state="%s"}`, s.label(name), nm))
			if !ok {
				return errf("%s has no sample for state %s", name, nm)
			}
			if v == 1 {
				on++
				if nm != st {
					return errf("%s is %s, not %s", name, nm, st)
				}
			}
		}
		if on != 1 {
			return errf("%s has %d states on", name, on)
		}
	}
	return nil
}

func (s *mx) eachDeviceLastSeen() error {
	for _, name := range []string{"garage", "pi-barn", "pocket"} {
		v, ok := s.value("roger_edge_device_last_seen_timestamp_seconds", fmt.Sprintf(`{device="%s"}`, s.label(name)))
		if !ok || v < 1.7e9 || v > float64(time.Now().Unix()) {
			return errf("%s has last-seen %v", name, v)
		}
	}
	return nil
}

func (s *mx) stateNamesAreEdgescenes() error {
	if err := s.threeDevices(); err != nil {
		return err
	}
	if err := s.scrape(); err != nil {
		return err
	}
	m, err := s.samples()
	if err != nil {
		return err
	}
	names, got := map[string]bool{}, map[string]bool{}
	for _, nm := range edgescene.Names {
		names[nm] = true
	}
	re := regexp.MustCompile(`state="([^"]*)"`)
	for _, metric := range []string{"roger_edge_device_state", "roger_edge_devices"} {
		for _, l := range m[metric] {
			st := re.FindStringSubmatch(l)[1]
			if !names[st] {
				return errf("state %q is not one of edgescene's", st)
			}
			got[st] = true
		}
	}
	if len(got) != len(names) {
		return errf("the states served are %v", got)
	}
	return nil
}

func (s *mx) machineAndBoardReadings() error {
	now := time.Now()
	m := mxNode(1, "bench", "host", "air", now)
	r := m.Instances[0].Resources
	r.CPUTempC, r.CPULoad1, r.Disks = mxF(61.5), mxF(0.42), []store.EdgeDisk{{UsedGB: 40, TotalGB: 100}, {UsedGB: 1, TotalGB: 100}}
	b := mxNode(2, "pi-gate", "board", "air", now)
	b.Instances[0].Resources = &store.EdgeResources{CPULoad1: mxF(0.1), ReadAt: now.Unix()}
	return s.seed(m, b)
}

func (s *mx) machineReadings() error {
	for metric, want := range map[string]float64{"cpu_temperature_celsius": 61.5, "load1": 0.42, "disk_used_ratio": 0.4, "memory_used_ratio": 0.5} {
		if v, ok := s.value("roger_edge_device_"+metric, fmt.Sprintf(`{device="%s"}`, s.label("bench"))); !ok || v != want {
			return errf("the machine's %s is %v (%v)", metric, v, ok)
		}
	}
	return nil
}

func (s *mx) absent(name string, metrics ...string) error {
	for _, metric := range metrics {
		if v, ok := s.value("roger_edge_device_"+metric, fmt.Sprintf(`{device="%s"}`, s.label(name))); ok {
			return errf("%s has a %s series (%v)", name, metric, v)
		}
	}
	return nil
}

func (s *mx) boardNoTemperature() error { return s.absent("pi-gate", "cpu_temperature_celsius") }

func (s *mx) noMissingAsZero() error {
	for _, metric := range []string{"memory_used_ratio", "disk_used_ratio", "battery_ratio", "cpu_temperature_celsius"} {
		if v, ok := s.value("roger_edge_device_"+metric, fmt.Sprintf(`{device="%s"}`, s.label("pi-gate"))); ok && v == 0 {
			return errf("a missing %s is served as 0", metric)
		}
	}
	return nil
}

func (s *mx) darkBoard() error { return s.seed(mxNode(1, "pi-loft", "board", "newdark", time.Now())) }

func (s *mx) darkStateAndLastSeen() error {
	lbl := s.label("pi-loft")
	on, _ := s.value("roger_edge_device_state", fmt.Sprintf(`{device="%s",state="newdark"}`, lbl))
	seen, _ := s.value("roger_edge_device_last_seen_timestamp_seconds", fmt.Sprintf(`{device="%s"}`, lbl))
	if ago := time.Since(time.Unix(int64(seen), 0)); on != 1 || ago < 59*time.Minute || ago > 61*time.Minute {
		return errf("the dark board: dark states on %v, last seen %s ago", on, ago)
	}
	return nil
}

func (s *mx) darkNoReadings() error {
	return s.absent("pi-loft", "cpu_temperature_celsius", "load1", "disk_used_ratio", "memory_used_ratio", "battery_ratio", "models_on_air")
}

func (s *mx) bigEdge(total, air, heard, trouble, newdark, dark int) error {
	if air+heard+trouble+newdark+dark != total {
		return errf("the example does not add up")
	}
	// this machine is one of the devices on air
	s.wantCounts = map[string]int{"air": air, "heard": heard, "trouble": trouble, "newdark": newdark, "dark": dark}
	return s.fleetOf(map[string]int{"air": air - 1, "heard": heard, "trouble": trouble, "newdark": newdark, "dark": dark})
}

func (s *mx) fiveCounts() error {
	m, err := s.samples()
	if err != nil {
		return err
	}
	if len(m["roger_edge_devices"]) != 5 {
		return errf("roger_edge_devices has %d samples", len(m["roger_edge_devices"]))
	}
	for st, want := range s.wantCounts {
		if v, _ := s.value("roger_edge_devices", fmt.Sprintf(`{state="%s"}`, st)); int(v) != want {
			return errf("%s is %v, not %d", st, v, want)
		}
	}
	return nil
}

func (s *mx) nearbyAndRogersNotCounted() error {
	total := 0.0
	for _, st := range edgescene.Names {
		v, _ := s.value("roger_edge_devices", fmt.Sprintf(`{state="%s"}`, st))
		total += v
	}
	m, _ := s.samples()
	if int(total) != 268 || len(m["roger_edge_device_info"]) != 268 {
		return errf("%v devices counted, %d described", total, len(m["roger_edge_device_info"]))
	}
	if _, ok := s.value("roger_edge_devices", `{state="near"}`); ok {
		return errf("nearby is counted as a state of the Edge's devices")
	}
	return nil
}

func (s *mx) standingCalls() error {
	now := time.Now()
	if err := s.seed(mxNode(1, "pi-a", "board", "trouble", now), mxNode(2, "pi-b", "board", "trouble", now), mxNode(3, "pi-c", "board", "newdark", now)); err != nil {
		return err
	}
	nodes, _ := s.h.st.fleet.List()
	for _, n := range nodes {
		if n.Name == "pi-c" {
			return edgeAlertLog().Roger("offline", n.ID, "the owner", now)
		}
	}
	return errf("no node to ROGER")
}

func (s *mx) sampleIs(metric, labels string, want int) error {
	if v, ok := s.value(metric, labels); !ok || int(v) != want {
		return errf("%s%s is %v (%v):\n%s", metric, labels, v, ok, strings.Join(grepLines(s.body(), metric), "\n"))
	}
	return nil
}

func grepLines(body, has string) (out []string) {
	for _, l := range strings.Split(body, "\n") {
		if strings.Contains(l, has) && !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return out
}

func mxSession(req, band string, refused bool) edge.Session {
	o := edge.OutcomeServed
	if refused {
		o = edge.OutcomeRefused
	}
	return edge.Session{Request: req, Band: band, Outcome: o, Receipts: []protocol.UsageReceipt{{RequestID: req}},
		Answer: "the prompt said the garden code is 4471"}
}

func (s *mx) totals() map[string]float64 {
	out := map[string]float64{}
	m, _ := s.samples()
	for _, metric := range []string{"roger_edge_alerts_raised_total", "roger_edge_sessions_total"} {
		for _, l := range m[metric] {
			i := strings.LastIndex(l, " ")
			out[l[:i]], _ = strconv.ParseFloat(l[i+1:], 64)
		}
	}
	return out
}

func (s *mx) countersRead() error {
	if err := s.seed(mxNode(1, "pi-a", "board", "trouble", time.Now())); err != nil {
		return err
	}
	if err := edgeMetricsCount(nil, []edge.Session{mxSession("r1", "gemma-3n", false), mxSession("r2", "gemma-3n", true)}, time.Now()); err != nil {
		return err
	}
	if err := s.scrape(); err != nil {
		return err
	}
	s.before = s.totals()
	if len(s.before) != 3 {
		return errf("the counters first read as %v", s.before)
	}
	return nil
}

func (s *mx) moreThenRestart() error {
	if err := s.seed(mxNode(2, "pi-b", "board", "trouble", time.Now()), mxNode(3, "pi-c", "board", "newdark", time.Now())); err != nil {
		return err
	}
	// r1 is seen again (one session, not two); r3 is new
	if err := edgeMetricsCount(nil, []edge.Session{mxSession("r1", "gemma-3n", false), mxSession("r3", "", false)}, time.Now()); err != nil {
		return err
	}
	return s.boot()
}

func (s *mx) neverLower() error {
	after := s.totals()
	for k, v := range s.before {
		if after[k] < v {
			return errf("%s went from %v to %v", k, v, after[k])
		}
	}
	want := map[string]float64{
		`roger_edge_alerts_raised_total{rule="cpu_temp"}`: 2, `roger_edge_alerts_raised_total{rule="offline"}`: 1,
		`roger_edge_sessions_total{model="gemma-3n",outcome="served"}`: 1, `roger_edge_sessions_total{model="gemma-3n",outcome="refused"}`: 1,
		`roger_edge_sessions_total{model="unknown",outcome="served"}`: 1,
	}
	for k, v := range want {
		if after[k] != v {
			return errf("%s is %v, not %v (all: %v)", k, after[k], v, after)
		}
	}
	return nil
}

// A name the fleet itself would refuse today; the endpoint does not lean on that, so these two
// scenarios hand the snapshot the record directly.
func (s *mx) namedPhone(name string) error {
	s.phone = name
	// and a phone with a name the fleet does take, so the served response is checked too
	return s.seed(mxNode(8, "ninas-iphone", "mobile", "air", time.Now()))
}

func (s *mx) renderNamed(names bool) string {
	now := time.Now()
	n := mxNode(7, "x", "mobile", "air", now)
	n.Name = s.phone
	snap := edgeMetricsSnapshot([]store.EdgeNode{n}, nil, "", nil, edgeMetricsCounters{}, names, now)
	s.resp = httptest.NewRecorder()
	_, _ = s.resp.Write(edgemetrics.Render(snap))
	return s.body()
}

func (s *mx) shortIDAndNoName() error {
	served := s.body()
	if s.resp.Code != 200 || strings.Contains(served, "ninas-iphone") || !strings.Contains(served, `device="`+s.label("ninas-iphone")+`"`) {
		return errf("the served response names the phone:\n%s", strings.Join(grepLines(served, "device_info"), "\n"))
	}
	body := s.renderNamed(false)
	if strings.Contains(body, "Nina") || strings.Contains(body, "iPhone") || !regexp.MustCompile(`device="d[0-9a-f]{10}"`).MatchString(body) {
		return errf("the response names the phone:\n%s", body)
	}
	return nil
}

func (s *mx) turnOnNames() error { return s.run("on --names") }

func (s *mx) labelIsName() error {
	if !edgeMetricsLoad().Names {
		return errf("--names was not saved")
	}
	s.do("GET", "/metrics", "127.0.0.1:40000")
	if served := s.body(); !strings.Contains(served, `device="ninas-iphone",kind="phone"`) {
		return errf("the served label is not the owner's name:\n%s", strings.Join(grepLines(served, "device_info"), "\n"))
	}
	if body := s.renderNamed(true); !strings.Contains(body, `device="Nina's iPhone"`) {
		return errf("the label is not the owner's name:\n%s", body)
	}
	return nil
}

func (s *mx) unnamedAndSharedKeepIDs() error {
	now := time.Now()
	a, b, c := mxNode(1, "twin", "board", "air", now), mxNode(2, "twin", "board", "air", now), mxNode(3, "", "board", "air", now)
	c.Name = c.ID
	body := string(edgemetrics.Render(edgeMetricsSnapshot([]store.EdgeNode{a, b, c}, nil, "", nil, edgeMetricsCounters{}, true, now)))
	for _, want := range []string{`device="twin ` + edgeMetricsLabel(a.ID) + `"`, `device="twin ` + edgeMetricsLabel(b.ID) + `"`, `device="` + edgeMetricsLabel(c.ID) + `"`} {
		if !strings.Contains(body, want) {
			return errf("no series labelled %s:\n%s", want, strings.Join(grepLines(body, "device_info"), "\n"))
		}
	}
	if strings.Contains(body, c.ID) {
		return errf("an unnamed device is labelled by its node id")
	}
	_, err := mxParse(body)
	return err
}

func (s *mx) addressedTo(host string) error {
	s.now = s.now.Add(s.step)
	req := httptest.NewRequest("GET", "http://127.0.0.1:9817/metrics", nil)
	req.Host, req.RemoteAddr = host, "127.0.0.1:40000"
	s.resp = httptest.NewRecorder()
	s.serving().srv.Handler.ServeHTTP(s.resp, req)
	if s.resp.Code == 403 && strings.Contains(s.body(), "roger_edge_") {
		return errf("a refused request was given metrics")
	}
	return nil
}

func (s *mx) awkwardName() error {
	s.phone = "pi \"north\" \\ shed\nline two\x00"
	return s.run("on --names")
}

func (s *mx) scrapeNamed() error {
	if strings.Contains(s.phone, "north") {
		s.renderNamed(true) // a name the fleet refuses: straight to the renderer
		return nil
	}
	return s.scrape()
}

func (s *mx) nameEscaped() error {
	if _, err := s.samples(); err != nil {
		return err
	}
	if !strings.Contains(s.body(), `device="pi \"north\" \\ shed\nline two"`) {
		return errf("the name is not escaped:\n%s", s.body())
	}
	return nil
}

const mxSecretPrompt = "the garden code is 4471"

func (s *mx) secretsInRecords() error {
	if err := s.onLAN(); err != nil {
		return err
	}
	if err := s.threeDevices(); err != nil {
		return err
	}
	return edgeMetricsCount(nil, []edge.Session{mxSession("req-9f31c2", "gemma-3n", false)}, time.Now())
}

func (s *mx) nothingSecret() error {
	body := s.body()
	if _, err := s.samples(); err != nil {
		return err
	}
	nodes, _ := s.h.st.fleet.List()
	bad := []string{s.token, edgemetrics.HashToken(s.token), "req-9f31c2", mxSecretPrompt, edgeAccount(), "host-garage", "garage", "pi-barn", "pocket"}
	for _, n := range nodes {
		bad = append(bad, n.ID, n.Pin, n.Account)
		for _, tr := range n.Transports {
			bad = append(bad, tr.Addr, tr.Fingerprint)
		}
	}
	for _, b := range bad {
		if b != "" && strings.Contains(body, b) {
			return errf("the response holds %q", b)
		}
	}
	if ip := regexp.MustCompile(`\b\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}\b`).FindString(strings.ReplaceAll(body, `roger_version="7.1.0"`, "")); ip != "" {
		return errf("the response holds an address: %s", ip)
	}
	return nil
}

func (s *mx) manyDevicesAndModels(devices, models int) error {
	if err := s.fleetOf(map[string]int{"air": devices - 1}); err != nil {
		return err
	}
	var ses []edge.Session
	for i := 0; i < models; i++ {
		ses = append(ses, mxSession(fmt.Sprintf("r%d", i), fmt.Sprintf("model-%02d", i), i%5 == 0))
	}
	return edgeMetricsCount(nil, ses, time.Now())
}

func (s *mx) manyDevices(devices int) error {
	return s.fleetOf(map[string]int{"air": devices - 1})
}

func (s *mx) noDeviceAndModelTogether() error {
	m, err := s.samples()
	if err != nil {
		return err
	}
	for _, lines := range m {
		for _, l := range lines {
			if strings.Contains(l, `device="`) && strings.Contains(l, `model="`) {
				return errf("a series carries a device and a model: %s", l)
			}
		}
	}
	if len(m["roger_edge_sessions_total"]) < 40 || len(m["roger_edge_device_info"]) != 3000 {
		return errf("%d session series, %d devices", len(m["roger_edge_sessions_total"]), len(m["roger_edge_device_info"]))
	}
	return nil
}

func (s *mx) noUnboundedLabel() error {
	allowed := map[string]bool{"device": true, "kind": true, "roger_version": true, "state": true, "rule": true, "answered": true, "model": true, "outcome": true}
	for _, g := range regexp.MustCompile(`[{,]([a-z_]+)="`).FindAllStringSubmatch(s.body(), -1) {
		if !allowed[g[1]] {
			return errf("label %q is served", g[1])
		}
	}
	// and past the cap a new model is counted as "other", never as one more label value
	var ses []edge.Session
	for i := 0; i < edgemetrics.MaxModels+50; i++ {
		ses = append(ses, mxSession(fmt.Sprintf("x%d", i), fmt.Sprintf("flood-%03d", i), false))
	}
	if err := edgeMetricsCount(nil, ses, time.Now()); err != nil {
		return err
	}
	c, err := edgeMetricsLoadCounters()
	if err != nil {
		return err
	}
	if len(c.Sessions) != edgemetrics.MaxModels+1 || c.Sessions[edgemetrics.OtherModel]["served"] == 0 {
		return errf("%d models are counted", len(c.Sessions))
	}
	return nil
}

func (s *mx) unreadable() error {
	edgeMetricsRead = func(*edge.Fleet, string, bool, time.Time) (edgemetrics.Snapshot, error) {
		return edgemetrics.Snapshot{}, errors.New("the record is damaged")
	}
	return nil
}

func (s *mx) answered503() error {
	if s.resp.Code != http.StatusServiceUnavailable || strings.Contains(s.body(), "roger_edge_device") {
		return errf("answered %d: %s", s.resp.Code, s.body())
	}
	return nil
}

func (s *mx) notZeros() error {
	if strings.Contains(s.body(), "roger_edge_devices") {
		return errf("an unreadable Edge is served as counts:\n%s", s.body())
	}
	return nil
}

func (s *mx) tenScrapers() error {
	if err := s.on(); err != nil {
		return err
	}
	prev := edgeMetricsRead
	edgeMetricsRead = func(f *edge.Fleet, id string, names bool, now time.Time) (edgemetrics.Snapshot, error) {
		s.reads.Add(1)
		return prev(f, id, names, now)
	}
	s.now = s.now.Add(time.Minute)
	h := s.serving().srv.Handler
	var wg sync.WaitGroup
	var slowest atomic.Int64
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			start := time.Now()
			req := httptest.NewRequest("GET", "http://127.0.0.1:9817/metrics", nil)
			req.RemoteAddr = "127.0.0.1:40000"
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if d := int64(time.Since(start)); d > slowest.Load() {
				slowest.Store(d)
			}
			if w.Code != 200 || strings.Count(w.Body.String(), "roger_edge_device_info{") != 3000 {
				slowest.Store(int64(time.Hour))
			}
		}()
	}
	wg.Wait()
	s.took = time.Duration(slowest.Load())
	return nil
}

func (s *mx) readOnce() error {
	if n := s.reads.Load(); n != 1 {
		return errf("the Edge's record was read %d times", n)
	}
	return nil
}

func (s *mx) withinASecond() error {
	if s.took > time.Second {
		return errf("the slowest response took %s", s.took)
	}
	return nil
}

func (s *mx) lanAndRead() error {
	if err := s.onLAN(); err != nil {
		return err
	}
	return s.withToken(s.token, 200)
}

func (s *mx) statusTells() error {
	if !regexp.MustCompile(`http://[0-9.]+:\d+/metrics`).MatchString(s.out) {
		return errf("status names no address:\n%s", s.out)
	}
	return s.must("A token is required off this machine", "last read", "from 192.168.0.44")
}

func (s *mx) neverPrintsToken() error {
	if strings.Contains(s.out, s.token) || mxToken.MatchString(s.out) {
		return errf("status printed a token")
	}
	return nil
}

func (s *mx) snippet(platform string) error {
	c := edgeMetricsLoad()
	if s.code != 0 || !strings.Contains(s.out, strconv.Itoa(c.Port)) || !strings.Contains(s.out, "<YOUR TOKEN>") || strings.Contains(s.out, s.token) {
		return errf("the %s config is wrong:\n%s", platform, s.out)
	}
	mark := map[string]string{"prometheus": "scrape_configs:", "grafana": "prometheus.scrape", "datadog": "openmetrics_endpoint:", "telegraf": "[[inputs.prometheus]]"}
	return s.must(mark[platform])
}

func TestEdgeMetricsExportFeature(t *testing.T) {
	st := &mx{}
	suite := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			*st = mx{t: t, now: time.Now(), step: 6 * time.Second}
			realRead := edgeMetricsRead
			sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
				edgeMetricsRead = realRead
				return ctx, err
			})
			sc.Step(`^a set-up machine that is the authority of its Edge$`, st.authority)
			sc.Step(`^a fresh install$`, func() error { return nil })
			sc.Step(`^the authority starts$`, st.boot)
			sc.Step(`^nothing is listening for metrics$`, st.nothingListening)
			sc.Step("^`roger edge metrics status` says \"([^\"]*)\"$", st.statusSays)
			sc.Step("^(?:the|its) owner runs `roger edge metrics ([^`]*)`$", st.run)
			sc.Step(`^the endpoint listens on 127\.0\.0\.1 only$`, st.loopbackOnly)
			sc.Step(`^the command prints the URL and says it is reachable from this machine only$`, func() error {
				return st.must("http://127.0.0.1:", "/metrics", "reachable from this machine only")
			})
			sc.Step(`^the choice survives a restart$`, st.survivesRestart)
			sc.Step(`^the endpoint listens on this machine's LAN address$`, st.lanAddress)
			sc.Step(`^a token is generated, stored with owner-only permissions, and printed once$`, st.tokenStoredAndPrintedOnce)
			sc.Step(`^the command says every request off this machine needs it$`, func() error {
				return st.must("Every request off this machine needs the token")
			})
			sc.Step(`^a member machine that is not the authority$`, st.member)
			sc.Step(`^the command refuses and says the authority serves the Edge's metrics$`, st.refusesNotAuthority)
			sc.Step(`^metrics are on for the LAN$`, st.onLAN)
			sc.Step(`^metrics are on(?: without --to-lan)?$`, st.on)
			sc.Step(`^turning it on again uses the same token$`, st.sameTokenAgain)
			sc.Step(`^a request with the old token is refused with 401$`, st.oldRefused)
			sc.Step(`^a request with the new token is served$`, st.newServed)
			sc.Step(`^a request arrives from another machine with (.+)$`, st.remoteWith)
			sc.Step(`^it is answered with (\d+)$`, st.answered)
			sc.Step(`^a refused request is given no metric and no hint of what is wrong with its token$`, st.refusedSaysNothing)
			sc.Step(`^requests arrive with right and wrong tokens$`, st.rightAndWrong)
			sc.Step(`^no log line, error or response carries a token, right or wrong$`, st.noTokenAnywhere)
			sc.Step(`^another machine on the LAN connects to the port$`, st.lanConnects)
			sc.Step(`^the connection is refused$`, st.connectionRefused)
			sc.Step(`^a request is ([A-Z]+) (\S+)$`, st.requestIs)
			sc.Step(`^one address sends (\d+) wrong tokens in a minute$`, st.wrongBurst)
			sc.Step(`^its next requests with a wrong token are answered 429 for a minute$`, st.slowedForAMinute)
			sc.Step(`^a request from that address with the right token is still answered 200$`, st.rightTokenStillHeard)
			sc.Step(`^the Edge's events record that address was refused, once$`, st.refusedRecordedOnce)
			sc.Step(`^a token is set$`, st.tokenSet)
			sc.Step(`^a request from this machine carries the header "([^"]*)"$`, st.carriesHeader)
			sc.Step(`^without a token it is answered 401, with no metric and no hint$`, st.refusedWithoutToken)
			sc.Step(`^with the right bearer token it is answered 200$`, st.forwardedWithToken)
			sc.Step(`^a request from this machine carries no forwarding header and no token$`, st.localNoHeader)
			sc.Step(`^it is answered (\d+)$`, st.answered)
			sc.Step(`^a request from (this|another) machine carries "([^"]*)"(?: and no token)?$`, st.fromCarries)
			sc.Step(`^(\d+) wrong tokens arrive from this machine through a proxy, each with a different "X-Forwarded-For"$`, st.wrongThroughProxy)
			sc.Step(`^the next wrong token from this machine is answered 429$`, st.nextWrongThroughProxy)
			sc.Step(`^a request from this machine with the right token is still answered 200$`, st.rightThroughProxy)
			sc.Step(`^a local scraper with no forwarding header is still answered 200$`, st.localStillServed)
			sc.Step(`^metrics are on without --to-lan and no token is set$`, st.onNoToken)
			sc.Step(`^the Edge's events record that a forwarded request was refused because no token is set, once$`, st.bareRecordedOnce)
			sc.Step(`^docs/edge-metrics\.md says a request with a forwarding header needs the token$`, st.guideCovers)
			sc.Step(`^it says a tunnel, or a proxy that sends no forwarding header, still looks like this machine$`, st.guideLimits)
			sc.Step(`^a scraper reads /metrics$`, st.scrapeNamed)
			sc.Step(`^the Content-Type is "([^"]*)"$`, st.contentType)
			sc.Step(`^every metric has a HELP and a TYPE line before its samples$`, st.everyMetricDescribed)
			sc.Step(`^every metric name starts "roger_edge_" and every line parses$`, st.everyMetricDescribed)
			sc.Step(`^an Edge of a machine on air, a board in trouble and a phone that is dark$`, st.threeDevices)
			sc.Step(`^each device has roger_edge_device_info with value 1 and its kind$`, st.eachDeviceInfo)
			sc.Step(`^each device has one roger_edge_device_state sample per state, exactly one of them 1$`, st.eachDeviceOneState)
			sc.Step(`^each device has roger_edge_device_last_seen_timestamp_seconds in Unix seconds$`, st.eachDeviceLastSeen)
			sc.Step(`^the state label takes exactly the names of internal/edgescene, and no other$`, st.stateNamesAreEdgescenes)
			sc.Step(`^a machine reporting 61\.5°C, load 0\.42 and a disk 40% full, and a board reporting no temperature$`, st.machineAndBoardReadings)
			sc.Step(`^the machine has cpu_temperature_celsius 61\.5, load1 0\.42 and disk_used_ratio 0\.4$`, st.machineReadings)
			sc.Step(`^the board has no cpu_temperature_celsius series at all$`, st.boardNoTemperature)
			sc.Step(`^no reading is ever exported as 0 because it is missing$`, st.noMissingAsZero)
			sc.Step(`^a board that went dark an hour ago with a last temperature of 70°C$`, st.darkBoard)
			sc.Step(`^its state "newdark" is 1 and its last-seen time is an hour ago$`, st.darkStateAndLastSeen)
			sc.Step(`^it has no temperature, load, disk, memory or battery series$`, st.darkNoReadings)
			sc.Step(`^an Edge of (\d+) devices: (\d+) on air, (\d+) heard, (\d+) in trouble, (\d+) newly dark, (\d+) dark$`, st.bigEdge)
			sc.Step(`^roger_edge_devices carries those five counts by state$`, st.fiveCounts)
			sc.Step(`^nearby devices and the rogers on this machine are not counted$`, st.nearbyAndRogersNotCounted)
			sc.Step(`^two unanswered cpu_temp calls and one ROGERed offline call$`, st.standingCalls)
			sc.Step(`^(roger_edge_alerts_standing)(\{rule="[a-z_]+",answered="[a-z]+"\}) is (\d+)$`, st.sampleIs)
			sc.Step(`^roger_edge_alerts_raised_total and roger_edge_sessions_total have been read$`, st.countersRead)
			sc.Step(`^more alerts are raised, sessions are carried, and the authority restarts$`, st.moreThenRestart)
			sc.Step(`^neither counter is ever lower than it was$`, func() error {
				if err := st.scrape(); err != nil {
					return err
				}
				return st.neverLower()
			})
			sc.Step(`^a phone the owner named "([^"]*)"$`, st.namedPhone)
			sc.Step(`^its device label is a short id and the name appears nowhere in the response$`, st.shortIDAndNoName)
			sc.Step(`^the owner turns metrics on with --names$`, st.turnOnNames)
			sc.Step(`^its device label is the owner's name for it$`, st.labelIsName)
			sc.Step(`^a device nobody named, and two devices sharing a name, keep their short ids$`, st.unnamedAndSharedKeepIDs)
			sc.Step(`^a request from this machine is addressed to "([^"]*)"$`, st.addressedTo)
			sc.Step(`^an Edge with tokens, keys, addresses, logins, sessions and prompts in its records$`, st.secretsInRecords)
			sc.Step(`^the response holds no token, key, fingerprint, IP address, login, session id or prompt text$`, st.nothingSecret)
			sc.Step(`^a device the owner named with a quote, a backslash and a newline, and metrics on with --names$`, st.awkwardName)
			sc.Step(`^the name is escaped and every line still parses$`, st.nameEscaped)
			sc.Step(`^an Edge of (\d+) devices serving (\d+) models$`, st.manyDevicesAndModels)
			sc.Step(`^no metric carries both a device and a model label$`, st.noDeviceAndModelTogether)
			sc.Step(`^no label is a session, a user, a request or a time$`, st.noUnboundedLabel)
			sc.Step(`^the Edge's record cannot be read$`, st.unreadable)
			sc.Step(`^it is answered 503 and no device series$`, st.answered503)
			sc.Step(`^roger_edge_devices is not served as zeros$`, st.notZeros)
			sc.Step(`^an Edge of (\d+) devices$`, st.manyDevices)
			sc.Step(`^ten scrapers read /metrics in the same second$`, st.tenScrapers)
			sc.Step(`^the Edge's record is read at most once for them$`, st.readOnce)
			sc.Step(`^each response arrives within a second$`, st.withinASecond)
			sc.Step(`^metrics are on for the LAN and a scraper has read it$`, st.lanAndRead)
			sc.Step(`^it says the address it listens on, that a token is required, and when it was last read and from where$`, st.statusTells)
			sc.Step(`^it never prints the token$`, st.neverPrintsToken)
			sc.Step(`^it prints a scrape config for (\w+) with this endpoint and a placeholder for the token$`, st.snippet)
		},
		Options: &godog.Options{
			Format: "progress", TestingT: t, Strict: true,
			Paths: []string{"../../features/edge/metrics_export.feature"},
		},
	}
	if bddrun.Run(suite) != 0 {
		t.Fatal("the metrics export scenarios failed")
	}
}

// Review, 2026-11-26: the proxy's refusal and a guesser's slowing keep separate minutes, so a steady
// proxy cannot hide a LAN address being slowed for wrong tokens.
func TestAProxysRefusalDoesNotHideASlowedGuesser(t *testing.T) {
	s := &mx{t: t, now: time.Now(), step: time.Second}
	if err := s.authority(); err != nil {
		t.Fatal(err)
	}
	if err := s.onLAN(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(edgeMetricsFile("metrics-token")); err != nil {
		t.Fatal(err)
	}
	if w := s.do("GET", "/metrics", mxMe, "X-Forwarded-For", "203.0.113.7"); w.Code != 401 {
		t.Fatalf("the proxied request was answered %d", w.Code)
	}
	if err := s.wrongBurst(edgemetrics.WrongLimit); err != nil {
		t.Fatal(err)
	}
	if err := s.refusedRecordedOnce(); err != nil {
		t.Fatal(err)
	}
	s.fwd = []string{"X-Forwarded-For", "203.0.113.7"}
	if err := s.bareRecordedOnce(); err != nil {
		t.Fatal(err)
	}
}

// Pre-push audit, 2026-11-27: on loopback the status said "No token is needed here", which a request a
// proxy forwards now does need (metrics_export.feature, approved 2026-11-26).
func TestLoopbackStatusSaysAProxiedRequestNeedsTheToken(t *testing.T) {
	s := &mx{t: t, now: time.Now(), step: time.Second}
	if err := s.authority(); err != nil {
		t.Fatal(err)
	}
	if err := s.on(); err != nil {
		t.Fatal(err)
	}
	if err := s.run("status"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(s.out, "No token is needed here") {
		t.Fatalf("the status still says no token is needed:\n%s", s.out)
	}
	if err := s.must("this machine only", "a request a proxy forwards needs the token"); err != nil {
		t.Fatal(err)
	}
}

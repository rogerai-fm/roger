package main

// ROGER EDGE - METRICS FOR OUTSIDE DASHBOARDS (features/edge/metrics_export.feature, approved
// 2026-11-21). `roger edge metrics on|off|status|token` is the switch; the authority's host serves
// a read-only /metrics in the Prometheus text format (internal/edgemetrics).
//
// What is on disk, beside the authority's other records, owner-only:
//   metrics.json           the owner's choice: on, the LAN, names, the port
//   metrics-token          the SHA-256 of the token. The token itself is printed once, never stored.
//   metrics-counters.json  the counters, so they only go up across restarts
//   metrics-read.json      who last read the endpoint, for `status`

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"rogerai.fm/roger/v7/internal/edge"
	"rogerai.fm/roger/v7/internal/edgeauth"
	"rogerai.fm/roger/v7/internal/edgemetrics"
	"rogerai.fm/roger/v7/internal/edgescene"
	"rogerai.fm/roger/v7/internal/netbind"
	"rogerai.fm/roger/v7/internal/store"
)

// edgeMetricsFirstPort is where the endpoint's port search starts the first time it is turned on.
// The port found is saved, so a scraper's config keeps working across restarts.
const edgeMetricsFirstPort = 9817

type edgeMetricsConf struct {
	On    bool `json:"on"`
	LAN   bool `json:"lan,omitempty"`
	Names bool `json:"names,omitempty"`
	Port  int  `json:"port,omitempty"`
}

func edgeMetricsFile(name string) string { return filepath.Join(edgeAuthDir(), name) }

// edgeMetricsWrite replaces a file whole, owner-only: a reader never sees half of it.
func edgeMetricsWrite(name string, data []byte) error {
	path := edgeMetricsFile(name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	// Owner-only, and synced before the rename: a power cut leaves the old file or the new one.
	return edgeauth.AtomicWriteFile(path, data, 0o600)
}

func edgeMetricsReadJSON(name string, v any) error {
	b, err := os.ReadFile(edgeMetricsFile(name))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	return json.Unmarshal(b, v)
}

func edgeMetricsWriteJSON(name string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return edgeMetricsWrite(name, append(b, '\n'))
}

// edgeMetricsLoad is the owner's choice. A choice that cannot be read is OFF: the endpoint never
// opens on a guess.
func edgeMetricsLoad() edgeMetricsConf {
	var c edgeMetricsConf
	if err := edgeMetricsReadJSON("metrics.json", &c); err != nil {
		return edgeMetricsConf{}
	}
	return c
}

// edgeMetricsTokenHash is the stored hash of the token in force, or "" when none is set.
func edgeMetricsTokenHash() string {
	b, err := os.ReadFile(edgeMetricsFile("metrics-token"))
	if err != nil {
		return ""
	}
	h := strings.TrimSpace(string(b))
	if len(h) != sha256.Size*2 {
		return "" // a damaged file is no token: everything off this machine is refused
	}
	return h
}

// edgeMetricsNewToken makes a token, stores its hash, and returns the token to be printed once.
func edgeMetricsNewToken() (string, error) {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := "rgm_" + hex.EncodeToString(raw)
	return token, edgeMetricsWrite("metrics-token", []byte(edgemetrics.HashToken(token)+"\n"))
}

// edgeMetricsLabel is a device's short opaque id: stable, and not its node id, which is derived
// from its key.
func edgeMetricsLabel(nodeID string) string {
	sum := sha256.Sum256([]byte("roger edge metrics device\n" + nodeID))
	return "d" + hex.EncodeToString(sum[:5])
}

// --- the counters -------------------------------------------------------------------------------

// edgeMetricsCounters only go up. Seen remembers the sessions already counted (by request, until
// they have faded), so a session the host sees on two passes is one session.
type edgeMetricsCounters struct {
	Raised   map[string]uint64            `json:"raised,omitempty"`
	Sessions map[string]map[string]uint64 `json:"sessions,omitempty"` // model -> outcome -> n
	Seen     map[string]int64             `json:"seen,omitempty"`
}

var edgeMetricsCountMu sync.Mutex

func edgeMetricsLoadCounters() (edgeMetricsCounters, error) {
	var c edgeMetricsCounters
	err := edgeMetricsReadJSON("metrics-counters.json", &c)
	return c, err
}

// edgeMetricsMaxLabel bounds a label value a device chose (a band name, a version) before it is
// stored or served.
const edgeMetricsMaxLabel = 64

// edgeMetricsVersion is a roger version as a device reported it, kept only if it looks like one: a
// member that sent a new string on every beat would otherwise mint a new series on every scrape.
func edgeMetricsVersion(v string) string {
	if len(v) > 32 {
		return ""
	}
	for i := 0; i < len(v); i++ {
		ch := v[i]
		if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch == '.' || ch == '-' || ch == '+') {
			return ""
		}
	}
	return v
}

// edgeMetricsSeenFor is how long a counted session is remembered: well past the time it fades.
const edgeMetricsSeenFor = 10 * time.Minute

// edgeMetricsCount adds what just happened to the counters: the alerts that were raised (not the
// ones that cleared, and not a test), and the sessions not counted yet. A counter file that cannot
// be read is left alone rather than restarted from zero.
func edgeMetricsCount(alerts []edge.Alert, sessions []edge.Session, now time.Time) error {
	edgeMetricsCountMu.Lock()
	defer edgeMetricsCountMu.Unlock()
	c, err := edgeMetricsLoadCounters()
	if err != nil {
		return err
	}
	changed := false
	for _, a := range alerts {
		if !a.Firing || a.Test {
			continue
		}
		if c.Raised == nil {
			c.Raised = map[string]uint64{}
		}
		c.Raised[string(a.Metric)]++
		changed = true
	}
	for _, s := range sessions {
		if _, counted := c.Seen[s.Request]; counted || s.Request == "" {
			continue
		}
		if c.Seen == nil {
			c.Seen = map[string]int64{}
		}
		if c.Sessions == nil {
			c.Sessions = map[string]map[string]uint64{}
		}
		model := s.Band
		if r := []rune(model); len(r) > edgeMetricsMaxLabel {
			model = string(r[:edgeMetricsMaxLabel]) // a band name is a device's word: bounded before it is kept
		}
		if model == "" {
			model = "unknown"
		}
		if _, known := c.Sessions[model]; !known && len(c.Sessions) >= edgemetrics.MaxModels {
			model = edgemetrics.OtherModel
		}
		if c.Sessions[model] == nil {
			c.Sessions[model] = map[string]uint64{}
		}
		c.Sessions[model][strings.ToLower(string(s.Outcome))]++
		c.Seen[s.Request] = now.Unix()
		changed = true
	}
	for req, at := range c.Seen {
		if now.Sub(time.Unix(at, 0)) > edgeMetricsSeenFor {
			delete(c.Seen, req)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return edgeMetricsWriteJSON("metrics-counters.json", c)
}

// --- the snapshot -------------------------------------------------------------------------------

// edgeMetricsSnapshot is the Edge as one scrape serves it. A device's state is edgescene's, from
// the same facts the terminal and the console classify with.
func edgeMetricsSnapshot(nodes []store.EdgeNode, hs []edge.NodeHealth, selfID string, calls []edge.TroubleCall,
	c edgeMetricsCounters, names bool, now time.Time) edgemetrics.Snapshot {
	snap := edgemetrics.Snapshot{At: now, Standing: map[edgemetrics.StandingKey]int{},
		Raised: c.Raised, Sessions: map[edgemetrics.SessionKey]uint64{}}
	byNode := map[string][]edge.TroubleCall{}
	for _, call := range calls {
		byNode[call.NodeID] = append(byNode[call.NodeID], call)
		snap.Standing[edgemetrics.StandingKey{Rule: string(call.Metric), Answered: call.Acked}]++
	}
	health := map[string]edge.NodeHealth{}
	for _, h := range hs {
		health[h.ID] = h
	}
	// With names on, a device is labelled by the name its owner gave it. One nobody named (its
	// record name is its id) keeps the short id, and so does every device sharing a name: two
	// series with one label set would make a scraper reject the whole response.
	named := map[string]int{}
	for _, n := range nodes {
		named[n.Name]++
	}
	for i := range nodes {
		n := nodes[i]
		dark := n.Presence == string(edge.PresenceDark)
		d := edgemetrics.Device{Label: edgeMetricsLabel(n.ID), Kind: edge.KindWord(n.Kind),
			State: edgescene.Classify(edgescene.In{Dark: dark, Member: n.ID != selfID, Calls: byNode[n.ID], Node: &n, Now: now})}
		if names && n.Name != "" && n.Name != n.ID {
			d.Label = n.Name
			if named[n.Name] > 1 {
				d.Label = n.Name + " " + edgeMetricsLabel(n.ID)
			}
		}
		if n.LastSeen > 0 {
			d.LastSeen = time.Unix(n.LastSeen, 0)
		}
		on := map[string]bool{}
		for _, in := range n.Instances {
			for _, b := range in.Bands {
				on[b] = true
			}
			if in.Software != nil && edgeMetricsVersion(in.Software.Roger) != "" {
				d.Version = in.Software.Roger
			}
		}
		if len(n.Instances) > 0 {
			models := len(on)
			d.Models = &models
		}
		h := health[n.ID]
		if r := h.Readings; r != nil {
			d.CPUTempC, d.Load1 = r.CPUTempC, r.CPULoad1
		}
		if v, ok := h.MemoryLevel(); ok {
			d.MemUsed = &v
		}
		if v, ok := h.DiskLevel(); ok {
			d.DiskUsed = &v
		}
		if h.Power != nil && h.Power.BatteryPct != nil {
			v := float64(*h.Power.BatteryPct) / 100
			d.Battery = &v
		}
		snap.Devices = append(snap.Devices, d)
	}
	for model, by := range c.Sessions {
		for outcome, v := range by {
			snap.Sessions[edgemetrics.SessionKey{Model: model, Outcome: outcome}] = v
		}
	}
	return snap
}

// edgeMetricsRead reads the Edge for one scrape. Any part that cannot be read is an error, never
// an empty fleet. A seam so a test can make the record unreadable.
var edgeMetricsRead = func(fleet *edge.Fleet, selfID string, names bool, now time.Time) (edgemetrics.Snapshot, error) {
	nodes, err := fleet.List()
	if err != nil {
		return edgemetrics.Snapshot{}, err
	}
	hs, err := edge.FleetHealth(fleet, now)
	if err != nil {
		return edgemetrics.Snapshot{}, err
	}
	calls, err := edgeAlertLog().Standing(now)
	if err != nil {
		return edgemetrics.Snapshot{}, err
	}
	edgeMetricsCountMu.Lock()
	c, err := edgeMetricsLoadCounters()
	edgeMetricsCountMu.Unlock()
	if err != nil {
		return edgemetrics.Snapshot{}, err
	}
	return edgeMetricsSnapshot(nodes, hs, selfID, calls, c, names, now), nil
}

// --- the host's side ----------------------------------------------------------------------------

// edgeMetricsServing is the endpoint while it is up.
type edgeMetricsServing struct {
	conf edgeMetricsConf
	ln   net.Listener
	srv  *http.Server
}

// close takes the endpoint down now. The listener is closed by hand as well: a server closed before
// its Serve goroutine has started would otherwise hold the port a moment longer.
func (m *edgeMetricsServing) close() {
	_ = m.srv.Close()
	_ = m.ln.Close()
}

// edgeMetricsLastRead is who last read the endpoint: the time and the address, never a credential.
type edgeMetricsLastRead struct {
	At   int64  `json:"at"`
	From string `json:"from"`
}

// edgeMetricsListen opens the endpoint's listener: this machine only, or this machine and its LAN
// addresses (never a public interface) when the owner asked for the LAN.
func edgeMetricsListen(c edgeMetricsConf) (net.Listener, error) {
	if c.LAN {
		return edgeListen(":" + strconv.Itoa(c.Port))
	}
	return net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(c.Port)))
}

// syncMetrics makes the endpoint match the owner's choice: called on every pass, so `roger edge
// metrics on` or `off` in another terminal takes effect without restarting anything. Only the
// authority serves it.
func (h *edgeHost) syncMetrics() {
	want := edgeMetricsLoad()
	h.mu.Lock()
	authority, cur := h.authLn != nil, h.metrics
	h.mu.Unlock()
	if !authority || want.Port == 0 {
		want.On = false
	}
	if cur != nil && (!want.On || cur.conf != want) {
		cur.close()
		h.mu.Lock()
		h.metrics = nil
		h.mu.Unlock()
		cur = nil
	}
	if !want.On || cur != nil {
		return
	}
	ln, err := edgeMetricsListen(want)
	if err != nil {
		log.Println("edge: could not open the metrics endpoint:", err)
		return
	}
	selfID := ""
	if id, _, ok, _ := edgeIdentityStore().LoadIdentity(); ok {
		selfID = id.NodeID
	}
	var lastMu sync.Mutex
	var lastSaved, lastSlowed, lastBare time.Time
	// refused records one event of a kind a minute at most, whoever sent it: a flood of wrong tokens
	// or proxied requests must not push the Edge's real events out of this machine's history. Each
	// kind keeps its own minute, so a steady proxy cannot hide a guesser being slowed.
	refused := func(last *time.Time, detail string) {
		lastMu.Lock()
		quiet := time.Since(*last) < time.Minute
		if !quiet {
			*last = time.Now()
		}
		lastMu.Unlock()
		if !quiet {
			h.recordOnNode(selfID, "metrics refused", detail)
		}
	}
	server := &edgemetrics.Server{
		Read: func(now time.Time) (edgemetrics.Snapshot, error) {
			h.countMetrics(nil, now)
			return edgeMetricsRead(h.st.fleet, selfID, want.Names, now)
		},
		TokenHash: edgeMetricsTokenHash,
		Refused: func(addr string) {
			refused(&lastSlowed, addr+" sent too many wrong tokens and is slowed for a minute")
		},
		NoToken: func(addr string) {
			refused(&lastBare, "a proxy on this machine ("+addr+") forwarded a request and was refused: no token is set. Make one: roger edge metrics token --new")
		},
		Served: func(addr string, at time.Time) {
			lastMu.Lock()
			defer lastMu.Unlock()
			if at.Sub(lastSaved) < 5*time.Second {
				return
			}
			lastSaved = at
			_ = edgeMetricsWriteJSON("metrics-read.json", edgeMetricsLastRead{At: at.Unix(), From: addr})
		},
	}
	srv := &http.Server{Handler: server, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 8 << 10}
	h.mu.Lock()
	if h.closing {
		h.mu.Unlock()
		_ = ln.Close() // the host is stopping: a pass still running must not leave a listener behind
		return
	}
	h.metrics = &edgeMetricsServing{conf: want, ln: ln, srv: srv}
	h.mu.Unlock()
	go func() { _ = srv.Serve(ln) }()
}

// countMetrics adds a pass's raised alerts and the sessions the host can see to the counters.
func (h *edgeHost) countMetrics(alerts []edge.Alert, now time.Time) {
	if !edgeMetricsLoad().On {
		return // an Edge that never turned metrics on keeps no counters at all
	}
	if err := edgeMetricsCount(alerts, h.st.sessions.Live(), now); err != nil {
		log.Println("edge: could not record the metrics counters:", err)
	}
}

// stopMetrics takes the endpoint down with the host.
func (h *edgeHost) stopMetrics() {
	h.mu.Lock()
	cur := h.metrics
	h.metrics = nil
	h.mu.Unlock()
	if cur != nil {
		cur.close()
	}
}

// --- the command --------------------------------------------------------------------------------

// edgeMetricsURL is where the endpoint is, as the owner would type it into a scraper.
func edgeMetricsURL(c edgeMetricsConf) string {
	host := "127.0.0.1"
	if c.LAN {
		if ip := edgeLANIP(); ip != "" {
			host = ip
		}
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(c.Port)) + "/metrics"
}

// edgeAuthorityOnly refuses what only the authority's machine can do, saying why and where to go.
func edgeAuthorityOnly(why string) error {
	if _, ok, err := edgeauth.OpenLocal(edgeAuthDir()); err != nil || ok {
		return err
	}
	return errors.New(why + ", and this machine is not the authority.\n  run this on the machine that holds the Edge's root (`roger edge` says which)")
}

func cmdEdgeMetrics(cfg config, args []string) error {
	leaf, _ := edgeLeaf("metrics")
	argv, err := parseEdgeArgv(leaf, args)
	if err != nil {
		return err
	}
	return edgeMetricsCommand(os.Stdout, argv)
}

func edgeMetricsCommand(w io.Writer, argv edgeArgv) error {
	verb := "status"
	if len(argv.pos) > 0 {
		verb = argv.pos[0]
	}
	c := edgeMetricsLoad()
	switch verb {
	case "on":
		if err := edgeAuthorityOnly("the authority serves the Edge's metrics"); err != nil {
			return err
		}
		if c.Port == 0 {
			port, err := netbind.SuggestPort(edgeMetricsFirstPort)
			if err != nil {
				return fmt.Errorf("could not find a port for the metrics endpoint: %w", err)
			}
			c.Port = port
		}
		c.On, c.LAN, c.Names = true, argv.has("to-lan"), argv.has("names")
		token := ""
		if c.LAN && edgeMetricsTokenHash() == "" {
			t, err := edgeMetricsNewToken()
			if err != nil {
				return err
			}
			token = t
		}
		if err := edgeMetricsWriteJSON("metrics.json", c); err != nil {
			return err
		}
		fmt.Fprintf(w, "metrics are on: %s\n", edgeMetricsURL(c))
		if c.LAN {
			fmt.Fprintln(w, "  reachable from this machine and your LAN. Every request off this machine needs the token.")
			if token != "" {
				fmt.Fprintln(w, "  the token, shown this once and stored nowhere readable:")
				fmt.Fprintln(w, "    "+token)
				fmt.Fprintln(w, "  send it as `Authorization: Bearer <token>`. Lost it? roger edge metrics token --new")
			} else {
				fmt.Fprintln(w, "  the token you already have still works. Lost it? roger edge metrics token --new")
			}
		} else {
			fmt.Fprintln(w, "  reachable from this machine only. For a scraper on another machine: roger edge metrics on --to-lan")
		}
		if c.Names {
			fmt.Fprintln(w, "  devices are labelled by the names you gave them.")
		} else {
			fmt.Fprintln(w, "  devices are labelled by a short id, not by name (`roger edge metrics status --ids` lists them; --names opts in).")
		}
		fmt.Fprintln(w, "  the running roger opens it within its next pass. A scraper's config: roger edge metrics status --for prometheus")
		return nil
	case "off":
		c.On = false
		if err := edgeMetricsWriteJSON("metrics.json", c); err != nil {
			return err
		}
		fmt.Fprintln(w, "metrics are off: the running roger closes the endpoint within its next pass.")
		if edgeMetricsTokenHash() != "" {
			fmt.Fprintln(w, "  the token is kept for the next time you turn it on.")
		}
		return nil
	case "token":
		if !argv.has("new") {
			if edgeMetricsTokenHash() == "" {
				fmt.Fprintln(w, "no token is set. One is made when you run: roger edge metrics on --to-lan")
			} else {
				fmt.Fprintln(w, "a token is set. It was shown once and cannot be shown again.")
				fmt.Fprintln(w, "  replace it (the old one stops working at once): roger edge metrics token --new")
			}
			return nil
		}
		token, err := edgeMetricsNewToken()
		if err != nil {
			return err
		}
		fmt.Fprintln(w, "the token was replaced, and the old one stopped working. The new one, shown this once:")
		fmt.Fprintln(w, "    "+token)
		return nil
	case "status":
		if p, ok := argv.flags["for"]; ok {
			return edgeMetricsSnippet(w, c, p)
		}
		if argv.has("ids") {
			return edgeMetricsIDs(w)
		}
		if !c.On {
			fmt.Fprintln(w, "metrics are off. Turn them on: roger edge metrics on  (this machine only), or on --to-lan")
			return nil
		}
		fmt.Fprintf(w, "metrics are on: %s\n", edgeMetricsURL(c))
		if conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(c.Port)), time.Second); err != nil {
			fmt.Fprintln(w, "  NOT ANSWERING right now. The running roger opens it within its next pass; if this stays,")
			fmt.Fprintln(w, "  roger is not running on this machine or the port is taken (its log says which).")
		} else {
			_ = conn.Close()
		}
		if c.LAN {
			if edgeMetricsTokenHash() == "" {
				fmt.Fprintln(w, "  this machine and your LAN. NO token is set, so every request off this machine is refused: roger edge metrics token --new")
			} else {
				fmt.Fprintln(w, "  this machine and your LAN. A token is required off this machine.")
			}
		} else {
			fmt.Fprintln(w, "  this machine only. A scraper here needs no token; a request a proxy forwards needs the token.")
		}
		var last edgeMetricsLastRead
		if err := edgeMetricsReadJSON("metrics-read.json", &last); err == nil && last.At > 0 {
			from := last.From
			if ip := net.ParseIP(from); ip != nil && ip.IsLoopback() {
				from = "this machine"
			}
			fmt.Fprintf(w, "  last read %s ago, from %s.\n", time.Since(time.Unix(last.At, 0)).Round(time.Second), from)
		} else {
			fmt.Fprintln(w, "  nobody has read it yet.")
		}
		fmt.Fprintln(w, "  a scraper's config: roger edge metrics status --for prometheus|grafana|datadog|telegraf")
		return nil
	}
	l, _ := edgeLeaf("metrics")
	return usagef("usage: roger edge metrics %s", l.args)
}

// edgeMetricsIDs lists which short id is which device: the labels are opaque to a dashboard, not to
// the owner.
func edgeMetricsIDs(w io.Writer) error {
	st, err := loadEdgeState()
	if err != nil {
		return err
	}
	nodes, err := st.fleet.List()
	if err != nil {
		return err
	}
	names := edge.UnitNames(nodes)
	sort.Slice(nodes, func(i, j int) bool { return names[nodes[i].ID] < names[nodes[j].ID] })
	fmt.Fprintf(w, "  %-12s %s\n", "ID", "DEVICE")
	for _, n := range nodes {
		fmt.Fprintf(w, "  %-12s %s\n", edgeMetricsLabel(n.ID), names[n.ID])
	}
	return nil
}

// edgeMetricsPlatforms are the scrapers `status --for` knows how to configure.
var edgeMetricsPlatforms = []string{"prometheus", "grafana", "datadog", "telegraf"}

// edgeMetricsSnippet prints what a platform needs to read this endpoint. The token is always a
// placeholder: this command never has it.
func edgeMetricsSnippet(w io.Writer, c edgeMetricsConf, platform string) error {
	if c.Port == 0 {
		return errors.New("metrics have never been turned on here, so there is no endpoint to describe: roger edge metrics on")
	}
	url := edgeMetricsURL(c)
	target := strings.TrimSuffix(strings.TrimPrefix(url, "http://"), "/metrics")
	const tok = "<YOUR TOKEN>"
	switch strings.ToLower(platform) {
	case "prometheus":
		fmt.Fprintln(w, "# prometheus.yml")
		fmt.Fprintln(w, "scrape_configs:")
		fmt.Fprintln(w, "  - job_name: roger_edge")
		fmt.Fprintln(w, "    scrape_interval: 30s")
		if c.LAN {
			fmt.Fprintln(w, "    authorization:")
			fmt.Fprintln(w, "      credentials: "+tok)
		}
		fmt.Fprintln(w, "    static_configs:")
		fmt.Fprintf(w, "      - targets: ['%s']\n", target)
	case "grafana":
		fmt.Fprintln(w, "// Grafana Alloy (config.alloy). Grafana itself reads from the store Alloy writes to.")
		fmt.Fprintln(w, `prometheus.scrape "roger_edge" {`)
		fmt.Fprintf(w, "  targets         = [{\"__address__\" = \"%s\"}]\n", target)
		fmt.Fprintln(w, `  scrape_interval = "30s"`)
		if c.LAN {
			fmt.Fprintln(w, "  authorization {")
			fmt.Fprintln(w, `    type        = "Bearer"`)
			fmt.Fprintf(w, "    credentials = \"%s\"\n", tok)
			fmt.Fprintln(w, "  }")
		}
		fmt.Fprintln(w, "  forward_to = [prometheus.remote_write.default.receiver]")
		fmt.Fprintln(w, "}")
	case "datadog":
		fmt.Fprintln(w, "# Datadog Agent: conf.d/openmetrics.d/conf.yaml")
		fmt.Fprintln(w, "instances:")
		fmt.Fprintf(w, "  - openmetrics_endpoint: %s\n", url)
		fmt.Fprintln(w, "    namespace: roger")
		fmt.Fprintln(w, "    metrics:")
		fmt.Fprintln(w, "      - roger_edge_.*")
		if c.LAN {
			fmt.Fprintln(w, "    headers:")
			fmt.Fprintln(w, "      Authorization: Bearer "+tok)
		}
	case "telegraf":
		fmt.Fprintln(w, "# telegraf.conf")
		fmt.Fprintln(w, "[[inputs.prometheus]]")
		fmt.Fprintf(w, "  urls = [\"%s\"]\n", url)
		fmt.Fprintln(w, `  metric_version = 2`)
		if c.LAN {
			fmt.Fprintf(w, "  bearer_token_string = \"%s\"\n", tok)
		}
	default:
		return usagef("roger edge metrics status --for takes one of: %s", strings.Join(edgeMetricsPlatforms, ", "))
	}
	if !c.On {
		fmt.Fprintln(w, "# metrics are off right now: roger edge metrics on")
	}
	return nil
}

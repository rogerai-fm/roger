package tui

// The step definitions for features/edge/board.feature: the board that draws a handful of devices
// or hundreds at three sizes, filtered, sorted and grouped, and the numbers-only mini view. Every
// scenario builds a real Fleet and renders through the TUI's own View() and Update().

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/cucumber/godog"
	"github.com/muesli/termenv"

	"rogerai.fm/roger/v7/internal/bddrun"
	"rogerai.fm/roger/v7/internal/edge"
	"rogerai.fm/roger/v7/internal/look"
	"rogerai.fm/roger/v7/internal/store"
)

// bdev is one device a scenario puts on the Edge.
type bdev struct {
	name, kind, st string // st: air, heard, trouble, newdark, dark
	model          string
	tags           []string
	temp, load     float64
	noTemp         bool
	ago            time.Duration
	why            string // the firing rule's words
	val, th        float64
	since          time.Duration
	metric         edge.Metric
}

type boardBDD struct {
	t        *testing.T
	f        *enrolledLook
	devs     []bdev
	near     []bdev
	w, h     int
	m        model
	plain    []string
	color    []string
	opened   bool
	selName  string
	noColor  bool
	keep     string
	keepSel  string
	unread   bool
	ord      []string
	keyTable bool
}

const boardCells = "▲○◌◐●⊗"

var boardHeadRE = regexp.MustCompile(`^\s+(\S) (TROUBLE|NEWLY DARK|NEARBY|HEARD|ON AIR|DARK|NEEDS YOU) (\d+)`)

func (s *boardBDD) reset(t *testing.T) {
	*s = boardBDD{t: t, f: newEnrolledLook(t), w: 100, h: 30}
	s.f.cands = nil
	lipgloss.SetColorProfile(termenv.Ascii)
}

func dev(name, kind, st string) bdev {
	d := bdev{name: name, kind: kind, st: st, temp: 52, load: 0.3, ago: 3 * time.Second}
	switch st {
	case "heard":
		d.ago = 20 * time.Second
	case "dark":
		d.ago = 6 * 24 * time.Hour
	case "newdark":
		d.ago, d.why, d.val, d.th, d.since, d.metric = 9*time.Minute, "offline over 5m", 9, 5, 9*time.Minute, edge.MetricOffline
	}
	return d
}

func trouble(d bdev, why string, val, th float64, since time.Duration, m edge.Metric) bdev {
	d.st, d.why, d.val, d.th, d.since, d.metric = "trouble", why, val, th, since, m
	if m == edge.MetricCPUTemp {
		d.temp = val
	}
	return d
}

// big is the Edge most scenarios draw: 268 devices (234 on air, 11 heard, 5 in trouble, 3 newly
// dark, 15 dark) and 4 nearby.
func (s *boardBDD) big() {
	s.devs = nil
	add := func(d bdev) { s.devs = append(s.devs, d) }
	hub := dev("shed", "host", "air")
	hub.model = "qwen3-coder-30b"
	add(hub)
	for i, n := range []string{"garage", "attic", "bench", "cellar", "loft", "rack-a"} {
		d := dev(n, "host", "air")
		if i < 5 {
			d.model = []string{"gemma-3-27b", "llama-3.3-70b", "gemma-3-12b", "whisper-large", "kokoro-tts"}[i]
		}
		add(d)
	}
	add(trouble(dev("rack-b", "host", "air"), "cpu 88°C over 85", 88, 85, 2*time.Minute, edge.MetricCPUTemp))
	heard := map[int]bool{5: true, 25: true, 35: true, 55: true, 65: true, 75: true, 85: true, 95: true, 115: true, 125: true, 135: true}
	for i := 1; i <= 238; i++ {
		d := dev(fmt.Sprintf("pi-%03d", i), "board", "air")
		d.tags = []string{[]string{"greenhouse", "barn", "gate", "pump"}[i%4]}
		if i%5 == 0 {
			d.model = "gemma-3n"
		}
		switch {
		case i == 44:
			d = trouble(d, "cpu 91°C over 85", 91, 85, 4*time.Minute, edge.MetricCPUTemp)
		case i == 107:
			d = trouble(d, "disk 94% over 90", 94, 90, 31*time.Minute, edge.MetricDisk)
		case i == 201:
			d = trouble(d, "disk 92% over 90", 92, 90, 3*time.Hour, edge.MetricDisk)
		case i == 12 || i == 150:
			nd := dev(d.name, "board", "newdark")
			nd.tags = d.tags
			d = nd
		case i >= 216 && i <= 230:
			nd := dev(d.name, "board", "dark")
			nd.tags = d.tags
			if i == 216 {
				nd.ago = 23 * 24 * time.Hour
			}
			d = nd
		case heard[i]:
			nd := dev(d.name, "board", "heard")
			nd.tags = d.tags
			d = nd
		}
		add(d)
	}
	for i := 1; i <= 11; i++ {
		add(dev(fmt.Sprintf("gentle-ibex-%02d", i), "mobile", "air"))
	}
	add(dev("gentle-vole-18", "mobile", "newdark"))
	for i := 1; i <= 9; i++ {
		add(dev(fmt.Sprintf("wave-%02d", i), "board", "air"))
	}
	add(trouble(dev("wave-10", "board", "air"), "cpu 86°C over 85", 86, 85, 55*time.Second, edge.MetricCPUTemp))
	s.near = []bdev{dev("quiet-heron-02", "mobile", "near"), dev("pi-new-a", "board", "near"), dev("pi-new-b", "board", "near"), dev("deskside", "host", "near")}
}

// plainEdge is n devices, all on air: "shed" and n-1 machines.
func (s *boardBDD) plainEdge(n int) {
	s.devs = []bdev{dev("shed", "host", "air")}
	if n >= 2 {
		s.devs = append(s.devs, dev("garage", "host", "air"))
	}
	for i := 3; i <= n; i++ {
		s.devs = append(s.devs, dev(fmt.Sprintf("unit-%04d", i), "host", "air"))
	}
	s.near = nil
}

func bid(i int) string { return fmt.Sprintf("n_%048d", i+1) }

// build enrolls the scenario's devices into a fresh Fleet and wires the trouble calls.
func (s *boardBDD) build() {
	f := s.f
	f.fleet = edge.NewFleet(store.NewMem(), "acct-1")
	f.fleet.SetClock(func() time.Time { return f.now })
	f.ids = map[string]string{}
	f.trouble = []edge.TroubleCall{}
	f.cands = nil
	for i, d := range s.devs {
		n := store.EdgeNode{ID: bid(i), Name: d.name, Kind: d.kind, Presence: "VERIFIED", LastSeen: f.now.Add(-d.ago).Unix(), Tags: d.tags}
		if d.st != "heard" {
			n.Transports = []store.EdgeTransport{{Kind: "lan", Addr: fmt.Sprintf("192.168.%d.%d:8791", 1+i/200, 10+i%200), Fingerprint: strings.Repeat("ab", 32)}}
		}
		in := store.EdgeInstance{Name: "roger"}
		if d.st != "dark" && d.st != "newdark" {
			load, temp := d.load, d.temp
			r := &store.EdgeResources{CPULoad1: &load, Disks: []store.EdgeDisk{{Mount: "/", UsedGB: 40, TotalGB: 100}}, ReadAt: f.now.Unix()}
			if !d.noTemp {
				r.CPUTempC = &temp
			}
			in.Resources = r
		}
		if d.model != "" {
			in.Bands = []string{d.model}
			in.Caps = []store.EdgeCap{{Name: string(edge.Serve), State: string(edge.Verified)}}
		}
		n.Instances = []store.EdgeInstance{in}
		f.enroll(s.t, n)
		if d.why != "" {
			f.trouble = append(f.trouble, edge.TroubleCall{RuleID: "r-" + d.name, NodeID: n.ID, Node: d.name, Metric: d.metric,
				When: d.why, Value: d.val, Threshold: d.th, Since: d.since, FiredAt: f.now.Add(-d.since)})
		}
	}
	if _, err := f.fleet.Sweep(5 * time.Minute); err != nil {
		s.t.Fatal(err)
	}
	f.self.NodeID = bid(0)
	f.self.Name = s.devs[0].name
	for i, d := range s.near {
		f.cands = append(f.cands, store.EdgeNode{ID: fmt.Sprintf("n_c%047d", i), Name: d.name, Kind: d.kind, Presence: "CANDIDATE", LastSeen: f.now.Add(-12 * time.Second).Unix()})
	}
}

func (s *boardBDD) open(w, h int) {
	if s.devs == nil {
		s.big()
	}
	s.build()
	s.w, s.h = w, h
	s.m = s.f.model(s.t, w, h)
	s.m.edge.nearby.invited = nil
	if s.unread {
		s.m.edge.err, s.m.edge.rows, s.m.edge.cands = "the store is locked", nil, nil
	}
	s.opened = true
	if s.selName != "" {
		s.pick(s.selName)
	}
	s.render()
}

func (s *boardBDD) need() {
	if !s.opened {
		s.open(s.w, s.h)
	}
}

func (s *boardBDD) render() {
	if s.noColor {
		lipgloss.SetColorProfile(termenv.NewOutput(os.Stdout).EnvColorProfile())
		s.plain = strings.Split(strings.TrimRight(s.m.View(), "\n"), "\n")
		s.color = s.plain
		lipgloss.SetColorProfile(termenv.Ascii)
		return
	}
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	s.color = strings.Split(strings.TrimRight(s.m.View(), "\n"), "\n")
	lipgloss.SetColorProfile(termenv.Ascii)
	// The plain frame is what a colour terminal shows, less its escapes.
	s.plain = make([]string, len(s.color))
	for i, ln := range s.color {
		s.plain[i] = stripANSI(ln)
	}
}

func (s *boardBDD) pick(name string) {
	for i, it := range s.m.edgeNetItems() {
		if it.name == name {
			s.m.edge.netSel, s.m.edge.netSelSet = i, true
			return
		}
	}
	s.t.Fatalf("no device %q on the Edge", name)
}

func (s *boardBDD) sel() string {
	it, _ := s.m.edgeSelectedNet()
	return it.name
}

func (s *boardBDD) key(keys ...string) tea.Cmd {
	var last tea.Cmd
	for _, k := range keys {
		msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		switch k {
		case "↓":
			msg = tea.KeyMsg{Type: tea.KeyDown}
		case "↑":
			msg = tea.KeyMsg{Type: tea.KeyUp}
		case "→":
			msg = tea.KeyMsg{Type: tea.KeyRight}
		case "←":
			msg = tea.KeyMsg{Type: tea.KeyLeft}
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "tab":
			msg = tea.KeyMsg{Type: tea.KeyTab}
		}
		if !s.noColor {
			lipgloss.SetColorProfile(termenv.TrueColor) // the keys see the terminal the frame is drawn for
		}
		tm, cmd := s.m.Update(msg)
		lipgloss.SetColorProfile(termenv.Ascii)
		s.m, last = tm.(model), cmd
	}
	s.render()
	return last
}

func (s *boardBDD) text() string { return strings.Join(s.plain, "\n") }

func (s *boardBDD) row(text string) int {
	for i, ln := range s.plain {
		if strings.Contains(ln, text) {
			return i
		}
	}
	return -1
}

func (s *boardBDD) want(texts ...string) error {
	for _, t := range texts {
		if s.row(t) < 0 {
			return fmt.Errorf("the frame has no %q:\n%s", t, s.text())
		}
	}
	return nil
}

func (s *boardBDD) wantNot(texts ...string) error {
	for _, t := range texts {
		if s.row(t) >= 0 {
			return fmt.Errorf("the frame has %q:\n%s", t, s.text())
		}
	}
	return nil
}

var boardHeaderRE = regexp.MustCompile(`YOUR EDGE \d+ `)

func (s *boardBDD) headerRow() int {
	for i, ln := range s.plain {
		if boardHeaderRE.MatchString(ln) {
			return i
		}
	}
	return -1
}

func (s *boardBDD) isBoard() bool { return s.headerRow() >= 0 }

func (s *boardBDD) header() string {
	if at := s.headerRow(); at >= 0 {
		ln := s.plain[at]
		for _, sep := range []string{" │ ", " | "} {
			if i := strings.Index(ln, sep); i >= 0 {
				ln = ln[:i]
			}
		}
		return strings.TrimRight(ln, " ")
	}
	return ""
}

var boardSizeRE = regexp.MustCompile(`size ([SML])( · auto)?$`)

func (s *boardBDD) size() string {
	if m := boardSizeRE.FindStringSubmatch(s.header()); m != nil {
		return m[1]
	}
	if m := regexp.MustCompile(`drawing ([SML])$`).FindStringSubmatch(s.header()); m != nil {
		return m[1]
	}
	return ""
}

func cellCount(ln string) int {
	n := 0
	for _, r := range ln {
		if strings.ContainsRune(boardCells, r) {
			n++
		}
	}
	return n
}

// wallRows are the rows between the bar and the rule above the readout.
func (s *boardBDD) wallRows() []string {
	at := s.headerRow()
	var out []string
	for i := at + 2; i >= 2 && i < len(s.plain); i++ {
		t := strings.TrimSpace(s.plain[i])
		if strings.HasPrefix(t, "───") || strings.HasPrefix(t, "---") {
			break
		}
		if strings.Contains(t, " newly dark  ") || strings.HasPrefix(t, "tint ") {
			continue // the legend names the cells; it is not one
		}
		out = append(out, s.plain[i])
	}
	return out
}

func (s *boardBDD) groups() []string {
	var out []string
	for _, ln := range s.plain {
		if m := boardHeadRE.FindStringSubmatch(ln); m != nil {
			out = append(out, m[2])
		}
	}
	return out
}

func (s *boardBDD) count(st string) int {
	n := 0
	for _, d := range s.devs {
		if d.st == st {
			n++
		}
	}
	return n
}

func (s *boardBDD) counts() string {
	out := ""
	for _, p := range []struct{ st, g string }{{"air", "●"}, {"heard", "◐"}, {"trouble", "▲"}, {"newdark", "○"}, {"dark", "○"}} {
		if n := s.count(p.st); n > 0 {
			out += fmt.Sprintf("%s%d ", p.g, n)
		}
	}
	if len(s.near) > 0 {
		out += fmt.Sprintf("◌%d", len(s.near))
	}
	return strings.TrimSpace(out)
}

func (s *boardBDD) colourOf(text string) (lookRun, error) {
	for _, ln := range s.color {
		if r, ok := styleAt(ln, text); ok {
			return r, nil
		}
	}
	return lookRun{}, fmt.Errorf("no %q in the colour frame", text)
}

func (s *boardBDD) wantColour(text string, c look.RGB) error {
	r, err := s.colourOf(text)
	if err != nil {
		return err
	}
	if !r.hasF || !near(r.fg, c) {
		return fmt.Errorf("%q is drawn in %v, want %v", text, r.fg, c)
	}
	return nil
}

func (s *boardBDD) reversed() int {
	n := 0
	for _, ln := range s.color {
		for _, m := range sgrRE.FindAllStringSubmatch(ln, -1) {
			codes := strings.Split(m[1], ";")
			for i := 0; i < len(codes); i++ {
				switch codes[i] {
				case "38", "48":
					i += 4 // a colour's own numbers are not attributes
				case "7":
					n++
				}
			}
		}
	}
	return n
}

func (s *boardBDD) fits() error {
	if s.h > 0 && len(s.plain) > s.h {
		return fmt.Errorf("the frame is %d rows at %d:\n%s", len(s.plain), s.h, s.text())
	}
	for _, ln := range s.plain {
		if lipgloss.Width(ln) > s.w {
			return fmt.Errorf("a line is %d wide at %d columns: %q", lipgloss.Width(ln), s.w, ln)
		}
	}
	return nil
}

// ---- givens and whens --------------------------------------------------------

func (s *boardBDD) nop() error { return nil }

func (s *boardBDD) edgeOfN(n int) error {
	if n == 268 {
		s.big() // the Edge the spec's numbers describe
		s.near = nil
		return nil
	}
	s.plainEdge(n)
	return nil
}

func (s *boardBDD) rendersAt(w, h int) error { s.open(w, h); return nil }

func (s *boardBDD) renders() error { s.open(s.w, s.h); return nil }

func (s *boardBDD) rendersAtCols(size string) error {
	var w, h int
	if _, err := fmt.Sscanf(size, "%dx%d", &w, &h); err != nil {
		return err
	}
	s.open(w, h)
	return nil
}

func (s *boardBDD) bodyIs(what string) error {
	s.need()
	switch what {
	case "the tree":
		if s.isBoard() || s.row("YOUR EDGE NETWORK") < 0 || s.row(": the list") >= 0 {
			return fmt.Errorf("the body is not the tree:\n%s", s.text())
		}
	case "the list":
		if s.isBoard() || s.row("YOUR EDGE NETWORK") < 0 || (s.row(": the list") < 0 && !s.m.edge.mapList) {
			return fmt.Errorf("the body is not the list:\n%s", s.text())
		}
	default:
		if !s.isBoard() {
			return fmt.Errorf("the body is not the board:\n%s", s.text())
		}
	}
	return nil
}

func (s *boardBDD) treeWithSelected(n int, name string) error {
	s.plainEdge(n)
	s.selName = name
	s.open(140, 60)
	return s.bodyIs("the tree")
}

func (s *boardBDD) presses(k string) error {
	if s.keyTable {
		s.keep = k
		return nil
	}
	s.need()
	s.key(k)
	return nil
}

func (s *boardBDD) bodyAndSelected(what, name string) error {
	if err := s.bodyIs("the " + what); err != nil {
		return err
	}
	if s.sel() != name {
		return fmt.Errorf("%q is selected, want %q", s.sel(), name)
	}
	return nil
}

func (s *boardBDD) statusSays(text string) error {
	if !strings.Contains(stripANSI(s.m.status), text) {
		return fmt.Errorf("the status line reads %q, want %q", stripANSI(s.m.status), text)
	}
	return nil
}

func (s *boardBDD) bigEdge() error    { s.big(); return nil }
func (s *boardBDD) nearbyN(int) error { return nil }

func (s *boardBDD) noTrouble() error {
	s.big()
	for i, d := range s.devs {
		if d.st == "trouble" || d.st == "newdark" {
			s.devs[i] = dev(d.name, d.kind, "air")
		}
	}
	return nil
}

func (s *boardBDD) quiet() error {
	if err := s.noTrouble(); err != nil {
		return err
	}
	s.near = nil
	return nil
}

func (s *boardBDD) oneTrouble() error {
	s.plainEdge(268)
	s.devs[40] = trouble(s.devs[40], "cpu 91°C over 85", 91, 85, time.Minute, edge.MetricCPUTemp)
	return nil
}

func (s *boardBDD) boardAt(w, h int) error { s.big(); s.open(w, h); return nil }

func (s *boardBDD) boardAtSelected(w, h int, name string) error {
	s.big()
	s.selName = name
	s.open(w, h)
	return nil
}

func (s *boardBDD) selectedOnBoard(name string) error {
	s.need()
	s.pick(name)
	s.render()
	return nil
}

func (s *boardBDD) selectedIs(what string) error {
	s.big()
	switch {
	case strings.HasPrefix(what, "in trouble"):
		s.selName = "pi-044"
	case strings.HasPrefix(what, "newly dark"):
		s.selName = "pi-012"
	case what == "nearby":
		s.selName = "pi-new-a"
	case strings.Contains(what, `serving "gemma-3n"`):
		s.selName = "pi-010"
	case strings.Contains(what, "serving nothing"):
		s.selName = "pi-011"
	case what == "dark":
		s.selName = "pi-220"
	default:
		return fmt.Errorf("no such device: %s", what)
	}
	s.open(100, 30)
	return nil
}

// readout is the rows under the rule that closes the board's groups.
func (s *boardBDD) readout() []string {
	for i := s.headerRow() + 1; i > 0 && i < len(s.plain); i++ {
		t := strings.TrimSpace(s.plain[i])
		if strings.HasPrefix(t, "───") || strings.HasPrefix(t, "---") {
			return s.plain[i+1:]
		}
	}
	return nil
}

func (s *boardBDD) readoutSecond(what string) error {
	r := s.readout()
	if len(r) < 2 {
		return fmt.Errorf("no readout:\n%s", s.text())
	}
	row := r[1]
	has := func(ts ...string) error {
		for _, t := range ts {
			if !strings.Contains(row, t) {
				return fmt.Errorf("the readout's second row reads %q, want %q", row, t)
			}
		}
		return nil
	}
	hasNot := func(ts ...string) error {
		for _, t := range ts {
			if strings.Contains(row, t) {
				return fmt.Errorf("the readout's second row reads %q, with %q", row, t)
			}
		}
		return nil
	}
	switch {
	case strings.HasPrefix(what, "the firing rule"):
		return has("cpu 91°C over 85", "4m", "o opens the fleet window to ROGER it")
	case strings.HasPrefix(what, `"offline over 5m`):
		return has("offline over 5m · 9m", "o opens the fleet window to ROGER it")
	case strings.HasPrefix(what, `"i invite`):
		return has("i invite · a approve")
	case strings.HasPrefix(what, `"serves gemma-3n"`):
		return has("serves gemma-3n", "load 0.30", "52")
	case strings.HasPrefix(what, `"serves no model yet"`):
		return has("serves no model yet", "load 0.30", "52")
	default:
		if err := has("serves"); err != nil {
			return err
		}
		return hasNot("load", "°C")
	}
}

func (s *boardBDD) noTempDevice() error {
	s.big()
	for i := range s.devs {
		if s.devs[i].name == "pi-011" {
			s.devs[i].noTemp = true
		}
	}
	return nil
}

func (s *boardBDD) itIsSelected() error { s.selName = "pi-011"; s.open(100, 30); return nil }

func (s *boardBDD) noTempShown() error {
	r := strings.Join(s.readout(), "\n")
	if !strings.Contains(r, "pi-011") || strings.Contains(r, "°C") {
		return fmt.Errorf("the readout shows a temperature nobody reported:\n%s", r)
	}
	return nil
}

func (s *boardBDD) headerCounts(a, b string) error {
	s.need()
	if !strings.Contains(s.header(), a+"  "+b) {
		return fmt.Errorf("the header reads %q, want %q then %q", s.header(), a, b)
	}
	return nil
}

func (s *boardBDD) countsInColour() error {
	for text, c := range map[string]look.RGB{"●234": look.Signal, "◐11": look.Glow, "▲5": look.Live, "○3": look.Live, "○15": look.Ash, "◌4": look.Glow} {
		if err := s.wantColour(text, c); err != nil {
			return err
		}
	}
	return nil
}

func (s *boardBDD) nearbyNotCounted() error {
	if len(s.devs) != 268 || !strings.Contains(s.header(), "268 devices") {
		return fmt.Errorf("the header counts %q for %d devices", s.header(), len(s.devs))
	}
	return nil
}

func (s *boardBDD) headerHasNo(g string) error {
	s.need()
	if strings.Contains(s.header(), g) {
		return fmt.Errorf("the header has a %q count: %q", g, s.header())
	}
	return nil
}

func (s *boardBDD) barRow() string { return s.plain[s.headerRow()+1] }

func (s *boardBDD) barWide() error {
	s.need()
	if got := lipgloss.Width(strings.TrimSpace(s.barRow())); got != s.w-4 {
		return fmt.Errorf("the bar is %d wide at %d columns: %q", got, s.w, s.barRow())
	}
	return nil
}

func (s *boardBDD) barProportional() error {
	bar := []rune(strings.TrimSpace(s.barRow()))
	air := 0
	for _, r := range bar {
		if r == '█' {
			air++
		}
	}
	want := float64(s.count("air")) / float64(len(s.devs)) * float64(len(bar))
	if d := float64(air) - want; d < -2 || d > 2 {
		return fmt.Errorf("the on air segment is %d cells, want about %.1f", air, want)
	}
	return nil
}

func (s *boardBDD) troubleSegment() error {
	if !strings.ContainsRune(s.barRow(), '▒') {
		return fmt.Errorf("the bar has no trouble cell: %q", s.barRow())
	}
	for _, ln := range s.color {
		if strings.Contains(stripANSI(ln), "▒") {
			if r, ok := styleAt(ln, "▒"); !ok || !near(r.fg, look.Live) {
				return fmt.Errorf("the trouble segment is not red")
			}
		}
	}
	return nil
}

func (s *boardBDD) wallCells(total, per int) error {
	n := 0
	for _, ln := range s.wallRows() {
		c := cellCount(ln)
		if c > per {
			return fmt.Errorf("a wall row has %d cells, want at most %d", c, per)
		}
		n += c
	}
	if n != total {
		return fmt.Errorf("the wall has %d cells, want %d:\n%s", n, total, s.text())
	}
	return nil
}

func (s *boardBDD) cellsColoured() error {
	want := map[string]look.RGB{"▲": look.Live, "◐": look.Glow, "●": look.Signal, "◌": look.Glow}
	at := s.headerRow() + 2
	for g, c := range want {
		found := false
		for _, ln := range s.color[at:] {
			if strings.Contains(stripANSI(ln), g) {
				r, _ := styleAt(ln, g)
				if !near(r.fg, c) {
					return fmt.Errorf("a %s cell is %v, want %v", g, r.fg, c)
				}
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("no %s cell on the wall", g)
		}
	}
	return nil
}

func (s *boardBDD) wallInSortOrder() error {
	wall := ""
	for _, ln := range s.wallRows() {
		for _, r := range ln {
			if strings.ContainsRune(boardCells, r) {
				wall += string(r)
			}
		}
	}
	want := strings.Repeat("▲", 5) + strings.Repeat("○", 3) + strings.Repeat("◌", 4) + strings.Repeat("◐", 11) + strings.Repeat("●", 234) + strings.Repeat("○", 15)
	if wall != want {
		return fmt.Errorf("the wall reads\n%s\nwant\n%s", wall, want)
	}
	return nil
}

func (s *boardBDD) oneReversed() error {
	if n := s.reversed(); n != 1 {
		return fmt.Errorf("%d cells are drawn in reverse, want 1", n)
	}
	return nil
}

func (s *boardBDD) readoutStarts(start string) error {
	r := s.readout()
	if len(r) == 0 || !strings.HasPrefix(strings.TrimSpace(r[0]), start) {
		return fmt.Errorf("the readout does not start %q:\n%s", start, s.text())
	}
	for _, w := range []string{"BOARD", "trouble", "heard 3s ago"} {
		if !strings.Contains(r[0], w) {
			return fmt.Errorf("the readout's first row reads %q, want %q", r[0], w)
		}
	}
	return nil
}

func (s *boardBDD) groupOrder(list string) error {
	s.need()
	want := strings.Split(list, ", ")
	got := s.groups()
	if strings.Join(got, ", ") != strings.Join(want, ", ") {
		return fmt.Errorf("the groups are %v, want %v:\n%s", got, want, s.text())
	}
	return nil
}

func (s *boardBDD) headingsCount() error {
	return s.want("▲ TROUBLE 5", "○ NEWLY DARK 3", "◌ NEARBY 4", "◐ HEARD 11", "● ON AIR 234", "○ DARK 15")
}

func (s *boardBDD) noEmptyHeading() error {
	// The same Edge with nothing in trouble: those two headings are gone, the rest stay.
	_ = s.noTrouble()
	s.open(100, 30)
	got := strings.Join(s.groups(), ", ")
	if got != "NEARBY, HEARD, ON AIR, DARK" {
		return fmt.Errorf("with nothing in trouble the groups are %q", got)
	}
	return nil
}

func (s *boardBDD) troubleChips() error {
	return s.want("▲ pi-044", "91.0°C", "▲ pi-107", "94%", "▲ rack-b", "▲ wave-10")
}

func (s *boardBDD) newDarkChips() error {
	at := s.row("○ pi-012")
	if at < 0 || !strings.Contains(s.plain[at], "9m") {
		return fmt.Errorf("no newly dark chip with its time:\n%s", s.text())
	}
	return s.want("○ pi-150", "○ gentle-vole-18")
}

func (s *boardBDD) nameChips() error {
	return s.want("◌ quiet-heron-02", "◌ pi-new-a", "◐ pi-005", "◐ pi-135")
}

func (s *boardBDD) longNameCut() error {
	s.big()
	s.devs[1].name = "garage-with-a-very-long-name-indeed"
	s.open(100, 30)
	if s.row("garage-with-a-very-long-name-indeed") >= 0 || s.row("garage-wi") < 0 || s.row("…") < 0 {
		return fmt.Errorf("the long name is not cut with an ellipsis:\n%s", s.text())
	}
	return s.fits()
}

func (s *boardBDD) machineChips() error {
	at := s.row("● ON AIR 234")
	if at < 0 {
		return fmt.Errorf("no ON AIR group:\n%s", s.text())
	}
	row := s.plain[at]
	shed := strings.Index(row, "● shed")
	if shed < 0 || strings.Index(row, "● attic") < shed {
		return fmt.Errorf("this machine is not the first chip: %q", row)
	}
	return s.want("● garage", "● attic", "● rack-a")
}

func (s *boardBDD) kindWalls(a, b string) error {
	for _, label := range []string{a, b} {
		at := s.row(label)
		if at < 0 || cellCount(s.plain[at]) == 0 {
			return fmt.Errorf("%q is not a labelled wall:\n%s", label, s.text())
		}
	}
	return nil
}

func (s *boardBDD) noEmptyKind() error {
	// The same Edge with no phone on air: no phones row.
	for i := range s.devs {
		if s.devs[i].kind == "mobile" && s.devs[i].st == "air" {
			s.devs[i].kind = "board"
		}
	}
	s.open(100, 30)
	if err := s.want("boards 227"); err != nil {
		return err
	}
	return s.wantNot("phones")
}

func (s *boardBDD) darkHeading(text string) error {
	s.need()
	return s.want(text)
}

func (s *boardBDD) darkCellsAsh() error {
	at := s.row("○ DARK 15")
	if cellCount(s.plain[at]) != 16 { // the heading's own cell, and the 15
		return fmt.Errorf("the DARK wall has %d cells: %q", cellCount(s.plain[at])-1, s.plain[at])
	}
	r, _ := styleAt(s.color[at], "○○")
	if !near(r.fg, look.Ash) {
		return fmt.Errorf("a dark cell is %v, want Ash", r.fg)
	}
	return nil
}

func (s *boardBDD) darkDevice(name string) error {
	s.big()
	for i := range s.devs {
		if s.devs[i].name == name {
			s.devs[i] = dev(name, "board", "dark")
		}
	}
	return nil
}

func (s *boardBDD) everySize() error { return nil }

func (s *boardBDD) keptAtEverySize(name string) error {
	for _, sz := range [][2]int{{60, 20}, {100, 30}, {140, 44}} {
		s.selName = name
		s.open(sz[0], sz[1])
		if s.sel() != name || s.reversed() != 1 {
			return fmt.Errorf("%q is not a selectable cell at %dx%d:\n%s", name, sz[0], sz[1], s.text())
		}
	}
	return nil
}

func (s *boardBDD) needsYouCards(head string, n int) error {
	s.need()
	if err := s.want(head); err != nil {
		return err
	}
	meters := 0
	for _, ln := range s.plain {
		meters += strings.Count(ln, "┊")
	}
	if got := strings.Count(s.text(), "no reading since then"); got != 3 {
		return fmt.Errorf("%d newly dark cards, want 3", got)
	}
	if meters < 5 {
		return fmt.Errorf("%d trouble meters with a threshold tick, want at least 5:\n%s", meters, s.text())
	}
	_ = n
	return nil
}

func (s *boardBDD) troubleCard() error {
	at := s.row("▲ pi-044")
	if at < 0 || at+2 >= len(s.plain) {
		return fmt.Errorf("no pi-044 card:\n%s", s.text())
	}
	if !strings.Contains(s.plain[at+1], "91.0°C") || !strings.Contains(s.plain[at+1], "4m") || !strings.Contains(s.plain[at+2], "┊") {
		return fmt.Errorf("the trouble card reads\n%s\n%s\n%s", s.plain[at], s.plain[at+1], s.plain[at+2])
	}
	return nil
}

func (s *boardBDD) meterRedFromTick() error {
	at := s.row("▲ pi-044")
	nth := cellCount(s.plain[at][:strings.Index(s.plain[at], "pi-044")]) // which card of the row
	ticks, red := 0, false
	for _, r := range lookRuns(s.color[at+2]) {
		if strings.Contains(r.text, "┊") {
			ticks++
			continue
		}
		if ticks == nth && strings.Contains(r.text, "█") {
			red = r.hasF && near(r.fg, look.Live)
		}
		if ticks == nth && strings.Contains(r.text, "▏") {
			break
		}
	}
	if !red {
		return fmt.Errorf("the meter is not red past its tick: %q", s.plain[at+2])
	}
	return nil
}

func (s *boardBDD) newDarkCard() error {
	at := s.row("○ pi-012")
	if at < 0 || !strings.Contains(s.plain[at+1], "dark 9m") {
		return fmt.Errorf("the newly dark card does not say how long:\n%s", s.text())
	}
	return s.want("no reading since then")
}

func (s *boardBDD) machineCards() error {
	at := s.row("● garage")
	if at < 0 || !strings.Contains(s.plain[at+1], "gemma-3-27b") || !strings.Contains(s.plain[at+2], "▕") {
		return fmt.Errorf("garage is not a card with its model and a load meter:\n%s", s.text())
	}
	return nil
}

func (s *boardBDD) machineNoModel() error {
	at := s.row("● rack-a")
	if at < 0 || !strings.Contains(s.plain[at+1], "machine") {
		return fmt.Errorf("rack-a does not say machine:\n%s", s.text())
	}
	return nil
}

// inspector is the right pane: everything after the rule that splits each row.
func (s *boardBDD) inspector() string {
	var out []string
	for _, ln := range s.plain {
		if i := strings.LastIndex(ln, " │ "); i >= 0 {
			out = append(out, ln[i+len(" │ "):])
		} else if i := strings.LastIndex(ln, " | "); i >= 0 && s.noColor {
			out = append(out, ln[i+3:])
		}
	}
	return strings.Join(out, "\n")
}

func (s *boardBDD) paneSeparated() error {
	if s.inspector() == "" {
		return fmt.Errorf("no pane on the right:\n%s", s.text())
	}
	return nil
}

func (s *boardBDD) inspectorShows() error {
	in := s.inspector()
	for _, w := range []string{"◉", "pi-044", "BOARD", "STATUS", "ALERT", "CPU", "LOAD", "DISK", "SERVES", "PATH", "TAGS", "LATELY"} {
		if !strings.Contains(in, w) {
			return fmt.Errorf("the inspector has no %q:\n%s", w, in)
		}
	}
	return nil
}

func (s *boardBDD) inspectorKeys() error {
	rows := strings.Split(strings.TrimRight(s.inspector(), " \n"), "\n")
	last := ""
	for _, r := range rows {
		if strings.TrimSpace(r) != "" {
			last = r
		}
	}
	if !strings.Contains(last, "⏎") {
		return fmt.Errorf("the inspector does not end with its keys: %q", last)
	}
	return nil
}

func (s *boardBDD) moveTo(name string) error { s.pick(name); s.render(); return nil }

func (s *boardBDD) inspectorNames(name string) error {
	if !strings.Contains(strings.SplitN(s.inspector(), "\n", 2)[0], name) {
		return fmt.Errorf("the inspector shows\n%s", s.inspector())
	}
	return nil
}

func (s *boardBDD) nearbySelectedAt(w, h int) error {
	s.big()
	s.selName = "pi-new-a"
	s.open(w, h)
	return nil
}

func (s *boardBDD) inspectorHasNoReadings() error {
	in := s.inspector()
	for _, w := range []string{"CPU", "LOAD", "DISK", "SERVES", "PATH"} {
		if strings.Contains(in, w) {
			return fmt.Errorf("the inspector of a nearby device has %q:\n%s", w, in)
		}
	}
	return nil
}

func (s *boardBDD) inspectorKeysAre(a, b string) error {
	if in := s.inspector(); !strings.Contains(in, a) || !strings.Contains(in, b) {
		return fmt.Errorf("the inspector's keys are not %q and %q:\n%s", a, b, in)
	}
	return nil
}

func (s *boardBDD) summaryRow() error {
	row := s.plain[s.headerRow()+2]
	for _, w := range []string{"ON AIR 87%", "MODELS 7 on air", "LOAD", "0.30", "HOTTEST pi-044 91.0°C"} {
		if !strings.Contains(row, w) {
			return fmt.Errorf("the summary row reads %q, want %q", row, w)
		}
	}
	return nil
}

func (s *boardBDD) hottestRedOnlyFiring() error {
	if err := s.wantColour("pi-044 91.0°C", look.Live); err != nil {
		return err
	}
	_ = s.noTrouble()
	s.opened = false
	s.open(140, 44)
	r, err := s.colourOf("HOTTEST")
	if err != nil {
		return err
	}
	row := ""
	for _, ln := range s.color {
		if strings.Contains(stripANSI(ln), "HOTTEST") {
			row = ln
		}
	}
	_ = r
	for _, run := range lookRuns(row) {
		if near(run.fg, look.Live) && run.hasF {
			return fmt.Errorf("the hottest device is red with no rule firing")
		}
	}
	return nil
}

func (s *boardBDD) sizeIs(sz string) error {
	s.need()
	if sz == "auto" {
		if !strings.HasSuffix(s.header(), " · auto") {
			return fmt.Errorf("the size is not auto: %q", s.header())
		}
		return nil
	}
	if s.size() != sz {
		return fmt.Errorf("the size is %q, want %s: %q", s.size(), sz, s.header())
	}
	return nil
}

func (s *boardBDD) sizeAndRight(sz, right string) error {
	if !strings.HasSuffix(s.header(), right) {
		return fmt.Errorf("the header ends %q, want %q", s.header(), right)
	}
	return s.sizeIs(sz)
}

func (s *boardBDD) headerRight(right string) error {
	s.need()
	if !strings.HasSuffix(s.header(), right) {
		return fmt.Errorf("the header ends %q, want %q", s.header(), right)
	}
	return nil
}

func (s *boardBDD) pressesTimes(k, times string) error {
	n := map[string]int{"twice": 2, "three times": 3}[times]
	for i := 0; i < n; i++ {
		s.key(k)
	}
	return nil
}

func (s *boardBDD) choseSize(sz string) error { s.f.size = strings.ToLower(sz); return nil }

func (s *boardBDD) reopened() error {
	s.need()
	if n := len(s.f.saved); n > 0 {
		s.f.size = s.f.saved[n-1]
	}
	s.m = s.f.model(s.t, s.w, s.h)
	s.render()
	return nil
}

func (s *boardBDD) configHolds(v string) error {
	if !s.opened {
		s.f.size = v
		return nil
	}
	if s.f.size != v {
		return fmt.Errorf("the config holds %q, want %q (saved %v)", s.f.size, v, s.f.saved)
	}
	return nil
}

func (s *boardBDD) choseSizeNow(sz string) error {
	s.open(140, 44)
	for i := 0; i < 4 && !strings.HasSuffix(s.header(), "size "+sz); i++ {
		s.key("z")
	}
	return s.headerRight("size " + sz)
}

func (s *boardBDD) terminalBecomes(w, h int) error {
	tm, _ := s.m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	s.m, s.w, s.h = tm.(model), w, h
	s.render()
	return nil
}

func (s *boardBDD) drawnAtSizeSelected(sz, name string) error {
	if err := s.sizeIs(sz); err != nil {
		return err
	}
	if s.sel() != name {
		return fmt.Errorf("%q is selected, want %q", s.sel(), name)
	}
	return nil
}

// order is the devices in the order the wall draws them: by pressing → from the first.
func (s *boardBDD) order(limit int) []string {
	for i := 0; i < len(s.devs)+len(s.near)+2; i++ {
		s.key("←")
	}
	out := []string{s.sel()}
	for len(out) < limit {
		s.key("→")
		if s.sel() == out[len(out)-1] {
			break
		}
		out = append(out, s.sel())
	}
	return out
}

func (s *boardBDD) firstCellSelected(w, h int) error {
	s.big()
	s.open(w, h)
	s.ord = s.order(140)
	s.pick(s.ord[0])
	s.render()
	return nil
}

func (s *boardBDD) secondCell() error {
	if s.sel() != s.ord[1] {
		return fmt.Errorf("→ selected %q, want %q", s.sel(), s.ord[1])
	}
	return nil
}

func (s *boardBDD) cellUnder() error {
	per := cellCount(s.wallRows()[0])
	if s.sel() != s.ord[1+per] {
		return fmt.Errorf("↓ selected %q, want %q (rows of %d)", s.sel(), s.ord[1+per], per)
	}
	return nil
}

func (s *boardBDD) edgesStop() error {
	s.pick(s.ord[0])
	s.key("←")
	a := s.sel()
	s.key("↑")
	if a != s.ord[0] || s.sel() != s.ord[0] {
		return fmt.Errorf("← or ↑ moved off the first cell to %q", s.sel())
	}
	return nil
}

func (s *boardBDD) shortLastRow() error { s.big(); s.open(100, 40); return nil }

func (s *boardBDD) downFromNothingUnder() error {
	// HEARD is 11 chips: full rows, then a short one. The last chip of the last full row has none under it.
	at := s.row("◐ HEARD 11")
	per := strings.Count(s.plain[at], "◐") - 1
	if per < 2 || 11%per == 0 {
		return fmt.Errorf("HEARD has no short last row: %q", s.plain[at])
	}
	names := []string{"pi-005", "pi-025", "pi-035", "pi-055", "pi-065", "pi-075", "pi-085", "pi-095", "pi-115", "pi-125", "pi-135"}
	s.pick(names[(10/per)*per-1])
	s.keep = names[10]
	s.key("↓")
	return nil
}

func (s *boardBDD) lastOfRowBelow() error {
	if s.sel() != s.keep {
		return fmt.Errorf("↓ selected %q, want %q", s.sel(), s.keep)
	}
	return nil
}

func (s *boardBDD) lastTroubleChip(w, h int) error {
	s.big()
	s.open(w, h)
	o := s.order(6)
	s.pick(o[4])
	s.keep = o[5]
	s.render()
	return nil
}

func (s *boardBDD) firstOfNextGroup() error {
	if s.sel() != s.keep {
		return fmt.Errorf("→ selected %q, want %q", s.sel(), s.keep)
	}
	for _, d := range s.devs {
		if d.name == s.keep && d.st != "newdark" {
			return fmt.Errorf("%q is not in the next group", s.keep)
		}
	}
	return nil
}

func (s *boardBDD) bottomRowWithActions() error {
	s.big()
	s.open(100, 40)
	for i := 0; i < 400; i++ {
		before := s.sel()
		s.key("→")
		if s.sel() == before {
			break
		}
	}
	return nil
}

func (s *boardBDD) actionFocused() error {
	if !s.m.edge.actionFocused {
		return fmt.Errorf("the action buttons do not have the focus")
	}
	return nil
}

func (s *boardBDD) enterThenEsc() error { s.key("enter", "esc"); return nil }

func (s *boardBDD) boardWithSelected(name string) error {
	if !s.isBoard() || s.sel() != name {
		return fmt.Errorf("the board is not drawn with %q selected (%q):\n%s", name, s.sel(), s.text())
	}
	return nil
}

// ---- filter ---------------------------------------------------------------

func (s *boardBDD) typeFilter(text string) error {
	s.need()
	s.key("/")
	for _, r := range text {
		s.key(string(r))
	}
	return nil
}

func (s *boardBDD) filterBy(text string) error {
	s.big()
	s.open(100, 60)
	if err := s.typeFilter(strings.Trim(text, `"`)); err != nil {
		return err
	}
	s.key("enter")
	return nil
}

// drawn is every device the board draws, walked with the arrows.
func (s *boardBDD) drawn() []string {
	if s.row("nothing matches") >= 0 {
		return nil
	}
	return s.order(400)
}

func (s *boardBDD) matching(pred func(bdev) bool) []string {
	var out []string
	for _, d := range append(append([]bdev{}, s.devs...), s.near...) {
		if pred(d) {
			out = append(out, d.name)
		}
	}
	sort.Strings(out)
	return out
}

func (s *boardBDD) drawnAre(pred func(bdev) bool) error {
	got := s.drawn()
	sort.Strings(got)
	want := s.matching(pred)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		return fmt.Errorf("the board draws %d devices %v, want %d %v", len(got), got, len(want), want)
	}
	return nil
}

func (s *boardBDD) onlyNameContains(text string) error {
	s.key("enter")
	return s.drawnAre(func(d bdev) bool { return strings.Contains(d.name, text) })
}

func (s *boardBDD) headerFilter(a, b string) error {
	if h := s.header(); !strings.Contains(h, a) || !strings.Contains(h, b) {
		return fmt.Errorf("the header reads %q, want %q and %q", h, a, b)
	}
	return nil
}

func (s *boardBDD) countsWholeEdge() error {
	if !strings.Contains(s.header(), s.counts()) {
		return fmt.Errorf("the header reads %q, want the whole Edge's %q", s.header(), s.counts())
	}
	return s.barWide()
}

func (s *boardBDD) boardDraws(what string) error {
	switch {
	case strings.HasPrefix(what, "the dark and the newly dark"):
		return s.drawnAre(func(d bdev) bool { return d.st == "dark" || d.st == "newdark" })
	case strings.HasPrefix(what, "the devices with a firing rule"):
		return s.drawnAre(func(d bdev) bool { return d.st == "trouble" })
	case strings.HasPrefix(what, "the devices not on the Edge yet"):
		return s.drawnAre(func(d bdev) bool { return d.st == "near" })
	case what == "the phones":
		return s.drawnAre(func(d bdev) bool { return d.kind == "mobile" })
	case strings.Contains(what, `tagged "greenhouse"`):
		return s.drawnAre(func(d bdev) bool { return len(d.tags) > 0 && d.tags[0] == "greenhouse" })
	case strings.Contains(what, `"gemma"`):
		return s.drawnAre(func(d bdev) bool { return strings.Contains(d.model, "gemma") })
	case strings.Contains(what, `"pi-04"`):
		return s.drawnAre(func(d bdev) bool { return strings.Contains(d.name, "pi-04") })
	}
	return fmt.Errorf("no such expectation: %s", what)
}

func (s *boardBDD) onlyDarkBoards() error {
	return s.drawnAre(func(d bdev) bool { return d.kind == "board" && (d.st == "dark" || d.st == "newdark") })
}

func (s *boardBDD) bodyReads(text string) error { return s.want(text) }

func (s *boardBDD) noDeviceDrawn() error {
	for _, ln := range s.plain[s.headerRow()+2:] {
		if strings.Contains(ln, "WHAT YOU CAN DO") {
			break
		}
		if cellCount(ln) > 0 {
			return fmt.Errorf("a device is drawn: %q", ln)
		}
	}
	return nil
}

func (s *boardBDD) typingFilter(text string) error {
	s.big()
	s.open(100, 60)
	return s.typeFilter(text)
}

func (s *boardBDD) typingAFilter() error { s.big(); s.open(100, 60); s.key("/"); return nil }

func (s *boardBDD) filterStays() error {
	if !strings.Contains(s.header(), "/dark") {
		return fmt.Errorf("the filter is gone: %q", s.header())
	}
	a := s.sel()
	s.key("→")
	b := s.sel()
	for _, n := range []string{a, b} {
		for _, d := range s.devs {
			if d.name == n && d.st != "dark" && d.st != "newdark" {
				return fmt.Errorf("the arrows reached %q, which is not a match", n)
			}
		}
	}
	if a == b {
		return fmt.Errorf("the arrows did not move among the matches")
	}
	return nil
}

func (s *boardBDD) filterCleared() error {
	if strings.Contains(s.header(), "/dark") || s.m.mode != modeEdge {
		return fmt.Errorf("the filter was not cleared: %q", s.header())
	}
	return s.want("● ON AIR 234")
}

func (s *boardBDD) secondEscLeaves() error {
	s.key("esc")
	if s.m.mode == modeEdge {
		return fmt.Errorf("a second esc did not leave [3] EDGE")
	}
	return nil
}

func (s *boardBDD) types(text string) error { s.key(text); return nil }

func (s *boardBDD) filterReads(text string) error {
	if !strings.Contains(s.header(), "/"+text) {
		return fmt.Errorf("the header reads %q, want /%s", s.header(), text)
	}
	return nil
}

func (s *boardBDD) noForget() error {
	if s.m.edge.forgetID != "" {
		return fmt.Errorf("a forget was started")
	}
	return nil
}

func (s *boardBDD) isSelected(name string) error {
	if s.devs == nil {
		s.big()
	}
	s.selName = name
	s.open(100, 60)
	return nil
}

func (s *boardBDD) filtersBy(text string) error {
	if err := s.typeFilter(text); err != nil {
		return err
	}
	s.key("enter")
	return nil
}

func (s *boardBDD) firstMatchSelected() error {
	sel := s.sel()
	if o := s.order(1); o[0] != sel || !strings.Contains(sel, "pi-04") {
		return fmt.Errorf("%q is selected, the first match is %q", sel, o[0])
	}
	return nil
}

// ---- sort and group ---------------------------------------------------------

var boardSorts = []string{"status", "name", "kind", "last seen"}

func (s *boardBDD) sortedBy(name string) error {
	if !s.opened {
		s.big()
		s.open(100, 60)
	}
	for i := 0; i < 5 && !strings.Contains(s.header(), "sort "+name); i++ {
		s.key(">")
	}
	return s.headerFilter("sort "+name, "")
}

func (s *boardBDD) sortIs(name string) error { return s.headerFilter("sort "+name, "") }

func (s *boardBDD) sortBackwards() error {
	for i := len(boardSorts) - 1; i >= 0; i-- {
		s.key("<")
		if err := s.sortIs(boardSorts[i]); err != nil {
			return err
		}
	}
	return nil
}

func (s *boardBDD) orderedBy(string) error {
	sortName := ""
	for _, n := range boardSorts {
		if strings.Contains(s.header(), "sort "+n) {
			sortName = n
		}
	}
	// With no groups the wall is the sort order alone.
	s.key("w", "w", "w")
	got := s.order(400)
	all := append(append([]bdev{}, s.devs...), s.near...)
	by := map[string]bdev{}
	for _, d := range all {
		by[d.name] = d
	}
	stRank := map[string]int{"trouble": 0, "newdark": 1, "near": 2, "heard": 3, "air": 4, "dark": 5}
	kindRank := func(d bdev) int {
		if d.name == "shed" {
			return 0
		}
		return map[string]int{"host": 1, "board": 2, "mobile": 3}[d.kind]
	}
	less := func(a, b bdev) bool {
		switch sortName {
		case "status":
			if stRank[a.st] != stRank[b.st] {
				return stRank[a.st] < stRank[b.st]
			}
			if kindRank(a) != kindRank(b) {
				return kindRank(a) < kindRank(b)
			}
		case "kind":
			if kindRank(a) != kindRank(b) {
				return kindRank(a) < kindRank(b)
			}
		case "last seen":
			if a.ago != b.ago {
				return a.ago > b.ago
			}
		}
		return a.name < b.name
	}
	want := make([]bdev, len(all))
	copy(want, all)
	sort.SliceStable(want, func(i, j int) bool { return less(want[i], want[j]) })
	if len(got) != len(want) {
		return fmt.Errorf("the wall has %d devices, want %d", len(got), len(want))
	}
	for i := range want {
		// "last seen" compares what the record holds: nearby devices carry their own age.
		if got[i] != want[i].name && !(sortName == "last seen" && by[got[i]].ago == want[i].ago) {
			return fmt.Errorf("sorted by %s, position %d is %q, want %q", sortName, i, got[i], want[i].name)
		}
	}
	return nil
}

func (s *boardBDD) groupedByStatus() error {
	s.big()
	s.open(100, 60)
	return s.groupOrder("TROUBLE, NEWLY DARK, NEARBY, HEARD, ON AIR, DARK")
}

func (s *boardBDD) groupsAreKinds() error {
	if err := s.want("MACHINES 9", "BOARDS 250", "PHONES 13"); err != nil {
		return err
	}
	// Each device keeps its state's shape and colour inside its kind: the machine in trouble.
	if err := s.want("▲ rack-b"); err != nil {
		return err
	}
	at := s.row("▲ rack-b")
	if r, ok := styleAt(s.color[at], "▲"); !ok || !near(r.fg, look.Live) {
		return fmt.Errorf("the machine in trouble is not red under MACHINES")
	}
	if r, ok := styleAt(s.color[at], "◌"); !ok || !near(r.fg, look.Glow) {
		return fmt.Errorf("the nearby machine is not amber under MACHINES")
	}
	return nil
}

func (s *boardBDD) groupsAreTags(last string) error {
	if err := s.want("GREENHOUSE", "BARN", "GATE", "PUMP", "UNTAGGED"); err != nil {
		return err
	}
	if s.row("UNTAGGED") < s.row("PUMP") {
		return fmt.Errorf("%s is not last", last)
	}
	return nil
}

func (s *boardBDD) noGroups() error {
	if err := s.wantNot("UNTAGGED", "MACHINES 9", "● ON AIR 234"); err != nil {
		return err
	}
	n := 0
	for _, ln := range s.wallRows() {
		n += cellCount(ln)
	}
	if n != 272 {
		return fmt.Errorf("the one wall has %d cells, want 272:\n%s", n, s.text())
	}
	return nil
}

func (s *boardBDD) groupsAreStates() error {
	return s.groupOrder("TROUBLE, NEWLY DARK, NEARBY, HEARD, ON AIR, DARK")
}

func (s *boardBDD) twoTags(a, b string) error {
	s.big()
	for i := range s.devs {
		if s.devs[i].name == "garage" {
			s.devs[i].tags = []string{a, b}
		}
	}
	s.open(100, 60)
	s.key("w", "w")
	return s.want("UNTAGGED")
}

func (s *boardBDD) drawnOnceUnder(tag string) error {
	o := s.order(400)
	n, at := 0, -1
	for i, name := range o {
		if name == "garage" {
			n, at = n+1, i
		}
	}
	// The tag groups are in order of their word, so the first is BARN: garage sits among its devices.
	inFirst := len(s.matching(func(d bdev) bool { return len(d.tags) > 0 && d.tags[0] == tag }))
	if n != 1 || at < 0 || at >= inFirst || s.row(strings.ToUpper(tag)+" "+fmt.Sprint(inFirst)) < 0 {
		return fmt.Errorf("garage is drawn %d times, at %d of the %d under %q:\n%s", n, at, inFirst, tag, s.text())
	}
	return nil
}

func (s *boardBDD) changeSortAndGroup() error { s.key(">", "w"); return nil }

func (s *boardBDD) stillSelected(name string) error {
	if s.sel() != name {
		return fmt.Errorf("%q is selected, want %q", s.sel(), name)
	}
	return nil
}

func (s *boardBDD) sortedNameGroupedKind() error {
	s.big()
	s.open(100, 60)
	s.key(">", "w")
	return s.want("sort name", "MACHINES 9")
}

func (s *boardBDD) sortedGroupedStatus() error {
	if err := s.sortIs("status"); err != nil {
		return err
	}
	return s.groupsAreStates()
}

// ---- fitting ---------------------------------------------------------------

func (s *boardBDD) needsMoreRows(w, h int) error {
	s.big()
	s.selName = "pi-044"
	s.w, s.h = w, h
	return nil
}

// manyDark adds 150 dark boards to the Edge, so DARK takes two rows of cells.
func (s *boardBDD) manyDark() {
	s.big()
	for i := 0; i < 150; i++ {
		s.devs = append(s.devs, dev(fmt.Sprintf("old-%03d", i), "board", "dark"))
	}
}

func (s *boardBDD) manyDarkNeedsMoreRows(w, h int) error {
	s.manyDark()
	s.selName = "pi-044"
	s.w, s.h = w, h
	return nil
}

func (s *boardBDD) oneRowNotFolded() error {
	if err := s.wantNot("○ DARK 15 · folded"); err != nil {
		return err
	}
	return s.want("○ DARK 15  oldest 23d")
}

func (s *boardBDD) refoldedDrawnAgain() error {
	// With few rows ON AIR folds; HEARD, folded on the way there, is back while ON AIR still is.
	for rows := 6; rows <= 30; rows++ {
		if f := s.foldedAt(rows); f["ON AIR"] && !f["HEARD"] {
			return nil
		}
	}
	return fmt.Errorf("HEARD is never drawn while ON AIR is folded")
}

func (s *boardBDD) itRenders() error { s.open(s.w, s.h); return nil }

// foldedAt is which groups are folded when the board is drawn h rows tall.
func (s *boardBDD) foldedAt(rows int) map[string]bool {
	out := map[string]bool{}
	for _, r := range s.m.edgeBoardFrame(s.w, rows).rows {
		ln := stripANSI(r.text)
		if m := boardHeadRE.FindStringSubmatch(ln); m != nil && strings.HasSuffix(strings.TrimRight(ln, " "), "· folded") {
			out[m[2]] = true
		}
	}
	return out
}

func (s *boardBDD) foldOrder() []string {
	s.open(s.w, 30) // size M; the board itself is then asked for fewer and fewer rows
	var order []string
	seen := map[string]bool{}
	for rows := 30; rows >= 6; rows-- {
		var fresh []string
		for g := range s.foldedAt(rows) {
			if !seen[g] {
				fresh = append(fresh, g)
				seen[g] = true
			}
		}
		sort.Strings(fresh)
		order = append(order, fresh...)
	}
	return order
}

func (s *boardBDD) darkFoldsFirst(row string) error {
	o := s.foldOrder()
	s.keep = strings.Join(o, ",")
	if len(o) == 0 || o[0] != "DARK" {
		return fmt.Errorf("the fold order is %v, want DARK first", o)
	}
	return s.foldedRow(row)
}

// foldedRow looks for a folded group's row as the board is given fewer and fewer rows.
func (s *boardBDD) foldedRow(row string) error {
	for rows := 30; rows >= 6; rows-- {
		for _, r := range s.m.edgeBoardFrame(s.w, rows).rows {
			if strings.TrimSpace(stripANSI(r.text)) == row {
				return nil
			}
		}
	}
	return fmt.Errorf("no row %q at any height", row)
}

func (s *boardBDD) onAirFoldsNext(row string) error {
	if o := strings.Split(s.keep, ","); len(o) < 2 || o[1] != "ON AIR" {
		return fmt.Errorf("the fold order is %v, want ON AIR second", o)
	}
	return s.foldedRow(row)
}

func (s *boardBDD) restFoldInOrder() error {
	want := "DARK,ON AIR,HEARD,NEARBY,NEWLY DARK"
	if !strings.HasPrefix(s.keep, want) {
		return fmt.Errorf("the fold order is %q, want %q (TROUBLE holds the selection)", s.keep, want)
	}
	return nil
}

func (s *boardBDD) frameFits() error { s.need(); return s.fits() }

func (s *boardBDD) selectionOnDarkRowsOut() error {
	s.big()
	s.selName = "pi-220"
	s.w, s.h = 100, 24
	return nil
}

func (s *boardBDD) boardRenders() error { s.open(s.w, s.h); return nil }

func (s *boardBDD) darkWindowed() error {
	at := s.row("○ DARK 15  oldest")
	if at < 0 || s.reversed() != 1 {
		return fmt.Errorf("DARK is not drawn with the selection in it:\n%s", s.text())
	}
	return s.fits()
}

// manyDarkWindow puts 1500 more dark devices on the Edge and the selection on one of them.
func (s *boardBDD) manyDarkWindow(w, h int) error {
	s.big()
	for i := 0; i < 1500; i++ {
		s.devs = append(s.devs, dev(fmt.Sprintf("old-%04d", i), "board", "dark"))
	}
	s.selName = "old-0700"
	s.w, s.h = w, h
	return nil
}

func (s *boardBDD) darkIsWindow() error {
	if regexp.MustCompile(`showing \d+-\d+ of 1515`).FindString(s.text()) == "" {
		return fmt.Errorf("DARK is not windowed:\n%s", s.text())
	}
	if s.reversed() != 1 || s.sel() != "old-0700" {
		return fmt.Errorf("the window does not hold the selection:\n%s", s.text())
	}
	return nil
}

func (s *boardBDD) fewerRows() error { s.open(s.w, 30); return nil }

func (s *boardBDD) drawnAtFits(w, h, rows int) error {
	s.open(w, h)
	if len(s.plain) > rows {
		return fmt.Errorf("the frame is %d rows at %dx%d", len(s.plain), w, h)
	}
	return s.fits()
}

func (s *boardBDD) edgeAndNearby(n, near int) error {
	if n == 268 {
		s.big() // the Edge the spec's numbers describe, with its four nearby devices
		return nil
	}
	s.plainEdge(n)
	for _, name := range []string{"quiet-heron-02", "pi-new-a", "pi-new-b", "deskside"}[:near] {
		s.near = append(s.near, dev(name, "board", "near"))
	}
	return nil
}

func (s *boardBDD) edgeAndRogers(n int) error {
	s.plainEdge(n)
	s.f.house = []edge.Instance{{Name: "roger-1"}, {Name: "scout", Agent: true}}
	s.f.selfInst = "roger-1"
	return nil
}

func (s *boardBDD) headerHasBoth(a, b string) error {
	s.need()
	if h := s.header(); !strings.Contains(h, a) || !strings.Contains(h, b) {
		return fmt.Errorf("the header reads %q, want %q and %q", h, a, b)
	}
	return nil
}

func (s *boardBDD) rogersGroup(head string) error {
	at := s.row(head)
	if at < 0 || !strings.Contains(s.plain[at], "roger-1") || !strings.Contains(s.plain[at], "scout") {
		return fmt.Errorf("no group %q naming both rogers:\n%s", head, s.text())
	}
	return nil
}

func (s *boardBDD) rogerSelectable() error {
	s.pick("roger-1")
	s.render()
	if s.sel() != "roger-1" || s.reversed() != 1 {
		return fmt.Errorf("the roger is not selected:\n%s", s.text())
	}
	return s.want("roger-1 · this roger")
}

func (s *boardBDD) darkWithTempCall() error {
	s.big()
	for i := range s.devs {
		if s.devs[i].name == "pi-220" {
			s.devs[i].why, s.devs[i].val, s.devs[i].th, s.devs[i].since, s.devs[i].metric = "cpu 91°C over 85", 91, 85, time.Hour, edge.MetricCPUTemp
		}
	}
	return nil
}

func (s *boardBDD) darkAndNewDark(dark, newDark string) error {
	s.need()
	if h := s.header(); !strings.Contains(h, " "+newDark+" ") || !strings.Contains(h, " "+dark+" ") {
		return fmt.Errorf("the header reads %q, want %q newly dark and %q dark", h, newDark, dark)
	}
	return nil
}

func (s *boardBDD) leavesAndReturns() error {
	s.key("enter", "1", "3")
	if s.m.mode != modeEdge {
		return fmt.Errorf("the owner is not back on [3] EDGE")
	}
	return nil
}

func (s *boardBDD) noFilterAllDrawn() error {
	if strings.Contains(s.header(), "/dark") || s.m.edge.board.typing {
		return fmt.Errorf("the filter survived leaving the screen: %q", s.header())
	}
	return s.want("● ON AIR 234")
}

func (s *boardBDD) typingOnEdgeOf(n int) error {
	s.plainEdge(n)
	s.open(100, 40)
	s.key("/", "u")
	return s.filterReads("u")
}

func (s *boardBDD) edgeShrinks(n int) error {
	for i := n; i < len(s.devs); i++ {
		if err := s.f.fleet.Forget(bid(i)); err != nil {
			return err
		}
	}
	s.m.refreshEdge()
	s.render()
	if s.isBoard() {
		return fmt.Errorf("an Edge of %d is still the board", n)
	}
	return nil
}

func (s *boardBDD) nextKeyIsTheScreens() error {
	s.key("v")
	if s.m.edge.board.typing || s.m.edge.board.filter != "" || !strings.Contains(stripANSI(s.m.status), "EDGE - ") {
		return fmt.Errorf("v was taken as text (filter %q, status %q)", s.m.edge.board.filter, stripANSI(s.m.status))
	}
	return nil
}

func (s *boardBDD) renamePromptOpen() error {
	s.big()
	s.selName = "garage"
	s.open(100, 30)
	s.key("n")
	if !s.m.edge.renaming {
		return fmt.Errorf("the rename prompt did not open (status %q)", stripANSI(s.m.status))
	}
	return nil
}

func (s *boardBDD) pressesAltM() error {
	tm, _ := s.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("m"), Alt: true})
	s.m = tm.(model)
	s.render()
	if !s.m.compact {
		return fmt.Errorf("alt+m did not switch to the windowshade")
	}
	return nil
}

func (s *boardBDD) renameStillShown() error {
	if !s.m.edge.renaming {
		return fmt.Errorf("the prompt closed")
	}
	return s.want("RENAME")
}

func (s *boardBDD) othersFold() error { return s.want("● ON AIR 234 ·", "· folded") }

func (s *boardBDD) darkFoldedLastOnAir() error {
	s.manyDark()
	s.open(100, 60)
	o := s.order(500)
	last := ""
	for i, n := range o {
		for _, d := range s.devs {
			if d.name == n && d.st == "dark" && last == "" {
				last = o[i-1]
				s.keep = n
			}
		}
	}
	s.selName = last
	s.open(100, 24)
	if s.row("○ DARK 165 · folded") < 0 {
		return fmt.Errorf("DARK is not folded at 100x24:\n%s", s.text())
	}
	return nil
}

func (s *boardBDD) firstDarkSelectedDrawn() error {
	if s.sel() != s.keep || s.row("○ DARK 165 · folded") >= 0 {
		return fmt.Errorf("→ selected %q (want %q), DARK still folded:\n%s", s.sel(), s.keep, s.text())
	}
	return nil
}

func (s *boardBDD) manyBoards(n, w, h int) error {
	s.devs = []bdev{dev("shed", "host", "air")}
	for i := 1; i < n; i++ {
		s.devs = append(s.devs, dev(fmt.Sprintf("pi-%04d", i), "board", "air"))
	}
	s.near = nil
	s.selName = "pi-2000"
	s.w, s.h = w, h
	return nil
}

func (s *boardBDD) wallHoldsSelection() error {
	if s.reversed() != 1 {
		return fmt.Errorf("the selection is not on the wall:\n%s", s.text())
	}
	return s.fits()
}

func (s *boardBDD) showingCells() error {
	if regexp.MustCompile(`showing cells \d+-\d+ of 3000 · ↑↓ moves through them`).FindString(s.text()) == "" {
		return fmt.Errorf("no showing row:\n%s", s.text())
	}
	return nil
}

func (s *boardBDD) noWide() error { s.need(); return s.fits() }

func (s *boardBDD) selectedOnScreen() error {
	// On the board the selection is the one reversed cell; in the one-row view it is named.
	if s.reversed() == 1 {
		return nil
	}
	if !s.isBoard() && s.row(s.sel()) >= 0 {
		return nil
	}
	return fmt.Errorf("the selected device %q is not marked on screen:\n%s", s.sel(), s.text())
}

func (s *boardBDD) terminalOf(w, h int) error { s.big(); s.w, s.h = w, h; return nil }

func (s *boardBDD) miniFirstRow() error {
	if s.isBoard() || s.row("268") < 0 || s.row("●234") < 0 {
		return fmt.Errorf("the body is not the mini view's first row:\n%s", s.text())
	}
	return s.fits()
}

// ---- the mini view ----------------------------------------------------------

func (s *boardBDD) bigAt(w, h int) error { s.big(); s.open(w, h); return nil }

// mini is the frame's rows from the windowshade's title to the rule that opens the footer.
func (s *boardBDD) mini() []string {
	var out []string
	for i, ln := range s.plain {
		t := strings.TrimSpace(ln)
		if i > 0 && (t == "" || strings.HasPrefix(t, "───") || strings.HasPrefix(t, "---")) {
			if len(out) > 0 && i > 1 {
				break
			}
			continue
		}
		out = append(out, ln)
	}
	return out
}

func (s *boardBDD) miniRows(n int) error {
	if got := len(s.mini()); got != n {
		return fmt.Errorf("the mini view is %d rows, want %d:\n%s", got, n, s.text())
	}
	return nil
}

func (s *boardBDD) miniFirst(a, b, end string) error {
	r := strings.TrimRight(s.mini()[0], " ")
	if !strings.Contains(r, a) || !strings.Contains(r, b) || !strings.HasSuffix(r, end) || !strings.Contains(r, "[3] EDGE") {
		return fmt.Errorf("the first row reads %q", r)
	}
	return nil
}

func (s *boardBDD) miniSecond() error {
	r := s.mini()[1]
	for _, w := range []string{"█", "87% on air", "7 models", "load 0.30"} {
		if !strings.Contains(r, w) {
			return fmt.Errorf("the second row reads %q, want %q", r, w)
		}
	}
	return nil
}

func (s *boardBDD) loudest() edge.TroubleCall {
	calls := append([]edge.TroubleCall{}, s.f.trouble...)
	edge.SortCalls(calls)
	return calls[0]
}

func (s *boardBDD) miniThird() error {
	r := s.mini()[2]
	c := s.loudest()
	for _, w := range []string{"▲ " + c.Node, c.When, "and 7 more", "◌ 4 nearby"} {
		if !strings.Contains(r, w) {
			return fmt.Errorf("the third row reads %q, want %q", r, w)
		}
	}
	return nil
}

func (s *boardBDD) miniNoDevices() error {
	for _, ln := range s.mini()[1:] {
		if cellCount(ln) > 2 {
			return fmt.Errorf("the mini view draws devices: %q", ln)
		}
	}
	return s.wantNot("▲ TROUBLE", "● ON AIR 234", "YOUR EDGE NETWORK", "WHAT YOU CAN DO")
}

func (s *boardBDD) miniRenders() error { s.open(100, 30); s.key("m"); return nil }

func (s *boardBDD) thirdReads(text string) error {
	if r := strings.TrimSpace(s.mini()[2]); r != text {
		return fmt.Errorf("the third row reads %q, want %q", r, text)
	}
	return nil
}

func (s *boardBDD) twoInTrouble() error {
	s.plainEdge(30)
	s.devs[5] = trouble(s.devs[5], "disk 94% over 90", 94, 90, 3*time.Hour, edge.MetricDisk)
	s.devs[9] = trouble(s.devs[9], "cpu 91°C over 85", 91, 85, time.Minute, edge.MetricCPUTemp)
	return nil
}

func (s *boardBDD) thirdNamesSorted() error {
	c := s.loudest()
	if r := s.mini()[2]; !strings.Contains(r, "▲ "+c.Node) {
		return fmt.Errorf("the third row reads %q, want %q first", r, c.Node)
	}
	return nil
}

func (s *boardBDD) miniAtCols(cols int) error { s.big(); s.open(cols, 30); s.key("m"); return nil }

func (s *boardBDD) miniDraws(what string) error {
	rows := s.mini()
	if err := s.fits(); err != nil {
		return err
	}
	switch {
	case strings.HasPrefix(what, "all three"):
		return s.miniRows(3)
	case strings.HasPrefix(what, "the first row and the third"):
		if len(rows) != 2 || !strings.Contains(rows[1], "▲ ") || strings.Contains(rows[1], "█") {
			return fmt.Errorf("want the first row and the third:\n%s", strings.Join(rows, "\n"))
		}
	default:
		// One row, and what a narrow row keeps is the counts, whole: every state's, before any word
		// of the title that had to go.
		if len(rows) != 1 || !strings.Contains(rows[0], "268 "+s.counts()) || strings.Contains(rows[0], "[3] EDGE") {
			return fmt.Errorf("want the first row only, the counts kept whole:\n%s", strings.Join(rows, "\n"))
		}
	}
	return nil
}

func (s *boardBDD) treeOf(n int) error { s.plainEdge(n); s.open(140, 60); return s.bodyIs("the tree") }

func (s *boardBDD) miniWith(n string) error {
	r := s.mini()[0]
	if !strings.Contains(r, " "+n+" ") || !strings.Contains(r, "●"+n) || s.row("YOUR EDGE NETWORK") >= 0 {
		return fmt.Errorf("the body is not the mini view:\n%s", s.text())
	}
	return nil
}

func (s *boardBDD) selectedOnTheBoard(name string) error {
	s.big()
	s.selName = name
	s.open(100, 30)
	return nil
}

func (s *boardBDD) mThenM() error { s.key("m", "m"); return nil }

func (s *boardBDD) miniNamesLoudest(name string) error {
	s.big()
	for i := range s.devs {
		if s.devs[i].st == "trouble" && s.devs[i].name != name {
			s.devs[i].since = time.Minute // the oldest call of a priority is the loudest
		}
	}
	s.selName = "garage"
	s.open(100, 30)
	s.key("m")
	if r := s.mini()[2]; !strings.Contains(r, "▲ "+name) {
		return fmt.Errorf("the mini view names %q", r)
	}
	return nil
}

func (s *boardBDD) theMiniView() error { s.big(); s.open(100, 30); s.key("m"); return nil }

func (s *boardBDD) noForgetAndStatus(text string) error {
	if err := s.noForget(); err != nil {
		return err
	}
	return s.statusSays(text)
}

func (s *boardBDD) twoFrames() error {
	s.need()
	s.keep = strings.Join(s.color, "\n")
	s.f.now = s.f.now.Add(time.Second)
	s.m.frame += 20
	s.render()
	return nil
}

func (s *boardBDD) identical() error {
	if got := strings.Join(s.color, "\n"); got != s.keep {
		return fmt.Errorf("the two frames differ")
	}
	return nil
}

// ---- colour, glyphs, motion ------------------------------------------------

func (s *boardBDD) noColorSet() error {
	s.noColor = true
	return os.Setenv("NO_COLOR", "1")
}

func (s *boardBDD) sizes(fn func(w, h int) error) error {
	for _, sz := range [][2]int{{60, 20}, {100, 30}, {140, 44}} {
		s.selName = "pi-044"
		s.open(sz[0], sz[1])
		if err := fn(sz[0], sz[1]); err != nil {
			return fmt.Errorf("at %dx%d: %w", sz[0], sz[1], err)
		}
	}
	return nil
}

func (s *boardBDD) noEscapes() error {
	return s.sizes(func(int, int) error {
		for _, ln := range s.plain {
			if strings.Contains(ln, "\x1b[") {
				return fmt.Errorf("a line carries an escape: %q", ln)
			}
		}
		return nil
	})
}

func (s *boardBDD) shapesAndWords() error {
	return s.sizes(func(w, _ int) error {
		if err := s.want("▲", "◐", "●", "◌", "⊗"); err != nil {
			return err
		}
		if w >= 80 {
			return s.want("HEARD", "ON AIR", "DARK")
		}
		return nil
	})
}

func (s *boardBDD) selectedMarked() error {
	return s.sizes(func(int, int) error {
		if s.row(">▲") < 0 && s.row("> ▲") < 0 {
			return fmt.Errorf("the selected device has no leading >:\n%s", s.text())
		}
		return nil
	})
}

func (s *boardBDD) asciiSet() error { return os.Setenv("ROGERAI_ASCII", "1") }

func (s *boardBDD) asciiCells() error {
	s.selName = "pi-044"
	s.open(140, 44)
	for _, ln := range s.plain[s.headerRow():] {
		if strings.Contains(ln, "WHAT YOU CAN DO") {
			break
		}
		for _, r := range ln {
			if r > 127 {
				return fmt.Errorf("the board draws %q outside ASCII: %q", string(r), ln)
			}
		}
	}
	return s.want("!5", "x3", "?4", "o11", "#234", ".15")
}

func (s *boardBDD) asciiMeters() error {
	if regexp.MustCompile(`\[#+[#.|]*\|[#.]*\]`).FindString(s.text()) == "" {
		return fmt.Errorf("no ASCII meter with a threshold:\n%s", s.text())
	}
	return nil
}

func (s *boardBDD) asciiRules() error { return s.want("-----", " | ") }

func (s *boardBDD) rendersAtM() error { s.selName = "pi-044"; s.open(100, 60); return nil }

func (s *boardBDD) newDarkUnderHeading(a, b string) error {
	return s.want("⊗ "+a+" 3", "○ "+b+" 15")
}

func (s *boardBDD) ungroupedCells(a, b string) error {
	s.key("w", "w", "w")
	wall := strings.Join(s.wallRows(), "")
	if strings.Count(wall, a) != 3 || strings.Count(wall, b) != 15 {
		return fmt.Errorf("the wall has %d %s and %d %s:\n%s", strings.Count(wall, a), a, strings.Count(wall, b), b, s.text())
	}
	return nil
}

func (s *boardBDD) rendersInColour() error {
	s.big()
	s.selName = "garage"
	s.open(140, 44)
	return nil
}

// liveRuns is every stretch of the board drawn in the alarm red.
func (s *boardBDD) liveRuns() []string {
	var out []string
	for _, ln := range s.color[s.headerRow():] {
		if strings.Contains(stripANSI(ln), "WHAT YOU CAN DO") {
			break
		}
		for _, r := range lookRuns(ln) {
			if r.hasF && near(r.fg, look.Live) && strings.TrimSpace(r.text) != "" {
				out = append(out, r.text)
			}
		}
	}
	return out
}

func (s *boardBDD) liveOnAlarms() error {
	all := strings.Join(s.liveRuns(), "|")
	for _, w := range []string{"▲5", "○3", "▲", "91.0°C", "▒"} {
		if !strings.Contains(all, w) {
			return fmt.Errorf("%q is not red; red runs: %s", w, all)
		}
	}
	return nil
}

func (s *boardBDD) nothingElseLive() error {
	for _, r := range s.liveRuns() {
		t := strings.TrimSpace(r)
		ok := strings.ContainsAny(t, "▲○▒█┊") || strings.Contains(t, "°C") || strings.Contains(t, "%") || strings.Contains(t, "dark ") ||
			strings.Contains(t, "over") || strings.Contains(t, "NEEDS YOU") || t == ">" || regexp.MustCompile(`^\d`).MatchString(t)
		if !ok {
			return fmt.Errorf("%q is drawn in the alarm red", t)
		}
	}
	return nil
}

func (s *boardBDD) reducedMotion() error { return nil }

// ---- what does not change ---------------------------------------------------

func (s *boardBDD) keyAppliesSelected() error { s.big(); s.keyTable = true; return nil }

func (s *boardBDD) keyHappens(what string) error {
	key := s.keep
	s.selName = "garage"
	if key == "i" || key == "a" {
		s.selName = "pi-new-a"
	}
	s.open(100, 40)
	reads := s.f.reads
	cmd := s.key(key)
	e := s.m.edge
	ok := false
	switch key {
	case "i":
		ok = cmd != nil
	case "a":
		ok = s.m.edge.nearby.invited[s.f.cands[1].ID] || strings.Contains(stripANSI(s.m.status), "pi-new-a")
	case "f":
		ok = e.forgetID != "" || strings.Contains(stripANSI(s.m.status), "forget")
	case "n":
		ok = e.renaming
	case "h", "o":
		ok = cmd != nil
	case "s":
		ok = strings.Contains(stripANSI(s.m.status), "on the other machine, run:")
	case "b":
		ok = e.binding || strings.Contains(stripANSI(s.m.status), "Bind Model")
	case "r":
		ok = s.f.reads > reads
	case "e":
		ok = e.setup != nil && e.setup.open || strings.Contains(stripANSI(s.m.status), "set up")
	case "tab":
		ok = e.actionFocused
	}
	if !ok {
		return fmt.Errorf("%s did not do %s (status %q)", key, what, stripANSI(s.m.status))
	}
	return nil
}

func (s *boardBDD) recordAndNearby() error { s.big(); return nil }

func (s *boardBDD) exactlyThoseDevices() error {
	s.open(100, 60)
	got := s.order(400)
	sort.Strings(got)
	want := s.matching(func(bdev) bool { return true })
	if strings.Join(got, ",") != strings.Join(want, ",") {
		return fmt.Errorf("the board draws %d devices, want %d", len(got), len(want))
	}
	return nil
}

func (s *boardBDD) cannotBeRead() error { s.plainEdge(30); s.unread = true; return nil }

func (s *boardBDD) saysCouldNotRead(retry string) error {
	return s.want("the Edge could not be read", retry)
}

func (s *boardBDD) nothingDrawn() error {
	if s.isBoard() {
		return fmt.Errorf("a board is drawn for an Edge that could not be read:\n%s", s.text())
	}
	for _, ln := range s.plain {
		if strings.Contains(ln, "████") || cellCount(ln) > 3 {
			return fmt.Errorf("a bar or a wall is drawn for an Edge that could not be read: %q", ln)
		}
	}
	return nil
}

func TestBoardFeature(t *testing.T) {
	st := &boardBDD{}
	suite := godog.TestSuite{
		Name: "edge-board",
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
				st.reset(t)
				return ctx, nil
			})
			sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
				lipgloss.SetColorProfile(termenv.Ascii)
				quiet = true // as every test runs: no terminal, no motion
				_ = os.Unsetenv("NO_COLOR")
				return ctx, os.Unsetenv("ROGERAI_ASCII")
			})
			sc.Step(`^a set-up machine "shed" that is the authority of its Edge$`, st.nop)
			sc.Step(`^the TUI is on \[3\] EDGE with a measured terminal size$`, st.nop)

			// 1
			sc.Step(`^an Edge of (\d+) devices$`, st.edgeOfN)
			sc.Step(`^\[3\] EDGE renders at (\d+)x(\d+)$`, st.rendersAt)
			sc.Step(`^\[3\] EDGE renders$`, st.renders)
			sc.Step(`^the body is (the tree|the list|the board)$`, st.bodyIs)
			sc.Step(`^an Edge of (\d+) devices drawn as the tree with "([^"]*)" selected$`, st.treeWithSelected)
			sc.Step(`^the owner presses (v|z|→|↓|enter|esc|>|w|m|f|i|a|n|h|o|s|b|r|e|tab)$`, st.presses)
			sc.Step(`^the body is the (board|tree|list) and "([^"]*)" is selected$`, st.bodyAndSelected)
			sc.Step(`^an Edge of (\d+) devices with a device being adopted$`, st.edgeWithAdopting)
			sc.Step(`^an Edge of (\d+) devices and (\d+) nearby$`, st.edgeAndNearby)
			sc.Step(`^an Edge of (\d+) devices and two rogers running on this machine$`, st.edgeAndRogers)
			sc.Step(`^the header counts "([^"]*)" and "([^"]*)"$`, st.headerHasBoth)
			sc.Step(`^a group "([^"]*)" names both rogers$`, st.rogersGroup)
			sc.Step(`^a roger can be selected, and its buttons are the roger's$`, st.rogerSelectable)
			sc.Step(`^a dark device whose only unanswered call is a temperature rule$`, st.darkWithTempCall)
			sc.Step(`^the header counts "([^"]*)" dark and still "([^"]*)" newly dark$`, st.darkAndNewDark)
			sc.Step(`^(\d+) dark devices, the selection on one of them, at (\d+)x(\d+)$`, func(_, w, h int) error { return st.manyDarkWindow(w, h) })
			sc.Step(`^DARK is a window that holds the selection, with a row "showing A-B of 1515"$`, st.darkIsWindow)
			sc.Step(`^DARK is drawn with the selection in it$`, st.darkWindowed)
			sc.Step(`^the board is given fewer and fewer rows$`, st.fewerRows)
			sc.Step(`^drawn at (\d+)x(\d+) the frame is at most (\d+) rows$`, st.drawnAtFits)
			sc.Step(`^the owner leaves \[3\] EDGE and comes back$`, st.leavesAndReturns)
			sc.Step(`^no filter is shown and every device is drawn$`, st.noFilterAllDrawn)
			sc.Step(`^the owner is typing a filter on an Edge of (\d+) devices$`, st.typingOnEdgeOf)
			sc.Step(`^the Edge shrinks to (\d+) devices$`, st.edgeShrinks)
			sc.Step(`^the next key is the screen's own, not text$`, st.nextKeyIsTheScreens)
			sc.Step(`^the rename prompt is open on the board$`, st.renamePromptOpen)
			sc.Step(`^the owner presses alt\+m$`, st.pressesAltM)
			sc.Step(`^the rename prompt is still on screen$`, st.renameStillShown)
			sc.Step(`^the adopting device's name and its code are on screen$`, st.adoptingOnScreen)
			sc.Step(`^the body is still the board$`, func() error { return st.bodyIs("the board") })
			sc.Step(`^the status line says "([^"]*)"$`, st.statusSays)

			// 2
			sc.Step(`^an Edge of 268 devices: 234 on air, 11 heard, 5 in trouble, 3 newly dark, 15 dark$`, st.bigEdge)
			sc.Step(`^(\d+) devices nearby$`, st.nearbyN)
			sc.Step(`^the board renders$`, st.boardRenders)
			sc.Step(`^the header reads "([^"]*)" then "([^"]*)"$`, st.headerCounts)
			sc.Step(`^each count is in its state's colour$`, st.countsInColour)
			sc.Step(`^nearby devices are not part of the 268$`, st.nearbyNotCounted)
			sc.Step(`^an Edge with no device in trouble$`, st.noTrouble)
			sc.Step(`^the header has no "([^"]*)" count$`, st.headerHasNo)
			sc.Step(`^an Edge of 268 devices of which 1 is in trouble$`, st.oneTrouble)
			sc.Step(`^the bar under the header is as wide as the body$`, st.barWide)
			sc.Step(`^each state's segment is proportional to its count$`, st.barProportional)
			sc.Step(`^the trouble segment is at least one cell wide$`, st.troubleSegment)

			// 3
			sc.Step(`^the board renders at (\d+)x(\d+)$`, st.rendersAt)
			sc.Step(`^the wall has (\d+) cells in rows of at most (\d+)$`, st.wallCells)
			sc.Step(`^each cell is its state's shape in its state's colour$`, st.cellsColoured)
			sc.Step(`^the cells are in the current sort order, left to right, top to bottom$`, st.wallInSortOrder)
			sc.Step(`^the board at (\d+)x(\d+) with "([^"]*)" selected$`, st.boardAtSelected)
			sc.Step(`^exactly one cell is drawn in reverse$`, st.oneReversed)
			sc.Step(`^the readout under the wall starts "([^"]*)" and says its kind, its state and when it was last heard$`, st.readoutStarts)
			sc.Step(`^the selected device is (in trouble.*|newly dark.*|nearby|on air.*|dark)$`, st.selectedIs)
			sc.Step(`^the readout's second row is (.+)$`, st.readoutSecond)
			sc.Step(`^an on air device that has reported no temperature$`, st.noTempDevice)
			sc.Step(`^it is selected on the board$`, st.itIsSelected)
			sc.Step(`^the readout shows no temperature at all$`, st.noTempShown)

			// 4
			sc.Step(`^the groups appear in the order (.+)$`, st.groupOrder)
			sc.Step(`^each group's heading is its shape, its word and its count$`, st.headingsCount)
			sc.Step(`^a state with no devices has no heading$`, st.noEmptyHeading)
			sc.Step(`^the board at (\d+)x(\d+)$`, st.boardAt)
			sc.Step(`^it renders$`, st.itRendersOrNop)
			sc.Step(`^each device in TROUBLE is a chip with its shape, its name and the reading that crossed$`, st.troubleChips)
			sc.Step(`^each device in NEWLY DARK is a chip with its name and how long it has been dark$`, st.newDarkChips)
			sc.Step(`^each device in NEARBY and HEARD is a chip with its shape and its name$`, st.nameChips)
			sc.Step(`^a name longer than its chip is cut with an ellipsis, never wrapped$`, st.longNameCut)
			sc.Step(`^the board at (\d+)x(\d+) with 7 machines, 216 boards and 11 phones on air$`, st.boardAt)
			sc.Step(`^this machine and the machines are named chips, this machine first$`, st.machineChips)
			sc.Step(`^"([^"]*)" and "([^"]*)" are each a labelled cell wall$`, st.kindWalls)
			sc.Step(`^a kind with no on air device has no row$`, st.noEmptyKind)
			sc.Step(`^15 dark devices, the oldest dark for 23 days$`, st.bigEdge)
			sc.Step(`^the DARK heading reads "([^"]*)"$`, st.darkHeading)
			sc.Step(`^the 15 devices are cells in Ash$`, st.darkCellsAsh)
			sc.Step(`^a dark device "([^"]*)"$`, st.darkDevice)
			sc.Step(`^the board renders at S, M and L$`, st.everySize)
			sc.Step(`^"([^"]*)" has a cell at every size and can be selected$`, st.keptAtEverySize)

			// 5
			sc.Step(`^the board at (\d+)x(\d+) with 5 devices in trouble and 3 newly dark$`, st.boardAt)
			sc.Step(`^one group "([^"]*)" holds (\d+) cards$`, st.needsYouCards)
			sc.Step(`^a trouble card has the name, the kind glyph with the reading and its duration, and a meter with a tick at the rule's threshold$`, st.troubleCard)
			sc.Step(`^the meter is red from the tick onward$`, st.meterRedFromTick)
			sc.Step(`^a newly dark card says how long it has been dark and "no reading since then"$`, st.newDarkCard)
			sc.Step(`^each on air machine is a card with its name, the model it serves, and a load meter$`, st.machineCards)
			sc.Step(`^a machine serving nothing says "machine" where the model would be$`, st.machineNoModel)
			sc.Step(`^a pane on the right is separated by a rule$`, st.paneSeparated)
			sc.Step(`^it shows the device's eye, name, kind, STATUS, ALERT, CPU, LOAD, DISK, SERVES, PATH, TAGS and LATELY$`, st.inspectorShows)
			sc.Step(`^it ends with the keys that act on this device$`, st.inspectorKeys)
			sc.Step(`^the owner moves the selection to "([^"]*)"$`, st.moveTo)
			sc.Step(`^the inspector shows "([^"]*)"$`, st.inspectorNames)
			sc.Step(`^a nearby device is selected at (\d+)x(\d+)$`, st.nearbySelectedAt)
			sc.Step(`^the inspector has no CPU, LOAD, DISK, SERVES or PATH row$`, st.inspectorHasNoReadings)
			sc.Step(`^its keys are "([^"]*)" and "([^"]*)"$`, st.inspectorKeysAre)
			sc.Step(`^a row under the bar reads the on air share, the count of models on air, the fleet's mean load with a sparkline, and the hottest device$`, st.summaryRow)
			sc.Step(`^the hottest device is in red only if its rule is firing$`, st.hottestRedOnlyFiring)

			// 6
			sc.Step(`^the size is (S|M|L|auto)$`, st.sizeIs)
			sc.Step(`^the board on auto at (\d+)x(\d+)$`, st.boardAt)
			sc.Step(`^the size is (S|M|L|auto) and the header's right end reads "([^"]*)"$`, st.sizeAndRight)
			sc.Step(`^the owner presses (z|>) (twice) more$`, st.pressesTimes)
			sc.Step(`^the owner chose size (S|M|L)$`, st.choseSize)
			sc.Step(`^the board is drawn at size (S|M|L)$`, st.sizeIs)
			sc.Step(`^the header's right end reads "([^"]*)"$`, st.headerRight)
			sc.Step(`^roger is closed and opened again on \[3\] EDGE$`, st.reopened)
			sc.Step(`^the config holds edge_board_size "([^"]*)"$`, st.configHolds)
			sc.Step(`^the board on auto at (\d+)x(\d+) with "([^"]*)" selected$`, st.boardAtSelected)
			sc.Step(`^the terminal becomes (\d+)x(\d+)$`, st.terminalBecomes)
			sc.Step(`^the board is drawn at size (S|M|L) with "([^"]*)" selected$`, st.drawnAtSizeSelected)

			// 7
			sc.Step(`^the board at (\d+)x(\d+) with the first cell selected$`, st.firstCellSelected)
			sc.Step(`^the second cell is selected$`, st.secondCell)
			sc.Step(`^the cell under it is selected$`, st.cellUnder)
			sc.Step(`^← on the first cell and ↑ on the top row change nothing$`, st.edgesStop)
			sc.Step(`^a group whose last row is shorter than the one above$`, st.shortLastRow)
			sc.Step(`^the owner presses ↓ from a cell with nothing under it$`, st.downFromNothingUnder)
			sc.Step(`^the last cell of the row below is selected$`, st.lastOfRowBelow)
			sc.Step(`^the last TROUBLE chip is selected at (\d+)x(\d+)$`, st.lastTroubleChip)
			sc.Step(`^the first device of the next group is selected$`, st.firstOfNextGroup)
			sc.Step(`^the bottom row of the board is selected and the device has actions$`, st.bottomRowWithActions)
			sc.Step(`^the first action button has the focus$`, st.actionFocused)
			sc.Step(`^"([^"]*)" is selected on the board$`, st.selectedOnTheBoard)
			sc.Step(`^the owner presses enter and then esc$`, st.enterThenEsc)
			sc.Step(`^the board is drawn with "([^"]*)" selected$`, st.boardWithSelected)

			// 8
			sc.Step(`^the owner presses / and types "([^"]*)"$`, st.typeFilter)
			sc.Step(`^only devices whose name contains "([^"]*)" are drawn$`, st.onlyNameContains)
			sc.Step(`^the header reads "([^"]*)" and "([^"]*)"$`, st.headerFilter)
			sc.Step(`^the counts and the bar still describe the whole Edge$`, st.countsWholeEdge)
			sc.Step(`^the owner filters by (.+)$`, st.filterBy)
			sc.Step(`^the board draws (.+)$`, st.boardDraws)
			sc.Step(`^only dark boards are drawn$`, st.onlyDarkBoards)
			sc.Step(`^the body reads "([^"]*)"$`, st.bodyReads)
			sc.Step(`^no device is drawn$`, st.noDeviceDrawn)
			sc.Step(`^the owner is typing the filter "([^"]*)"$`, st.typingFilter)
			sc.Step(`^the filter stays and the arrows move among the matches$`, st.filterStays)
			sc.Step(`^the filter is cleared and every device is drawn$`, st.filterCleared)
			sc.Step(`^a second esc leaves \[3\] EDGE as it does today$`, st.secondEscLeaves)
			sc.Step(`^the owner is typing a filter$`, st.typingAFilter)
			sc.Step(`^the owner types "([^"]*)"$`, st.types)
			sc.Step(`^the filter reads "([^"]*)"$`, st.filterReads)
			sc.Step(`^no forget is started$`, st.noForget)
			sc.Step(`^"([^"]*)" is selected$`, st.isSelected)
			sc.Step(`^the first match is selected$`, st.firstMatchSelected)

			// 9
			sc.Step(`^the board sorted by (status|name|kind|last seen)$`, st.sortedBy)
			sc.Step(`^the sort is (name|status|kind|last seen) and the header reads "([^"]*)"$`, func(n, _ string) error { return st.sortIs(n) })
			sc.Step(`^the sort is (name|status|kind|last seen)$`, st.sortIs)
			sc.Step(`^< steps the same cycle backwards$`, st.sortBackwards)
			sc.Step(`^devices are ordered by (.+), then by name$`, st.orderedBy)
			sc.Step(`^the board grouped by status$`, st.groupedByStatus)
			sc.Step(`^the groups are the kinds, each with its count, and each device keeps its state's shape and colour$`, st.groupsAreKinds)
			sc.Step(`^the groups are the owner's tags, with "([^"]*)" last$`, st.groupsAreTags)
			sc.Step(`^there are no groups: one wall in sort order$`, st.noGroups)
			sc.Step(`^the groups are the states again$`, st.groupsAreStates)
			sc.Step(`^a device tagged "([^"]*)" and "([^"]*)" and the board grouped by tag$`, st.twoTags)
			sc.Step(`^it is drawn once, under "([^"]*)"$`, st.drawnOnceUnder)
			sc.Step(`^the owner changes the sort, then the grouping$`, st.changeSortAndGroup)
			sc.Step(`^"([^"]*)" is still selected$`, st.stillSelected)
			sc.Step(`^the owner sorted by name and grouped by kind$`, st.sortedNameGroupedKind)
			sc.Step(`^the board is sorted and grouped by status$`, st.sortedGroupedStatus)

			// 10
			sc.Step(`^the board at (\d+)x(\d+) needs more rows than the body has$`, st.needsMoreRows)
			sc.Step(`^165 dark devices and the board at (\d+)x(\d+) needs more rows than the body has$`, st.manyDarkNeedsMoreRows)
			sc.Step(`^DARK, one row of 15 cells, is drawn and not folded$`, st.oneRowNotFolded)
			sc.Step(`^a group folded for another's sake is drawn again when the rows allow$`, st.refoldedDrawnAgain)
			sc.Step(`^DARK is folded first to one row "([^"]*)"$`, st.darkFoldsFirst)
			sc.Step(`^then the on air kind walls fold to one row "([^"]*)"$`, st.onAirFoldsNext)
			sc.Step(`^then HEARD, then NEARBY, then NEWLY DARK, then TROUBLE$`, st.restFoldInOrder)
			sc.Step(`^the frame is at most the terminal's rows$`, st.frameFits)
			sc.Step(`^the selection is on a dark device and the rows have run out$`, st.selectionOnDarkRowsOut)
			sc.Step(`^the other groups fold in its place$`, st.othersFold)
			sc.Step(`^165 dark devices, DARK folded, and the last on air device selected$`, st.darkFoldedLastOnAir)
			sc.Step(`^the first dark device is selected and DARK is drawn$`, st.firstDarkSelectedDrawn)
			sc.Step(`^(\d+) on air boards at (\d+)x(\d+)$`, st.manyBoards)
			sc.Step(`^the wall draws as many rows as fit, holding the selection$`, st.wallHoldsSelection)
			sc.Step(`^a row reads "showing cells 1-N of 3000 · ↑↓ moves through them"$`, st.showingCells)
			sc.Step(`^no line is wider than the terminal's columns$`, st.noWide)
			sc.Step(`^the selected device is on screen$`, st.selectedOnScreen)
			sc.Step(`^a terminal of (\d+)x(\d+)$`, st.terminalOf)
			sc.Step(`^the body is the mini view's first row$`, st.miniFirstRow)

			// 11
			sc.Step(`^an Edge of 268 devices and 4 nearby at (\d+)x(\d+)$`, st.bigAt)
			sc.Step(`^the body is exactly three rows$`, func() error { return st.miniRows(3) })
			sc.Step(`^the first row is the windowshade's title with "([^"]*)" and "([^"]*)" and ends "([^"]*)"$`, st.miniFirst)
			sc.Step(`^the second row is the bar, then the on air share, the count of models on air and the mean load$`, st.miniSecond)
			sc.Step(`^the third row names the loudest device in trouble with its rule and duration, how many more need the owner, and how many are nearby$`, st.miniThird)
			sc.Step(`^no device row, chip, cell wall or card is drawn$`, st.miniNoDevices)
			sc.Step(`^an Edge with no firing rule and nothing nearby$`, st.quiet)
			sc.Step(`^the mini view renders$`, st.miniRenders)
			sc.Step(`^the third row reads "([^"]*)"$`, st.thirdReads)
			sc.Step(`^two devices in trouble$`, st.twoInTrouble)
			sc.Step(`^the third row names the one edge\.SortCalls puts first$`, st.thirdNamesSorted)
			sc.Step(`^the mini view renders at (\d+) columns$`, st.miniAtCols)
			sc.Step(`^it draws (.+)$`, st.miniDraws)
			sc.Step(`^an Edge of (\d+) devices drawn as the tree$`, st.treeOf)
			sc.Step(`^the body is the mini view with "([^"]*)" and the counts$`, st.miniWith)
			sc.Step(`^the owner presses m and then m again$`, st.mThenM)
			sc.Step(`^the mini view names "([^"]*)" as the loudest$`, st.miniNamesLoudest)
			sc.Step(`^the mini view$`, st.theMiniView)
			sc.Step(`^no forget is started and the status line says "([^"]*)"$`, st.noForgetAndStatus)
			sc.Step(`^the mini view with no relay, no agent turn and nothing on air changing$`, st.theMiniView)
			sc.Step(`^two frames are drawn a second apart$`, st.twoFrames)
			sc.Step(`^they are identical$`, st.identical)

			// 12
			sc.Step(`^NO_COLOR is set$`, st.noColorSet)
			sc.Step(`^no line carries a colour escape$`, st.noEscapes)
			sc.Step(`^every state is told by its shape and every group by its word$`, st.shapesAndWords)
			sc.Step(`^the selected device is marked by reverse video or by a leading ">"$`, st.selectedMarked)
			sc.Step(`^the terminal's glyph set is ASCII$`, st.asciiSet)
			sc.Step(`^the cells are "!", "x", "\?", "o", "#" and "\."$`, st.asciiCells)
			sc.Step(`^meters are drawn as "\[####\.\.\.\.\]" with "\|" at the threshold$`, st.asciiMeters)
			sc.Step(`^rules and the inspector's separator are "-" and "\|"$`, st.asciiRules)
			sc.Step(`^NO_COLOR is set and the glyph set is Unicode$`, st.noColorSet)
			sc.Step(`^the board renders at M$`, st.rendersAtM)
			sc.Step(`^newly dark devices are under "([^"]*)" and dark ones under "([^"]*)"$`, st.newDarkUnderHeading)
			sc.Step(`^in an ungrouped wall a newly dark cell is "([^"]*)" and a dark cell is "([^"]*)"$`, st.ungroupedCells)
			sc.Step(`^the board renders in colour$`, st.rendersInColour)
			sc.Step(`^Live is on trouble and newly dark devices, their counts, their bar segments and firing readings$`, st.liveOnAlarms)
			sc.Step(`^nothing else on the board is Live$`, st.nothingElseLive)
			sc.Step(`^reduced motion is on, or nothing is live$`, st.reducedMotion)

			// 16
			sc.Step(`^the terminal allows motion$`, st.motionAllowed)
			sc.Step(`^the app's clock is running$`, st.clockRunning)
			sc.Step(`^the app's clock is not running for the scene$`, st.clockResting)
			sc.Step(`^over the next frames the mast's rings change and a signal moves along the wire$`, st.mastAndSignalMove)
			sc.Step(`^the names, the states and the words under the sprites do not move$`, st.wordsStill)
			sc.Step(`^the scene is on, the terminal allows motion, and an Edge with a board in trouble and a dark machine$`, st.sceneTroubleAndDark)
			sc.Step(`^over the next frames a "([^"]*)" comes and goes over the board in trouble$`, st.alarmFlashes)
			sc.Step(`^a "([^"]*)" comes and goes over the dark machine$`, st.darkSleeps)
			sc.Step(`^two frames a second apart are the same$`, st.twoFramesSame)

			// 15
			sc.Step(`^the scene is on and an Edge of this machine, a machine, a board, a phone and a roger$`, st.sceneSmall)
			sc.Step(`^the scene is on and an Edge with a dark machine "([^"]*)"$`, st.sceneWithDark)
			sc.Step(`^the scene is on and an Edge of (\d+) devices$`, st.sceneOfN)
			sc.Step(`^this machine is a mast, and every device is its kind's sprite with its name under it$`, st.spritesDrawn)
			sc.Step(`^a wire runs from the mast with a drop to each device$`, st.wireDrawn)
			sc.Step(`^each tile says its state with its shape, and what it serves$`, st.tilesSayState)
			sc.Step(`^the header, the bar and the legend are the board's$`, st.boardsOwnChrome)
			sc.Step(`^the "([^"]*)" sprite's screen is blank and its drop is "([^"]*)"$`, st.darkSprite)
			sc.Step(`^its tile reads "○ dark" and how long$`, st.darkTile)
			sc.Step(`^→ moves the selection to the next sprite and marks its name$`, st.arrowMovesSprite)
			sc.Step(`^a click on a sprite's name selects it$`, st.clickSprite)
			sc.Step(`^enter opens the selected device's page$`, st.enterOpens)
			sc.Step(`^the classic map is drawn and the status line says "([^"]*)"$`, st.classicDrawn)
			sc.Step(`^the scene is drawn again$`, st.sceneAgain)
			sc.Step(`^no sprite is drawn and every device is a chip or a cell$`, st.noSprite)
			sc.Step(`^a "([^"]*)" row carries the address and a "([^"]*)" row is drawn$`, st.factsDrawn)
			sc.Step(`^the scene's rows hold no character outside ASCII$`, st.sceneASCII)

			sc.Step(`^every sprite is five rows tall over its name, and the mast is the tallest thing on the wire$`, st.bigSprites)
			sc.Step(`^the selection, the wire and the tiles' words are as at size M$`, st.bigSceneWorks)
			sc.Step(`^the header's right end reads "([^"]*)" and the devices are cells, not sprites$`, st.zoomChips)
			sc.Step(`^the header's right end reads "([^"]*)" and the sprites are three rows tall$`, st.zoomSmallSprites)
			sc.Step(`^the header's right end reads "([^"]*)" and the sprites are five rows tall$`, st.zoomBigSprites)
			sc.Step(`^the sprites are three rows tall$`, st.smallSprites)

			// 14
			sc.Step(`^the board at (\d+)x(\d+) with a cool board, a hot board and a board with no reading$`, st.tintFixture)
			sc.Step(`^the owner presses t$`, func() error { st.need(); st.key("t"); return nil })
			sc.Step(`^the header names the tint "([^"]*)"$`, st.tintNamed)
			sc.Step(`^the header names no tint$`, st.noTintNamed)
			sc.Step(`^the cool board's cell and the hot board's are different colours, and neither is red$`, st.coolAndHotDiffer)
			sc.Step(`^the board with no reading is dim$`, st.noReadingDim)
			sc.Step(`^a device in trouble is still red and still "([^"]*)"$`, st.troubleStillRed)
			sc.Step(`^a legend row names every state with its shape$`, st.legendNamesStates)
			sc.Step(`^no legend row is drawn$`, st.noLegend)
			sc.Step(`^the legend reads "tint heat" from "cool" to "hot", and says a firing rule stays red$`, st.legendFollowsTint)
			sc.Step(`^the owner presses end$`, st.pressEnd)
			sc.Step(`^the owner presses home$`, st.pressHome)
			sc.Step(`^the last device in the drawing order is selected$`, st.lastSelected)
			sc.Step(`^the first device in the drawing order is selected$`, st.firstSelected)
			sc.Step(`^PgDn from there lands where five ↓ do$`, st.pgDnIsFiveDowns)
			sc.Step(`^the owner clicks on "([^"]*)"$`, st.clickOn)
			sc.Step(`^the owner clicks on it again$`, st.clickOnSelected)
			sc.Step(`^its page is open$`, st.pageOpen)
			sc.Step(`^the owner turns the wheel down$`, st.wheelDown)
			sc.Step(`^the selection is on a row below$`, st.selectionBelow)
			sc.Step(`^the owner clicks on the bar$`, st.clickOnBar)
			sc.Step(`^the selection has not moved$`, st.selectionNotMoved)
			sc.Step(`^a device dark for 6 days whose offline call fired just now$`, st.oldDarkFreshCall)

			// 13
			sc.Step(`^a device the key applies to is selected on the board$`, st.keyAppliesSelected)
			sc.Step(`^(.+) happens exactly as it does on the list today$`, st.keyHappens)
			sc.Step(`^the Edge's record and the nearby list$`, st.recordAndNearby)
			sc.Step(`^the cells are exactly those devices, each once$`, st.exactlyThoseDevices)
			sc.Step(`^the Edge's record cannot be read$`, st.cannotBeRead)
			sc.Step(`^the body says the Edge could not be read and "([^"]*)"$`, st.saysCouldNotRead)
			sc.Step(`^no count, bar or cell is drawn$`, st.nothingDrawn)
		},
		Options: &godog.Options{
			Format: "pretty", TestingT: t, Strict: true,
			Paths: []string{"../../features/edge/board.feature"},
		},
	}
	if bddrun.Run(suite) != 0 {
		t.Fatal("the board scenarios failed")
	}
}

// itRendersOrNop renders a board a Given only described, and leaves an open one alone.
func (s *boardBDD) itRendersOrNop() error {
	if !s.opened {
		s.open(s.w, s.h)
	}
	return nil
}

func (s *boardBDD) edgeWithAdopting(n int) error {
	s.plainEdge(n)
	s.f.adopting = []store.EdgeNode{{ID: "n_" + strings.Repeat("9", 48), Name: "new-pi", Kind: "board"}}
	return nil
}

func (s *boardBDD) adoptingOnScreen() error { return s.want("new-pi", "7KQ2M-9XH4P") }

// ---- 14. the tint, the legend, paging, the mouse ---------------------------------

func (s *boardBDD) tintFixture(w, h int) error {
	s.big()
	for i := range s.devs {
		switch s.devs[i].name {
		case "pi-001":
			s.devs[i].temp = 41
		case "pi-002":
			s.devs[i].temp = 82
		case "pi-003":
			s.devs[i].noTemp = true
		}
	}
	s.selName = "garage"
	s.open(w, h)
	return nil
}

func (s *boardBDD) tintNamed(name string) error {
	if !strings.Contains(s.header(), "tint "+name) {
		return fmt.Errorf("the header reads %q, want tint %s", s.header(), name)
	}
	return nil
}

func (s *boardBDD) noTintNamed() error {
	if strings.Contains(s.header(), "tint ") {
		return fmt.Errorf("the header still names a tint: %q", s.header())
	}
	return s.cellsColoured()
}

// boardCell is the colour of the nth cell (from 0) of the boards wall.
func (s *boardBDD) boardCell(n int) (lookRun, error) {
	at := s.row("boards 216")
	if at < 0 {
		return lookRun{}, fmt.Errorf("no boards wall:\n%s", s.text())
	}
	seen := 0
	for _, r := range lookRuns(s.color[at]) {
		for _, ch := range r.text {
			if strings.ContainsRune(boardCells, ch) {
				if seen == n {
					return r, nil
				}
				seen++
			}
		}
	}
	return lookRun{}, fmt.Errorf("the boards wall has no cell %d", n)
}

func (s *boardBDD) coolAndHotDiffer() error {
	cool, err := s.boardCell(0)
	if err != nil {
		return err
	}
	hot, _ := s.boardCell(1)
	if near(cool.fg, hot.fg) || near(cool.fg, look.Live) || near(hot.fg, look.Live) {
		return fmt.Errorf("cool is %v and hot is %v", cool.fg, hot.fg)
	}
	if !near(cool.fg, look.Dial) || !near(hot.fg, look.Paper) {
		return fmt.Errorf("cool is %v (want the dial blue), hot is %v (want paper)", cool.fg, hot.fg)
	}
	return nil
}

func (s *boardBDD) noReadingDim() error {
	c, err := s.boardCell(2)
	if err != nil {
		return err
	}
	if !near(c.fg, look.Dim) {
		return fmt.Errorf("the board with no reading is %v, want dim", c.fg)
	}
	return nil
}

func (s *boardBDD) troubleStillRed(glyph string) error {
	at := s.row(glyph + " pi-044")
	if at < 0 {
		return fmt.Errorf("pi-044 is not drawn as %s:\n%s", glyph, s.text())
	}
	if r, _ := styleAt(s.color[at], glyph+" pi-044"); !near(r.fg, look.Live) {
		return fmt.Errorf("a device in trouble is %v under the tint", r.fg)
	}
	return nil
}

func (s *boardBDD) legendRow() string {
	for _, ln := range s.plain {
		if strings.Contains(ln, " newly dark  ") || strings.Contains(ln, "tint heat  ") || strings.Contains(ln, "tint load  ") {
			return ln
		}
	}
	return ""
}

func (s *boardBDD) legendNamesStates() error {
	row := s.legendRow()
	for _, w := range []string{"▲ trouble", "○ newly dark", "◌ nearby", "◐ heard", "● on air", "○ dark"} {
		if !strings.Contains(row, w) {
			return fmt.Errorf("the legend reads %q, want %q:\n%s", row, w, s.text())
		}
	}
	return nil
}

func (s *boardBDD) noLegend() error {
	if row := s.legendRow(); row != "" {
		return fmt.Errorf("a legend is drawn with no row to spare: %q", row)
	}
	return s.wantNot("· folded")
}

func (s *boardBDD) legendFollowsTint() error {
	row := s.legendRow()
	for _, w := range []string{"tint heat", "cool", "hot", "no reading", "a rule is firing"} {
		if !strings.Contains(row, w) {
			return fmt.Errorf("the legend reads %q, want %q", row, w)
		}
	}
	return nil
}

func (s *boardBDD) pressNamed(k string) {
	t := map[string]tea.KeyType{"end": tea.KeyEnd, "home": tea.KeyHome, "pgdown": tea.KeyPgDown}[k]
	lipgloss.SetColorProfile(termenv.TrueColor)
	tm, _ := s.m.Update(tea.KeyMsg{Type: t})
	lipgloss.SetColorProfile(termenv.Ascii)
	s.m = tm.(model)
	s.render()
}

func (s *boardBDD) pressEnd() error {
	s.ord = s.order(400)
	s.pressNamed("end")
	return nil
}

func (s *boardBDD) pressHome() error { s.pressNamed("home"); return nil }

func (s *boardBDD) lastSelected() error {
	if s.sel() != s.ord[len(s.ord)-1] {
		return fmt.Errorf("end selected %q, want %q", s.sel(), s.ord[len(s.ord)-1])
	}
	return nil
}

func (s *boardBDD) firstSelected() error {
	if s.sel() != s.ord[0] {
		return fmt.Errorf("home selected %q, want %q", s.sel(), s.ord[0])
	}
	return nil
}

func (s *boardBDD) pgDnIsFiveDowns() error {
	s.pressNamed("pgdown")
	paged := s.sel()
	s.pick(s.ord[0])
	s.key("↓", "↓", "↓", "↓", "↓")
	if paged != s.sel() || paged == s.ord[0] {
		return fmt.Errorf("PgDn landed on %q, five ↓ on %q", paged, s.sel())
	}
	return nil
}

func (s *boardBDD) mouse(x, y int, b tea.MouseButton) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	tm, _ := s.m.Update(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: b})
	lipgloss.SetColorProfile(termenv.Ascii)
	s.m = tm.(model)
	s.render()
}

func (s *boardBDD) clickOn(name string) error {
	for y, ln := range s.plain {
		if strings.Contains(ln, "WHAT YOU CAN DO") {
			break
		}
		// A chip on the board: after the bar, on a row that is not the readout under the rule.
		if i := strings.Index(ln, name); i >= 0 && y > s.headerRow()+1 && !strings.Contains(ln, "·") {
			s.keepSel = name
			s.mouse(lipgloss.Width(ln[:i])+2, y, tea.MouseButtonLeft)
			return nil
		}
	}
	return fmt.Errorf("%q is not a chip on the board:\n%s", name, s.text())
}

func (s *boardBDD) clickOnSelected() error {
	s.m.edge.netDetail = false
	s.render()
	return s.clickOn(s.keepSel)
}

func (s *boardBDD) pageOpen() error {
	if !s.m.edge.netDetail || s.sel() != s.keepSel {
		return fmt.Errorf("the second click did not open %q's page", s.keepSel)
	}
	return nil
}

func (s *boardBDD) wheelDown() error {
	s.keep = s.sel()
	s.mouse(10, 10, tea.MouseButtonWheelDown)
	return nil
}

func (s *boardBDD) selectionBelow() error {
	if s.sel() == s.keep {
		return fmt.Errorf("the wheel did not move the selection off %q", s.keep)
	}
	return nil
}

func (s *boardBDD) clickOnBar() error {
	s.keep = s.sel()
	s.mouse(20, s.headerRow()+1, tea.MouseButtonLeft)
	return nil
}

func (s *boardBDD) selectionNotMoved() error {
	if s.sel() != s.keep || s.m.edge.netDetail {
		return fmt.Errorf("a click on the bar moved the selection to %q", s.sel())
	}
	return nil
}

func (s *boardBDD) oldDarkFreshCall() error {
	s.big()
	for i := range s.devs {
		if s.devs[i].name == "pi-220" {
			s.devs[i].why, s.devs[i].val, s.devs[i].th, s.devs[i].since, s.devs[i].metric = "offline over 5m", 9, 5, time.Minute, edge.MetricOffline
		}
	}
	return nil
}

// ---- 15. the scene -----------------------------------------------------------

func (s *boardBDD) sceneSmall() error {
	s.f.scene = true
	s.devs = []bdev{dev("shed", "host", "air"), dev("garage", "host", "air"), dev("pi-gate", "board", "air"), dev("gentle-ibex-14", "mobile", "air")}
	s.devs[1].model = "gemma-3-27b"
	s.near = nil
	s.f.house = []edge.Instance{{Name: "roger-1"}}
	s.f.selfInst = "roger-1"
	return nil
}

func (s *boardBDD) sceneWithDark(name string) error {
	_ = s.sceneSmall()
	s.devs = append(s.devs, dev(name, "host", "dark"))
	return nil
}

func (s *boardBDD) sceneOfN(n int) error { s.f.scene = true; s.plainEdge(n); return nil }

// nameRow is the scene row a device's name stands on.
func (s *boardBDD) nameRow(name string) int {
	for i := s.headerRow() + 1; i > 0 && i < len(s.plain); i++ {
		if strings.Contains(s.plain[i], " "+name+" ") && !strings.Contains(s.plain[i], "·") {
			return i
		}
	}
	return -1
}

func (s *boardBDD) spritesDrawn() error {
	if err := s.want("((•))", "▟█████▙", "┌─────┐", "╒╤╤╤╤╤╕", "╭───╮", "[•_•]"); err != nil {
		return err
	}
	for _, n := range []string{"shed", "garage", "pi-gate", "gentle-ibex-14", "roger-1"} {
		if s.nameRow(n) < 0 {
			return fmt.Errorf("%q has no name under a sprite:\n%s", n, s.text())
		}
	}
	// The sprite stands right over its name: the machine's box is three rows above "garage".
	at := s.nameRow("garage")
	col := lipgloss.Width(s.plain[at][:strings.Index(s.plain[at], "garage")])
	box := s.plain[at-3]
	if i := strings.Index(box, "┌─────┐"); i < 0 || absI(lipgloss.Width(box[:i])+3-(col+3)) > 3 {
		return fmt.Errorf("the machine's sprite is not over its name:\n%s", s.text())
	}
	return s.wantNot("YOUR EDGE NETWORK")
}

func (s *boardBDD) wireDrawn() error {
	// Every wire row of the scene, however many bands the sprites take: one drop each.
	drops := 0
	for _, ln := range s.plain[s.headerRow()+1:] {
		if strings.Contains(ln, "═══") {
			drops += strings.Count(ln, "╤")
		}
	}
	if drops != 5 {
		return fmt.Errorf("the wire has %d drops for five devices:\n%s", drops, s.text())
	}
	return nil
}

func (s *boardBDD) tilesSayState() error {
	at := s.nameRow("garage")
	if !strings.Contains(s.plain[at+1], "● on air") || !strings.Contains(s.plain[at+2], "gemma-3-27b") || !strings.Contains(s.plain[at+1], "you are here") {
		return fmt.Errorf("the tiles read\n%s\n%s", s.plain[at+1], s.plain[at+2])
	}
	return nil
}

func (s *boardBDD) boardsOwnChrome() error {
	if !s.isBoard() || !strings.Contains(s.barRow(), "█") {
		return fmt.Errorf("the scene has no header or bar:\n%s", s.text())
	}
	return s.legendNamesStates()
}

func (s *boardBDD) darkSprite(name, drop string) error {
	at := s.nameRow(name)
	if at < 4 {
		return fmt.Errorf("%q is not on the scene:\n%s", name, s.text())
	}
	col := lipgloss.Width(s.plain[at][:strings.Index(s.plain[at], name)])
	cut := func(ln string) string {
		r := []rune(ln)
		return string(r[max(0, col-8):min(len(r), col+len(name)+8)])
	}
	if !strings.Contains(cut(s.plain[at-2]), "│     │") || !strings.Contains(cut(s.plain[at-4]), drop) {
		return fmt.Errorf("the dark sprite reads %q under the wire %q", cut(s.plain[at-2]), cut(s.plain[at-4]))
	}
	return nil
}

func (s *boardBDD) darkTile() error {
	at := s.nameRow("workshop")
	if !strings.Contains(s.plain[at+1], "○ dark 6d") {
		return fmt.Errorf("the dark tile reads %q", s.plain[at+1])
	}
	return nil
}

func (s *boardBDD) arrowMovesSprite() error {
	s.ord = s.order(10)
	if len(s.ord) != 5 || s.ord[0] != "shed" || s.ord[1] != "roger-1" {
		return fmt.Errorf("the sprites are in the order %v", s.ord)
	}
	s.pick(s.ord[0])
	s.key("→")
	if s.sel() != s.ord[1] || s.reversed() != 1 {
		return fmt.Errorf("→ selected %q, reversed %d", s.sel(), s.reversed())
	}
	return nil
}

func (s *boardBDD) clickSprite() error {
	at := s.nameRow("pi-gate")
	s.mouse(lipgloss.Width(s.plain[at][:strings.Index(s.plain[at], "pi-gate")])+1, at, tea.MouseButtonLeft)
	if s.sel() != "pi-gate" {
		return fmt.Errorf("the click selected %q", s.sel())
	}
	return nil
}

func (s *boardBDD) enterOpens() error {
	s.key("enter")
	if !s.m.edge.netDetail || s.sel() != "pi-gate" {
		return fmt.Errorf("enter did not open pi-gate's page")
	}
	return nil
}

func (s *boardBDD) classicDrawn(status string) error {
	if s.isBoard() || s.row("YOUR EDGE NETWORK") < 0 {
		return fmt.Errorf("the classic map is not drawn:\n%s", s.text())
	}
	return s.statusSays(status)
}

func (s *boardBDD) sceneAgain() error { return s.want("((•))", "[•_•]") }

func (s *boardBDD) noSprite() error {
	if err := s.wantNot("((•))", "┌─────┐"); err != nil {
		return err
	}
	if !s.isBoard() || cellCount(s.text()) < 20 {
		return fmt.Errorf("the devices are not chips or cells:\n%s", s.text())
	}
	return nil
}

func (s *boardBDD) factsDrawn(a, b string) error {
	at := s.row(a)
	if at < 0 || !strings.Contains(s.plain[at], "http://192.168.1.5:8791") {
		return fmt.Errorf("no %s row with the address:\n%s", a, s.text())
	}
	return s.want(b)
}

func (s *boardBDD) sceneASCII() error {
	if err := s.want("((*))", "[o_o]", "+-----+"); err != nil {
		return err
	}
	for _, ln := range s.plain[s.headerRow():] {
		if strings.Contains(ln, "WHAT YOU CAN DO") {
			break
		}
		for _, r := range ln {
			if r > 127 {
				return fmt.Errorf("the scene draws %q outside ASCII: %q", string(r), ln)
			}
		}
	}
	return nil
}

func (s *boardBDD) bigSprites() error {
	for _, art := range []string{"(( • ))", "▟███████▙", "┌─────────┐", "╒╤╤╤╤╤╤╤╕", "╭─────╮", "▕ • • ▏"} {
		if !strings.Contains(s.body(), art) {
			return fmt.Errorf("the large scene has no %q:\n%s", art, s.body())
		}
	}
	at := s.nameRow("garage")
	if at < 6 || !strings.Contains(s.plain[at-5], "┌─────────┐") || !strings.Contains(s.plain[at-6], "═══") {
		return fmt.Errorf("the large machine is not five rows over its name, under the wire:\n%s", s.text())
	}
	return nil
}

func (s *boardBDD) bigSceneWorks() error {
	if err := s.wireDrawn(); err != nil {
		return err
	}
	at := s.nameRow("garage")
	if !strings.Contains(s.plain[at+1], "● on air") || !strings.Contains(s.plain[at+2], "gemma-3-27b") {
		return fmt.Errorf("the large tile's words read\n%s\n%s", s.plain[at+1], s.plain[at+2])
	}
	s.pick("garage")
	s.render()
	if s.reversed() != 1 {
		return fmt.Errorf("the selection is not marked on the large scene")
	}
	return nil
}

// body is the board's own rows: the app's brand row above them has a "(( • ))" of its own.
func (s *boardBDD) body() string {
	at := s.headerRow()
	if at < 0 {
		return ""
	}
	return strings.Join(s.plain[at:], "\n")
}

func (s *boardBDD) zoomChips(right string) error {
	if err := s.headerRight(right); err != nil {
		return err
	}
	b := s.body()
	if strings.Contains(b, "((•))") || strings.Contains(b, "(( • ))") || strings.Contains(b, "┌─────┐") || cellCount(strings.Join(s.wallRows(), "")) != 5 {
		return fmt.Errorf("size S is not five cells and no sprite:\n%s", b)
	}
	return nil
}

func (s *boardBDD) zoomSmallSprites(right string) error {
	if err := s.headerRight(right); err != nil {
		return err
	}
	return s.smallSprites()
}

func (s *boardBDD) smallSprites() error {
	b := s.body()
	if !strings.Contains(b, "((•))") || !strings.Contains(b, "▟█████▙") || strings.Contains(b, "(( • ))") || strings.Contains(b, "┌─────────┐") {
		return fmt.Errorf("the sprites are not the three-row ones:\n%s", b)
	}
	return nil
}

func (s *boardBDD) zoomBigSprites(right string) error {
	if err := s.headerRight(right); err != nil {
		return err
	}
	return s.bigSprites()
}

// ---- 16. the scene moves -------------------------------------------------------

func (s *boardBDD) motionAllowed() error { quiet = false; return nil }

func (s *boardBDD) clockRunning() error {
	if !s.m.edgeSceneMoving() || !s.m.animating(false) {
		return fmt.Errorf("the scene is up and the clock is not running")
	}
	return nil
}

func (s *boardBDD) clockResting() error {
	if s.m.edgeSceneMoving() {
		return fmt.Errorf("the scene is moving where it must be still")
	}
	return nil
}

// frames renders the next n frames of the board's body.
func (s *boardBDD) frames(n int) []string {
	var out []string
	for i := 0; i < n; i++ {
		s.m.frame++
		s.render()
		out = append(out, s.body())
	}
	return out
}

func (s *boardBDD) mastAndSignalMove() error {
	fs := s.frames(14)
	rings, spots := map[string]bool{}, map[int]bool{}
	for _, f := range fs {
		for _, ring := range []string{"  ((•))  ", " ( (•) ) ", "(  (•)  )"} {
			if strings.Contains(f, ring) {
				rings[ring] = true
			}
		}
		for _, ln := range strings.Split(f, "\n") {
			if strings.Contains(ln, "═══") && strings.Contains(ln, "●") {
				spots[lipgloss.Width(ln[:strings.Index(ln, "●")])] = true
			}
		}
	}
	if len(rings) < 3 || len(spots) < 8 {
		return fmt.Errorf("the mast showed %d rings and the signal %d places in 14 frames", len(rings), len(spots))
	}
	return nil
}

func (s *boardBDD) wordsStill() error {
	rows := func() string {
		at := s.nameRow("garage")
		return strings.Join(s.plain[at:at+3], "\n")
	}
	a := rows()
	s.frames(9)
	if b := rows(); a != b {
		return fmt.Errorf("the words under the sprites moved:\n%s\n---\n%s", a, b)
	}
	return nil
}

func (s *boardBDD) sceneTroubleAndDark() error {
	quiet = false
	_ = s.sceneSmall()
	s.devs[2] = trouble(s.devs[2], "cpu 91°C over 85", 91, 85, time.Minute, edge.MetricCPUTemp)
	s.devs = append(s.devs, dev("workshop", "host", "dark"))
	return nil
}

// markOver reports in how many of the next frames mark stands in the art over name.
func (s *boardBDD) markOver(name, mark string) (with, without int) {
	for i := 0; i < 24; i++ {
		s.m.frame++
		s.render()
		at := s.nameRow(name)
		col := lipgloss.Width(s.plain[at][:strings.Index(s.plain[at], name)])
		r := []rune(s.plain[at-3])
		if strings.Contains(string(r[max(0, col-8):min(len(r), col+len(name)+8)]), mark) {
			with++
		} else {
			without++
		}
	}
	return with, without
}

func (s *boardBDD) alarmFlashes(mark string) error {
	if with, without := s.markOver("pi-gate", mark); with == 0 || without == 0 {
		return fmt.Errorf("%q over the board in trouble: %d frames with, %d without", mark, with, without)
	}
	return nil
}

func (s *boardBDD) darkSleeps(mark string) error {
	if with, without := s.markOver("workshop", mark); with == 0 || without == 0 {
		return fmt.Errorf("%q over the dark machine: %d frames with, %d without", mark, with, without)
	}
	return nil
}

func (s *boardBDD) twoFramesSame() error {
	a := s.body()
	s.m.frame += 7
	s.render()
	if s.body() != a {
		return fmt.Errorf("the scene moved under reduced motion")
	}
	return nil
}

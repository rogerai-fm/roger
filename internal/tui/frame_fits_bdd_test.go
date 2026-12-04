package tui

// The step definitions for features/edge/frame_fits.feature: the [3] EDGE frame is never taller
// than the terminal, whatever this machine has joined and however long a device's page is. Every
// scenario renders through the TUI's own View().

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/cucumber/godog"
	"github.com/muesli/termenv"

	"rogerai.fm/roger/v7/internal/bddrun"
	"rogerai.fm/roger/v7/internal/edge"
	"rogerai.fm/roger/v7/internal/ownerjoin"
	"rogerai.fm/roger/v7/internal/store"
)

type fitBDD struct {
	t       *testing.T
	f       *enrolledLook
	joined  int
	owned   int
	w, h    int
	m       model
	frame   []string
	tall    string // the name of the device whose page is tall
	before  string // a frame kept to compare with
	rows    int    // the body rows a step asks the Towers page to fit
	invites int    // how often the owner's Invite was asked
}

func (s *fitBDD) reset(t *testing.T) {
	*s = fitBDD{t: t, f: newEnrolledLook(t), w: 100, h: 30}
	lipgloss.SetColorProfile(termenv.Ascii)
}

// edgeOf rebuilds the fixture's Edge with n devices on it: "shed" and n-1 members.
func (f *enrolledLook) edgeOf(t *testing.T, n int) {
	t.Helper()
	f.fleet = edge.NewFleet(store.NewMem(), "acct-1")
	f.fleet.SetClock(func() time.Time { return f.now })
	f.ids = map[string]string{}
	for i := 2; i <= n; i++ {
		f.enroll(t, store.EdgeNode{ID: fmt.Sprintf("n_%048d", i), Name: fmt.Sprintf("unit-%04d", i), Kind: "host",
			Presence: "VERIFIED", LastSeen: f.now.Unix() - int64(i%50)})
	}
}

func (s *fitBDD) ownerHooks() *ownerjoin.Hooks {
	if s.joined == 0 && s.owned == 0 {
		return nil
	}
	var pins []ownerjoin.Pinned
	for i := 0; i < s.joined; i++ {
		pins = append(pins, ownerjoin.Pinned{Addr: fmt.Sprintf("127.0.0.1:%d", 45000+i), FP: fmt.Sprintf("%04x-2980-c3b3-487c", i)})
	}
	var own []ownerjoin.Tower
	for i := 0; i < s.owned; i++ {
		own = append(own, ownerjoin.Tower{Dir: fmt.Sprintf("/srv/t%d", i), Label: fmt.Sprintf("lab-%d", i),
			Addr: fmt.Sprintf("192.168.1.%d:8787", 20+i), FP: fmt.Sprintf("%04x-0000-1111-2222", i)})
	}
	return &ownerjoin.Hooks{
		Towers: func() []ownerjoin.Tower { return own },
		Pinned: func() []ownerjoin.Pinned { return pins },
		Invite: func(t ownerjoin.Tower) (ownerjoin.Invite, error) {
			s.invites++
			return ownerjoin.Invite{Dir: t.Dir, Tower: t.Label, ID: "inv1", Heading: "invite", Next: "run:", Line: "roger join x"}, nil
		},
	}
}

func (s *fitBDD) open(w, h int) {
	s.w, s.h = w, h
	s.f.owner = s.ownerHooks()
	s.m = s.f.model(s.t, w, h)
	s.render()
}

func (s *fitBDD) render() {
	s.frame = strings.Split(strings.TrimRight(lookFrame(s.m), "\n"), "\n")
}

func (s *fitBDD) key(k string) {
	msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
	switch k {
	case "↓", "down":
		msg = tea.KeyMsg{Type: tea.KeyDown}
	case "↑", "up":
		msg = tea.KeyMsg{Type: tea.KeyUp}
	case "→", "right":
		msg = tea.KeyMsg{Type: tea.KeyRight}
	case "←", "left":
		msg = tea.KeyMsg{Type: tea.KeyLeft}
	case "enter":
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		msg = tea.KeyMsg{Type: tea.KeyEsc}
	}
	tm, _ := s.m.Update(msg)
	s.m = tm.(model)
	s.render()
}

func (s *fitBDD) text() string { return strings.Join(s.frame, "\n") }

func (s *fitBDD) row(text string) int {
	for i, ln := range s.frame {
		if strings.Contains(ln, text) {
			return i
		}
	}
	return -1
}

func (s *fitBDD) towerRows() int {
	n := 0
	for _, ln := range s.frame {
		if strings.Contains(ln, "· pinned ") || strings.HasPrefix(strings.TrimSpace(ln), "Tower lab-") {
			n++
		}
	}
	return n
}

func (s *fitBDD) selected() string {
	it, _ := s.m.edgeSelectedNet()
	return it.name
}

// Givens

func (s *fitBDD) joinedTowers(n int) error { s.joined = n; return nil }
func (s *fitBDD) ownedTowers(n int) error  { s.owned = n; return nil }
func (s *fitBDD) edgeDevices(n int) error  { s.f.edgeOf(s.t, n); return nil }
func (s *fitBDD) noHeight() error          { s.h = 0; return nil }

// tallDevice enrolls a device whose page, drawn with no height, is exactly rows long.
func (s *fitBDD) tallDevice(rows int) error {
	for caps := 0; caps < 80; caps++ {
		f := newEnrolledLook(s.t)
		n := store.EdgeNode{ID: "n_" + strings.Repeat("7", 48), Name: "tall-unit", Kind: "host", Presence: "VERIFIED", LastSeen: f.now.Unix() - 3}
		for c := 0; c < caps; c++ {
			n.Transports = append(n.Transports, store.EdgeTransport{Kind: "lan", Addr: fmt.Sprintf("192.168.1.%d:8791", 10+c), Fingerprint: strings.Repeat("ab", 32)})
		}
		f.enroll(s.t, n)
		m := f.model(s.t, 100, 0)
		openPage(&m, "tall-unit")
		got := len(strings.Split(strings.TrimRight(m.edgeViewH(100, 0), "\n"), "\n"))
		if got == rows {
			s.f, s.tall = f, "tall-unit"
			return nil
		}
		if got > rows {
			return fmt.Errorf("no device page is exactly %d rows: %d caps gives %d", rows, caps, got)
		}
	}
	return fmt.Errorf("a page of %d rows could not be built", rows)
}

// openPage selects the named device and opens its page.
func openPage(m *model, name string) {
	for i, it := range m.edgeNetItems() {
		if it.name == name {
			m.edge.netSel, m.edge.netSelSet = i, true
		}
	}
	m.edge.netDetail = true
}

func (s *fitBDD) opensItAt(w, h int) error {
	s.w, s.h = w, h
	s.f.owner = s.ownerHooks()
	s.m = s.f.model(s.t, w, h)
	openPage(&s.m, s.tall)
	s.render()
	return nil
}

func (s *fitBDD) tallPageOpen() error {
	if err := s.tallDevice(40); err != nil {
		return err
	}
	return s.opensItAt(100, 30)
}

func (s *fitBDD) scrolledBy(n int) error {
	if err := s.tallPageOpen(); err != nil {
		return err
	}
	for i := 0; i < n; i++ {
		s.key("↓")
	}
	if s.row("tall-unit") < 0 || s.row("STATUS") >= 0 {
		return fmt.Errorf("after %d ↓ the page did not scroll:\n%s", n, s.text())
	}
	return nil
}

// Whens

func (s *fitBDD) rendersAt(w, h int) error { s.open(w, h); return nil }
func (s *fitBDD) renders() error           { s.open(s.w, s.h); return nil }
func (s *fitBDD) presses(k string) error {
	if s.m.width == 0 {
		s.open(s.w, s.h)
	}
	s.key(k)
	return nil
}

func (s *fitBDD) downToTheEnd() error {
	for i := 0; i < 200 && s.row("esc back to the map · ←→ move to another node") < 0; i++ {
		s.key("↓")
	}
	if s.row("esc back to the map · ←→ move to another node") < 0 {
		return fmt.Errorf("↓ never reached the page's last row:\n%s", s.text())
	}
	return nil
}

// Thens

func (s *fitBDD) followedByRows(n int) error {
	at := s.row("TOWERS YOU JOINED")
	if at < 0 {
		return fmt.Errorf("no TOWERS YOU JOINED heading:\n%s", s.text())
	}
	if got := s.towerRows(); got != n {
		return fmt.Errorf("%d Tower rows, want %d:\n%s", got, n, s.text())
	}
	return nil
}

func (s *fitBDD) noFoldLine() error {
	if s.row("lists them") >= 0 {
		return fmt.Errorf("a fold line is drawn:\n%s", s.text())
	}
	return nil
}

func (s *fitBDD) blockIsOneRow(want string) error {
	want = strings.ReplaceAll(want, "<n>", fmt.Sprint(s.joined))
	n := 0
	for _, ln := range s.frame {
		if strings.TrimSpace(ln) == want {
			n++
		}
	}
	if n != 1 {
		return fmt.Errorf("want exactly one row %q, got %d:\n%s", want, n, s.text())
	}
	return nil
}

func (s *fitBDD) noTowerRow() error {
	if got := s.towerRows(); got != 0 {
		return fmt.Errorf("%d Tower rows are drawn:\n%s", got, s.text())
	}
	return nil
}

func (s *fitBDD) towersPage() error {
	if s.row("YOUR EDGE NETWORK") >= 0 || s.towerRows() == 0 {
		return fmt.Errorf("the Towers page did not replace the Edge body:\n%s", s.text())
	}
	return nil
}

func (s *fitBDD) towersWindow() error {
	if len(s.frame) > s.h {
		return fmt.Errorf("the frame is %d rows at %d", len(s.frame), s.h)
	}
	n := s.towerRows()
	want := fmt.Sprintf("showing 1-%d of 268 Towers · ↑↓ moves through them", n)
	if s.row(want) < 0 {
		return fmt.Errorf("no row %q:\n%s", want, s.text())
	}
	return nil
}

func (s *fitBDD) towersScroll() error {
	n := s.towerRows()
	for i := 0; i < n; i++ {
		s.key("↓")
	}
	want := fmt.Sprintf("showing 2-%d of 268 Towers", n+1)
	if s.row(want) < 0 {
		return fmt.Errorf("after %d ↓ no row %q:\n%s", n, want, s.text())
	}
	return nil
}

func (s *fitBDD) escReturns() error {
	sel := s.selected()
	s.key("esc")
	if s.row("YOUR EDGE NETWORK") < 0 || s.towerRows() != 0 {
		return fmt.Errorf("esc did not return to the Edge view:\n%s", s.text())
	}
	if s.m.mode != modeEdge || s.selected() != sel {
		return fmt.Errorf("the selection moved from %q to %q", sel, s.selected())
	}
	return nil
}

func (s *fitBDD) atMostRows(n int) error {
	if len(s.frame) > n {
		return fmt.Errorf("the frame is %d rows, want at most %d:\n%s", len(s.frame), n, s.text())
	}
	return nil
}

func (s *fitBDD) atMostTerminal() error { return s.atMostRows(s.h) }

func (s *fitBDD) chromeOnScreen() error {
	if s.row("[3] EDGE") < 0 || s.row("R O G E R") < 0 {
		return fmt.Errorf("the preset bar or the brand row is off screen:\n%s", s.text())
	}
	return nil
}

func (s *fitBDD) titleOnScreen(text string) error {
	if s.row(text) < 0 {
		return fmt.Errorf("%q is off screen:\n%s", text, s.text())
	}
	return nil
}

func (s *fitBDD) selectedOnScreen() error {
	// The device's own row or readout, not the title that happens to carry this machine's name.
	for _, ln := range s.frame {
		if strings.Contains(ln, s.selected()) && !strings.Contains(ln, "YOUR EDGE ·") && !strings.Contains(ln, "R O G E R") {
			return nil
		}
	}
	return fmt.Errorf("the selected device %q is off screen:\n%s", s.selected(), s.text())
}

func (s *fitBDD) renameOpen() error {
	s.open(100, 30)
	for i, it := range s.m.edgeNetItems() {
		if it.name == "garage" {
			s.m.edge.netSel, s.m.edge.netSelSet = i, true
		}
	}
	s.key("n")
	if !s.m.edge.renaming {
		return fmt.Errorf("the rename prompt did not open")
	}
	return nil
}

func (s *fitBDD) typesT() error { s.key("T"); return nil }

// typesI presses I and runs the command it returns, as the runtime would.
func (s *fitBDD) typesI() error {
	tm, cmd := s.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("I")})
	s.m = tm.(model)
	lookMsgs(cmd) // run what the key returned, the way the runtime would
	s.render()
	return nil
}

func (s *fitBDD) invitesAsked(want int) func() error {
	return func() error {
		if s.invites != want {
			return fmt.Errorf("the invite was asked for %d times, want %d", s.invites, want)
		}
		return nil
	}
}

func (s *fitBDD) nameEndsIn(end string) error {
	if !strings.HasSuffix(s.m.edge.renameBuf, end) {
		return fmt.Errorf("the name being typed is %q", s.m.edge.renameBuf)
	}
	return nil
}

func (s *fitBDD) towersPageClosed() error {
	if s.m.own.list {
		return fmt.Errorf("T opened the Towers page over the prompt")
	}
	return nil
}

// pageLines draws the Towers page in a body of rows rows, turning a panic into an error.
func (s *fitBDD) pageLines(rows int) (lines []string, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("the Towers page failed: %v", r)
		}
	}()
	return s.m.ownerListLines(s.w, rows), nil
}

func (s *fitBDD) pageInBody(rows int) error {
	s.open(100, 30)
	s.key("T")
	if !s.m.own.list {
		return fmt.Errorf("T did not open the Towers page")
	}
	s.rows = rows
	return nil
}

func (s *fitBDD) pageAtMost(rows int) error {
	lines, err := s.pageLines(rows)
	if err != nil {
		return err
	}
	if len(lines) > rows || len(lines) == 0 {
		return fmt.Errorf("the page is %d rows in a body of %d", len(lines), rows)
	}
	return nil
}

func (s *fitBDD) towersGone() error {
	s.f.owner.Pinned = func() []ownerjoin.Pinned { return nil }
	tm, _ := s.m.Update(ownerPolledMsg{})
	s.m = tm.(model)
	return nil
}

func (s *fitBDD) pageHeadingOnly() error {
	for _, rows := range []int{1, 2, 10} {
		lines, err := s.pageLines(rows)
		if err != nil {
			return err
		}
		if len(lines) == 0 || !strings.Contains(stripANSI(lines[0]), "TOWERS") || strings.Contains(stripANSI(strings.Join(lines, "\n")), "· pinned ") {
			return fmt.Errorf("in %d rows the page reads %q", rows, lines)
		}
	}
	s.render()
	return nil
}

func (s *fitBDD) noWideLine() error {
	for _, ln := range s.frame {
		if lipgloss.Width(ln) > s.w {
			return fmt.Errorf("a line is %d wide at %d columns: %q", lipgloss.Width(ln), s.w, ln)
		}
	}
	return nil
}

func (s *fitBDD) foldedAllTheSame() error {
	if s.row("TOWERS YOU JOINED  268 Towers · T lists them") < 0 || s.towerRows() != 0 {
		return fmt.Errorf("the Towers block is not folded:\n%s", s.text())
	}
	return nil
}

func (s *fitBDD) edgeInFull() error {
	for _, want := range []string{"YOUR EDGE", "shed", "garage", "gentle-ibex-14", "deskside"} {
		if s.row(want) < 0 {
			return fmt.Errorf("the Edge view is missing %q:\n%s", want, s.text())
		}
	}
	return nil
}

func (s *fitBDD) nameRowStays() error {
	if s.row("tall-unit") < 0 {
		return fmt.Errorf("the device's name row is off screen:\n%s", s.text())
	}
	return nil
}

// lastBodyRow is the last row of the page: the one above the rule that opens the footer.
func (s *fitBDD) lastBodyRow() string {
	for i := len(s.frame) - 1; i > 0; i-- {
		if strings.HasPrefix(strings.TrimSpace(s.frame[i]), "───") || strings.HasPrefix(strings.TrimSpace(s.frame[i]), "---") {
			for j := i - 1; j >= 0; j-- {
				if strings.TrimSpace(s.frame[j]) != "" {
					return strings.TrimSpace(s.frame[j])
				}
			}
		}
	}
	return ""
}

func (s *fitBDD) lastRowReads(want string) error {
	if got := s.lastBodyRow(); got != want {
		return fmt.Errorf("the last body row reads %q, want %q:\n%s", got, want, s.text())
	}
	return nil
}

func (s *fitBDD) furtherDownNothing() error {
	before := s.text()
	s.key("↓")
	if s.text() != before {
		return fmt.Errorf("a further ↓ changed the frame")
	}
	return nil
}

func (s *fitBDD) asToday() error {
	want := strings.Split(strings.TrimRight(s.m.edgeViewH(s.w, 0), "\n"), "\n")
	at := s.row(strings.TrimSpace(want[0]))
	if at < 0 || at+len(want) > len(s.frame) {
		return fmt.Errorf("the page is not drawn whole:\n%s", s.text())
	}
	for i, ln := range want {
		if strings.TrimRight(s.frame[at+i], " ") != strings.TrimRight(ln, " ") {
			return fmt.Errorf("row %d reads %q, want %q", i, s.frame[at+i], ln)
		}
	}
	if s.row("more below") >= 0 {
		return fmt.Errorf("a page that fits says more below")
	}
	return nil
}

func (s *fitBDD) arrowsMoveDevices() error {
	a := s.selected()
	s.key("←")
	b := s.selected()
	s.key("→")
	if a == b || s.selected() != a || !s.m.edge.netDetail {
		return fmt.Errorf("← and → did not move between devices: %q, %q, %q", a, b, s.selected())
	}
	return nil
}

func (s *fitBDD) nextFromNameRow() error {
	it, _ := s.m.edgeSelectedNet()
	if it.name == "tall-unit" || !s.m.edge.netDetail {
		return fmt.Errorf("→ did not move to another device")
	}
	if s.row(it.name) < 0 || s.row("more below") >= 0 && s.row("STATUS") < 0 {
		return fmt.Errorf("the next page is not drawn from its top:\n%s", s.text())
	}
	return nil
}

func TestFrameFitsFeature(t *testing.T) {
	st := &fitBDD{}
	suite := godog.TestSuite{
		Name: "frame-fits",
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
				st.reset(t)
				return ctx, nil
			})
			sc.Step(`^the TUI is on \[3\] EDGE with a measured terminal size$`, func() error { return nil })
			sc.Step(`^this machine has joined (\d+) Towers$`, st.joinedTowers)
			sc.Step(`^this machine owns (\d+) Towers$`, st.ownedTowers)
			sc.Step(`^an Edge of (\d+) devices$`, st.edgeDevices)
			sc.Step(`^the terminal height is not known$`, st.noHeight)
			sc.Step(`^a device whose page needs (\d+) rows$`, st.tallDevice)
			sc.Step(`^a device page taller than the body is open$`, st.tallPageOpen)
			sc.Step(`^a device page scrolled down by (\d+) rows$`, st.scrolledBy)
			sc.Step(`^the rename prompt is open on a device$`, st.renameOpen)
			sc.Step(`^the owner types T$`, st.typesT)
			sc.Step(`^the owner types I$`, st.typesI)
			sc.Step(`^no invite was asked for$`, st.invitesAsked(0))
			sc.Step(`^an invite was asked for$`, st.invitesAsked(1))
			sc.Step(`^the name being typed ends in "([^"]*)"$`, st.nameEndsIn)
			sc.Step(`^the Towers page is not open$`, st.towersPageClosed)
			sc.Step(`^the Towers page is drawn in a body of (\d+) rows$`, st.pageInBody)
			sc.Step(`^it is at most (\d+) rows and does not fail$`, st.pageAtMost)
			sc.Step(`^the Towers are gone on the next read$`, st.towersGone)
			sc.Step(`^the page draws its heading and no Tower, and does not fail$`, st.pageHeadingOnly)

			sc.Step(`^\[3\] EDGE renders at (\d+)x(\d+)$`, st.rendersAt)
			sc.Step(`^\[3\] EDGE renders$`, st.renders)
			sc.Step(`^the owner presses (T|→)$`, st.presses)
			sc.Step(`^the owner opens it at (\d+)x(\d+)$`, st.opensItAt)
			sc.Step(`^the owner presses ↓ until the last fact row is on screen$`, st.downToTheEnd)

			sc.Step(`^"TOWERS YOU JOINED" is followed by (\d+) Tower rows$`, st.followedByRows)
			sc.Step(`^no fold line is drawn$`, st.noFoldLine)
			sc.Step(`^the block is exactly one row: "([^"]*)"$`, st.blockIsOneRow)
			sc.Step(`^no Tower row is drawn on the Edge screen$`, st.noTowerRow)
			sc.Step(`^the Towers page replaces the Edge body$`, st.towersPage)
			sc.Step(`^it draws at most as many Tower rows as the body has, and a row "showing 1-N of 268 Towers · ↑↓ moves through them"$`, st.towersWindow)
			sc.Step(`^↓ past the last drawn row scrolls the window by one$`, st.towersScroll)
			sc.Step(`^esc returns to the Edge view with the same device selected$`, st.escReturns)
			sc.Step(`^the frame is at most (\d+) rows$`, st.atMostRows)
			sc.Step(`^the frame is at most the terminal's rows$`, st.atMostTerminal)
			sc.Step(`^the preset bar and the brand row are on screen$`, st.chromeOnScreen)
			sc.Step(`^the Edge title row "([^"]*)" is on screen$`, st.titleOnScreen)
			sc.Step(`^the selected device is on screen$`, st.selectedOnScreen)
			sc.Step(`^no line is wider than the terminal's columns$`, st.noWideLine)
			sc.Step(`^the Towers block is folded all the same$`, st.foldedAllTheSame)
			sc.Step(`^the Edge view is drawn in full$`, st.edgeInFull)
			sc.Step(`^the device's name row stays on screen$`, st.nameRowStays)
			sc.Step(`^the last body row reads "([^"]*)"$`, st.lastRowReads)
			sc.Step(`^a further ↓ changes nothing$`, st.furtherDownNothing)
			sc.Step(`^the page is drawn exactly as it is today$`, st.asToday)
			sc.Step(`^← and → still move to another device$`, st.arrowsMoveDevices)
			sc.Step(`^the next device's page is drawn from its name row$`, st.nextFromNameRow)
		},
		Options: &godog.Options{
			Format: "pretty", TestingT: t, Strict: true,
			Paths: []string{"../../features/edge/frame_fits.feature"},
		},
	}
	if bddrun.Run(suite) != 0 {
		t.Fatal("the frame-fits scenarios failed")
	}
}

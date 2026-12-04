package webui

// edge_board.go is the console's side of THE BOARD (features/edge/console_board.feature): a large
// Edge is drawn in the browser as the terminal's [3] EDGE draws it. Every rule is
// internal/edgeboard's: which devices a filter matches, the order, the groups, the counts, the
// tint steps. This file reads the Edge, asks those rules, and words the answer. The browser's
// script (assets/console-edge-board.js) only lays it out.

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"rogerai.fm/roger/v7/internal/edge"
	"rogerai.fm/roger/v7/internal/edgeboard"
	"rogerai.fm/roger/v7/internal/edgescene"
	"rogerai.fm/roger/v7/internal/store"
)

// edgeBoardDev is one device on the board.
type edgeBoardDev struct {
	ID      string `json:"id,omitempty"` // empty: it cannot be selected (a roger on this machine)
	Name    string `json:"name"`
	State   string `json:"state"`             // the state's name (edgescene.Names)
	Cell    string `json:"cell"`              // the state's shape
	Form    string `json:"form"`              // cell, chip or card (edgeboard.Form)
	Tint    int    `json:"tint"`              // the ramp's step, or edgeboard.TintOwn / TintNone
	Word    string `json:"word"`              // "● on air", "○ dark 23d"
	Does    string `json:"does"`              // what it serves, or what it is
	Why     string `json:"why,omitempty"`     // why it needs the owner
	Reading string `json:"reading,omitempty"` // its load and temperature
}

// edgeBoardGroup is one group, with its heading.
type edgeBoardGroup struct {
	Word    string         `json:"word"`            // "" for one wall with no heading
	State   string         `json:"state,omitempty"` // the state a status group is of
	Cell    string         `json:"cell,omitempty"`
	Count   int            `json:"count"`
	Devices []edgeBoardDev `json:"devices"`
}

// edgeBoardCount is one state's count in the header.
type edgeBoardCount struct {
	State string `json:"state"`
	Cell  string `json:"cell"`
	Word  string `json:"word"`
	N     int    `json:"n"`
	Bar   bool   `json:"bar"` // it has a segment of the bar: every state but the nearby, who are not on the Edge
}

// edgeBoardNumbers is the numbers-only view: the terminal's three figures, in words.
type edgeBoardNumbers struct {
	Share   string `json:"share"`
	Models  string `json:"models"`
	Loudest string `json:"loudest"`
	More    string `json:"more,omitempty"`
	// The terminal's size L row (features/edge/console_parity.feature): each is "" when there
	// is nothing to say.
	Load    string `json:"load,omitempty"`
	Hottest string `json:"hottest,omitempty"`
	Nearby  string `json:"nearby,omitempty"`
}

// edgeBoardJSON is the arranged board and every choice on offer.
type edgeBoardJSON struct {
	Size      string   `json:"size"`
	SavedSize string   `json:"saved_size"` // the terminal's saved size, "" when the owner chose none
	SizeWords string   `json:"size_words"`
	Sort      string   `json:"sort"`
	Group     string   `json:"group"`
	Tint      string   `json:"tint"`
	Filter    string   `json:"filter"`
	Sizes     []string `json:"sizes"`
	Sorts     []string `json:"sorts"`
	Groupings []string `json:"groupings"`
	Tints     []string `json:"tints"`
	MaxFilter int      `json:"max_filter"`
	TintSteps int      `json:"tint_steps"`

	Total      int               `json:"total"` // devices on the Edge, whatever the filter
	TotalWords string            `json:"total_words"`
	Shown      int               `json:"shown"`
	ShownWords string            `json:"shown_words,omitempty"` // "12 of 257" under a filter
	Counts     []edgeBoardCount  `json:"counts"`
	Groups     []edgeBoardGroup  `json:"groups"`
	Empty      string            `json:"empty,omitempty"` // what the board says when nothing matches
	Numbers    edgeBoardNumbers  `json:"numbers"`
	Legend     []edgeSceneLegend `json:"legend"`
}

// edgeBoardAsk is what a request asks for, checked.
type edgeBoardAsk struct {
	size string // "" when the request named none
	auto bool   // the console picked the size from the page's width
	opts edgeboard.Options
	tint edgeboard.Tint
}

// edgeBoardAskOf checks a request's choices against the lists. Nothing is read before this passes.
func edgeBoardAskOf(r *http.Request) (edgeBoardAsk, error) {
	q := r.URL.Query()
	var a edgeBoardAsk
	var err error
	if a.size = q.Get("size"); a.size != "" {
		if err = edgeboard.CheckSize(a.size); err != nil {
			return a, err
		}
	}
	switch q.Get("auto") {
	case "":
	case "1":
		a.auto = true
	default:
		return a, edgeboard.ErrAuto
	}
	if a.opts.Sort, err = edgeboard.ParseSort(q.Get("sort")); err != nil {
		return a, err
	}
	if a.opts.Group, err = edgeboard.ParseGroup(q.Get("group")); err != nil {
		return a, err
	}
	if a.tint, err = edgeboard.ParseTint(q.Get("tint")); err != nil {
		return a, err
	}
	a.opts.Filter = q.Get("filter")
	return a, edgeboard.CheckFilter(a.opts.Filter)
}

func (s *Server) handleEdgeBoard(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	ask, err := edgeBoardAskOf(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	h := s.opts.Edge
	if h.Fleet == nil {
		http.Error(w, "this build has no fleet wired to the Edge tab", http.StatusNotImplemented)
		return
	}
	list, err := h.Fleet.List()
	if err != nil {
		// An Edge that could not be READ is not an empty Edge: the board says so.
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, s.edgeBoardOf(list, s.edgeNow(), ask, s.edgeBoardSaved()))
}

// edgeBoardSaved is the size the owner saved, or "" for auto. A value that is not a size is auto.
func (s *Server) edgeBoardSaved() string {
	if h := s.opts.Edge; h.BoardSize != nil {
		if saved := h.BoardSize(); edgeboard.CheckSize(saved) == nil {
			return saved
		}
	}
	return ""
}

// edgeBoardOf arranges the Edge as the board.
func (s *Server) edgeBoardOf(list []store.EdgeNode, now time.Time, ask edgeBoardAsk, saved string) edgeBoardJSON {
	scene, devs := s.edgeDevices(list, now)
	size := ask.size
	if size == "" {
		if size = saved; size == "" {
			size = "m"
		}
	}
	ask.opts.Large = size == "l"
	b := edgeBoardJSON{Size: size, SavedSize: saved, SizeWords: "size " + strings.ToUpper(size),
		Sort: edgeboard.SortWords[ask.opts.Sort], Group: edgeboard.GroupWords[ask.opts.Group], Tint: edgeboard.TintWords[ask.tint],
		Filter: ask.opts.Filter, Sizes: edgeboard.Sizes, Sorts: edgeboard.SortWords[:], Groupings: edgeboard.GroupWords[:],
		Tints: edgeboard.TintWords[:], MaxFilter: edgeboard.MaxFilter, TintSteps: edgeboard.Steps,
		Total: edgeboard.Devices(devs), Counts: []edgeBoardCount{}, Groups: []edgeBoardGroup{}, Legend: scene.Legend}
	if ask.auto {
		b.SizeWords += " · auto"
	}
	b.TotalWords = strconv.Itoa(b.Total) + " devices"
	if b.Total == 1 {
		b.TotalWords = "1 device"
	}
	counts := edgeboard.Counts(devs)
	for _, st := range edgeboard.HeaderOrder {
		if counts[st] > 0 {
			b.Counts = append(b.Counts, edgeBoardCount{State: edgescene.Names[st], Cell: st.Cell(false, false), Word: edgescene.Words[st], N: counts[st], Bar: st != edgescene.Near})
		}
	}

	order := edgeboard.Arrange(devs, ask.opts)
	loadMax := edgeboard.LoadMax(devs)
	var shown []edgeboard.Device
	for _, run := range edgeboard.Runs(devs, order, ask.opts, size) {
		g := edgeBoardGroup{Word: run.Word, Count: len(run.Items), Devices: make([]edgeBoardDev, 0, len(run.Items))}
		if first := devs[run.Items[0]]; ask.opts.Group == edgeboard.GroupStatus && run.Word != "" && !first.Roger {
			g.State, g.Cell = edgescene.Names[first.State], first.State.Cell(false, false)
		}
		for _, at := range run.Items {
			d, sd := devs[at], scene.Devices[at]
			shown = append(shown, d)
			g.Devices = append(g.Devices, edgeBoardDev{ID: d.ID, Name: d.Name, State: sd.State, Cell: d.State.Cell(false, false),
				Form: edgeboard.Form(d, size), Tint: edgeboard.TintStep(d, ask.tint, loadMax), Word: sd.Word, Does: sd.Does,
				Why: edgeboard.Why(d, now), Reading: edgeboard.Reading(d)})
		}
		b.Groups = append(b.Groups, g)
	}
	b.Shown = edgeboard.Devices(shown)
	if ask.opts.Filter != "" {
		b.ShownWords = strconv.Itoa(b.Shown) + " of " + strconv.Itoa(b.Total)
		// The nearby are drawn but are not on the Edge, so they are said apart from its count.
		if near := edgeboard.Counts(shown)[edgescene.Near]; near > 0 {
			b.ShownWords += " · " + strconv.Itoa(near) + " nearby"
		}
		if len(order) == 0 {
			// The filter itself is never put into a sentence: the box above still shows it.
			b.Empty = "nothing matches · " + b.TotalWords + " are on your Edge · clear the filter to see them"
			if b.Total == 1 {
				b.Empty = "nothing matches · 1 device is on your Edge · clear the filter to see it"
			}
		}
	}

	n := edgeboard.NumbersOf(devs)
	b.Numbers = edgeBoardNumbers{Share: strconv.Itoa(n.Share) + "% on air", Models: strconv.Itoa(n.Models) + " models on air", Loudest: "all quiet"}
	if n.Models == 1 {
		b.Numbers.Models = "1 model on air"
	}
	if at, more := edgeboard.Loudest(devs); at >= 0 {
		d := devs[at]
		b.Numbers.Loudest = d.State.Cell(false, false) + " " + d.Name + " " + d.Call.When
		if d.Call.Since > 0 {
			b.Numbers.Loudest += " · " + edge.Age(d.Call.Since)
		}
		if more > 0 {
			b.Numbers.More = "and " + strconv.Itoa(more) + " more"
		}
	}
	if n.HasLoad {
		b.Numbers.Load = "load " + strconv.FormatFloat(n.Load, 'f', 2, 64)
	}
	if at := edgeboard.Hottest(devs); at >= 0 {
		b.Numbers.Hottest = "hottest " + devs[at].Name + " " + edge.FormatValue(edge.MetricCPUTemp, *devs[at].Temp)
	}
	if near := counts[edgescene.Near]; near > 0 {
		b.Numbers.Nearby = strconv.Itoa(near) + " nearby waiting"
	}
	return b
}

// handleEdgeBoardSize saves the size the owner picked: the SAME setting the terminal's z saves
// (decision D2), so one Edge has one choice. "auto" clears it. A write, so POST-only behind the
// token (s.action).
func (s *Server) handleEdgeBoardSize(w http.ResponseWriter, r *http.Request) {
	h := s.opts.Edge
	if h.SaveBoardSize == nil {
		http.Error(w, "this build cannot save the board's size from the console", http.StatusNotImplemented)
		return
	}
	var req struct {
		Size string `json:"size"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxSettingBody)
	if !decode(r, &req) {
		http.Error(w, "the size is one of s, m, l or auto", http.StatusBadRequest)
		return
	}
	if req.Size != "auto" && edgeboard.CheckSize(req.Size) != nil {
		http.Error(w, "the size is one of s, m, l or auto", http.StatusBadRequest)
		return
	}
	if err := h.SaveBoardSize(req.Size); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]string{"saved_size": strings.TrimPrefix(req.Size, "auto")})
}

package webui

// edge_scene.go is the console's side of THE SCENE (features/edge/board.feature section 17): the
// EDGE tab draws the same devices, in the same states, wearing the same sprites as the terminal's
// [3] EDGE. Nothing about a state or a sprite is decided here or in the browser: it all comes from
// internal/edgescene, so the two surfaces cannot drift, and the console's script only lays out
// what this sends.

import (
	"sort"
	"strconv"
	"time"

	"rogerai.fm/roger/v7/internal/edge"
	"rogerai.fm/roger/v7/internal/edgeboard"
	"rogerai.fm/roger/v7/internal/edgescene"
	"rogerai.fm/roger/v7/internal/store"
)

// edgeSceneDev is one device on the scene.
type edgeSceneDev struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`                // the sprite kind (edgescene.Kinds)
	State    string   `json:"state"`               // the state's name (edgescene.Names)
	Word     string   `json:"word"`                // its shape and what it says: "● on air", "▲ 91.0°C", "○ dark 23d"
	Does     string   `json:"does"`                // what it serves, or what it is
	Art      []string `json:"art"`                 // the sprite, three rows
	Big      []string `json:"big"`                 // the large sprite, five rows
	Rings    []string `json:"rings,omitempty"`     // the mast's first row as it rings, small
	BigRings []string `json:"big_rings,omitempty"` // and large
	Hub      bool     `json:"hub,omitempty"`
	Roger    bool     `json:"roger,omitempty"`
	Wire     string   `json:"wire"` // "solid" when it is heard, "broken" when it is not
	// board is the same device as the board's rules see it (internal/edgeboard). Not sent.
	board edgeboard.Device
}

// edgeSceneLegend is one state in the legend.
type edgeSceneLegend struct {
	State string `json:"state"`
	Cell  string `json:"cell"`
	Word  string `json:"word"`
}

// edgeSceneJSON is the scene: the devices in drawing order, the counts, and the legend.
type edgeSceneJSON struct {
	Devices []edgeSceneDev    `json:"devices"`
	Total   int               `json:"total"`  // devices on the Edge: not the nearby ones, not the rogers here
	Counts  map[string]int    `json:"counts"` // by state name, the same devices
	Legend  []edgeSceneLegend `json:"legend"`
	// Large says the Edge is drawn as the board, by the terminal's own rule (edgeboard.Large).
	// The sprites are not sent then: the console asks GET /api/edge/board for the board.
	Large bool `json:"large,omitempty"`
	// SavedSize is the board size the owner saved, the terminal's setting ("" for auto).
	SavedSize string `json:"saved_size,omitempty"`
	// Sizes are the board sizes on offer, smallest first, so the page holds none of its own.
	Sizes []string `json:"sizes,omitempty"`
}

// edgeSceneOf is the scene the Edge tab is sent. A large Edge is the board, so it carries the
// counts and the legend and no sprites (features/edge/console_board.feature section 1).
func (s *Server) edgeSceneOf(list []store.EdgeNode, now time.Time) edgeSceneJSON {
	scene, _ := s.edgeDevices(list, now)
	if scene.Large {
		scene.Devices = []edgeSceneDev{}
		scene.SavedSize = s.edgeBoardSaved()
		scene.Sizes = edgeboard.Sizes
	}
	return scene
}

// edgeDevices builds the scene from what the host knows, the way the terminal builds its own, and
// the same devices as the board's rules take them, in the same order.
func (s *Server) edgeDevices(list []store.EdgeNode, now time.Time) (edgeSceneJSON, []edgeboard.Device) {
	h := s.opts.Edge
	out := edgeSceneJSON{Devices: []edgeSceneDev{}, Counts: map[string]int{}}
	for st := edgescene.State(0); st < edgescene.Count; st++ {
		out.Legend = append(out.Legend, edgeSceneLegend{State: edgescene.Names[st], Cell: st.Cell(false, false), Word: edgescene.Words[st]})
	}
	calls := map[string][]edge.TroubleCall{}
	if h.Floor != nil {
		standing := append([]edge.TroubleCall(nil), h.Floor(now).Calls...)
		edge.SortCalls(standing)
		for _, c := range standing {
			calls[c.NodeID] = append(calls[c.NodeID], c)
		}
	} else if h.Alerts != nil {
		for id, words := range h.Alerts() {
			for _, w := range words {
				calls[id] = append(calls[id], edge.TroubleCall{NodeID: id, When: w})
			}
		}
	}
	var cands []store.EdgeNode
	if h.Candidates != nil {
		cands = h.Candidates()
	}
	names := edge.UnitNames(append(append([]store.EdgeNode(nil), list...), cands...))
	// A large Edge is drawn as the board, which has no sprites: none is built for it.
	members := len(list)
	for _, n := range list {
		if h.Self != "" && n.Name == h.Self {
			members--
			break
		}
	}
	out.Large = edgeboard.Large(members, len(cands))
	dev := func(id, name, kindWord string, hub, roger, agent bool, in edgescene.In, insts []store.EdgeInstance) edgeSceneDev {
		var bands []string
		for _, i := range insts {
			bands = append(bands, i.Bands...)
		}
		st := edgescene.Classify(in)
		kind := edgescene.Kind(hub, roger, agent, kindWord)
		d := edgeSceneDev{ID: id, Name: name, Kind: kind, State: edgescene.Names[st], Hub: hub, Roger: roger, Wire: "solid"}
		if !out.Large {
			d.Art, d.Big = edgescene.Sprite(kind, st, edgescene.Opts{}), edgescene.Sprite(kind, st, edgescene.Opts{Big: true})
		}
		if st == edgescene.Dark || st == edgescene.NewDark || st == edgescene.Near {
			d.Wire = "broken"
		}
		if hub && !out.Large {
			for f := 0; f < 3; f++ {
				d.Rings = append(d.Rings, edgescene.Sprite(kind, st, edgescene.Opts{Frame: f * edgescene.Beat})[0])
				d.BigRings = append(d.BigRings, edgescene.Sprite(kind, st, edgescene.Opts{Big: true, Frame: f * edgescene.Beat})[0])
			}
		}
		d.Word = st.Cell(false, false) + " " + edgescene.Words[st]
		switch {
		case hub:
			d.Word = st.Cell(false, false) + " you are here"
		case st == edgescene.Trouble && in.Calls[0].Metric != "":
			d.Word = st.Cell(false, false) + " " + edge.FormatValue(in.Calls[0].Metric, in.Calls[0].Value)
		case st == edgescene.Trouble:
			d.Word = st.Cell(false, false) + " " + in.Calls[0].When
		case (st == edgescene.Dark || st == edgescene.NewDark) && in.Node != nil && in.Node.LastSeen > 0:
			d.Word += " " + edge.Age(now.Sub(time.Unix(in.Node.LastSeen, 0)))
		}
		d.board = edgeboard.Device{ID: id, Name: name, Kind: kindWord, State: st, Hub: hub, Roger: roger}
		if roger {
			d.board.Kind = "roger"
		}
		// The model and the reading are taken as the terminal takes them (edgeboard.Served, Newest).
		d.board.Model = edgeboard.Served(insts)
		// A reading from before it went dark is not a reading.
		if r := edgeboard.Newest(insts); r != nil && st != edgescene.Dark && st != edgescene.NewDark {
			d.board.Temp, d.board.Load = r.CPUTempC, r.CPULoad1
		}
		if len(in.Calls) > 0 {
			d.board.Call = &in.Calls[0]
		}
		if in.Node != nil {
			d.board.Tags, d.board.Seen = in.Node.Tags, in.Node.LastSeen
		}
		d.Does = kindWord
		switch n := len(bands); {
		case n > 1:
			d.Does = strconv.Itoa(n) + " models"
		case n == 1:
			d.Does = bands[0]
		case hub:
			d.Does = "the authority"
		case roger && agent:
			d.Does = "agent"
		}
		if !roger && st != edgescene.Near {
			out.Total++
			out.Counts[edgescene.Names[st]]++
		} else if st == edgescene.Near {
			out.Counts[edgescene.Names[st]]++
		}
		return d
	}
	// This machine first, then its rogers, then the rest by state and name.
	hubDone := false
	var rest []edgeSceneDev
	for i := range list {
		n := list[i]
		in := edgescene.In{Dark: n.Presence == string(edge.PresenceDark), Member: true, Calls: calls[n.ID], Node: &list[i], Now: now}
		if n.Name == h.Self && h.Self != "" && !hubDone {
			in.Dark, in.Member = false, false // this machine is drawing the page
			out.Devices = append(out.Devices, dev(n.ID, n.Name, "machine", true, false, false, in, n.Instances))
			hubDone = true
			continue
		}
		kind := edge.KindWord(n.Kind)
		if kind == "" {
			kind = "device"
		}
		rest = append(rest, dev(n.ID, names[n.ID], kind, false, false, false, in, n.Instances))
	}
	if !hubDone && h.Self != "" {
		out.Devices = append(out.Devices, dev("", h.Self, "machine", true, false, false, edgescene.In{Now: now}, nil))
	}
	if h.Household != nil {
		for _, in := range h.Household() {
			out.Devices = append(out.Devices, dev("", in.Name, "roger", false, true, in.Agent, edgescene.In{Roger: true, Now: now}, []store.EdgeInstance{in}))
		}
	}
	for i := range cands {
		c := cands[i]
		kind := edge.KindWord(c.Kind)
		if kind == "" {
			kind = "device"
		}
		rest = append(rest, dev(c.ID, names[c.ID], kind, false, false, false, edgescene.In{Nearby: true, Node: &cands[i], Now: now}, nil))
	}
	rank := map[string]int{}
	for st := edgescene.State(0); st < edgescene.Count; st++ {
		rank[edgescene.Names[st]] = int(st)
	}
	sort.SliceStable(rest, func(i, j int) bool {
		if rank[rest[i].State] != rank[rest[j].State] {
			return rank[rest[i].State] < rank[rest[j].State]
		}
		return rest[i].Name < rest[j].Name
	})
	out.Devices = append(out.Devices, rest...)
	devs := make([]edgeboard.Device, len(out.Devices))
	for i := range out.Devices {
		devs[i] = out.Devices[i].board
	}
	return out, devs
}

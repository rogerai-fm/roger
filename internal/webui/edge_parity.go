package webui

// edge_parity.go is the three writes the terminal's [3] EDGE has and the console lacked
// (features/edge/console_parity.feature section 6): resume or remove an offline agent (u, x) and
// rename this roger (n). Each calls the host function the terminal's key calls. The server checks
// what the terminal checks first, so a request built by hand cannot do more than the button.

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"rogerai.fm/roger/v7/internal/edge"
)

// readName reads {"name": ...}, bounded, trimmed, and checked by the rule the terminal's rename
// uses. ok is false when it has already answered.
func readName(w http.ResponseWriter, r *http.Request) (string, bool) {
	var req struct {
		Name string `json:"name"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxSettingBody)
	if !decode(r, &req) {
		http.Error(w, `the body is {"name": "..."}, at most 4 KiB`, http.StatusBadRequest)
		return "", false
	}
	name := strings.TrimSpace(req.Name)
	if err := edge.ValidInstanceName(name); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return "", false
	}
	return name, true
}

// agentsManaged says whether the console can offer resume and remove: the host can do both, and
// the server can tell an offline agent from a running one.
func (h EdgeHooks) agentsManaged() bool {
	return h.ResumeAgent != nil && h.RemoveAgent != nil && h.PersistentAgents != nil && h.Household != nil
}

// offlineAgent answers why name is not an offline agent kept on this machine, or "" when it is.
// It is the rule the console's offline list draws by (console-edge-inspect.js offline).
func (h EdgeHooks) offlineAgent(name string) string {
	if slices.ContainsFunc(h.Household(), func(i edge.Instance) bool { return i.Name == name }) {
		return name + " is running"
	}
	if !slices.ContainsFunc(h.PersistentAgents(), func(a edge.PersistentAgent) bool { return a.Name == name }) {
		return fmt.Sprintf("no agent named %s is kept here", name)
	}
	return ""
}

// hostRefused answers a host's refusal: a name another roger here already uses is the owner's to
// change (409), anything else is the host failing (502). Either way its own words come back.
func hostRefused(w http.ResponseWriter, err error) {
	code := http.StatusBadGateway
	if errors.Is(err, edge.ErrInstanceNameTaken) {
		code = http.StatusConflict
	}
	http.Error(w, err.Error(), code)
}

// resumeWait is how long a resumed agent has to show up among the rogers here before another
// resume of it is taken. Until it registers it still reads as offline, and a second press would
// start a second roger under the same name.
const resumeWait = 30 * time.Second

// resuming notes that name was just resumed, and reports false when it already was, lately.
func (s *Server) resuming(name string, now time.Time) bool {
	s.resumeMu.Lock()
	defer s.resumeMu.Unlock()
	if at, ok := s.resumed[name]; ok && now.Sub(at) < resumeWait {
		return false
	}
	if s.resumed == nil {
		s.resumed = map[string]time.Time{}
	}
	for n, at := range s.resumed { // a resume that has had its wait is forgotten
		if now.Sub(at) >= resumeWait {
			delete(s.resumed, n)
		}
	}
	s.resumed[name] = now
	return true
}

// handleEdgeAgentKept is POST /api/edge/agent/resume and /api/edge/agent/remove {"name": ...}.
func (s *Server) handleEdgeAgentKept(resume bool, act func(EdgeHooks) func(string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h := s.opts.Edge
		if !h.agentsManaged() {
			http.Error(w, "this build cannot resume or remove an agent from the console", http.StatusNotImplemented)
			return
		}
		name, ok := readName(w, r)
		if !ok {
			return
		}
		if why := h.offlineAgent(name); why != "" {
			http.Error(w, why, http.StatusConflict)
			return
		}
		if resume && !s.resuming(name, s.edgeNow()) {
			http.Error(w, name+" is already starting: it returns to the rogers here shortly", http.StatusConflict)
			return
		}
		if err := act(h)(name); err != nil {
			if resume {
				s.resumeMu.Lock()
				delete(s.resumed, name) // it did not start, so it may be asked again
				s.resumeMu.Unlock()
			}
			hostRefused(w, err)
			return
		}
		s.writeEdge(w)
	}
}

// handleEdgeSelfName is POST /api/edge/self/name {"name": ...}: this roger's own name.
func (s *Server) handleEdgeSelfName(w http.ResponseWriter, r *http.Request) {
	h := s.opts.Edge
	if h.RenameSelf == nil {
		http.Error(w, "this build cannot rename this roger from the console", http.StatusNotImplemented)
		return
	}
	name, ok := readName(w, r)
	if !ok {
		return
	}
	if err := h.RenameSelf(name); err != nil {
		hostRefused(w, err)
		return
	}
	s.writeEdge(w)
}

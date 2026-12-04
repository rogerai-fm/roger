package webui

// theme.go is the console's light and dark (features/console/theme.feature). The owner's choice
// lives in roger's config, not in the browser: the console's port can change between runs and a
// browser keeps its storage per port. The saved choice is written into the page as it is served,
// so the first paint is already right.

import (
	"bytes"
	"io/fs"
	"net/http"
	"slices"
)

// themes are the choices that mark the page. "auto" marks nothing: the system decides.
var themes = []string{"light", "dark"}

const themeAuto = "auto"

// htmlOpen is the page's opening tag, as assets/console.html writes it.
var htmlOpen = []byte(`<html lang="en">`)

// handleShell serves the console's page with the saved theme on it. The page carries no node data
// and loads without a token, as it always did. A saved value that is not a theme marks nothing.
func (s *Server) handleShell(assets fs.FS) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		page, err := fs.ReadFile(assets, "console.html")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if s.opts.Theme != nil {
			if th := s.opts.Theme(); slices.Contains(themes, th) {
				page = bytes.Replace(page, htmlOpen, []byte(`<html lang="en" data-theme="`+th+`">`), 1)
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(page)
	}
}

// handleTheme is POST /api/theme {"theme": "auto" | "light" | "dark"}: the owner's choice, saved.
func (s *Server) handleTheme(w http.ResponseWriter, r *http.Request) {
	if s.opts.SaveTheme == nil {
		http.Error(w, "this build cannot save the console's theme", http.StatusNotImplemented)
		return
	}
	var req struct {
		Theme string `json:"theme"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxSettingBody)
	if !decode(r, &req) || (req.Theme != themeAuto && !slices.Contains(themes, req.Theme)) {
		http.Error(w, "the theme is one of auto, light or dark", http.StatusBadRequest)
		return
	}
	if err := s.opts.SaveTheme(req.Theme); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]string{"theme": req.Theme})
}

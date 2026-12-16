// Package server serves the local web UI and its JSON API. It only ever
// listens on loopback, rejects foreign Host headers (DNS-rebinding) and
// requires a custom header on every state-changing request (CSRF).
package server

import (
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/celaldrg/agentattic/internal/agents"
	"github.com/celaldrg/agentattic/internal/export"
	"github.com/celaldrg/agentattic/internal/model"
	"github.com/celaldrg/agentattic/internal/redact"
	"github.com/celaldrg/agentattic/internal/store"
	"github.com/celaldrg/agentattic/internal/vault"
)

//go:embed ui
var uiFS embed.FS

// Server is the HTTP handler.
type Server struct {
	V       *vault.Vault
	Version string
	// Info is shown in the UI footer (retention warning etc.)
	Info    map[string]any
	mux     *http.ServeMux
	lastRep vault.Report
	lastAt  time.Time
}

// New builds the handler.
func New(v *vault.Vault, version string) *Server {
	s := &Server{V: v, Version: version, Info: map[string]any{}, mux: http.NewServeMux()}
	sub, _ := fs.Sub(uiFS, "ui")
	s.mux.Handle("GET /", http.FileServerFS(sub))
	s.mux.HandleFunc("GET /api/stats", s.stats)
	s.mux.HandleFunc("GET /api/facets", s.facets)
	s.mux.HandleFunc("GET /api/timeline", s.timeline)
	s.mux.HandleFunc("GET /api/sessions", s.sessions)
	s.mux.HandleFunc("GET /api/sessions/{key}", s.session)
	s.mux.HandleFunc("GET /api/sessions/{key}/export", s.export)
	s.mux.HandleFunc("POST /api/sessions/{key}/tags", s.addTag)
	s.mux.HandleFunc("DELETE /api/sessions/{key}/tags/{tag}", s.removeTag)
	s.mux.HandleFunc("POST /api/sessions/{key}/star", s.star)
	s.mux.HandleFunc("POST /api/sessions/{key}/restore", s.restore)
	s.mux.HandleFunc("POST /api/sync", s.sync)
	return s
}

// NoteSync records the latest background sync for the UI.
func (s *Server) NoteSync(r vault.Report) { s.lastRep, s.lastAt = r, time.Now() }

// ServeHTTP applies the security checks and dispatches.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !loopbackHost(r.Host) {
		http.Error(w, "forbidden host", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("X-Agentattic") != "1" {
		http.Error(w, "missing X-Agentattic header", http.StatusForbidden)
		return
	}
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func loopbackHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("encode: %v", err)
	}
}

func fail(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
}

func filterFrom(r *http.Request) store.Filter {
	q := r.URL.Query()
	f := store.Filter{
		Query:   q.Get("q"),
		Project: q.Get("project"),
		Tag:     q.Get("tag"),
		Status:  q.Get("status"),
		Starred: q.Get("starred") == "1",
	}
	for _, a := range strings.Split(q.Get("agent"), ",") {
		if a = strings.TrimSpace(a); a != "" {
			f.Agents = append(f.Agents, a)
		}
	}
	if t, err := time.Parse("2006-01-02", q.Get("from")); err == nil {
		f.From = t
	}
	if t, err := time.Parse("2006-01-02", q.Get("to")); err == nil {
		f.To = t.Add(24 * time.Hour)
	}
	f.Limit, _ = strconv.Atoi(q.Get("limit"))
	f.Offset, _ = strconv.Atoi(q.Get("offset"))
	return f
}

func (s *Server) stats(w http.ResponseWriter, r *http.Request) {
	st, err := s.V.Store.Stats()
	if err != nil {
		fail(w, err)
		return
	}
	names := map[string]string{}
	for _, a := range agents.All() {
		names[a.Name()] = a.DisplayName()
	}
	out := map[string]any{"stats": st, "version": s.Version, "agents": names, "info": s.Info}
	if !s.lastAt.IsZero() {
		out["last_sync"] = map[string]any{"at": s.lastAt.UTC().Format(time.RFC3339), "report": s.lastRep}
	}
	writeJSON(w, 200, out)
}

func (s *Server) facets(w http.ResponseWriter, r *http.Request) {
	f, err := s.V.Store.Facets()
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, f)
}

func (s *Server) timeline(w http.ResponseWriter, r *http.Request) {
	f := filterFrom(r)
	f.From, f.To = time.Time{}, time.Time{}
	d, err := s.V.Store.Timeline(f)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, d)
}

func (s *Server) sessions(w http.ResponseWriter, r *http.Request) {
	rows, total, err := s.V.Store.Sessions(filterFrom(r))
	if err != nil {
		fail(w, err)
		return
	}
	for i := range rows {
		rows[i].SourcePath, rows[i].VaultPath = "", ""
	}
	writeJSON(w, 200, map[string]any{"total": total, "sessions": rows})
}

func (s *Server) load(r *http.Request) (*store.SessionRow, []model.Message, string, error) {
	row, msgs, err := s.V.Store.Session(r.PathValue("key"))
	if err != nil {
		return nil, nil, "", err
	}
	sess := &model.Session{Agent: row.Agent, ID: row.ID, Project: row.Project, Version: row.Version}
	return row, msgs, agents.Resume(sess), nil
}

func (s *Server) session(w http.ResponseWriter, r *http.Request) {
	row, msgs, resume, err := s.load(r)
	if err != nil {
		fail(w, err)
		return
	}
	masked := 0
	if r.URL.Query().Get("mask") == "1" {
		for i := range msgs {
			var n int
			msgs[i].Text, n = redact.Mask(msgs[i].Text)
			masked += n
		}
	}
	raw := s.V.RawPath(row.VaultPath)
	restorable := !row.SourcePresent && row.SourcePath != "" && s.V.Restorable(row.VaultPath)
	row.VaultPath = ""
	writeJSON(w, 200, map[string]any{"session": row, "messages": msgs, "resume": resume, "masked": masked, "raw_path": raw, "restorable": restorable})
}

func (s *Server) export(w http.ResponseWriter, r *http.Request) {
	row, msgs, resume, err := s.load(r)
	if err != nil {
		fail(w, err)
		return
	}
	q := r.URL.Query()
	o := export.Options{Redact: q.Get("redact") == "1", IncludeTools: q.Get("tools") != "0", Thinking: q.Get("thinking") == "1", Resume: resume}
	name := "session-" + safeName(row.ID)
	switch q.Get("format") {
	case "json":
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.json"`)
		err = export.JSON(w, *row, msgs, o)
	default:
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.md"`)
		err = export.Markdown(w, *row, msgs, o)
	}
	if err != nil {
		log.Printf("export: %v", err)
	}
}

func safeName(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, s)
}

func (s *Server) addTag(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Tag string `json:"tag"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad json"})
		return
	}
	if store.NormalizeTag(body.Tag) == "" {
		writeJSON(w, 400, map[string]string{"error": "empty tag"})
		return
	}
	if err := s.V.Store.AddTag(r.PathValue("key"), body.Tag); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"tag": store.NormalizeTag(body.Tag)})
}

func (s *Server) removeTag(w http.ResponseWriter, r *http.Request) {
	if err := s.V.Store.RemoveTag(r.PathValue("key"), r.PathValue("tag")); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) star(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Starred bool `json:"starred"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad json"})
		return
	}
	if err := s.V.Store.SetStarred(r.PathValue("key"), body.Starred); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"starred": body.Starred})
}

// restore writes a rescued session back to the agent's folder (never over an
// existing file) and rescans, so the agent can resume it again.
func (s *Server) restore(w http.ResponseWriter, r *http.Request) {
	row, _, resume, err := s.load(r)
	if err != nil {
		fail(w, err)
		return
	}
	if row.SourcePresent {
		writeJSON(w, http.StatusConflict, map[string]string{"error": vault.ErrSourceExists.Error()})
		return
	}
	switch err := s.V.Restore(row.VaultPath, row.SourcePath); {
	case errors.Is(err, vault.ErrSourceExists):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	case errors.Is(err, vault.ErrNotRestorable):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	case err != nil:
		fail(w, err)
		return
	}
	rep, err := s.V.Sync()
	if err != nil {
		fail(w, err)
		return
	}
	s.NoteSync(rep)
	writeJSON(w, 200, map[string]any{"restored": true, "resume": resume})
}

func (s *Server) sync(w http.ResponseWriter, r *http.Request) {
	rep, err := s.V.Sync()
	if err != nil {
		fail(w, err)
		return
	}
	s.NoteSync(rep)
	writeJSON(w, 200, rep)
}

package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/celaldrg/agentattic/internal/vault"
)

func newServer(t *testing.T) *Server {
	t.Helper()
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	p := filepath.Join(home, ".claude", "projects", "-w-app", "s-0001.jsonl")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte(`{"type":"user","sessionId":"s-0001","cwd":"/w/app","timestamp":"2026-11-01T10:00:00Z","message":{"role":"user","content":"tune the zeppelin cache"}}
{"type":"assistant","sessionId":"s-0001","timestamp":"2026-11-01T10:01:00Z","message":{"role":"assistant","content":[{"type":"text","text":"mail ops@example.com about it"}]}}
`), 0o644)
	v, err := vault.Open(filepath.Join(dir, "vault"), home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { v.Close() })
	if _, err := v.Sync(); err != nil {
		t.Fatal(err)
	}
	return New(v, "test")
}

func do(t *testing.T, s http.Handler, method, url, body string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, url, r)
	req.Host = "127.0.0.1:7317"
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	return w
}

var csrf = map[string]string{"X-Agentattic": "1", "Content-Type": "application/json"}

func TestSecurityHeadersAndHostCheck(t *testing.T) {
	s := newServer(t)
	w := do(t, s, "GET", "/", "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "agentattic") {
		t.Fatalf("index %d", w.Code)
	}
	if !strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'self'") {
		t.Error("CSP missing")
	}
	req := httptest.NewRequest("GET", "/api/stats", nil)
	req.Host = "evil.example:7317"
	rr := httptest.NewRecorder()
	s.ServeHTTP(rr, req)
	if rr.Code != 403 {
		t.Errorf("DNS-rebinding host accepted: %d", rr.Code)
	}
	for _, h := range []string{"localhost:1", "[::1]:7317", "127.0.0.1"} {
		if !loopbackHost(h) {
			t.Errorf("%s should be allowed", h)
		}
	}
	if loopbackHost("10.0.0.5:7317") || loopbackHost("localhost.evil.com") {
		t.Error("non-loopback allowed")
	}
	if w := do(t, s, "POST", "/api/sync", "", nil); w.Code != 403 {
		t.Errorf("POST without CSRF header: %d", w.Code)
	}
}

func TestAPI(t *testing.T) {
	s := newServer(t)
	var st struct {
		Stats struct{ Sessions int } `json:"stats"`
	}
	json.Unmarshal(do(t, s, "GET", "/api/stats", "", nil).Body.Bytes(), &st)
	if st.Stats.Sessions != 1 {
		t.Fatalf("stats %+v", st)
	}
	var list struct {
		Total    int
		Sessions []struct {
			Key        string
			SourcePath string `json:"source_path"`
		}
	}
	json.Unmarshal(do(t, s, "GET", "/api/sessions?q=zeppelin", "", nil).Body.Bytes(), &list)
	if list.Total != 1 || list.Sessions[0].Key != "claude:s-0001" {
		t.Fatalf("search %+v", list)
	}
	if list.Sessions[0].SourcePath != "" {
		t.Error("list API must not expose source paths")
	}
	key := "/api/sessions/claude:s-0001"
	w := do(t, s, "GET", key+"?mask=1", "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "[REDACTED:email]") || !strings.Contains(w.Body.String(), "claude --resume s-0001") {
		t.Fatalf("detail %d %s", w.Code, w.Body.String())
	}
	if w := do(t, s, "GET", "/api/sessions/claude:nope", "", nil); w.Code != 404 {
		t.Errorf("missing session %d", w.Code)
	}
	if w := do(t, s, "POST", key+"/tags", `{"tag":"Perf Work"}`, csrf); w.Code != 200 || !strings.Contains(w.Body.String(), "perf-work") {
		t.Fatalf("tag %d %s", w.Code, w.Body.String())
	}
	if w := do(t, s, "POST", key+"/tags", `{"tag":"  "}`, csrf); w.Code != 400 {
		t.Errorf("empty tag %d", w.Code)
	}
	if w := do(t, s, "POST", key+"/tags", `nope`, csrf); w.Code != 400 {
		t.Errorf("bad json %d", w.Code)
	}
	if !strings.Contains(do(t, s, "GET", "/api/facets", "", nil).Body.String(), "perf-work") {
		t.Error("facets missing tag")
	}
	if w := do(t, s, "DELETE", key+"/tags/perf-work", "", csrf); w.Code != 200 {
		t.Errorf("untag %d", w.Code)
	}
	if w := do(t, s, "POST", key+"/star", `{"starred":true}`, csrf); w.Code != 200 {
		t.Errorf("star %d", w.Code)
	}
	if !strings.Contains(do(t, s, "GET", "/api/sessions?starred=1", "", nil).Body.String(), "s-0001") {
		t.Error("starred filter")
	}
	w = do(t, s, "GET", key+"/export?format=md&redact=1", "", nil)
	if !strings.Contains(w.Header().Get("Content-Disposition"), "session-s-0001.md") || strings.Contains(w.Body.String(), "ops@example.com") {
		t.Errorf("md export: %s", w.Body.String())
	}
	w = do(t, s, "GET", key+"/export?format=json", "", nil)
	if !json.Valid(w.Body.Bytes()) {
		t.Error("json export invalid")
	}
	if w := do(t, s, "GET", "/api/timeline?agent=claude", "", nil); !strings.Contains(w.Body.String(), "2026-11-01") {
		t.Errorf("timeline %s", w.Body.String())
	}
	if w := do(t, s, "POST", "/api/sync", "", csrf); w.Code != 200 || !strings.Contains(w.Body.String(), `"unchanged":1`) {
		t.Errorf("sync %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(do(t, s, "GET", "/api/stats", "", nil).Body.String(), "last_sync") {
		t.Error("last_sync not reported")
	}
}

func TestStaticAssets(t *testing.T) {
	s := newServer(t)
	for _, p := range []string{"/app.js", "/style.css", "/logo.svg"} {
		if w := do(t, s, "GET", p, "", nil); w.Code != 200 || w.Body.Len() < 100 {
			t.Errorf("%s: %d", p, w.Code)
		}
	}
}

func TestRestoreEndpoint(t *testing.T) {
	s := newServer(t)
	key := "/api/sessions/claude:s-0001"
	if w := do(t, s, "POST", key+"/restore", "", csrf); w.Code != http.StatusConflict {
		t.Fatalf("restore of a live session: %d %s", w.Code, w.Body)
	}
	var d struct {
		Session struct {
			SourcePath    string `json:"source_path"`
			SourcePresent bool   `json:"source_present"`
		}
		Restorable bool
	}
	json.Unmarshal(do(t, s, "GET", key, "", nil).Body.Bytes(), &d)
	if d.Restorable || d.Session.SourcePath == "" {
		t.Fatalf("live session must not be restorable: %+v", d)
	}
	src := d.Session.SourcePath
	os.Remove(src)
	if _, err := s.V.Sync(); err != nil {
		t.Fatal(err)
	}
	json.Unmarshal(do(t, s, "GET", key, "", nil).Body.Bytes(), &d)
	if !d.Restorable || d.Session.SourcePresent {
		t.Fatalf("deleted session should be rescued and restorable: %+v", d)
	}
	if w := do(t, s, "POST", key+"/restore", "", nil); w.Code != http.StatusForbidden {
		t.Fatalf("restore without the CSRF header: %d", w.Code)
	}
	w := do(t, s, "POST", key+"/restore", "", csrf)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "claude --resume s-0001") {
		t.Fatalf("restore: %d %s", w.Code, w.Body)
	}
	if b, err := os.ReadFile(src); err != nil || !strings.Contains(string(b), "zeppelin") {
		t.Fatalf("restored file: %v", err)
	}
	json.Unmarshal(do(t, s, "GET", key, "", nil).Body.Bytes(), &d)
	if !d.Session.SourcePresent || d.Restorable {
		t.Fatalf("restored session should be live again: %+v", d)
	}
}

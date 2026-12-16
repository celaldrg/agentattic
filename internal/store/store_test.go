package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/celaldrg/agentattic/internal/model"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func sess(agent, id, project, title string, at time.Time, texts ...string) *model.Session {
	s := &model.Session{Agent: agent, ID: id, Project: project, Title: title}
	for i, tx := range texts {
		role := model.RoleUser
		if i%2 == 1 {
			role = model.RoleAssistant
		}
		s.Add(model.Message{Role: role, Kind: model.KindText, Text: tx, Time: at.Add(time.Duration(i) * time.Minute)})
	}
	return s
}

var t0 = time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)

func seed(t *testing.T, s *Store) {
	t.Helper()
	all := []*model.Session{
		sess("claude", "c1", "/w/api", "Rate limiter", t0, "add a rate limiter", "token bucket implemented"),
		sess("claude", "c2", "/w/api", "Flaky test", t0.Add(24*time.Hour), "the checkout test is flaky", "fake clock fixed the flaky test"),
		sess("codex", "x1", "/w/web", "Dark mode", t0.Add(48*time.Hour), "dark mode for the café menu", "done"),
		sess("gemini", "g1", "/w/web", "Docker cache", t0.Add(72*time.Hour), "docker build slow", "reordered COPY"),
	}
	for _, x := range all {
		if err := s.SaveSession(x, x.Agent+"/"+x.ID, "/src/"+x.ID); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMatchQuery(t *testing.T) {
	cases := map[string]string{
		"":                    "",
		"flaky":               `"flaky"*`,
		"rate limiter":        `"rate" "limiter"*`,
		`"token bucket" impl`: `"token bucket" "impl"*`,
		`"token bucket"`:      `"token bucket"`,
		"a-b OR (c)":          `"a" "b" "OR" "c"*`,
		`NEAR(x y) * ^`:       `"NEAR" "x" "y"*`,
		"  ":                  "",
	}
	for in, want := range cases {
		if got := MatchQuery(in); got != want {
			t.Errorf("MatchQuery(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSearchAndRanking(t *testing.T) {
	s := open(t)
	seed(t, s)
	rows, total, err := s.Sessions(Filter{Query: "flaky"})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || rows[0].ID != "c2" || rows[0].Hits < 2 {
		t.Fatalf("flaky: total=%d rows=%+v", total, rows)
	}
	if rows[0].Snippet == "" || rows[0].HitSeq < 0 {
		t.Errorf("snippet/hit seq missing: %+v", rows[0])
	}
	// prefix match on the last word
	if rows, _, _ := s.Sessions(Filter{Query: "buck"}); len(rows) != 1 || rows[0].ID != "c1" {
		t.Errorf("prefix: %+v", rows)
	}
	// diacritics folded: "cafe" finds "café"
	if rows, _, _ := s.Sessions(Filter{Query: "cafe"}); len(rows) != 1 {
		t.Errorf("diacritics: %d", len(rows))
	}
	// title-only match
	if rows, _, _ := s.Sessions(Filter{Query: "docker cache"}); len(rows) != 1 || rows[0].ID != "g1" {
		t.Errorf("title match: %+v", rows)
	}
	// hostile input never errors
	for _, q := range []string{`"`, "AND", "*", "col:val", "(((", "NOT"} {
		if _, _, err := s.Sessions(Filter{Query: q}); err != nil {
			t.Errorf("query %q: %v", q, err)
		}
	}
}

func TestFiltersAndPagination(t *testing.T) {
	s := open(t)
	seed(t, s)
	check := func(name string, f Filter, want int) {
		t.Helper()
		rows, total, err := s.Sessions(f)
		if err != nil {
			t.Fatal(err)
		}
		if total != want {
			t.Errorf("%s: total %d want %d (%d rows)", name, total, want, len(rows))
		}
	}
	check("all", Filter{}, 4)
	check("agent", Filter{Agents: []string{"claude"}}, 2)
	check("agents", Filter{Agents: []string{"codex", "gemini"}}, 2)
	check("project", Filter{Project: "/w/web"}, 2)
	check("from", Filter{From: t0.Add(47 * time.Hour)}, 2)
	check("range", Filter{From: t0.Add(23 * time.Hour), To: t0.Add(49 * time.Hour)}, 2)
	check("query+agent", Filter{Query: "test", Agents: []string{"codex"}}, 0)
	rows, total, _ := s.Sessions(Filter{Limit: 3})
	if total != 4 || len(rows) != 3 || rows[0].ID != "g1" {
		t.Errorf("newest first + limit: total=%d len=%d first=%s", total, len(rows), rows[0].ID)
	}
	rows, _, _ = s.Sessions(Filter{Limit: 3, Offset: 3})
	if len(rows) != 1 || rows[0].ID != "c1" {
		t.Errorf("offset: %+v", rows)
	}
}

func TestTagsStarsAndResolve(t *testing.T) {
	s := open(t)
	seed(t, s)
	if err := s.AddTag("claude:c1", "  Rate Limits "); err != nil {
		t.Fatal(err)
	}
	s.AddTag("claude:c1", "rate limits") // duplicate is a no-op
	s.AddTag("codex:x1", "ui")
	if err := s.AddTag("claude:nope", "x"); err != ErrNotFound {
		t.Errorf("tag unknown session: %v", err)
	}
	if err := s.AddTag("claude:c1", "   "); err == nil {
		t.Error("empty tag accepted")
	}
	rows, _, _ := s.Sessions(Filter{Tag: "rate-limits"})
	if len(rows) != 1 || rows[0].Tags[0] != "rate-limits" {
		t.Fatalf("tag filter %+v", rows)
	}
	f, _ := s.Facets()
	if len(f.Tags) != 2 || len(f.Agents) != 3 || len(f.Projects) != 2 {
		t.Errorf("facets %+v", f)
	}
	s.RemoveTag("claude:c1", "rate-limits")
	if rows, _, _ := s.Sessions(Filter{Tag: "rate-limits"}); len(rows) != 0 {
		t.Error("tag not removed")
	}
	if err := s.SetStarred("gemini:g1", true); err != nil {
		t.Fatal(err)
	}
	if rows, _, _ := s.Sessions(Filter{Starred: true}); len(rows) != 1 || !rows[0].Starred {
		t.Error("star filter")
	}
	if err := s.SetStarred("x:y", true); err != ErrNotFound {
		t.Error("star unknown")
	}
	for ref, want := range map[string]string{"claude:c2": "claude:c2", "x1": "codex:x1", "g": "gemini:g1"} {
		if got, err := s.Resolve(ref); err != nil || got != want {
			t.Errorf("Resolve(%q)=%q,%v", ref, got, err)
		}
	}
	if _, err := s.Resolve("c"); err == nil {
		t.Error("ambiguous prefix should fail")
	}
	if _, err := s.Resolve("zzz"); err != ErrNotFound {
		t.Error("unknown ref")
	}
	if _, err := s.Resolve("%"); err != ErrNotFound {
		t.Error("LIKE wildcard must be escaped")
	}
}

func TestSessionDetailAndResave(t *testing.T) {
	s := open(t)
	seed(t, s)
	row, msgs, err := s.Session("claude:c2")
	if err != nil || row.Title != "Flaky test" || len(msgs) != 2 || msgs[1].Role != model.RoleAssistant || msgs[0].Time.IsZero() {
		t.Fatalf("detail %+v %+v %v", row, msgs, err)
	}
	// re-saving replaces messages and keeps FTS in sync (old text gone)
	s.SaveSession(sess("claude", "c2", "/w/api", "Flaky test", t0, "completely different words"), "claude/c2", "/src/c2")
	if rows, _, _ := s.Sessions(Filter{Query: "checkout"}); len(rows) != 0 {
		t.Error("stale FTS rows after resave")
	}
	if rows, _, _ := s.Sessions(Filter{Query: "different"}); len(rows) != 1 {
		t.Error("new text not indexed")
	}
	if _, _, err := s.Session("nope"); err != ErrNotFound {
		t.Error("missing session")
	}
}

func TestStatsAndTimeline(t *testing.T) {
	s := open(t)
	seed(t, s)
	st, err := s.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if st.Sessions != 4 || st.Messages != 8 || st.Projects != 2 || len(st.PerAgent) != 3 {
		t.Errorf("stats %+v", st)
	}
	days, err := s.Timeline(Filter{Query: "ignored"})
	if err != nil || len(days) != 4 || days[0].Day != "2026-11-10" || days[0].Agents["claude"] != 1 {
		t.Errorf("timeline %+v %v", days, err)
	}
}

func TestReopenKeepsData(t *testing.T) {
	p := filepath.Join(t.TempDir(), "index.db")
	s, _ := Open(p)
	seed(t, s)
	s.Close()
	s2, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if st, _ := s2.Stats(); st.Sessions != 4 {
		t.Errorf("after reopen %d", st.Sessions)
	}
}

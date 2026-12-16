package vault

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/celaldrg/agentattic/internal/store"
)

const sid = "aaaaaaaa-0000-4000-8000-000000000001"

func line(role, text string) string {
	if role == "user" {
		return `{"type":"user","sessionId":"` + sid + `","cwd":"/home/dev/code/app","timestamp":"2026-11-01T10:00:00Z","message":{"role":"user","content":"` + text + `"}}` + "\n"
	}
	return `{"type":"assistant","sessionId":"` + sid + `","timestamp":"2026-11-01T10:01:00Z","message":{"role":"assistant","content":[{"type":"text","text":"` + text + `"}]}}` + "\n"
}

type fixture struct {
	t      *testing.T
	home   string
	v      *Vault
	claude string
}

func setup(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	v, err := Open(filepath.Join(dir, "vault"), home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { v.Close() })
	return &fixture{t: t, home: home, v: v, claude: filepath.Join(home, ".claude", "projects", "-home-dev-code-app", sid+".jsonl")}
}

func (f *fixture) write(path, content string) {
	f.t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) sync() Report {
	f.t.Helper()
	r, err := f.v.Sync()
	if err != nil {
		f.t.Fatal(err)
	}
	if len(r.Errors) > 0 {
		f.t.Fatalf("sync errors: %v", r.Errors)
	}
	return r
}

func (f *fixture) search(q string) []store.SessionRow {
	f.t.Helper()
	rows, _, err := f.v.Store.Sessions(store.Filter{Query: q})
	if err != nil {
		f.t.Fatal(err)
	}
	return rows
}

func TestSyncCopiesIndexesAndSkipsUnchanged(t *testing.T) {
	f := setup(t)
	f.write(f.claude, line("user", "Fix the websocket leak")+line("assistant", "Cancelled the ping loop"))
	r := f.sync()
	if r.Scanned != 1 || r.Copied != 1 || r.Indexed != 1 {
		t.Fatalf("first sync %+v", r)
	}
	raw, err := os.ReadFile(f.v.RawPath("claude/projects/-home-dev-code-app/" + sid + ".jsonl"))
	if err != nil || !bytes.Contains(raw, []byte("websocket leak")) {
		t.Fatalf("raw copy missing: %v", err)
	}
	if rows := f.search("ping loop"); len(rows) != 1 || rows[0].Title != "Fix the websocket leak" {
		t.Fatalf("search %+v", rows)
	}
	r = f.sync()
	if r.Unchanged != 1 || r.Copied != 0 || r.Indexed != 0 {
		t.Fatalf("second sync should be a no-op: %+v", r)
	}
}

func TestSourceIsNeverModified(t *testing.T) {
	f := setup(t)
	f.write(f.claude, line("user", "hello"))
	old := time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC)
	os.Chtimes(f.claude, old, old)
	before, _ := os.ReadFile(f.claude)
	f.sync()
	f.sync()
	info, _ := os.Stat(f.claude)
	after, _ := os.ReadFile(f.claude)
	if !info.ModTime().Equal(old) {
		t.Fatalf("mtime changed: %v (Claude's retention sweep keys on mtime)", info.ModTime())
	}
	if !bytes.Equal(before, after) {
		t.Fatal("source content changed")
	}
}

func TestAppendReindexes(t *testing.T) {
	f := setup(t)
	f.write(f.claude, line("user", "first prompt"))
	f.sync()
	f.write(f.claude, line("user", "first prompt")+line("assistant", "zebra answer"))
	r := f.sync()
	if r.Copied != 1 || r.Indexed != 1 || r.Versioned != 0 {
		t.Fatalf("append %+v", r)
	}
	if len(f.search("zebra")) != 1 {
		t.Fatal("appended text not searchable")
	}
}

func TestRewriteKeepsPreviousVersion(t *testing.T) {
	f := setup(t)
	f.write(f.claude, line("user", "original wording"))
	f.sync()
	f.write(f.claude, line("user", "rewritten"))
	r := f.sync()
	if r.Versioned != 1 {
		t.Fatalf("expected a kept version: %+v", r)
	}
	v1 := f.v.RawPath("claude/projects/-home-dev-code-app/"+sid+".jsonl") + ".v1"
	b, err := os.ReadFile(v1)
	if err != nil || !bytes.Contains(b, []byte("original wording")) {
		t.Fatalf("version file: %v", err)
	}
	st, _ := f.v.Store.Stats()
	if st.Versions != 1 {
		t.Errorf("stats versions %d", st.Versions)
	}
}

func TestDeletedSourceIsRescued(t *testing.T) {
	f := setup(t)
	f.write(f.claude, line("user", "the quarterly migration plan"))
	f.sync()
	os.Remove(f.claude)
	r := f.sync()
	if r.Gone != 1 {
		t.Fatalf("gone %+v", r)
	}
	rows := f.search("quarterly")
	if len(rows) != 1 || rows[0].SourcePresent || rows[0].GoneAt == "" {
		t.Fatalf("rescued row %+v", rows)
	}
	st, _ := f.v.Store.Stats()
	if st.Rescued != 1 {
		t.Errorf("rescued count %d", st.Rescued)
	}
	// a later sync does not count it again
	if r := f.sync(); r.Gone != 0 {
		t.Errorf("gone counted twice: %+v", r)
	}
	// the agent restoring the file flips it back to live
	f.write(f.claude, line("user", "the quarterly migration plan"))
	f.sync()
	if rows := f.search("quarterly"); !rows[0].SourcePresent {
		t.Error("restored source should be live again")
	}
}

func TestMissingRootDoesNotMarkGone(t *testing.T) {
	f := setup(t)
	f.write(f.claude, line("user", "keep me"))
	f.sync()
	// the whole agent folder disappears (e.g. unmounted disk): still marked gone,
	// but the vault copy and index stay intact
	os.RemoveAll(filepath.Join(f.home, ".claude"))
	f.sync()
	if rows := f.search("keep"); len(rows) != 1 {
		t.Fatal("vault lost a session when the agent folder vanished")
	}
}

func TestSubagentFilesAreBackedUpNotIndexed(t *testing.T) {
	f := setup(t)
	sub := filepath.Join(filepath.Dir(f.claude), sid, "subagents", "agent-1.jsonl")
	f.write(sub, line("user", "subagent secret sauce"))
	r := f.sync()
	if r.Copied != 1 || r.Indexed != 0 {
		t.Fatalf("subagent %+v", r)
	}
	if len(f.search("sauce")) != 0 {
		t.Fatal("subagent file should not be indexed as a session")
	}
}

func TestParseErrorStillBacksUp(t *testing.T) {
	f := setup(t)
	p := filepath.Join(f.home, ".gemini", "tmp", "proj", "chats", "session-x.json")
	f.write(p, "{broken")
	r, err := f.v.Sync()
	if err != nil {
		t.Fatal(err)
	}
	if r.Copied != 1 || len(r.Errors) != 1 {
		t.Fatalf("want copy + parse error: %+v", r)
	}
	if _, err := os.Stat(f.v.RawPath("gemini/tmp/proj/chats/session-x.json")); err != nil {
		t.Fatal("broken file must still be preserved")
	}
}

func TestReindexFromRawAfterSourceDeleted(t *testing.T) {
	f := setup(t)
	f.write(f.claude, line("user", "lighthouse keeper"))
	f.sync()
	os.Remove(f.claude)
	f.sync()
	f.v.Store.DB().Exec("DELETE FROM messages")
	f.v.Store.DB().Exec("DELETE FROM sessions_fts")
	if len(f.search("lighthouse")) != 0 {
		t.Fatal("precondition: index wiped")
	}
	n, err := f.v.Reindex()
	if err != nil || n != 1 {
		t.Fatalf("reindex n=%d err=%v", n, err)
	}
	rows := f.search("lighthouse")
	if len(rows) != 1 || rows[0].SourcePresent {
		t.Fatalf("after reindex %+v", rows)
	}
}

func TestAllAgentsTogether(t *testing.T) {
	f := setup(t)
	f.write(f.claude, line("user", "alpha topic"))
	f.write(filepath.Join(f.home, ".codex", "sessions", "2026", "11", "02", "rollout-2026-11-02T09-00-00-bbbbbbbb-0000-4000-8000-000000000002.jsonl"),
		`{"timestamp":"2026-11-02T09:00:00Z","type":"session_meta","payload":{"id":"bbbbbbbb-0000-4000-8000-000000000002","cwd":"/w"}}
{"timestamp":"2026-11-02T09:00:01Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"alpha in codex"}]}}
`)
	f.write(filepath.Join(f.home, ".gemini", "tmp", "p", "chats", "session-1.json"), `{"sessionId":"g1","messages":[{"type":"user","content":"alpha in gemini"}]}`)
	f.write(filepath.Join(f.home, ".codex", "config.toml"), "ignored")
	r := f.sync()
	if r.Scanned != 3 || r.Indexed != 3 {
		t.Fatalf("%+v", r)
	}
	if rows := f.search("alpha"); len(rows) != 3 {
		t.Fatalf("cross-agent search: %d", len(rows))
	}
	rows, _, _ := f.v.Store.Sessions(store.Filter{Agents: []string{"codex", "gemini"}})
	if len(rows) != 2 {
		t.Fatalf("agent filter %d", len(rows))
	}
}

func TestRestoreRescuedSession(t *testing.T) {
	f := setup(t)
	f.write(f.claude, line("user", "bring me back"))
	f.sync()
	vp := "claude/projects/-home-dev-code-app/" + sid + ".jsonl"
	if err := f.v.Restore(vp, f.claude); err != ErrSourceExists {
		t.Fatalf("restore over a live file must refuse: %v", err)
	}
	os.Remove(f.claude)
	f.sync()
	if err := f.v.Restore(vp, f.claude); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(f.claude)
	if err != nil || !bytes.Contains(b, []byte("bring me back")) {
		t.Fatalf("restored content: %v", err)
	}
	f.sync()
	if rows := f.search("bring"); !rows[0].SourcePresent {
		t.Error("restored session should be live again")
	}
}

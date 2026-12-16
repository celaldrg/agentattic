package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/celaldrg/agentattic/internal/cursorfixture"
	"github.com/celaldrg/agentattic/internal/model"
)

const cursorTD = "testdata/cursor/projects/home-dev-code-orbit-api/agent-transcripts/"

func TestCursorClassify(t *testing.T) {
	c := cursor{}
	cases := map[string]Class{
		"p/agent-transcripts/a.txt":               Index,
		"p/agent-transcripts/a.jsonl":             Index,
		"p/agent-transcripts/a/a.jsonl":           Index,
		"p/agent-transcripts/a/subagents/b.jsonl": BackupOnly,
		"p/agent-transcripts/a/notes.md":          Ignore,
		"p/other/a.txt":                           Ignore,
		"3f1c.json":                               Index, // IDE snapshot
		"p/agent-transcripts/a/b.jsonl":           BackupOnly,
	}
	for rel, want := range cases {
		if got := c.Classify(rel); got != want {
			t.Errorf("Classify(%q) = %v, want %v", rel, got, want)
		}
	}
	root := Root{Path: "testdata/cursor/projects"}
	b := "home-dev-code-orbit-api/agent-transcripts/9a8b7c6d-1e2f-4a5b-9c8d-7e6f5a4b3c2d/9a8b7c6d-1e2f-4a5b-9c8d-7e6f5a4b3c2d"
	if got := c.ClassifyPath(root, b+".txt"); got != BackupOnly {
		t.Errorf("txt with a .jsonl twin should be backup-only, got %v", got)
	}
	if got := c.ClassifyPath(root, b+".jsonl"); got != Index {
		t.Errorf("jsonl should be indexed, got %v", got)
	}
}

func TestCursorTextTranscript(t *testing.T) {
	src := cursorTD + "5f0c2d1e-7a3b-4c9d-8e21-0b6a4f3c9d10.txt"
	data, _ := os.ReadFile(src)
	s, err := cursor{}.Parse(src, data)
	if err != nil {
		t.Fatal(err)
	}
	if s.ID != "5f0c2d1e-7a3b-4c9d-8e21-0b6a4f3c9d10" || s.Version != CursorCLIVersion {
		t.Fatalf("id/version: %q %q", s.ID, s.Version)
	}
	if !strings.HasPrefix(s.Title, "Why does the rate limiter") {
		t.Errorf("title %q", s.Title)
	}
	var kinds []string
	for _, m := range s.Messages {
		kinds = append(kinds, string(m.Role)+"/"+string(m.Kind)+"/"+m.Tool)
	}
	want := "user/text/ assistant/thinking/ assistant/text/ assistant/tool_call/Grep tool/tool_result/ assistant/text/ user/text/ assistant/tool_call/StrReplace tool/tool_result/ assistant/text/"
	if got := strings.Join(kinds, " "); got != want {
		t.Fatalf("messages:\n got %s\nwant %s", got, want)
	}
	if !strings.Contains(s.Messages[1].Text, "Check where the limiter") {
		t.Errorf("thinking body lost: %q", s.Messages[1].Text)
	}
	if !strings.Contains(s.Messages[3].Text, "pattern: NewLimiter") {
		t.Errorf("tool args: %q", s.Messages[3].Text)
	}
	if strings.Contains(s.Messages[0].Text, "user_query") {
		t.Errorf("user_query tags not stripped")
	}
	if got := ResumeCommand(t, s); !strings.HasSuffix(got, "cursor-agent --resume 5f0c2d1e-7a3b-4c9d-8e21-0b6a4f3c9d10") {
		t.Errorf("resume %q", got)
	}
}

func ResumeCommand(t *testing.T, s *model.Session) string { t.Helper(); return Resume(s) }

func TestCursorJSONLTranscript(t *testing.T) {
	id := "9a8b7c6d-1e2f-4a5b-9c8d-7e6f5a4b3c2d"
	src := cursorTD + id + "/" + id + ".jsonl"
	data, _ := os.ReadFile(src)
	s, err := cursor{}.Parse(src, data)
	if err != nil {
		t.Fatal(err)
	}
	if s.ID != id || s.Title != "Rename the flaky checkout test and mark it quarantined." {
		t.Fatalf("got %q %q", s.ID, s.Title)
	}
	u, _, tools := s.Counts()
	if len(s.Messages) != 6 || u != 1 || tools != 1 {
		t.Fatalf("counts: %d messages, %d user, %d tools", len(s.Messages), u, tools)
	}
	if s.Messages[3].Tool != "Glob" || !strings.Contains(s.Messages[3].Text, "checkout") {
		t.Errorf("tool call %+v", s.Messages[3])
	}
}

func TestResolveCursorProjectDir(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"home/dev/code/orbit-api", "home/dev/code/site.io", "home/dev/a-b", "home/dev/a/b"} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(d)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if got := ResolveCursorProjectDir(root, "home-dev-code-orbit-api"); got != filepath.Join(root, "home", "dev", "code", "orbit-api") {
		t.Errorf("hyphenated dir: %q", got)
	}
	if got := ResolveCursorProjectDir(root, "home-dev-code-site-io"); got != filepath.Join(root, "home", "dev", "code", "site.io") {
		t.Errorf("dotted dir: %q", got)
	}
	if got := ResolveCursorProjectDir(root, "home-dev-a-b"); got != "" {
		t.Errorf("ambiguous name must not resolve, got %q", got)
	}
	if got := ResolveCursorProjectDir(root, "home-dev-missing"); got != "" {
		t.Errorf("missing dir resolved to %q", got)
	}
}

func cursorDB(t *testing.T) (string, []cursorfixture.Composer) {
	t.Helper()
	base := time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)
	cs := []cursorfixture.Composer{
		{ID: "c0ffee00-1111-4222-8333-444455556666", Name: "Paginate the audit log API", Cwd: "/home/dev/code/orbit-api", Branch: "feat/audit-pages", Created: base, Updated: base.Add(20 * time.Minute), Turns: []cursorfixture.Turn{
			{User: true, Text: "Add cursor pagination to GET /audit", At: base},
			{Text: "I'll read the handler first.", Thinking: "Offset pagination breaks under inserts.", Tool: "read_file", ToolArgs: `{"target_file":"internal/audit/handler.go"}`, Result: `{"contents":"func List(w http.ResponseWriter..."}`, Model: "claude-4.5-sonnet", At: base.Add(time.Minute)},
			{Text: "Pagination now uses an opaque cursor; tests added.", At: base.Add(2 * time.Minute)},
		}},
		{ID: "beadfeed-aaaa-4bbb-8ccc-ddddeeeeffff", Name: "", Cwd: "C:\\Users\\dev\\code\\shop-web", Branch: "main", Created: base.Add(time.Hour), Updated: base.Add(90 * time.Minute), Chunked: true, ChunkSize: 2, Turns: []cursorfixture.Turn{
			{User: true, Text: "Why is the cart total off by one cent?", At: base.Add(time.Hour)},
			{Text: "Float rounding in the tax step.", At: base.Add(61 * time.Minute)},
			{User: true, Text: "Use integer cents everywhere.", At: base.Add(62 * time.Minute)},
			{Missing: true},
			{Text: "Switched Money to int64 cents.", At: base.Add(64 * time.Minute)},
		}},
		{ID: "e1e1e1e1-0000-4000-8000-000000000000", Name: "Empty tab", Created: base, Updated: base},
	}
	path := filepath.Join(t.TempDir(), "state.vscdb")
	if err := cursorfixture.Write(path, cs); err != nil {
		t.Fatal(err)
	}
	return path, cs
}

func TestCursorIDESnapshots(t *testing.T) {
	path, _ := cursorDB(t)
	c := cursor{}
	snaps, err := c.Snapshots(SnapshotSource{Label: CursorIDELabel, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	if len(snaps) != 2 {
		t.Fatalf("want 2 non-empty chats, got %d", len(snaps))
	}
	byID := map[string]*model.Session{}
	for _, sn := range snaps {
		if c.Classify(sn.Rel) != Index {
			t.Fatalf("snapshot %s not indexable", sn.Rel)
		}
		s, err := c.Parse(sn.Source, sn.Data)
		if err != nil {
			t.Fatal(err)
		}
		byID[s.ID] = s
	}
	a := byID["c0ffee00-1111-4222-8333-444455556666"]
	if a == nil || a.Title != "Paginate the audit log API" || a.Project != "/home/dev/code/orbit-api" || a.Branch != "feat/audit-pages" || a.Model != "claude-4.5-sonnet" {
		t.Fatalf("composer A: %+v", a)
	}
	var kinds []string
	for _, m := range a.Messages {
		kinds = append(kinds, string(m.Kind))
	}
	if got := strings.Join(kinds, ","); got != "text,thinking,text,tool_call,tool_result,text" {
		t.Errorf("A kinds %s", got)
	}
	if a.Messages[3].Tool != "read_file" || !strings.Contains(a.Messages[3].Text, "handler.go") {
		t.Errorf("tool call %+v", a.Messages[3])
	}
	if !a.StartedAt.Equal(time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)) || !a.UpdatedAt.Equal(time.Date(2026, 11, 3, 9, 20, 0, 0, time.UTC)) {
		t.Errorf("times %v %v", a.StartedAt, a.UpdatedAt)
	}
	if Resume(a) != "" {
		t.Errorf("IDE chats have no CLI resume, got %q", Resume(a))
	}
	b := byID["beadfeed-aaaa-4bbb-8ccc-ddddeeeeffff"]
	if b == nil {
		t.Fatal("chunked-header composer missing")
	}
	if b.Title != "Why is the cart total off by one cent?" {
		t.Errorf("title fallback %q", b.Title)
	}
	u, _, _ := b.Counts()
	if u != 2 || !strings.Contains(b.Messages[len(b.Messages)-1].Text, "1 turn(s)") {
		t.Errorf("chunked composer: %d user, last=%q", u, b.Messages[len(b.Messages)-1].Text)
	}
	if b.Project != "C:\\Users\\dev\\code\\shop-web" {
		t.Errorf("windows cwd %q", b.Project)
	}
}

func TestCursorSnapshotsReadOnly(t *testing.T) {
	path, _ := cursorDB(t)
	before, _ := os.Stat(path)
	time.Sleep(10 * time.Millisecond)
	if _, err := (cursor{}).Snapshots(SnapshotSource{Path: path}); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(path)
	if !after.ModTime().Equal(before.ModTime()) || after.Size() != before.Size() {
		t.Error("state.vscdb was modified")
	}
	if _, err := os.Stat(path + "-wal"); err == nil {
		t.Error("read created a WAL file")
	}
}

func TestCursorSnapshotsNonCursorDB(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.vscdb")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	snaps, err := (cursor{}).Snapshots(SnapshotSource{Path: path})
	if err != nil || len(snaps) != 0 {
		t.Fatalf("empty db: %v %d", err, len(snaps))
	}
}

func TestCursorUserDir(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	home := filepath.Join("x", "home")
	cases := []struct{ goos, want string }{
		{"windows", filepath.Join(home, "AppData", "Roaming", "Cursor", "User")},
		{"darwin", filepath.Join(home, "Library", "Application Support", "Cursor", "User")},
		{"linux", filepath.Join(home, ".config", "Cursor", "User")},
	}
	for _, c := range cases {
		// a non-real home ignores APPDATA / XDG_CONFIG_HOME
		if got := CursorUserDir(c.goos, home, env(map[string]string{"APPDATA": "/elsewhere", "XDG_CONFIG_HOME": "/elsewhere"})); got != c.want {
			t.Errorf("%s: %q want %q", c.goos, got, c.want)
		}
	}
	if real, err := os.UserHomeDir(); err == nil {
		got := CursorUserDir("windows", real, env(map[string]string{"APPDATA": filepath.Join("R", "Roaming")}))
		if got != filepath.Join("R", "Roaming", "Cursor", "User") {
			t.Errorf("APPDATA not honoured for the real home: %q", got)
		}
	}
}

func TestSQLiteReadOnlyDSN(t *testing.T) {
	cases := map[string]string{
		"/home/dev/.config/Cursor/User/globalStorage/state.vscdb":   "file:///home/dev/.config/Cursor/User/globalStorage/state.vscdb?",
		"/Users/dev/Library/Application Support/Cursor/state.vscdb": "file:///Users/dev/Library/Application%20Support/Cursor/state.vscdb?",
		"/tmp/odd?#name/state.vscdb":                                "file:///tmp/odd%3F%23name/state.vscdb?",
	}
	for in, prefix := range cases {
		if got := SQLiteReadOnlyDSN(in); !strings.HasPrefix(got, prefix) || !strings.Contains(got, "mode=ro") {
			t.Errorf("%q -> %q", in, got)
		}
	}
}

func TestWindowsResume(t *testing.T) {
	s := &model.Session{Agent: "claude", ID: "abc", Project: "C:\\Users\\dev\\it's here"}
	if got := Resume(s); got != "Set-Location -LiteralPath 'C:\\Users\\dev\\it''s here'; claude --resume abc" {
		t.Errorf("windows resume %q", got)
	}
	s.Project = "/home/dev/app"
	if got := Resume(s); got != "cd /home/dev/app && claude --resume abc" {
		t.Errorf("posix resume %q", got)
	}
	for p, want := range map[string]bool{"C:\\x": true, "d:/x": true, "\\\\srv\\share": true, "/c/x": false, "C:": false, "1:\\x": false} {
		if IsWindowsPath(p) != want {
			t.Errorf("IsWindowsPath(%q) != %v", p, want)
		}
	}
}

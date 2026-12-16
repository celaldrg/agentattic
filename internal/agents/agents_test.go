package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/celaldrg/agentattic/internal/model"
)

func parseFile(t *testing.T, agent, path string) *model.Session {
	t.Helper()
	a, ok := Get(agent)
	if !ok {
		t.Fatalf("no adapter %s", agent)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := a.Parse(path, b)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return s
}

func kinds(s *model.Session) string {
	var k []string
	for _, m := range s.Messages {
		k = append(k, m.Role+"/"+m.Kind)
	}
	return strings.Join(k, ",")
}

func TestClaude(t *testing.T) {
	s := parseFile(t, "claude", "testdata/claude/-home-dev-code-demo/11111111-2222-4333-8444-555555555555.jsonl")
	if s.ID != "11111111-2222-4333-8444-555555555555" || s.Project != "/home/dev/code/demo" || s.Branch != "main" || s.Model != "claude-sonnet-4-5" {
		t.Fatalf("meta: %+v", s)
	}
	if s.Title != "Fix flaky clock test" {
		t.Errorf("summary line should win as title, got %q", s.Title)
	}
	want := "system/text,user/text,assistant/thinking,assistant/text,assistant/tool_call,tool/tool_result,assistant/text"
	if got := kinds(s); got != want {
		t.Errorf("kinds\n got %s\nwant %s", got, want)
	}
	if s.Messages[4].Tool != "Bash" || !strings.Contains(s.Messages[4].Text, "go test") {
		t.Errorf("tool call: %+v", s.Messages[4])
	}
	if !strings.HasPrefix(s.Messages[5].Text, "[error] --- FAIL") {
		t.Errorf("tool error result: %q", s.Messages[5].Text)
	}
	for _, m := range s.Messages {
		if strings.Contains(m.Text, "sidechain") {
			t.Error("sidechain messages must be skipped")
		}
	}
	if s.StartedAt.IsZero() || !s.UpdatedAt.After(s.StartedAt) {
		t.Errorf("times %v %v", s.StartedAt, s.UpdatedAt)
	}
	if got := Resume(s); got != "cd /home/dev/code/demo && claude --resume 11111111-2222-4333-8444-555555555555" {
		t.Errorf("resume %q", got)
	}
}

func TestClaudeTitleFallbackAndCustomTitle(t *testing.T) {
	a, _ := Get("claude")
	s, _ := a.Parse("x/abc.jsonl", []byte(`{"type":"user","message":{"role":"user","content":"<command-name>/clear</command-name>"}}
{"type":"user","message":{"role":"user","content":"  Port the parser\nto Rust please"}}
`))
	if s.ID != "abc" || s.Title != "Port the parser" {
		t.Errorf("fallback id/title: %q %q", s.ID, s.Title)
	}
	s, _ = a.Parse("x/abc.jsonl", []byte(`{"type":"user","message":{"role":"user","content":"hello"}}
{"type":"custom-title","customTitle":"My named session"}
`))
	if s.Title != "My named session" {
		t.Errorf("custom title: %q", s.Title)
	}
}

func TestClaudeClassify(t *testing.T) {
	a, _ := Get("claude")
	cases := map[string]Class{
		"-home-x/abc.jsonl":                   Index,
		"-home-x/abc/subagents/agent-1.jsonl": BackupOnly,
		"-home-x/notes.txt":                   Ignore,
		"abc.jsonl":                           BackupOnly,
	}
	for rel, want := range cases {
		if got := a.Classify(rel); got != want {
			t.Errorf("%s: got %v want %v", rel, got, want)
		}
	}
}

func TestCodex(t *testing.T) {
	s := parseFile(t, "codex", "testdata/codex/2026/11/02/rollout-2026-11-02T09-00-00-aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee.jsonl")
	if s.ID != "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee" || s.Project != "/home/dev/code/api" || s.Branch != "feat/limits" || s.Model != "gpt-5-codex" || s.Version != "0.63.0" {
		t.Fatalf("meta: %+v", s)
	}
	if s.Title != "Add rate limiting to the API" {
		t.Errorf("title %q", s.Title)
	}
	want := "system/text,user/text,assistant/thinking,assistant/tool_call,tool/tool_result,assistant/text"
	if got := kinds(s); got != want {
		t.Errorf("kinds\n got %s\nwant %s", got, want)
	}
	if s.Messages[4].Text != "no matches" {
		t.Errorf("unwrapped output: %q", s.Messages[4].Text)
	}
	if !strings.Contains(s.Messages[3].Text, "rg limiter") {
		t.Errorf("args: %q", s.Messages[3].Text)
	}
	if got := Resume(s); got != "cd /home/dev/code/api && codex resume aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee" {
		t.Errorf("resume %q", got)
	}
}

func TestCodexLegacy(t *testing.T) {
	s := parseFile(t, "codex", "testdata/codex-legacy/rollout-2025-05-01-legacy.jsonl")
	if s.ID != "legacy-0001" || s.Title != "Rename the package" || len(s.Messages) != 2 {
		t.Fatalf("legacy: id=%q title=%q msgs=%d", s.ID, s.Title, len(s.Messages))
	}
	if s.StartedAt.Year() != 2025 {
		t.Errorf("legacy start %v", s.StartedAt)
	}
}

func TestCodexIDFromName(t *testing.T) {
	if got := codexIDFromName("/x/rollout-2026-01-01T00-00-00-aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee.jsonl"); got != "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee" {
		t.Error(got)
	}
	if got := codexIDFromName("/x/rollout-short.jsonl"); got != "rollout-short" {
		t.Error(got)
	}
}

func TestGemini(t *testing.T) {
	s := parseFile(t, "gemini", "testdata/gemini/web/chats/session-2026-11-03T12-00-abcd1234.json")
	if s.ID != "abcd1234-0000-4000-8000-000000000001" || s.Project != "/home/dev/code/web" || s.Model != "gemini-2.5-pro" {
		t.Fatalf("meta %+v", s)
	}
	want := "user/text,assistant/thinking,assistant/text,assistant/tool_call,tool/tool_result,system/text,assistant/text"
	if got := kinds(s); got != want {
		t.Errorf("kinds\n got %s\nwant %s", got, want)
	}
	if s.Messages[4].Text != "export const theme = {}" {
		t.Errorf("tool result %q", s.Messages[4].Text)
	}
	if s.Messages[6].Text != "Dark mode added." {
		t.Errorf("parts content %q", s.Messages[6].Text)
	}
	if s.UpdatedAt.Minute() != 5 {
		t.Errorf("lastUpdated %v", s.UpdatedAt)
	}
}

func TestGeminiWithoutProjectRoot(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "h", "chats", "session-1.json")
	os.MkdirAll(filepath.Dir(p), 0o755)
	a, _ := Get("gemini")
	s, err := a.Parse(p, []byte(`{"sessionId":"s1","projectHash":"ffffffffffffffffffff","messages":[{"type":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if s.Project != "gemini:ffffffffffff" {
		t.Errorf("project %q", s.Project)
	}
	if got := Resume(s); got != "gemini --resume s1" {
		t.Errorf("resume without dir %q", got)
	}
	if _, err := a.Parse(p, []byte("{not json")); err == nil {
		t.Error("want error for broken JSON")
	}
}

func TestShellQuote(t *testing.T) {
	cases := map[string]string{
		"/home/dev/code":    "/home/dev/code",
		"/home/dev/my code": "'/home/dev/my code'",
		"it's":              "'it'\\''s'",
		"":                  "''",
	}
	for in, want := range cases {
		if got := ShellQuote(in); got != want {
			t.Errorf("ShellQuote(%q)=%q want %q", in, got, want)
		}
	}
}

func TestClipKeepsUTF8(t *testing.T) {
	s := strings.Repeat("ğ", maxBlock) // 2 bytes each
	c := clip(s)
	if !strings.HasSuffix(c, "raw backup]") || !strings.HasPrefix(c, "ğğ") {
		t.Fatal("clip marker missing")
	}
	if strings.ContainsRune(c, '�') {
		t.Fatal("clip split a rune")
	}
}

func TestTitleFrom(t *testing.T) {
	long := strings.Repeat("word ", 40)
	if got := titleFrom(long); len([]rune(got)) > 90 || !strings.HasSuffix(got, "…") {
		t.Errorf("long title %q", got)
	}
}

func TestEnvOverrides(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "/opt/claude")
	t.Setenv("CODEX_HOME", "/opt/codex")
	c, _ := Get("claude")
	if r := c.Roots("/home/x"); r[0].Path != filepath.Join("/opt/claude", "projects") {
		t.Error(r)
	}
	x, _ := Get("codex")
	if r := x.Roots("/home/x"); r[0].Path != filepath.Join("/opt/codex", "sessions") {
		t.Error(r)
	}
}

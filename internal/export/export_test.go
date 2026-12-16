package export

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/celaldrg/agentattic/internal/model"
	"github.com/celaldrg/agentattic/internal/store"
)

var row = store.SessionRow{Key: "claude:s1", Agent: "claude", ID: "s1", Project: "/home/dev/code/app", Title: "Fix | pipes", Tags: []string{"bug"}, StartedAt: "2026-11-01T10:00:00Z", SourcePath: "/src", VaultPath: "claude/x"}

func msgs() []model.Message {
	at := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	return []model.Message{
		{Seq: 0, Role: "user", Kind: "text", Text: "deploy with dev@example.com", Time: at},
		{Seq: 1, Role: "assistant", Kind: "thinking", Text: "plan"},
		{Seq: 2, Role: "assistant", Kind: "tool_call", Tool: "Bash", Text: "echo ```nested```"},
		{Seq: 3, Role: "tool", Kind: "tool_result", Text: "ok"},
		{Seq: 4, Role: "assistant", Kind: "text", Text: "done"},
	}
}

func TestMarkdown(t *testing.T) {
	var b bytes.Buffer
	if err := Markdown(&b, row, msgs(), Options{IncludeTools: true, Resume: "claude --resume s1"}); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{"# Fix | pipes", "| Project | /home/dev/code/app |", "| Tags | bug |", "### 🧑 User · 2026-11-01 10:00:00 UTC", "🔧 Bash", "````\necho", "claude --resume s1", "dev@example.com"} {
		if !strings.Contains(out, want) {
			t.Errorf("markdown missing %q\n%s", want, out)
		}
	}
	if strings.Contains(out, "plan") {
		t.Error("thinking should be excluded by default")
	}
}

func TestMarkdownWithoutToolsRedacted(t *testing.T) {
	var b bytes.Buffer
	Markdown(&b, row, msgs(), Options{Redact: true})
	out := b.String()
	if strings.Contains(out, "Bash") || strings.Contains(out, "dev@example.com") {
		t.Errorf("tools or email leaked:\n%s", out)
	}
	if !strings.Contains(out, "[REDACTED:email]") {
		t.Error("redaction marker missing")
	}
}

func TestJSON(t *testing.T) {
	var b bytes.Buffer
	if err := JSON(&b, row, msgs(), Options{IncludeTools: true, Thinking: true, Redact: true}); err != nil {
		t.Fatal(err)
	}
	var d Document
	if err := json.Unmarshal(b.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if d.Format != "agentattic.session.v1" || len(d.Messages) != 5 || !d.Redacted {
		t.Errorf("doc %+v", d)
	}
	if d.Session.SourcePath != "" || d.Session.VaultPath != "" {
		t.Error("local paths must be dropped from redacted exports")
	}
}

func TestFence(t *testing.T) {
	if f := fence("a ```` b"); !strings.HasPrefix(f, "`````\n") {
		t.Errorf("fence %q", f)
	}
}

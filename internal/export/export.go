// Package export renders sessions as Markdown or JSON.
package export

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/celaldrg/agentattic/internal/model"
	"github.com/celaldrg/agentattic/internal/redact"
	"github.com/celaldrg/agentattic/internal/store"
)

// Options control rendering.
type Options struct {
	Redact       bool // mask secrets and e-mail addresses
	IncludeTools bool // include tool calls and results
	Thinking     bool // include reasoning blocks
	Resume       string
}

// Document is the JSON export shape.
type Document struct {
	Format   string           `json:"format"`
	Session  store.SessionRow `json:"session"`
	Resume   string           `json:"resume_command,omitempty"`
	Messages []model.Message  `json:"messages"`
	Redacted bool             `json:"redacted"`
}

func filter(msgs []model.Message, o Options) []model.Message {
	out := make([]model.Message, 0, len(msgs))
	for _, m := range msgs {
		if !o.IncludeTools && (m.Kind == model.KindToolCall || m.Kind == model.KindToolResult) {
			continue
		}
		if !o.Thinking && m.Kind == model.KindThinking {
			continue
		}
		if o.Redact {
			m.Text = redact.String(m.Text)
		}
		out = append(out, m)
	}
	return out
}

// JSON writes the session as a JSON document.
func JSON(w io.Writer, s store.SessionRow, msgs []model.Message, o Options) error {
	if o.Redact {
		s.Project = redact.String(s.Project)
		s.Title = redact.String(s.Title)
		s.SourcePath, s.VaultPath = "", ""
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(Document{Format: "agentattic.session.v1", Session: s, Resume: o.Resume, Messages: filter(msgs, o), Redacted: o.Redact})
}

// Markdown writes a readable transcript.
func Markdown(w io.Writer, s store.SessionRow, msgs []model.Message, o Options) error {
	title := s.Title
	if title == "" {
		title = "Untitled session"
	}
	if o.Redact {
		title = redact.String(title)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", title)
	row := func(k, v string) {
		if v != "" {
			if o.Redact {
				v = redact.String(v)
			}
			fmt.Fprintf(&b, "| %s | %s |\n", k, strings.ReplaceAll(v, "|", "\\|"))
		}
	}
	b.WriteString("| | |\n|---|---|\n")
	row("Agent", s.Agent)
	row("Session", s.ID)
	row("Project", s.Project)
	row("Branch", s.Branch)
	row("Model", s.Model)
	row("Started", s.StartedAt)
	row("Last activity", s.UpdatedAt)
	if len(s.Tags) > 0 {
		row("Tags", strings.Join(s.Tags, ", "))
	}
	if o.Resume != "" {
		row("Resume", "`"+o.Resume+"`")
	}
	b.WriteString("\n")
	for _, m := range filter(msgs, o) {
		when := ""
		if !m.Time.IsZero() {
			when = " · " + m.Time.UTC().Format(time.DateTime) + " UTC"
		}
		switch m.Kind {
		case model.KindToolCall:
			fmt.Fprintf(&b, "<details><summary>🔧 %s%s</summary>\n\n%s\n\n</details>\n\n", m.Tool, when, fence(m.Text))
		case model.KindToolResult:
			fmt.Fprintf(&b, "<details><summary>↳ result%s</summary>\n\n%s\n\n</details>\n\n", when, fence(m.Text))
		case model.KindThinking:
			fmt.Fprintf(&b, "<details><summary>💭 thinking%s</summary>\n\n%s\n\n</details>\n\n", when, quote(m.Text))
		default:
			who := map[string]string{model.RoleUser: "🧑 User", model.RoleAssistant: "🤖 Assistant", model.RoleSystem: "⚙️ System"}[m.Role]
			if who == "" {
				who = m.Role
			}
			fmt.Fprintf(&b, "### %s%s\n\n%s\n\n", who, when, m.Text)
		}
	}
	b.WriteString("---\n*Exported with agentattic*\n")
	_, err := io.WriteString(w, b.String())
	return err
}

// fence wraps text in a code fence longer than any backtick run inside it.
func fence(s string) string {
	longest, run := 0, 0
	for _, r := range s {
		if r == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	f := strings.Repeat("`", max(3, longest+1))
	return f + "\n" + s + "\n" + f
}

func quote(s string) string {
	return "> " + strings.ReplaceAll(s, "\n", "\n> ")
}

package agents

import (
	"bufio"
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/celaldrg/agentattic/internal/model"
)

// Claude Code keeps one JSONL file per session under
// ~/.claude/projects/<encoded-cwd>/<session-id>.jsonl and, by default,
// deletes them after cleanupPeriodDays (30) days.
type claude struct{}

func init() { register(claude{}) }

func (claude) Name() string        { return "claude" }
func (claude) DisplayName() string { return "Claude Code" }

func (claude) Roots(home string) []Root {
	base := filepath.Join(home, ".claude")
	if d := envDir("CLAUDE_CONFIG_DIR"); d != "" {
		base = d
	}
	return []Root{{Agent: "claude", Label: "projects", Path: filepath.Join(base, "projects")}}
}

func (claude) Classify(rel string) Class {
	if !strings.HasSuffix(rel, ".jsonl") {
		return Ignore
	}
	parts := strings.Split(rel, "/")
	if len(parts) == 2 {
		return Index
	}
	// <project>/<session>/subagents/agent-*.jsonl and other nested logs
	return BackupOnly
}

type claudeLine struct {
	Type        string          `json:"type"`
	SessionID   string          `json:"sessionId"`
	Cwd         string          `json:"cwd"`
	GitBranch   string          `json:"gitBranch"`
	Version     string          `json:"version"`
	Timestamp   string          `json:"timestamp"`
	IsMeta      bool            `json:"isMeta"`
	IsSidechain bool            `json:"isSidechain"`
	Summary     string          `json:"summary"`
	CustomTitle string          `json:"customTitle"`
	Message     json.RawMessage `json:"message"`
}

type claudeMsg struct {
	Role    string          `json:"role"`
	Model   string          `json:"model"`
	Content json.RawMessage `json:"content"`
}

type claudeBlock struct {
	Type     string          `json:"type"`
	Text     string          `json:"text"`
	Thinking string          `json:"thinking"`
	Name     string          `json:"name"`
	Input    json.RawMessage `json:"input"`
	Content  json.RawMessage `json:"content"`
	IsError  bool            `json:"is_error"`
}

func (claude) Parse(src string, data []byte) (*model.Session, error) {
	s := &model.Session{Agent: "claude", ID: stem(src)}
	var summary, custom, firstPrompt string
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 1<<20), 256<<20)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var l claudeLine
		if json.Unmarshal(line, &l) != nil {
			continue // tolerate partially written lines
		}
		switch l.Type {
		case "summary":
			if l.Summary != "" {
				summary = l.Summary
			}
			continue
		case "custom-title":
			if l.CustomTitle != "" {
				custom = l.CustomTitle
			}
			continue
		case "user", "assistant":
		default:
			continue
		}
		if l.SessionID != "" {
			s.ID = l.SessionID
		}
		if l.Cwd != "" && s.Project == "" {
			s.Project = l.Cwd
		}
		if l.GitBranch != "" {
			s.Branch = l.GitBranch
		}
		if l.Version != "" {
			s.Version = l.Version
		}
		if l.IsSidechain {
			continue
		}
		var m claudeMsg
		if json.Unmarshal(l.Message, &m) != nil {
			continue
		}
		if m.Model != "" && !strings.HasPrefix(m.Model, "<") {
			s.Model = m.Model
		}
		ts := parseTime(l.Timestamp)
		role := model.RoleAssistant
		if l.Type == "user" {
			role = model.RoleUser
		}
		if l.IsMeta {
			role = model.RoleSystem
		}
		var str string
		if json.Unmarshal(m.Content, &str) == nil {
			if role == model.RoleUser && isNoise(str) {
				role = model.RoleSystem
			}
			if role == model.RoleUser && firstPrompt == "" {
				firstPrompt = str
			}
			s.Add(model.Message{Role: role, Kind: model.KindText, Time: ts, Text: clip(str)})
			continue
		}
		var blocks []claudeBlock
		if json.Unmarshal(m.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			switch b.Type {
			case "text":
				r := role
				if r == model.RoleUser && isNoise(b.Text) {
					r = model.RoleSystem
				}
				if r == model.RoleUser && firstPrompt == "" {
					firstPrompt = b.Text
				}
				s.Add(model.Message{Role: r, Kind: model.KindText, Time: ts, Text: clip(b.Text)})
			case "thinking":
				s.Add(model.Message{Role: model.RoleAssistant, Kind: model.KindThinking, Time: ts, Text: clip(b.Thinking)})
			case "tool_use":
				s.Add(model.Message{Role: model.RoleAssistant, Kind: model.KindToolCall, Tool: b.Name, Time: ts, Text: clip(compactJSON(b.Input))})
			case "tool_result":
				t := textOf(b.Content)
				if b.IsError {
					t = "[error] " + t
				}
				s.Add(model.Message{Role: model.RoleTool, Kind: model.KindToolResult, Time: ts, Text: clip(t)})
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	switch {
	case custom != "":
		s.Title = custom
	case summary != "":
		s.Title = summary
	default:
		s.Title = titleFrom(firstPrompt)
	}
	return s, nil
}

func (claude) ResumeCommand(s *model.Session) string {
	return withCd(s.Project, "claude --resume "+ShellQuote(s.ID))
}

package agents

import (
	"bufio"
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/celaldrg/agentattic/internal/model"
)

// Codex CLI writes ~/.codex/sessions/YYYY/MM/DD/rollout-<ts>-<uuid>.jsonl.
// Both the current envelope format ({"type","payload"}) and the older flat
// format (first line holds "id"/"instructions") are understood.
type codex struct{}

func init() { register(codex{}) }

func (codex) Name() string        { return "codex" }
func (codex) DisplayName() string { return "Codex CLI" }

func (codex) Roots(home string) []Root {
	base := filepath.Join(home, ".codex")
	if d := envDir("CODEX_HOME"); d != "" {
		base = d
	}
	return []Root{
		{Agent: "codex", Label: "sessions", Path: filepath.Join(base, "sessions")},
		{Agent: "codex", Label: "archived_sessions", Path: filepath.Join(base, "archived_sessions")},
	}
}

func (codex) Classify(rel string) Class {
	if strings.HasSuffix(rel, ".jsonl") && strings.HasPrefix(filepath.Base(rel), "rollout-") {
		return Index
	}
	return Ignore
}

type codexEnvelope struct {
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
	// legacy first line
	ID           string `json:"id"`
	Instructions string `json:"instructions"`
}

type codexItem struct {
	Type      string          `json:"type"`
	Role      string          `json:"role"`
	Content   json.RawMessage `json:"content"`
	Summary   json.RawMessage `json:"summary"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
	Input     json.RawMessage `json:"input"`
	Output    json.RawMessage `json:"output"`
	Action    json.RawMessage `json:"action"`
	// session_meta / turn_context
	ID         string `json:"id"`
	Cwd        string `json:"cwd"`
	CLIVersion string `json:"cli_version"`
	Model      string `json:"model"`
	Git        *struct {
		Branch string `json:"branch"`
	} `json:"git"`
}

func (codex) Parse(src string, data []byte) (*model.Session, error) {
	s := &model.Session{Agent: "codex", ID: codexIDFromName(src)}
	var firstPrompt string
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 1<<20), 256<<20)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var env codexEnvelope
		if json.Unmarshal(line, &env) != nil {
			continue
		}
		ts := parseTime(env.Timestamp)
		var it codexItem
		switch {
		case len(env.Payload) > 0:
			if json.Unmarshal(env.Payload, &it) != nil {
				continue
			}
		case env.ID != "" && env.Type == "":
			s.ID = env.ID
			if t := parseTime(env.Timestamp); !t.IsZero() {
				s.StartedAt = t
			}
			continue
		default:
			if json.Unmarshal(line, &it) != nil {
				continue
			}
			env.Type = "response_item"
		}
		switch env.Type {
		case "session_meta":
			if it.ID != "" {
				s.ID = it.ID
			}
			s.Project = it.Cwd
			s.Version = it.CLIVersion
			if it.Git != nil {
				s.Branch = it.Git.Branch
			}
			if !ts.IsZero() && s.StartedAt.IsZero() {
				s.StartedAt = ts
			}
		case "turn_context":
			if it.Model != "" {
				s.Model = it.Model
			}
			if it.Cwd != "" && s.Project == "" {
				s.Project = it.Cwd
			}
		case "response_item":
			switch it.Type {
			case "message":
				text := textOf(it.Content)
				role := model.RoleAssistant
				switch it.Role {
				case "user":
					role = model.RoleUser
					if isNoise(text) {
						role = model.RoleSystem
					} else if firstPrompt == "" {
						firstPrompt = text
					}
				case "developer", "system":
					role = model.RoleSystem
				}
				s.Add(model.Message{Role: role, Kind: model.KindText, Time: ts, Text: clip(text)})
			case "reasoning":
				s.Add(model.Message{Role: model.RoleAssistant, Kind: model.KindThinking, Time: ts, Text: clip(textOf(it.Summary))})
			case "function_call", "custom_tool_call", "local_shell_call":
				args := compactJSON(it.Arguments)
				if args == "" {
					args = compactJSON(it.Input)
				}
				if args == "" {
					args = compactJSON(it.Action)
				}
				name := it.Name
				if name == "" {
					name = "shell"
				}
				s.Add(model.Message{Role: model.RoleAssistant, Kind: model.KindToolCall, Tool: name, Time: ts, Text: clip(args)})
			case "function_call_output", "custom_tool_call_output", "local_shell_call_output":
				out := codexOutput(it.Output)
				s.Add(model.Message{Role: model.RoleTool, Kind: model.KindToolResult, Time: ts, Text: clip(out)})
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	s.Title = titleFrom(firstPrompt)
	return s, nil
}

// codexOutput unwraps outputs that are JSON strings containing {"output": ...}.
func codexOutput(raw json.RawMessage) string {
	var str string
	if json.Unmarshal(raw, &str) == nil {
		var inner struct {
			Output string `json:"output"`
		}
		if strings.HasPrefix(strings.TrimSpace(str), "{") && json.Unmarshal([]byte(str), &inner) == nil && inner.Output != "" {
			return inner.Output
		}
		return str
	}
	return textOf(raw)
}

// codexIDFromName extracts the trailing UUID from rollout-<ts>-<uuid>.jsonl.
func codexIDFromName(p string) string {
	n := stem(p)
	if len(n) >= 36 {
		cand := n[len(n)-36:]
		if strings.Count(cand, "-") == 4 {
			return cand
		}
	}
	return n
}

func (codex) ResumeCommand(s *model.Session) string {
	return withCd(s.Project, "codex resume "+ShellQuote(s.ID))
}

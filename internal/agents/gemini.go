package agents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/celaldrg/agentattic/internal/model"
)

// Gemini CLI checkpoints chats as JSON under
// ~/.gemini/tmp/<project>/chats/session-*.json.
type gemini struct{}

func init() { register(gemini{}) }

func (gemini) Name() string        { return "gemini" }
func (gemini) DisplayName() string { return "Gemini CLI" }

func (gemini) Roots(home string) []Root {
	return []Root{{Agent: "gemini", Label: "tmp", Path: filepath.Join(home, ".gemini", "tmp")}}
}

func (gemini) Classify(rel string) Class {
	parts := strings.Split(rel, "/")
	if len(parts) == 3 && parts[1] == "chats" && strings.HasSuffix(parts[2], ".json") {
		return Index
	}
	return Ignore
}

type geminiFile struct {
	SessionID   string          `json:"sessionId"`
	ProjectHash string          `json:"projectHash"`
	StartTime   string          `json:"startTime"`
	LastUpdated string          `json:"lastUpdated"`
	Messages    []geminiMessage `json:"messages"`
}

type geminiMessage struct {
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"`
	Content   json.RawMessage `json:"content"`
	Model     string          `json:"model"`
	Thoughts  []struct {
		Subject     string `json:"subject"`
		Description string `json:"description"`
	} `json:"thoughts"`
	ToolCalls []struct {
		Name   string          `json:"name"`
		Args   json.RawMessage `json:"args"`
		Result json.RawMessage `json:"result"`
		Status string          `json:"status"`
	} `json:"toolCalls"`
}

func (gemini) Parse(src string, data []byte) (*model.Session, error) {
	var f geminiFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	s := &model.Session{Agent: "gemini", ID: f.SessionID}
	if s.ID == "" {
		s.ID = stem(src)
	}
	s.Project = geminiProjectRoot(src)
	if s.Project == "" && f.ProjectHash != "" {
		s.Project = "gemini:" + f.ProjectHash[:min(12, len(f.ProjectHash))]
	}
	s.StartedAt = parseTime(f.StartTime)
	var firstPrompt string
	for _, m := range f.Messages {
		ts := parseTime(m.Timestamp)
		text := textOf(m.Content)
		switch m.Type {
		case "user":
			role := model.RoleUser
			if isNoise(text) {
				role = model.RoleSystem
			} else if firstPrompt == "" {
				firstPrompt = text
			}
			s.Add(model.Message{Role: role, Kind: model.KindText, Time: ts, Text: clip(text)})
		case "gemini", "model":
			if m.Model != "" {
				s.Model = m.Model
			}
			for _, th := range m.Thoughts {
				s.Add(model.Message{Role: model.RoleAssistant, Kind: model.KindThinking, Time: ts, Text: clip(strings.TrimSpace(th.Subject + "\n" + th.Description))})
			}
			s.Add(model.Message{Role: model.RoleAssistant, Kind: model.KindText, Time: ts, Text: clip(text)})
			for _, tc := range m.ToolCalls {
				s.Add(model.Message{Role: model.RoleAssistant, Kind: model.KindToolCall, Tool: tc.Name, Time: ts, Text: clip(compactJSON(tc.Args))})
				if r := geminiResult(tc.Result); r != "" {
					s.Add(model.Message{Role: model.RoleTool, Kind: model.KindToolResult, Time: ts, Text: clip(r)})
				}
			}
		default: // info, error, warning
			s.Add(model.Message{Role: model.RoleSystem, Kind: model.KindText, Time: ts, Text: clip(text)})
		}
	}
	if t := parseTime(f.LastUpdated); t.After(s.UpdatedAt) {
		s.UpdatedAt = t
	}
	s.Title = titleFrom(firstPrompt)
	return s, nil
}

// geminiResult digs the output text out of functionResponse parts.
func geminiResult(raw json.RawMessage) string {
	var parts []struct {
		FunctionResponse struct {
			Response json.RawMessage `json:"response"`
		} `json:"functionResponse"`
	}
	if json.Unmarshal(raw, &parts) == nil && len(parts) > 0 && len(parts[0].FunctionResponse.Response) > 0 {
		var out []string
		for _, p := range parts {
			out = append(out, textOf(p.FunctionResponse.Response))
		}
		return strings.Join(out, "\n")
	}
	return textOf(raw)
}

// geminiProjectRoot reads the .project_root marker newer Gemini CLI versions
// write next to the chats directory.
func geminiProjectRoot(src string) string {
	b, err := os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(src)), ".project_root"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func (gemini) ResumeCommand(s *model.Session) string {
	dir := s.Project
	if strings.HasPrefix(dir, "gemini:") {
		dir = ""
	}
	return withCd(dir, "gemini --resume "+ShellQuote(s.ID))
}

func envDir(name string) string { return strings.TrimSpace(os.Getenv(name)) }

// Package model holds the agent-neutral session shape every adapter produces.
package model

import "time"

// Role of a message author.
const (
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleTool      = "tool"
	RoleSystem    = "system"
)

// Kind of message content.
const (
	KindText       = "text"
	KindThinking   = "thinking"
	KindToolCall   = "tool_call"
	KindToolResult = "tool_result"
	KindSummary    = "summary"
)

// Session is one coding-agent conversation, normalised across agents.
type Session struct {
	Agent     string    `json:"agent"`
	ID        string    `json:"id"`
	Project   string    `json:"project"`
	Title     string    `json:"title"`
	Branch    string    `json:"branch,omitempty"`
	Model     string    `json:"model,omitempty"`
	Version   string    `json:"version,omitempty"`
	StartedAt time.Time `json:"started_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Messages  []Message `json:"messages"`
}

// Message is one normalised turn or content block.
type Message struct {
	Seq  int       `json:"seq"`
	Role string    `json:"role"`
	Kind string    `json:"kind"`
	Tool string    `json:"tool,omitempty"`
	Time time.Time `json:"time,omitempty"`
	Text string    `json:"text"`
}

// Key is the globally unique identifier of a session inside the vault.
func (s *Session) Key() string { return s.Agent + ":" + s.ID }

// Add appends a message, assigning its sequence number and skipping empty text.
func (s *Session) Add(m Message) {
	if m.Text == "" && m.Kind != KindToolCall {
		return
	}
	m.Seq = len(s.Messages)
	s.Messages = append(s.Messages, m)
	if !m.Time.IsZero() {
		if s.StartedAt.IsZero() || m.Time.Before(s.StartedAt) {
			s.StartedAt = m.Time
		}
		if m.Time.After(s.UpdatedAt) {
			s.UpdatedAt = m.Time
		}
	}
}

// Counts returns user-authored, assistant and tool message counts.
func (s *Session) Counts() (user, assistant, tools int) {
	for _, m := range s.Messages {
		switch {
		case m.Role == RoleUser && m.Kind == KindText:
			user++
		case m.Role == RoleAssistant && m.Kind == KindText:
			assistant++
		case m.Kind == KindToolCall:
			tools++
		}
	}
	return
}

package agents

import (
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"
)

const maxBlock = 64 << 10 // cap a single indexed block at 64 KiB

func clip(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxBlock {
		return s
	}
	cut := maxBlock
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "\n… [truncated by agentattic index; full text is in the raw backup]"
}

func parseTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	for _, f := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05"} {
		if t, err := time.Parse(f, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// compactJSON renders tool inputs as short, readable JSON.
func compactJSON(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return string(raw)
	}
	b, _ := json.MarshalIndent(v, "", "  ")
	return string(b)
}

// textOf flattens content that may be a string, a list of blocks with
// "text" fields, or nested content arrays.
func textOf(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var arr []json.RawMessage
	if json.Unmarshal(raw, &arr) == nil {
		var parts []string
		for _, el := range arr {
			if t := textOf(el); t != "" {
				parts = append(parts, t)
			}
		}
		return strings.Join(parts, "\n")
	}
	var obj struct {
		Text    *string         `json:"text"`
		Content json.RawMessage `json:"content"`
		Output  json.RawMessage `json:"output"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		if obj.Text != nil {
			return *obj.Text
		}
		if len(obj.Content) > 0 {
			return textOf(obj.Content)
		}
		if len(obj.Output) > 0 {
			return textOf(obj.Output)
		}
	}
	return ""
}

// titleFrom picks a one-line title from the first meaningful prompt.
func titleFrom(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > 90 {
		r := []rune(s)
		s = strings.TrimSpace(string(r[:88])) + "…"
	}
	return s
}

// isNoise reports injected scaffolding that should not become a title.
func isNoise(s string) bool {
	t := strings.TrimSpace(s)
	for _, p := range []string{"<command-", "<local-command", "Caveat:", "<environment_context>", "<user_instructions>", "# AGENTS.md", "<system-reminder>", "[Request interrupted"} {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return t == ""
}

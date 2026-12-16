// Package agents knows where each coding agent keeps its transcripts and how
// to turn a transcript file into a model.Session.
package agents

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/celaldrg/agentattic/internal/model"
)

// Root is one directory tree an agent writes transcripts into.
type Root struct {
	Agent string // adapter name
	Label string // stable short label used inside the vault, e.g. "projects"
	Path  string // absolute directory
}

// Class says what to do with a file found under a root.
type Class int

const (
	Ignore     Class = iota // not a transcript
	BackupOnly              // keep a raw copy, but do not index (e.g. subagent side-chains)
	Index                   // keep a raw copy and index it as a session
)

// Adapter describes one coding agent.
type Adapter interface {
	Name() string
	DisplayName() string
	// Roots lists transcript directories for a given home directory.
	Roots(home string) []Root
	// Classify decides how a file (slash-separated path relative to its root) is handled.
	Classify(rel string) Class
	// Parse converts raw transcript bytes into a session. srcPath is the
	// original location and may be used for fallbacks such as the ID.
	Parse(srcPath string, data []byte) (*model.Session, error)
	// ResumeCommand returns the shell command that reopens the session.
	ResumeCommand(s *model.Session) string
}

var registry = map[string]Adapter{}

func register(a Adapter) { registry[a.Name()] = a }

// All returns every adapter sorted by name.
func All() []Adapter {
	out := make([]Adapter, 0, len(registry))
	for _, a := range registry {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out
}

// Get returns an adapter by name.
func Get(name string) (Adapter, bool) {
	a, ok := registry[name]
	return a, ok
}

// Resume returns the resume command for a session, or "" when unknown.
func Resume(s *model.Session) string {
	if a, ok := registry[s.Agent]; ok {
		return a.ResumeCommand(s)
	}
	return ""
}

// ShellQuote quotes a string for POSIX shells.
func ShellQuote(s string) string {
	if s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./:@%+=,~", r))
	}) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

// withCd prefixes cmd with a change of directory. Windows paths (drive
// letter or UNC) get PowerShell syntax, everything else POSIX shell syntax,
// so the command matches the machine the session was recorded on.
func withCd(dir, cmd string) string {
	if dir == "" {
		return cmd
	}
	if IsWindowsPath(dir) {
		return "Set-Location -LiteralPath " + PowerShellQuote(dir) + "; " + cmd
	}
	return "cd " + ShellQuote(dir) + " && " + cmd
}

// IsWindowsPath reports whether p looks like C:\x, C:/x or \\server\share.
func IsWindowsPath(p string) bool {
	if len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') {
		c := p[0] | 0x20
		return c >= 'a' && c <= 'z'
	}
	return strings.HasPrefix(p, "\\\\")
}

// PowerShellQuote returns a single-quoted PowerShell literal.
func PowerShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func stem(p string) string {
	b := filepath.Base(p)
	return strings.TrimSuffix(b, filepath.Ext(b))
}

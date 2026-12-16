// Package config resolves where agentattic keeps its data and reads agent
// settings that matter for backups.
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
)

// DataDir returns the vault directory: $AGENTATTIC_DATA, else the platform
// data directory (XDG on Linux, Application Support on macOS, LocalAppData
// on Windows).
func DataDir(home string) string {
	if d := os.Getenv("AGENTATTIC_DATA"); d != "" {
		return d
	}
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "agentattic")
	case "windows":
		if d := os.Getenv("LOCALAPPDATA"); d != "" {
			return filepath.Join(d, "agentattic")
		}
		return filepath.Join(home, "AppData", "Local", "agentattic")
	default:
		if d := os.Getenv("XDG_DATA_HOME"); d != "" {
			return filepath.Join(d, "agentattic")
		}
		return filepath.Join(home, ".local", "share", "agentattic")
	}
}

// Home returns the home directory to scan.
func Home() string {
	if h := os.Getenv("AGENTATTIC_HOME"); h != "" {
		return h
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return h
}

// ClaudeRetentionDays returns Claude Code's cleanupPeriodDays from
// ~/.claude/settings.json (default 30) and whether it was set explicitly.
func ClaudeRetentionDays(home string) (days int, explicit bool) {
	base := filepath.Join(home, ".claude")
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		base = d
	}
	b, err := os.ReadFile(filepath.Join(base, "settings.json"))
	if err != nil {
		return 30, false
	}
	var s struct {
		CleanupPeriodDays *int `json:"cleanupPeriodDays"`
	}
	if json.Unmarshal(b, &s) != nil || s.CleanupPeriodDays == nil {
		return 30, false
	}
	return *s.CleanupPeriodDays, true
}

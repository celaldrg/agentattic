package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDataDirOverride(t *testing.T) {
	t.Setenv("AGENTATTIC_DATA", "/tmp/x")
	if DataDir("/home/dev") != "/tmp/x" {
		t.Error("AGENTATTIC_DATA ignored")
	}
}

func TestClaudeRetention(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	if d, ex := ClaudeRetentionDays(home); d != 30 || ex {
		t.Errorf("default %d %v", d, ex)
	}
	os.MkdirAll(filepath.Join(home, ".claude"), 0o755)
	os.WriteFile(filepath.Join(home, ".claude", "settings.json"), []byte(`{"cleanupPeriodDays": 99999}`), 0o644)
	if d, ex := ClaudeRetentionDays(home); d != 99999 || !ex {
		t.Errorf("explicit %d %v", d, ex)
	}
}

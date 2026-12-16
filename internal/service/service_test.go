package service

import (
	"strings"
	"testing"
)

func TestFor(t *testing.T) {
	for _, goos := range []string{"linux", "darwin", "windows"} {
		u, err := For(goos, "/opt/bin/agentattic", "/home/dev")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(u.Content, "agentattic") || !strings.Contains(u.Content, "watch") || u.Path == "" || u.Enable == "" {
			t.Errorf("%s: %+v", goos, u)
		}
	}
	if _, err := For("plan9", "x", "/"); err == nil {
		t.Error("unsupported OS should error")
	}
	u, _ := For("darwin", "/a&b/agentattic", "/h")
	if !strings.Contains(u.Content, "/a&amp;b/agentattic") {
		t.Error("plist must escape paths")
	}
}

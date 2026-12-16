// Package service renders login-service definitions that keep
// "agentattic watch" running in the background.
package service

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Unit is a service file and how to enable it.
type Unit struct {
	Path, Content, Enable string
}

const systemd = "[Unit]\nDescription=agentattic: back up coding-agent sessions before they are deleted\n\n[Service]\nExecStart=%s watch\nRestart=on-failure\nNice=10\n\n[Install]\nWantedBy=default.target\n"

const launchd = "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<!DOCTYPE plist PUBLIC \"-//Apple//DTD PLIST 1.0//EN\" \"http://www.apple.com/DTDs/PropertyList-1.0.dtd\">\n<plist version=\"1.0\">\n<dict>\n  <key>Label</key><string>dev.agentattic.watch</string>\n  <key>ProgramArguments</key><array><string>%s</string><string>watch</string></array>\n  <key>RunAtLoad</key><true/>\n  <key>KeepAlive</key><true/>\n  <key>ProcessType</key><string>Background</string>\n</dict>\n</plist>\n"

// For returns the unit for an OS.
func For(goos, exe, home string) (Unit, error) {
	switch goos {
	case "linux":
		return Unit{
			Path:    filepath.Join(home, ".config", "systemd", "user", "agentattic.service"),
			Content: fmt.Sprintf(systemd, exe),
			Enable:  "systemctl --user daemon-reload && systemctl --user enable --now agentattic",
		}, nil
	case "darwin":
		return Unit{
			Path:    filepath.Join(home, "Library", "LaunchAgents", "dev.agentattic.watch.plist"),
			Content: fmt.Sprintf(launchd, xmlEscape(exe)),
			Enable:  "launchctl load -w ~/Library/LaunchAgents/dev.agentattic.watch.plist",
		}, nil
	case "windows":
		return Unit{
			Path:    filepath.Join(home, "AppData", "Roaming", "Microsoft", "Windows", "Start Menu", "Programs", "Startup", "agentattic-watch.cmd"),
			Content: fmt.Sprintf("@echo off\r\nstart \"\" /min \"%s\" watch\r\n", exe),
			Enable:  "sign out and back in, or run the .cmd file once",
		}, nil
	}
	return Unit{}, fmt.Errorf("no service template for %s; run 'agentattic watch' from your own scheduler", goos)
}

func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\"", "&quot;").Replace(s)
}

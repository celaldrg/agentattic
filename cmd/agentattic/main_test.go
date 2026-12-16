package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func cli(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out, errb bytes.Buffer
	err := run(args, &out, &errb)
	return out.String() + errb.String(), err
}

func TestCLIEndToEnd(t *testing.T) {
	dir := t.TempDir()
	out, err := cli(t, "demo", dir, "--n", "30", "--seed", "5")
	if err != nil || !strings.Contains(out, "created 30 synthetic sessions") {
		t.Fatalf("demo: %v\n%s", err, out)
	}
	g := []string{"--home", filepath.Join(dir, "home"), "--data", filepath.Join(dir, "vault")}
	with := func(a ...string) []string { return append(append([]string{}, g...), a...) }

	out, err = cli(t, with("sync")...)
	if err != nil || !strings.Contains(out, "scanned") {
		t.Fatalf("sync: %v %s", err, out)
	}
	out, err = cli(t, with("stats", "--json")...)
	var st struct{ Sessions int }
	if err != nil || json.Unmarshal([]byte(out), &st) != nil || st.Sessions != 30 {
		t.Fatalf("stats: %v %s", err, out)
	}
	out, err = cli(t, with("search", "--json", "tests")...)
	var res struct {
		Total    int
		Sessions []struct{ ID string }
	}
	if err != nil || json.Unmarshal([]byte(out), &res) != nil || res.Total == 0 {
		t.Fatalf("search: %v %s", err, out)
	}
	id := res.Sessions[0].ID
	if out, err = cli(t, with("search", "tests", "--limit", "2")...); err != nil || strings.Contains(out, "\x1b[") {
		t.Fatalf("plain search must not emit ANSI when not a tty: %q", out)
	}
	if out, err = cli(t, with("show", id[:8])...); err != nil || !strings.HasPrefix(out, "# ") {
		t.Fatalf("show: %v %s", err, out)
	}
	if out, err = cli(t, with("resume", id)...); err != nil || !strings.Contains(out, id) {
		t.Fatalf("resume: %v %s", err, out)
	}
	if _, err = cli(t, with("restore", id)...); err == nil {
		t.Fatal("restore over a live session must fail")
	}
	if out, err = cli(t, with("tag", id, "keep", "Important")...); err != nil {
		t.Fatalf("tag: %v %s", err, out)
	}
	f := filepath.Join(dir, "one.json")
	if _, err = cli(t, with("export", id, "--format", "json", "--redact", "-o", f)...); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(f)
	if !json.Valid(b) || !bytes.Contains(b, []byte("important")) {
		t.Fatalf("export json: %s", b)
	}
	exp := filepath.Join(dir, "all")
	if out, err = cli(t, with("export", "--all", "-o", exp)...); err != nil || !strings.Contains(out, "exported 30") {
		t.Fatalf("export all: %v %s", err, out)
	}
	if out, err = cli(t, with("reindex")...); err != nil || !strings.Contains(out, "reindexed 30") {
		t.Fatalf("reindex: %v %s", err, out)
	}
	if out, err = cli(t, with("doctor")...); err != nil || !strings.Contains(out, "cleanupPeriodDays: 30") {
		t.Fatalf("doctor: %v %s", err, out)
	}
	if out, err = cli(t, with("service")...); err != nil || !strings.Contains(out, "watch") {
		t.Fatalf("service: %v %s", err, out)
	}
}

func TestCLIErrors(t *testing.T) {
	dir := t.TempDir()
	g := []string{"--home", dir, "--data", filepath.Join(dir, "v")}
	if _, err := cli(t, "nope"); err == nil {
		t.Error("unknown command accepted")
	}
	if _, err := cli(t, append(g, "search")...); err == nil {
		t.Error("search without words accepted")
	}
	if _, err := cli(t, append(g, "show", "missing")...); err == nil {
		t.Error("show missing accepted")
	}
	if _, err := cli(t, append(g, "serve", "--addr", "0.0.0.0:7317")...); err == nil || !strings.Contains(err.Error(), "loopback") {
		t.Errorf("non-loopback serve must be refused: %v", err)
	}
	if out, err := cli(t, "version"); err != nil || !strings.HasPrefix(out, "agentattic ") {
		t.Error("version")
	}
	if out, _ := cli(t, "help"); !strings.Contains(out, "Commands:") {
		t.Error("help")
	}
}

func TestCLICursorIDESession(t *testing.T) {
	dir := t.TempDir()
	if _, err := cli(t, "demo", dir, "--n", "40", "--seed", "3"); err != nil {
		t.Fatal(err)
	}
	g := []string{"--home", filepath.Join(dir, "home"), "--data", filepath.Join(dir, "vault")}
	with := func(a ...string) []string { return append(append([]string{}, g...), a...) }
	if out, err := cli(t, with("sync")...); err != nil {
		t.Fatalf("sync: %v %s", err, out)
	}
	out, err := cli(t, with("search", "--json", "--agent", "cursor", "")...)
	var res struct {
		Total    int
		Sessions []struct{ ID, Version string }
	}
	if err != nil || json.Unmarshal([]byte(out), &res) != nil || res.Total == 0 {
		t.Fatalf("cursor sessions: %v %s", err, out)
	}
	id := res.Sessions[0].ID
	if res.Sessions[0].Version != "Cursor IDE" {
		t.Errorf("version %q", res.Sessions[0].Version)
	}
	if out, err := cli(t, with("show", id[:8])...); err != nil || !strings.Contains(out, "| Agent | cursor |") {
		t.Fatalf("show: %v %s", err, out)
	}
	if out, err := cli(t, with("resume", id)...); err == nil || !strings.Contains(err.Error(), "cannot be resumed") {
		t.Fatalf("resume of an IDE chat should explain why it cannot: %v %s", err, out)
	}
	if _, err := cli(t, with("restore", id)...); err == nil || !strings.Contains(err.Error(), "cannot be written back") {
		t.Fatalf("restore of an IDE chat: %v", err)
	}
	if out, err := cli(t, with("doctor")...); err != nil || !strings.Contains(out, "Cursor IDE") || !strings.Contains(out, "(experimental)") {
		t.Fatalf("doctor: %v %s", err, out)
	}
}

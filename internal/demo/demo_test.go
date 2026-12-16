package demo

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/celaldrg/agentattic/internal/vault"
)

func TestGenerateParsesCleanly(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	ss, err := Generate(Options{Home: home, Now: now, N: 40, Seed: 3})
	if err != nil {
		t.Fatal(err)
	}
	agents := map[string]int{}
	for _, s := range ss {
		agents[s.Agent]++
		if s.Updated.After(now.Add(time.Hour)) {
			t.Errorf("session in the future: %v", s.Updated)
		}
		if strings.Contains(s.Project, "Users") {
			t.Error("synthetic paths only")
		}
	}
	if len(agents) != 3 {
		t.Errorf("want all three agents, got %v", agents)
	}
	v, err := vault.Open(filepath.Join(dir, "vault"), home)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	r, err := v.Sync()
	if err != nil || len(r.Errors) > 0 {
		t.Fatalf("sync %v %v", err, r.Errors)
	}
	if r.Indexed != 40 {
		t.Fatalf("indexed %d of 40", r.Indexed)
	}
	st, _ := v.Store.Stats()
	if st.ToolCalls == 0 || st.Projects < 3 {
		t.Errorf("stats %+v", st)
	}
}

func TestDeterministic(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	a, _ := Generate(Options{Home: t.TempDir(), Now: now, N: 5, Seed: 9})
	b, _ := Generate(Options{Home: t.TempDir(), Now: now, N: 5, Seed: 9})
	for i := range a {
		if a[i].ID != b[i].ID || a[i].Agent != b[i].Agent {
			t.Fatal("same seed must give the same sessions")
		}
	}
}

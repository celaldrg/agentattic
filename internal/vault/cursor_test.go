package vault

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/celaldrg/agentattic/internal/agents"
	"github.com/celaldrg/agentattic/internal/cursorfixture"
)

func cursorComposers(base time.Time, withSecond bool, extra string) []cursorfixture.Composer {
	cs := []cursorfixture.Composer{{
		ID: "c0ffee00-1111-4222-8333-444455556666", Name: "Paginate the audit log", Cwd: "/home/dev/code/orbit-api", Branch: "main",
		Created: base, Updated: base.Add(time.Minute), Chunked: true,
		Turns: []cursorfixture.Turn{
			{User: true, Text: "add cursor pagination to the audit endpoint", At: base},
			{Text: "done, opaque cursors now" + extra, At: base.Add(time.Minute)},
		},
	}}
	if withSecond {
		cs = append(cs, cursorfixture.Composer{
			ID: "beadfeed-aaaa-4bbb-8ccc-ddddeeeeffff", Name: "Cart rounding", Cwd: "/home/dev/code/shop", Branch: "fix/cents",
			Created: base, Updated: base.Add(2 * time.Minute),
			Turns: []cursorfixture.Turn{{User: true, Text: "the cart total is off by one cent", At: base}, {Text: "use integer cents", At: base}},
		})
	}
	return cs
}

func TestCursorIDESnapshotsSyncRescueAndRefuseRestore(t *testing.T) {
	f := setup(t)
	db := filepath.Join(agents.CursorUserDir(runtime.GOOS, f.home, os.Getenv), "globalStorage", "state.vscdb")
	base := time.Date(2026, 11, 2, 8, 0, 0, 0, time.UTC)
	if err := cursorfixture.Write(db, cursorComposers(base, true, "")); err != nil {
		t.Fatal(err)
	}
	r := f.sync()
	if r.Indexed != 2 {
		t.Fatalf("first sync indexed %d, want 2 (%s)", r.Indexed, r)
	}
	if got := f.search("rounding"); len(got) != 1 || got[0].Agent != "cursor" || got[0].Branch != "fix/cents" {
		t.Fatalf("search: %+v", got)
	}
	if r := f.sync(); r.Indexed != 0 || r.Copied != 0 {
		t.Fatalf("unchanged db re-ingested: %s", r)
	}
	// Cursor deletes one chat and extends the other.
	time.Sleep(20 * time.Millisecond)
	cs := cursorComposers(base, false, " and tests")
	cs[0].Updated = base.Add(5 * time.Minute)
	if err := cursorfixture.Write(db, cs); err != nil {
		t.Fatal(err)
	}
	r = f.sync()
	if r.Indexed != 1 || r.Gone != 1 {
		t.Fatalf("after cursor change: %s", r)
	}
	gone := f.search("rounding")
	if len(gone) != 1 || gone[0].SourcePresent {
		t.Fatalf("deleted chat should be rescued: %+v", gone)
	}
	if got := f.search("tests"); len(got) != 1 {
		t.Fatalf("extended chat not reindexed: %+v", got)
	}
	err := f.v.Restore(gone[0].VaultPath, gone[0].SourcePath)
	if !errors.Is(err, ErrNotRestorable) {
		t.Fatalf("restore of IDE chat: %v", err)
	}
	// the snapshot alone is enough to rebuild the index
	if _, err := f.v.Reindex(); err != nil {
		t.Fatal(err)
	}
	if got := f.search("rounding"); len(got) != 1 {
		t.Fatalf("reindex lost the rescued chat: %+v", got)
	}
}

func TestCursorAgentTranscriptsPreferJSONL(t *testing.T) {
	f := setup(t)
	dir := filepath.Join(f.home, ".cursor", "projects", "home-dev-code-app", "agent-transcripts", "abc")
	f.write(filepath.Join(dir, "abc.txt"), "user:\n<user_query>\nwire up the metrics exporter\n</user_query>\n")
	f.write(filepath.Join(dir, "abc.jsonl"), `{"role":"user","message":{"content":[{"type":"text","text":"<user_query>wire up the metrics exporter</user_query>"}]}}`+"\n")
	f.write(filepath.Join(dir, "subagents", "sub1.jsonl"), `{"role":"user","message":{"content":"subtask"}}`+"\n")
	r := f.sync()
	if r.Indexed != 1 || r.Copied != 3 {
		t.Fatalf("want 1 indexed, 3 backed up: %s", r)
	}
	if got := f.search("metrics exporter"); len(got) != 1 || got[0].ID != "abc" {
		t.Fatalf("search: %+v", got)
	}
}

// Package demo writes a synthetic home directory full of realistic-looking
// Claude Code, Codex CLI and Gemini CLI transcripts and Cursor IDE chats. Nothing in it comes from
// a real session; it exists for screenshots, trying the UI, and tests.
package demo

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/celaldrg/agentattic/internal/agents"
	"github.com/celaldrg/agentattic/internal/cursorfixture"
)

type project struct {
	name, lang, branch string
	files              []string
	test, build        string
}

var projects = []project{
	{"orbit-api", "go", "main", []string{"internal/checkout/service.go", "internal/http/router.go", "internal/store/orders.go", "cmd/orbit/main.go"}, "go test ./...", "go build ./..."},
	{"pixel-garden", "ts", "feat/settings", []string{"src/routes/settings.tsx", "src/lib/theme.ts", "src/components/Toolbar.tsx", "vite.config.ts"}, "npm test", "npm run build"},
	{"ledger-cli", "rust", "main", []string{"src/money.rs", "src/export.rs", "src/main.rs", "Cargo.toml"}, "cargo test", "cargo build --release"},
	{"weather-dash", "py", "develop", []string{"app/workers/resize.py", "app/api/search.py", "app/config.py", "tests/test_search.py"}, "pytest -q", "docker build -t weather-dash ."},
	{"notes-sync", "ts", "main", []string{"server/ws.ts", "server/retry.ts", "server/webhooks.ts", "package.json"}, "npm test", "npm run build"},
}

// projectTopics keeps each demo project's sessions plausible for its stack.
var projectTopics = map[string][]int{
	"orbit-api":    {0, 1, 2, 10, 11, 14, 15, 18},
	"pixel-garden": {7, 13, 19, 6},
	"ledger-cli":   {4, 12, 9, 6},
	"weather-dash": {8, 16, 3, 9},
	"notes-sync":   {5, 17, 19, 3},
}

type topic struct {
	prompt, cause, fix, followup, followAnswer string
	tags                                       []string
	cmdOut                                     string
}

var topics = []topic{
	{"Fix the flaky checkout test that times out in CI", "the test shares a real clock with the retry loop, so on a slow runner the 5s deadline fires before the third retry", "inject a fake clock and advance it explicitly; the test now runs in 40ms and passed 200/200 runs locally", "Can you run it 50 more times to be sure?", "Ran it with -count=50: 50/50 passed, no timeouts.", []string{"flaky-tests"}, "--- FAIL: TestCheckoutTimeout (5.01s)\n    service_test.go:88: context deadline exceeded\nFAIL"},
	{"Add rate limiting to the public API: 100 requests per minute per token", "there is no limiter in front of the router and tokens are only checked after the handler runs", "added a token-bucket middleware keyed by token hash with a sliding window, returning 429 with Retry-After", "Make the limit configurable per plan", "The limit now comes from plan.RateLimit; free=100/min, pro=1000/min, with a test per plan.", []string{"api"}, "ok   orbit-api/internal/http  0.412s"},
	{"Migrate the users table to add email_verified_at without downtime", "a plain ALTER with a default rewrites the table and locks it for minutes on large tables", "split it into three steps: add a nullable column, backfill in batches of 5k, then add the index concurrently", "", "", []string{"database", "migration"}, "applied 3 migrations in 1.9s"},
	{"Why does the Docker image take 9 minutes to build?", "the COPY . . happens before dependency install, so every source change busts the dependency cache layer", "copy only the lockfile first, install, then copy sources; also added a .dockerignore for node_modules and .git", "What's the build time now?", "Cold build 3m10s, warm rebuild after a source change 22s.", []string{"docker", "ci"}, "Successfully built in 9m12s"},
	{"Write a CLI command to export invoices as CSV", "", "added an export subcommand with --from/--to filters, streaming rows so large ledgers don't load into memory", "Add a --currency flag", "Added --currency with ISO 4217 validation and a round-trip test.", []string{"feature"}, "test result: ok. 41 passed; 0 failed"},
	{"Refactor the websocket reconnect logic, it leaks goroutines", "every reconnect starts a new ping loop but the old one is never cancelled", "tied the ping loop to a per-connection context and cancel it on close; goroutine count is now flat over 1000 reconnects", "", "", []string{"bug", "websocket"}, "goroutines: 12 -> 1012 after 1000 reconnects"},
	{"Set up GitHub Actions to run lint and tests on pull requests", "", "added a workflow with a lint job and a matrix test job on ubuntu and macos, with dependency caching", "Also block merges if coverage drops", "Added a coverage gate that fails the job when total coverage drops more than 0.5%.", []string{"ci"}, "workflow syntax ok"},
	{"Add dark mode to the settings page", "theme tokens are hard-coded in three components instead of read from the theme context", "moved colours to CSS variables, added a system/light/dark toggle persisted to localStorage", "The toolbar icons are invisible in dark mode", "Icons now use currentColor so they follow the text colour in both themes.", []string{"ui"}, "✓ 64 tests passed"},
	{"Investigate the memory spike in the image resize worker", "each job decodes the full-resolution image into memory even when only a thumbnail is needed", "switched to draft-mode decoding and process images in a bounded pool of 4; peak RSS dropped from 2.1 GB to 380 MB", "", "", []string{"performance"}, "peak RSS 2.1 GB"},
	{"Convert the config loader from YAML to TOML and keep backward compatibility", "", "added a TOML loader, kept YAML as a fallback with a deprecation warning, and wrote a converter command", "", "", []string{"refactor"}, "3 passed in 0.21s"},
	{"Add cursor pagination to /v1/orders", "offset pagination skips and repeats rows when orders are inserted between pages", "implemented opaque cursor tokens over (created_at, id) with a stable sort and a 200-item cap", "Document it in the API reference", "Added a Pagination section with request/response examples to the API docs.", []string{"api"}, "ok   orbit-api/internal/store  0.233s"},
	{"Debug why the cron job runs twice after every deploy", "the old and new pods overlap during the rolling update and both start the scheduler", "added a lease in the database so only the holder runs scheduled jobs; the lease expires after 60s", "", "", []string{"bug", "deploy"}, "job send-digests ran at 09:00:00 (pod a) and 09:00:01 (pod b)"},
	{"Write property-based tests for the money rounding helper", "", "added proptest cases for round-trip, sum invariance and banker's rounding; found one bug with negative half-cents", "Fix the negative half-cent bug", "Fixed: rounding now uses half-even on the absolute value and reapplies the sign. All 1,000 generated cases pass.", []string{"testing"}, "test money::prop_round_trip ... FAILED"},
	{"Upgrade React Router to v7 and fix the broken routes", "nested routes still use the v5 Switch pattern and relative links changed meaning", "migrated to the data router, converted loaders, and fixed three relative links", "", "", []string{"upgrade"}, "✓ built in 4.31s"},
	{"Add OpenTelemetry tracing to the payment service", "", "wrapped the HTTP client and DB driver with OTel instrumentation and propagate trace context through the queue", "", "", []string{"observability"}, "exported 128 spans"},
	{"Explain this regex and make it handle IPv6", "the pattern only matches dotted-quad IPv4 addresses", "replaced it with net.ParseIP for validation and kept a simpler regex only for log extraction", "", "", []string{"question"}, "PASS"},
	{"Speed up the search endpoint, p95 is 1.8 seconds", "the query does a LIKE '%term%' scan and N+1 lookups for each result's owner", "added a trigram index and a single join for owners; p95 is now 120ms on the staging dataset", "Can we cache popular queries too?", "Added a 60s LRU cache for the top queries; hit rate 41% in the load test.", []string{"performance", "database"}, "p95=1812ms p99=2440ms"},
	{"Implement retry with exponential backoff for webhook delivery", "failed deliveries are retried immediately in a tight loop", "retries now back off exponentially with full jitter, capped at 1h, and give up after 12 attempts into a dead-letter table", "", "", []string{"feature", "webhooks"}, "✓ retry.test.ts (9 tests)"},
	{"Add a /healthz endpoint that checks the database and cache", "", "added /healthz and /readyz; readiness checks the DB pool and cache with a 300ms timeout", "", "", []string{"api"}, "ok"},
	{"Find out why login fails only in Safari", "the session cookie is set with SameSite=None but without Secure on the staging domain", "set Secure on all environments behind TLS and added a test for the cookie attributes", "", "", []string{"bug", "auth"}, "Set-Cookie: sid=...; SameSite=None"},
}

// Options for Generate.
type Options struct {
	Home string    // directory to create the fake home in
	Now  time.Time // reference time; sessions spread over the previous Days
	Days int
	N    int // number of sessions
	Seed uint64
}

// Session describes one generated transcript.
type Session struct {
	Agent, ID, Path, Project string
	Updated                  time.Time
	Tags                     []string
	Title                    string
}

// Generate writes the synthetic transcripts and returns what it wrote.
func Generate(o Options) ([]Session, error) {
	if o.Days <= 0 {
		o.Days = 85
	}
	if o.N <= 0 {
		o.N = 72
	}
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	r := rand.New(rand.NewPCG(o.Seed, o.Seed^0x9e3779b97f4a7c15))
	var out []Session
	var cursorChats []cursorfixture.Composer
	for i := 0; i < o.N; i++ {
		agent := "claude"
		switch x := r.IntN(100); {
		case x >= 91:
			agent = "cursor"
		case x >= 82:
			agent = "gemini"
		case x >= 55:
			agent = "codex"
		}
		p := projects[r.IntN(len(projects))]
		pt := projectTopics[p.name]
		t := topics[pt[(i+r.IntN(len(pt)))%len(pt)]]
		// skew towards recent activity, weekdays busier
		age := time.Duration(float64(o.Days)*24*float64(time.Hour)*r.Float64()*r.Float64()*1.4) % (time.Duration(o.Days) * 24 * time.Hour)
		start := o.Now.Add(-age).Truncate(time.Minute)
		if wd := start.Weekday(); (wd == time.Saturday || wd == time.Sunday) && r.IntN(3) > 0 {
			start = start.Add(-48 * time.Hour)
		}
		id := uuid(r)
		cwd := "/home/dev/code/" + p.name
		t.prompt = variant(r, t.prompt)
		turns := buildTurns(r, p, t, start)
		var path string
		var err error
		switch agent {
		case "claude":
			path, err = writeClaude(o.Home, id, cwd, p.branch, turns, t)
		case "codex":
			path, err = writeCodex(o.Home, id, cwd, p.branch, turns)
		case "cursor":
			cursorChats = append(cursorChats, cursorChat(id, cwd, p.branch, t.prompt, turns))
			path = cursorDB(o.Home)
		default:
			path, err = writeGemini(o.Home, id, cwd, p.name, turns)
		}
		if err != nil {
			return nil, err
		}
		end := turns[len(turns)-1].at
		if agent != "cursor" {
			if err := os.Chtimes(path, end, end); err != nil {
				return nil, err
			}
		}
		out = append(out, Session{Agent: agent, ID: id, Path: path, Project: cwd, Updated: end, Tags: t.tags, Title: t.prompt})
	}
	if len(cursorChats) > 0 {
		if err := cursorfixture.Write(cursorDB(o.Home), cursorChats); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// cursorDB is where Cursor keeps IDE chats for this platform.
func cursorDB(home string) string {
	return filepath.Join(agents.CursorUserDir(runtime.GOOS, home, os.Getenv), "globalStorage", "state.vscdb")
}

// cursorChat converts demo turns into Cursor IDE bubbles.
func cursorChat(id, cwd, branch, title string, ts []turn) cursorfixture.Composer {
	c := cursorfixture.Composer{ID: id, Name: title, Cwd: cwd, Branch: branch, Created: ts[0].at, Updated: ts[len(ts)-1].at, Chunked: len(ts) > 8, ChunkSize: 6}
	for _, x := range ts {
		switch {
		case x.role == "user" && x.kind == "text":
			c.Turns = append(c.Turns, cursorfixture.Turn{User: true, Text: x.text, At: x.at})
		case x.kind == "tool_call":
			args, _ := json.Marshal(x.input)
			c.Turns = append(c.Turns, cursorfixture.Turn{Tool: cursorTool(x.tool), ToolArgs: string(args), At: x.at, Model: "claude-4.5-sonnet"})
		case x.kind == "tool_result":
			if n := len(c.Turns); n > 0 && c.Turns[n-1].Tool != "" && c.Turns[n-1].Result == "" {
				res, _ := json.Marshal(map[string]string{"output": x.text})
				c.Turns[n-1].Result = string(res)
			}
		case x.kind == "text":
			c.Turns = append(c.Turns, cursorfixture.Turn{Text: x.text, At: x.at, Model: "claude-4.5-sonnet"})
		}
	}
	return c
}

func cursorTool(t string) string {
	switch t {
	case "Bash":
		return "run_terminal_cmd"
	case "Read":
		return "read_file"
	case "Edit", "Write":
		return "edit_file"
	case "Grep":
		return "grep_search"
	}
	return strings.ToLower(t)
}

type turn struct {
	role, kind, tool, text string
	input                  map[string]any
	at                     time.Time
}

func buildTurns(r *rand.Rand, p project, t topic, at time.Time) []turn {
	step := func() time.Time { at = at.Add(time.Duration(4+r.IntN(40)) * time.Second); return at }
	f := p.files[r.IntN(len(p.files))]
	f2 := p.files[(r.IntN(len(p.files)-1)+1)%len(p.files)]
	var ts []turn
	ts = append(ts, turn{role: "user", kind: "text", text: t.prompt, at: step()})
	ts = append(ts, turn{role: "assistant", kind: "thinking", text: "Start by reading " + f + " and reproducing the problem before changing anything.", at: step()})
	ts = append(ts, turn{role: "assistant", kind: "text", text: "I'll look at the relevant code first.", at: step()})
	ts = append(ts, turn{role: "assistant", kind: "tool_call", tool: "Read", input: map[string]any{"file_path": f}, at: step()})
	ts = append(ts, turn{role: "tool", kind: "tool_result", text: fakeSource(p, f), at: step()})
	ts = append(ts, turn{role: "assistant", kind: "tool_call", tool: "Bash", input: map[string]any{"command": p.test, "description": "Run the test suite"}, at: step()})
	ts = append(ts, turn{role: "tool", kind: "tool_result", text: t.cmdOut, at: step()})
	analysis := "Found it."
	if t.cause != "" {
		analysis = "Found the cause: " + t.cause + "."
	}
	ts = append(ts, turn{role: "assistant", kind: "text", text: analysis + " I'll make the change in " + "\x60" + f2 + "\x60" + ".", at: step()})
	ts = append(ts, turn{role: "assistant", kind: "tool_call", tool: "Edit", input: map[string]any{"file_path": f2, "old_string": "// TODO", "new_string": "// handled: " + firstWords(t.fix, 6)}, at: step()})
	ts = append(ts, turn{role: "tool", kind: "tool_result", text: "The file " + f2 + " has been updated.", at: step()})
	ts = append(ts, turn{role: "assistant", kind: "tool_call", tool: "Bash", input: map[string]any{"command": p.test, "description": "Re-run tests"}, at: step()})
	ts = append(ts, turn{role: "tool", kind: "tool_result", text: passOutput(p), at: step()})
	ts = append(ts, turn{role: "assistant", kind: "text", text: "Done. I " + t.fix + ".\n\nChanged files:\n- " + "\x60" + f2 + "\x60" + "\n- " + "\x60" + f + "\x60" + "\n\nRun " + "\x60" + p.test + "\x60" + " to verify.", at: step()})
	if t.followup != "" {
		at = at.Add(time.Duration(2+r.IntN(20)) * time.Minute)
		ts = append(ts, turn{role: "user", kind: "text", text: t.followup, at: step()})
		ts = append(ts, turn{role: "assistant", kind: "tool_call", tool: "Bash", input: map[string]any{"command": p.test}, at: step()})
		ts = append(ts, turn{role: "tool", kind: "tool_result", text: passOutput(p), at: step()})
		ts = append(ts, turn{role: "assistant", kind: "text", text: t.followAnswer, at: step()})
	}
	return ts
}

func firstWords(s string, n int) string {
	w := strings.Fields(s)
	if len(w) > n {
		w = w[:n]
	}
	return strings.Join(w, " ")
}

func passOutput(p project) string {
	switch p.lang {
	case "go":
		return "ok   " + p.name + "/internal/...  0.38s\nPASS"
	case "rust":
		return "test result: ok. 42 passed; 0 failed; 0 ignored"
	case "py":
		return "........................ 24 passed in 1.12s"
	default:
		return " Test Files  12 passed (12)\n      Tests  87 passed (87)"
	}
}

func fakeSource(p project, f string) string {
	switch p.lang {
	case "go":
		return "package " + strings.TrimSuffix(filepath.Base(filepath.Dir(f)), "/") + "\n\n// Service coordinates the work for this package.\ntype Service struct {\n\tstore Store\n\tclock Clock\n}\n\n// TODO"
	case "rust":
		return "pub fn round_cents(v: i64) -> i64 {\n    // TODO\n    v\n}"
	case "py":
		return "def handle(request):\n    # TODO\n    return search(request.args.get(\"q\", \"\"))"
	default:
		return "export function handler(req: Request) {\n  // TODO\n  return next(req);\n}"
	}
}

func uuid(r *rand.Rand) string {
	b := make([]byte, 16)
	for i := range b {
		b[i] = byte(r.UintN(256))
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func iso(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

func writeLines(path string, lines []any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	var b strings.Builder
	for _, l := range lines {
		j, err := json.Marshal(l)
		if err != nil {
			return err
		}
		b.Write(j)
		b.WriteByte('\n')
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func writeClaude(home, id, cwd, branch string, ts []turn, t topic) (string, error) {
	enc := strings.NewReplacer("/", "-", ".", "-").Replace(cwd)
	path := filepath.Join(home, ".claude", "projects", enc, id+".jsonl")
	var lines []any
	parent := any(nil)
	n := 0
	toolID := ""
	for _, x := range ts {
		n++
		u := fmt.Sprintf("%s-%04d", id[:8], n)
		base := map[string]any{"uuid": u, "parentUuid": parent, "sessionId": id, "cwd": cwd, "gitBranch": branch, "version": "2.1.40", "timestamp": iso(x.at), "isSidechain": false, "userType": "external"}
		parent = u
		switch x.kind {
		case "text":
			if x.role == "user" {
				base["type"] = "user"
				base["message"] = map[string]any{"role": "user", "content": x.text}
			} else {
				base["type"] = "assistant"
				base["message"] = map[string]any{"role": "assistant", "model": "claude-sonnet-4-5", "content": []any{map[string]any{"type": "text", "text": x.text}}}
			}
		case "thinking":
			base["type"] = "assistant"
			base["message"] = map[string]any{"role": "assistant", "model": "claude-sonnet-4-5", "content": []any{map[string]any{"type": "thinking", "thinking": x.text}}}
		case "tool_call":
			toolID = "toolu_" + strings.ReplaceAll(u, "-", "")
			base["type"] = "assistant"
			base["message"] = map[string]any{"role": "assistant", "model": "claude-sonnet-4-5", "content": []any{map[string]any{"type": "tool_use", "id": toolID, "name": x.tool, "input": x.input}}}
		case "tool_result":
			base["type"] = "user"
			base["message"] = map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": toolID, "content": x.text}}}
		}
		lines = append(lines, base)
	}
	if len(t.prompt) > 0 && n%2 == 0 {
		lines = append([]any{map[string]any{"type": "summary", "summary": summarize(t.prompt), "leafUuid": parent}}, lines...)
	}
	return path, writeLines(path, lines)
}

func summarize(p string) string {
	p = strings.TrimSuffix(p, ".")
	if len(p) > 60 {
		return firstWords(p, 8)
	}
	return p
}

func writeCodex(home, id, cwd, branch string, ts []turn) (string, error) {
	start := ts[0].at
	path := filepath.Join(home, ".codex", "sessions", start.Format("2006"), start.Format("01"), start.Format("02"),
		"rollout-"+start.UTC().Format("2006-01-02T15-04-05")+"-"+id+".jsonl")
	lines := []any{
		map[string]any{"timestamp": iso(start), "type": "session_meta", "payload": map[string]any{"id": id, "timestamp": iso(start), "cwd": cwd, "originator": "codex_cli_rs", "cli_version": "0.63.0", "git": map[string]any{"branch": branch}}},
		map[string]any{"timestamp": iso(start), "type": "turn_context", "payload": map[string]any{"cwd": cwd, "model": "gpt-5-codex", "approval_policy": "on-request"}},
		map[string]any{"timestamp": iso(start), "type": "response_item", "payload": map[string]any{"type": "message", "role": "user", "content": []any{map[string]any{"type": "input_text", "text": "<environment_context>\n  <cwd>" + cwd + "</cwd>\n</environment_context>"}}}},
	}
	callN := 0
	for _, x := range ts {
		var p map[string]any
		switch x.kind {
		case "text":
			typ := "output_text"
			if x.role == "user" {
				typ = "input_text"
			}
			p = map[string]any{"type": "message", "role": x.role, "content": []any{map[string]any{"type": typ, "text": x.text}}}
		case "thinking":
			p = map[string]any{"type": "reasoning", "summary": []any{map[string]any{"type": "summary_text", "text": x.text}}}
		case "tool_call":
			callN++
			args := map[string]any{"command": []string{"bash", "-lc", codexCmd(x)}}
			a, _ := json.Marshal(args)
			p = map[string]any{"type": "function_call", "name": "shell", "arguments": string(a), "call_id": fmt.Sprintf("call_%d", callN)}
		case "tool_result":
			o, _ := json.Marshal(map[string]any{"output": x.text, "metadata": map[string]any{"exit_code": 0}})
			p = map[string]any{"type": "function_call_output", "call_id": fmt.Sprintf("call_%d", callN), "output": string(o)}
		}
		lines = append(lines, map[string]any{"timestamp": iso(x.at), "type": "response_item", "payload": p})
	}
	return path, writeLines(path, lines)
}

func codexCmd(x turn) string {
	switch x.tool {
	case "Read":
		return "sed -n '1,120p' " + fmt.Sprint(x.input["file_path"])
	case "Edit":
		return "apply_patch <<'EOF'\n*** Update File: " + fmt.Sprint(x.input["file_path"]) + "\nEOF"
	default:
		return fmt.Sprint(x.input["command"])
	}
}

func writeGemini(home, id, cwd, name string, ts []turn) (string, error) {
	dir := filepath.Join(home, ".gemini", "tmp", name)
	if err := os.MkdirAll(filepath.Join(dir, "chats"), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, ".project_root"), []byte(cwd+"\n"), 0o644); err != nil {
		return "", err
	}
	type tc struct {
		ID     string         `json:"id"`
		Name   string         `json:"name"`
		Args   map[string]any `json:"args"`
		Result []any          `json:"result"`
		Status string         `json:"status"`
	}
	var msgs []map[string]any
	var cur map[string]any
	n := 0
	for _, x := range ts {
		n++
		switch {
		case x.role == "user" && x.kind == "text":
			cur = nil
			msgs = append(msgs, map[string]any{"id": fmt.Sprintf("m%d", n), "timestamp": iso(x.at), "type": "user", "content": x.text})
		case x.kind == "text" || x.kind == "thinking":
			if x.kind == "thinking" {
				cur = map[string]any{"id": fmt.Sprintf("m%d", n), "timestamp": iso(x.at), "type": "gemini", "content": "", "model": "gemini-2.5-pro",
					"thoughts": []any{map[string]any{"subject": "Planning", "description": x.text}}}
				msgs = append(msgs, cur)
				continue
			}
			cur = map[string]any{"id": fmt.Sprintf("m%d", n), "timestamp": iso(x.at), "type": "gemini", "content": x.text, "model": "gemini-2.5-pro"}
			msgs = append(msgs, cur)
		case x.kind == "tool_call":
			if cur == nil {
				cur = map[string]any{"id": fmt.Sprintf("m%d", n), "timestamp": iso(x.at), "type": "gemini", "content": "", "model": "gemini-2.5-pro"}
				msgs = append(msgs, cur)
			}
			name := map[string]string{"Read": "read_file", "Bash": "run_shell_command", "Edit": "replace"}[x.tool]
			calls, _ := cur["toolCalls"].([]tc)
			cur["toolCalls"] = append(calls, tc{ID: fmt.Sprintf("%s-%d", name, n), Name: name, Args: x.input, Status: "success"})
		case x.kind == "tool_result":
			calls, _ := cur["toolCalls"].([]tc)
			if len(calls) > 0 {
				calls[len(calls)-1].Result = []any{map[string]any{"functionResponse": map[string]any{"id": calls[len(calls)-1].ID, "name": calls[len(calls)-1].Name, "response": map[string]any{"output": x.text}}}}
			}
		}
	}
	doc := map[string]any{"sessionId": id, "projectHash": fmt.Sprintf("%x", []byte(name))[:16], "startTime": iso(ts[0].at), "lastUpdated": iso(ts[len(ts)-1].at), "messages": msgs}
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "chats", "session-"+ts[0].at.UTC().Format("2006-01-02T15-04")+"-"+id[:8]+".json")
	return path, os.WriteFile(path, b, 0o644)
}

// variant rephrases a prompt so repeated topics read like separate sessions.
func variant(r *rand.Rand, p string) string {
	low := strings.ToLower(p[:1]) + p[1:]
	switch r.IntN(6) {
	case 1:
		return "Follow-up from yesterday: " + low
	case 2:
		return sentence(p) + " The last attempt broke the build."
	case 3:
		return "Pair with me: " + low
	case 4:
		return strings.TrimSuffix(p, ".") + " (staging first, then prod)"
	default:
		return p
	}
}

func sentence(p string) string {
	if strings.HasSuffix(p, ".") || strings.HasSuffix(p, "?") {
		return p
	}
	return p + "."
}

package agents

import (
	"bufio"
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/celaldrg/agentattic/internal/model"
	_ "modernc.org/sqlite" // read-only access to Cursor's state.vscdb
)

// Cursor keeps two unrelated session stores:
//
//  1. Cursor IDE chats (Ask / Agent / Composer panel) live in a VS Code-style
//     SQLite database, <user dir>/globalStorage/state.vscdb. Its cursorDiskKV
//     table holds one JSON document per key: "composerData:<composerId>" is a
//     chat; its turns are listed in order either in fullConversationHeadersOnly
//     or, from schema _v 18, in chunk rows "composerConvHeaders:<id>:000000…";
//     each turn's content is a sibling "bubbleId:<composerId>:<bubbleId>" row
//     (type 1 = user, 2 = assistant, optional toolFormerData / thinking).
//     This is undocumented and changes between Cursor releases, so agentattic
//     extracts each chat into a self-contained JSON snapshot (raw bubbles kept
//     verbatim) and indexes that; parser fixes can later re-read the snapshot.
//
//  2. Cursor Agent CLI transcripts are plain files under
//     ~/.cursor/projects/<encoded cwd>/agent-transcripts/ as <id>.jsonl
//     (Anthropic message objects) or <id>.txt ("user:" / "assistant:" blocks),
//     flat or nested in <id>/, with subagents in <id>/subagents/.
type cursor struct{}

func init() { register(cursor{}) }

func (cursor) Name() string        { return "cursor" }
func (cursor) DisplayName() string { return "Cursor" }

// CursorIDELabel is the vault label for state.vscdb snapshots.
const CursorIDELabel = "ide"

const cursorSnapshotFormat = "agentattic.cursor-ide.v1"

// Version labels that tell the two Cursor stores apart in the index.
const (
	CursorIDEVersion = "Cursor IDE"
	CursorCLIVersion = "Cursor Agent CLI"
)

func (cursor) Roots(home string) []Root {
	return []Root{{Agent: "cursor", Label: "projects", Path: filepath.Join(home, ".cursor", "projects")}}
}

// Classify handles both agent transcripts (under the "projects" root) and
// IDE snapshots (single <composerId>.json files under the "ide" label).
func (cursor) Classify(rel string) Class {
	parts := strings.Split(rel, "/")
	if len(parts) == 1 {
		if strings.HasSuffix(rel, ".json") {
			return Index // IDE snapshot
		}
		return Ignore
	}
	if len(parts) < 3 || parts[1] != "agent-transcripts" {
		return Ignore
	}
	name := parts[len(parts)-1]
	ext := filepath.Ext(name)
	if ext != ".jsonl" && ext != ".txt" {
		return Ignore
	}
	switch {
	case len(parts) == 3:
		return Index // flat: <proj>/agent-transcripts/<id>.ext
	case len(parts) == 4 && parts[2] == strings.TrimSuffix(name, ext):
		return Index // nested: <proj>/agent-transcripts/<id>/<id>.ext
	default:
		return BackupOnly // subagents and anything else nested
	}
}

// ClassifyPath prefers .jsonl when both .jsonl and .txt exist for a
// transcript, so one session is never indexed twice.
func (c cursor) ClassifyPath(root Root, rel string) Class {
	cl := c.Classify(rel)
	if cl == Index && strings.HasSuffix(rel, ".txt") {
		twin := filepath.Join(root.Path, filepath.FromSlash(strings.TrimSuffix(rel, ".txt")+".jsonl"))
		if _, err := os.Stat(twin); err == nil {
			return BackupOnly
		}
	}
	return cl
}

func (cursor) Parse(src string, data []byte) (*model.Session, error) {
	trimmed := bytes.TrimSpace(data)
	if bytes.HasPrefix(trimmed, []byte("{")) && bytes.Contains(trimmed[:min(len(trimmed), 200)], []byte(cursorSnapshotFormat)) {
		return parseCursorSnapshot(trimmed)
	}
	s := &model.Session{Agent: "cursor", ID: stem(src), Version: CursorCLIVersion, Project: cursorProjectFromPath(src)}
	var err error
	if strings.HasSuffix(src, ".jsonl") {
		err = parseCursorJSONL(s, data)
	} else {
		parseCursorText(s, data)
	}
	if err != nil {
		return nil, err
	}
	for _, m := range s.Messages {
		if m.Role == model.RoleUser && m.Kind == model.KindText {
			s.Title = titleFrom(m.Text)
			break
		}
	}
	return s, nil
}

func (cursor) ResumeCommand(s *model.Session) string {
	if s.Version == CursorIDEVersion {
		return "" // IDE chats have no command-line resume; open them from Cursor's chat history
	}
	return withCd(s.Project, "cursor-agent --resume "+ShellQuote(s.ID))
}

// ---- Cursor Agent CLI transcripts ----

func stripUserQuery(s string) string {
	if i := strings.Index(s, "<user_query>"); i >= 0 {
		if j := strings.Index(s, "</user_query>"); j > i {
			return strings.TrimSpace(s[i+len("<user_query>") : j])
		}
	}
	return strings.TrimSpace(s)
}

func parseCursorJSONL(s *model.Session, data []byte) error {
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 1<<20), 256<<20)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var l struct {
			Role      string          `json:"role"`
			Timestamp string          `json:"timestamp"`
			Message   json.RawMessage `json:"message"`
			Content   json.RawMessage `json:"content"`
		}
		if json.Unmarshal(line, &l) != nil {
			continue
		}
		content := l.Content
		if len(l.Message) > 0 {
			var m struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			}
			if json.Unmarshal(l.Message, &m) == nil {
				content = m.Content
				if l.Role == "" {
					l.Role = m.Role
				}
			}
		}
		ts := parseTime(l.Timestamp)
		role := model.RoleAssistant
		if l.Role == "user" {
			role = model.RoleUser
		}
		var str string
		if json.Unmarshal(content, &str) == nil {
			if role == model.RoleUser {
				str = stripUserQuery(str)
			}
			s.Add(model.Message{Role: role, Kind: model.KindText, Time: ts, Text: clip(str)})
			continue
		}
		var blocks []claudeBlock
		if json.Unmarshal(content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			switch b.Type {
			case "text":
				t := b.Text
				if role == model.RoleUser {
					t = stripUserQuery(t)
				}
				s.Add(model.Message{Role: role, Kind: model.KindText, Time: ts, Text: clip(t)})
			case "thinking":
				s.Add(model.Message{Role: model.RoleAssistant, Kind: model.KindThinking, Time: ts, Text: clip(b.Thinking)})
			case "tool_use":
				s.Add(model.Message{Role: model.RoleAssistant, Kind: model.KindToolCall, Tool: b.Name, Time: ts, Text: clip(compactJSON(b.Input))})
			case "tool_result":
				s.Add(model.Message{Role: model.RoleTool, Kind: model.KindToolResult, Time: ts, Text: clip(textOf(b.Content))})
			}
		}
	}
	return sc.Err()
}

// parseCursorText reads the plain-text transcript: blocks start with a
// "user:" or "assistant:" line; inside assistant blocks, "[Thinking]",
// "[Tool call] <name>" and "[Tool result]" open indented bodies.
func parseCursorText(s *model.Session, data []byte) {
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	role := ""
	var buf []string
	flush := func() {
		defer func() { buf = buf[:0] }()
		switch role {
		case "user":
			if t := stripUserQuery(strings.Join(buf, "\n")); t != "" {
				s.Add(model.Message{Role: model.RoleUser, Kind: model.KindText, Text: clip(t)})
			}
		case "assistant":
			parseCursorAssistant(s, buf)
		}
	}
	for _, ln := range lines {
		switch strings.TrimSpace(ln) {
		case "user:", "assistant:":
			if strings.TrimLeft(ln, " \t") == ln { // marker must be at the left margin
				flush()
				role = strings.TrimSuffix(strings.TrimSpace(ln), ":")
				continue
			}
		}
		buf = append(buf, ln)
	}
	flush()
}

func parseCursorAssistant(s *model.Session, lines []string) {
	var text []string
	emitText := func() {
		if t := strings.TrimSpace(strings.Join(text, "\n")); t != "" {
			s.Add(model.Message{Role: model.RoleAssistant, Kind: model.KindText, Text: clip(t)})
		}
		text = text[:0]
	}
	body := func(i int) (string, int) {
		var out []string
		for ; i < len(lines); i++ {
			l := lines[i]
			if strings.TrimSpace(l) != "" && strings.TrimLeft(l, " \t") == l {
				break // non-indented line ends the body
			}
			out = append(out, strings.TrimPrefix(strings.TrimPrefix(l, "  "), "\t"))
		}
		return strings.TrimSpace(strings.Join(out, "\n")), i
	}
	for i := 0; i < len(lines); {
		t := strings.TrimSpace(lines[i])
		switch {
		case strings.HasPrefix(t, "[Thinking]"):
			emitText()
			b, next := body(i + 1)
			if rest := strings.TrimSpace(strings.TrimPrefix(t, "[Thinking]")); rest != "" {
				b = strings.TrimSpace(rest + "\n" + b)
			}
			s.Add(model.Message{Role: model.RoleAssistant, Kind: model.KindThinking, Text: clip(b)})
			i = next
		case strings.HasPrefix(t, "[Tool call]"):
			emitText()
			name := strings.TrimSpace(strings.TrimPrefix(t, "[Tool call]"))
			b, next := body(i + 1)
			s.Add(model.Message{Role: model.RoleAssistant, Kind: model.KindToolCall, Tool: name, Text: clip(b)})
			i = next
		case strings.HasPrefix(t, "[Tool result]"):
			emitText()
			b, next := body(i + 1)
			s.Add(model.Message{Role: model.RoleTool, Kind: model.KindToolResult, Text: clip(b)})
			i = next
		default:
			text = append(text, lines[i])
			i++
		}
	}
	emitText()
}

// cursorProjectFromPath recovers the workspace from the encoded directory
// name in .../.cursor/projects/<encoded>/agent-transcripts/...
func cursorProjectFromPath(src string) string {
	p := filepath.ToSlash(src)
	i := strings.Index(p, "/.cursor/projects/")
	if i < 0 {
		return ""
	}
	enc := strings.SplitN(p[i+len("/.cursor/projects/"):], "/", 2)[0]
	if dir := ResolveCursorProjectDir("", enc); dir != "" {
		return dir
	}
	return enc
}

// ResolveCursorProjectDir maps Cursor's encoded workspace name (path
// separators and dots replaced by "-") back to an existing directory by
// walking the filesystem from root ("" = the real filesystem root). The
// encoding is lossy, so a result is returned only when exactly one existing
// directory matches.
func ResolveCursorProjectDir(root, enc string) string {
	tokens := strings.Split(enc, "-")
	if len(tokens) == 0 || enc == "" {
		return ""
	}
	start := root
	if start == "" {
		start = string(filepath.Separator)
		if runtime.GOOS == "windows" && len(tokens[0]) == 1 {
			start = strings.ToUpper(tokens[0]) + ":" + string(filepath.Separator)
			tokens = tokens[1:]
		}
	}
	var found []string
	budget := 4000 // stat calls; keeps pathological names cheap
	var walk func(dir string, toks []string)
	walk = func(dir string, toks []string) {
		if len(found) > 1 || budget <= 0 {
			return
		}
		if len(toks) == 0 {
			found = append(found, dir)
			return
		}
		seg := toks[0]
		for k := 1; k <= len(toks); k++ {
			if k > 1 {
				// rebuild candidate names joining tokens with "-" or "."
				for _, name := range joins(toks[:k]) {
					budget--
					if fi, err := os.Stat(filepath.Join(dir, name)); err == nil && fi.IsDir() {
						walk(filepath.Join(dir, name), toks[k:])
					}
				}
				continue
			}
			budget--
			if fi, err := os.Stat(filepath.Join(dir, seg)); err == nil && fi.IsDir() {
				walk(filepath.Join(dir, seg), toks[1:])
			}
		}
	}
	walk(start, tokens)
	if len(found) == 1 {
		return found[0]
	}
	return ""
}

// joins returns every way to glue tokens with "-" or ".", capped.
func joins(toks []string) []string {
	out := []string{toks[0]}
	for _, t := range toks[1:] {
		var next []string
		for _, o := range out {
			next = append(next, o+"-"+t, o+"."+t)
			if len(next) >= 64 {
				break
			}
		}
		out = next
	}
	return out
}

// ---- Cursor IDE (state.vscdb) ----

// SnapshotSource is a database whose sessions are extracted into vault files.
type SnapshotSource struct {
	Label string
	Path  string   // database file
	Watch []string // files whose size/mtime gate re-extraction
}

// Snapshot is one extracted session document.
type Snapshot struct {
	Rel     string    // vault-relative name, e.g. <composerId>.json
	Data    []byte    // self-contained JSON
	ModTime time.Time // last activity in the session
	Source  string    // human-readable origin, e.g. state.vscdb#composerData:<id>
}

// Snapshotter is implemented by adapters whose sessions live in a database
// rather than one file per session.
type Snapshotter interface {
	SnapshotSources(home string) []SnapshotSource
	Snapshots(src SnapshotSource) ([]Snapshot, error)
}

// PathClassifier lets an adapter classify with access to the root on disk.
type PathClassifier interface {
	ClassifyPath(root Root, rel string) Class
}

func (cursor) SnapshotSources(home string) []SnapshotSource {
	db := filepath.Join(CursorUserDir(runtime.GOOS, home, os.Getenv), "globalStorage", "state.vscdb")
	return []SnapshotSource{{Label: CursorIDELabel, Path: db, Watch: []string{db, db + "-wal"}}}
}

// CursorUserDir is Cursor's VS Code-style user directory. Platform config
// environment variables are honoured only when scanning the real home, so
// --home and the demo stay self-contained.
func CursorUserDir(goos, home string, getenv func(string) string) string {
	real, _ := os.UserHomeDir()
	useEnv := real != "" && filepath.Clean(real) == filepath.Clean(home)
	switch goos {
	case "windows":
		if d := getenv("APPDATA"); useEnv && d != "" {
			return filepath.Join(d, "Cursor", "User")
		}
		return filepath.Join(home, "AppData", "Roaming", "Cursor", "User")
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Cursor", "User")
	default:
		if d := getenv("XDG_CONFIG_HOME"); useEnv && d != "" {
			return filepath.Join(d, "Cursor", "User")
		}
		return filepath.Join(home, ".config", "Cursor", "User")
	}
}

// SQLiteReadOnlyDSN builds a read-only URI DSN for modernc.org/sqlite that is
// valid for POSIX and Windows paths.
func SQLiteReadOnlyDSN(path string) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p // C:/x -> /C:/x
	}
	u := url.URL{Scheme: "file", Path: p}
	return u.String() + "?mode=ro&_pragma=busy_timeout(3000)&_pragma=query_only(1)"
}

type cursorHeader struct {
	BubbleID string `json:"bubbleId"`
	Type     int    `json:"type"`
}

type cursorComposer struct {
	ComposerID string         `json:"composerId"`
	Name       string         `json:"name"`
	CreatedAt  int64          `json:"createdAt"`
	UpdatedAt  int64          `json:"lastUpdatedAt"`
	Headers    []cursorHeader `json:"fullConversationHeadersOnly"`
	HeaderLog  struct {
		Count      int `json:"count"`
		ChunkCount int `json:"chunkCount"`
	} `json:"headerLog"`
	// very old schema: turns inline
	Conversation []json.RawMessage `json:"conversation"`
	Workspace    struct {
		URI struct {
			FSPath string `json:"fsPath"`
		} `json:"uri"`
	} `json:"workspaceIdentifier"`
	Repos []struct {
		RepoPath string `json:"repoPath"`
		Branches []struct {
			BranchName        string `json:"branchName"`
			LastInteractionAt int64  `json:"lastInteractionAt"`
		} `json:"branches"`
	} `json:"trackedGitRepos"`
}

// cursorSnapshot is what agentattic stores for one IDE chat.
type cursorSnapshot struct {
	Format     string            `json:"format"`
	ComposerID string            `json:"composerId"`
	Name       string            `json:"name"`
	CreatedAt  int64             `json:"createdAt"`
	UpdatedAt  int64             `json:"lastUpdatedAt"`
	Cwd        string            `json:"cwd"`
	Branch     string            `json:"branch"`
	Missing    int               `json:"missingBubbles,omitempty"`
	Bubbles    []json.RawMessage `json:"bubbles"`
}

// Snapshots reads every chat from state.vscdb inside one read transaction.
func (cursor) Snapshots(src SnapshotSource) ([]Snapshot, error) {
	db, err := sql.Open("sqlite", SQLiteReadOnlyDSN(src.Path))
	if err != nil {
		return nil, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var has int
	if err := tx.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='cursorDiskKV'`).Scan(&has); err != nil {
		return nil, fmt.Errorf("open %s: %w", filepath.Base(src.Path), err)
	}
	if has == 0 {
		return nil, nil // Cursor installed but never used chat
	}
	// "composerData;" is the first key after the "composerData:" prefix range.
	rows, err := tx.Query(`SELECT key, value FROM cursorDiskKV WHERE key >= 'composerData:' AND key < 'composerData;'`)
	if err != nil {
		return nil, err
	}
	type raw struct {
		id   string
		data []byte
	}
	var docs []raw
	for rows.Next() {
		var k string
		var v []byte
		if err := rows.Scan(&k, &v); err != nil {
			rows.Close()
			return nil, err
		}
		docs = append(docs, raw{strings.TrimPrefix(k, "composerData:"), v})
	}
	rows.Close()
	var out []Snapshot
	for _, d := range docs {
		var c cursorComposer
		if len(d.data) == 0 || json.Unmarshal(d.data, &c) != nil {
			continue
		}
		if c.ComposerID == "" {
			c.ComposerID = d.id
		}
		headers := c.Headers
		if len(headers) == 0 && c.HeaderLog.ChunkCount > 0 {
			if headers, err = cursorHeaderChunks(tx, c.ComposerID, c.HeaderLog.ChunkCount); err != nil {
				return nil, err
			}
		}
		snap := cursorSnapshot{Format: cursorSnapshotFormat, ComposerID: c.ComposerID, Name: c.Name, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt, Cwd: c.Workspace.URI.FSPath}
		if snap.Cwd == "" && len(c.Repos) > 0 {
			snap.Cwd = c.Repos[0].RepoPath
		}
		var latest int64
		for _, r := range c.Repos {
			for _, b := range r.Branches {
				if b.BranchName != "" && (snap.Branch == "" || b.LastInteractionAt > latest) {
					snap.Branch, latest = b.BranchName, b.LastInteractionAt
				}
			}
		}
		if len(headers) == 0 {
			snap.Bubbles = c.Conversation
		}
		for _, h := range headers {
			var v []byte
			err := tx.QueryRow(`SELECT value FROM cursorDiskKV WHERE key = ?`, "bubbleId:"+c.ComposerID+":"+h.BubbleID).Scan(&v)
			if errors.Is(err, sql.ErrNoRows) || len(v) == 0 || !json.Valid(v) {
				snap.Missing++
				continue
			}
			if err != nil {
				return nil, err
			}
			snap.Bubbles = append(snap.Bubbles, json.RawMessage(v))
		}
		if len(snap.Bubbles) == 0 {
			continue // empty "new chat" tabs
		}
		data, err := json.Marshal(snap)
		if err != nil {
			return nil, err
		}
		mt := time.UnixMilli(max(c.UpdatedAt, c.CreatedAt))
		out = append(out, Snapshot{Rel: safeID(c.ComposerID) + ".json", Data: data, ModTime: mt, Source: src.Path + "#composerData:" + c.ComposerID})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Rel < out[j].Rel })
	return out, nil
}

func cursorHeaderChunks(tx *sql.Tx, id string, chunks int) ([]cursorHeader, error) {
	var all []cursorHeader
	for i := 0; i < chunks; i++ {
		var v []byte
		err := tx.QueryRow(`SELECT value FROM cursorDiskKV WHERE key = ?`, fmt.Sprintf("composerConvHeaders:%s:%06d", id, i)).Scan(&v)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var part []cursorHeader
		if json.Unmarshal(v, &part) == nil {
			all = append(all, part...)
		}
	}
	return all, nil
}

func safeID(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, s)
}

type cursorBubble struct {
	Type      int    `json:"type"`
	Text      string `json:"text"`
	CreatedAt any    `json:"createdAt"`
	Thinking  *struct {
		Text string `json:"text"`
	} `json:"thinking"`
	Tool *struct {
		Name    string          `json:"name"`
		RawArgs string          `json:"rawArgs"`
		Result  json.RawMessage `json:"result"`
	} `json:"toolFormerData"`
	ModelInfo *struct {
		ModelName string `json:"modelName"`
	} `json:"modelInfo"`
}

func bubbleTime(v any) time.Time {
	switch t := v.(type) {
	case string:
		return parseTime(t)
	case float64:
		return time.UnixMilli(int64(t)).UTC()
	}
	return time.Time{}
}

func parseCursorSnapshot(data []byte) (*model.Session, error) {
	var snap cursorSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return nil, err
	}
	s := &model.Session{Agent: "cursor", ID: snap.ComposerID, Version: CursorIDEVersion, Project: snap.Cwd, Branch: snap.Branch, Title: titleFrom(snap.Name)}
	if snap.CreatedAt > 0 {
		s.StartedAt = time.UnixMilli(snap.CreatedAt).UTC()
	}
	for _, raw := range snap.Bubbles {
		var b cursorBubble
		if json.Unmarshal(raw, &b) != nil {
			continue
		}
		ts := bubbleTime(b.CreatedAt)
		switch b.Type {
		case 1:
			s.Add(model.Message{Role: model.RoleUser, Kind: model.KindText, Time: ts, Text: clip(b.Text)})
			if s.Title == "" {
				s.Title = titleFrom(b.Text)
			}
		case 2:
			if b.ModelInfo != nil && b.ModelInfo.ModelName != "" {
				s.Model = b.ModelInfo.ModelName
			}
			if b.Thinking != nil {
				s.Add(model.Message{Role: model.RoleAssistant, Kind: model.KindThinking, Time: ts, Text: clip(b.Thinking.Text)})
			}
			s.Add(model.Message{Role: model.RoleAssistant, Kind: model.KindText, Time: ts, Text: clip(b.Text)})
			if b.Tool != nil && b.Tool.Name != "" {
				args := b.Tool.RawArgs
				if json.Valid([]byte(args)) {
					args = compactJSON(json.RawMessage(args))
				}
				s.Add(model.Message{Role: model.RoleAssistant, Kind: model.KindToolCall, Tool: b.Tool.Name, Time: ts, Text: clip(args)})
				if r := compactJSON(b.Tool.Result); r != "" {
					s.Add(model.Message{Role: model.RoleTool, Kind: model.KindToolResult, Time: ts, Text: clip(r)})
				}
			}
		}
	}
	if snap.UpdatedAt > 0 {
		if t := time.UnixMilli(snap.UpdatedAt).UTC(); t.After(s.UpdatedAt) {
			s.UpdatedAt = t
		}
	}
	if snap.Missing > 0 {
		s.Add(model.Message{Role: model.RoleSystem, Kind: model.KindText, Text: fmt.Sprintf("agentattic: %d turn(s) of this chat were missing from Cursor's database when it was backed up.", snap.Missing)})
	}
	return s, nil
}

// Package cursorfixture writes synthetic Cursor IDE databases (state.vscdb)
// in the on-disk shape Cursor uses, for tests and the demo. All content is
// generated; nothing is copied from a real Cursor install.
package cursorfixture

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// Turn is one chat bubble.
type Turn struct {
	User     bool
	Text     string
	Thinking string
	Tool     string // tool name, assistant turns only
	ToolArgs string // raw JSON arguments
	Result   string
	Model    string
	At       time.Time
	Missing  bool // listed in the header but its bubble row is absent
}

// Composer is one chat.
type Composer struct {
	ID        string
	Name      string
	Cwd       string
	Branch    string
	Created   time.Time
	Updated   time.Time
	Turns     []Turn
	Chunked   bool // schema _v 18: headers in composerConvHeaders chunk rows
	ChunkSize int
}

// Write creates (or replaces) a state.vscdb at path.
func Write(path string, composers []Composer) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	_ = os.Remove(path)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	defer db.Close()
	stmts := []string{
		`CREATE TABLE ItemTable (key TEXT UNIQUE ON CONFLICT REPLACE, value BLOB)`,
		`CREATE TABLE cursorDiskKV (key TEXT UNIQUE ON CONFLICT REPLACE, value BLOB)`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			return err
		}
	}
	put := func(k string, v any) error {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		_, err = db.Exec(`INSERT INTO cursorDiskKV(key, value) VALUES(?, ?)`, k, b)
		return err
	}
	// unrelated keys Cursor also keeps in this table
	if err := put("checkpointId:x:y", map[string]any{"files": []any{}}); err != nil {
		return err
	}
	for _, c := range composers {
		type header struct {
			BubbleID string `json:"bubbleId"`
			Type     int    `json:"type"`
		}
		var headers []header
		for i, t := range c.Turns {
			id := fmt.Sprintf("%s-b%03d", c.ID[:8], i)
			typ := 2
			if t.User {
				typ = 1
			}
			headers = append(headers, header{id, typ})
			if t.Missing {
				continue
			}
			b := map[string]any{"_v": 3, "type": typ, "bubbleId": id, "text": t.Text, "createdAt": t.At.UTC().Format(time.RFC3339Nano), "richText": "", "codeBlocks": []any{}}
			if t.Thinking != "" {
				b["thinking"] = map[string]any{"text": t.Thinking, "signature": ""}
			}
			if t.Model != "" {
				b["modelInfo"] = map[string]any{"modelName": t.Model}
			}
			if t.Tool != "" {
				b["toolFormerData"] = map[string]any{"toolCallId": id + "-call", "name": t.Tool, "rawArgs": t.ToolArgs, "status": "completed", "result": t.Result}
			}
			if err := put("bubbleId:"+c.ID+":"+id, b); err != nil {
				return err
			}
		}
		doc := map[string]any{
			"_v": 16, "composerId": c.ID, "name": c.Name, "richText": "", "text": "",
			"createdAt": c.Created.UnixMilli(), "lastUpdatedAt": c.Updated.UnixMilli(),
			"conversationMap":     map[string]any{},
			"unifiedMode":         "agent",
			"isAgentic":           true,
			"trackedGitRepos":     []any{map[string]any{"repoPath": c.Cwd, "branches": []any{map[string]any{"branchName": c.Branch, "lastInteractionAt": c.Updated.UnixMilli()}}}},
			"workspaceIdentifier": map[string]any{"id": "ws-" + c.ID[:8], "uri": map[string]any{"fsPath": c.Cwd, "scheme": "file"}},
		}
		if c.Chunked {
			size := c.ChunkSize
			if size <= 0 {
				size = 2
			}
			doc["_v"] = 18
			doc["fullConversationHeadersOnly"] = []any{}
			chunks := (len(headers) + size - 1) / size
			doc["headerLog"] = map[string]any{"count": len(headers), "chunkCount": chunks, "chunkSize": size}
			for i := 0; i < chunks; i++ {
				end := min((i+1)*size, len(headers))
				if err := put(fmt.Sprintf("composerConvHeaders:%s:%06d", c.ID, i), headers[i*size:end]); err != nil {
					return err
				}
			}
		} else {
			doc["fullConversationHeadersOnly"] = headers
		}
		if err := put("composerData:"+c.ID, doc); err != nil {
			return err
		}
	}
	return nil
}

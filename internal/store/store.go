// Package store is the SQLite catalogue and full-text index of the vault.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/celaldrg/agentattic/internal/model"
	_ "modernc.org/sqlite" // pure-Go SQLite with FTS5
)

const schemaVersion = 1

const schema = `
CREATE TABLE IF NOT EXISTS meta(key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS files(
  vault_path TEXT PRIMARY KEY,
  agent TEXT NOT NULL,
  source_path TEXT NOT NULL,
  size INTEGER NOT NULL,
  mtime_ns INTEGER NOT NULL,
  sha256 TEXT NOT NULL,
  session_key TEXT,
  versions INTEGER NOT NULL DEFAULT 0,
  source_present INTEGER NOT NULL DEFAULT 1,
  first_seen TEXT NOT NULL,
  last_seen TEXT NOT NULL,
  gone_at TEXT
);
CREATE TABLE IF NOT EXISTS sessions(
  key TEXT PRIMARY KEY,
  agent TEXT NOT NULL,
  id TEXT NOT NULL,
  project TEXT NOT NULL DEFAULT '',
  title TEXT NOT NULL DEFAULT '',
  branch TEXT NOT NULL DEFAULT '',
  model TEXT NOT NULL DEFAULT '',
  version TEXT NOT NULL DEFAULT '',
  started_at TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL DEFAULT '',
  msg_count INTEGER NOT NULL DEFAULT 0,
  user_count INTEGER NOT NULL DEFAULT 0,
  tool_count INTEGER NOT NULL DEFAULT 0,
  vault_path TEXT NOT NULL DEFAULT '',
  source_path TEXT NOT NULL DEFAULT '',
  source_present INTEGER NOT NULL DEFAULT 1,
  gone_at TEXT,
  starred INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS sessions_updated ON sessions(updated_at DESC);
CREATE INDEX IF NOT EXISTS sessions_project ON sessions(project);
CREATE TABLE IF NOT EXISTS messages(
  rowid INTEGER PRIMARY KEY,
  session_key TEXT NOT NULL,
  seq INTEGER NOT NULL,
  role TEXT NOT NULL,
  kind TEXT NOT NULL,
  tool TEXT NOT NULL DEFAULT '',
  ts TEXT NOT NULL DEFAULT '',
  text TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS messages_session ON messages(session_key, seq);
CREATE VIRTUAL TABLE IF NOT EXISTS messages_fts USING fts5(
  text, content='messages', content_rowid='rowid', tokenize='unicode61 remove_diacritics 2'
);
CREATE TRIGGER IF NOT EXISTS messages_ai AFTER INSERT ON messages BEGIN
  INSERT INTO messages_fts(rowid, text) VALUES (new.rowid, new.text);
END;
CREATE TRIGGER IF NOT EXISTS messages_ad AFTER DELETE ON messages BEGIN
  INSERT INTO messages_fts(messages_fts, rowid, text) VALUES ('delete', old.rowid, old.text);
END;
CREATE VIRTUAL TABLE IF NOT EXISTS sessions_fts USING fts5(
  key UNINDEXED, title, project, tokenize='unicode61 remove_diacritics 2'
);
CREATE TABLE IF NOT EXISTS tags(
  session_key TEXT NOT NULL,
  tag TEXT NOT NULL,
  PRIMARY KEY(session_key, tag)
);
`

// Store wraps the catalogue database.
type Store struct{ db *sql.DB }

// Open opens (and migrates) the catalogue at path.
func Open(path string) (*Store, error) {
	dsn := path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // one writer; reads are fast enough on a single conn
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	if _, err := db.Exec(`INSERT INTO meta(key,value) VALUES('schema_version',?) ON CONFLICT(key) DO NOTHING`, fmt.Sprint(schemaVersion)); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// DB exposes the handle for tests and maintenance commands.
func (s *Store) DB() *sql.DB { return s.db }

func ts(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

// FileRecord is the vault's memory of one source file.
type FileRecord struct {
	VaultPath     string
	Agent         string
	SourcePath    string
	Size          int64
	MtimeNS       int64
	SHA256        string
	SessionKey    string
	Versions      int
	SourcePresent bool
}

// File returns the record for a vault path, or nil.
func (s *Store) File(vaultPath string) (*FileRecord, error) {
	r := &FileRecord{}
	var key sql.NullString
	var present int
	err := s.db.QueryRow(`SELECT vault_path,agent,source_path,size,mtime_ns,sha256,session_key,versions,source_present FROM files WHERE vault_path=?`, vaultPath).
		Scan(&r.VaultPath, &r.Agent, &r.SourcePath, &r.Size, &r.MtimeNS, &r.SHA256, &key, &r.Versions, &present)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r.SessionKey = key.String
	r.SourcePresent = present == 1
	return r, nil
}

// PutFile upserts a file record and marks it present.
func (s *Store) PutFile(r FileRecord) error {
	n := now()
	_, err := s.db.Exec(`INSERT INTO files(vault_path,agent,source_path,size,mtime_ns,sha256,session_key,versions,source_present,first_seen,last_seen)
VALUES(?,?,?,?,?,?,?,?,1,?,?)
ON CONFLICT(vault_path) DO UPDATE SET source_path=excluded.source_path,size=excluded.size,mtime_ns=excluded.mtime_ns,sha256=excluded.sha256,
session_key=COALESCE(excluded.session_key,files.session_key),versions=excluded.versions,source_present=1,gone_at=NULL,last_seen=excluded.last_seen`,
		r.VaultPath, r.Agent, r.SourcePath, r.Size, r.MtimeNS, r.SHA256, nullable(r.SessionKey), r.Versions, n, n)
	if err == nil {
		_, err = s.db.Exec("UPDATE sessions SET source_present=1, gone_at=NULL WHERE vault_path=? AND source_present=0", r.VaultPath)
	}
	return err
}

// TouchFile records that an unchanged file was seen again.
func (s *Store) TouchFile(vaultPath string) error {
	_, err := s.db.Exec(`UPDATE files SET last_seen=?, source_present=1, gone_at=NULL WHERE vault_path=?`, now(), vaultPath)
	if err == nil {
		_, err = s.db.Exec(`UPDATE sessions SET source_present=1, gone_at=NULL WHERE vault_path=? AND source_present=0`, vaultPath)
	}
	return err
}

// MarkGone flags every present file of the given agents whose vault path is
// not in seen. It returns how many files were newly marked as gone.
func (s *Store) MarkGone(agentsScanned []string, seen map[string]bool) (int, error) {
	if len(agentsScanned) == 0 {
		return 0, nil
	}
	q := `SELECT vault_path FROM files WHERE source_present=1 AND agent IN (?` + strings.Repeat(",?", len(agentsScanned)-1) + ")"
	args := make([]any, len(agentsScanned))
	for i, a := range agentsScanned {
		args[i] = a
	}
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return 0, err
	}
	var gone []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			rows.Close()
			return 0, err
		}
		if !seen[p] {
			gone = append(gone, p)
		}
	}
	rows.Close()
	n := now()
	for _, p := range gone {
		if _, err := s.db.Exec(`UPDATE files SET source_present=0, gone_at=? WHERE vault_path=?`, n, p); err != nil {
			return 0, err
		}
		if _, err := s.db.Exec(`UPDATE sessions SET source_present=0, gone_at=? WHERE vault_path=?`, n, p); err != nil {
			return 0, err
		}
	}
	return len(gone), nil
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// SaveSession replaces the indexed content of a session atomically.
func (s *Store) SaveSession(sess *model.Session, vaultPath, sourcePath string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	key := sess.Key()
	user, _, tools := sess.Counts()
	_, err = tx.Exec(`INSERT INTO sessions(key,agent,id,project,title,branch,model,version,started_at,updated_at,msg_count,user_count,tool_count,vault_path,source_path,source_present)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,1)
ON CONFLICT(key) DO UPDATE SET project=excluded.project,title=excluded.title,branch=excluded.branch,model=excluded.model,version=excluded.version,
started_at=excluded.started_at,updated_at=excluded.updated_at,msg_count=excluded.msg_count,user_count=excluded.user_count,tool_count=excluded.tool_count,
vault_path=excluded.vault_path,source_path=excluded.source_path,source_present=1,gone_at=NULL`,
		key, sess.Agent, sess.ID, sess.Project, sess.Title, sess.Branch, sess.Model, sess.Version, ts(sess.StartedAt), ts(sess.UpdatedAt),
		len(sess.Messages), user, tools, vaultPath, sourcePath)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(`DELETE FROM messages WHERE session_key=?`, key); err != nil {
		return err
	}
	stmt, err := tx.Prepare(`INSERT INTO messages(session_key,seq,role,kind,tool,ts,text) VALUES(?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, m := range sess.Messages {
		if _, err = stmt.Exec(key, m.Seq, m.Role, m.Kind, m.Tool, ts(m.Time), m.Text); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(`DELETE FROM sessions_fts WHERE key=?`, key); err != nil {
		return err
	}
	if _, err = tx.Exec(`INSERT INTO sessions_fts(key,title,project) VALUES(?,?,?)`, key, sess.Title, sess.Project); err != nil {
		return err
	}
	return tx.Commit()
}

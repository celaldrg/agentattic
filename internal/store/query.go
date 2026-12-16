package store

import (
	"database/sql"
	"errors"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/celaldrg/agentattic/internal/model"
)

// Filter narrows session listings and searches.
type Filter struct {
	Query   string
	Agents  []string
	Project string
	Tag     string
	From    time.Time
	To      time.Time
	Status  string // "", "rescued", "live"
	Starred bool
	Limit   int
	Offset  int
}

// SessionRow is a session summary as shown in lists.
type SessionRow struct {
	Key           string   `json:"key"`
	Agent         string   `json:"agent"`
	ID            string   `json:"id"`
	Project       string   `json:"project"`
	Title         string   `json:"title"`
	Branch        string   `json:"branch"`
	Model         string   `json:"model"`
	Version       string   `json:"version"`
	StartedAt     string   `json:"started_at"`
	UpdatedAt     string   `json:"updated_at"`
	Messages      int      `json:"messages"`
	UserMessages  int      `json:"user_messages"`
	ToolCalls     int      `json:"tool_calls"`
	SourcePresent bool     `json:"source_present"`
	GoneAt        string   `json:"gone_at,omitempty"`
	Starred       bool     `json:"starred"`
	Tags          []string `json:"tags"`
	VaultPath     string   `json:"vault_path"`
	SourcePath    string   `json:"source_path"`
	// search-only
	Snippet string  `json:"snippet,omitempty"`
	HitSeq  int     `json:"hit_seq,omitempty"`
	Hits    int     `json:"hits,omitempty"`
	Rank    float64 `json:"-"`
}

const sessionCols = `s.key,s.agent,s.id,s.project,s.title,s.branch,s.model,s.version,s.started_at,s.updated_at,s.msg_count,s.user_count,s.tool_count,s.source_present,COALESCE(s.gone_at,''),s.starred,s.vault_path,s.source_path`

func scanSession(sc interface{ Scan(...any) error }) (SessionRow, error) {
	var r SessionRow
	var present, starred int
	err := sc.Scan(&r.Key, &r.Agent, &r.ID, &r.Project, &r.Title, &r.Branch, &r.Model, &r.Version, &r.StartedAt, &r.UpdatedAt,
		&r.Messages, &r.UserMessages, &r.ToolCalls, &present, &r.GoneAt, &starred, &r.VaultPath, &r.SourcePath)
	r.SourcePresent = present == 1
	r.Starred = starred == 1
	r.Tags = []string{}
	return r, err
}

func (f Filter) where() (string, []any) {
	var cl []string
	var args []any
	if len(f.Agents) > 0 {
		cl = append(cl, "s.agent IN (?"+strings.Repeat(",?", len(f.Agents)-1)+")")
		for _, a := range f.Agents {
			args = append(args, a)
		}
	}
	if f.Project != "" {
		cl = append(cl, "s.project=?")
		args = append(args, f.Project)
	}
	if f.Tag != "" {
		cl = append(cl, "EXISTS(SELECT 1 FROM tags t WHERE t.session_key=s.key AND t.tag=?)")
		args = append(args, f.Tag)
	}
	if !f.From.IsZero() {
		cl = append(cl, "s.updated_at>=?")
		args = append(args, ts(f.From))
	}
	if !f.To.IsZero() {
		cl = append(cl, "s.updated_at<?")
		args = append(args, ts(f.To))
	}
	switch f.Status {
	case "rescued":
		cl = append(cl, "s.source_present=0")
	case "live":
		cl = append(cl, "s.source_present=1")
	}
	if f.Starred {
		cl = append(cl, "s.starred=1")
	}
	if len(cl) == 0 {
		return "1=1", args
	}
	return strings.Join(cl, " AND "), args
}

func (f Filter) limit() int {
	if f.Limit <= 0 || f.Limit > 500 {
		return 100
	}
	return f.Limit
}

// MatchQuery turns free text into a safe FTS5 query: every word must match,
// the last word as a prefix, and quoted phrases are kept as phrases.
func MatchQuery(q string) string {
	var terms []string
	var phrase strings.Builder
	inQuote := false
	flush := func(quoted bool) {
		t := strings.TrimSpace(phrase.String())
		phrase.Reset()
		if t == "" {
			return
		}
		t = strings.ReplaceAll(t, "\"", "")
		if quoted {
			terms = append(terms, "\""+t+"\"")
			return
		}
		for _, w := range strings.FieldsFunc(t, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' }) {
			terms = append(terms, "\""+w+"\"")
		}
	}
	for _, r := range q {
		switch {
		case r == '"':
			flush(inQuote)
			inQuote = !inQuote
		case !inQuote && unicode.IsSpace(r):
			flush(false)
		default:
			phrase.WriteRune(r)
		}
	}
	flush(inQuote)
	if len(terms) == 0 {
		return ""
	}
	last := terms[len(terms)-1]
	if !strings.Contains(strings.Trim(last, "\""), " ") {
		terms[len(terms)-1] = last + "*"
	}
	return strings.Join(terms, " ")
}

// Sessions lists or searches sessions. total is the number of matches
// before pagination.
func (s *Store) Sessions(f Filter) (rows []SessionRow, total int, err error) {
	where, args := f.where()
	if mq := MatchQuery(f.Query); mq != "" {
		rows, err = s.search(mq, where, args)
		if err != nil {
			return nil, 0, err
		}
		total = len(rows)
		lo := min(f.Offset, len(rows))
		hi := min(lo+f.limit(), len(rows))
		rows = rows[lo:hi]
	} else {
		if err = s.db.QueryRow("SELECT count(*) FROM sessions s WHERE "+where, args...).Scan(&total); err != nil {
			return nil, 0, err
		}
		q := "SELECT " + sessionCols + " FROM sessions s WHERE " + where + " ORDER BY s.updated_at DESC LIMIT ? OFFSET ?"
		r, qerr := s.db.Query(q, append(args, f.limit(), f.Offset)...)
		if qerr != nil {
			return nil, 0, qerr
		}
		defer r.Close()
		for r.Next() {
			row, e := scanSession(r)
			if e != nil {
				return nil, 0, e
			}
			rows = append(rows, row)
		}
		if err = r.Err(); err != nil {
			return nil, 0, err
		}
	}
	if err = s.attachTags(rows); err != nil {
		return nil, 0, err
	}
	if rows == nil {
		rows = []SessionRow{}
	}
	return rows, total, nil
}

func (s *Store) search(mq, where string, args []any) ([]SessionRow, error) {
	type hit struct {
		snippet string
		seq     int
		rank    float64
		n       int
	}
	hits := map[string]*hit{}
	q := `SELECT m.session_key, m.seq, snippet(messages_fts,0,char(2),char(3),'…',14), bm25(messages_fts)
FROM messages_fts JOIN messages m ON m.rowid=messages_fts.rowid
WHERE messages_fts MATCH ? ORDER BY bm25(messages_fts) LIMIT 5000`
	r, err := s.db.Query(q, mq)
	if err != nil {
		return nil, err
	}
	for r.Next() {
		var key, snip string
		var seq int
		var rank float64
		if err := r.Scan(&key, &seq, &snip, &rank); err != nil {
			r.Close()
			return nil, err
		}
		h := hits[key]
		if h == nil {
			hits[key] = &hit{snippet: snip, seq: seq, rank: rank, n: 1}
			continue
		}
		h.n++
	}
	r.Close()
	// title / project matches rank above body matches
	r, err = s.db.Query(`SELECT key, snippet(sessions_fts,1,char(2),char(3),'…',14), bm25(sessions_fts) FROM sessions_fts WHERE sessions_fts MATCH ?`, mq)
	if err != nil {
		return nil, err
	}
	for r.Next() {
		var key, snip string
		var rank float64
		if err := r.Scan(&key, &snip, &rank); err != nil {
			r.Close()
			return nil, err
		}
		if h := hits[key]; h != nil {
			h.rank += rank * 2
			h.n++
		} else {
			hits[key] = &hit{snippet: snip, seq: -1, rank: rank * 2, n: 1}
		}
	}
	r.Close()
	if len(hits) == 0 {
		return nil, nil
	}
	rows, err := s.db.Query("SELECT "+sessionCols+" FROM sessions s WHERE "+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SessionRow
	for rows.Next() {
		row, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		h := hits[row.Key]
		if h == nil {
			continue
		}
		row.Snippet, row.HitSeq, row.Hits, row.Rank = h.snippet, h.seq, h.n, h.rank
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Rank != out[j].Rank {
			return out[i].Rank < out[j].Rank // bm25: lower is better
		}
		return out[i].UpdatedAt > out[j].UpdatedAt
	})
	return out, rows.Err()
}

func (s *Store) attachTags(rows []SessionRow) error {
	if len(rows) == 0 {
		return nil
	}
	idx := map[string]int{}
	args := make([]any, len(rows))
	for i, r := range rows {
		idx[r.Key] = i
		args[i] = r.Key
	}
	q := "SELECT session_key, tag FROM tags WHERE session_key IN (?" + strings.Repeat(",?", len(rows)-1) + ") ORDER BY tag"
	r, err := s.db.Query(q, args...)
	if err != nil {
		return err
	}
	defer r.Close()
	for r.Next() {
		var k, t string
		if err := r.Scan(&k, &t); err != nil {
			return err
		}
		rows[idx[k]].Tags = append(rows[idx[k]].Tags, t)
	}
	return r.Err()
}

// ErrNotFound is returned for unknown sessions.
var ErrNotFound = errors.New("session not found")

// Session loads a session summary and all its messages.
func (s *Store) Session(key string) (*SessionRow, []model.Message, error) {
	row, err := scanSession(s.db.QueryRow("SELECT "+sessionCols+" FROM sessions s WHERE s.key=?", key))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	rows := []SessionRow{row}
	if err := s.attachTags(rows); err != nil {
		return nil, nil, err
	}
	row = rows[0]
	r, err := s.db.Query(`SELECT seq,role,kind,tool,ts,text FROM messages WHERE session_key=? ORDER BY seq`, key)
	if err != nil {
		return nil, nil, err
	}
	defer r.Close()
	msgs := []model.Message{}
	for r.Next() {
		var m model.Message
		var t string
		if err := r.Scan(&m.Seq, &m.Role, &m.Kind, &m.Tool, &t, &m.Text); err != nil {
			return nil, nil, err
		}
		if t != "" {
			m.Time, _ = time.Parse(time.RFC3339Nano, t)
		}
		msgs = append(msgs, m)
	}
	return &row, msgs, r.Err()
}

// Resolve finds a session key from a full key, a bare ID or a unique ID prefix.
func (s *Store) Resolve(ref string) (string, error) {
	var key string
	err := s.db.QueryRow(`SELECT key FROM sessions WHERE key=? OR id=? LIMIT 1`, ref, ref).Scan(&key)
	if err == nil {
		return key, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	r, err := s.db.Query(`SELECT key FROM sessions WHERE id LIKE ? ESCAPE '\' LIMIT 2`, escapeLike(ref)+"%")
	if err != nil {
		return "", err
	}
	defer r.Close()
	var keys []string
	for r.Next() {
		var k string
		r.Scan(&k)
		keys = append(keys, k)
	}
	switch len(keys) {
	case 1:
		return keys[0], nil
	case 0:
		return "", ErrNotFound
	default:
		return "", errors.New("ambiguous session prefix: " + ref)
	}
}

func escapeLike(s string) string {
	r := strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_")
	return r.Replace(s)
}

// AddTag tags a session. Tags are lower-cased and trimmed.
func (s *Store) AddTag(key, tag string) error {
	tag = NormalizeTag(tag)
	if tag == "" {
		return errors.New("empty tag")
	}
	res, err := s.db.Exec(`INSERT OR IGNORE INTO tags(session_key,tag) SELECT key, ? FROM sessions WHERE key=?`, tag, key)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var one int
		if s.db.QueryRow(`SELECT 1 FROM sessions WHERE key=?`, key).Scan(&one) != nil {
			return ErrNotFound
		}
	}
	return nil
}

// RemoveTag removes a tag from a session.
func (s *Store) RemoveTag(key, tag string) error {
	_, err := s.db.Exec(`DELETE FROM tags WHERE session_key=? AND tag=?`, key, NormalizeTag(tag))
	return err
}

// NormalizeTag canonicalises a user-entered tag.
func NormalizeTag(t string) string {
	t = strings.ToLower(strings.TrimSpace(t))
	t = strings.Join(strings.Fields(t), "-")
	if len(t) > 40 {
		t = t[:40]
	}
	return t
}

// SetStarred stars or un-stars a session.
func (s *Store) SetStarred(key string, on bool) error {
	v := 0
	if on {
		v = 1
	}
	res, err := s.db.Exec(`UPDATE sessions SET starred=? WHERE key=?`, v, key)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

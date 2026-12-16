// Package vault copies agent transcripts into a local, append-only store
// before the agents delete them, and keeps the search index in step.
//
// Guarantees:
//   - source files are only ever opened read-only; their mtime is never touched
//     (Claude Code's retention sweep is keyed on mtime)
//   - a vault copy is never shrunk or lost: when a source is rewritten rather
//     than appended to, the previous copy is kept as <name>.v<N>
//   - a source that disappears keeps its vault copy and is marked "rescued"
package vault

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/celaldrg/agentattic/internal/agents"
	"github.com/celaldrg/agentattic/internal/store"
)

// Vault ties the raw file store to the catalogue.
type Vault struct {
	Dir   string // data directory
	Home  string // home directory whose agent folders are scanned
	Store *store.Store
	// Adapters to scan; nil means all registered adapters.
	Adapters []agents.Adapter
	mu       sync.Mutex
	// snapshot sources unchanged since the last pass are not re-read
	snaps map[string]snapState
}

type snapState struct {
	sig string
	vps []string
}

// Open opens or creates a vault in dir, scanning agent folders under home.
func Open(dir, home string) (*Vault, error) {
	if err := os.MkdirAll(filepath.Join(dir, "raw"), 0o700); err != nil {
		return nil, err
	}
	st, err := store.Open(filepath.Join(dir, "index.db"))
	if err != nil {
		return nil, err
	}
	return &Vault{Dir: dir, Home: home, Store: st}, nil
}

// Close closes the catalogue.
func (v *Vault) Close() error { return v.Store.Close() }

func (v *Vault) adapters() []agents.Adapter {
	if v.Adapters != nil {
		return v.Adapters
	}
	return agents.All()
}

// Report summarises one sync pass.
type Report struct {
	Scanned   int           `json:"scanned"`
	Copied    int           `json:"copied"`
	Indexed   int           `json:"indexed"`
	Unchanged int           `json:"unchanged"`
	Versioned int           `json:"versioned"`
	Gone      int           `json:"gone"`
	Errors    []string      `json:"errors,omitempty"`
	Took      time.Duration `json:"took_ns"`
}

func (r Report) String() string {
	s := fmt.Sprintf("scanned %d, copied %d, indexed %d, unchanged %d, rescued %d", r.Scanned, r.Copied, r.Indexed, r.Unchanged, r.Gone)
	if r.Versioned > 0 {
		s += fmt.Sprintf(", kept %d earlier versions", r.Versioned)
	}
	if len(r.Errors) > 0 {
		s += fmt.Sprintf(", %d errors", len(r.Errors))
	}
	return s + fmt.Sprintf(" in %s", r.Took.Round(time.Millisecond))
}

// Sync performs one full backup-and-index pass over every agent root.
func (v *Vault) Sync() (Report, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	start := time.Now()
	var rep Report
	seen := map[string]bool{}
	var scanned []string
	for _, a := range v.adapters() {
		agentOK := true
		for _, root := range a.Roots(v.Home) {
			info, err := os.Stat(root.Path)
			if err != nil || !info.IsDir() {
				continue // agent not installed or no sessions yet
			}
			err = filepath.WalkDir(root.Path, func(p string, d fs.DirEntry, err error) error {
				if err != nil {
					if p == root.Path {
						return err
					}
					rep.Errors = append(rep.Errors, err.Error())
					return nil
				}
				if d.IsDir() {
					return nil
				}
				rel, rerr := filepath.Rel(root.Path, p)
				if rerr != nil {
					return nil
				}
				rel = filepath.ToSlash(rel)
				class := a.Classify(rel)
				if pc, ok := a.(agents.PathClassifier); ok {
					class = pc.ClassifyPath(root, rel)
				}
				if class == agents.Ignore {
					return nil
				}
				vp := a.Name() + "/" + root.Label + "/" + rel
				seen[vp] = true
				rep.Scanned++
				if err := v.syncFile(a, class, p, vp, &rep); err != nil {
					rep.Errors = append(rep.Errors, fmt.Sprintf("%s: %v", vp, err))
				}
				return nil
			})
			if err != nil {
				agentOK = false
				rep.Errors = append(rep.Errors, err.Error())
			}
		}
		if sn, ok := a.(agents.Snapshotter); ok {
			for _, src := range sn.SnapshotSources(v.Home) {
				if err := v.syncSnapshots(a, sn, src, seen, &rep); err != nil {
					agentOK = false
					rep.Errors = append(rep.Errors, fmt.Sprintf("%s: %v", a.Name()+"/"+src.Label, err))
				}
			}
		}
		if agentOK {
			scanned = append(scanned, a.Name())
		}
	}
	gone, err := v.Store.MarkGone(scanned, seen)
	if err != nil {
		return rep, err
	}
	rep.Gone = gone
	rep.Took = time.Since(start)
	return rep, nil
}

func (v *Vault) rawPath(vp string) string {
	return filepath.Join(v.Dir, "raw", filepath.FromSlash(vp))
}

func (v *Vault) syncFile(a agents.Adapter, class agents.Class, src, vp string, rep *Report) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	rec, err := v.Store.File(vp)
	if err != nil {
		return err
	}
	mt := info.ModTime().UnixNano()
	dst := v.rawPath(vp)
	if rec != nil && rec.Size == info.Size() && rec.MtimeNS == mt {
		if _, err := os.Stat(dst); err == nil {
			rep.Unchanged++
			if rec.SourcePresent {
				return nil // nothing to write: the common, hot path
			}
			return v.Store.TouchFile(vp)
		}
	}
	data, err := os.ReadFile(src) // read-only; never modifies atime-independent mtime
	if err != nil {
		return err
	}
	return v.ingest(a, class, rec, src, vp, data, mt, rep)
}

// ingest stores one source document in the vault and indexes it.
func (v *Vault) ingest(a agents.Adapter, class agents.Class, rec *store.FileRecord, src, vp string, data []byte, mt int64, rep *Report) error {
	dst := v.rawPath(vp)
	size := int64(len(data))
	sum := sha256.Sum256(data)
	hexsum := hex.EncodeToString(sum[:])
	versions := 0
	if rec != nil {
		versions = rec.Versions
	}
	copied, versioned, err := v.store(dst, data, &versions)
	if err != nil {
		return err
	}
	if copied {
		rep.Copied++
	}
	if versioned {
		rep.Versioned++
	}
	key := ""
	if rec != nil {
		key = rec.SessionKey
	}
	if class == agents.Index && (rec == nil || rec.SHA256 != hexsum || key == "") {
		sess, perr := a.Parse(src, data)
		if perr != nil {
			// still record the file so the raw copy is tracked
			_ = v.Store.PutFile(store.FileRecord{VaultPath: vp, Agent: a.Name(), SourcePath: src, Size: size, MtimeNS: mt, SHA256: hexsum, Versions: versions})
			return fmt.Errorf("parse: %w", perr)
		}
		if sess.UpdatedAt.IsZero() {
			sess.UpdatedAt = time.Unix(0, mt).UTC()
		}
		if sess.StartedAt.IsZero() {
			sess.StartedAt = sess.UpdatedAt
		}
		if err := v.Store.SaveSession(sess, vp, src); err != nil {
			return err
		}
		key = sess.Key()
		rep.Indexed++
	}
	return v.Store.PutFile(store.FileRecord{VaultPath: vp, Agent: a.Name(), SourcePath: src, Size: size, MtimeNS: mt, SHA256: hexsum, SessionKey: key, Versions: versions})
}

// syncSnapshots extracts sessions from a database source (Cursor's
// state.vscdb). The database is re-read only when it or its WAL changed.
func (v *Vault) syncSnapshots(a agents.Adapter, sn agents.Snapshotter, src agents.SnapshotSource, seen map[string]bool, rep *Report) error {
	if _, err := os.Stat(src.Path); err != nil {
		return nil // not installed
	}
	sig := ""
	for _, w := range src.Watch {
		if fi, err := os.Stat(w); err == nil {
			sig += fmt.Sprintf("%s:%d:%d;", filepath.Base(w), fi.Size(), fi.ModTime().UnixNano())
		}
	}
	if v.snaps == nil {
		v.snaps = map[string]snapState{}
	}
	if st, ok := v.snaps[src.Path]; ok && st.sig == sig {
		for _, vp := range st.vps {
			seen[vp] = true
		}
		rep.Unchanged += len(st.vps)
		return nil
	}
	snaps, err := sn.Snapshots(src)
	if err != nil {
		return err
	}
	st := snapState{sig: sig}
	for _, s := range snaps {
		vp := a.Name() + "/" + src.Label + "/" + s.Rel
		seen[vp] = true
		st.vps = append(st.vps, vp)
		rep.Scanned++
		class := a.Classify(s.Rel)
		if class == agents.Ignore {
			continue
		}
		rec, err := v.Store.File(vp)
		if err != nil {
			return err
		}
		mt := s.ModTime.UnixNano()
		if rec != nil && rec.Size == int64(len(s.Data)) && rec.MtimeNS == mt && rec.SourcePresent {
			if _, err := os.Stat(v.rawPath(vp)); err == nil {
				rep.Unchanged++
				continue
			}
		}
		if err := v.ingest(a, class, rec, s.Source, vp, s.Data, mt, rep); err != nil {
			rep.Errors = append(rep.Errors, fmt.Sprintf("%s: %v", vp, err))
		}
	}
	v.snaps[src.Path] = st
	return nil
}

// ErrNotRestorable is returned for sessions extracted from a database.
var ErrNotRestorable = errors.New("this session was extracted from an application database and cannot be written back; open the backup with 'agentattic show' or 'export' instead")

// Restorable reports whether a vault path can be written back to its source.
func (v *Vault) Restorable(vaultPath string) bool {
	parts := strings.SplitN(vaultPath, "/", 3)
	if len(parts) < 3 {
		return true
	}
	a, ok := agents.Get(parts[0])
	if !ok {
		return true
	}
	if sn, ok := a.(agents.Snapshotter); ok {
		for _, src := range sn.SnapshotSources(v.Home) {
			if src.Label == parts[1] {
				return false
			}
		}
	}
	return true
}

// store writes data to dst. If dst holds content that data does not extend,
// the old copy is preserved as a numbered version first.
func (v *Vault) store(dst string, data []byte, versions *int) (copied, versioned bool, err error) {
	old, err := os.ReadFile(dst)
	switch {
	case err == nil && bytes.Equal(old, data):
		return false, false, nil
	case err == nil && !bytes.HasPrefix(data, old):
		*versions++
		if err := os.Rename(dst, fmt.Sprintf("%s.v%d", dst, *versions)); err != nil {
			return false, false, err
		}
		versioned = true
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return false, false, err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return false, false, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".tmp-*")
	if err != nil {
		return false, false, err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return false, false, err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return false, false, err
	}
	if err := os.Chmod(tmp.Name(), 0o600); err != nil {
		os.Remove(tmp.Name())
		return false, false, err
	}
	if err := os.Rename(tmp.Name(), dst); err != nil {
		os.Remove(tmp.Name())
		return false, false, err
	}
	return true, versioned, nil
}

// Reindex rebuilds the search index from the raw copies alone, e.g. after an
// upgrade that improves a parser. Sources do not need to exist.
func (v *Vault) Reindex() (int, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	rows, err := v.Store.DB().Query(`SELECT vault_path, agent, source_path FROM files`)
	if err != nil {
		return 0, err
	}
	type f struct{ vp, agent, src string }
	var list []f
	for rows.Next() {
		var x f
		if err := rows.Scan(&x.vp, &x.agent, &x.src); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, x)
	}
	rows.Close()
	n := 0
	for _, x := range list {
		a, ok := agents.Get(x.agent)
		if !ok {
			continue
		}
		rel := x.vp[strings.Index(x.vp, "/")+1:]
		rel = rel[strings.Index(rel, "/")+1:]
		if a.Classify(rel) != agents.Index {
			continue
		}
		data, err := os.ReadFile(v.rawPath(x.vp))
		if err != nil {
			continue
		}
		sess, err := a.Parse(x.src, data)
		if err != nil {
			continue
		}
		if sess.StartedAt.IsZero() {
			sess.StartedAt = sess.UpdatedAt
		}
		var present int
		v.Store.DB().QueryRow(`SELECT source_present FROM files WHERE vault_path=?`, x.vp).Scan(&present)
		if err := v.Store.SaveSession(sess, x.vp, x.src); err != nil {
			return n, err
		}
		if present == 0 {
			v.Store.DB().Exec(`UPDATE sessions SET source_present=0, gone_at=(SELECT gone_at FROM files WHERE vault_path=?) WHERE vault_path=?`, x.vp, x.vp)
		}
		n++
	}
	return n, nil
}

// ErrSourceExists is returned by Restore when the agent still has the file.
var ErrSourceExists = errors.New("the agent's original file still exists; nothing to restore")

// Restore copies a rescued session's raw backup back to where the agent
// expects it, so the agent's own resume command works again. It never
// overwrites an existing file.
func (v *Vault) Restore(vaultPath, sourcePath string) error {
	if sourcePath == "" {
		return errors.New("unknown original location")
	}
	if !v.Restorable(vaultPath) {
		return ErrNotRestorable
	}
	data, err := os.ReadFile(v.rawPath(vaultPath))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(sourcePath), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(sourcePath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return ErrSourceExists
	}
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// RawPath returns the absolute path of a session's raw backup.
func (v *Vault) RawPath(vaultPath string) string { return v.rawPath(vaultPath) }

# Architecture

```text
cmd/agentattic        CLI entry point and subcommands
internal/agents       one adapter per agent: where transcripts live, how to parse them, how to resume
internal/model        agent-neutral Session / Message types
internal/vault        scanner, raw copy store, versioning, rescue tracking, restore, reindex
internal/store        SQLite catalogue: files, sessions, messages, FTS5 indexes, tags, stats
internal/server       loopback HTTP server, JSON API, embedded UI (ui/: plain HTML/CSS/JS)
internal/export       Markdown and JSON rendering
internal/redact       credential and e-mail masking
internal/config       data-dir resolution, Claude Code retention setting
internal/service      systemd / launchd / Windows Startup templates
internal/demo         synthetic transcript generator for demos and tests
```

## Data flow

1. **Scan.** `vault.Sync` walks every adapter root. `Classify` decides whether a file is a session (`Index`), an auxiliary log worth keeping (`BackupOnly`, e.g. Claude subagent side-chains) or noise.
2. **Skip cheaply.** Each file's size and mtime are compared with the catalogue. Unchanged files cost one `stat` and one indexed lookup, no writes.
3. **Copy.** Changed files are read once. If the new content extends the vault copy, it replaces it atomically (temp file + rename). If not, the old copy is renamed to `.vN` first. The source is never written and its mtime never changes.
4. **Index.** The adapter parses the bytes into a `model.Session`; `store.SaveSession` replaces that session's rows in one transaction. Triggers keep the external-content FTS5 table in sync.
5. **Database sources.** Adapters whose sessions live in a database instead of files (Cursor IDE) also implement `Snapshotter`. The vault re-reads such a database only when it or its `-wal` file changed, opens it with `mode=ro` inside one read transaction, and receives one JSON snapshot per session. Snapshots then go through the same copy, version and index steps as files (`raw/cursor/ide/<chat>.json`). They cannot be restored into the source database.
6. **Rescue.** After a full pass, files that were present before but were not seen are marked `source_present = 0` with a `gone_at` time. If an agent's whole root cannot be read, that agent is skipped for this step so an unmounted disk does not mark everything as gone.

## Catalogue schema

| Table | Purpose |
|---|---|
| `files` | one row per backed-up file: source path, size, mtime, sha256, version count, presence |
| `sessions` | one row per indexed session with summary fields, presence, star |
| `messages` | normalised blocks: role, kind (text, thinking, tool_call, tool_result), tool, time, text |
| `messages_fts` | FTS5 over `messages.text`, `unicode61 remove_diacritics 2` |
| `sessions_fts` | FTS5 over title and project, weighted above body hits |
| `tags` | user tags |

Search input is never passed to FTS5 raw: `store.MatchQuery` turns it into quoted terms (prefix on the last one) and keeps quoted phrases, so operators and punctuation cannot break the query.

## Why a polling scanner

inotify, FSEvents and ReadDirectoryChangesW each need per-directory handles and behave differently on network drives, WSL mounts and Docker volumes. Session files change slowly (a few appends a minute), so a stat pass every 10 s in `serve` (30 s in `watch`) is both simpler and cheap: about 55 ms for 2,385 files with nothing to do.

## UI

The UI is three static files embedded with `go:embed`. It builds the DOM with `textContent` only (no `innerHTML` with data), renders a tiny safe subset of Markdown (code fences and inline code), and highlights search terms client-side. Server snippets mark hits with `\x02`/`\x03`, which the client turns into `<mark>` elements.

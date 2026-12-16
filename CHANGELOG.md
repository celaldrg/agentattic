# Changelog

## v0.1.0 (unreleased)

First release.

* Continuous, read-only backup of Claude Code, Codex CLI (current and legacy formats) and Gemini CLI transcripts into an append-only vault, keeping earlier versions when a file is rewritten.
* SQLite FTS5 index with BM25 ranking, prefix and phrase search, diacritic folding.
* Local web UI: search, 90-day timeline, agent/project/tag/starred/rescued filters, session replay, tags, stars, copy resume command, Markdown/JSON export, secret masking.
* CLI: `serve`, `sync`, `watch`, `search`, `show`, `export`, `resume`, `restore`, `tag`, `stats`, `doctor`, `reindex`, `service`, `demo`.
* Login-service templates for systemd, launchd and Windows Startup.

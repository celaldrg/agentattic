# Changelog

## v0.1.0 (unreleased)

First release.

* Continuous, read-only backup of Claude Code, Codex CLI (current and legacy formats) and Gemini CLI transcripts into an append-only vault, keeping earlier versions when a file is rewritten.
* SQLite FTS5 index with BM25 ranking, prefix and phrase search, diacritic folding.
* Local web UI: search, 90-day timeline, agent/project/tag/starred/rescued filters, session replay, tags, stars, copy resume command, Markdown/JSON export, secret masking.
* CLI: `serve`, `sync`, `watch`, `search`, `show`, `export`, `resume`, `restore`, `tag`, `stats`, `doctor`, `reindex`, `service`, `demo`.
* **Restore** button in the UI for rescued sessions (`POST /api/sessions/{key}/restore`, never overwrites), and a header that shows what is backed up and rescued.
* Login-service templates for systemd, launchd and Windows Startup.
* Experimental Cursor support: IDE chats read read-only from `state.vscdb` (both the inline and the chunked header layouts) and Cursor Agent CLI transcripts (`.jsonl` and `.txt`).
* Windows: Cursor data under `%APPDATA%`, PowerShell resume commands for Windows project paths; the full test suite passes as Windows binaries under Wine.
* `install.sh` accepts `AGENTATTIC_VERSION` and `AGENTATTIC_DOWNLOAD_URL`, verifies the checksum line explicitly and replaces the binary atomically.

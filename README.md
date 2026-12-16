<p align="center">
  <img src="docs/media/agentattic-banner.webp" alt="agentattic: back up coding-agent sessions before they are deleted, keep the ones already deleted, restore them so the agent can resume" width="100%">
</p>

<p align="center">
  <a href="https://github.com/celaldrg/agentattic/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/celaldrg/agentattic/actions/workflows/ci.yml/badge.svg"></a>
  <img alt="Go" src="https://img.shields.io/badge/go-1.24+-00ADD8?logo=go&logoColor=white">
  <img alt="Local only" src="https://img.shields.io/badge/network-none-34d399">
  <a href="LICENSE"><img alt="MIT" src="https://img.shields.io/badge/license-MIT-f59e0b"></a>
</p>

**agentattic is a backup and undelete tool for coding-agent sessions.** Claude Code deletes transcripts after 30 days by default, silently. agentattic copies every Claude Code, Codex CLI, Gemini CLI and Cursor session into a local vault the moment it is written, keeps it after the agent deletes the original, and puts it back so the agent can resume it.

* 🛟 **Back up before deletion.** A read-only watcher copies each transcript as it grows, keeps earlier versions if a file is rewritten, and never touches the agent's files.
* 🧷 **Keep what was already deleted.** When the original disappears, the session is marked **rescued** and stays complete in your attic.
* ↩️ **Restore and resume.** One click (or `agentattic restore <id>`) writes the transcript back to the agent's folder, never over an existing file, so `claude --resume`, `codex resume` or `gemini --resume` works again.

Because everything is in one place, you also get full-text search, replay, tags and Markdown/JSON export across agents.

One static binary. No account, no cloud, no telemetry: it never opens a network connection except the UI on `127.0.0.1`.

<p align="center">
  <img src="docs/media/demo.gif" alt="Backing up, opening a session Claude Code deleted, restoring it and copying the resume command" width="100%">
</p>

## Why

Your agent sessions hold the reasoning behind your code: why a fix works, which approach failed, the exact command that finally passed. Agents treat that history as disposable.

* **Claude Code deletes transcripts after 30 days by default** (`cleanupPeriodDays`), silently, keyed on file modification time. Users keep finding out the hard way:
  * [anthropics/claude-code#59248](https://github.com/anthropics/claude-code/issues/59248): *Silent retention cleanup deletes session transcripts with no warning, opt-in, or recovery* (open, 50 👍, 72 comments)
  * [anthropics/claude-code#62476](https://github.com/anthropics/claude-code/issues/62476): *Claude Code silently deletes conversation transcripts after 30 days by default* (open, 39 👍)
  * [#103323](https://github.com/anthropics/claude-code/issues/103323), [#111673](https://github.com/anthropics/claude-code/issues/111673), [#109897](https://github.com/anthropics/claude-code/issues/109897): bursts of sessions deleted well inside the 30-day window
* **Deleted means gone.** Claude Code has no recycle bin for sessions: once the file is removed, `--resume` has nothing to open. Requests for history, export and recovery keep coming up: [openai/codex#2622](https://github.com/openai/codex/issues/2622) (32 👍), [openai/codex#13267](https://github.com/openai/codex/issues/13267), [anthropics/claude-code#13714](https://github.com/anthropics/claude-code/issues/13714), [#39587](https://github.com/anthropics/claude-code/issues/39587), [#64575](https://github.com/anthropics/claude-code/issues/64575).
* Most developers now use **more than one agent**. Their history lives in three formats in three hidden folders.

agentattic copies every transcript into an append-only vault the moment it appears, keeps it after the agent forgets it, can hand it back to the agent, and indexes it with SQLite FTS5 so you can find it again.

## Features

| | |
|---|---|
| 🛟 **Back up before deletion** | Watches agent folders and copies each session as it is written, read-only. Rewritten files keep their earlier versions as `.v1`, `.v2`. |
| 🧷 **Rescued sessions** | When the agent deletes the original, the session is marked **rescued**, counted in the header and kept complete. `agentattic doctor` shows which Claude sessions are due for cleanup and whether they are already backed up. |
| ↩️ **Restore and resume** | **Restore** in the UI or `agentattic restore` writes a rescued transcript back where the agent expects it (never over an existing file). One click copies the exact `claude --resume` / `codex resume` / `gemini --resume` / `cursor-agent --resume` command. |
| 🔎 **Search everything** | Full-text search over every prompt, reply, tool call and tool output across all agents, ranked with BM25, with highlighted snippets. Typing a word finds it in ~15 ms on 2,400 sessions. |
| 🗂 **Timeline and filters** | 90-day activity chart, filters by agent, project, tag, starred and rescued. |
| ▶️ **Replay** | Session view with collapsible tool calls, results and reasoning, plus a step-by-step replay. |
| 🏷 **Tags and stars** | Organise sessions the way you think about them. |
| 📤 **Export** | Markdown or JSON, one session or all of them, with optional secret masking that is safe to paste into an issue. |
| 🕶 **Mask secrets** | Toggle masking of API keys, tokens, JWTs, private keys, URL passwords and e-mail addresses in the UI and exports. |
| 🔐 **Local by design** | Loopback-only server, DNS-rebinding and CSRF protection, strict CSP, vault files created `0600`. Agent files are only ever read. |

## Screenshots

<p align="center"><img src="docs/media/ui-rescued.webp" alt="A session Claude Code deleted, still available in agentattic with a Restore button" width="100%"></p>
<p align="center"><img src="docs/media/ui-search.webp" alt="Full-text search across Claude Code, Codex, Gemini CLI and Cursor sessions" width="100%"></p>

<details>
<summary>Terminal</summary>

<p><img src="docs/media/terminal-doctor.webp" alt="agentattic doctor" width="720"></p>
<p><img src="docs/media/terminal-search.webp" alt="agentattic search" width="720"></p>
<p><img src="docs/media/terminal-stats.webp" alt="agentattic stats" width="720"></p>
</details>

All screenshots use the built-in synthetic demo data (`agentattic demo`), never real transcripts.

## Install

With Go 1.24+:

```sh
go install github.com/celaldrg/agentattic/cmd/agentattic@latest
```

Prebuilt binaries for Linux, macOS and Windows (amd64 and arm64) are attached to each [release](https://github.com/celaldrg/agentattic/releases). On Linux and macOS:

```sh
curl -fsSL https://raw.githubusercontent.com/celaldrg/agentattic/main/install.sh | sh
```

The script downloads the release archive for your OS and CPU, verifies its SHA-256 checksum and installs to `~/.local/bin`. Read it first if you like; it is short.

Set `AGENTATTIC_VERSION=v0.1.0` to pin a release or `BIN_DIR` to install elsewhere. On Windows, unzip `agentattic_<version>_windows_amd64.zip` from the releases page and put `agentattic.exe` on your `PATH`, or run `go install github.com/celaldrg/agentattic/cmd/agentattic@latest`.

## Quick start

```sh
agentattic serve --open     # back up now, keep watching, open http://127.0.0.1:7317
```

Keep it running in the background so nothing is ever missed:

```sh
agentattic service --install   # writes a systemd user unit / LaunchAgent / Startup entry for "agentattic watch"
```

Just want to look around first? Generate a synthetic home with 72 fake sessions:

```sh
agentattic demo /tmp/attic-demo
agentattic --home /tmp/attic-demo/home --data /tmp/attic-demo/vault serve
```

## Supported agents

| Agent | Transcripts read from | Resume command |
|---|---|---|
| Claude Code | `~/.claude/projects/*/<id>.jsonl` (honours `CLAUDE_CONFIG_DIR`); subagent logs are backed up too | `claude --resume <id>` |
| Codex CLI | `~/.codex/sessions/YYYY/MM/DD/rollout-*.jsonl` and `archived_sessions` (honours `CODEX_HOME`); current and legacy formats | `codex resume <id>` |
| Gemini CLI | `~/.gemini/tmp/<project>/chats/session-*.json` | `gemini --resume <id>` |
| Cursor IDE chats *(experimental)* | `state.vscdb` in Cursor's `User/globalStorage`: `~/.config/Cursor` (Linux), `~/Library/Application Support/Cursor` (macOS), `%APPDATA%\Cursor` (Windows); read-only | none: reopen from Cursor's chat history |
| Cursor Agent CLI *(experimental)* | `~/.cursor/projects/<workspace>/agent-transcripts/<id>.jsonl` or `.txt`; subagent logs are backed up too | `cursor-agent --resume <id>` |

Claude Code, Codex and Gemini keep their data under your home folder on every OS (`%USERPROFILE%\.claude` and so on on Windows), and resume commands use PowerShell syntax when the project lives on a Windows path.

**About Cursor.** Cursor does not write one file per chat. IDE chats live as JSON values inside a SQLite key-value table (`cursorDiskKV`: one `composerData:<id>` row per chat plus one `bubbleId:<chat>:<turn>` row per turn). The format is undocumented and has changed between Cursor releases. agentattic opens the database read-only inside one transaction, copies each chat into a self-contained JSON snapshot in the vault (turns kept verbatim, so a later parser can re-read them) and indexes that. A chat Cursor deletes is kept as rescued, but it cannot be written back into Cursor's database. Cursor support is marked experimental until it has been checked against more Cursor versions.

Adding an agent is one file implementing a five-method `Adapter` interface; see [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md).

### Roadmap

* OpenCode and Aider adapters.
* Cursor: per-workspace chat metadata (`workspaceStorage`) for very old Cursor versions that did not record the workspace inside the chat.
* A signed Windows installer; for now use the release zip or `go install`.

## Command line

```text
agentattic [--data DIR] [--home DIR] <command>

  serve      back up continuously and open the local UI (default)
  sync       back up and index once, then exit
  watch      back up continuously without the UI (for a background service)
  search     full-text search from the terminal        agentattic search docker cache --agent codex
  show       print a session as Markdown                agentattic show 6298ea67
  export     export one session (or --all)              agentattic export 6298ea67 --format json --redact -o s.json
  resume     print the command that reopens a session   agentattic resume 6298ea67
  restore    put a rescued session back for its agent   agentattic restore 6298ea67
  tag        add tags to a session                      agentattic tag 6298ea67 docker ci
  stats      vault totals
  doctor     detected agents, retention setting, sessions due for deletion
  reindex    rebuild the search index from the raw backups
  service    print or install a login service
  demo       create a synthetic home with sample sessions
```

Sessions can be referred to by full key (`claude:<id>`), ID, or any unique ID prefix.

## How it works

```text
 ~/.claude/projects ─┐                      ┌───────────── vault (0700) ─────────────┐
 ~/.codex/sessions  ─┼─► scanner (stat) ──► │ raw/<agent>/…   byte-exact copies       │
 ~/.gemini/tmp      ─┤   read-only, every   │                 + .vN on rewrite        │
 Cursor state.vscdb ─┘   10 s; reads a file │ index.db        SQLite + FTS5 catalogue │
                         only if size/mtime └───────────────┬────────────────────────┘
                         changed                            │
                    adapters normalise ─────────────────────┘
                    Claude/Codex/Gemini/Cursor     127.0.0.1 UI · CLI · Markdown/JSON
```

* **The raw copy is the source of truth.** The index can always be rebuilt from it (`agentattic reindex`), so parser improvements apply to sessions the agent deleted long ago.
* **Nothing is ever lost.** Growing files are updated in place; if a transcript is rewritten instead of appended to, the previous copy is kept as `<file>.v1`, `.v2`, and so on. Broken or half-written files are still backed up.
* **The agent's files are never touched.** They are opened read-only and their modification time is preserved, which matters because Claude Code's cleanup is keyed on it.
* **Polling, on purpose.** A stat per file every few seconds is cheap (an idle pass over 2,385 sessions takes ~55 ms), works the same on Linux, macOS, Windows, WSL and network drives, and needs no watch handles for thousands of folders.

## Privacy and security

Transcripts contain source code, file contents, command output and sometimes secrets, so agentattic is built to keep them on your machine:

* No network calls, no telemetry, no update checks. The only socket is the UI listener, and `serve` refuses any non-loopback address.
* The HTTP server rejects requests whose `Host` is not loopback (DNS rebinding), requires a custom header on every state-changing request (CSRF), and sends a strict Content-Security-Policy. The UI has no third-party scripts, fonts or images.
* The vault is created with `0700` directories and `0600` files.
* Exports and the UI can mask credentials and e-mail addresses (`--redact`, **Mask secrets**). Masking is pattern-based: review before sharing.

Found a problem? See [SECURITY.md](SECURITY.md).

## Performance

Measured on the synthetic demo data (2,385 sessions, 17 MB of transcripts) on an 8-core Linux VM, release build:

| Operation | Time |
|---|---|
| First backup and index of all sessions | 4.7 s |
| Idle re-scan (nothing changed) | 54 ms |
| CLI search, including process start (median of 5) | 13–18 ms |
| UI search API | ~2 ms |

The index is about the same size as the transcripts (14 MB here).

## FAQ

**Does it change how my agents behave?** No. It only reads their folders. Turn it off and nothing is different.

**Can I stop Claude Code deleting sessions instead?** Yes: set `"cleanupPeriodDays"` in `~/.claude/settings.json`. You still get no cross-agent search, and the issues above report deletions that ignore the setting; agentattic covers both.

**Where is my data?** `~/.local/share/agentattic` on Linux, `~/Library/Application Support/agentattic` on macOS, `%LOCALAPPDATA%\agentattic` on Windows, or `$AGENTATTIC_DATA`. Back it up like any folder.

**How do I resume a session the agent already deleted?** `agentattic restore <id>`, then the agent's own resume command. Restore never overwrites an existing file.

## Development

```sh
make test      # go vet + go test -race ./...
make demo      # build and serve the synthetic demo
make build     # ./bin/agentattic
```

The UI is plain HTML, CSS and JavaScript embedded in the binary: no Node toolchain, no build step. See [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) and [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE)

# Contributing

Thanks for helping. A few ground rules keep the project trustworthy:

1. **Never commit real transcripts**, screenshots of them, or anything derived from them. Tests and docs use synthetic data only (`internal/demo`, `internal/agents/testdata`).
2. **No network code.** agentattic must keep working with networking disabled.
3. Run `make test lint` before opening a pull request.

## Adding an agent

Create `internal/agents/<agent>.go` with a type that implements `Adapter` and registers itself in `init()`:

* `Roots(home)`: the directories the agent writes transcripts to
* `Classify(rel)`: `Index`, `BackupOnly` or `Ignore` for a path relative to a root
* `Parse(path, data)`: turn one file into a `model.Session`; tolerate partial last lines
* `ResumeCommand(session)`: the shell command that reopens the session

Add a small synthetic fixture under `internal/agents/testdata/<agent>/` and a test next to the others. The vault, index, UI and CLI pick the new agent up automatically.

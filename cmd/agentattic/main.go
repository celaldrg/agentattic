// Command agentattic backs up coding-agent transcripts before the agents
// delete them and gives them a searchable local UI.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/celaldrg/agentattic/internal/agents"
	"github.com/celaldrg/agentattic/internal/config"
	"github.com/celaldrg/agentattic/internal/demo"
	"github.com/celaldrg/agentattic/internal/export"
	"github.com/celaldrg/agentattic/internal/model"
	"github.com/celaldrg/agentattic/internal/server"
	"github.com/celaldrg/agentattic/internal/service"
	"github.com/celaldrg/agentattic/internal/store"
	"github.com/celaldrg/agentattic/internal/vault"
)

var version = "dev"

const usage = `agentattic — keep every coding-agent session, find any of them in seconds.

Usage:
  agentattic [--data DIR] [--home DIR] <command> [flags]

Commands:
  serve      back up continuously and open the local UI (default)
  sync       back up and index once, then exit
  watch      back up continuously without the UI (for a background service)
  search     full-text search from the terminal
  show       print a session as Markdown
  export     export one session (or --all) as Markdown or JSON
  resume     print the command that reopens a session in its agent
  restore    put a rescued session back where its agent can resume it
  tag        add tags to a session
  stats      vault totals
  doctor     show detected agents, retention settings and sessions at risk
  reindex    rebuild the search index from the raw backups
  service    print or install a login service that runs "agentattic watch"
  demo       create a synthetic home with sample sessions to try the UI
  version    print the version

Environment:
  AGENTATTIC_DATA   vault directory (default: platform data dir)
  AGENTATTIC_HOME   home directory to scan (default: your home)
`

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "agentattic:", err)
		os.Exit(1)
	}
}

type globals struct{ data, home string }

func run(args []string, stdout, stderr io.Writer) error {
	gf := flag.NewFlagSet("agentattic", flag.ContinueOnError)
	gf.SetOutput(stderr)
	g := globals{}
	gf.StringVar(&g.data, "data", "", "vault directory")
	gf.StringVar(&g.home, "home", "", "home directory to scan")
	gf.Usage = func() { fmt.Fprint(stderr, usage) }
	if err := gf.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if g.home == "" {
		g.home = config.Home()
	}
	if g.data == "" {
		g.data = config.DataDir(g.home)
	}
	rest := gf.Args()
	cmd := "serve"
	if len(rest) > 0 {
		cmd, rest = rest[0], rest[1:]
	}
	switch cmd {
	case "serve", "ui":
		return cmdServe(g, rest, stdout, stderr)
	case "sync", "backup":
		return cmdSync(g, rest, stdout)
	case "watch":
		return cmdWatch(g, rest, stdout, stderr)
	case "search", "find":
		return cmdSearch(g, rest, stdout)
	case "show":
		return cmdShow(g, rest, stdout)
	case "export":
		return cmdExport(g, rest, stdout)
	case "resume":
		return cmdResume(g, rest, stdout)
	case "restore":
		return cmdRestore(g, rest, stdout)
	case "tag":
		return cmdTag(g, rest, stdout)
	case "stats":
		return cmdStats(g, rest, stdout)
	case "doctor":
		return cmdDoctor(g, stdout)
	case "reindex":
		return cmdReindex(g, stdout)
	case "service":
		return cmdService(g, rest, stdout)
	case "demo":
		return cmdDemo(rest, stdout)
	case "version", "--version", "-v":
		fmt.Fprintln(stdout, "agentattic", version)
		return nil
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return nil
	default:
		return fmt.Errorf("unknown command %q (see agentattic help)", cmd)
	}
}

func open(g globals) (*vault.Vault, error) { return vault.Open(g.data, g.home) }

func newFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	return fs
}

// parse lets flags appear before or after positional arguments.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func retentionNote(home string) string {
	days, explicit := config.ClaudeRetentionDays(home)
	if explicit {
		return fmt.Sprintf("Claude Code is set to delete sessions after %d days. Your attic keeps them.", days)
	}
	return fmt.Sprintf("Claude Code deletes sessions after %d days by default. Your attic keeps them.", days)
}

func cmdServe(g globals, args []string, stdout, stderr io.Writer) error {
	fs := newFlags("serve")
	addr := fs.String("addr", "127.0.0.1:7317", "listen address (loopback only)")
	interval := fs.Duration("interval", 10*time.Second, "how often to check agent folders")
	noWatch := fs.Bool("no-watch", false, "serve the UI without backing up in the background")
	openBrowser := fs.Bool("open", false, "open the UI in your browser")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	host, _, err := net.SplitHostPort(*addr)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return fmt.Errorf("refusing to listen on %s: transcripts may contain secrets, so agentattic only serves on loopback", *addr)
	}
	v, err := open(g)
	if err != nil {
		return err
	}
	defer v.Close()
	srv := server.New(v, version)
	srv.Info["retention"] = retentionNote(g.home)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if !*noWatch {
		rep, err := v.Sync()
		if err != nil {
			return err
		}
		srv.NoteSync(rep)
		fmt.Fprintln(stdout, "backup:", rep)
		go v.Watch(ctx, *interval, func(r vault.Report, err error) {
			if err != nil {
				fmt.Fprintln(stderr, "backup error:", err)
				return
			}
			srv.NoteSync(r)
			if r.Copied > 0 || r.Gone > 0 {
				fmt.Fprintln(stdout, time.Now().Format("15:04:05"), "backup:", r)
			}
		})
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	url := "http://" + ln.Addr().String()
	fmt.Fprintf(stdout, "agentattic %s · vault %s\nUI on %s (Ctrl+C to stop)\n", version, g.data, url)
	if *openBrowser {
		openURL(url)
	}
	hs := &http.Server{Handler: srv, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, c := context.WithTimeout(context.Background(), 3*time.Second)
		defer c()
		hs.Shutdown(sctx)
	}()
	if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func openURL(url string) {
	var c *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		c = exec.Command("open", url)
	case "windows":
		c = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		c = exec.Command("xdg-open", url)
	}
	_ = c.Start()
}

func cmdSync(g globals, args []string, stdout io.Writer) error {
	fs := newFlags("sync")
	asJSON := fs.Bool("json", false, "print the report as JSON")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	v, err := open(g)
	if err != nil {
		return err
	}
	defer v.Close()
	rep, err := v.Sync()
	if err != nil {
		return err
	}
	if *asJSON {
		return json.NewEncoder(stdout).Encode(rep)
	}
	fmt.Fprintln(stdout, rep)
	for _, e := range rep.Errors {
		fmt.Fprintln(stdout, "  warning:", e)
	}
	return nil
}

func cmdWatch(g globals, args []string, stdout, stderr io.Writer) error {
	fs := newFlags("watch")
	interval := fs.Duration("interval", 30*time.Second, "how often to check agent folders")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	v, err := open(g)
	if err != nil {
		return err
	}
	defer v.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	fmt.Fprintf(stdout, "agentattic %s watching every %s · vault %s\n", version, *interval, g.data)
	v.Watch(ctx, *interval, func(r vault.Report, err error) {
		if err != nil {
			fmt.Fprintln(stderr, "backup error:", err)
		} else if r.Copied > 0 || r.Gone > 0 {
			fmt.Fprintln(stdout, time.Now().Format(time.DateTime), "backup:", r)
		}
	})
	return nil
}

func cmdSearch(g globals, args []string, stdout io.Writer) error {
	fs := newFlags("search")
	agent := fs.String("agent", "", "only this agent (claude, codex, gemini, cursor)")
	project := fs.String("project", "", "only sessions whose project path equals this")
	limit := fs.Int("limit", 20, "max results")
	asJSON := fs.Bool("json", false, "JSON output")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return errors.New("usage: agentattic search <words…>")
	}
	v, err := open(g)
	if err != nil {
		return err
	}
	defer v.Close()
	f := store.Filter{Query: strings.Join(pos, " "), Project: *project, Limit: *limit}
	if *agent != "" {
		f.Agents = []string{*agent}
	}
	rows, total, err := v.Store.Sessions(f)
	if err != nil {
		return err
	}
	if *asJSON {
		return json.NewEncoder(stdout).Encode(map[string]any{"total": total, "sessions": rows})
	}
	if total == 0 {
		fmt.Fprintln(stdout, "no matches")
		return nil
	}
	for _, r := range rows {
		badge := ""
		if !r.SourcePresent {
			badge = " [rescued]"
		}
		fmt.Fprintf(stdout, "%s  %-7s %s%s\n", r.UpdatedAt[:min(10, len(r.UpdatedAt))], r.Agent, r.Title, badge)
		snip := strings.NewReplacer(hlOn, color("\x1b[1;33m"), hlOff, color("\x1b[0m"), "\n", " ").Replace(r.Snippet)
		fmt.Fprintf(stdout, "            %s\n            id %s · %s\n\n", snip, r.ID, filepath.Base(r.Project))
	}
	if total > len(rows) {
		fmt.Fprintf(stdout, "%d more; use --limit\n", total-len(rows))
	}
	return nil
}

const hlOn, hlOff = "\x02", "\x03"

// color returns an ANSI sequence only when stdout is a terminal.
func color(seq string) string {
	if fi, err := os.Stdout.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 && os.Getenv("NO_COLOR") == "" {
		return seq
	}
	return ""
}

func load(g globals, ref string) (*vault.Vault, *store.SessionRow, []model.Message, error) {
	v, err := open(g)
	if err != nil {
		return nil, nil, nil, err
	}
	key, err := v.Store.Resolve(ref)
	if err != nil {
		v.Close()
		return nil, nil, nil, err
	}
	row, msgs, err := v.Store.Session(key)
	if err != nil {
		v.Close()
		return nil, nil, nil, err
	}
	return v, row, msgs, nil
}

func resumeOf(r *store.SessionRow) string {
	return agents.Resume(&model.Session{Agent: r.Agent, ID: r.ID, Project: r.Project, Version: r.Version})
}

func cmdShow(g globals, args []string, stdout io.Writer) error {
	fs := newFlags("show")
	tools := fs.Bool("tools", false, "include tool calls and results")
	pos, err := parse(fs, args)
	if err != nil || len(pos) != 1 {
		return errors.New("usage: agentattic show <session id or prefix> [--tools]")
	}
	v, row, msgs, err := load(g, pos[0])
	if err != nil {
		return err
	}
	defer v.Close()
	return export.Markdown(stdout, *row, msgs, export.Options{IncludeTools: *tools, Resume: resumeOf(row)})
}

func cmdExport(g globals, args []string, stdout io.Writer) error {
	fs := newFlags("export")
	format := fs.String("format", "md", "md or json")
	redactF := fs.Bool("redact", false, "mask API keys, tokens, passwords and e-mail addresses")
	out := fs.String("o", "", "output file (default stdout); with --all, an output directory")
	all := fs.Bool("all", false, "export every session into the -o directory")
	thinking := fs.Bool("thinking", false, "include reasoning blocks")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	opts := export.Options{Redact: *redactF, IncludeTools: true, Thinking: *thinking}
	write := func(w io.Writer, row *store.SessionRow, msgs []model.Message) error {
		opts.Resume = resumeOf(row)
		if *format == "json" {
			return export.JSON(w, *row, msgs, opts)
		}
		return export.Markdown(w, *row, msgs, opts)
	}
	if *all {
		if *out == "" {
			return errors.New("--all needs -o <directory>")
		}
		v, err := open(g)
		if err != nil {
			return err
		}
		defer v.Close()
		if err := os.MkdirAll(*out, 0o700); err != nil {
			return err
		}
		n := 0
		for off := 0; ; off += 500 {
			rows, _, err := v.Store.Sessions(store.Filter{Limit: 500, Offset: off})
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				break
			}
			for _, r := range rows {
				row, msgs, err := v.Store.Session(r.Key)
				if err != nil {
					return err
				}
				name := fmt.Sprintf("%s-%s-%s.%s", row.UpdatedAt[:min(10, len(row.UpdatedAt))], row.Agent, row.ID, *format)
				f, err := os.OpenFile(filepath.Join(*out, name), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
				if err != nil {
					return err
				}
				err = write(f, row, msgs)
				f.Close()
				if err != nil {
					return err
				}
				n++
			}
		}
		fmt.Fprintf(stdout, "exported %d sessions to %s\n", n, *out)
		return nil
	}
	if len(pos) != 1 {
		return errors.New("usage: agentattic export <session> [--format md|json] [--redact] [-o file]")
	}
	v, row, msgs, err := load(g, pos[0])
	if err != nil {
		return err
	}
	defer v.Close()
	w := stdout
	if *out != "" {
		f, err := os.OpenFile(*out, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer f.Close()
		w = f
	}
	return write(w, row, msgs)
}

func cmdResume(g globals, args []string, stdout io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: agentattic resume <session id or prefix>")
	}
	v, row, _, err := load(g, args[0])
	if err != nil {
		return err
	}
	defer v.Close()
	cmd := resumeOf(row)
	if cmd == "" {
		return fmt.Errorf("%s sessions cannot be resumed from a terminal; open it in the app, or read it with 'agentattic show %s'", row.Version, row.ID[:min(8, len(row.ID))])
	}
	fmt.Fprintln(stdout, cmd)
	if !row.SourcePresent {
		fmt.Fprintln(os.Stderr, "note: the agent deleted this transcript; run 'agentattic restore "+row.ID+"' first")
	}
	return nil
}

func cmdRestore(g globals, args []string, stdout io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: agentattic restore <session id or prefix>")
	}
	v, row, _, err := load(g, args[0])
	if err != nil {
		return err
	}
	defer v.Close()
	if err := v.Restore(row.VaultPath, row.SourcePath); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "restored %s\nresume it with:\n  %s\n", row.SourcePath, resumeOf(row))
	return nil
}

func cmdTag(g globals, args []string, stdout io.Writer) error {
	if len(args) < 2 {
		return errors.New("usage: agentattic tag <session> <tag>…")
	}
	v, err := open(g)
	if err != nil {
		return err
	}
	defer v.Close()
	key, err := v.Store.Resolve(args[0])
	if err != nil {
		return err
	}
	for _, t := range args[1:] {
		if err := v.Store.AddTag(key, t); err != nil {
			return err
		}
	}
	fmt.Fprintln(stdout, "tagged", key)
	return nil
}

func cmdStats(g globals, args []string, stdout io.Writer) error {
	fs := newFlags("stats")
	asJSON := fs.Bool("json", false, "JSON output")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	v, err := open(g)
	if err != nil {
		return err
	}
	defer v.Close()
	st, err := v.Store.Stats()
	if err != nil {
		return err
	}
	if *asJSON {
		return json.NewEncoder(stdout).Encode(st)
	}
	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintf(tw, "sessions\t%d\n", st.Sessions)
	for _, a := range st.PerAgent {
		fmt.Fprintf(tw, "  %s\t%d\n", a.Name, a.Count)
	}
	fmt.Fprintf(tw, "messages\t%d\n", st.Messages)
	fmt.Fprintf(tw, "tool calls\t%d\n", st.ToolCalls)
	fmt.Fprintf(tw, "projects\t%d\n", st.Projects)
	fmt.Fprintf(tw, "rescued\t%d (agent deleted the original)\n", st.Rescued)
	fmt.Fprintf(tw, "raw backup\t%d files, %.1f MiB, %d earlier versions\n", st.RawFiles, float64(st.RawBytes)/(1<<20), st.Versions)
	if st.Oldest != "" {
		fmt.Fprintf(tw, "range\t%s → %s\n", st.Oldest[:10], st.Newest[:min(10, len(st.Newest))])
	}
	fmt.Fprintf(tw, "vault\t%s\n", g.data)
	return tw.Flush()
}

func cmdDoctor(g globals, stdout io.Writer) error {
	fmt.Fprintf(stdout, "agentattic %s\nhome   %s\nvault  %s\n\n", version, g.home, g.data)
	type drow struct{ mark, name, path, info string }
	var found []drow
	for _, a := range agents.All() {
		for _, r := range a.Roots(g.home) {
			n, oldest := 0, time.Time{}
			info, err := os.Stat(r.Path)
			if err != nil || !info.IsDir() {
				found = append(found, drow{"·", rootName(a, r), r.Path, "not found"})
				continue
			}
			filepath.WalkDir(r.Path, func(p string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return nil
				}
				rel, _ := filepath.Rel(r.Path, p)
				if a.Classify(filepath.ToSlash(rel)) == agents.Index {
					n++
					if fi, err := d.Info(); err == nil && (oldest.IsZero() || fi.ModTime().Before(oldest)) {
						oldest = fi.ModTime()
					}
				}
				return nil
			})
			s := fmt.Sprintf("%d sessions", n)
			if !oldest.IsZero() {
				s += ", oldest " + oldest.Format("2006-01-02")
			}
			found = append(found, drow{"✓", rootName(a, r), r.Path, s})
		}
		if sn, ok := a.(agents.Snapshotter); ok {
			for _, src := range sn.SnapshotSources(g.home) {
				name := a.DisplayName() + " " + strings.ToUpper(src.Label)
				if _, err := os.Stat(src.Path); err != nil {
					found = append(found, drow{"·", name, src.Path, "not found"})
					continue
				}
				snaps, err := sn.Snapshots(src)
				if err != nil {
					found = append(found, drow{"✗", name, src.Path, "unreadable: " + err.Error()})
					continue
				}
				found = append(found, drow{"✓", name, src.Path, fmt.Sprintf("%d sessions (experimental)", len(snaps))})
			}
		}
	}
	w := 0
	for _, r := range found {
		w = max(w, len([]rune(r.path)))
	}
	for _, r := range found {
		fmt.Fprintf(stdout, "%s %-12s %-*s  %s\n", r.mark, r.name, w, r.path, r.info)
	}
	days, explicit := config.ClaudeRetentionDays(g.home)
	src := "default"
	if explicit {
		src = "from settings.json"
	}
	fmt.Fprintf(stdout, "\nClaude Code cleanupPeriodDays: %d (%s)\n", days, src)
	v, err := open(g)
	if err != nil {
		return err
	}
	defer v.Close()
	// sessions the agent will delete within 7 days, and whether we hold them
	rows, _, err := v.Store.Sessions(store.Filter{Agents: []string{"claude"}, Status: "live", Limit: 500})
	if err != nil {
		return err
	}
	soon := 0
	for _, r := range rows {
		if fi, err := os.Stat(r.SourcePath); err == nil && time.Since(fi.ModTime()) > time.Duration(days-7)*24*time.Hour {
			soon++
		}
	}
	fmt.Fprintf(stdout, "Claude sessions due for deletion within 7 days: %d (all already backed up)\n", soon)
	st, err := v.Store.Stats()
	if err == nil {
		fmt.Fprintf(stdout, "Vault: %d sessions, %d rescued after deletion\n", st.Sessions, st.Rescued)
	}
	return nil
}

func cmdReindex(g globals, stdout io.Writer) error {
	v, err := open(g)
	if err != nil {
		return err
	}
	defer v.Close()
	n, err := v.Reindex()
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "reindexed %d sessions from raw backups\n", n)
	return nil
}

func cmdService(g globals, args []string, stdout io.Writer) error {
	fs := newFlags("service")
	write := fs.Bool("install", false, "write the service file (you still enable it yourself)")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	u, err := service.For(runtime.GOOS, exe, g.home)
	if err != nil {
		return err
	}
	if !*write {
		fmt.Fprintf(stdout, "# %s\n%s\n# enable with:\n#   %s\n", u.Path, u.Content, u.Enable)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(u.Path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(u.Path, []byte(u.Content), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "wrote %s\nenable it with:\n  %s\n", u.Path, u.Enable)
	return nil
}

func cmdDemo(args []string, stdout io.Writer) error {
	fs := newFlags("demo")
	n := fs.Int("n", 72, "number of sessions")
	seed := fs.Uint64("seed", 7, "random seed")
	pos, err := parse(fs, args)
	if err != nil || len(pos) != 1 {
		return errors.New("usage: agentattic demo <empty directory> [--n 72] [--seed 7]")
	}
	dir, _ := filepath.Abs(pos[0])
	home := filepath.Join(dir, "home")
	data := filepath.Join(dir, "vault")
	sessions, err := demo.Generate(demo.Options{Home: home, N: *n, Seed: *seed})
	if err != nil {
		return err
	}
	v, err := vault.Open(data, home)
	if err != nil {
		return err
	}
	defer v.Close()
	if _, err := v.Sync(); err != nil {
		return err
	}
	// simulate Claude Code's 30-day retention sweep
	deleted := 0
	for _, s := range sessions {
		if s.Agent == "claude" && time.Since(s.Updated) > 30*24*time.Hour {
			if err := os.Remove(s.Path); err == nil {
				deleted++
			}
		}
	}
	rep, err := v.Sync()
	if err != nil {
		return err
	}
	for i, s := range sessions {
		key := s.Agent + ":" + s.ID
		if i%3 == 0 {
			for _, t := range s.Tags {
				v.Store.AddTag(key, t)
			}
		}
		if i%11 == 0 {
			v.Store.SetStarred(key, true)
		}
	}
	fmt.Fprintf(stdout, "created %d synthetic sessions; simulated Claude Code deleting %d older than 30 days (%d rescued)\n\ntry it:\n  agentattic --home %s --data %s serve\n",
		len(sessions), deleted, rep.Gone, agents.ShellQuote(home), agents.ShellQuote(data))
	return nil
}

// rootName labels a scanned folder in doctor output.
func rootName(a agents.Adapter, r agents.Root) string {
	if a.Name() == "cursor" {
		return "Cursor Agent"
	}
	return a.DisplayName()
}

// Command docket is a terminal planner: issues, code reviews and messages
// from the sources you configure, by day, week and month.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/alibori/docket-tui/internal/config"
	"github.com/alibori/docket-tui/internal/refresh"
	"github.com/alibori/docket-tui/internal/sources"
	"github.com/alibori/docket-tui/internal/store"
	"github.com/alibori/docket-tui/internal/ui"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "docket:", err)
		os.Exit(1)
	}
}

func run() error {
	guard := flag.String("guard", "", "internal: PreToolUse hook for the claude run; blocks tools not in this comma list")
	guardPin := flag.String("guard-pin", "", "internal: with --guard, tool=JSON: that tool only with exactly these input values")
	demo := flag.Bool("demo", false, "show made-up items from an in-memory cache")
	printOnly := flag.Bool("print", false, "refresh the sources, print the items and exit (no TUI)")
	withAll := flag.Bool("all", false, "with --print: also run on-demand sources (like a Claude mail check)")
	resetDismissed := flag.Bool("reset-dismissed", false, "show every item hidden with x again, then exit")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *guard != "" {
		os.Exit(sources.Guard(*guard, *guardPin, os.Stdin, os.Stderr))
	}
	if *showVersion {
		fmt.Println("docket", version())
		return nil
	}

	// Logs go to a file: anything on stdout would corrupt the TUI.
	if err := os.MkdirAll(config.StateDir(), 0o700); err != nil {
		return err
	}
	logPath := filepath.Join(config.StateDir(), "docket.log")
	// One old log is kept, so the file never grows past about twice maxLog.
	if fi, err := os.Stat(logPath); err == nil && fi.Size() > maxLog {
		_ = os.Rename(logPath, logPath+".old") // failing only means the log keeps growing
	}
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer logFile.Close()
	slog.SetDefault(slog.New(slog.NewTextHandler(logFile, nil)))

	cfgPath := filepath.Join(config.Dir(), "config.toml")
	cfg, created := config.Defaults(), false
	if _, err := os.Stat(cfgPath); !*demo || err == nil { // --demo writes no config of its own
		if cfg, created, err = config.Load(cfgPath); err != nil {
			return err // unparsable file: don't let the settings form overwrite it
		}
	}
	exe, err := os.Executable()
	if err != nil {
		slog.Error("own binary, for the Claude tool guard", "err", err)
	}
	env := sources.Env{Exe: exe, StateDir: config.StateDir()}
	opts := ui.Options{Config: cfg, ConfigPath: cfgPath, Env: env, Sources: buildSources(*demo, env)}
	if opts.Theme, err = config.LoadTheme(config.Dir(), cfg.Theme); err != nil {
		slog.Warn("theme", "err", err)
		opts.Notice, opts.NoticeErr = err.Error()+". Using the built-in theme.", true
	}
	if created {
		opts.Notice, opts.NoticeErr = "Welcome! Press s to add sources (Jira, mail…). GitHub uses your gh login.", false
	}

	dbPath := ":memory:"
	if !*demo {
		cacheDir, err := os.UserCacheDir()
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Join(cacheDir, "docket"), 0o700); err != nil {
			return err
		}
		dbPath = filepath.Join(cacheDir, "docket", "docket.db")
	}
	st, err := store.Open(dbPath)
	if err != nil {
		return fmt.Errorf("open cache %s: %w", dbPath, err)
	}
	defer st.Close()
	opts.Store = st
	if !*demo {
		// Sources removed from the config (by hand, or before docket forgot
		// them on delete) leave nothing behind on screen.
		if err := st.Keep(cfg.Names()); err != nil {
			slog.Warn("forget removed sources", "err", err)
		}
	}

	if *resetDismissed {
		n, err := st.ResetDismissed()
		if err == nil {
			fmt.Printf("restored %d dismissed items\n", n)
		}
		return err
	}
	if *printOnly {
		srcs, err := opts.Sources(cfg)
		if err != nil {
			fmt.Fprintln(os.Stderr, "sources left out:", err)
		}
		return printItems(st, srcs, *withAll)
	}

	// Quitting cancels ctx: a mail check (the claude process) or a Jira/GitHub
	// request still running is stopped instead of carrying on after exit.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	opts.Ctx, opts.Jobs = ctx, &sync.WaitGroup{}

	slog.Info("start", "demo", *demo, "db", dbPath)
	_, err = tea.NewProgram(ui.New(opts)).Run()
	cancel()
	stopped := make(chan struct{})
	go func() { opts.Jobs.Wait(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		slog.Warn("quit: background work did not stop in time")
	}
	return err
}

// maxLog is the size at which the log starts over (the old one is kept).
const maxLog = 10 << 20

// version is the module version go install stamps in, or the VCS revision
// of a build from a clone.
func version() string {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	if v := bi.Main.Version; v != "" && v != "(devel)" {
		return v
	}
	for _, s := range bi.Settings {
		if s.Key == "vcs.revision" && len(s.Value) >= 12 {
			return "devel " + s.Value[:12]
		}
	}
	return "devel"
}

// buildSources returns a function building the configured sources; the
// ones with problems are left out and named in its error.
func buildSources(demo bool, env sources.Env) func(config.Config) ([]sources.Instance, error) {
	return func(cfg config.Config) ([]sources.Instance, error) {
		if demo {
			return sources.DemoInstances(), nil
		}
		return cfg.Instances(env)
	}
}

// printItems syncs the sources (on-demand ones only if asked), then prints
// the cache.
func printItems(st *store.Store, srcs []sources.Instance, all bool) error {
	for _, in := range srcs {
		if in.OnDemand && !all {
			continue
		}
		if r := refresh.Run(context.Background(), st, in); r.Err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", r.Source, r.Err)
		} else {
			fmt.Fprintf(os.Stderr, "%s: %d items\n", r.Source, r.Count)
		}
	}
	items, err := st.Items()
	if err != nil {
		return err
	}
	for _, it := range items {
		due := "-"
		if it.Due != nil {
			due = it.Due.Format("2006-01-02")
		}
		fmt.Printf("%-7s %-11s p%d %-10s %-34s %s\n", it.Source, it.Kind, it.Priority, due, it.Status, it.Title)
	}
	return nil
}

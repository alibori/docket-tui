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
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/alibori/docket-tui/internal/config"
	"github.com/alibori/docket-tui/internal/refresh"
	"github.com/alibori/docket-tui/internal/sources"
	"github.com/alibori/docket-tui/internal/standup"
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
	demo := flag.Bool("demo", false, "show made-up items from an in-memory cache")
	printOnly := flag.Bool("print", false, "refresh the sources, print the items and exit (no TUI)")
	withAll := flag.Bool("all", false, "with --print: also run on-demand sources (slow or costly ones, like mail)")
	standupOnly := flag.Bool("standup", false, "print what to say at the standup and exit (no TUI)")
	resetDismissed := flag.Bool("reset-dismissed", false, "show every item hidden with x, z or Z again, then exit")
	profile := flag.String("profile", "", "open a separate docket `name`, e.g. work: its own sources, tokens and cache")
	create := flag.Bool("create", false, "with --profile: make that profile")
	showVersion := flag.Bool("version", false, "print the version and exit")
	updateNow := flag.Bool("update", false, "replace this docket with the latest release and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println("docket", version())
		return nil
	}
	if *updateNow {
		return selfUpdate()
	}

	if err := config.UseProfile(*profile, *create); err != nil {
		return err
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
	if p := config.Profile(); p != "" {
		slog.SetDefault(slog.With("profile", p)) // the profiles share the log
	}

	cfgPath := filepath.Join(config.ProfileDir(config.Dir()), "config.toml")
	cfg, created := config.Config{}, false
	if _, err := os.Stat(cfgPath); !*demo || err == nil { // --demo writes no config of its own
		if cfg, created, err = config.Load(cfgPath); err != nil {
			return err // unparsable file: don't let the settings form overwrite it
		}
	}
	opts := ui.Options{Config: cfg, ConfigPath: cfgPath, Profile: config.Profile(), Version: shortVersion(version()), Sources: buildSources(*demo)}
	if opts.Theme, err = config.LoadTheme(config.Dir(), cfg.Theme); err != nil {
		slog.Warn("theme", "err", err)
		opts.Notice, opts.NoticeErr = err.Error()+". Using the built-in theme.", true
	}
	if err := cfg.CheckNotifications(); err != nil {
		slog.Warn("notifications", "err", err)
		if opts.Notice == "" {
			opts.Notice, opts.NoticeErr = err.Error()+". They are off.", true
		}
	}
	if created {
		opts.Notice, opts.NoticeErr = "Welcome! Press s to add your first source.", false
	}

	dbPath := ":memory:"
	if !*demo {
		cacheDir, err := os.UserCacheDir()
		if err != nil {
			return err
		}
		cacheDir = config.ProfileDir(filepath.Join(cacheDir, "docket"))
		if err := os.MkdirAll(cacheDir, 0o700); err != nil {
			return err
		}
		dbPath = filepath.Join(cacheDir, "docket.db")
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
			fmt.Printf("restored %d hidden items\n", n)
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

	if *standupOnly {
		srcs, err := opts.Sources(cfg)
		if err != nil {
			fmt.Fprintln(os.Stderr, "sources left out:", err)
		}
		return printStandup(st, srcs, *demo)
	}

	// Quitting cancels ctx: a program or request still running is stopped instead of carrying on after exit.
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

// shortVersion is v for the status bar: a release as it is, and the long
// version of a build between releases (v0.4.1-0.<date>-<commit>) as its commit.
func shortVersion(v string) string {
	if strings.Count(v, "-") < 2 {
		return v
	}
	commit := v[strings.LastIndex(v, "-")+1:]
	return "dev " + commit[:min(7, len(commit))]
}

// buildSources returns a function building the configured sources; the
// ones with problems are left out and named in its error.
func buildSources(demo bool) func(config.Config) ([]sources.Instance, error) {
	return func(cfg config.Config) ([]sources.Instance, error) {
		if demo {
			return sources.DemoInstances(), nil
		}
		return cfg.Instances()
	}
}

// printStandup prints the standup's text; what is missing from it goes to
// standard error, so that a pipe gets only the text. The demo's cache starts
// empty, so it is filled first.
func printStandup(st *store.Store, srcs []sources.Instance, demo bool) error {
	ctx := context.Background()
	if demo {
		for _, in := range srcs {
			if r := refresh.Run(ctx, st, in); r.Err != nil {
				return r.Err
			}
		}
	}
	r, err := standup.Write(ctx, st, srcs, time.Now())
	if err != nil {
		return err
	}
	for _, f := range r.Failed {
		fmt.Fprintln(os.Stderr, "finished work is missing from", f)
	}
	for _, l := range r.Unasked {
		fmt.Fprintln(os.Stderr, l, "can't tell what you finished")
	}
	if n := r.DoingNote(); n != "" {
		fmt.Fprintln(os.Stderr, n)
	}
	fmt.Println(r.Text)
	return nil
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

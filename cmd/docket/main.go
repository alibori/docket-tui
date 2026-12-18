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
	"strings"
	gosync "sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/alibori/docket-tui/internal/config"
	"github.com/alibori/docket-tui/internal/sources"
	"github.com/alibori/docket-tui/internal/store"
	docketsync "github.com/alibori/docket-tui/internal/sync"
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
	printOnly := flag.Bool("print", false, "refresh Jira and GitHub, print the items and exit (no TUI)")
	withAll := flag.Bool("all", false, "with --print: also run on-demand sources (like a Claude mail check)")
	resetDismissed := flag.Bool("reset-dismissed", false, "show every item hidden with x again, then exit")
	flag.Parse()
	if *guard != "" {
		os.Exit(sources.Guard(*guard, *guardPin, os.Stdin, os.Stderr))
	}

	// Logs go to a file: anything on stdout would corrupt the TUI.
	if err := os.MkdirAll(config.StateDir(), 0o700); err != nil {
		return err
	}
	logFile, err := os.OpenFile(filepath.Join(config.StateDir(), "docket.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer logFile.Close()
	slog.SetDefault(slog.New(slog.NewTextHandler(logFile, nil)))

	cfgPath := filepath.Join(config.Dir(), "config.toml")
	cfg, created, err := config.Load(cfgPath)
	if err != nil {
		return err // unparsable file: don't let the settings form overwrite it
	}
	exe, err := os.Executable()
	if err != nil {
		slog.Error("own binary, for the Claude tool guard", "err", err)
	}
	env := sources.Env{Exe: exe, StateDir: config.StateDir()}
	opts := ui.Options{Config: cfg, ConfigPath: cfgPath, Env: env, Sources: buildSources(*demo, env)}
	// A source with a problem is left out and named in the footer, so it can
	// be fixed from the settings form.
	if _, err := cfg.Instances(env); err != nil && !*demo {
		slog.Warn("config", "err", err)
		opts.Notice, opts.NoticeErr = "Settings problem: "+strings.ReplaceAll(err.Error(), "\n", "; ")+". Press s to fix.", true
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

	if *resetDismissed {
		n, err := st.ResetDismissed()
		if err == nil {
			fmt.Printf("restored %d dismissed items\n", n)
		}
		return err
	}
	if *printOnly {
		return printItems(st, opts.Sources(cfg), *withAll)
	}

	// Quitting cancels ctx: a mail check (the claude process) or a Jira/GitHub
	// request still running is stopped instead of carrying on after exit.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	opts.Ctx, opts.Jobs = ctx, &gosync.WaitGroup{}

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

// buildSources returns a function building the configured sources.
func buildSources(demo bool, env sources.Env) func(config.Config) []sources.Instance {
	return func(cfg config.Config) []sources.Instance {
		if demo {
			return sources.DemoInstances()
		}
		srcs, err := cfg.Instances(env) // the ones with problems are left out
		if err != nil {
			slog.Warn("sources left out", "err", err)
		}
		return srcs
	}
}

// printItems syncs the sources (on-demand ones only if asked), then prints
// the cache.
func printItems(st *store.Store, srcs []sources.Instance, all bool) error {
	for _, in := range srcs {
		if in.OnDemand && !all {
			continue
		}
		if r := docketsync.Run(context.Background(), st, in); r.Err != nil {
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

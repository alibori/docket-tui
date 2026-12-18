// Command docket is a read-only terminal planner for Jira, GitHub and mail.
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

	"docket/internal/config"
	"docket/internal/sources"
	"docket/internal/store"
	docketsync "docket/internal/sync"
	"docket/internal/ui"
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
	opts := ui.Options{Config: cfg, ConfigPath: cfgPath, Sources: buildSources(*demo)}
	// Problems below are shown in the footer, not fatal, so they can be
	// fixed from the settings form.
	if cfg.Jira.APIToken, err = config.JiraToken(); err != nil {
		slog.Error("keyring", "err", err)
		opts.Notice, opts.NoticeErr = "Can't read the Jira token from your keyring: "+err.Error(), true
	}
	if err := cfg.Validate(); err != nil {
		slog.Warn("config", "err", err)
		opts.Notice, opts.NoticeErr = "Settings problem: "+strings.ReplaceAll(err.Error(), "\n", "; ")+". Press s to fix.", true
	}
	opts.Config = cfg
	if created {
		opts.Notice, opts.NoticeErr = "Welcome! Press s to connect Jira. GitHub uses your gh login.", false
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

// buildSources returns a function building the enabled sources from a config.
func buildSources(demo bool) func(config.Config) []sources.Instance {
	return func(cfg config.Config) []sources.Instance {
		if demo {
			return sources.DemoInstances()
		}
		var srcs []sources.Instance
		if j := cfg.Jira; j.Enabled() {
			srcs = append(srcs, sources.Instance{Name: "jira", Label: "Jira", HideStatuses: j.HideStatuses, StatusOrder: j.StatusOrder,
				Src: &sources.Jira{BaseURL: j.BaseURL, Email: j.Email, Token: j.APIToken, JQL: j.JQL}})
		}
		srcs = append(srcs, sources.Instance{Name: "github", Label: "GitHub", Src: sources.GitHub{Orgs: cfg.GitHub.Orgs}})
		if c := cfg.Claude; c.Enabled() {
			env, prog, err := c.Split()
			exe, err2 := os.Executable()
			if err == nil && err2 == nil { // else Validate's notice / the log says why
				srcs = append(srcs, sources.Instance{Name: "mail", Label: "Mail", OnDemand: true,
					Interval: time.Duration(c.IntervalMinutes) * time.Minute,
					Src: sources.Claude{Program: prog, Env: env, Tools: c.AllowedTools, DraftTool: c.DraftTool, MarkReadTool: c.MarkReadTool, Dir: config.StateDir(), Guard: exe}})
			} else if err2 != nil {
				slog.Error("claude: cannot find own binary for the tool guard", "err", err2)
			}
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

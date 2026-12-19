// Command docket-claude-mail is an add-on for docket: your mail, read and
// answered by your own claude CLI. docket runs it as a command source.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/alibori/docket-tui/internal/claudemail"
	"github.com/alibori/docket-tui/internal/model"
)

const usage = `docket-claude-mail: your mail in docket, read by your own claude CLI.

  docket-claude-mail init         write the settings file, to check and edit
  docket-claude-mail list         unread mail, as JSON
  docket-claude-mail details ID   one thread, as JSON
  docket-claude-mail read ID      mark one thread read
  docket-claude-mail draft ID     save a reply draft; instructions on standard input

docket runs all but init for you: see the README for its settings.
`

func main() {
	flag.Usage = func() { fmt.Fprint(os.Stderr, usage); flag.PrintDefaults() } //nolint:errcheck // nowhere to report it
	guard := flag.String("guard", "", "internal: PreToolUse hook for the claude run; blocks tools not in this comma list")
	pin := flag.String("guard-pin", "", "internal: with --guard, tool=JSON: that tool only with exactly these input values")
	path := flag.String("config", filepath.Join(xdg("XDG_CONFIG_HOME", ".config"), "claude-mail.toml"), "the settings file, e.g. one per account")
	flag.Parse()
	if *guard != "" {
		os.Exit(claudemail.Guard(*guard, *pin, os.Stdin, os.Stderr))
	}
	// docket asks with SIGTERM when it quits or you close a mail: claude, in
	// a process group of its own, is stopped through ctx.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	if err := run(ctx, *path, flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1) // docket shows the first line of standard error
	}
}

func run(ctx context.Context, path string, args []string) error {
	var action, id string
	switch len(args) {
	case 1:
		action = args[0]
	case 2:
		action, id = args[0], args[1]
	}
	if needsID := map[string]bool{"init": false, "list": false, "details": true, "read": true, "draft": true}; len(args) > 2 ||
		action == "" || needsID[action] != (id != "") {
		flag.Usage()
		return errors.New("unknown command")
	}
	if action == "init" {
		return writeSettings(path)
	}

	dir := xdg("XDG_STATE_HOME", filepath.Join(".local", "state"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	logTo(filepath.Join(dir, "claude-mail.log"))
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("find this program, for the tool guard: %w", err)
	}
	c, err := claudemail.Load(path, exe, dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("no settings yet: run docket-claude-mail init, then check %s", path)
	case err != nil:
		return fmt.Errorf("%s: %w", path, err)
	}

	switch action {
	case "list":
		items, err := c.Fetch(ctx, time.Time{})
		if err != nil {
			return err
		}
		return print(wire(items))
	case "details":
		d, err := c.Details(ctx, id)
		if err != nil {
			return err
		}
		return print(d)
	case "read":
		return c.MarkRead(ctx, id)
	case "draft":
		instructions, err := io.ReadAll(os.Stdin)
		if err != nil {
			return err
		}
		d, err := c.Draft(ctx, id, string(instructions))
		if err != nil {
			return err
		}
		return print(d)
	}
	return errors.New("unknown command")
}

// item is a mail as docket's command sources read it.
type item struct {
	ID       string     `json:"id"`
	Ref      string     `json:"ref"` // the thread's id; "" if Claude gave none
	Title    string     `json:"title"`
	Kind     string     `json:"kind"`
	Status   string     `json:"status"`
	Stage    string     `json:"stage"`
	Priority int        `json:"priority"`
	Due      *time.Time `json:"due"`
	Updated  time.Time  `json:"updated"`
	URL      string     `json:"url"`
	Detail   string     `json:"detail"`
	Inferred bool       `json:"inferred"`
}

func wire(items []model.Item) []item {
	out := []item{} // [] and not null when there is no mail
	for _, it := range items {
		out = append(out, item{ID: it.ID, Ref: it.Ref, Title: it.Title, Kind: it.Kind, Status: it.Status, Stage: it.Stage,
			Priority: it.Priority, Due: it.Due, Updated: it.UpdatedAt, URL: it.URL, Detail: it.Detail, Inferred: it.Inferred})
	}
	return out
}

func print(v any) error { return json.NewEncoder(os.Stdout).Encode(v) }

// writeSettings writes the settings file, never over an existing one.
func writeSettings(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.WriteString(claudemail.Template); err != nil {
		return err
	}
	fmt.Println("Wrote " + path + ": check it, above all allowed_tools.")
	return nil
}

// maxLog is the size at which the log starts over (the old one is kept).
const maxLog = 10 << 20

// logTo sends the log to a file: standard error is for the one line docket
// shows. Without the file there is no log, which is no reason not to run.
func logTo(path string) {
	if fi, err := os.Stat(path); err == nil && fi.Size() > maxLog {
		_ = os.Rename(path, path+".old") // failing only means the log keeps growing
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		slog.SetDefault(slog.New(slog.DiscardHandler))
		return
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(f, nil))) // open until the program ends
}

// xdg is docket's folder under the one env names, or under ~/fallback.
func xdg(env, fallback string) string {
	if d := os.Getenv(env); d != "" {
		return filepath.Join(d, "docket")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, fallback, "docket")
}

package sources

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/alibori/docket-tui/internal/model"
)

// Command is a source made of any program that prints its items as JSON:
// a way to add Linear, GitLab, a calendar or anything else without
// changing docket.
type Command struct {
	Program string
	Args    []string
	Env     []string // extra VAR=value
	Kind    string   // for items that don't say theirs
}

// commandTimeout stops a program that hangs.
const commandTimeout = time.Minute

// commandItem is one element of the program's JSON array.
type commandItem struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Kind     string  `json:"kind"`
	Status   string  `json:"status"`
	Stage    string  `json:"stage"`
	Priority int     `json:"priority"`
	Due      *string `json:"due"`
	Updated  *string `json:"updated"`
	URL      string  `json:"url"`
	Detail   string  `json:"detail"`
}

// Fetch runs the program and reads its standard output: a JSON array of
// items. Invalid elements are dropped and logged; a failing run is an
// error with the first line of its standard error.
func (c Command) Fetch(ctx context.Context, _ time.Time) ([]model.Item, error) {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.Program, c.Args...)
	cmd.Env = append(os.Environ(), c.Env...)
	ownGroup(cmd) // a timeout kills the program and whatever it started
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, fmt.Errorf("%s took more than %s", c.Program, commandTimeout)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w %s", c.Program, err, firstLine(stderr.String()))
	}
	return parseCommand(out, c.Kind, time.Now())
}

func parseCommand(out []byte, kind string, now time.Time) ([]model.Item, error) {
	var raws []json.RawMessage
	if err := json.Unmarshal(out, &raws); err != nil {
		return nil, fmt.Errorf("the output is not a JSON array of items: %w", err)
	}
	items := []model.Item{}
	seen := map[string]bool{}
	for _, raw := range raws {
		it, err := commandToItem(raw, kind, now)
		if err == nil && seen[it.ID] {
			err = fmt.Errorf("id %q twice", it.ID)
		}
		if err != nil {
			slog.Warn("command: dropped element", "err", err, "element", firstLine(string(raw)))
			continue
		}
		seen[it.ID] = true
		items = append(items, it)
	}
	return items, nil
}

func commandToItem(raw json.RawMessage, kind string, now time.Time) (model.Item, error) {
	var c commandItem
	if err := json.Unmarshal(raw, &c); err != nil {
		return model.Item{}, err
	}
	c.Title = strings.Join(strings.Fields(c.Title), " ")
	switch {
	case c.ID == "" || len(c.ID) > 200:
		return model.Item{}, errors.New("id must be 1 to 200 characters")
	case c.Title == "":
		return model.Item{}, errors.New("empty title")
	case c.Priority < 0 || c.Priority > 5:
		return model.Item{}, fmt.Errorf("priority %d is not 0 to 5", c.Priority)
	}
	it := model.Item{ID: c.ID, Title: c.Title, Kind: cmp.Or(c.Kind, kind), Status: c.Status, Stage: c.Stage,
		Priority: c.Priority, Detail: c.Detail, UpdatedAt: now}
	if !slices.Contains(model.Kinds, it.Kind) {
		return model.Item{}, fmt.Errorf("kind %q is not one of %s", it.Kind, strings.Join(model.Kinds, ", "))
	}
	if it.Stage != "" && !slices.Contains([]string{model.StageTodo, model.StageDoing, model.StageDone}, it.Stage) {
		return model.Item{}, fmt.Errorf("stage %q is not todo, doing or done", it.Stage)
	}
	if c.Due != nil && *c.Due != "" {
		d, err := parseDue(*c.Due)
		if err != nil {
			return model.Item{}, err
		}
		it.Due = &d
	}
	if c.Updated != nil && *c.Updated != "" {
		d, err := parseDue(*c.Updated)
		if err != nil {
			return model.Item{}, fmt.Errorf("updated: %w", err)
		}
		it.UpdatedAt = d
	}
	if strings.HasPrefix(c.URL, "https://") || strings.HasPrefix(c.URL, "http://") { // never a file or a flag
		it.URL = c.URL
	}
	return it, nil
}

var commandType = Type{
	Name: "command", Label: "Command", About: "any program that prints items as JSON (Linear, GitLab, …)",
	Fields: append([]Field{
		{Key: "command", Label: "Command", Required: true, Placeholder: "~/bin/linear-to-docket --team web",
			Help: "The program to run and its arguments, optionally after VAR=value settings. No shell: quotes, pipes and $(…) don't work, so put those in a script. It must print a JSON array of items; see the README."},
		{Key: "kind", Label: "Kind", Default: model.KindIssue,
			Help: "What its items are when they don't say: issue, review, change or message. It decides their tab."},
		{Key: "interval_minutes", Label: "Refresh (min)", Kind: Number, Default: "0",
			Help: "Minutes between automatic refreshes, besides at start and on r. 0 = only then."},
	}, issueFields...),
	New: func(s Settings, _ Env) (Source, error) {
		env, prog, args, err := splitCommandLine(s.Str("command"), true)
		if err != nil {
			return nil, err
		}
		if _, err := exec.LookPath(prog); err != nil {
			return nil, fmt.Errorf("can't find the program %q: check the spelling, or use its full path", prog)
		}
		if k := s.Str("kind"); !slices.Contains(model.Kinds, k) {
			return nil, fmt.Errorf("kind %q is not one of %s", k, strings.Join(model.Kinds, ", "))
		}
		return Command{Program: prog, Args: args, Env: env, Kind: s.Str("kind")}, nil
	},
}

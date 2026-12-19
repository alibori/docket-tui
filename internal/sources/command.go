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
	"github.com/alibori/docket-tui/internal/proc"
)

// Command is a source made of programs that print JSON: a way to add
// Linear, GitLab, a calendar or anything else without changing docket.
// List is required; each of the others turns on one action.
type Command struct {
	List     program // prints the items
	Show     program // prints one item in full (Details)
	MarkAs   program // marks one message read at its source (MarkRead)
	Reply    program // saves a reply draft to one message (Draft)
	ItemKind string  // for items that don't say theirs
	Slow     bool    // on demand, like an AI run: gets slowTimeout
}

// program is a command line, run without a shell. The zero value is "off".
type program struct {
	Path string
	Args []string
	Env  []string // extra VAR=value
}

// Time limits: a program that hangs is stopped.
const (
	commandTimeout = time.Minute
	slowTimeout    = 3 * time.Minute // an AI may take minutes
)

// timeout is how long a run of c may take, other than a draft.
func (c Command) timeout() time.Duration {
	if c.Slow {
		return slowTimeout
	}
	return commandTimeout
}

// newProgram reads a command line from the settings; an empty one is off.
func newProgram(line string) (program, error) {
	if line == "" {
		return program{}, nil
	}
	env, path, args, err := proc.SplitCommandLine(line, true)
	if err != nil {
		return program{}, err
	}
	if _, err := exec.LookPath(path); err != nil {
		return program{}, fmt.Errorf("can't find the program %q: check the spelling, or use its full path", path)
	}
	return program{Path: path, Args: args, Env: env}, nil
}

// run runs the program with extra arguments after its own and stdin as its
// input, and returns what it printed. A failing run is an error with the
// first line of its standard error.
func (p program) run(ctx context.Context, timeout time.Duration, stdin string, extra ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, p.Path, slices.Concat(p.Args, extra)...)
	cmd.Env = append(os.Environ(), p.Env...)
	proc.StopGently(cmd) // and whatever it started
	cmd.Stdin = strings.NewReader(stdin)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	switch {
	case err == nil:
		return out, nil
	case errors.Is(ctx.Err(), context.DeadlineExceeded): // ours, or the caller's shorter one
		return nil, fmt.Errorf("%s took too long and was stopped", p.Path)
	case ctx.Err() != nil: // stopped on purpose: the UI shows no error for it
		return nil, ctx.Err()
	}
	return nil, fmt.Errorf("%s: %w %s", p.Path, err, model.FirstLine(stderr.String()))
}

// runFor is run with item id as the last argument. The id comes from
// outside text, so one that the program could take for a flag is refused.
func (p program) runFor(ctx context.Context, timeout time.Duration, stdin, id string) ([]byte, error) {
	if id == "" || strings.HasPrefix(id, "-") {
		return nil, fmt.Errorf("%q can't be passed to a program: ids must not be empty or start with -", id)
	}
	return p.run(ctx, timeout, stdin, id)
}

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
	Inferred bool    `json:"inferred"`
	Ref      *string `json:"ref"` // what the other programs get instead of id; "" = none
}

// Fetch runs the list program and reads its standard output: a JSON array
// of items. Invalid elements are dropped and logged.
func (c Command) Fetch(ctx context.Context, _ time.Time) ([]model.Item, error) {
	out, err := c.List.run(ctx, c.timeout(), "")
	if err != nil {
		return nil, err
	}
	return parseCommand(out, c.ItemKind, time.Now())
}

// Details runs the details program for one item; see parseDetails.
func (c Command) Details(ctx context.Context, id string) (Details, error) {
	out, err := c.Show.runFor(ctx, c.timeout(), "", id)
	if err != nil {
		return Details{}, err
	}
	return parseDetails(out)
}

// maxComments is how many comments (the latest) docket keeps of an item.
const maxComments = 100

// parseDetails reads {"body", "fields": [[label, value]], "comments":
// [{"author", "date", "text", "unread"}], "total"}, all optional.
func parseDetails(out []byte) (Details, error) {
	var raw struct {
		Body     string
		Fields   [][]string
		Total    int
		Comments []struct {
			Author, Date, Text string
			Unread             bool
		}
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return Details{}, fmt.Errorf("the output is not a JSON object with the details: %w", err)
	}
	d := Details{Body: model.ClipRunes(model.Clean(raw.Body, true), maxBody), Total: max(raw.Total, len(raw.Comments))}
	for _, f := range raw.Fields {
		if len(f) != 2 {
			return Details{}, errors.New("each of fields must be a [label, value] pair")
		}
		d.Fields = append(d.Fields, [2]string{model.Clean(f[0], false), model.Clean(f[1], false)})
	}
	for _, c := range raw.Comments[max(0, len(raw.Comments)-maxComments):] {
		at, err := model.ParseTime(c.Date)
		if err != nil && c.Date != "" {
			return Details{}, fmt.Errorf("comment date: %w", err)
		}
		d.Comments = append(d.Comments, Comment{Author: model.Clean(c.Author, false), When: at,
			Text: model.ClipRunes(model.Clean(c.Text, true), maxBody), Unread: c.Unread})
	}
	return d, nil
}

// MarkRead runs the mark-read program for one message; exit status 0 means
// it is read.
func (c Command) MarkRead(ctx context.Context, id string) error {
	_, err := c.MarkAs.runFor(ctx, c.timeout(), "", id)
	return err
}

// Draft runs the draft program for one message, with the user's
// instructions as its input. Exit status 0 means the draft is saved, so
// output docket can't read is only logged: an error would invite a second
// draft.
func (c Command) Draft(ctx context.Context, id, instructions string) (Draft, error) {
	out, err := c.Reply.runFor(ctx, slowTimeout, instructions, id)
	if err != nil {
		return Draft{}, err
	}
	var d Draft
	if err := json.Unmarshal(out, &d); err != nil {
		slog.Warn("command: draft saved, but its output is not {to, body}", "err", err)
		return Draft{}, nil
	}
	return Draft{To: model.Clean(d.To, false), Body: model.ClipRunes(model.Clean(d.Body, true), maxBody)}, nil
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
			slog.Warn("command: dropped element", "err", err, "element", model.FirstLine(string(raw)))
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
		Priority: c.Priority, Detail: c.Detail, UpdatedAt: now, Ref: c.ID, Inferred: c.Inferred}
	if c.Ref != nil {
		it.Ref = *c.Ref
	}
	if !slices.Contains(model.Kinds, it.Kind) {
		return model.Item{}, fmt.Errorf("kind %q is not one of %s", it.Kind, strings.Join(model.Kinds, ", "))
	}
	if it.Stage != "" && !slices.Contains([]string{model.StageTodo, model.StageDoing, model.StageDone}, it.Stage) {
		return model.Item{}, fmt.Errorf("stage %q is not todo, doing or done", it.Stage)
	}
	if c.Due != nil && *c.Due != "" {
		d, err := model.ParseTime(*c.Due)
		if err != nil {
			return model.Item{}, fmt.Errorf("due: %w", err)
		}
		it.Due = &d
	}
	if c.Updated != nil && *c.Updated != "" {
		d, err := model.ParseTime(*c.Updated)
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
		{Key: "on_demand", Label: "Only on demand", Kind: Bool, Default: "no",
			Help: "yes for a slow or costly program, such as one that asks an AI: it then runs only on R and every Refresh (min), not at start or on r; details wait for enter; and it may take 3 minutes."},
		{Key: "details_command", Label: "Details command", Placeholder: "~/bin/linear-to-docket --details",
			Help: "Optional. Prints one item's full text and comments as JSON; docket adds the item's id as the last argument. It also runs when the selection rests on an item, so it must be quick and change nothing."},
		{Key: "mark_read_command", Label: "Mark-read command",
			Help: "Optional, for messages. Marks one read at its source when you press I; docket adds the message's id as the last argument. Empty = off."},
		{Key: "draft_command", Label: "Draft command",
			Help: "Optional, for messages. Saves a reply draft when you press D; docket adds the message's id as the last argument and gives your instructions as its input. It should never send. Empty = off."},
	}, issueFields...),
	New: func(s Settings) (Source, error) {
		if s.Str("command") == "" {
			return nil, errors.New("the command can't be empty")
		}
		if _, ok := s["on_demand"].(bool); !ok { // a wrong type must not turn a costly source loose
			return nil, errors.New("on_demand must be true or false")
		}
		c := Command{ItemKind: s.Str("kind"), Slow: s.Bool("on_demand")}
		if !slices.Contains(model.Kinds, c.ItemKind) {
			return nil, fmt.Errorf("kind %q is not one of %s", c.ItemKind, strings.Join(model.Kinds, ", "))
		}
		for key, p := range map[string]*program{"command": &c.List, "details_command": &c.Show,
			"mark_read_command": &c.MarkAs, "draft_command": &c.Reply} {
			var err error
			if *p, err = newProgram(s.Str(key)); err != nil {
				return nil, fmt.Errorf("%s: %w", key, err)
			}
		}
		return c, nil
	},
}

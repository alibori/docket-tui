package sources

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alibori/docket-tui/internal/model"
)

var now = time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)

func TestParseCommand(t *testing.T) {
	out := []byte(`[
	  {"id": "LIN-1", "title": "  Ship   onboarding ", "status": "In Progress", "stage": "doing", "priority": 4,
	   "due": "2026-12-20", "updated": "2026-12-17T08:00:00Z", "url": "https://linear.app/x/LIN-1", "detail": "From the web team", "inferred": true},
	  {"id": "MR-7", "title": "Review the cache MR", "kind": "review", "url": "file:///etc/passwd", "ref": "thread-7"},
	  {"id": "", "title": "no id"},
	  {"id": "X", "title": ""},
	  {"id": "Y", "title": "bad kind", "kind": "meeting"},
	  {"id": "Z", "title": "bad stage", "stage": "blocked"},
	  {"id": "P", "title": "bad priority", "priority": 9},
	  {"id": "D", "title": "bad due", "due": "next week"},
	  {"id": "LIN-1", "title": "same id again"},
	  "not an object"
	]`)
	items, err := parseCommand(out, model.KindIssue, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("items = %+v", items)
	}
	a, b := items[0], items[1]
	if a.ID != "LIN-1" || a.Title != "Ship onboarding" || a.Kind != model.KindIssue || a.Stage != model.StageDoing || a.Priority != 4 ||
		a.Due == nil || a.Due.Format("2006-01-02") != "2026-12-20" || !a.UpdatedAt.Equal(time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)) ||
		a.URL != "https://linear.app/x/LIN-1" || a.Detail != "From the web team" || !a.Inferred {
		t.Errorf("a = %+v", a)
	}
	if a.Ref != "LIN-1" || b.Ref != "thread-7" || b.Inferred || b.Kind != model.KindReview || b.URL != "" || !b.UpdatedAt.Equal(now) {
		t.Errorf("b = %+v", b)
	}
	if _, err := parseCommand([]byte(`{"id": "1"}`), model.KindIssue, now); err == nil {
		t.Error("an object instead of an array was accepted")
	}
}

func TestCommandFetch(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "items")
	os.WriteFile(script, []byte("#!/bin/sh\nprintf '[{\"id\":\"%s\",\"title\":\"from %s\"}]' \"$1\" \"$TEAM\"\n"), 0o755)
	in, err := commandType.New(commandType.WithDefaults(Settings{"command": "TEAM=web " + script + " A-1", "kind": "message"}))
	if err != nil {
		t.Fatal(err)
	}
	items, err := in.Fetch(context.Background(), time.Time{})
	if err != nil || len(items) != 1 || items[0].ID != "A-1" || items[0].Title != "from web" || items[0].Kind != model.KindMessage {
		t.Fatalf("items = %+v, err = %v", items, err)
	}

	failing := filepath.Join(dir, "fails")
	os.WriteFile(failing, []byte("#!/bin/sh\necho 'token expired' >&2\nexit 3\n"), 0o755)
	if _, err := (Command{List: program{Path: failing}, ItemKind: "issue"}).Fetch(context.Background(), time.Time{}); err == nil || !strings.Contains(err.Error(), "token expired") {
		t.Errorf("err = %v", err)
	}

	for _, bad := range []Settings{
		{"command": "no-such-program-docket"},
		{"command": script, "kind": "meeting"},
		{"command": ""},
		{"command": script, "draft_command": "no-such-program-docket"},
		{"command": script, "on_demand": "true"},
	} {
		if _, err := commandType.New(commandType.WithDefaults(bad)); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

// The optional programs get the item's id as one last argument, whatever is
// in it, and the draft instructions as input.
func TestCommandActions(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "act")
	os.WriteFile(script, []byte(`#!/bin/sh
case "$1" in
details) printf '{"body":"Full \\u001b[31mtext of %s","fields":[["Team","Web"]],"total":7,"comments":[{"author":"Ana","date":"2026-12-17T08:00:00Z","text":"Hi"},{"author":"Bo","text":"No date"}]}' "$2" ;;
read) [ "$#" = 2 ] && printf '%s' "$2" >"$OUT" ;;
draft) printf '{"to":"ana@example.com","body":"%s"}' "$(cat)" ;;
mute) ;;
fails) echo 'no such message' >&2; exit 1 ;;
slow) sleep 30 ;;
esac
`), 0o755)
	build := func(s Settings) Source {
		t.Helper()
		s["command"] = script
		src, err := commandType.New(commandType.WithDefaults(s))
		if err != nil {
			t.Fatal(err)
		}
		return src
	}
	ctx := context.Background()

	off := build(Settings{})
	_, a := DetailerOf(off)
	_, b := DrafterOf(off)
	_, c := MailActorOf(off)
	if a || b || c {
		t.Errorf("actions without a program: details %v, draft %v, mark read %v", a, b, c)
	}

	out := filepath.Join(dir, "out")
	on := build(Settings{"details_command": script + " details", "draft_command": script + " draft",
		"mark_read_command": "OUT=" + out + " " + script + " read"})
	show, ok1 := DetailerOf(on)
	reply, ok2 := DrafterOf(on)
	mark, ok3 := MailActorOf(on)
	if !ok1 || !ok2 || !ok3 {
		t.Fatal("a configured action is off")
	}
	d, err := show.Details(ctx, "A-1")
	if err != nil || d.Body != "Full [31mtext of A-1" || d.Total != 7 || len(d.Comments) != 2 || d.Fields[0] != [2]string{"Team", "Web"} ||
		d.Comments[0].When.IsZero() || !d.Comments[1].When.IsZero() {
		t.Errorf("details = %+v, err = %v", d, err)
	}
	const odd = `a b; $(touch x) "q"`
	if err := mark.MarkRead(ctx, odd); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(out); string(got) != odd {
		t.Errorf("id passed as %q", got)
	}
	if err := mark.MarkRead(ctx, "--all"); err == nil {
		t.Error("an id that looks like a flag was passed on")
	}
	if dr, err := reply.Draft(ctx, "A-1", "say yes"); err != nil || dr.To != "ana@example.com" || dr.Body != "say yes" {
		t.Errorf("draft = %+v, err = %v", dr, err)
	}

	// Saved, but prints nothing: not a failure, or the user would draft twice.
	quiet, _ := DrafterOf(build(Settings{"draft_command": script + " mute"}))
	if _, err := quiet.Draft(ctx, "A-1", ""); err != nil {
		t.Errorf("silent draft: %v", err)
	}
	failing, _ := DrafterOf(build(Settings{"draft_command": script + " fails"}))
	if _, err := failing.Draft(ctx, "A-1", ""); err == nil || !strings.Contains(err.Error(), "no such message") {
		t.Errorf("failing draft: %v", err)
	}

	// Closing the popup stops the program, and that is not an error to show.
	slow, _ := DetailerOf(build(Settings{"details_command": script + " slow"}))
	stopped, cancel := context.WithCancel(ctx)
	time.AfterFunc(100*time.Millisecond, cancel)
	start := time.Now()
	if _, err := slow.Details(stopped, "A-1"); !errors.Is(err, context.Canceled) || time.Since(start) > 5*time.Second {
		t.Errorf("stopped details: %v after %v", err, time.Since(start))
	}
}

func TestParseDetailsBad(t *testing.T) {
	for _, bad := range []string{"", "[]", `{"fields":[["one"]]}`, `{"comments":[{"date":"yesterday"}]}`} {
		if _, err := parseDetails([]byte(bad)); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

package sources

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alibori/docket-tui/internal/model"
)

func TestParseCommand(t *testing.T) {
	out := []byte(`[
	  {"id": "LIN-1", "title": "  Ship   onboarding ", "status": "In Progress", "stage": "doing", "priority": 4,
	   "due": "2026-12-20", "updated": "2026-12-17T08:00:00Z", "url": "https://linear.app/x/LIN-1", "detail": "From the web team"},
	  {"id": "MR-7", "title": "Review the cache MR", "kind": "review", "url": "file:///etc/passwd"},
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
		a.URL != "https://linear.app/x/LIN-1" || a.Detail != "From the web team" {
		t.Errorf("a = %+v", a)
	}
	if b.Kind != model.KindReview || b.URL != "" || !b.UpdatedAt.Equal(now) {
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
	in, err := commandType.New(commandType.WithDefaults(Settings{"command": "TEAM=web " + script + " A-1", "kind": "message"}), Env{})
	if err != nil {
		t.Fatal(err)
	}
	items, err := in.Fetch(context.Background(), time.Time{})
	if err != nil || len(items) != 1 || items[0].ID != "A-1" || items[0].Title != "from web" || items[0].Kind != model.KindMessage {
		t.Fatalf("items = %+v, err = %v", items, err)
	}

	failing := filepath.Join(dir, "fails")
	os.WriteFile(failing, []byte("#!/bin/sh\necho 'token expired' >&2\nexit 3\n"), 0o755)
	if _, err := (Command{Program: failing, Kind: "issue"}).Fetch(context.Background(), time.Time{}); err == nil || !strings.Contains(err.Error(), "token expired") {
		t.Errorf("err = %v", err)
	}

	for _, bad := range []Settings{
		{"command": "no-such-program-docket"},
		{"command": script, "kind": "meeting"},
		{"command": ""},
	} {
		if _, err := commandType.New(commandType.WithDefaults(bad), Env{}); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

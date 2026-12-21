package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/alibori/docket-tui/internal/model"
)

func TestReplaceAndSync(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	due := time.Date(2026, 12, 18, 0, 0, 0, 0, time.Local)
	a := model.Item{ID: "jira:A-1", Source: "jira", Kind: "issue", Title: "a", Priority: 2, Due: &due, UpdatedAt: due, Inferred: true}
	b := model.Item{ID: "gh:o/r#1", Source: "github", Kind: "pr_mine", Title: "b"}
	if err := s.Replace("jira", []model.Item{a}); err != nil {
		t.Fatal(err)
	}
	if err := s.Replace("github", []model.Item{b}); err != nil {
		t.Fatal(err)
	}
	if err := s.Replace("jira", nil); err != nil { // jira item closed upstream
		t.Fatal(err)
	}
	items, _ := s.Items()
	if len(items) != 1 || items[0].ID != b.ID || items[0].Due != nil {
		t.Fatalf("items = %+v", items)
	}
	s.Replace("jira", []model.Item{a})
	items, _ = s.Items()
	for _, it := range items {
		if it.ID == a.ID && (!it.Inferred || it.Due == nil || !it.Due.Equal(due)) {
			t.Errorf("round trip lost data: %+v", it)
		}
	}

	now := time.Unix(1_800_000_000, 0)
	s.RecordSync("jira", now, nil)
	s.RecordSync("jira", now.Add(time.Hour), errors.New("401"))
	st, _ := s.Syncs()
	if !st["jira"].Last.Equal(now) || st["jira"].Err != "401" {
		t.Errorf("failure must keep last success: %+v", st["jira"])
	}
}

func TestDismiss(t *testing.T) {
	s, _ := Open(":memory:")
	defer s.Close()
	now := time.Now()
	s.Replace("jira", []model.Item{{ID: "jira:A-1"}, {ID: "jira:A-2"}})
	s.Dismiss("jira:A-1", now)
	s.Replace("jira", []model.Item{{ID: "jira:A-1"}, {ID: "jira:A-2"}}) // survives a sync
	if items, _ := s.Items(); len(items) != 1 || items[0].ID != "jira:A-2" {
		t.Fatalf("items = %+v", items)
	}
	s.Undismiss("jira:A-1")
	if items, _ := s.Items(); len(items) != 2 {
		t.Fatalf("undismiss: %+v", items)
	}
	s.Dismiss("jira:A-1", now)
	s.Dismiss("jira:A-2", now.Add(time.Second))
	if d, err := s.DismissedItems(); err != nil || len(d) != 2 || d[0].ID != "jira:A-2" {
		t.Fatalf("dismissed = %+v, %v; want the last dismissed first", d, err)
	}
	if n, err := s.ResetDismissed(); n != 2 || err != nil {
		t.Fatalf("reset = %d %v", n, err)
	}
}

// Picks last until taken back, or until their source drops the item or is
// itself deleted; a snooze doesn't end one.
func TestPicks(t *testing.T) {
	s, _ := Open(":memory:")
	defer s.Close()
	at := time.Now()
	want := func(ids ...string) {
		t.Helper()
		got, err := s.Picks()
		if err != nil || len(got) != len(ids) {
			t.Fatalf("picks = %v, %v; want %v", got, err, ids)
		}
		for i, id := range ids {
			if !got[id].Equal(at.Add(time.Duration(i))) { // the order is kept, however fast they were picked
				t.Errorf("%s picked at %v, want %v", id, got[id], at.Add(time.Duration(i)))
			}
		}
	}
	all := []model.Item{{ID: "jira:A-1"}, {ID: "jira:A-2"}}
	s.Replace("jira", all)
	s.Replace("gh", []model.Item{{ID: "gh:1"}})
	for i, id := range []string{"jira:A-1", "jira:A-2", "gh:1"} {
		if err := s.Pick(id, at.Add(time.Duration(i))); err != nil {
			t.Fatal(err)
		}
	}
	s.Snooze("jira:A-1", at, at.Add(time.Hour))
	s.Replace("jira", all)
	want("jira:A-1", "jira:A-2", "gh:1")
	s.Keep([]string{"jira"})
	want("jira:A-1", "jira:A-2")
	s.Replace("jira", all[:1])
	want("jira:A-1")
	s.Unpick("jira:A-1")
	want()
}

// A snoozed item is hidden until its time, then back without a sync.
func TestSnooze(t *testing.T) {
	s, _ := Open(":memory:")
	defer s.Close()
	now := time.Now()
	later := now.Add(time.Hour).Truncate(time.Second)
	s.Replace("jira", []model.Item{{ID: "jira:A-1"}, {ID: "jira:A-2"}})
	s.Snooze("jira:A-1", now, later)
	s.Snooze("jira:A-2", now, now.Add(-time.Minute)) // its time has come
	if items, _ := s.Items(); len(items) != 1 || items[0].ID != "jira:A-2" {
		t.Fatalf("items = %+v", items)
	}
	if d, err := s.DismissedItems(); err != nil || len(d) != 1 || d[0].ID != "jira:A-1" || !d[0].Until.Equal(later) {
		t.Fatalf("hidden = %+v, %v", d, err)
	}
	s.Dismiss("jira:A-1", now) // for good now
	if d, _ := s.DismissedItems(); len(d) != 1 || !d[0].Until.IsZero() {
		t.Fatalf("dismissed after a snooze = %+v", d)
	}
}

// A hidden item comes back once its source dropped it and lists it again, or
// when it starts to need the user; other changes leave it hidden.
func TestHiddenComesBack(t *testing.T) {
	change := func(id string, prio int) model.Item {
		return model.Item{ID: id, Kind: model.KindChange, Priority: prio}
	}
	review := model.Item{ID: "gh:1", Kind: model.KindReview}
	for name, c := range map[string]struct {
		was   model.Item
		syncs [][]model.Item
		back  bool
	}{
		"unchanged":         {review, [][]model.Item{{review}}, false},
		"left and returned": {review, [][]model.Item{nil, {review}}, true},
		"starts to need me": {change("gh:1", 1), [][]model.Item{{change("gh:1", 3)}}, true},
		"still needs me":    {change("gh:1", 3), [][]model.Item{{change("gh:1", 3)}}, false},
		"other change":      {change("gh:1", 1), [][]model.Item{{change("gh:1", 2)}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := Open(":memory:")
			defer s.Close()
			s.Replace("gh", []model.Item{c.was})
			s.Dismiss("gh:1", time.Now())
			s.Replace("jira", nil) // another source's sync changes nothing here
			for _, items := range c.syncs {
				if err := s.Replace("gh", items); err != nil {
					t.Fatal(err)
				}
			}
			if items, _ := s.Items(); (len(items) == 1) != c.back {
				t.Errorf("items = %+v, want back: %v", items, c.back)
			}
		})
	}
}

// A cache from before snoozing opens, and what was dismissed stays hidden:
// one of docket 0.4 on (version 0), one that 0.1 to 0.3 made (version 2), and
// one that builds between releases upgraded, also to version 2.
func TestUpgrade(t *testing.T) {
	const between = `; ALTER TABLE dismissed ADD COLUMN until INTEGER NOT NULL DEFAULT 0; CREATE TABLE picks (id TEXT PRIMARY KEY, at INTEGER NOT NULL)`
	for name, made := range map[string]string{"0.4": ``, "0.1": `; PRAGMA user_version = 2`, "between releases": between + `; PRAGMA user_version = 2`} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "old.db")
			db, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(schema + made + `; INSERT INTO dismissed (id, at) VALUES ('jira:A-1', 1)`); err != nil {
				t.Fatal(err)
			}
			db.Close()
			for range 2 { // the second time there is nothing to upgrade
				s, err := Open(path)
				if err != nil {
					t.Fatal(err)
				}
				if err := s.Replace("jira", []model.Item{{ID: "jira:A-1"}, {ID: "jira:A-2"}}); err != nil {
					t.Error(err)
				}
				if d, err := s.DismissedItems(); err != nil || len(d) != 1 || !d[0].Until.IsZero() {
					t.Errorf("dismissed = %+v, %v", d, err)
				}
				if err := s.Pick("jira:A-2", time.Now()); err != nil {
					t.Error(err)
				}
				var v int
				if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil || v != 4 {
					t.Errorf("version = %d, %v; want 4", v, err)
				}
				s.Close()
			}
		})
	}
}

// Two dockets on one cache (one may be --print) wait for each other, both to
// upgrade it and to write to it.
func TestTwoOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(schema); err != nil {
		t.Fatal(err)
	}
	db.Close()
	errs := make(chan error)
	for range 2 {
		go func() {
			s, err := Open(path)
			if err != nil {
				errs <- err
				return
			}
			defer s.Close()
			for range 200 {
				if err = s.Replace("jira", []model.Item{{ID: "jira:A-1"}}); err != nil {
					break
				}
			}
			errs <- err
		}()
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
}

// Keep forgets the items, sync state and dismissals of the other sources.
func TestKeep(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Replace("jira", []model.Item{{ID: "jira:A-1", Source: "jira", Title: "a"}, {ID: "jira:A-2", Source: "jira", Title: "b"}})
	s.Replace("old-jira", []model.Item{{ID: "old-jira:A-1", Source: "old-jira", Title: "c"}})
	s.RecordSync("jira", time.Now(), nil)
	s.RecordSync("old-jira", time.Now(), nil)
	s.Dismiss("jira:A-2", time.Now())
	s.Dismiss("old-jira:A-9", time.Now())

	if err := s.Keep([]string{"jira"}); err != nil {
		t.Fatal(err)
	}
	items, _ := s.Items()
	if len(items) != 1 || items[0].ID != "jira:A-1" {
		t.Errorf("items = %+v", items)
	}
	if syncs, _ := s.Syncs(); len(syncs) != 1 || syncs["jira"].Last.IsZero() {
		t.Errorf("syncs = %+v", syncs)
	}
	if n, _ := s.ResetDismissed(); n != 1 { // only jira's dismissal was left
		t.Errorf("dismissed left = %d", n)
	}
	if err := s.Keep(nil); err != nil { // no sources at all
		t.Fatal(err)
	}
	if items, _ := s.Items(); len(items) != 0 {
		t.Errorf("items after Keep(nil) = %+v", items)
	}
}

func TestPrefs(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, ok, err := s.Pref("presets.Agenda"); ok || err != nil {
		t.Fatalf("unsaved pref: ok=%v err=%v", ok, err)
	}
	for _, v := range []string{"Hide finished,Needs me", ""} { // "" (all off) is a saved choice too
		if err := s.SetPref("presets.Agenda", v); err != nil {
			t.Fatal(err)
		}
		if got, ok, err := s.Pref("presets.Agenda"); !ok || err != nil || got != v {
			t.Errorf("pref = %q, %v, %v; want %q", got, ok, err, v)
		}
	}
}

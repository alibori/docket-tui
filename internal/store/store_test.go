package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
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

func TestOpenUpgradesOldCache(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE items (id TEXT PRIMARY KEY, fetcher TEXT NOT NULL, source TEXT NOT NULL, kind TEXT NOT NULL,
		title TEXT NOT NULL, status TEXT NOT NULL, priority INTEGER NOT NULL, due INTEGER, updated_at INTEGER NOT NULL,
		url TEXT NOT NULL, inferred INTEGER NOT NULL);
		INSERT INTO items VALUES ('jira:A-1','jira','jira','issue','old','To Do',0,NULL,0,'',0);`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Replace("claude", []model.Item{{ID: "mail:1", Detail: "From: Marta\n\nNeeds the estimate"}})
	items, err := s.Items()
	if err != nil || len(items) != 1 { // the old row went with the v2 migration; the new columns work
		t.Fatalf("items=%+v err=%v", items, err)
	}
	if s2, err := Open(path); err != nil { // opening again must not fail on the existing column
		t.Fatal(err)
	} else {
		s2.Close()
	}
}

// A cache from before named sources: items go (they are refetched), GitHub
// dismissals and the mail sync state follow the new names.
func TestMigrateV2(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(schema + `
		INSERT INTO items (id, fetcher, source, kind, title, status, priority, updated_at, url, inferred) VALUES ('gh:a/b#1', 'github', 'github', 'pr_mine', 't', '', 0, 0, '', 0);
		INSERT INTO dismissed VALUES ('gh:a/b#2', 1), ('jira:P-1', 1);
		INSERT INTO sync (fetcher, last_sync) VALUES ('claude', 5);`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if items, _ := st.Items(); len(items) != 0 {
		t.Errorf("items = %v", items)
	}
	var ids []string
	rows, _ := st.db.Query(`SELECT id FROM dismissed ORDER BY id`)
	for rows.Next() {
		var id string
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	if strings.Join(ids, ",") != "github:a/b#2,jira:P-1" {
		t.Errorf("dismissed = %v", ids)
	}
	if syncs, _ := st.Syncs(); syncs["mail"].Last.Unix() != 5 {
		t.Errorf("syncs = %v", syncs)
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

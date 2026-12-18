package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"docket/internal/model"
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
	s.Dismiss("jira:A-2", now)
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
	if err != nil || len(items) != 2 {
		t.Fatalf("items=%+v err=%v", items, err)
	}
	if s2, err := Open(path); err != nil { // opening again must not fail on the existing column
		t.Fatal(err)
	} else {
		s2.Close()
	}
}

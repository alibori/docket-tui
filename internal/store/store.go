// Package store is the SQLite cache of items and per-source sync state.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/alibori/docket-tui/internal/model"

	_ "modernc.org/sqlite"
)

// schema is version 0 (PRAGMA user_version), and also version 2: docket 0.1
// to 0.3 gave their caches that number. upgrades has what came after.
const schema = `
CREATE TABLE IF NOT EXISTS items (
	id         TEXT PRIMARY KEY,
	fetcher    TEXT NOT NULL,   -- Source.Name() that produced it
	source     TEXT NOT NULL,
	kind       TEXT NOT NULL,
	title      TEXT NOT NULL,
	status     TEXT NOT NULL,
	priority   INTEGER NOT NULL,
	due        INTEGER,         -- unix seconds, NULL = unscheduled
	updated_at INTEGER NOT NULL,
	url        TEXT NOT NULL,
	inferred   INTEGER NOT NULL,
	detail     TEXT NOT NULL DEFAULT '',
	stage      TEXT NOT NULL DEFAULT '',
	ref        TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS dismissed ( -- hidden locally by the user ("x")
	id TEXT PRIMARY KEY,
	at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS sync (
	fetcher   TEXT PRIMARY KEY,
	last_sync INTEGER NOT NULL DEFAULT 0, -- last successful sync, unix seconds
	error     TEXT NOT NULL DEFAULT ''    -- last error, '' after a success
);
CREATE TABLE IF NOT EXISTS prefs ( -- small UI choices kept between runs
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);`

// firstUpgrade is the version that upgrades start from.
const firstUpgrade = 2

// upgrades take the schema from version firstUpgrade+i to the next, on new and
// old caches alike. The first two may find their work done: builds between
// releases did it, but counted from 0.
var upgrades = []string{
	`ALTER TABLE dismissed ADD COLUMN until INTEGER NOT NULL DEFAULT 0`,           // unix seconds; 0 = for good
	`CREATE TABLE IF NOT EXISTS picks (id TEXT PRIMARY KEY, at INTEGER NOT NULL)`, // what the user chose to work on; at in unix nanoseconds, as it orders them
}

// Store is the cache: one SQLite connection.
type Store struct{ db *sql.DB }

// Open opens (creating if needed) the database at path; ":memory:" works too.
func Open(path string) (*Store, error) {
	// immediate: a transaction that reads and then writes waits for another
	// docket on this cache at its start, rather than failing at the write.
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	// One connection: serialises writes from concurrent syncs and keeps
	// ":memory:" a single database.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	if err := upgrade(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("upgrade cache %s: %w", path, err)
	}
	return &Store{db}, nil
}

// upgrade runs the upgrades db hasn't had yet, in one transaction.
func upgrade(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var v int
	if err := tx.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	for v = max(v, firstUpgrade); v < firstUpgrade+len(upgrades); v++ {
		if _, err := tx.Exec(upgrades[v-firstUpgrade]); err != nil && !strings.Contains(err.Error(), "duplicate column name") {
			return err
		}
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, v+1)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// hidden are the dismissals that hold now: a snooze ends by itself.
const hidden = `(SELECT id, at, until FROM dismissed WHERE until = 0 OR until > unixepoch())`

// Items are the cached items, without the dismissed and snoozed ones.
func (s *Store) Items() ([]model.Item, error) {
	return s.items(`SELECT id, source, kind, title, status, priority, due, updated_at, url, inferred, detail, stage, ref
		FROM items WHERE id NOT IN (SELECT id FROM ` + hidden + `)`)
}

// Hidden is a dismissed or snoozed item.
type Hidden struct {
	model.Item
	Until time.Time // when a snoozed one comes back; zero = dismissed
}

// DismissedItems are the cached items hidden with Dismiss or Snooze, last
// hidden first. Ones their source no longer returns are gone from the cache.
func (s *Store) DismissedItems() ([]Hidden, error) {
	items, err := s.items(`SELECT i.id, source, kind, title, status, priority, due, updated_at, url, inferred, detail, stage, ref
		FROM items i JOIN ` + hidden + ` d ON d.id = i.id ORDER BY d.at DESC, i.title`)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT id, until FROM dismissed WHERE until > 0`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	until := map[string]time.Time{}
	for rows.Next() {
		var id string
		var at int64
		if err := rows.Scan(&id, &at); err != nil {
			return nil, err
		}
		until[id] = time.Unix(at, 0)
	}
	out := make([]Hidden, len(items))
	for i, it := range items {
		out[i] = Hidden{Item: it, Until: until[it.ID]}
	}
	return out, rows.Err()
}

func (s *Store) items(query string) ([]model.Item, error) {
	rows, err := s.db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []model.Item
	for rows.Next() {
		var it model.Item
		var due sql.NullInt64
		var updated int64
		if err := rows.Scan(&it.ID, &it.Source, &it.Kind, &it.Title, &it.Status, &it.Priority, &due, &updated, &it.URL, &it.Inferred, &it.Detail, &it.Stage, &it.Ref); err != nil {
			return nil, err
		}
		if due.Valid {
			t := time.Unix(due.Int64, 0)
			it.Due = &t
		}
		it.UpdatedAt = time.Unix(updated, 0)
		items = append(items, it)
	}
	return items, rows.Err()
}

// Replace swaps all items of fetcher for items, atomically, and brings back
// the hidden ones that ask for attention again (see unhide).
func (s *Store) Replace(fetcher string, items []model.Item) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := unhide(tx, fetcher, items); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM items WHERE fetcher = ?`, fetcher); err != nil {
		return err
	}
	if err := insert(tx, fetcher, items); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM picks WHERE id NOT IN (SELECT id FROM items)`); err != nil { // done, or gone
		return err
	}
	return tx.Commit()
}

// unhide forgets the dismissals and snoozes of fetcher's items that are not
// in items, so one its source lists again later shows (a review asked for a
// second time), and of those that need the user now and didn't before.
func unhide(tx *sql.Tx, fetcher string, items []model.Item) error {
	now := map[string]model.Item{}
	for _, it := range items {
		now[it.ID] = it
	}
	rows, err := tx.Query(`SELECT d.id, COALESCE(i.kind, ''), COALESCE(i.status, ''), COALESCE(i.priority, 0)
		FROM dismissed d LEFT JOIN items i ON i.id = d.id
		WHERE substr(d.id, 1, instr(d.id, ':') - 1) = ?`, fetcher) // ids are "<source>:…"
	if err != nil {
		return err
	}
	defer rows.Close()
	var back []string
	for rows.Next() {
		var was model.Item
		if err := rows.Scan(&was.ID, &was.Kind, &was.Status, &was.Priority); err != nil {
			return err
		}
		if it, ok := now[was.ID]; !ok || it.NeedsMe() && !was.NeedsMe() {
			back = append(back, was.ID)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range back {
		if _, err := tx.Exec(`DELETE FROM dismissed WHERE id = ?`, id); err != nil {
			return err
		}
	}
	return nil
}

func insert(tx *sql.Tx, fetcher string, items []model.Item) error {
	stmt, err := tx.Prepare(`INSERT OR REPLACE INTO items
		(id, fetcher, source, kind, title, status, priority, due, updated_at, url, inferred, detail, stage, ref)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, it := range items {
		var due any
		if it.Due != nil {
			due = it.Due.Unix()
		}
		if _, err := stmt.Exec(it.ID, fetcher, it.Source, it.Kind, it.Title, it.Status, it.Priority, due, it.UpdatedAt.Unix(), it.URL, it.Inferred, it.Detail, it.Stage, it.Ref); err != nil {
			return err
		}
	}
	return nil
}

// Keep forgets every source not named in names: its items, sync state and
// dismissals. For sources removed from the config, whose items would
// otherwise stay on screen with nothing left to refresh them.
func (s *Store) Keep(names []string) error {
	in := strings.TrimSuffix(strings.Repeat("?,", len(names)), ",")
	args := make([]any, len(names))
	for i, n := range names {
		args[i] = n
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{
		`DELETE FROM items WHERE fetcher NOT IN (` + in + `)`,
		`DELETE FROM picks WHERE substr(id, 1, instr(id, ':') - 1) NOT IN (` + in + `)`,
		`DELETE FROM sync WHERE fetcher NOT IN (` + in + `)`,
		`DELETE FROM dismissed WHERE substr(id, 1, instr(id, ':') - 1) NOT IN (` + in + `)`, // ids are "<source>:…"
	} {
		if _, err := tx.Exec(q, args...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Remove deletes one item until its source brings it back.
func (s *Store) Remove(id string) error {
	_, err := s.db.Exec(`DELETE FROM items WHERE id = ?`, id)
	return err
}

// Dismiss hides an item from Items, across syncs, until Undismiss or until it
// asks for attention again (see unhide).
func (s *Store) Dismiss(id string, at time.Time) error {
	return s.hide(id, at, 0)
}

// Snooze is Dismiss, but at until the item comes back by itself.
func (s *Store) Snooze(id string, at, until time.Time) error {
	return s.hide(id, at, until.Unix())
}

func (s *Store) hide(id string, at time.Time, until int64) error {
	_, err := s.db.Exec(`INSERT OR REPLACE INTO dismissed (id, at, until) VALUES (?, ?, ?)`, id, at.Unix(), until)
	return err
}

// Pick marks an item as one to work on, until Unpick or until its source no
// longer returns it.
func (s *Store) Pick(id string, at time.Time) error {
	_, err := s.db.Exec(`INSERT OR REPLACE INTO picks (id, at) VALUES (?, ?)`, id, at.UnixNano())
	return err
}

// Unpick takes back Pick.
func (s *Store) Unpick(id string) error {
	_, err := s.db.Exec(`DELETE FROM picks WHERE id = ?`, id)
	return err
}

// Picks are the picked items' ids, with when each was picked.
func (s *Store) Picks() (map[string]time.Time, error) {
	rows, err := s.db.Query(`SELECT id, at FROM picks`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	picks := map[string]time.Time{}
	for rows.Next() {
		var id string
		var at int64
		if err := rows.Scan(&id, &at); err != nil {
			return nil, err
		}
		picks[id] = time.Unix(0, at)
	}
	return picks, rows.Err()
}

// Undismiss shows a dismissed or snoozed item again.
func (s *Store) Undismiss(id string) error {
	_, err := s.db.Exec(`DELETE FROM dismissed WHERE id = ?`, id)
	return err
}

// ResetDismissed un-hides everything and returns how many items that was.
func (s *Store) ResetDismissed() (int64, error) {
	res, err := s.db.Exec(`DELETE FROM dismissed`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// SyncState is how a source's last sync went.
type SyncState struct {
	Last time.Time // zero if never synced successfully
	Err  string
}

// RecordSync stores the outcome of a sync. On success last_sync moves to at
// and the error clears; on failure only the error changes.
func (s *Store) RecordSync(fetcher string, at time.Time, syncErr error) error {
	if syncErr != nil {
		_, err := s.db.Exec(`INSERT INTO sync (fetcher, error) VALUES (?, ?)
			ON CONFLICT(fetcher) DO UPDATE SET error = excluded.error`, fetcher, syncErr.Error())
		return err
	}
	_, err := s.db.Exec(`INSERT INTO sync (fetcher, last_sync, error) VALUES (?, ?, '')
		ON CONFLICT(fetcher) DO UPDATE SET last_sync = excluded.last_sync, error = ''`, fetcher, at.Unix())
	return err
}

// Syncs is every source's sync state, by source name.
func (s *Store) Syncs() (map[string]SyncState, error) {
	rows, err := s.db.Query(`SELECT fetcher, last_sync, error FROM sync`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]SyncState{}
	for rows.Next() {
		var name, msg string
		var last int64
		if err := rows.Scan(&name, &last, &msg); err != nil {
			return nil, err
		}
		st := SyncState{Err: msg}
		if last > 0 {
			st.Last = time.Unix(last, 0)
		}
		out[name] = st
	}
	return out, rows.Err()
}

// Pref returns a saved UI choice; ok is false if it was never saved.
func (s *Store) Pref(key string) (value string, ok bool, err error) {
	err = s.db.QueryRow(`SELECT value FROM prefs WHERE key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return value, err == nil, err
}

// SetPref saves a UI choice.
func (s *Store) SetPref(key, value string) error {
	_, err := s.db.Exec(`INSERT OR REPLACE INTO prefs (key, value) VALUES (?, ?)`, key, value)
	return err
}

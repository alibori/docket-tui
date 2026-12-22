package sources

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alibori/docket-tui/internal/model"
)

// A calendar's occurrences around now: repeats turned into meetings, a
// skipped and a moved one, an all-day event, other time zones, and no
// cancelled or long-past events.
func TestICSFetch(t *testing.T) {
	srv := httptest.NewServer(http.FileServer(http.Dir("testdata/ics")))
	t.Cleanup(srv.Close)
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	c := &ICS{URL: srv.URL + "/calendar.ics", Now: func() time.Time { return now }}
	items, err := c.Fetch(context.Background(), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]model.Item{}
	for _, it := range items {
		if it.Kind != model.KindEvent {
			t.Errorf("%s: kind %q", it.ID, it.Kind)
		}
		byID[it.ID] = it
	}
	span := func(from, to time.Time) string {
		return from.Local().Format("15:04") + "–" + to.Local().Format("15:04")
	}
	utc := func(d, h, min int) time.Time { return time.Date(2026, 12, d, h, min, 0, 0, time.UTC) }
	want := []struct {
		id, title, status string
		due               time.Time
	}{
		{"standup@test@20261207T090000Z", "Standup", span(utc(7, 9, 0), utc(7, 9, 15)) + " · Room 4", utc(7, 9, 0)},
		{"standup@test@20261214T090000Z", "Standup (moved)", span(utc(15, 10, 0), utc(15, 10, 15)), utc(15, 10, 0)},
		{"standup@test@20261228T090000Z", "Standup", span(utc(28, 9, 0), utc(28, 9, 15)) + " · Room 4", utc(28, 9, 0)},
		{"standup@test@20270104T090000Z", "Standup", "", time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)},
		{"standup@test@20270111T090000Z", "Standup", "", time.Date(2027, 1, 11, 9, 0, 0, 0, time.UTC)},
		{"holiday@test@20261225", "Holiday", "all day", time.Date(2026, 12, 25, 0, 0, 0, 0, time.Local)},
		{"ny@test@20261217T140000Z", "Call with NY", span(utc(17, 14, 0), utc(17, 14, 30)), utc(17, 14, 0)},
		// A Windows zone name Go doesn't know: read as local time.
		{"outlook@test@" + time.Date(2026, 12, 18, 15, 0, 0, 0, time.Local).UTC().Format("20060102T150405Z"), "Outlook meeting",
			"15:00–16:00", time.Date(2026, 12, 18, 15, 0, 0, 0, time.Local)},
	}
	if len(items) != len(want) {
		t.Errorf("got %d items, want %d", len(items), len(want))
		for _, it := range items {
			t.Logf("  %s %q %q %v", it.ID, it.Title, it.Status, it.Due)
		}
	}
	for _, w := range want {
		it, ok := byID[w.id]
		switch {
		case !ok:
			t.Errorf("missing %s", w.id)
		case it.Title != w.title || w.status != "" && it.Status != w.status || it.Due == nil || !it.Due.Equal(w.due):
			t.Errorf("%s = %q %q %v, want %q %q %v", w.id, it.Title, it.Status, it.Due, w.title, w.status, w.due)
		}
	}
	st := byID["standup@test@20261207T090000Z"]
	if st.Detail != "Daily sync\nwith the team" || st.URL != "https://meet.example.com/standup" {
		t.Errorf("standup detail %q, url %q", st.Detail, st.URL)
	}
	if u := byID[want[len(want)-1].id].URL; u != "" {
		t.Errorf("a javascript: link was kept: %q", u)
	}
}

// The address is a secret link: https, or webcal (what iCloud gives), which
// is https too.
func TestICSAddress(t *testing.T) {
	for url, want := range map[string]string{
		"https://calendar.example.com/a.ics": "https://calendar.example.com/a.ics",
		"webcal://p01.example.com/a.ics":     "https://p01.example.com/a.ics",
		"http://calendar.example.com/a.ics":  "",
		"file:///etc/passwd":                 "",
	} {
		src, err := icsType.New(Settings{"url": url})
		if want == "" {
			if err == nil || !strings.Contains(err.Error(), "https://") {
				t.Errorf("%s: err = %v, want it refused", url, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", url, err)
			continue
		}
		if got := src.(*ICS).URL; got != want {
			t.Errorf("%s: URL = %s, want %s", url, got, want)
		}
	}
}

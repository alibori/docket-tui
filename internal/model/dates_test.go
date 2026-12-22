package model

import (
	"testing"
	"time"
)

func madrid(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Skip("tzdata unavailable:", err)
	}
	return loc
}

func TestStartOfWeekIsMonday(t *testing.T) {
	loc := madrid(t)
	cases := map[string]string{
		"2026-12-14 09:00": "2026-12-14", // Monday itself
		"2026-12-17 23:59": "2026-12-14", // Thursday
		"2026-12-20 00:30": "2026-12-14", // Sunday belongs to the previous Monday
		"2027-01-02 12:00": "2026-12-28", // week spanning the year boundary
		"2026-03-29 12:00": "2026-03-23", // DST switch day (Sunday)
		"2026-03-30 01:00": "2026-03-30", // Monday after DST
	}
	for in, want := range cases {
		ts, _ := time.ParseInLocation("2006-01-02 15:04", in, loc)
		got := StartOfWeek(ts)
		if got.Format("2006-01-02") != want || got.Hour() != 0 {
			t.Errorf("StartOfWeek(%s) = %s, want %s 00:00", in, got, want)
		}
	}
}

func TestAddMonthsClamps(t *testing.T) {
	jan31 := time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)
	if got := AddMonths(jan31, 1).Format("2006-01-02"); got != "2027-02-28" {
		t.Errorf("got %s", got)
	}
	if got := AddMonths(jan31, -2).Format("2006-01-02"); got != "2026-11-30" {
		t.Errorf("got %s", got)
	}
}

func TestBucketOf(t *testing.T) {
	loc := madrid(t)
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, loc) // Thursday
	at := func(s string) *time.Time {
		ts, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
		if err != nil {
			t.Fatal(err)
		}
		return &ts
	}
	cases := []struct {
		due  *time.Time
		want Bucket
	}{
		{nil, Unscheduled},
		{at("2026-12-16 23:59"), Overdue},
		{at("2026-12-17 00:00"), Today},
		{at("2026-12-17 23:59"), Today},
		{at("2026-12-20 23:00"), ThisWeek}, // Sunday is still this week
		{at("2026-12-21 00:00"), ThisMonth},
		{at("2026-12-31 12:00"), ThisMonth},
		{at("2027-01-01 00:00"), Later},
	}
	for _, c := range cases {
		if got := BucketOf(Item{Due: c.due}, now); got != c.want {
			t.Errorf("due %v: got %d want %d", c.due, got, c.want)
		}
	}

	// A UTC timestamp late on the 16th is already the 17th in Madrid.
	utc := time.Date(2026, 12, 16, 23, 30, 0, 0, time.UTC)
	if got := BucketOf(Item{Due: &utc}, now); got != Today {
		t.Errorf("UTC due converted to Madrid: got %d want Today", got)
	}

	// Week that crosses a month boundary: Wed 30 Dec, due Sun 3 Jan is this week.
	wed := time.Date(2026, 12, 30, 9, 0, 0, 0, loc)
	if got := BucketOf(Item{Due: at("2027-01-03 10:00")}, wed); got != ThisWeek {
		t.Errorf("cross-month week: got %d want ThisWeek", got)
	}
}

func TestClean(t *testing.T) {
	in := "Pay \x1b[31mnow\x1b[0m\r\nplease\tthanks\x07\u009b2J"
	if got := Clean(in, false); got != "Pay [31mnow[0m  please thanks2J" {
		t.Errorf("single line: %q", got)
	}
	if got := Clean("a\nb\x1b", true); got != "a\nb" {
		t.Errorf("multiline: %q", got)
	}
	if got := Clean("invoice\u202Efdp.exe\u2066x\u2069", false); got != "invoicefdp.exex" {
		t.Errorf("bidi overrides: %q", got)
	}
}

// An event on an earlier day is over, not overdue.
func TestBucketOfPastEvent(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.Local)
	yesterday, earlier := now.AddDate(0, 0, -1), now.Add(-2*time.Hour)
	cases := []struct {
		it   Item
		want Bucket
	}{
		{Item{Kind: KindEvent, Due: &yesterday}, Past},
		{Item{Kind: KindEvent, Due: &earlier}, Today},
		{Item{Kind: KindIssue, Due: &yesterday}, Overdue},
	}
	for _, c := range cases {
		if got := BucketOf(c.it, now); got != c.want {
			t.Errorf("%s due %s: %v, want %v", c.it.Kind, c.it.Due.Format("2 Jan 15:04"), got, c.want)
		}
	}
}

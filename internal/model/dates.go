package model

import "time"

// StartOfDay returns midnight of t's day in t's location.
func StartOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// StartOfWeek returns midnight of the Monday of t's week.
func StartOfWeek(t time.Time) time.Time {
	d := StartOfDay(t)
	return d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7))
}

// StartOfMonth returns midnight of the first day of t's month.
func StartOfMonth(t time.Time) time.Time {
	y, m, _ := t.Date()
	return time.Date(y, m, 1, 0, 0, 0, 0, t.Location())
}

// AddMonths moves t by n months, clamping the day so 31 Jan + 1 = 28/29 Feb.
func AddMonths(t time.Time, n int) time.Time {
	first := StartOfMonth(t).AddDate(0, n, 0)
	last := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(t.Day(), last)-1)
}

// SameDay reports whether a and b fall on the same calendar day in a's location.
func SameDay(a, b time.Time) bool {
	y1, m1, d1 := a.Date()
	y2, m2, d2 := b.In(a.Location()).Date()
	return y1 == y2 && m1 == m2 && d1 == d2
}

// Bucket is where an item falls relative to "now".
type Bucket int

const (
	Unscheduled Bucket = iota
	Overdue
	Today
	ThisWeek  // later this (Monday-start) week
	ThisMonth // later this month, after this week
	Later
	Past // an event on an earlier day: over, not late
)

// BucketOf classifies an item's due date against now, in now's location.
func BucketOf(it Item, now time.Time) Bucket {
	if it.Due == nil {
		return Unscheduled
	}
	due := StartOfDay(it.Due.In(now.Location()))
	today := StartOfDay(now)
	switch {
	case due.Before(today) && it.Kind == KindEvent:
		return Past
	case due.Before(today):
		return Overdue
	case due.Equal(today):
		return Today
	case due.Before(StartOfWeek(now).AddDate(0, 0, 7)):
		return ThisWeek
	case due.Before(StartOfMonth(now).AddDate(0, 1, 0)):
		return ThisMonth
	}
	return Later
}

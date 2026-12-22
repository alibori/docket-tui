// Package model holds the unified item type shared by every source and view.
package model

import (
	"strings"
	"time"
)

// Item kinds: what an item is, whichever source it comes from. Each has
// its own tab, except events, which only the Agenda shows.
const (
	KindIssue   = "issue"   // work assigned to you in a tracker (Jira, Linear, …)
	KindReview  = "review"  // someone waits for your review (a pull/merge request)
	KindChange  = "change"  // your own open pull/merge request
	KindMessage = "message" // a message to read (mail, …)
	KindEvent   = "event"   // a meeting or other calendar event; Due is its start
)

// Kinds lists every kind, in tab order.
var Kinds = []string{KindIssue, KindReview, KindChange, KindMessage, KindEvent}

// Message statuses: what a message asks of you ("" = nothing).
const (
	AskReply = "needs reply"
	AskTask  = "task"
)

// Item is one thing to look at, from any source: an issue, a review, a
// change or a message.
type Item struct {
	ID        string // "<source>:<the source's own id>", e.g. "jira:PROJ-123"
	Source    string // the configured source's name, e.g. "jira" or "work-mail"
	Kind      string // one of Kinds
	Title     string
	Status    string
	Priority  int // 0 = none, higher = more important
	Due       *time.Time
	UpdatedAt time.Time
	URL       string
	Inferred  bool   // true if extracted by an AI rather than read from an API
	Detail    string // optional longer text, e.g. who sent an email and what it asks
	Stage     string // StageTodo | StageDoing | StageDone, "" if unknown
	Ref       string // the source's own id for follow-ups, e.g. the Gmail thread id
}

// NeedsMe is whether it waits for the user: the Needs me filter, and what
// is worth a notification.
func (it Item) NeedsMe() bool {
	switch it.Kind {
	case KindReview:
		return true
	case KindMessage:
		return it.Status == AskReply
	case KindChange:
		return it.Priority >= 3 // failing checks or changes requested
	case KindEvent:
		return false // it happens whatever you do
	}
	return it.Priority >= 4 // High or Highest
}

// Stages: where an item is in its workflow (Jira's status category).
const (
	StageTodo  = "todo"
	StageDoing = "doing"
	StageDone  = "done"
)

// Clean removes control characters (ESC included, so no terminal escape
// sequences) and bidirectional overrides (which can make text read in
// another order than it is) from text that came from outside. Newlines are
// kept only if multiline; tabs become spaces.
func Clean(s string, multiline bool) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' && multiline:
			return r
		case r == '\t' || r == '\n' || r == '\r':
			return ' '
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f),
			r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
			return -1
		}
		return r
	}, s)
}

// CleanItem applies Clean to every text field of it.
func CleanItem(it Item) Item {
	it.Title = Clean(it.Title, false)
	it.Status = Clean(it.Status, false)
	it.URL = Clean(it.URL, false)
	it.Detail = Clean(it.Detail, true)
	it.Ref = Clean(it.Ref, false)
	return it
}

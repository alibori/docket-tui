// Package model holds the unified item type shared by every source and view.
package model

import (
	"strings"
	"time"
)

// Item sources. The order of Sources is the order of the 1–3 toggle keys.
const (
	SourceJira   = "jira"
	SourceGitHub = "github"
	SourceMail   = "mail"
)

var Sources = []string{SourceJira, SourceGitHub, SourceMail}

// Item kinds.
const (
	KindIssue      = "issue"
	KindPRReview   = "pr_review"
	KindPRMine     = "pr_mine"
	KindTask       = "task"
	KindNeedsReply = "needs_reply"
	KindFYI        = "fyi" // unread mail that asks nothing of you
)

type Item struct {
	ID        string // stable, prefixed by source: "jira:PROJ-123", "gh:owner/repo#42"
	Source    string // "jira" | "github" | "mail"
	Kind      string // "issue" | "pr_review" | "pr_mine" | "task" | "needs_reply"
	Title     string
	Status    string
	Priority  int // 0 = none, higher = more important
	Due       *time.Time
	UpdatedAt time.Time
	URL       string
	Inferred  bool   // true if extracted by Claude rather than read from an API
	Detail    string // optional longer text, e.g. who sent an email and what it asks
	Stage     string // StageTodo | StageDoing | StageDone, "" if unknown
	Ref       string // the source's own id for follow-ups, e.g. the Gmail thread id
}

// Stages: where an item is in its workflow (Jira's status category).
const (
	StageTodo  = "todo"
	StageDoing = "doing"
	StageDone  = "done"
)

// Clean removes control characters (ESC included, so no terminal escape
// sequences) from text that came from outside. Newlines are kept only if
// multiline; tabs become spaces.
func Clean(s string, multiline bool) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' && multiline:
			return r
		case r == '\t' || r == '\n' || r == '\r':
			return ' '
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f):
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

// Package sources fetches items from Jira, GitHub and the claude CLI.
package sources

import (
	"context"
	"time"

	"docket/internal/model"
)

// Source fetches the current items of one backend. Name is the key used for
// last_sync and for replacing that source's items in the store.
type Source interface {
	Name() string
	Fetch(ctx context.Context, since time.Time) ([]model.Item, error)
}

// Details is the longer view of one item, fetched when it is opened.
type Details struct {
	Fields   [][2]string // label, value
	Body     string      // plain text, may be long
	Comments []Comment   // newest last
	Total    int         // all comments, of which Comments are the last few
}

type Comment struct {
	Author string
	When   time.Time
	Text   string
	Unread bool // mail: Gmail still has it as unread
}

// Detailer is implemented by sources that can fetch one item in full.
type Detailer interface {
	Details(ctx context.Context, id string) (Details, error)
}

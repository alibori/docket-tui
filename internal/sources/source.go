// Package sources fetches items from the source types docket knows: Jira,
// GitHub, mail through the claude CLI, and any program printing JSON.
package sources

import (
	"context"
	"time"

	"github.com/alibori/docket-tui/internal/model"
)

// Source fetches the current items of one backend. Item IDs are the
// backend's own (sync prefixes them with the instance name).
type Source interface {
	Fetch(ctx context.Context, since time.Time) ([]model.Item, error)
}

// Instance is one configured source: a Source under the name the user gave
// it, which keys its items, sync state and settings.
type Instance struct {
	Name  string // unique, e.g. "jira" or "work-mail"
	Label string // shown next to its items, e.g. "Jira"
	Src   Source
	// OnDemand sources (slow or costly, like a Claude run) refresh only on R
	// and every Interval; the others also at start and on r.
	OnDemand bool
	Interval time.Duration // automatic refresh; 0 = none
	// For issue sources: statuses the "Hide finished" filter hides, and the
	// order of the Issues tab's status sections.
	HideStatuses, StatusOrder []string
}

// Details is the longer view of one item, fetched when it is opened.
type Details struct {
	Fields   [][2]string // label, value
	Body     string      // plain text, may be long
	Comments []Comment   // newest last
	Total    int         // all comments, of which Comments are the last few
}

// Comment is one comment of an issue, or one message of a mail thread.
type Comment struct {
	Author string
	When   time.Time
	Text   string
	Unread bool // mail: Gmail still has it as unread
}

// Detailer is implemented by sources that can fetch one item in full. id is
// the source's own id (no instance prefix), or the item's Ref if it has one.
type Detailer interface {
	Details(ctx context.Context, id string) (Details, error)
}

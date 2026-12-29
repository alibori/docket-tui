// Package sources fetches items from the source types docket knows: Jira,
// GitHub, Bitbucket, mail over IMAP, and any program printing JSON.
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
	// OnDemand sources (slow or costly, like an AI run) refresh only on R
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

// Draft is a reply saved as a draft at the source.
type Draft struct{ To, Body string }

// Drafter is implemented by sources that can draft a reply to an item.
type Drafter interface {
	Draft(ctx context.Context, ref, instructions string) (Draft, error)
}

// MailActor is implemented by sources that can mark a mail thread read.
type MailActor interface {
	MarkRead(ctx context.Context, ref string) error
}

// Quoter is a Drafter that saves the reply the user writes, rather than
// writing one from instructions. Quote is what the reply starts from: the
// message, quoted. Draft then gets the whole text as its instructions.
type Quoter interface {
	Drafter
	Quote(ctx context.Context, ref string) (string, error)
}

// Deleter is implemented by sources that can move one message to the trash.
type Deleter interface {
	Delete(ctx context.Context, ref string) error
}

// Labeler is implemented by sources that can put one of the user's labels
// on a message's thread.
type Labeler interface {
	Label(ctx context.Context, ref, label string) error
}

// Recapper is implemented by sources that can tell what the user finished
// since a time, one line each, for the standup. The cache can't: an item that
// left may as well have been reassigned.
type Recapper interface {
	Recap(ctx context.Context, since time.Time) ([]string, error)
}

// maxBody caps one message's or description's text.
const maxBody = 20000

// DetailerOf is src as a Detailer, if it can fetch items in full. Use these
// rather than a type assertion: a command source always has the methods,
// but only the programs its settings name.
func DetailerOf(src Source) (Detailer, bool) {
	if c, ok := src.(Command); ok && c.Show.Path == "" {
		return nil, false
	}
	d, ok := src.(Detailer)
	return d, ok
}

// DrafterOf is src as a Drafter, if it can draft replies.
func DrafterOf(src Source) (Drafter, bool) {
	if c, ok := src.(Command); ok && c.Reply.Path == "" {
		return nil, false
	}
	d, ok := src.(Drafter)
	return d, ok
}

// MailActorOf is src as a MailActor, if it can mark messages read.
func MailActorOf(src Source) (MailActor, bool) {
	if c, ok := src.(Command); ok && c.MarkAs.Path == "" {
		return nil, false
	}
	a, ok := src.(MailActor)
	return a, ok
}

// QuoterOf is src as a Quoter, if the user writes its replies.
func QuoterOf(src Source) (Quoter, bool) {
	q, ok := src.(Quoter)
	return q, ok
}

// DeleterOf is src as a Deleter, if it can delete messages.
func DeleterOf(src Source) (Deleter, bool) {
	d, ok := src.(Deleter)
	return d, ok
}

// LabelerOf is src as a Labeler, if it can label threads. Of the mail
// servers only Gmail has labels.
func LabelerOf(src Source) (Labeler, bool) {
	if s, ok := src.(IMAP); ok && !s.Gmail {
		return nil, false
	}
	l, ok := src.(Labeler)
	return l, ok
}

// RecapperOf is src as a Recapper, if it can tell what the user finished.
func RecapperOf(src Source) (Recapper, bool) {
	r, ok := src.(Recapper)
	return r, ok
}

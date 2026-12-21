package refresh

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/alibori/docket-tui/internal/model"
	"github.com/alibori/docket-tui/internal/sources"
	"github.com/alibori/docket-tui/internal/store"
)

type fakeSource struct {
	items []model.Item
	err   error
}

func (f fakeSource) Fetch(context.Context, time.Time) ([]model.Item, error) { return f.items, f.err }

// Run stores cleaned items under the source's name; a failed sync keeps
// the old items and records the error.
func TestRun(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ok := sources.Instance{Name: "work", Src: fakeSource{items: []model.Item{{ID: "A-1", Kind: model.KindIssue, Title: "Fix \x1b[2Jit"}}}}
	if r := Run(context.Background(), st, ok); r.Err != nil || r.Count != 1 {
		t.Fatalf("first sync: %+v", r)
	}
	items, _ := st.Items()
	if len(items) != 1 || items[0].ID != "work:A-1" || items[0].Source != "work" || items[0].Title != "Fix [2Jit" {
		t.Fatalf("items: %+v", items)
	}

	bad := sources.Instance{Name: "work", Src: fakeSource{err: errors.New("401")}}
	if r := Run(context.Background(), st, bad); r.Err == nil {
		t.Fatal("failed sync reported no error")
	}
	if items, _ := st.Items(); len(items) != 1 {
		t.Errorf("failed sync dropped the old items: %+v", items)
	}
	if syncs, _ := st.Syncs(); syncs["work"].Err != "401" || syncs["work"].Last.IsZero() {
		t.Errorf("sync state: %+v", syncs["work"])
	}
}

// Run reports what is worth a notification: new mail and what newly needs
// the user, but nothing on a source's first sync, unchanged or dismissed.
func TestRunNotify(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	run := func(err error, items ...model.Item) string {
		t.Helper()
		var ids []string
		for _, it := range Run(context.Background(), st, sources.Instance{Name: "s", Src: fakeSource{items: items, err: err}}).Notify {
			ids = append(ids, it.ID)
		}
		return strings.Join(ids, ",")
	}
	review := model.Item{ID: "review", Kind: model.KindReview}
	mail := model.Item{ID: "mail", Kind: model.KindMessage}
	low := model.Item{ID: "low", Kind: model.KindIssue, Priority: 2}
	change := model.Item{ID: "change", Kind: model.KindChange, Priority: 2}
	failing := change
	failing.Priority = 3

	if got := run(errors.New("offline")); got != "" {
		t.Errorf("failed sync: %q", got)
	}
	if got := run(nil, change); got != "" {
		t.Errorf("first sync: %q", got)
	}
	if got := run(nil, change, review, mail, low); got != "s:review,s:mail" {
		t.Errorf("new items: %q", got)
	}
	if got := run(nil, failing, review, mail, low); got != "s:change" {
		t.Errorf("checks now fail: %q", got)
	}
	if got := run(nil, failing, review, mail, low); got != "" {
		t.Errorf("nothing changed: %q", got)
	}
	if err := st.Dismiss("s:review", time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := run(nil, review); got != "" {
		t.Errorf("dismissed item: %q", got)
	}
	run(errors.New("offline"))
	if got := run(nil, review); got != "" {
		t.Errorf("dismissed item after a failed sync: %q", got)
	}
	run(nil) // reviewed
	if got := run(nil, review); got != "s:review" {
		t.Errorf("review asked for again: %q", got)
	}
}

package refresh

import (
	"context"
	"errors"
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

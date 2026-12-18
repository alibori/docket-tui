// Package refresh fetches one source and writes the result to the store.
// The UI runs one Run per source in its own tea.Cmd, so sources are
// concurrent and a slow or failing one never blocks the others.
package refresh

import (
	"context"
	"log/slog"
	"time"

	"github.com/alibori/docket-tui/internal/model"
	"github.com/alibori/docket-tui/internal/sources"
	"github.com/alibori/docket-tui/internal/store"
)

// Result is how one sync went: items stored, or why not.
type Result struct {
	Source string
	Count  int
	Err    error
}

// Run fetches inst and stores its items under its name: Source = name and
// ID = name + ":" + the source's own id.
func Run(ctx context.Context, st *store.Store, inst sources.Instance) Result {
	name := inst.Name
	states, err := st.Syncs()
	if err != nil {
		return Result{Source: name, Err: err}
	}
	since := states[name].Last
	start := time.Now()

	items, err := inst.Src.Fetch(ctx, since)
	for i := range items { // outside text: no terminal escapes on screen
		items[i] = model.CleanItem(items[i])
		items[i].Source, items[i].ID = name, name+":"+items[i].ID
	}
	if err == nil {
		err = st.Replace(name, items)
	}
	if rerr := st.RecordSync(name, start, err); rerr != nil {
		slog.Error("record sync", "source", name, "err", rerr)
	}
	if err != nil {
		slog.Error("sync failed", "source", name, "err", err, "took", time.Since(start))
		return Result{Source: name, Err: err}
	}
	slog.Info("sync ok", "source", name, "items", len(items), "since", since, "took", time.Since(start))
	return Result{Source: name, Count: len(items)}
}

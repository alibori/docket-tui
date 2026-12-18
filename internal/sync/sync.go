// Package sync fetches one source and writes the result to the store.
// The UI runs one Run per source in its own tea.Cmd, so sources are
// concurrent and a slow or failing one never blocks the others.
package sync

import (
	"context"
	"log/slog"
	"time"

	"docket/internal/model"
	"docket/internal/sources"
	"docket/internal/store"
)

type Result struct {
	Source string
	Count  int
	Err    error
}

func Run(ctx context.Context, st *store.Store, src sources.Source) Result {
	name := src.Name()
	states, err := st.Syncs()
	if err != nil {
		return Result{Source: name, Err: err}
	}
	since := states[name].Last
	start := time.Now()

	items, err := src.Fetch(ctx, since)
	for i := range items { // outside text: no terminal escapes on screen
		items[i] = model.CleanItem(items[i])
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

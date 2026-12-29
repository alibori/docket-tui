// Package standup writes what to say at a daily standup: what the user
// finished, works on today, and what needs attention.
package standup

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/alibori/docket-tui/internal/model"
	"github.com/alibori/docket-tui/internal/sources"
	"github.com/alibori/docket-tui/internal/store"
)

// Report is the text to share, and what the user should know about it.
type Report struct {
	Text    string
	Failed  []string // sources that couldn't tell what was finished, and why
	Unasked []string // sources with issues or code, but no way to tell
}

// Write asks the sources what the user finished since the last working day.
// The rest comes from the cache, as fresh as its last sync.
func Write(ctx context.Context, st *store.Store, srcs []sources.Instance, now time.Time) (Report, error) {
	items, err := st.Items()
	if err != nil {
		return Report{}, err
	}
	picks, err := st.Picks()
	if err != nil {
		return Report{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()

	lines, errs := make([][]string, len(srcs)), make([]error, len(srcs))
	var r Report
	var wg sync.WaitGroup
	for i, in := range srcs {
		src, ok := sources.RecapperOf(in.Src)
		if !ok {
			if slices.ContainsFunc(items, func(it model.Item) bool { return it.Source == in.Name && isWork(it) }) {
				r.Unasked = append(r.Unasked, in.Label)
			}
			continue
		}
		wg.Go(func() { lines[i], errs[i] = src.Recap(ctx, since(now)) })
	}
	wg.Wait()

	var done []string
	for i, in := range srcs {
		if errs[i] != nil {
			slog.Warn("standup", "source", in.Name, "err", errs[i])
			r.Failed = append(r.Failed, in.Label+": "+model.Clean(errs[i].Error(), false))
		}
		for _, l := range lines[i] {
			done = append(done, model.Clean(l, false))
		}
	}
	r.Text = text(now, done, items, picks)
	return r, nil
}

// since is the start of the last working day before now: Friday on a Monday
// or in the weekend.
func since(now time.Time) time.Time {
	d := model.StartOfDay(now).AddDate(0, 0, -1)
	for d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
		d = d.AddDate(0, 0, -1)
	}
	return d
}

// isWork is whether it is an issue or code, rather than mail or a meeting.
func isWork(it model.Item) bool {
	return it.Kind == model.KindIssue || it.Kind == model.KindReview || it.Kind == model.KindChange
}

// text is the report in plain text, without the empty sections. Mail is left
// out even if picked: its subjects aren't for the whole team.
func text(now time.Time, done []string, items []model.Item, picks map[string]time.Time) string {
	var picked, doing, attention []model.Item
	for _, it := range items {
		if it.Kind == model.KindMessage || it.Stage == model.StageDone {
			continue
		}
		// Finished since the last sync: the cache is behind.
		if it.Kind != model.KindReview && slices.ContainsFunc(done, func(d string) bool { return d == it.Title || d == "Merged "+it.Title }) {
			continue
		}
		if _, ok := picks[it.ID]; ok {
			picked = append(picked, it)
		}
		if it.Kind == model.KindIssue && it.Stage == model.StageDoing {
			doing = append(doing, it)
		}
		if it.Kind == model.KindIssue && model.BucketOf(it, now) == model.Overdue || it.Kind == model.KindChange && it.NeedsMe() {
			attention = append(attention, it)
		}
	}
	today := doing
	if len(picked) > 0 {
		today = picked
		slices.SortStableFunc(today, func(a, b model.Item) int { return picks[a.ID].Compare(picks[b.ID]) })
	}
	attention = slices.DeleteFunc(attention, func(it model.Item) bool {
		return slices.ContainsFunc(today, func(t model.Item) bool { return t.ID == it.ID })
	})

	var parts []string
	section := func(title string, lines []string) {
		if len(lines) > 0 {
			parts = append(parts, title+"\n- "+strings.Join(lines, "\n- "))
		}
	}
	section("Done since "+since(now).Format("Mon 2 Jan"), done)
	section("Today", itemLines(today, now))
	section("Needs attention", itemLines(attention, now))
	if len(parts) == 0 {
		return "Nothing to report."
	}
	return strings.Join(parts, "\n\n")
}

// itemLines are the titles, with why an item needs attention if it does.
func itemLines(items []model.Item, now time.Time) []string {
	var lines []string
	for _, it := range items {
		l := it.Title
		switch {
		case it.Kind == model.KindChange && it.NeedsMe():
			l += " (" + it.Status + ")"
		case it.Kind == model.KindIssue && model.BucketOf(it, now) == model.Overdue:
			l += " (due " + it.Due.In(now.Location()).Format("2 Jan") + ")"
		}
		lines = append(lines, l)
	}
	return lines
}

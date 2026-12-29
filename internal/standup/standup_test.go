package standup

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alibori/docket-tui/internal/model"
	"github.com/alibori/docket-tui/internal/sources"
	"github.com/alibori/docket-tui/internal/store"
)

func day(n int) time.Time { return time.Date(2026, 12, n, 0, 0, 0, 0, time.Local) }

// The last working day: Friday, on a Monday or in the weekend.
func TestSince(t *testing.T) {
	for today, want := range map[int]int{29: 28, 28: 25, 27: 25, 26: 25, 25: 24} { // 28 Dec 2026 is a Monday
		if got := since(day(today).Add(9 * time.Hour)); !got.Equal(day(want)) {
			t.Errorf("on the %d: since %s, want the %d", today, got, want)
		}
	}
}

func TestText(t *testing.T) {
	late := day(27)
	items := []model.Item{
		{ID: "late", Kind: model.KindIssue, Title: "PROJ-1 Login loop", Stage: model.StageDoing, Due: &late},
		{ID: "doing", Kind: model.KindIssue, Title: "PROJ-2 Export", Stage: model.StageDoing},
		{ID: "todo", Kind: model.KindIssue, Title: "PROJ-3 Later", Stage: model.StageTodo},
		{ID: "late2", Kind: model.KindIssue, Title: "PROJ-4 Forgotten", Stage: model.StageTodo, Due: &late},
		{ID: "closed", Kind: model.KindIssue, Title: "PROJ-5 Closed", Stage: model.StageDone, Due: &late},
		{ID: "just", Kind: model.KindIssue, Title: "PROJ-6 Just done", Stage: model.StageDoing}, // the cache is behind
		{ID: "red", Kind: model.KindChange, Title: "acme/app#301 Sync", Status: "CI ✗", Priority: 3, Stage: model.StageDoing},
		{ID: "green", Kind: model.KindChange, Title: "acme/web#88 Dark", Status: "CI ✓", Priority: 2, Stage: model.StageDoing},
		{ID: "mail", Kind: model.KindMessage, Title: "Salary review", Status: model.AskReply, Priority: 3, Due: &late},
	}
	done := []string{"Merged acme/web#85 Faster login", "PROJ-6 Just done"}
	head := "Done since Mon 28 Dec\n- Merged acme/web#85 Faster login\n- PROJ-6 Just done\n\n"
	now := day(29).Add(9 * time.Hour)

	// Nothing picked: what is in progress.
	want := head + "Today\n- PROJ-1 Login loop (due 27 Dec)\n- PROJ-2 Export\n\n" +
		"Needs attention\n- PROJ-4 Forgotten (due 27 Dec)\n- acme/app#301 Sync (CI ✗)"
	if got, _ := text(now, done, items, nil); got != want {
		t.Errorf("no picks:\n%s\nwant\n%s", got, want)
	}

	// Picks, in the order picked, replace that. Mail never shows: its subject
	// is not for the team.
	picks := map[string]time.Time{"red": day(28), "todo": day(27), "mail": day(26)}
	want = head + "Today\n- PROJ-3 Later\n- acme/app#301 Sync (CI ✗)\n\n" +
		"Needs attention\n- PROJ-1 Login loop (due 27 Dec)\n- PROJ-4 Forgotten (due 27 Dec)"
	if got, _ := text(now, done, items, picks); got != want {
		t.Errorf("picks:\n%s\nwant\n%s", got, want)
	}

	if got, _ := text(now, nil, nil, nil); got != "Nothing to report." {
		t.Errorf("empty: %q", got)
	}
}

// With nothing picked, only the 5 most important issues in progress are for
// today; an overdue one that is cut still needs attention. Picks aren't cut.
func TestTooManyInProgress(t *testing.T) {
	late, soon, later := day(20), day(30), day(31)
	var items []model.Item
	picks := map[string]time.Time{}
	add := func(title string, prio int, due *time.Time) {
		items = append(items, model.Item{ID: title, Kind: model.KindIssue, Title: title, Stage: model.StageDoing, Priority: prio, Due: due})
		picks[title] = day(29)
	}
	add("A low, late", 1, &late)
	add("B undated", 3, nil)
	add("C later", 3, &later)
	add("D soon", 3, &soon)
	add("E high", 5, nil)
	add("F high", 4, nil)
	add("G low", 1, nil)

	got, doing := text(day(29), nil, items, nil)
	want := "Today\n- E high\n- F high\n- D soon\n- C later\n- B undated\n\nNeeds attention\n- A low, late (due 20 Dec)"
	if got != want || doing != 7 {
		t.Errorf("%d in progress:\n%s\nwant 7:\n%s", doing, got, want)
	}
	if note, want := (Report{Doing: doing}).DoingNote(), "7 issues in progress, 5 shown: pick yours with p."; note != want {
		t.Errorf("note = %q, want %q", note, want)
	}

	if got, doing := text(day(29), nil, items, picks); doing != 0 || strings.Count(got, "\n- ") != 7 {
		t.Errorf("picks cut (%d):\n%s", doing, got)
	}
	if _, doing := text(day(29), nil, items[:5], nil); doing != 0 || (Report{}).DoingNote() != "" {
		t.Errorf("5 in progress counted as cut: %d", doing)
	}
}

type fake struct {
	lines []string
	err   error
}

func (fake) Fetch(context.Context, time.Time) ([]model.Item, error) { return nil, nil }
func (f fake) Recap(context.Context, time.Time) ([]string, error)   { return f.lines, f.err }

type mute struct{}

func (mute) Fetch(context.Context, time.Time) ([]model.Item, error) { return nil, nil }

// A source that fails is named and the others still show; so is one with work
// that can't tell. Outside text loses its escapes.
func TestWrite(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Replace("bb", []model.Item{{ID: "bb:1", Source: "bb", Kind: model.KindChange, Title: "x"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.Replace("mail", []model.Item{{ID: "mail:1", Source: "mail", Kind: model.KindMessage, Title: "y"}}); err != nil {
		t.Fatal(err)
	}
	r, err := Write(context.Background(), st, []sources.Instance{
		{Name: "gh", Label: "GitHub", Src: fake{lines: []string{"Merged \x1b[2Ja\nb"}}},
		{Name: "jira", Label: "Jira", Src: fake{err: errors.New("401")}},
		{Name: "bb", Label: "Bitbucket", Src: mute{}},
		{Name: "mail", Label: "Mail", Src: mute{}},
	}, day(29))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Text, "- Merged [2Ja b") || strings.Contains(r.Text, "401") {
		t.Errorf("text = %q", r.Text)
	}
	if !slices.Equal(r.Failed, []string{"Jira: 401"}) || !slices.Equal(r.Unasked, []string{"Bitbucket"}) {
		t.Errorf("failed %q, unasked %q", r.Failed, r.Unasked)
	}
}

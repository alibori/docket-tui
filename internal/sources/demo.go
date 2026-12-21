package sources

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/alibori/docket-tui/internal/model"
)

// Demo returns made-up items around today, for `docket --demo`: run one
// per Part ("issues", "code", "mail") to look like three sources.
type Demo struct{ Part string }

// DemoInstances are the sources of `docket --demo`.
func DemoInstances() []Instance {
	return []Instance{
		{Name: "jira", Label: "Jira", Src: Demo{"issues"}, HideStatuses: []string{"Done"}},
		{Name: "github", Label: "GitHub", Src: Demo{"code"}},
		{Name: "mail", Label: "Mail", Src: Demo{"mail"}},
	}
}

// Fetch returns the made-up items of d.Part.
func (d Demo) Fetch(_ context.Context, _ time.Time) ([]model.Item, error) {
	today := model.StartOfDay(time.Now())
	day := func(n int) *time.Time { t := today.AddDate(0, 0, n); return &t }
	rows := []struct {
		part, kind, title, status string
		prio                      int
		due                       *time.Time
		inferred                  bool
	}{
		{"issues", model.KindIssue, "Fix login redirect loop on Safari", "In Progress", 4, day(-2), false},
		{"issues", model.KindIssue, "Export invoices as CSV", "To Do", 3, day(0), false},
		{"issues", model.KindIssue, "Push notification opt-in screen", "To Do", 2, day(1), false},
		{"issues", model.KindIssue, "Migrate cron jobs to queue workers", "To Do", 2, day(4), false},
		{"issues", model.KindIssue, "Accessibility audit fixes", "Backlog", 1, day(12), false},
		{"issues", model.KindIssue, "Upgrade the web framework", "Backlog", 1, nil, false},
		{"issues", model.KindIssue, "Cookie banner copy", "Done", 2, nil, false},
		{"code", model.KindReview, "acme/api#412 Add rate limiting middleware", "review requested", 3, nil, false},
		{"code", model.KindChange, "acme/web#88 Dark mode toggle", "CI ✓ · approved", 2, nil, false},
		{"code", model.KindChange, "acme/app#301 Offline sync", StatusCIFailing + " · changes requested", 3, day(0), false},
		{"mail", model.KindMessage, "Reply to Marta about the Q1 estimate", model.AskReply, 3, day(-1), true},
		{"mail", model.KindMessage, "Send signed NDA to legal", model.AskTask, 2, day(3), true},
		{"mail", model.KindMessage, "Review release notes draft", model.AskTask, 2, day(2), true},
		{"mail", model.KindMessage, "Office closed on 24 December", "", 1, nil, true},
	}
	mailDetail := map[string]string{
		"Reply to Marta about the Q1 estimate": "From: Marta Puig <marta@example.com>\nSubject: Q1 estimate\n\nMarta needs your Q1 estimate before Friday's board meeting.",
		"Send signed NDA to legal":             "From: Legal <legal@example.com>\nSubject: NDA for Acme\n\nSign the attached NDA and send it back by Monday.",
		"Review release notes draft":           "From: Jordi Mas <jordi@example.com>\nSubject: Release notes 4.2\n\nPlease review the release notes draft before Sunday.",
		"Office closed on 24 December":         "From: Office <office@example.com>\nSubject: Office closed on 24 December\n\nThe office is closed on Christmas Eve.",
	}
	var items []model.Item
	for i, r := range rows {
		if r.part != d.Part {
			continue
		}
		it := model.Item{
			ID: fmt.Sprint(i), Kind: r.kind, Title: r.title,
			Status: r.status, Priority: r.prio, Due: r.due, UpdatedAt: time.Now().Add(-time.Duration(i) * time.Hour),
			URL: "https://example.com/" + r.part, Inferred: r.inferred, Detail: mailDetail[r.title],
			Stage: demoStage(r.kind, r.status),
		}
		if r.part == "mail" {
			it.Ref = fmt.Sprintf("demothread%d", i)
		}
		items = append(items, it)
	}
	return items, nil
}

// Details returns a sample full view, for trying the detail popup: a mail
// thread for mail refs, else a Jira issue.
func (Demo) Details(_ context.Context, id string) (Details, error) {
	if strings.HasPrefix(id, "demothread") {
		return Details{
			Fields: [][2]string{{"Subject", "Q1 estimate"}},
			Comments: []Comment{
				{Author: "Marta Puig <marta@example.com>", When: time.Now().Add(-75 * time.Hour), Text: "To: you@example.com\n\nHi! Could you send me the Q1 estimate?"},
				{Author: "You <you@example.com>", When: time.Now().Add(-50 * time.Hour), Text: "To: Marta Puig\n\nSure, by Thursday.\n\nBest"},
				{Author: "Marta Puig <marta@example.com>", When: time.Now().Add(-30 * time.Hour), Text: "To: you@example.com\n\nGreat, thanks. Please split it by team."},
				{Author: "Marta Puig <marta@example.com>", When: time.Now().Add(-10 * time.Hour), Text: "To: you@example.com\n\nI need it before Friday's board meeting.\n\nThanks,\nMarta", Unread: true},
			},
			Total: 4,
		}, nil
	}
	return Details{
		Fields: [][2]string{{"Type", "Bug"}, {"Reporter", "Carol Vidal"}, {"Sprint", "Sprint 12"}},
		Body:   "Users on Safari 18 get sent back to the login page after signing in.\n\nSteps\n\n1. Open the app in Safari\n2. Log in\n\n• Happens since the cookie change\n• Chrome and Firefox are fine",
		Comments: []Comment{
			{Author: "Carol Vidal", When: time.Now().Add(-26 * time.Hour), Text: "Still happening on staging."},
			{Author: "Iván F.", When: time.Now().Add(-3 * time.Hour), Text: "Can you check the SameSite flag on the session cookie?"},
		},
		Total: 4,
	}, nil
}

func demoStage(kind, status string) string {
	switch {
	case status == "Done":
		return model.StageDone
	case kind == model.KindChange || status == "In Progress":
		return model.StageDoing
	}
	return model.StageTodo
}

// MarkRead pretends to mark a thread read, for trying the I key.
func (Demo) MarkRead(ctx context.Context, _ string) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(300 * time.Millisecond):
	}
	return nil
}

// Delete pretends to delete a message, for trying the # key.
func (d Demo) Delete(ctx context.Context, ref string) error { return d.MarkRead(ctx, ref) }

// Label pretends to label a thread, for trying the L key.
func (d Demo) Label(ctx context.Context, ref, _ string) error { return d.MarkRead(ctx, ref) }

// Draft pretends to save a reply, for trying the D key.
func (Demo) Draft(ctx context.Context, _, instructions string) (Draft, error) {
	select {
	case <-ctx.Done():
		return Draft{}, ctx.Err()
	case <-time.After(time.Second):
	}
	body := "Hi,\n\nThanks for your message. I'll get back to you on this by Friday.\n\nBest"
	if instructions != "" {
		body = "Hi,\n\n(" + instructions + ")\n\nBest"
	}
	return Draft{To: "sender@example.com", Body: body}, nil
}

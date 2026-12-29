package sources

import (
	"cmp"
	"context"
	"fmt"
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
		{Name: "calendar", Label: "Calendar", Src: Demo{"calendar"}},
	}
}

// Fetch returns the made-up items of d.Part.
func (d Demo) Fetch(_ context.Context, _ time.Time) ([]model.Item, error) {
	today := model.StartOfDay(time.Now())
	day := func(n int) *time.Time { t := today.AddDate(0, 0, n); return &t }
	at := func(n, h, m int) *time.Time {
		t := today.AddDate(0, 0, n).Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
		return &t
	}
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
		{"calendar", model.KindEvent, "Sprint retro", "16:00–17:00 · Room 2", 0, at(-1, 16, 0), false},
		{"calendar", model.KindEvent, "Design review", "15:00–16:00 · Room 4", 0, at(0, 15, 0), false},
		{"calendar", model.KindEvent, "Team standup", "09:30–09:45", 0, at(0, 9, 30), false},
		{"calendar", model.KindEvent, "Planning", "10:00–11:30", 0, at(2, 10, 0), false},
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

// Details returns the made-up full view of one item: an issue, a pull request
// or a mail thread.
func (d Demo) Details(ctx context.Context, id string) (Details, error) {
	items, err := d.Fetch(ctx, time.Time{})
	if err != nil {
		return Details{}, err
	}
	for _, it := range items {
		if cmp.Or(it.Ref, it.ID) == id {
			return demoDetails(it.Title), nil
		}
	}
	return Details{}, fmt.Errorf("no demo item %q", id)
}

// demoDetails is the full view of the item called title.
func demoDetails(title string) Details {
	ago := func(hours int) time.Time { return time.Now().Add(-time.Duration(hours) * time.Hour) }
	issue := func(kind, reporter, sprint, body string, comments ...Comment) Details {
		d := Details{Fields: [][2]string{{"Type", kind}, {"Reporter", reporter}}, Body: body, Comments: comments, Total: len(comments)}
		if sprint != "" {
			d.Fields = append(d.Fields, [2]string{"Sprint", sprint})
		}
		return d
	}
	pull := func(author, branch, changes, body string, comments ...Comment) Details {
		return Details{Fields: [][2]string{{"Author", author}, {"Branch", branch + " → main"}, {"Changes", changes}},
			Body: body, Comments: comments, Total: len(comments)}
	}
	mail := func(subject string, messages ...Comment) Details {
		return Details{Fields: [][2]string{{"Subject", subject}}, Comments: messages, Total: len(messages)}
	}

	switch title {
	case "Fix login redirect loop on Safari":
		d := issue("Bug", "Carol Vidal", "Sprint 12",
			"Users on Safari 18 get sent back to the login page after signing in.\n\nSteps\n\n1. Open the app in Safari\n2. Log in\n\n• Happens since the cookie change\n• Chrome and Firefox are fine",
			Comment{Author: "Carol Vidal", When: ago(26), Text: "Still happening on staging."},
			Comment{Author: "Iván F.", When: ago(3), Text: "Can you check the SameSite flag on the session cookie?"})
		d.Total = 4 // to show "last 2 of 4"
		return d
	case "Export invoices as CSV":
		return issue("Story", "Ana Roca", "Sprint 12",
			"Accounting wants to download a month of invoices as one CSV file.\n\n• One row per invoice\n• Dates as 2026-01-31, amounts with a dot",
			Comment{Author: "Ana Roca", When: ago(20), Text: "A semicolon as separator, please: they open it in Excel."})
	case "Push notification opt-in screen":
		return issue("Story", "Iván F.", "Sprint 12",
			"Explain what we notify about before the system asks for permission. \"Not now\" asks again after two weeks.")
	case "Migrate cron jobs to queue workers":
		return issue("Task", "Carol Vidal", "Sprint 12",
			"The nightly jobs overlap when one runs late. Move them to the queue, one at a time:\n\n1. Invoice reminders\n2. Search index\n3. Usage reports",
			Comment{Author: "Iván F.", When: ago(30), Text: "Start with the reminders, they fail most often."})
	case "Accessibility audit fixes":
		return issue("Task", "Ana Roca", "",
			"What the audit found:\n\n• Low contrast in the secondary buttons\n• Form errors are not read aloud\n• The date picker can't be used with the keyboard")
	case "Upgrade the web framework":
		return issue("Task", "Iván F.", "",
			"Our version gets security fixes for a few more months only. Read the upgrade guide and list what breaks.")
	case "Cookie banner copy":
		return issue("Task", "Ana Roca", "Sprint 11",
			"Use the text legal approved, in all three languages.",
			Comment{Author: "Ana Roca", When: ago(50), Text: "Live and checked, thanks!"})

	case "acme/api#412 Add rate limiting middleware":
		return pull("ivan-f", "rate-limit", "+214 −12 in 6 files",
			"Limits each API key to 100 requests a minute and answers 429 with a Retry-After header above that.\n\nThe counters are in Redis, so all servers share them.",
			Comment{Author: "ivan-f", When: ago(7), Text: "Ready for review. Is 100 a minute enough for the mobile app?"})
	case "acme/web#88 Dark mode toggle":
		return pull("you", "dark-mode", "+96 −31 in 9 files",
			"Adds a light / dark / system switch to the settings and remembers the choice.",
			Comment{Author: "carol-v", When: ago(8), Text: "Approved\nLooks great, also on my phone."})
	case "acme/app#301 Offline sync":
		return pull("you", "offline-sync", "+540 −88 in 17 files",
			withFailing([]string{"test (ios)"}, "Keeps edits made without a connection and sends them once it is back. The latest edit wins."),
			Comment{Author: "ana-roca", When: ago(12), Text: "Requested changes\nTwo edits of the same note lose the first one. Can we keep both?"},
			Comment{Author: "carol-v", When: ago(9), Text: "The iOS test fails for me too, it looks like a timeout."})

	case "Reply to Marta about the Q1 estimate":
		const marta = "Marta Puig <marta@example.com>"
		return mail("Q1 estimate",
			Comment{Author: marta, When: ago(75), Text: "To: you@example.com\n\nHi! Could you send me the Q1 estimate?"},
			Comment{Author: "You <you@example.com>", When: ago(50), Text: "To: Marta Puig\n\nSure, by Thursday.\n\nBest"},
			Comment{Author: marta, When: ago(30), Text: "To: you@example.com\n\nGreat, thanks. Please split it by team."},
			Comment{Author: marta, When: ago(10), Text: "To: you@example.com\n\nI need it before Friday's board meeting.\n\nThanks,\nMarta", Unread: true})
	case "Send signed NDA to legal":
		return mail("NDA for Acme",
			Comment{Author: "Legal <legal@example.com>", When: ago(11), Text: "To: you@example.com\n\nHello,\n\nThe NDA for Acme is attached. Please sign it and send it back by Monday.\n\nLegal team", Unread: true})
	case "Review release notes draft":
		return mail("Release notes 4.2",
			Comment{Author: "Jordi Mas <jordi@example.com>", When: ago(12), Text: "To: you@example.com\n\nHi,\n\nHere is the draft of the 4.2 release notes. Could you review it before Sunday? I'm least sure about the part on offline sync.\n\nJordi", Unread: true})
	case "Sprint retro":
		return Details{Body: "What went well, what didn't, and one thing to change."}
	case "Design review":
		return Details{Body: "The new onboarding screens, with the mobile team."}
	case "Team standup":
		return Details{Body: "Yesterday, today, anything in the way."}
	case "Planning":
		return Details{Body: "Next sprint's goal and stories."}
	case "Office closed on 24 December":
		return mail("Office closed on 24 December",
			Comment{Author: "Office <office@example.com>", When: ago(13), Text: "To: everyone@example.com\n\nHi all,\n\nThe office is closed on Christmas Eve. Happy holidays!", Unread: true})
	}
	return Details{}
}

// Recap returns made-up finished work of d.Part, for the standup.
func (d Demo) Recap(context.Context, time.Time) ([]string, error) {
	return map[string][]string{
		"issues": {"Cookie banner copy"},
		"code":   {"Merged acme/web#85 Faster login page", "Reviewed acme/api#409 Retry failed jobs"},
	}[d.Part], nil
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

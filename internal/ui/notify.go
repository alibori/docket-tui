package ui

import (
	"context"
	"fmt"
	"log/slog"
	"os/exec"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/alibori/docket-tui/internal/config"
	"github.com/alibori/docket-tui/internal/model"
)

// notify shows one desktop notification for what a sync of source brought,
// unless they are off or the user is looking at docket anyway.
func (m Model) notify(source string, items []model.Item) tea.Cmd {
	if len(items) == 0 || m.focused {
		return nil
	}
	title, body := notifyText(m.label(source), items)
	switch m.cfg.Notifications {
	case config.NotifyTerminal:
		return tea.SendNotification(tea.Notification{Title: title, Body: body, OnlyWhenUnfocused: true})
	case config.NotifySystem:
		return m.job(func(ctx context.Context) tea.Msg {
			ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			args := notifyArgs(runtime.GOOS, title, body)
			if err := exec.CommandContext(ctx, args[0], args[1:]...).Run(); err != nil && m.opts.Ctx.Err() == nil {
				slog.Warn("notification", "err", err)
				return flashMsg("Couldn't show a notification: " + err.Error())
			}
			return nil
		})
	}
	return nil
}

// notifyText is the title and body for items, all from the source shown as
// label.
func notifyText(label string, items []model.Item) (title, body string) {
	if len(items) == 1 {
		return label, items[0].Title
	}
	const most = 3 // titles that fit in a popup
	var parts []string
	for _, it := range items[:min(most, len(items))] {
		parts = append(parts, it.Title)
	}
	if n := len(items) - most; n > 0 {
		parts = append(parts, fmt.Sprintf("%d more", n))
	}
	return fmt.Sprintf("%s: %d new", label, len(items)), strings.Join(parts, " · ")
}

// notifyBody escapes what notify-send reads in a body: markup, and
// backslash sequences such as \n.
var notifyBody = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `\`, `\\`)

// notifyArgs is the program that shows a notification on goos, with its
// arguments. The text comes from outside, so it is only ever an argument
// after "--": never an option, nor part of the AppleScript.
func notifyArgs(goos, title, body string) []string {
	if goos == "darwin" {
		return []string{"osascript",
			"-e", "on run argv",
			"-e", "display notification (item 2 of argv) with title (item 1 of argv)",
			"-e", "end run",
			"--", title, body}
	}
	return []string{"notify-send", "--app-name=docket", "--", title, notifyBody.Replace(body)}
}

package ui

import "charm.land/bubbles/v2/key"

// keyMap holds the bindings; their help is written out in helpLines.
type keyMap struct {
	Day, Week, Month, Prev, Next, Today, Up, Down     key.Binding
	Open, Close, Browser, Refresh, RefreshAll, Filter key.Binding
	Dismiss, Undo, Toggle, Settings, Help, Quit       key.Binding
	Presets, NextTab, PrevTab, Draft, MarkRead        key.Binding
	ExpandAll, PageUp, PageDown, Top, Bottom          key.Binding
	Dismissed, Delete, Label, Snooze, SnoozeWeek      key.Binding
	Pick, Standup, Copy, Edit                         key.Binding
}

func b(keys ...string) key.Binding { return key.NewBinding(key.WithKeys(keys...)) }

var keys = keyMap{
	Day:        b("d"),
	Week:       b("w"),
	Month:      b("m"),
	Prev:       b("left", "h"),
	Next:       b("right", "l"),
	Today:      b("t"),
	Up:         b("up", "k"),
	Down:       b("down", "j"),
	Open:       b("enter"),
	Close:      b("esc"),
	Browser:    b("o"),
	Dismiss:    b("x"),
	Snooze:     b("z"), // hide until tomorrow
	SnoozeWeek: b("Z"), // hide until next Monday
	Pick:       b("p"), // put in, or take out of, today's Picked section
	Standup:    b("S"),
	Copy:       b("y"), // standup popup: copy the text
	Edit:       b("e"), // standup popup: change it in the editor
	Undo:       b("u"),
	Dismissed:  b("U"), // the dismissed and snoozed items, to bring one back
	Refresh:    b("r"),
	RefreshAll: b("R"),
	Filter:     b("/"),
	Presets:    b("f"),
	Toggle:     b("1", "2", "3", "4"), // tabs
	NextTab:    b("tab"),
	PrevTab:    b("shift+tab"),
	Draft:      b("D"), // draft a reply to a mail, saved as a draft
	MarkRead:   b("I"), // mark a mail read (Gmail's own shortcut)
	Delete:     b("#"), // move a mail to the trash (Gmail's own shortcut)
	Label:      b("L"), // label a mail's thread
	ExpandAll:  b("e"), // mail popup: expand/collapse the older messages
	PageUp:     b("pgup"),
	PageDown:   b("pgdown"),
	Top:        b("g", "home"),
	Bottom:     b("G", "end"),
	Settings:   b("s"),
	Help:       b("?"),
	Quit:       b("q", "ctrl+c"),
}

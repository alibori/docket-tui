package ui

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/zalando/go-keyring"

	"github.com/alibori/docket-tui/internal/config"
	"github.com/alibori/docket-tui/internal/model"
	"github.com/alibori/docket-tui/internal/sources"
	"github.com/alibori/docket-tui/internal/store"
)

// signInSource can be signed in to; answer ends the wait for the browser.
type signInSource struct {
	fetched chan struct{}
	answer  chan error
}

func (s signInSource) Fetch(context.Context, time.Time) ([]model.Item, error) {
	s.fetched <- struct{}{}
	return nil, nil
}

func (s signInSource) SignIn(ctx context.Context) (string, func() (string, error), error) {
	return "https://accounts.example.com/auth?state=x", func() (string, error) {
		select {
		case err := <-s.answer:
			return "new-refresh", err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}, nil
}

func TestSignInKey(t *testing.T) {
	keyring.MockInit()
	t.Setenv("BROWSER", "true") // the program: opens nothing
	st, _ := store.Open(":memory:")
	defer st.Close()
	src := signInSource{fetched: make(chan struct{}, 10), answer: make(chan error, 1)}
	var m tea.Model = New(Options{
		Store: st, ConfigPath: filepath.Join(t.TempDir(), "config.toml"),
		Config: config.Config{Sources: []config.Source{{Name: "mail", Type: "imap"}, {Name: "github", Type: "github"}}},
		Sources: func(config.Config) ([]sources.Instance, error) {
			return []sources.Instance{{Name: "mail", Label: "Mail", Src: src}, {Name: "github", Label: "GitHub", Src: heldSource{}}}, nil
		},
	})
	msgs := make(chan tea.Msg, 100)
	var send func(tea.Msg)
	run := func(cmd tea.Cmd) {
		if cmd != nil {
			go func() { msgs <- cmd() }()
		}
	}
	send = func(msg tea.Msg) {
		if b, ok := msg.(tea.BatchMsg); ok {
			for _, c := range b {
				run(c)
			}
			return
		}
		var cmd tea.Cmd
		m, cmd = m.Update(msg)
		run(cmd)
	}
	screen := func() string { return ansi.Strip(m.View().Content) }
	until := func(what string, done func() bool) {
		t.Helper()
		for end := time.After(5 * time.Second); !done(); {
			select {
			case msg := <-msgs:
				send(msg)
			case <-time.After(5 * time.Millisecond):
			case <-end:
				t.Fatalf("no %s:\n%s", what, screen())
			}
		}
	}
	shows := func(text string) { t.Helper(); until(text, func() bool { return strings.Contains(screen(), text) }) }
	press := func(k rune) { send(tea.KeyPressMsg{Text: string(k), Code: k}) }
	token := func() string {
		v, _ := config.Secret("mail", sources.Field{Key: sources.RefreshToken})
		return v
	}
	send(tea.WindowSizeMsg{Width: 120, Height: 40})
	press('s')
	shows("sign in") // the footer's key

	press('o')
	shows("Waiting for your browser")
	send(tea.KeyPressMsg{Code: tea.KeyEscape})
	shows("+ Add a source")
	if token() != "" {
		t.Error("cancelled, but a token was saved")
	}

	press('o')
	shows("Waiting for your browser")
	src.answer <- errors.New("Google refused")
	shows("Google refused")

	press('o')
	shows("Waiting for your browser")
	src.answer <- nil
	until("sync after signing in", func() bool { return len(src.fetched) > 0 })
	if token() != "new-refresh" || strings.Contains(screen(), "Waiting for") {
		t.Errorf("signed in: token %q\n%s", token(), screen())
	}

	press('j') // GitHub has no sign-in
	if strings.Contains(screen(), "sign in") {
		t.Errorf("offered for GitHub:\n%s", screen())
	}
	press('o')
	shows("needs no browser sign-in")
}

// The form leaves out what only docket fills in.
func TestHiddenField(t *testing.T) {
	f := newSettings()
	f.edit(config.Source{Name: "mail", Type: "imap"}, true)
	keys := ""
	for _, fd := range f.fields {
		keys += fd.Key + " "
	}
	if !strings.Contains(keys, "client_id client_secret") || strings.Contains(keys, sources.RefreshToken) {
		t.Errorf("fields: %s", keys)
	}
}

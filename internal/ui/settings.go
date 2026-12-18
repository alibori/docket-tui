package ui

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"docket/internal/config"
)

// Settings form fields, in display order.
const (
	fJiraURL = iota
	fJiraEmail
	fJiraToken
	fClaudeCmd
	fMailEvery
	fHideStatuses
)

var fieldLabels = []string{"Jira URL", "Jira email", "Jira token", "Claude command", "Check mail (min)", "Hide Jira"}

// fieldHelp explains the focused field, under the form.
var fieldHelp = []string{
	"Your Jira Cloud address. Leave it empty to turn Jira off.",
	"The email you sign in to Atlassian with.",
	"A classic API token: id.atlassian.com → Security → Create API token (not \"with scopes\"). It is kept in your OS keyring, not in the config file.",
	"How to start Claude, used to find tasks in your mail. Shell aliases don't work here: write what the alias runs, e.g. CLAUDE_CONFIG_DIR=$HOME/.claude-alt claude",
	"How often Claude checks your unread mail, in minutes. Leave it empty for every 30 minutes; 0 checks only when you press R.",
	"Jira statuses to hide, separated by commas, e.g. Done, Won't Do. The \"Hide finished Jira\" filter hides them; it is on when docket starts and f turns it off.",
}

type settingsForm struct {
	inputs []textinput.Model
	focus  int
	err    string
	saving bool
}

type settingsSavedMsg struct {
	cfg config.Config
	err error
}

func newSettings(cfg config.Config) *settingsForm {
	f := &settingsForm{inputs: make([]textinput.Model, len(fieldLabels))}
	values := []string{cfg.Jira.BaseURL, cfg.Jira.Email, "", cfg.Claude.Command, strconv.Itoa(cfg.Claude.IntervalMinutes), strings.Join(cfg.Jira.HideStatuses, ", ")}
	placeholders := []string{"https://yourcompany.atlassian.net", "you@company.com", "paste your Atlassian API token", "claude",
		fmt.Sprintf("%d (every half hour)", config.DefaultMailInterval), "Done"}
	if cfg.Jira.APIToken != "" {
		placeholders[fJiraToken] = "saved (leave empty to keep it)"
	}
	for i := range f.inputs {
		in := textinput.New()
		in.Prompt = ""
		in.SetValue(values[i])
		in.Placeholder = placeholders[i]
		in.SetWidth(64)
		f.inputs[i] = in
	}
	f.inputs[fJiraToken].EchoMode = textinput.EchoPassword
	f.inputs[0].Focus()
	return f
}

func (m Model) settingsKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	f := m.settings
	if f.saving {
		return m, nil
	}
	f.err = ""
	switch msg.String() {
	case "esc":
		m.settings = nil
		return m, nil
	case "ctrl+s":
		return m, m.saveSettings()
	case "enter":
		if f.focus == len(f.inputs)-1 {
			return m, m.saveSettings()
		}
		return m, f.setFocus(f.focus + 1)
	case "tab", "down":
		return m, f.setFocus(f.focus + 1)
	case "shift+tab", "up":
		return m, f.setFocus(f.focus - 1)
	}
	var cmd tea.Cmd
	f.inputs[f.focus], cmd = f.inputs[f.focus].Update(msg)
	return m, cmd
}

func (f *settingsForm) setFocus(i int) tea.Cmd {
	f.inputs[f.focus].Blur()
	f.focus = (i + len(f.inputs)) % len(f.inputs)
	return f.inputs[f.focus].Focus()
}

// saveSettings validates the form and, if it is valid, stores the token in
// the keyring and rewrites config.toml in the background.
func (m Model) saveSettings() tea.Cmd {
	f := m.settings
	val := func(i int) string { return strings.TrimSpace(f.inputs[i].Value()) }

	cfg := m.cfg
	cfg.Jira.BaseURL = strings.TrimRight(val(fJiraURL), "/")
	cfg.Jira.Email = val(fJiraEmail)
	cfg.Claude.Command = val(fClaudeCmd)
	cfg.Claude.IntervalMinutes = config.DefaultMailInterval
	if v := val(fMailEvery); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			f.err = "Check mail: write a number of minutes, like 30, or 0 to check only when you press R."
			return nil
		}
		cfg.Claude.IntervalMinutes = n
	}
	cfg.Jira.HideStatuses = []string{}
	for _, s := range strings.Split(val(fHideStatuses), ",") {
		if s = strings.TrimSpace(s); s != "" {
			cfg.Jira.HideStatuses = append(cfg.Jira.HideStatuses, s)
		}
	}
	token := val(fJiraToken)
	if token != "" {
		cfg.Jira.APIToken = token
	}
	if err := cfg.Validate(); err != nil {
		f.err = err.Error()
		return nil
	}
	if _, prog, _ := cfg.Claude.Split(); prog != "" { // Validate above reported other problems
		if _, err := exec.LookPath(prog); err != nil {
			f.err = fmt.Sprintf("Claude command: can't find the program %q. Check the spelling, or use its full path.", prog)
			return nil
		}
	}

	f.saving = true
	path := m.opts.ConfigPath
	return func() tea.Msg {
		if token != "" {
			if err := config.SetJiraToken(token); err != nil {
				return settingsSavedMsg{err: fmt.Errorf("save token to keyring: %w", err)}
			}
			// JIRA_API_TOKEN, if set, still wins: reflect what will be used.
			if tok, err := config.JiraToken(); err == nil {
				cfg.Jira.APIToken = tok
			}
		}
		return settingsSavedMsg{cfg: cfg, err: config.Save(path, cfg)}
	}
}

func (m Model) settingsView(h int) string {
	f := m.settings
	const textW = 80
	lines := []string{
		m.st.title.Render("Settings"),
		m.st.muted.Render("Saved in " + tildePath(m.opts.ConfigPath) + ". Other options are in that file."),
		"",
	}
	for i, in := range f.inputs {
		label := m.st.muted
		if i == f.focus {
			label = m.st.active
		}
		lines = append(lines, label.Render(fmt.Sprintf("%-16s", fieldLabels[i]))+in.View())
	}
	lines = append(lines, "", m.st.soft.Width(textW).Render(fieldHelp[f.focus]))
	if f.focus == fJiraToken && os.Getenv("JIRA_API_TOKEN") != "" {
		lines = append(lines, m.st.err.Render("JIRA_API_TOKEN is set in your environment and is used instead."))
	}
	switch {
	case f.saving:
		lines = append(lines, "", m.st.soft.Render("Saving…"))
	case f.err != "":
		lines = append(lines, "", m.st.err.Width(textW).Render(f.err))
	}
	lines = append(lines, "", m.hint("tab", "next field")+"  "+m.hint("ctrl+u", "clear field")+"  "+m.hint("ctrl+s", "save")+"  "+m.hint("esc", "cancel"))
	box := m.st.box.Render(strings.Join(lines, "\n"))
	return lipgloss.Place(m.w, h, lipgloss.Center, lipgloss.Center, box)
}

// tildePath shows a path under $HOME as ~/….
func tildePath(p string) string {
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(p, home+"/") {
		return "~" + p[len(home):]
	}
	return p
}

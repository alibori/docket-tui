package claudemail

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/alibori/docket-tui/internal/model"
)

// readPrompt and markReadPrompt ask for exactly one tool call: %[1]s the
// tool, %[2]s the thread id. docket reads the tool's own result, so Claude
// has nothing to write.
const (
	readPrompt     = `Call %[1]s once with threadId "%[2]s" and messageFormat "PLAIN_TEXT". Call nothing else. Then answer only: done.`
	markReadPrompt = `Call %[1]s once with threadId "%[2]s" and labelIds ["UNREAD"]. Call nothing else. Then answer only: done.`
)

// Details is one thread, as docket's details_command prints it.
type Details struct {
	Fields   [][2]string `json:"fields"`
	Body     string      `json:"body"`
	Comments []Comment   `json:"comments"` // the messages, newest last
	Total    int         `json:"total"`
}

// Comment is one message of a thread.
type Comment struct {
	Author string    `json:"author"`
	When   time.Time `json:"date,omitzero"`
	Text   string    `json:"text"`
	Unread bool      `json:"unread"`
}

// readTool is the allowed tool that fetches a whole thread, if any.
func (c Claude) readTool() string {
	for _, t := range c.Tools {
		if strings.HasSuffix(t, "__get_thread") {
			return t
		}
	}
	return ""
}

// Details fetches Gmail thread ref (an item's Ref) and returns its messages
// as Gmail gave them to the tool: Claude only makes the call.
func (c Claude) Details(ctx context.Context, ref string) (Details, error) {
	tool := c.readTool()
	if tool == "" {
		return Details{}, errors.New("add the tool that fetches a whole thread (e.g. mcp__claude_ai_Gmail__get_thread) to allowed_tools in the settings file to read mail here")
	}
	if !threadID.MatchString(ref) {
		return Details{}, fmt.Errorf("%q is not a thread id", ref)
	}
	got, err := c.oneCall(ctx, readPrompt, tool, ref, map[string]any{"threadId": ref})
	if err != nil {
		return Details{}, err
	}
	if _, ok := savedOutput(got.Result, claudeDir(childEnv(os.Environ(), c.Env))); ok { // stream couldn't read the saved copy (logged)
		return Details{}, errors.New("the thread was too long for Claude and its saved copy couldn't be read")
	}
	return parseThread(got.Result), nil
}

// savedPath finds the file Claude Code puts a too-long tool result in; the
// result then only says where it is.
var savedPath = regexp.MustCompile(`saved to (/\S+/tool-results/[A-Za-z0-9_.-]+\.txt)`)

// savedOutput is the saved file named in a tool result, if that is what it
// is. docket reads and then deletes that file, so it must be inside
// claude's own projects folder under dir (see claudeDir): a path that
// mail content managed to put there can't point anywhere else.
func savedOutput(result, dir string) (string, bool) {
	if !strings.HasPrefix(result, "Error: result (") {
		return "", false
	}
	m := savedPath.FindStringSubmatch(result)
	if m == nil || filepath.Clean(m[1]) != m[1] || !strings.HasPrefix(m[1], filepath.Join(dir, "projects")+"/") {
		return "", false
	}
	return m[1], true
}

// claudeDir is where a claude run with environment env keeps its files:
// $CLAUDE_CONFIG_DIR (the last one set wins, as for the child), else ~/.claude.
func claudeDir(env []string) string {
	for i := len(env) - 1; i >= 0; i-- {
		if v, ok := strings.CutPrefix(env[i], "CLAUDE_CONFIG_DIR="); ok && v != "" {
			return filepath.Clean(v)
		}
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude")
}

// maxSaved caps a saved tool result docket will read.
const maxSaved = 64 << 20

// takeSaved reads a saved tool result and deletes it: it is a copy of your
// mail that nothing else needs (Claude Code would delete it on exit too).
func takeSaved(path string) (string, error) {
	fi, err := os.Lstat(path)
	switch {
	case err != nil:
		return "", err
	case !fi.Mode().IsRegular():
		return "", fmt.Errorf("%s is not a regular file", path)
	case fi.Size() > maxSaved:
		return "", fmt.Errorf("%s is %d MB", path, fi.Size()>>20)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if err := os.Remove(path); err != nil {
		slog.Warn("mail: remove saved thread", "path", path, "err", err)
	}
	return string(b), nil
}

// MarkRead removes the UNREAD label from Gmail thread ref; the guard lets
// the tool through with exactly that thread and label, nothing else.
func (c Claude) MarkRead(ctx context.Context, ref string) error {
	if c.MarkReadTool == "" {
		return errors.New("marking read is off: set mark_read_tool in the settings file")
	}
	if !threadID.MatchString(ref) {
		return fmt.Errorf("%q is not a thread id", ref)
	}
	_, err := c.oneCall(ctx, markReadPrompt, c.MarkReadTool, ref, map[string]any{"threadId": ref, "labelIds": []any{"UNREAD"}})
	return err
}

// oneCall runs prompt with only tool allowed, pinned to input, and returns
// that call; an error if Claude didn't make it or the tool failed.
func (c Claude) oneCall(ctx context.Context, prompt, tool, ref string, input map[string]any) (toolCall, error) {
	pin, _ := json.Marshal(input)
	_, calls, err := c.run(ctx, fmt.Sprintf(prompt, tool, ref), "haiku", []string{tool}, tool+"="+string(pin))
	if err != nil {
		return toolCall{}, err
	}
	for _, call := range calls[tool] { // the first that worked; a blocked try comes back as an error
		if !call.IsError {
			return call, nil
		}
	}
	if got := calls[tool]; len(got) > 0 {
		return toolCall{}, fmt.Errorf("the mail service: %s", model.FirstLine(got[len(got)-1].Result))
	}
	return toolCall{}, fmt.Errorf("claude did not call %s", tool)
}

// maxBody caps one message's text.
const maxBody = 20000

// parseThread reads get_thread's result: {"messages": [{sender,
// toRecipients, date, subject, plaintextBody, …}]}. The shape is read
// loosely; text that doesn't parse is shown as it is.
func parseThread(text string) Details {
	var th struct {
		Messages []map[string]any `json:"messages"`
	}
	if json.Unmarshal([]byte(text), &th) != nil || len(th.Messages) == 0 {
		slog.Warn("mail: unexpected thread format", "start", model.FirstLine(text))
		return Details{Body: model.ClipRunes(model.Clean(text, true), maxBody)}
	}
	var d Details
	for _, msg := range th.Messages {
		names, _ := msg["addressDisplayNames"].(map[string]any)
		if d.Fields == nil {
			if subj := str(msg["subject"]); subj != "" {
				d.Fields = [][2]string{{"Subject", model.Clean(subj, false)}}
			}
		}
		body := str(msg["plaintextBody"])
		if body == "" {
			body = str(msg["snippet"])
		}
		body = stripQuoted(body)
		if to := people(msg["toRecipients"], names, false); to != "" {
			body = "To: " + to + "\n\n" + body
		}
		labels, _ := msg["labelIds"].([]any)
		d.Comments = append(d.Comments, Comment{
			Author: model.Clean(people(msg["sender"], names, true), false),
			When:   when(str(msg["date"])),
			Text:   model.ClipRunes(model.Clean(body, true), maxBody),
			Unread: slices.Contains(labels, any("UNREAD")),
		})
	}
	d.Total = len(d.Comments)
	return d
}

// str is v if it is a string (or a number), else "".
func str(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

// people formats an address, a list of them, or {name, email} objects;
// names maps addresses to display names. full keeps the address too.
func people(v any, names map[string]any, full bool) string {
	switch v := v.(type) {
	case []any:
		var out []string
		for _, p := range v {
			if s := people(p, names, full); s != "" {
				out = append(out, s)
			}
		}
		return strings.Join(out, ", ")
	case map[string]any:
		addr := cmp.Or(str(v["email"]), str(v["emailAddress"]), str(v["address"]))
		if name := cmp.Or(str(v["displayName"]), str(v["name"])); name != "" {
			names = map[string]any{addr: name}
		}
		return people(addr, names, full)
	case string:
		name := str(names[v])
		switch {
		case name == "" || name == v:
			return v
		case full:
			return name + " <" + v + ">"
		}
		return name
	}
	return ""
}

// when reads RFC 3339 or unix milliseconds; zero if neither.
func when(s string) time.Time {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t
	}
	if ms, err := strconv.ParseInt(s, 10, 64); err == nil && ms > 1e11 {
		return time.UnixMilli(ms)
	}
	return time.Time{}
}

// Lines that start the quoted earlier mail under a reply.
var (
	// "On Tue, 3 Dec 2026, Marta <m@x.com> wrote:" and its translations; the
	// line may be wrapped, so only its end is matched.
	wroteLine = regexp.MustCompile(`(?i)(wrote|escribió|va escriure|a écrit|schrieb|ha scritto|escreveu):$`)
	onLine    = regexp.MustCompile(`^(On|El|Le|Am|Il|Em|Op) `) // its start, when wrapped
	// Outlook: "From: X" followed within a few lines by "Sent: …".
	fromLine = regexp.MustCompile(`^\*?(From|De|Von|Da|Van):\*?\s`)
	sentLine = regexp.MustCompile(`^\*?(Sent|Date|Enviado|Enviat|Fecha|Data|Gesendet|Inviato|Envoyé|Verzonden):\*?\s`)
	origLine = regexp.MustCompile(`(?i)^-{2,}\s*(original message|mensaje original|missatge original|message d'origine|ursprüngliche nachricht)`)
)

// quoteStart is the line where the quoted history of a reply starts, or
// len(lines). A quote on the first line is not cut: that is all there is.
func quoteStart(lines []string) int {
	for i := 1; i < len(lines); i++ {
		l := strings.TrimSpace(lines[i])
		switch {
		case origLine.MatchString(l):
			return i
		case wroteLine.MatchString(l) && onLine.MatchString(l):
			return i
		case wroteLine.MatchString(l) && onLine.MatchString(strings.TrimSpace(lines[i-1])):
			return i - 1 // a wrapped "On … <\naddr> wrote:"
		case fromLine.MatchString(l):
			for _, next := range lines[i+1 : min(len(lines), i+6)] {
				if sentLine.MatchString(strings.TrimSpace(next)) {
					if strings.Trim(strings.TrimSpace(lines[i-1]), "_-") == "" && i > 1 { // the rule above it
						return i - 1
					}
					return i
				}
			}
		}
	}
	return len(lines)
}

// stripQuoted drops the quoted earlier mail under a reply (">" lines, "On
// … wrote:", Outlook's "From: … Sent: …" and the like): the thread shows
// those messages already.
func stripQuoted(body string) string {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	lines := strings.Split(body, "\n")
	lines = lines[:quoteStart(lines)]
	end, quoted := len(lines), false
	for end > 0 {
		l := strings.TrimSpace(lines[end-1])
		if strings.HasPrefix(l, ">") {
			quoted = true
		} else if l != "" {
			break
		}
		end--
	}
	if quoted && end > 0 && strings.HasSuffix(strings.TrimSpace(lines[end-1]), ":") {
		end--
	}
	if s := strings.TrimSpace(strings.Join(lines[:end], "\n")); s != "" {
		return s
	}
	return strings.TrimSpace(body) // nothing but a quote: show it rather than nothing
}

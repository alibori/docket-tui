package sources

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/alibori/docket-tui/internal/model"
)

const jiraShownComments = 3

// jiraKey matches issue keys like PROJ-123 (they go into a URL path).
var jiraKey = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*-[0-9]+$`)

// Details fetches one issue's description, last comments and context.
func (j *Jira) Details(ctx context.Context, id string) (Details, error) {
	key := id
	if !jiraKey.MatchString(key) {
		return Details{}, fmt.Errorf("not a Jira issue key: %s", id)
	}
	sprint, err := j.setup(ctx)
	if err != nil {
		return Details{}, err
	}
	fields := "description,comment,reporter,assignee,labels,issuetype,created"
	if sprint != "" {
		fields += "," + sprint
	}
	var is struct {
		Fields map[string]json.RawMessage `json:"fields"`
	}
	if err := j.get(ctx, j.api()+"/issue/"+url.PathEscape(key)+"?"+url.Values{"fields": {fields}}.Encode(), &is); err != nil {
		return Details{}, err
	}
	var f struct {
		Description json.RawMessage       `json:"description"`
		IssueType   struct{ Name string } `json:"issuetype"`
		Reporter    *struct {
			DisplayName string `json:"displayName"`
		} `json:"reporter"`
		Assignee *struct {
			DisplayName string `json:"displayName"`
		} `json:"assignee"`
		Labels  []string `json:"labels"`
		Created string   `json:"created"`
		Comment struct {
			Total    int `json:"total"`
			Comments []struct {
				Author struct {
					DisplayName string `json:"displayName"`
				} `json:"author"`
				Created string          `json:"created"`
				Body    json.RawMessage `json:"body"`
			} `json:"comments"`
		} `json:"comment"`
	}
	raw, _ := json.Marshal(is.Fields)
	if err := json.Unmarshal(raw, &f); err != nil {
		return Details{}, fmt.Errorf("%s: %w", key, err)
	}

	d := Details{Total: f.Comment.Total}
	add := func(k, v string) {
		if v = model.Clean(v, false); v != "" {
			d.Fields = append(d.Fields, [2]string{k, v})
		}
	}
	add("Type", f.IssueType.Name)
	if f.Assignee != nil {
		add("Assignee", f.Assignee.DisplayName)
	}
	if f.Reporter != nil {
		add("Reporter", f.Reporter.DisplayName)
	}
	if t, err := time.Parse(jiraTime, f.Created); err == nil {
		add("Created", t.In(time.Local).Format("2 Jan 2006"))
	}
	add("Labels", strings.Join(f.Labels, ", "))
	if name := sprintName(is.Fields[sprint]); name != "" {
		add("Sprint", name)
	}
	d.Body = model.Clean(jiraText(f.Description), true)
	cs := f.Comment.Comments
	if len(cs) > jiraShownComments {
		cs = cs[len(cs)-jiraShownComments:]
	}
	for _, c := range cs {
		when, _ := time.Parse(jiraTime, c.Created)
		d.Comments = append(d.Comments, Comment{
			Author: model.Clean(c.Author.DisplayName, false),
			When:   when,
			Text:   model.Clean(jiraText(c.Body), true),
		})
	}
	if d.Total < len(d.Comments) {
		d.Total = len(d.Comments)
	}
	return d, nil
}

const jiraTime = "2006-01-02T15:04:05.000-0700"

// sprintName is the active sprint's name, else the last listed one.
func sprintName(raw json.RawMessage) string {
	var sprints []struct{ Name, State string }
	if json.Unmarshal(raw, &sprints) != nil || len(sprints) == 0 {
		return ""
	}
	for _, s := range sprints {
		if s.State == "active" {
			return s.Name
		}
	}
	return sprints[len(sprints)-1].Name
}

// jiraText is rich text as plain text: Data Center's wiki markup as written,
// Cloud's ADF through adfText; "" for none.
func jiraText(raw json.RawMessage) string {
	var wiki string
	if json.Unmarshal(raw, &wiki) == nil {
		return strings.ReplaceAll(wiki, "\r\n", "\n")
	}
	var n adfNode
	if json.Unmarshal(raw, &n) != nil {
		return ""
	}
	return adfText(n)
}

// adfNode is Atlassian Document Format, the rich text of Jira Cloud.
type adfNode struct {
	Type    string         `json:"type"`
	Text    string         `json:"text"`
	Attrs   map[string]any `json:"attrs"`
	Content []adfNode      `json:"content"`
}

// adfText flattens ADF to plain text: paragraphs separated by blank lines,
// "• " bullets, "1. " numbers, mentions and links as their text.
func adfText(n adfNode) string {
	var b strings.Builder
	adfWrite(&b, n, "")
	return strings.TrimSpace(blankLines.ReplaceAllString(b.String(), "\n\n"))
}

var blankLines = regexp.MustCompile(`\n{3,}`)

func adfWrite(b *strings.Builder, n adfNode, indent string) {
	attr := func(k string) string { s, _ := n.Attrs[k].(string); return s }
	children := func() {
		for _, c := range n.Content {
			adfWrite(b, c, indent)
		}
	}
	switch n.Type {
	case "text":
		b.WriteString(n.Text)
	case "hardBreak":
		b.WriteString("\n" + indent)
	case "mention", "emoji", "status", "date":
		b.WriteString(cmp.Or(attr("text"), attr("shortName")))
	case "inlineCard", "blockCard":
		b.WriteString(attr("url"))
	case "mediaSingle", "mediaGroup", "media":
		b.WriteString("[attachment]\n\n")
	case "paragraph", "heading", "codeBlock", "blockquote", "panel":
		children()
		b.WriteString("\n\n" + indent)
	case "bulletList", "orderedList":
		for i, item := range n.Content {
			marker := "• "
			if n.Type == "orderedList" {
				marker = fmt.Sprintf("%d. ", i+1)
			}
			var ib strings.Builder
			adfWrite(&ib, item, indent+"  ")
			b.WriteString(indent + marker + strings.TrimSpace(ib.String()) + "\n")
		}
		b.WriteString("\n")
	case "rule":
		b.WriteString("———\n\n")
	case "tableRow":
		var cells []string
		for _, c := range n.Content {
			var cb strings.Builder
			adfWrite(&cb, c, "")
			cells = append(cells, strings.Join(strings.Fields(cb.String()), " "))
		}
		b.WriteString(strings.Join(cells, " | ") + "\n")
	default: // doc, listItem, table, tableCell, …
		children()
	}
	if n.Type == "table" {
		b.WriteString("\n")
	}
}

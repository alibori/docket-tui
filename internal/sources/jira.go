package sources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/alibori/docket-tui/internal/model"
)

// Jira lists the issues matched by JQL (default: assigned to me, not Done)
// through the Jira Cloud REST API v3, or a Data Center's REST API v2.
type Jira struct {
	BaseURL, Email, Token, JQL string
	DataCenter                 bool // self-hosted: a personal access token and REST API v2

	// Fetch and Details run concurrently (a sync while an issue is open):
	// mu guards the lazily set fields below.
	mu          sync.Mutex
	client      *http.Client
	sprintField string // custom field id holding sprints, "" = none; looked up once
	looked      bool
}

// Fetch returns the full current set; since is ignored so issues that leave
// the JQL (done, reassigned) disappear.
func (j *Jira) Fetch(ctx context.Context, _ time.Time) ([]model.Item, error) {
	return j.search(ctx, j.JQL)
}

// search returns the issues jql matches.
func (j *Jira) search(ctx context.Context, jql string) ([]model.Item, error) {
	sprint, err := j.setup(ctx)
	if err != nil {
		return nil, err
	}

	fields := "summary,status,priority,duedate,updated"
	if sprint != "" {
		fields += "," + sprint
	}
	var items []model.Item
	next, seen := "", 0
	// ponytail: 10 pages × 100 issues cap; a personal "assigned to me" list never gets near it.
	for range 10 {
		q := url.Values{"jql": {jql}, "fields": {fields}, "maxResults": {"100"}}
		path := "/rest/api/3/search/jql?"
		if j.DataCenter { // no search/jql there: the old search, paged by position
			path = "/rest/api/2/search?"
			q.Set("startAt", strconv.Itoa(seen))
		} else if next != "" {
			q.Set("nextPageToken", next)
		}
		var page jiraSearchPage
		if err := j.get(ctx, path+q.Encode(), &page); err != nil {
			return nil, err
		}
		seen += len(page.Issues)
		for _, raw := range page.Issues {
			it, err := j.item(raw, sprint)
			if err != nil { // one odd issue shouldn't hide all the others
				slog.Warn("jira: dropped issue", "err", err)
				continue
			}
			items = append(items, it)
		}
		if j.DataCenter && (seen >= page.Total || len(page.Issues) == 0) ||
			!j.DataCenter && (page.IsLast || page.NextPageToken == "") {
			return items, nil
		}
		next = page.NextPageToken
	}
	return items, nil
}

// setup prepares the client and finds the sprint field, once, and returns
// that field's id ("" = none). Callers use the returned id, never
// j.sprintField, which a later setup may still be writing.
func (j *Jira) setup(ctx context.Context) (string, error) {
	if j.Token == "" {
		return "", errors.New("no API token: press s to add one")
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.client == nil {
		j.client = &http.Client{Timeout: 30 * time.Second}
	}
	if !j.looked {
		f, err := j.findSprintField(ctx)
		if err != nil {
			// Not fatal: issues just lack sprint end dates. Retried next time;
			// a bad token or site fails the request that follows anyway.
			slog.Warn("jira: sprint field", "err", err)
			return "", nil
		}
		j.sprintField, j.looked = f, true
	}
	return j.sprintField, nil
}

// SprintEndNote is added to the status of issues whose due date is the end
// of their sprint.
const SprintEndNote = " · sprint end"

type jiraSearchPage struct {
	Issues        []jiraIssue `json:"issues"`
	NextPageToken string      `json:"nextPageToken"` // Cloud
	IsLast        bool        `json:"isLast"`        // Cloud
	Total         int         `json:"total"`         // Data Center
}

// api is the start of REST paths: v3 on Cloud, v2 on Data Center, which has
// no v3.
func (j *Jira) api() string {
	if j.DataCenter {
		return "/rest/api/2"
	}
	return "/rest/api/3"
}

type jiraIssue struct {
	Key    string          `json:"key"`
	Fields json.RawMessage `json:"fields"` // raw: the sprint field id is site-specific
}

type jiraSprint struct {
	State   string `json:"state"` // "active" | "closed" | "future"
	EndDate string `json:"endDate"`
}

// item maps one issue. Due is the due date, else the end of its active sprint.
func (j *Jira) item(is jiraIssue, sprint string) (model.Item, error) {
	var f struct {
		Summary string `json:"summary"`
		Status  struct {
			Name     string `json:"name"`
			Category struct {
				Key string `json:"key"` // "new" | "indeterminate" | "done"
			} `json:"statusCategory"`
		} `json:"status"`
		Priority *struct {
			Name string `json:"name"`
		} `json:"priority"`
		DueDate string `json:"duedate"` // "2026-12-20"
		Updated string `json:"updated"` // "2026-12-16T10:15:30.000+0100"
	}
	if err := json.Unmarshal(is.Fields, &f); err != nil {
		return model.Item{}, fmt.Errorf("%s: %w", is.Key, err)
	}

	it := model.Item{
		ID:     is.Key,
		Kind:   model.KindIssue,
		Title:  is.Key + " " + f.Summary,
		Status: f.Status.Name,
		URL:    strings.TrimRight(j.BaseURL, "/") + "/browse/" + is.Key,
	}
	if f.Priority != nil {
		it.Priority = jiraPriority(f.Priority.Name)
	}
	switch f.Status.Category.Key {
	case "new":
		it.Stage = model.StageTodo
	case "indeterminate":
		it.Stage = model.StageDoing
	case "done":
		it.Stage = model.StageDone
	}
	if t, err := time.Parse(jiraTime, f.Updated); err == nil {
		it.UpdatedAt = t
	}
	if d, err := time.ParseInLocation("2006-01-02", f.DueDate, time.Local); err == nil {
		it.Due = &d
	} else if end, ok := activeSprintEnd(is.Fields, sprint); ok {
		it.Due = &end
		it.Status += SprintEndNote
	}
	return it, nil
}

func activeSprintEnd(fields json.RawMessage, sprint string) (time.Time, bool) {
	if sprint == "" {
		return time.Time{}, false
	}
	var all map[string]json.RawMessage
	var sprints []jiraSprint
	if json.Unmarshal(fields, &all) != nil || json.Unmarshal(all[sprint], &sprints) != nil {
		return time.Time{}, false
	}
	for _, s := range sprints {
		if s.State != "active" {
			continue
		}
		if t, err := time.Parse(time.RFC3339, s.EndDate); err == nil {
			return t.In(time.Local), true
		}
	}
	return time.Time{}, false
}

// jiraPriority maps the default Jira priority names (and the old
// Blocker/Critical/Major/Minor/Trivial scheme) to 5..1; others to 0.
func jiraPriority(name string) int {
	switch strings.ToLower(name) {
	case "highest", "blocker", "critical":
		return 5
	case "high", "major":
		return 4
	case "medium":
		return 3
	case "low", "minor":
		return 2
	case "lowest", "trivial":
		return 1
	}
	return 0
}

// findSprintField returns the id of the Jira Software sprint field, or ""
// on sites without one.
func (j *Jira) findSprintField(ctx context.Context) (string, error) {
	var fields []struct {
		ID     string `json:"id"`
		Schema struct {
			Custom string `json:"custom"`
		} `json:"schema"`
	}
	if err := j.get(ctx, j.api()+"/field", &fields); err != nil {
		return "", err
	}
	for _, f := range fields {
		if f.Schema.Custom == "com.pyxis.greenhopper.jira:gh-sprint" {
			return f.ID, nil
		}
	}
	return "", nil
}

func (j *Jira) get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(j.BaseURL, "/")+path, nil)
	if err != nil {
		return err
	}
	if j.DataCenter {
		req.Header.Set("Authorization", "Bearer "+j.Token) // a personal access token
	} else {
		req.SetBasicAuth(j.Email, j.Token)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := j.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusUnauthorized && j.DataCenter {
		return errors.New("401 unauthorized: check the Jira personal access token (press s)")
	}
	if resp.StatusCode != http.StatusOK {
		return jiraError(resp.StatusCode, body)
	}
	return json.Unmarshal(body, out)
}

// jiraError turns an error response into a short message for the status bar.
func jiraError(code int, body []byte) error {
	switch code {
	case http.StatusUnauthorized:
		return errors.New("401 unauthorized: check Jira email and API token (press s)")
	case http.StatusForbidden:
		return errors.New("403 forbidden: the API token lacks access")
	}
	var e struct {
		ErrorMessages []string          `json:"errorMessages"`
		Errors        map[string]string `json:"errors"`
	}
	msgs := []string{}
	if json.Unmarshal(body, &e) == nil {
		msgs = append(msgs, e.ErrorMessages...)
		for k, v := range e.Errors {
			msgs = append(msgs, k+": "+v)
		}
	}
	if len(msgs) == 0 {
		return fmt.Errorf("HTTP %d", code)
	}
	return fmt.Errorf("HTTP %d: %s", code, strings.Join(msgs, "; "))
}

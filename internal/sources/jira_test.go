package sources

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fakeJira(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "me@acme.com" || p != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var name string
		switch r.URL.Path {
		case "/rest/api/3/field":
			name = "field"
		case "/rest/api/3/issue/PROJ-1":
			if f := r.URL.Query().Get("fields"); !strings.Contains(f, "description") || !strings.Contains(f, "customfield_10021") {
				t.Errorf("issue fields = %q", f)
			}
			name = "issue_PROJ-1"
		case "/rest/api/3/search/jql":
			q := r.URL.Query()
			if q.Get("jql") == "bad jql" {
				w.WriteHeader(http.StatusBadRequest)
				w.Write([]byte(`{"errorMessages":["Error in the JQL Query: Expecting operator."],"errors":{}}`))
				return
			}
			if !strings.Contains(q.Get("fields"), "customfield_10021") || q.Get("jql") != "assignee = currentUser()" {
				t.Errorf("search query = %v", q)
			}
			switch q.Get("nextPageToken") {
			case "":
				name = "search_jql_page1"
			case "tok-2":
				name = "search_jql_page2"
			default:
				t.Errorf("unexpected token %q", q.Get("nextPageToken"))
			}
		}
		b, err := os.ReadFile(filepath.Join("testdata", "jira", name+".json"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(b)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestJiraFetch(t *testing.T) {
	srv := fakeJira(t)
	j := &Jira{BaseURL: srv.URL + "/", Email: "me@acme.com", Token: "secret", JQL: "assignee = currentUser()"}
	items, err := j.Fetch(context.Background(), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 4 {
		t.Fatalf("got %d items: %+v", len(items), items)
	}
	day := func(i int) string {
		if items[i].Due == nil {
			return "-"
		}
		return items[i].Due.In(time.Local).Format("2006-01-02")
	}
	want := []struct {
		id, title, status, due string
		prio                   int
	}{
		{"PROJ-1", "PROJ-1 Fix login redirect loop", "In Progress", "2026-12-20", 4}, // due date wins over sprint
		{"PROJ-2", "PROJ-2 Export invoices as CSV", "To Do · sprint end", time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC).In(time.Local).Format("2006-01-02"), 3},
		{"PROJ-3", "PROJ-3 Upgrade the framework", "Backlog", "-", 0},                      // no priority, no sprint
		{"OPS-9", "OPS-9 Rotate staging certificates", "Selected for Development", "-", 0}, // custom priority, future sprint only
	}
	for i, w := range want {
		it := items[i]
		if it.ID != w.id || it.Title != w.title || it.Status != w.status || day(i) != w.due || it.Priority != w.prio {
			t.Errorf("item %d = {%s %q %q due=%s p%d}, want {%s %q %q due=%s p%d}",
				i, it.ID, it.Title, it.Status, day(i), it.Priority, w.id, w.title, w.status, w.due, w.prio)
		}
		if it.Kind != "issue" || it.Inferred {
			t.Errorf("%s: kind/inferred = %s/%v", it.ID, it.Kind, it.Inferred)
		}
	}
	if items[0].Stage != "doing" || items[1].Stage != "todo" || items[2].Stage != "" {
		t.Errorf("stages = %q %q %q", items[0].Stage, items[1].Stage, items[2].Stage)
	}
	if items[0].URL != srv.URL+"/browse/PROJ-1" {
		t.Errorf("URL = %s", items[0].URL)
	}
	if want := time.Date(2026, 12, 16, 9, 15, 30, 0, time.UTC); !items[0].UpdatedAt.Equal(want) {
		t.Errorf("UpdatedAt = %s, want %s", items[0].UpdatedAt, want)
	}
	if d := items[0].Due; d.Hour() != 0 || d.Location() != time.Local {
		t.Errorf("due date must be local midnight, got %s", d)
	}
}

func TestJiraErrors(t *testing.T) {
	srv := fakeJira(t)
	cases := map[string]struct {
		j    *Jira
		want string
	}{
		"no token":  {&Jira{BaseURL: srv.URL, Email: "me@acme.com", JQL: "x"}, "no API token"},
		"bad token": {&Jira{BaseURL: srv.URL, Email: "me@acme.com", Token: "wrong", JQL: "x"}, "401"},
		"bad jql":   {&Jira{BaseURL: srv.URL, Email: "me@acme.com", Token: "secret", JQL: "bad jql"}, "HTTP 400: Error in the JQL Query"},
	}
	for name, c := range cases {
		_, err := c.j.Fetch(context.Background(), time.Time{})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", name, err, c.want)
		}
	}
}

func TestJiraDetails(t *testing.T) {
	srv := fakeJira(t)
	j := &Jira{BaseURL: srv.URL, Email: "me@acme.com", Token: "secret", JQL: "assignee = currentUser()"}
	d, err := j.Details(context.Background(), "PROJ-1")
	if err != nil {
		t.Fatal(err)
	}
	wantFields := [][2]string{{"Type", "Bug"}, {"Assignee", "Alex B."}, {"Reporter", "Carol Vidal"},
		{"Created", "10 Dec 2026"}, {"Labels", "safari, auth"}, {"Sprint", "Sprint 12"}}
	if fmt.Sprint(d.Fields) != fmt.Sprint(wantFields) {
		t.Errorf("fields = %v", d.Fields)
	}
	wantBody := "Login loops on Safari 18 after @Iván's change.[2J\n\nSteps\n\n1. Open the app\n2. Log in\n\n• See https://example.com/log\n\n[attachment]"
	if d.Body != wantBody {
		t.Errorf("body =\n%q\nwant\n%q", d.Body, wantBody)
	}
	if d.Total != 5 || len(d.Comments) != 3 || d.Comments[0].Author != "Carol Vidal" ||
		d.Comments[1].Text != "Can you check\nthe cookie flags?" || d.Comments[2].Text != "Blocking the release." {
		t.Errorf("comments = %d %+v", d.Total, d.Comments)
	}
	if _, err := j.Details(context.Background(), "x/y#1"); err == nil {
		t.Error("non-Jira id accepted")
	}
}

// A sync and an opened issue run at once on one source: run with -race.
func TestJiraConcurrentFetchAndDetails(t *testing.T) {
	srv := fakeJira(t)
	j := &Jira{BaseURL: srv.URL, Email: "me@acme.com", Token: "secret", JQL: "assignee = currentUser()"}
	done := make(chan error)
	go func() { _, err := j.Fetch(context.Background(), time.Time{}); done <- err }()
	go func() { _, err := j.Details(context.Background(), "PROJ-1"); done <- err }()
	for range 2 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}

// fakeJiraDC is a Jira Data Center: a personal access token as a bearer
// token, REST API v2, pages by startAt, wiki text instead of ADF.
func fakeJiraDC(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer pat-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var path string
		switch r.URL.Path {
		case "/rest/api/2/field":
			path = filepath.Join("testdata", "jira", "field.json") // same shape as Cloud's
		case "/rest/api/2/issue/PROJ-1":
			path = filepath.Join("testdata", "jira-dc", "issue_PROJ-1.json")
		case "/rest/api/2/search":
			q := r.URL.Query()
			if q.Get("jql") != "assignee = currentUser()" || !strings.Contains(q.Get("fields"), "customfield_10021") {
				t.Errorf("search query = %v", q)
			}
			path = filepath.Join("testdata", "jira-dc", "search_"+cmp.Or(q.Get("startAt"), "0")+".json")
		}
		b, err := os.ReadFile(path)
		if path == "" || err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(b)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestJiraDataCenter(t *testing.T) {
	srv := fakeJiraDC(t)
	j := &Jira{BaseURL: srv.URL, Token: "pat-secret", JQL: "assignee = currentUser()", DataCenter: true}
	items, err := j.Fetch(context.Background(), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, it := range items {
		got = append(got, it.Title+" · "+it.Status)
	}
	want := []string{"PROJ-1 Fix login redirect loop · In Progress", "PROJ-2 Export invoices as CSV · To Do", "PROJ-3 Upgrade the framework · Backlog"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("items = %q, want %q", got, want)
	}
	if len(items) == 3 && (items[0].Priority != 4 || items[0].Due == nil || items[0].URL != srv.URL+"/browse/PROJ-1") {
		t.Errorf("PROJ-1 = %+v", items[0])
	}

	d, err := j.Details(context.Background(), "PROJ-1")
	if err != nil {
		t.Fatal(err)
	}
	if want := "Login loops on *Safari 18*.\n\n# Open the app\n# Log in"; d.Body != want {
		t.Errorf("body = %q, want %q", d.Body, want)
	}
	if len(d.Comments) != 1 || d.Comments[0].Text != "Can you check {{SameSite}}?" || d.Comments[0].Author != "Carol Vidal" {
		t.Errorf("comments = %+v", d.Comments)
	}

	j.Token = "wrong"
	if _, err := j.Fetch(context.Background(), time.Time{}); err == nil || !strings.Contains(err.Error(), "personal access token") {
		t.Errorf("bad token: err = %v, want it to name the personal access token", err)
	}
}

// Jira Cloud needs the email the token belongs to; Data Center doesn't.
func TestJiraEmailOnlyForCloud(t *testing.T) {
	base := Settings{"base_url": "https://jira.acme.com", "api_token": "t", "jql": DefaultJQL}
	if _, err := jiraType.New(base); err == nil || !strings.Contains(err.Error(), "email") {
		t.Errorf("Cloud without email: err = %v", err)
	}
	dc := maps.Clone(base)
	dc["data_center"] = true
	src, err := jiraType.New(dc)
	if err != nil {
		t.Fatal(err)
	}
	if j, ok := src.(*Jira); !ok || !j.DataCenter {
		t.Errorf("source = %+v, want a Data Center Jira", src)
	}
}

package sources

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	stdsync "sync"
	"testing"
	"time"
)

// My merged pull requests, and those I reviewed since then: not the ones
// reviewed by me earlier, by others, or in a review I haven't sent.
func TestGitHubRecap(t *testing.T) {
	var mu stdsync.Mutex
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.ReplaceAll(strings.Trim(r.URL.Path, "/"), "/", "_")
		if r.URL.Path == "/search/issues" {
			q := r.URL.Query().Get("q")
			mu.Lock()
			queries = append(queries, q)
			mu.Unlock()
			name = "recap_merged"
			if strings.Contains(q, "reviewed-by:@me") {
				name = "recap_reviewed"
			}
		}
		b, err := os.ReadFile(filepath.Join("testdata", "github", name+".json"))
		if err != nil {
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(b)
	}))
	defer srv.Close()
	g := GitHub{Orgs: []string{"acme"}, BaseURL: srv.URL, Token: func(context.Context) (string, error) { return "t", nil }}

	// Midnight in Madrid is the evening before in UTC.
	since := time.Date(2026, 12, 25, 0, 0, 0, 0, time.FixedZone("CET", 3600))
	got, err := g.Recap(context.Background(), since)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Merged acme/web#85 Faster login", "Reviewed acme/api#409 Retry failed jobs"}
	if !slices.Equal(got, want) {
		t.Errorf("recap = %q, want %q", got, want)
	}
	slices.Sort(queries)
	wantQ := []string{
		"is:pr archived:false author:@me merged:>=2026-12-24T23:00:00Z org:acme",
		"is:pr archived:false reviewed-by:@me -author:@me updated:>=2026-12-24T23:00:00Z org:acme",
	}
	if !slices.Equal(queries, wantQ) {
		t.Errorf("queries = %q, want %q", queries, wantQ)
	}
}

// Issues assigned to me that became done. The time is relative, since Jira
// reads dates in the time zone of the user's profile.
func TestJiraRecap(t *testing.T) {
	for _, c := range []struct {
		dc         bool
		path, want string
	}{
		{false, "/rest/api/3/search/jql", `^assignee = currentUser\(\) AND statusCategory = Done AND statusCategoryChangedDate >= "-(\d+)m"$`},
		{true, "/rest/api/2/search", `^assignee = currentUser\(\) AND statusCategory = Done AND resolved >= "-(\d+)m"$`},
	} {
		var jql string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != c.path {
				fmt.Fprint(w, "[]") // the fields
				return
			}
			jql = r.URL.Query().Get("jql")
			fmt.Fprint(w, `{"isLast":true,"total":1,"issues":[{"key":"PROJ-7","fields":{"summary":"Cookie banner copy"}}]}`)
		}))
		j := &Jira{BaseURL: srv.URL, Email: "me@acme.com", Token: "secret", JQL: "project = X", DataCenter: c.dc}
		got, err := j.Recap(context.Background(), time.Now().Add(-90*time.Minute))
		srv.Close()
		if err != nil || !slices.Equal(got, []string{"PROJ-7 Cookie banner copy"}) {
			t.Errorf("data center %v: %q, %v", c.dc, got, err)
		}
		if m := regexp.MustCompile(c.want).FindStringSubmatch(jql); m == nil || m[1] != "91" { // rounded up
			t.Errorf("data center %v: jql = %q", c.dc, jql)
		}
	}
}

package sources

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	stdsync "sync"
	"testing"
	"time"

	"github.com/alibori/docket-tui/internal/model"
)

// fakeGitHub serves testdata/github/<path with / replaced by _>.json and
// records the search queries it receives.
func fakeGitHub(t *testing.T) (*httptest.Server, *[]string) {
	t.Helper()
	var mu stdsync.Mutex
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); !strings.HasSuffix(got, "test-token") {
			t.Errorf("Authorization = %q", got)
		}
		name := strings.ReplaceAll(strings.Trim(r.URL.Path, "/"), "/", "_")
		if r.URL.Path == "/search/issues" {
			mu.Lock()
			queries = append(queries, r.URL.RawQuery)
			mu.Unlock()
			name += "_mine"
			switch q := r.URL.Query().Get("q"); {
			case strings.Contains(q, "review-requested:@me"): // mine or, with it, my teams'
				name = "search_issues_review"
			case strings.Contains(q, "assignee:@me"):
				name = "search_issues_assigned"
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
	t.Cleanup(srv.Close)
	return srv, &queries
}

func TestGitHubFetch(t *testing.T) {
	srv, queries := fakeGitHub(t)
	g := GitHub{
		Orgs:    []string{"acme", "other"},
		Token:   func(context.Context) (string, error) { return "test-token", nil },
		BaseURL: srv.URL,
		Issues:  true,
	}
	items, err := g.Fetch(context.Background(), time.Time{})
	if err != nil {
		t.Fatal(err)
	}

	byID := map[string]model.Item{}
	for _, it := range items {
		byID[it.ID] = it
	}
	want := []struct {
		id, kind, status string
		prio             int
	}{
		{"acme/api#412", model.KindReview, "review requested", 3},
		{"acme/web#88", model.KindChange, "CI ✓ · approved", 2},
		{"acme/app#301", model.KindChange, "CI ✗ · changes requested", 3},
		{"acme/app#302", model.KindChange, "draft · CI … · review pending", 1},
		{"acme/app#303", model.KindChange, "state unknown", 1},
	}
	if len(items) != len(want)+1 { // and the assigned issue, checked below
		t.Errorf("got %d items, want %d: %+v", len(items), len(want)+1, items)
	}
	for _, w := range want {
		it, ok := byID[w.id]
		if !ok {
			t.Errorf("missing %s", w.id)
			continue
		}
		if it.Kind != w.kind || it.Status != w.status || it.Priority != w.prio {
			t.Errorf("%s: kind=%q status=%q prio=%d, want %q %q %d", w.id, it.Kind, it.Status, it.Priority, w.kind, w.status, w.prio)
		}
		wantStage := model.StageDoing
		if w.kind == model.KindReview {
			wantStage = model.StageTodo
		}
		if it.Stage != wantStage {
			t.Errorf("%s: stage %q, want %q", w.id, it.Stage, wantStage)
		}
		if it.Due != nil || it.Inferred {
			t.Errorf("%s: bad source/due/inferred: %+v", w.id, it)
		}
	}
	rl := byID["acme/api#412"]
	if rl.Title != "acme/api#412 Add rate limiting middleware" || rl.URL != "https://github.com/acme/api/pull/412" ||
		!rl.UpdatedAt.Equal(time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("mapping: %+v", rl)
	}

	// An issue assigned to me: the Issues tab, due when its milestone is.
	is := byID["acme/app#7"]
	if is.Kind != model.KindIssue || is.Stage != model.StageTodo || is.Status != "" || is.Priority != 0 ||
		is.Title != "acme/app#7 Login fails on Safari" || is.URL != "https://github.com/acme/app/issues/7" ||
		is.Ref != "acme/app/issues/7" || is.Due == nil || !is.Due.Equal(time.Date(2026, 12, 31, 8, 0, 0, 0, time.UTC)) {
		t.Errorf("issue: %+v", is)
	}

	if len(*queries) != 3 {
		t.Fatalf("queries = %v", *queries)
	}
	issueQueries := 0
	for _, q := range *queries {
		if !strings.Contains(q, "advanced_search=true") || !strings.Contains(q, "%28org%3Aacme+OR+org%3Aother%29") {
			t.Errorf("query = %s", q)
		}
		switch {
		case strings.Contains(q, "is%3Aissue+is%3Aopen+archived%3Afalse+assignee%3A%40me"):
			issueQueries++
		case !strings.Contains(q, "is%3Apr+is%3Aopen+archived%3Afalse"):
			t.Errorf("query = %s", q)
		}
	}
	if issueQueries != 1 {
		t.Errorf("%d searches for assigned issues, want 1: %v", issueQueries, *queries)
	}

	// Switched off, issues aren't searched.
	*queries = nil
	g.Issues = false
	items, err = g.Fetch(context.Background(), time.Time{})
	if err != nil || len(items) != len(want) || len(*queries) != 2 {
		t.Errorf("without issues: %d items, queries %v, err %v", len(items), *queries, err)
	}
}

// Reviews asked of my teams are searched only if the setting is on. My own
// pull requests are left out then: CODEOWNERS can ask my team to review
// them, and one id can't be both a review and a change.
func TestGitHubTeamReviews(t *testing.T) {
	for on, want := range map[bool]string{
		false: "is:pr is:open archived:false user-review-requested:@me",
		true:  "is:pr is:open archived:false review-requested:@me -author:@me",
	} {
		srv, queries := fakeGitHub(t)
		s := Settings{"token": "test-token", "issues": false}
		if on {
			s["team_reviews"] = true
		}
		src, err := githubType.New(githubType.WithDefaults(s))
		if err != nil {
			t.Fatal(err)
		}
		g := src.(GitHub)
		g.BaseURL = srv.URL
		items, err := g.Fetch(context.Background(), time.Time{})
		if err != nil || len(items) == 0 || items[0].Kind != model.KindReview {
			t.Errorf("%v: items %+v, err %v", on, items, err)
		}
		q, _ := url.ParseQuery((*queries)[0])
		if q.Get("q") != want {
			t.Errorf("%v: searched %q, want %q", on, q.Get("q"), want)
		}
	}
}

// An issue's details: its description, labels and milestone, and comments.
func TestGitHubIssueDetails(t *testing.T) {
	srv, _ := fakeGitHub(t)
	g := GitHub{Token: func(context.Context) (string, error) { return "test-token", nil }, BaseURL: srv.URL}
	d, err := g.Details(context.Background(), "acme/app/issues/7")
	if err != nil {
		t.Fatal(err)
	}
	if want := "Steps:\n\n1. Open the login page"; d.Body != want {
		t.Errorf("body = %q, want %q", d.Body, want)
	}
	if got, want := fmt.Sprint(d.Fields), "[[Author dan] [Labels bug, web] [Milestone 1.2]]"; got != want {
		t.Errorf("fields = %s, want %s", got, want)
	}
	if len(d.Comments) != 1 || d.Comments[0].Author != "eve" || d.Comments[0].Text != "Also on iOS." || d.Total != 1 {
		t.Errorf("comments = %+v, total %d", d.Comments, d.Total)
	}
	for _, id := range []string{"acme/app/issues/x", "acme/../issues/7", "acme/app/issues/7/../1"} {
		if _, err := g.Details(context.Background(), id); err == nil {
			t.Errorf("%q: no error, want it refused", id)
		}
	}
}

// The full view has what is failing first, then the description; comments
// from the three places GitHub keeps them, oldest first.
func TestGitHubDetails(t *testing.T) {
	srv, _ := fakeGitHub(t)
	g := GitHub{Token: func(context.Context) (string, error) { return "test-token", nil }, BaseURL: srv.URL}
	src, ok := DetailerOf(g)
	if !ok {
		t.Fatal("GitHub has no details")
	}
	d, err := src.Details(context.Background(), "acme/app#301")
	if err != nil {
		t.Fatal(err)
	}
	if want := "Checks failing: test, ci/legacy\n\nSyncs while offline.\n\n- queue [2Jwrites"; d.Body != want {
		t.Errorf("body = %q, want %q", d.Body, want)
	}
	if got, want := fmt.Sprint(d.Fields), "[[Author ana] [Branch offline-sync → main] [Changes +120 −14 in 6 files]]"; got != want {
		t.Errorf("fields = %s, want %s", got, want)
	}
	var got []string
	for _, c := range d.Comments {
		got = append(got, c.When.UTC().Format("2 15h ")+c.Author+": "+c.Text)
	}
	want := []string{"15 08h bob: sync/old.go (outdated)\nStill used?", "15 11h eve: sync/queue.go:42\nThis can block.",
		"15 12h eve: Requested changes\nNeeds a retry.", "16 08h ana: Will fix."}
	if !slices.Equal(got, want) || d.Total != len(want) {
		t.Errorf("comments (%d) = %q, want %q", d.Total, got, want)
	}

	for _, id := range []string{"", "acme/app", "acme/..#1", "acme/app/x#1", "../app#1", "acme/app#1?x=1"} {
		if _, err := src.Details(context.Background(), id); err == nil || !strings.Contains(err.Error(), "not a pull request") {
			t.Errorf("%q: err = %v, want it refused", id, err)
		}
	}
	if _, err := src.Details(context.Background(), "acme/app#999"); err == nil {
		t.Error("a pull request that isn't there gave no error")
	}
}

func TestGitHubNoToken(t *testing.T) {
	g := GitHub{Token: func(context.Context) (string, error) { return "", os.ErrNotExist }}
	if _, err := g.Fetch(context.Background(), time.Time{}); err == nil {
		t.Fatal("want error without token")
	}
}

// With an Enterprise API URL, gh is asked for that host's token.
func TestGitHubTokenHost(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "gh"), []byte("#!/bin/sh\necho \"tok $*\"\n"), 0o755)
	t.Setenv("PATH", dir)
	for api, want := range map[string]string{
		"":                                   "tok auth token",
		"https://github.example.com/api/v3/": "tok auth token --hostname github.example.com",
	} {
		if got, err := githubToken(context.Background(), api); err != nil || got != want {
			t.Errorf("%q: %q, %v; want %q", api, got, err, want)
		}
	}
}

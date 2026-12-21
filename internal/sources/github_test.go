package sources

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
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
			if strings.Contains(r.URL.Query().Get("q"), "user-review-requested:@me") {
				name = "search_issues_review"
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
	if len(items) != len(want) {
		t.Errorf("got %d items, want %d: %+v", len(items), len(want), items)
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

	if len(*queries) != 2 {
		t.Fatalf("queries = %v", *queries)
	}
	for _, q := range *queries {
		if !strings.Contains(q, "advanced_search=true") || !strings.Contains(q, "%28org%3Aacme+OR+org%3Aother%29") ||
			!strings.Contains(q, "is%3Apr+is%3Aopen+archived%3Afalse") {
			t.Errorf("query = %s", q)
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

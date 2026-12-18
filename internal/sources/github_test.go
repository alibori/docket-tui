package sources

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	stdsync "sync"
	"testing"
	"time"

	"docket/internal/model"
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
		{"gh:acme/api#412", model.KindPRReview, "review requested", 3},
		{"gh:acme/web#88", model.KindPRMine, "CI ✓ · approved", 2},
		{"gh:acme/app#301", model.KindPRMine, "CI ✗ · changes requested", 3},
		{"gh:acme/app#302", model.KindPRMine, "draft · CI … · review pending", 1},
		{"gh:acme/app#303", model.KindPRMine, "state unknown", 1},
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
		if w.kind == model.KindPRReview {
			wantStage = model.StageTodo
		}
		if it.Stage != wantStage {
			t.Errorf("%s: stage %q, want %q", w.id, it.Stage, wantStage)
		}
		if it.Source != model.SourceGitHub || it.Due != nil || it.Inferred {
			t.Errorf("%s: bad source/due/inferred: %+v", w.id, it)
		}
	}
	rl := byID["gh:acme/api#412"]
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

func TestGitHubNoToken(t *testing.T) {
	g := GitHub{Token: func(context.Context) (string, error) { return "", os.ErrNotExist }}
	if _, err := g.Fetch(context.Background(), time.Time{}); err == nil {
		t.Fatal("want error without token")
	}
}

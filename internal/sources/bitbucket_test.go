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
	"testing"
	"time"

	"github.com/alibori/docket-tui/internal/model"
)

// fakeBitbucket serves testdata/bitbucket/<path with / replaced by _>.json.
func fakeBitbucket(t *testing.T) Bitbucket {
	t.Helper()
	const me = "{11111111-aaaa-4bbb-8ccc-000000000001}"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "me@acme.com" || p != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		q := r.URL.Query()
		switch {
		case r.URL.Path == "/repositories/acme":
			if q.Get("role") != "member" || q.Get("sort") != "-updated_on" {
				t.Errorf("repositories query = %v", q)
			}
		case strings.HasPrefix(r.URL.Path, "/repositories/") && strings.HasSuffix(r.URL.Path, "/pullrequests"):
			if want := `state="OPEN" AND reviewers.uuid="` + me + `"`; q.Get("q") != want || !strings.Contains(q.Get("fields"), "+values.participants") {
				t.Errorf("review query = %v", q)
			}
		case strings.HasSuffix(r.URL.Path, "/comments"):
			if q.Get("sort") != "-created_on" {
				t.Errorf("comments query = %v", q)
			}
		}
		name := strings.NewReplacer("/", "_", "{", "", "}", "").Replace(strings.Trim(r.URL.Path, "/"))
		b, err := os.ReadFile(filepath.Join("testdata", "bitbucket", name+".json"))
		if err != nil {
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"type": "error", "error": {"message": "You may not have access to this repository."}}`))
			return
		}
		w.Write(b)
	}))
	t.Cleanup(srv.Close)
	return Bitbucket{BaseURL: srv.URL, Email: "me@acme.com", Token: "secret", Workspace: "acme"}
}

func TestBitbucketFetch(t *testing.T) {
	b := fakeBitbucket(t)
	list := func() []string {
		t.Helper()
		items, err := b.Fetch(context.Background(), time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, it := range items {
			got = append(got, fmt.Sprintf("%s %s p%d %s: %s", it.ID, it.Kind, it.Priority, it.Stage, it.Status))
		}
		return got
	}
	want := []string{ // not #8, which I approved
		"acme/web#7 review p3 todo: review requested",
		"acme/api#1 change p3 doing: CI ✗ · changes requested",
		"acme/api#2 change p2 doing: CI ✓ · approved",
		"acme/api#3 change p1 doing: draft · CI … · review pending",
		"acme/api#4 change p1 doing: state unknown", // its builds can't be read
		"acme/old#5 change p1 doing: no reviewers",
	}
	if got := list(); !slices.Equal(got, want) {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	b.Repos = []string{"api"} // yours too are only from there
	if got := list(); !slices.Equal(got, want[1:5]) {
		t.Errorf("only api:\n%s", strings.Join(got, "\n"))
	}

	b.Repos = []string{"web"}
	items, _ := b.Fetch(context.Background(), time.Time{})
	if len(items) != 1 || items[0].Title != "acme/web#7 Dark mode" || items[0].URL != "https://bitbucket.org/acme/web/pull-requests/7" ||
		!items[0].UpdatedAt.Equal(time.Date(2026, 12, 16, 10, 0, 0, 123456000, time.UTC)) || items[0].Kind != model.KindReview {
		t.Errorf("mapping: %+v", items)
	}

	b.Repos = []string{"web", "nope"} // half a list would drop items: an error instead
	if _, err := b.Fetch(context.Background(), time.Time{}); err == nil || !strings.Contains(err.Error(), "acme/nope") || !strings.Contains(err.Error(), "may not have access") {
		t.Errorf("unknown repo: %v", err)
	}
	b.Token = "wrong"
	if _, err := b.Fetch(context.Background(), time.Time{}); err == nil || !strings.Contains(err.Error(), "email and API token") {
		t.Errorf("wrong token: %v", err)
	}
}

func TestBitbucketDetails(t *testing.T) {
	src, ok := DetailerOf(fakeBitbucket(t))
	if !ok {
		t.Fatal("Bitbucket has no details")
	}
	d, err := src.Details(context.Background(), "acme/api#1")
	if err != nil {
		t.Fatal(err)
	}
	if want := "Checks failing: Unit tests, lint\n\nStops the [2Jloop.\n\n- retries"; d.Body != want {
		t.Errorf("body = %q, want %q", d.Body, want)
	}
	if got, want := fmt.Sprint(d.Fields), "[[Author Ana] [Branch fix-login → main] [Reviews Bob approved, Eve requested changes, Kim not yet]]"; got != want {
		t.Errorf("fields = %s, want %s", got, want)
	}
	var got []string
	for _, c := range d.Comments {
		got = append(got, c.When.UTC().Format("2 15h ")+c.Author+": "+c.Text)
	}
	want := []string{"14 09h Unknown: auth/old.go:3\nWhy remove it?", "15 09h Eve: auth/login.go:42 (resolved)\nThis can loop.", "16 09h Ana: Will fix."}
	if !slices.Equal(got, want) || d.Total != 25 {
		t.Errorf("comments (%d) = %q, want %q", d.Total, got, want)
	}
	for _, id := range []string{"", "acme/..#1", "acme/api", "acme/api#1/x"} {
		if _, err := src.Details(context.Background(), id); err == nil || !strings.Contains(err.Error(), "not a pull request") {
			t.Errorf("%q: %v, want it refused", id, err)
		}
	}
}

// Bitbucket answers some wrong credentials with a 503 page: the error says so.
func TestBitbucketErrors(t *testing.T) {
	for code, want := range map[int]string{401: "email and API token", 403: "scopes", 429: "Refresh", 503: "API token"} {
		if err := bitbucketError(code, []byte("<html>")); !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "<") {
			t.Errorf("%d: %v", code, err)
		}
	}
}

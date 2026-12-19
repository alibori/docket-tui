package sources

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alibori/docket-tui/internal/model"
)

// example builds a command source on examples/<name>, with fake (a shell
// script) standing in for the program it fetches with. $LOG is a file the
// fake can write to; its path is returned.
func example(t *testing.T, name, tool, fake string, set map[string]string) (Command, string) {
	t.Helper()
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("the examples need jq")
	}
	script, err := filepath.Abs("../../examples/" + name)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, tool), []byte("#!/bin/sh\n"+fake), 0o755); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "log")
	t.Setenv("LOG", log)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	s := Settings{}
	for k, mode := range set {
		s[k] = script + " " + mode
	}
	src, err := commandType.New(commandType.WithDefaults(s), Env{})
	if err != nil {
		t.Fatal(err)
	}
	return src.(Command), log
}

const fakeGlab = `
for last; do :; done
mr='"project_id":7,"references":{"full":"acme/web!1"},"web_url":"https://gitlab.com/acme/web/-/merge_requests/1","updated_at":"2026-12-17T08:00:00.000Z"'
case "$last" in
user) echo '{"username":"ana"}' ;;
merge_requests*reviewer_username=ana*) echo "[{\"iid\":1,\"title\":\"Add cache\",\"draft\":false,$mr}]" ;;
merge_requests*created_by_me*) echo "[{\"iid\":2,\"title\":\"Fix\",\"draft\":false,\"detailed_merge_status\":\"ci_must_pass\",$mr},
  {\"iid\":3,\"title\":\"WIP\",\"draft\":true,\"detailed_merge_status\":\"draft_status\",$mr},
  {\"iid\":4,\"title\":\"Odd\",\"draft\":false,\"detailed_merge_status\":\"unchecked\",$mr}]" ;;
issues*) echo '[{"project_id":7,"iid":9,"title":"Broken login","references":{"full":"acme/web#9"},"due_date":"2026-12-20","web_url":"https://gitlab.com/x","updated_at":"2026-12-17T08:00:00.000Z"}]' ;;
todos?state*) echo '[{"id":102,"action_name":"directly_addressed","body":"@ana can you check?","author":{"name":"Bo"},"target":{"title":"Broken login"},"target_url":"https://gitlab.com/x","created_at":"2026-12-17T08:00:00.000Z"}]' ;;
todos/102/mark_as_done) echo "$*" >"$LOG" ;;
projects/7/merge_requests/1) echo '{"description":null,"author":{"name":"Bo"},"assignees":[],"reviewers":[{"name":"Ana"}],"head_pipeline":{"status":"success"},"labels":["bug","web"],"milestone":null,"user_notes_count":2}' ;;
projects/7/merge_requests/1/notes*) echo '[{"system":false,"author":{"name":"Ana"},"created_at":"2026-12-17T09:00:00.000Z","body":"Second"},
  {"system":true,"author":{"name":"Bo"},"created_at":"2026-12-17T08:30:00.000Z","body":"added 1 commit"},
  {"system":false,"author":{"name":"Bo"},"created_at":"2026-12-17T08:00:00.000Z","body":"First"}]' ;;
*) echo "glab: 404 Not Found ($last)" >&2; exit 1 ;;
esac
`

func TestGitLabExample(t *testing.T) {
	ctx := context.Background()
	code, _ := example(t, "gitlab", "glab", fakeGlab, map[string]string{"command": "code", "details_command": "details"})
	items, err := code.Fetch(ctx, time.Time{})
	if err != nil || len(items) != 4 {
		t.Fatalf("code: %+v, %v", items, err)
	}
	for i, want := range []struct {
		kind, status string
		prio         int
	}{
		{model.KindReview, "review requested", 3},
		{model.KindChange, StatusCIFailing, 3},
		{model.KindChange, StatusDraft, 1},
		{model.KindChange, "open", 1},
	} {
		if it := items[i]; it.Kind != want.kind || it.Status != want.status || it.Priority != want.prio || it.URL == "" {
			t.Errorf("item %d = %+v, want %+v", i, it, want)
		}
	}
	d, err := code.Details(ctx, items[0].Ref)
	if err != nil || d.Total != 2 || len(d.Comments) != 2 || d.Comments[0].Text != "First" || d.Comments[1].Author != "Ana" {
		t.Errorf("details = %+v, %v", d, err)
	}
	if _, err := code.Details(ctx, "projects/7/../../user"); err == nil || !strings.Contains(err.Error(), "unknown id") {
		t.Errorf("a made-up id reached the API: %v", err)
	}
	if _, err := code.Details(ctx, "projects/7/issues/404"); err == nil || !strings.Contains(err.Error(), "404 Not Found") {
		t.Errorf("glab's error is lost: %v", err)
	}

	issues, _ := example(t, "gitlab", "glab", fakeGlab, map[string]string{"command": "issues"})
	if items, err := issues.Fetch(ctx, time.Time{}); err != nil || len(items) != 1 || items[0].Due == nil || items[0].Title != "acme/web#9 Broken login" {
		t.Errorf("issues: %+v, %v", items, err)
	}

	todos, log := example(t, "gitlab", "glab", fakeGlab, map[string]string{"command": "todos", "mark_read_command": "done"})
	items, err = todos.Fetch(ctx, time.Time{})
	if err != nil || len(items) != 1 || items[0].Status != model.AskReply || items[0].Kind != model.KindMessage || !strings.HasPrefix(items[0].Detail, "From: Bo\n") {
		t.Fatalf("todos: %+v, %v", items, err)
	}
	if err := todos.MarkRead(ctx, items[0].Ref); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(log); strings.TrimSpace(string(b)) != "api --method POST todos/102/mark_as_done" {
		t.Errorf("mark done ran glab %q", b)
	}
}

const fakeCurl = `
read -r key
[ "$key" = 'header = "Authorization: lin_test"' ] || { echo '{"errors":[{"message":"Authentication required"}]}'; exit; }
case "$*" in
*lin_test*) echo "the key is in the arguments" >&2; exit 1 ;;
*assignedIssues*) echo '{"data":{"viewer":{"assignedIssues":{"nodes":[
  {"id":"u1","identifier":"ENG-1","title":"Login","priority":1,"dueDate":"2026-12-20","updatedAt":"2026-12-17T08:00:00.000Z","url":"https://linear.app/x/ENG-1","state":{"name":"In Progress","type":"started"}},
  {"id":"u2","identifier":"ENG-2","title":"Docs","priority":0,"dueDate":null,"updatedAt":"2026-12-17T08:00:00.000Z","url":"https://linear.app/x/ENG-2","state":{"name":"Backlog","type":"backlog"}}]}}}}' ;;
*'"variables":{"id":"u1"}'*) echo '{"data":{"issue":{"description":"Text","assignee":{"displayName":"ana"},"creator":null,"team":{"name":"Eng"},"project":null,
  "cycle":{"name":null,"number":5},"labels":{"nodes":[{"name":"bug"}]},"comments":{"nodes":[
  {"body":"Second","createdAt":"2026-12-17T09:00:00.000Z","user":null,"botActor":{"name":"CI"},"externalUser":null},
  {"body":"First","createdAt":"2026-12-17T08:00:00.000Z","user":{"displayName":"bo"},"botActor":null,"externalUser":null}]}}}}' ;;
esac
`

func TestLinearExample(t *testing.T) {
	ctx := context.Background()
	t.Setenv("LINEAR_API_KEY", "lin_test")
	src, _ := example(t, "linear", "curl", fakeCurl, map[string]string{"command": "issues", "details_command": "details"})
	items, err := src.Fetch(ctx, time.Time{})
	if err != nil || len(items) != 2 {
		t.Fatalf("issues: %+v, %v", items, err)
	}
	if a, b := items[0], items[1]; a.Title != "ENG-1 Login" || a.Priority != 5 || a.Stage != model.StageDoing || a.Due == nil ||
		b.Priority != 0 || b.Stage != model.StageTodo || b.Due != nil {
		t.Errorf("issues: %+v", items)
	}
	d, err := src.Details(ctx, "u1")
	if err != nil || d.Body != "Text" || len(d.Comments) != 2 || d.Comments[0].Author != "bo" || d.Comments[1].Author != "CI" || d.Fields[4][1] != "Cycle 5" {
		t.Errorf("details = %+v, %v", d, err)
	}

	for key, want := range map[string]string{"wrong": "Authentication required", "": "LINEAR_API_KEY"} {
		t.Setenv("LINEAR_API_KEY", key)
		if _, err := src.Fetch(ctx, time.Time{}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("key %q: %v", key, err)
		}
	}
}

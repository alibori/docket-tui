//go:build unix

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/alibori/docket-tui/internal/model"
	"github.com/alibori/docket-tui/internal/sources"
)

// fakeClaude answers the sign-in check; a run prints the file "stream" next
// to it, and hangs if its prompt asks to read the thread "slow".
const fakeClaude = `#!/bin/sh
d="$(dirname "$0")"
if [ "$1" = auth ]; then echo '{"loggedIn":true,"authMethod":"claude.ai","apiProvider":"firstParty"}'; exit; fi
echo '{"type":"system","subtype":"init","apiKeySource":"none"}'
case "$2" in *'"slow"'*) echo $$ >"$d/pid"; sleep 60 ;; esac
cat "$d/stream"
`

// The built program, run by docket as a command source.
func TestAsCommandSource(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "docket-claude-mail")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	write := func(name, body string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("XDG_STATE_HOME", dir)
	typ, _ := sources.TypeNamed("command")
	src, err := typ.New(typ.WithDefaults(sources.Settings{"command": bin + " list", "details_command": bin + " details",
		"mark_read_command": bin + " read", "draft_command": bin + " draft", "kind": "message", "on_demand": true}))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	if _, err := src.Fetch(ctx, time.Time{}); err == nil || !strings.Contains(err.Error(), "docket-claude-mail init") {
		t.Errorf("without settings: %v", err)
	}
	for i, ok := range []bool{true, false} { // never over your own settings
		if err := exec.Command(bin, "init").Run(); (err == nil) != ok {
			t.Fatalf("init, time %d: %v", i+1, err)
		}
	}
	settings := filepath.Join(dir, "docket", "claude-mail.toml")
	b, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	write("claude", fakeClaude, 0o755)
	write("docket/claude-mail.toml", strings.Replace(string(b), `command = "claude"`, `command = "`+filepath.Join(dir, "claude")+`"`, 1), 0o600)

	write("stream", `{"type":"result","subtype":"success","result":"[{\"title\":\"Reply to Marta\",\"kind\":\"needs_reply\",\"due\":\"2026-12-19\",\"thread_id\":\"t1\",\"from\":\"Marta\"},{\"title\":\"News\",\"kind\":\"fyi\"}]"}`+"\n", 0o600)
	items, err := src.Fetch(ctx, time.Time{})
	if err != nil || len(items) != 2 {
		t.Fatalf("list: %+v, %v", items, err)
	}
	// The id is the hash docket 0.4 made of the thread id, so what was
	// dismissed then stays so.
	if it := items[0]; it.ID != "628b49d96dcd" || it.Ref != "t1" || it.Kind != model.KindMessage || it.Status != model.AskReply ||
		it.Priority != 3 || it.Due == nil || it.Due.Format("2006-01-02") != "2026-12-19" || !it.Inferred || it.Detail != "From: Marta" {
		t.Errorf("item = %+v", it)
	}
	if items[1].Ref != "" {
		t.Errorf("a mail without a thread id got ref %q", items[1].Ref)
	}

	write("stream", `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"u","name":"mcp__claude_ai_Gmail__get_thread","input":{"threadId":"t1"}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"u","content":"{\"messages\":[{\"sender\":\"m@x.com\",\"subject\":\"Q1\",\"plaintextBody\":\"Hi\"}]}"}]}}
{"type":"result","subtype":"success","result":"done"}
`, 0o600)
	show, _ := sources.DetailerOf(src)
	d, err := show.Details(ctx, "t1")
	if err != nil || len(d.Comments) != 1 || d.Comments[0].Text != "Hi" || !d.Comments[0].When.IsZero() || d.Fields[0][1] != "Q1" {
		t.Errorf("details = %+v, %v", d, err)
	}
	mark, _ := sources.MailActorOf(src)
	if err := mark.MarkRead(ctx, "t1"); err == nil || !strings.Contains(err.Error(), "did not call") {
		t.Errorf("mark read without a tool call: %v", err)
	}

	write("stream", `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"u","name":"mcp__claude_ai_Gmail__create_draft"}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"u","content":"ok"}]}}
{"type":"result","subtype":"success","result":"{\"to\":\"m@x.com\",\"body\":\"Yes\"}"}
`, 0o600)
	reply, _ := sources.DrafterOf(src)
	if dr, err := reply.Draft(ctx, "t1", "say yes"); err != nil || dr.To != "m@x.com" || dr.Body != "Yes" {
		t.Errorf("draft = %+v, %v", dr, err)
	}

	// Stopping the add-on stops claude, which runs in its own process group.
	stopped, cancel := context.WithCancel(ctx)
	pidFile := filepath.Join(dir, "pid")
	go func() {
		for _, err := os.Stat(pidFile); err != nil; _, err = os.Stat(pidFile) {
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
	}()
	if _, err := show.Details(stopped, "slow"); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped: %v", err)
	}
	raw, _ := os.ReadFile(pidFile)
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	for start := time.Now(); syscall.Kill(pid, 0) == nil; time.Sleep(20 * time.Millisecond) {
		if time.Since(start) > 5*time.Second {
			t.Fatal("claude runs on after docket stopped the add-on")
		}
	}
}

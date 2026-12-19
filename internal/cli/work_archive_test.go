package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tasuku43/kra/internal/core/repospec"
)

func TestWorkArchiveWithoutAdapters(t *testing.T) {
	env, remote := prepareActiveWorkspaceForCloseTest(t)
	spec, err := repospec.Normalize(remote)
	if err != nil {
		t.Fatal(err)
	}
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cfg := filepath.Join(env.Root, ".kra", "config.yaml")
	write(cfg, "adapters: {cmux: {enabled: false}, git: {auto_commit: false}}\n")
	head := func() string { return mustGitOutput(t, env.Root, "rev-parse", "HEAD") }
	before := head()
	old := newCMUXOpenClient
	newCMUXOpenClient = func() cmuxOpenClient { t.Fatal("unexpected cmux probe"); return nil }
	t.Cleanup(func() { newCMUXOpenClient = old })
	mapping := filepath.Join(env.Root, ".kra", "state", "cmux-workspaces.json")
	write(mapping, "unreadable mapping")
	var out, stderr bytes.Buffer
	c := New(&out, &stderr)
	run := func(ok bool, args ...string) string {
		t.Helper()
		out.Reset()
		stderr.Reset()
		if code := c.Run(args); (code == exitOK) != ok {
			t.Fatalf("%v exit=%d out=%s err=%s", args, code, out.String(), stderr.String())
		}
		return out.String()
	}
	run(true, "ws", "create", "--no-prompt", "RESEARCH")
	run(false, "ws", "open", "--all")
	run(false, "ws", "doc", "open", "--id", "RESEARCH", "--format", "json", "workspace.md")
	for _, id := range []string{"RESEARCH", "WS1"} {
		output := run(true, "ws", "open", "--id", id, "--command", "private-command", "--format", "json")
		if !strings.Contains(output, "path-resolved") || strings.Contains(output, "private-command") {
			t.Fatal(output)
		}
		evidence := "Decision for " + id + "\nSee [measurement](../artifacts/result.txt)\n"
		active := filepath.Join(env.Root, "workspaces", id)
		write(filepath.Join(active, "notes", "decision.md"), evidence)
		write(filepath.Join(active, "artifacts", "result.txt"), "42")
		run(true, "ws", "log", "--id", id, "reviewed")
		logText := run(true, "ws", "log", "--id", id, "--list")
		if !strings.HasSuffix(logText, "\treviewed\n") {
			t.Fatal(logText)
		}
		run(true, "ws", "close", "--id", id)
		verify := func(dir string) {
			t.Helper()
			for name, want := range map[string]string{"notes/decision.md": evidence, "artifacts/result.txt": "42", "log.txt": logText} {
				b, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil || string(b) != want {
					t.Fatalf("%s %s: %q %v", dir, name, b, err)
				}
			}
		}
		verify(filepath.Join(env.Root, "archive", id))
		run(false, "ws", "purge", "--id", id, "--force", "--no-prompt")
		run(true, "ws", "reopen", "--id", id)
		verify(active)
	}
	if _, err := os.Stat(filepath.Join(env.Root, "workspaces", "WS1", "repos", spec.Repo, ".git")); err != nil {
		t.Fatal(err)
	}
	if got := head(); got != before {
		t.Fatal("unexpected commit", got)
	}
	if b, err := os.ReadFile(mapping); err != nil || string(b) != "unreadable mapping" {
		t.Fatal("mapping changed")
	}
	run(true, "ws", "close", "--id", "RESEARCH", "--commit")
	if head() == before {
		t.Fatal("explicit commit ignored")
	}
}

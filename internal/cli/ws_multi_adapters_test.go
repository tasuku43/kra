package cli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tasuku43/kra/internal/app/lifecycle"
	appopen "github.com/tasuku43/kra/internal/app/open"
	"github.com/tasuku43/kra/internal/testutil"
)

func TestSelectedWorkspaceCommitMode(t *testing.T) {
	for _, tc := range []struct {
		name    string
		enabled bool
		mode    string
		want    bool
	}{
		{"inherit disabled", false, "", false},
		{"inherit enabled", true, "", true},
		{"explicit off", true, "no-commit", false},
		{"explicit on", false, "commit", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := testutil.NewEnv(t)
			initAndConfigureRootRepo(t, env.Root)
			ids := []string{"ONE", "TWO"}
			for _, id := range ids {
				seedWorkspaceMeta(t, env.Root, "active", id)
			}
			cfg := fmt.Sprintf("adapters: {cmux: {enabled: false}, git: {auto_commit: %t}}", tc.enabled)
			if err := os.WriteFile(filepath.Join(env.Root, ".kra", "config.yaml"), []byte(cfg), 0600); err != nil {
				t.Fatal(err)
			}
			var out, stderr bytes.Buffer
			c := New(&out, &stderr)
			if err := c.configureAdapters([]string{"ws", "--multi-select", "close"}); err != nil {
				t.Fatal(err)
			}
			for _, action := range []string{"close", "reopen", "purge"} {
				if action == "purge" {
					ids = []string{"THREE", "FOUR"}
					for _, id := range ids {
						seedWorkspaceMeta(t, env.Root, "archived", id)
						if code := c.runWSUnlock([]string{"--id", id}); code != exitOK {
							t.Fatal(stderr.String())
						}
					}
					c.In = strings.NewReader("y\ny\n")
				}
				before := strings.TrimSpace(mustGitOutput(t, env.Root, "rev-parse", "HEAD"))
				if code := c.runSelectedWorkspaceActions(env.Root, action, ids, tc.mode); code != exitOK {
					t.Fatalf("%s: %d %s", action, code, stderr.String())
				}
				want := "0"
				if tc.want {
					want = "4"
				}
				if got := strings.TrimSpace(mustGitOutput(t, env.Root, "rev-list", "--count", before+"..HEAD")); got != want {
					t.Fatalf("%s created %s commits, want %s", action, got, want)
				}
			}
		})
	}
}

func TestSelectedWorkspaceOpenIsOneBatch(t *testing.T) {
	env := testutil.NewEnv(t)
	initAndConfigureRootRepo(t, env.Root)
	ids := []string{"ONE", "TWO"}
	for _, id := range ids {
		seedWorkspaceMeta(t, env.Root, "active", id)
	}
	action := filepath.Join(t.TempDir(), "shell-action")
	t.Setenv("KRA_SHELL_ACTION_FILE", action)
	var out, stderr bytes.Buffer
	c := New(&out, &stderr)
	c.bindTools(false)
	if code := c.runSelectedWorkspaceActions(env.Root, "open", ids, ""); code != exitError {
		t.Fatalf("disabled open: %d %s", code, out.String())
	}
	if _, err := os.Stat(action); !os.IsNotExist(err) {
		t.Fatalf("unexpected shell action: %v", err)
	}
	for _, id := range ids {
		assertWorkspaceWorkState(t, filepath.Join(env.Root, "workspaces", id), workspaceWorkStateTodo)
	}
	calls := 0
	c.tools.open = func(_ context.Context, events []lifecycle.Envelope, req appopen.Request) appopen.Result {
		calls++
		if !req.Multi || len(req.Targets) != 2 || len(events) != 2 {
			t.Fatalf("expected one batch: %+v", req)
		}
		var result appopen.Result
		for _, target := range req.Targets {
			result.Results = append(result.Results, appopen.Item{WorkspaceID: target.WorkspaceID, WorkspacePath: target.WorkspacePath})
		}
		return result
	}
	if code := c.runSelectedWorkspaceActions(env.Root, "open", ids, ""); code != exitOK || calls != 1 {
		t.Fatalf("code=%d calls=%d %s", code, calls, stderr.String())
	}
	if got := strings.TrimSpace(mustGitOutput(t, env.Root, "log", "-1", "--pretty=%s")); got != "open: 2 workspaces" {
		t.Fatal(got)
	}
}

func TestBatchOpenPreflightRejectsStagedTargetBeforeProvider(t *testing.T) {
	env := testutil.NewEnv(t)
	initAndConfigureRootRepo(t, env.Root)
	for _, id := range []string{"ONE", "TWO"} {
		seedWorkspaceMeta(t, env.Root, "active", id)
	}
	runGit(t, env.Root, "add", "--", "workspaces/TWO/.kra.meta.json")
	before := mustGitOutput(t, env.Root, "write-tree")
	var out, stderr bytes.Buffer
	c := New(&out, &stderr)
	c.tools.open = func(context.Context, []lifecycle.Envelope, appopen.Request) appopen.Result {
		t.Fatal("provider called with uncertain commit scope")
		return appopen.Result{}
	}
	for _, args := range [][]string{{"--all"}, {"--multi-select", "--workspace", "ONE", "--workspace", "TWO"}} {
		out.Reset()
		if code := c.runWSOpenRuntime(append(args, "--command", "example", "--format", "json")); code != exitError || !strings.Contains(out.String(), "snapshot_preflight_failed") {
			t.Fatalf("code=%d out=%s err=%s", code, out.String(), stderr.String())
		}
	}
	if got := mustGitOutput(t, env.Root, "write-tree"); got != before {
		t.Fatal("staged tree changed")
	}
	c.bindTools(false)
	if code := c.runWSOpenRuntime([]string{"--workspace", "TWO"}); code != exitOK {
		t.Fatalf("single open rejected its own metadata: %s", stderr.String())
	}
}

func TestOpenPathFallbackPreservesBatchFailures(t *testing.T) {
	root := prepareCurrentRootForTest(t)
	seedWorkspaceMeta(t, root, "active", "ONE")
	var out, stderr bytes.Buffer
	c := New(&out, &stderr)
	c.bindTools(false)
	code := c.runWSOpenRuntime([]string{"--multi-select", "--workspace", "ONE", "--workspace", "MISSING", "--concurrency", "2", "--format", "json"})
	if code != exitError || !strings.Contains(out.String(), `"failed":2`) || !strings.Contains(out.String(), "MISSING") {
		t.Fatal(code, out.String(), stderr.String())
	}
}

package cli

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/tasuku43/kra/internal/app/lifecycle"
	"github.com/tasuku43/kra/internal/testutil"
)

func TestWorkspaceSnapshotLiteralScope(t *testing.T) {
	env := testutil.NewEnv(t)
	initAndConfigureRootRepo(t, env.Root)
	for _, id := range []string{"a[1]", "a1"} {
		dir := filepath.Join(env.Root, "workspaces", id)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "multi word.md"), []byte("text"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	target := lifecycle.NewTarget(env.Root, "a[1]", "", "workspaces/a[1]")
	ctx := context.Background()
	if sha, err := snapshot(ctx, target, lifecycle.CreateRecord, snapshotInput{}, false); err != nil || sha != "" {
		t.Fatal(sha, err)
	}
	if _, err := snapshot(ctx, target, lifecycle.CreateRecord, snapshotInput{}, true); err != nil {
		t.Fatal(err)
	}
	if got := mustGitOutput(t, env.Root, "ls-tree", "-r", "--name-only", "HEAD", "workspaces"); len(got) == 0 || filepath.Clean(got) == "." {
		t.Fatal(got)
	}
	if got := mustGitOutput(t, env.Root, "ls-tree", "-r", "--name-only", "HEAD", "workspaces/a1"); got != "" {
		t.Fatal(got)
	}
}

package cli

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tasuku43/kra/internal/app/lifecycle"
	"github.com/tasuku43/kra/internal/app/wsimport"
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

func TestSnapshotFailureRestoresPartialIndex(t *testing.T) {
	env := testutil.NewEnv(t)
	initAndConfigureRootRepo(t, env.Root)
	dir := seedWorkspaceMeta(t, env.Root, "active", "W")
	path := filepath.Join(dir, "notes.md")
	if err := os.WriteFile(path, []byte("staged"), 0600); err != nil {
		t.Fatal(err)
	}
	runGit(t, env.Root, "add", "--", path)
	if err := os.WriteFile(path, []byte("unstaged"), 0600); err != nil {
		t.Fatal(err)
	}
	before := mustGitOutput(t, env.Root, "write-tree")
	hooks := t.TempDir()
	runGit(t, env.Root, "config", "core.hooksPath", hooks)
	if err := os.WriteFile(filepath.Join(hooks, "pre-commit"), []byte("#!/bin/sh\nexit 1\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := commitClosePreSnapshot(context.Background(), env.Root, "W"); err == nil {
		t.Fatal("hook should fail")
	}
	if got := mustGitOutput(t, env.Root, "write-tree"); got != before {
		t.Fatalf("index changed: %s => %s", before, got)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "unstaged" {
		t.Fatal(string(b), err)
	}
}

func TestSnapshotPreflightBeforeOpenAndCreate(t *testing.T) {
	env := testutil.NewEnv(t)
	initAndConfigureRootRepo(t, env.Root)
	seedWorkspaceMeta(t, env.Root, "active", "W")
	if err := os.WriteFile(filepath.Join(env.Root, "unrelated"), []byte("mine"), 0600); err != nil {
		t.Fatal(err)
	}
	runGit(t, env.Root, "add", "unrelated")
	old := newCMUXOpenClient
	newCMUXOpenClient = func() cmuxOpenClient { t.Fatal("provider called before preflight"); return nil }
	defer func() { newCMUXOpenClient = old }()
	c := New(io.Discard, io.Discard)
	for _, args := range [][]string{{"ws", "open", "--id", "W", "--command", "echo hi"}, {"ws", "create", "--no-prompt", "OTHER"}} {
		if code := c.Run(args); code == exitOK {
			t.Fatal(args)
		}
	}
	if _, err := os.Stat(filepath.Join(env.Root, "workspaces", "OTHER")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestCloseRepairRejectsChangedHeadInPlan(t *testing.T) {
	env := testutil.NewEnv(t)
	initAndConfigureRootRepo(t, env.Root)
	seedWorkspaceMeta(t, env.Root, "archived", "W")
	journal := newWSCloseLifecycleJournal("W", true, 1)
	journal.Phase = wsClosePhaseWorkspaceRenamed
	journal.WorkspacePathPresent = false
	journal.ArchivePathPresent = true
	journal.ClosePreCommitSHA = "different"
	if ok, reason := canResumeWSCloseLifecycleJournal(env.Root, journal); ok || !strings.Contains(reason, "HEAD changed") {
		t.Fatal(ok, reason)
	}
}

func TestImportCreateCheckpoint(t *testing.T) {
	env := testutil.NewEnv(t)
	initAndConfigureRootRepo(t, env.Root)
	c := New(io.Discard, io.Discard)
	var ids []string
	if err := c.events.Subscribe(lifecycle.Created, "import-test", func(_ context.Context, e lifecycle.Envelope) error { ids = append(ids, e.WorkspaceID); return nil }); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(env.Root, ".kra", "config.yaml")
	for _, tt := range []struct {
		id, config string
		commit     bool
	}{
		{"DEFAULT", "{}", false}, {"ON", "adapters: {git: {auto_commit: true}}", true}, {"OFF", "adapters: {git: {auto_commit: false}}", false},
	} {
		if err := os.WriteFile(cfg, []byte(tt.config), 0600); err != nil {
			t.Fatal(err)
		}
		if err := c.configureAdapters([]string{"ws", "import", "jira"}); err != nil {
			t.Fatal(err)
		}
		before := mustGitOutput(t, env.Root, "rev-parse", "HEAD")
		plan := &wsImportJiraPlan{}
		c.applyWSImportJiraPlan(env.Root, plan, []wsimport.WorkspaceInput{{ID: tt.id}})
		after := mustGitOutput(t, env.Root, "rev-parse", "HEAD")
		if plan.Summary.Failed != 0 || (before != after) != tt.commit {
			t.Fatal(tt, plan)
		}
	}
	if strings.Join(ids, ",") != "DEFAULT,ON,OFF" {
		t.Fatal(ids)
	}
}

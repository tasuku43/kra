package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/tasuku43/kra/internal/app/lifecycle"
)

type snapshotInput struct {
	paths, expected []string
	message         string
}

func writeWorkspaceSnapshot(ctx context.Context, e lifecycle.Envelope, in snapshotInput) (string, error) {
	id, root := e.WorkspaceID, e.Root
	active, archive := "workspaces/"+id, "archive/"+id
	switch lifecycle.Phase(e.Name) {
	case lifecycle.Closing:
		return commitClosePreSnapshotFn(ctx, root, id)
	case lifecycle.CloseRecord:
		return commitArchiveChangeFn(ctx, root, id, in.expected)
	case lifecycle.Reopening:
		return commitSnapshot(ctx, root, "reopen-pre: "+id, []string{archive}, true, nil)
	case lifecycle.ReopenRecord:
		return commitSnapshot(ctx, root, "reopen: "+id, []string{active, archive}, false, nil)
	case lifecycle.Purging:
		return commitSnapshot(ctx, root, "purge-pre: "+id, []string{archive}, true, nil)
	case lifecycle.PurgeRecord:
		return commitSnapshot(ctx, root, "purge: "+id, []string{archive, active}, true, nil)
	case lifecycle.CreateRecord:
		return commitSnapshot(ctx, root, "create: "+id, []string{active}, false, nil)
	case lifecycle.AttachRecord, lifecycle.DetachRecord, lifecycle.LockRecord, lifecycle.UnlockRecord:
		return commitSnapshot(ctx, root, in.message, in.paths, false, nil)
	}
	return "", fmt.Errorf("unknown workspace checkpoint %s", e.Name)
}

func commitClosePreSnapshot(ctx context.Context, root, id string) (string, error) {
	return commitSnapshot(ctx, root, "close-pre: "+id, []string{"workspaces/" + id}, true, nil)
}
func commitArchiveChange(ctx context.Context, root, id string, expected []string) (string, error) {
	return commitSnapshot(ctx, root, "archive: "+id, []string{"archive/" + id, "workspaces/" + id}, false, expected)
}

// Use literal pathspecs even for IDs with glob characters. Inspect both sides of
// renames and the entire index, including files outside a nested KRA_ROOT.
func commitSnapshot(ctx context.Context, root, message string, paths []string, allowEmpty bool, expected []string) (sha string, err error) {
	if len(paths) == 0 {
		return "", nil
	}
	if err := ensureRootGitWorktree(ctx, root); err != nil {
		return "", err
	}
	allowed, err := allowedGitPathMatchers(ctx, root, paths)
	if err != nil {
		return "", err
	}
	if _, err := checkSnapshotIndex(ctx, root, allowed); err != nil {
		return "", err
	}
	original, err := runRootGit(ctx, root, "write-tree")
	if err != nil {
		return "", err
	}
	var specs []string
	committed := false
	defer func() {
		if committed || len(specs) == 0 {
			return
		}
		// A tree preserves partially staged blobs even when the worktree differs.
		args := append([]string{"reset", "-q", original, "--"}, specs...)
		if _, restoreErr := runRootGit(context.WithoutCancel(ctx), root, args...); restoreErr != nil {
			err = errors.Join(err, fmt.Errorf("restore snapshot staging: %w", restoreErr))
		}
	}()

	for _, p := range paths {
		spec := ":(literal)" + p
		scope := []string{spec}
		if filepath.Base(p) != workspaceMetaFilename {
			scope = append(scope, ":(exclude,literal)"+p+"/repos")
		}
		if _, err := runRootGit(ctx, root, append([]string{"add", "-A", "--"}, scope...)...); err != nil {
			if strings.Contains(err.Error(), "did not match any file") {
				continue
			}
			return "", err
		}
		specs = append(specs, scope...)
	}
	staged, err := checkSnapshotIndex(ctx, root, allowed)
	if err != nil {
		return "", err
	}
	for _, rel := range expected {
		if staged[filepath.Join(allowed[0].exact, rel)] {
			continue
		}
		ignored, err := isGitIgnoredRelativeToRoot(root, filepath.Join(paths[0], rel))
		if err != nil {
			return "", err
		}
		if !ignored {
			return "", fmt.Errorf("archive missing expected file: %s", rel)
		}
	}
	if len(staged) == 0 && !allowEmpty {
		return "", nil
	}
	if len(specs) == 0 {
		return "", fmt.Errorf("empty snapshot scope")
	}
	args := []string{"commit", "--only", "-m", message}
	if allowEmpty {
		args = append(args, "--allow-empty")
	}
	args = append(args, "--")
	if _, err := runRootGit(ctx, root, append(args, specs...)...); err != nil {
		return "", err
	}
	committed = true
	sha, err = runRootGit(ctx, root, "rev-parse", "HEAD")
	return strings.TrimSpace(sha), err
}

func snapshot(ctx context.Context, t lifecycle.Target, phase lifecycle.Phase, in snapshotInput, enabled bool) (string, error) {
	var hook lifecycle.Hook[snapshotInput, string]
	if enabled {
		if err := hook.Register(phase, writeWorkspaceSnapshot); err != nil {
			return "", err
		}
	}
	return hook.Call(ctx, t, in)
}

func (c *CLI) recordBinding(ctx context.Context, root, id, path, action string, aliases []string) error {
	phase, fact := lifecycle.AttachRecord, lifecycle.Attached
	switch action {
	case "remove-repo":
		phase, fact = lifecycle.DetachRecord, lifecycle.Detached
	case "lock":
		phase, fact = lifecycle.LockRecord, lifecycle.Locked
	case "unlock":
		phase, fact = lifecycle.UnlockRecord, lifecycle.Unlocked
	}
	dir := filepath.Dir(path)
	t := lifecycle.NewTarget(root, id, dir, dir)
	if _, err := snapshot(ctx, t, phase, snapshotInput{paths: []string{path}, message: action + ": " + id}, !c.skipSnapshots); err != nil {
		return err
	}
	for _, alias := range aliases {
		t.RepoAlias = alias
		c.events.Publish(ctx, fact, t)
	}
	return nil
}
func addedAliases(items []addRepoAppliedItem) []string {
	var aliases []string
	for _, r := range buildWorkspaceMetaReposRestore(items) {
		aliases = append(aliases, r.Alias)
	}
	return aliases
}

func checkSnapshotIndex(ctx context.Context, root string, allowed []commitPathMatcher) (map[string]bool, error) {
	staged, err := gitDiffCachedNameOnlyPaths(ctx, root)
	if err != nil {
		return nil, err
	}
	set := map[string]bool{}
	for _, p := range staged {
		ok := false
		for _, a := range allowed {
			if filepath.Base(a.exact) == workspaceMetaFilename {
				ok = p == a.exact
			} else {
				rel := strings.TrimPrefix(p, a.prefix)
				ok = rel != p && rel != "repos" && !strings.HasPrefix(rel, "repos/")
			}
			if ok {
				break
			}
		}
		if !ok {
			return nil, fmt.Errorf("unexpected staged path outside allowlist: %s", p)
		}
		set[p] = true
	}
	return set, nil
}

func (c *CLI) preflightSnapshot(ctx context.Context, root string, paths ...string) error {
	if c.skipSnapshots {
		return nil
	}
	allowed, err := allowedGitPathMatchers(ctx, root, paths)
	if err != nil {
		return err
	}
	_, err = checkSnapshotIndex(ctx, root, allowed)
	return err
}

func (c *CLI) preflightBinding(root, id, action, format string) int {
	if err := c.preflightSnapshot(context.Background(), root, filepath.Join("workspaces", id, workspaceMetaFilename)); err != nil {
		return c.snapshotError(action, id, format, err)
	}
	return exitOK
}

func (c *CLI) snapshotError(action, id, format string, err error) int {
	if format == "json" {
		_ = writeCLIJSON(c.Out, cliJSONResponse{Action: action, WorkspaceID: id, Error: &cliJSONError{Code: "snapshot_preflight_failed", Message: err.Error()}})
	} else {
		fmt.Fprintln(c.Err, err)
	}
	return exitError
}

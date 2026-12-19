---
title: "`kra ws reopen`"
status: implemented
---

# `kra ws reopen [--id <id>] [--current] [--select] [--no-commit] [--commit]`
# `kra ws reopen --dry-run --format json --id <id>`

## Purpose

Reopen a previously closed workspace:
- move `archive/<id>` back to `workspaces/<id>`
- recreate Git worktrees for the workspace from metadata

This supports the common case where a task was considered done, but more work is needed.

## Behavior (MVP)

### Preconditions

- `archive/<id>` must exist
- `workspaces/<id>` must not exist
- Workspace `<id>` metadata must exist and be `archived`

### Steps

1) Restore workspace directory

- Move `KRA_ROOT/archive/<id>/` to `KRA_ROOT/workspaces/<id>/` using an atomic rename.

2) Recreate repos directory

- Ensure `KRA_ROOT/workspaces/<id>/repos/` exists.

3) Recreate worktrees from metadata

For each recorded workspace repo entry:
- Ensure the bare repo exists in the repo pool and `fetch` (prefetch should start as soon as possible)
- Create a worktree at `KRA_ROOT/workspaces/<id>/repos/<alias>` using Git relative-path mode.
- Check out the recorded branch:
  - if the remote branch exists, check it out (track it)
  - otherwise, create it from the default branch
- If the branch is already checked out by another worktree, error (Git worktree constraint).

Before step 1, after validation, commit the pre-reopen snapshot (default; skipped by `--no-commit`)

- Commit message is fixed: `reopen-pre: <id>`
- Stage allowlist: `archive/<id>/`
- Preserve unrelated staged changes outside allowlist.
- `--commit` is accepted for backward compatibility and keeps default behavior.

5) Update workspace metadata/index

- Mark the workspace as `active`.
- Update `updated_at`.
- In default commit mode, record:
  - `reopened_commit_sha` (the commit created by this operation)

6) Commit the reopen change (default; skipped by `--no-commit`)

- Commit message is fixed: `reopen: <id>`
- Commit on the current branch.
- Stage only paths touched by this operation, at minimum:
  - `workspaces/<id>/` (excluding `repos/**`, which is ignored)
  - removal of `archive/<id>/`

If post-reopen commit fails, do not auto-rollback filesystem rename; keep reopened state and return error.
In default commit mode, unrelated changes must not be included in lifecycle commits.

7) Append an event

- Append `workspace_events(event_type='reopened', workspace_id='<id>', at=...)` (this is the source of truth
  for the reopen timestamp).

## Modes

- This command supports `--id`, `--current`, and `--select`.
- Interactive selection must use `kra ws reopen --select --archived`.
- JSON execution in phase 1 is `--dry-run` preflight only.

## FS metadata behavior

- `ws reopen` must read `workspaces/<id>/.kra.meta.json` (moved from archive) and recreate worktrees from
  `repos_restore`.
- Reopen flow must not require index-only rows to rebuild worktrees.
- On success, update `.kra.meta.json.workspace.status` to `active` atomically.
- On success, reset `.kra.meta.json.workspace.work_state` to `todo`.
- On successful reopen, refresh `.kra.meta.json.baseline` from reopened state.

## Concurrency

`ws reopen` holds the root-local repo-pool operation lock while restoring the workspace,
refreshing bare repositories, and recreating worktrees.

## Snapshot adapter

Apply the [workspace snapshot policy](../../concepts/adapters.md) when enabled.
Verify the entire index and abort before committing if unrelated paths are staged.
Preserve those changes. With the writer disabled skip snapshots and their prerequisites.

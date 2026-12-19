---
title: "Integration adapters and selection"
status: implemented
---

# Integration adapters and selection

An adapter translates a [hook or event](lifecycle-events.md) into a tool operation.
Core owns workspace identity, validation, risk, lifecycle transitions, work state and
recovery decisions. It never branches on tool names. Under the existing
[layering rules](architecture.md), application code defines ports, infrastructure
implements clients, and the composition root wires configured handlers.
Tool-specific IDs, capabilities, retries, mappings and compensation stay inside adapters.
No adapter may edit canonical state behind the use case's back or invoke the originating
CLI command recursively. Return results to the use case for persistence and output.

## Selection policy

Use [config precedence](config.md) per field, preserving explicit false values.
The following example disables both built-ins for workspace operations.

```yaml
adapters:
  cmux:
    enabled: false
  git:
    auto_commit: false
```

- Missing settings preserve current behavior (cmux capability detection and existing
  per-command commit defaults). No migration or edits to existing roots are required.
- Explicit false disables registration, including probes, mapping writes and cleanup.
  Disabling an adapter does not delete its state. Git worktree and risk checks still run.
- Existing `--commit` and `--no-commit` flags override auto-commit for that invocation
  where supported. Reject conflicting flags, unknown adapter keys and invalid types
  before mutation. A journaled repair follows its saved commit decision.
- Multiple observers can subscribe. Select at most one handler for opening a workspace
  and one writer per snapshot checkpoint. Reject conflicting providers before side effects.
  Handler subscriptions are defined in code for v1. Arbitrary executable hooks, dynamic
  plugins and additional terminal implementations are future work.
- Scope is workspace operations. Root bootstrap (`kra init`), template and preset
  versioning, and external source discovery retain their own contracts. Imported workspaces use the
  creation checkpoint after successful setup. Preserve their historical no-commit default
  when the key is absent. Explicit `auto_commit: true` includes imported workspaces,
  one create snapshot per target, excluding attached repositories.

## Opening and cmux

Register cmux once. Use [version-specific adapters](cmux-adapters.md) internally for
root and workspace open, cleanup, log mirroring, document viewing and Todo sync.
The cmux switch also covers root open and root Todo sync. With cmux disabled, root
open returns the root directory through the shell integration without launching cmux.

- With no opener, Core returns the workspace directory and the existing single-target
  shell action. For multiple targets without an opener, fail before mutation because
  one shell cannot change to multiple directories. Never execute `--command` locally
  in fallback mode. Report skipped delivery explicitly without echoing command text.
- When registered, cmux handles `workspace.opening` synchronously. Preserve
  [open](../commands/ws/open.md) create/reuse, group membership, mapping transaction,
  startup command, compensation, notification and capability fallback behavior.
  Only capability absence permits fallback. A failed command send remains an error.
  Core advances only successfully opened targets to `in-progress`. Observers receive
  `workspace.opened` afterwards and cannot cause a second launch.
- On `workspace.closed`, close mapped runtimes and clean stale mappings best effort,
  including safe journal recovery. On `log.appended`, mirror only in a cmux context.
  Neither failure may invalidate the local record.
- Explicit document viewing and root/workspace Todo sync use capability ports.
  If disabled, report the unavailable capability without probing cmux or changing files.
  Keep sync explicit and preserve conflict handling. Local task edits remain independent.

## Git auto-commit

Only the optional writer snapshots workspace data in `KRA_ROOT`. The registered writer
is required for the selected operation. Disabling it skips root commit prerequisites,
index operations and SHA production. It never disables repo pool, branch or worktree
operations. Preserve existing commit messages, empty-diff rules and output fields.
Represent skipped commits using existing skipped semantics and never invent a SHA.

The application derives the allowed paths from the validated command and target.
Preflight the current index before launching commands, creating a workspace or changing
bindings and guards. Recheck at the actual snapshot. On failure restore the prior staged
tree for the attempted literal paths only, leaving working files and other paths intact.
The writer stages only those paths and verifies **all** staged paths with
`git diff --cached --name-only -z` before each commit. Abort on any out-of-scope
entry, preserve unrelated staged changes and never commit workspace `repos/**`.
Use literal path boundaries, including for deletions and IDs sharing a prefix.

| Operation | Pre-snapshot scope | Record scope |
| --- | --- | --- |
| Create | — | `workspaces/<id>/` |
| Open | — | Only successful targets’ `workspaces/<id>/.kra.meta.json` |
| Attach / detach | — | `workspaces/<id>/.kra.meta.json` |
| Lock / unlock | — | Only `.kra.meta.json` in the resolved active or archived workspace |
| Close | `workspaces/<id>/` | `workspaces/<id>/` and `archive/<id>/` |
| Reopen | `archive/<id>/` | `archive/<id>/` and `workspaces/<id>/` |
| Purge | `archive/<id>/` | Only removed paths under `archive/<id>/` and `workspaces/<id>/` |

Keep the existing archive completeness checks. Return pre/post SHAs to the use case.
A required failure stops further phases. Report any already applied filesystem changes
and follow the command's recovery rules. No implicit rollback of an archived or reopened
directory and no automatic push.

---
title: "Workspace lifecycle events and hooks"
status: implemented
---

# Workspace lifecycle events and hooks

This contract describes in-process delivery. See the [implementation backlog](../../backlog/EVENT.md) for the migration history.

## Dispatch

The application use case owns ordering and publishes through an injected interface.
The composition root registers [adapters](adapters.md) once per invocation.
CLI, launcher, selector and JSON paths share the same use case. Domain rules remain pure.
No subscriber is a successful no-op for dispatch. Core still validates every request.

Each target has an immutable envelope with schema version 1, operation ID, event name,
root path, workspace ID, UTC timestamp and applicable before/after relative paths.
Use a stable operation ID across phases of one target, distinct across invocations and
batch targets. A reused workspace ID alone is insufficient for deduplication.
Add only typed details needed for the operation, such as repo alias or task ID.
Pass command text and log contents privately to the selected handler only.
Do not broadcast credentials, file contents, environment or terminal input.

| Delivery | Timing and contract |
| --- | --- |
| Required hook | Synchronous checkpoint. Await each registered handler in deterministic registration order. Return typed results (e.g. commit SHA). First error or cancellation stops subsequent phases for this target. |
| Completion event | Dispatch after Core and required hooks succeed. Await bounded best-effort handlers in registration order. A failure is diagnostic only and does not block other subscribers or change success. |

A phase has one delivery type. Registration cannot downgrade a required hook to a warning.
Reject duplicate handler registrations. Preserve command-specific batch concurrency,
per-target results and cancellation. Never depend on ordering across targets.
No dispatch on reads, dry runs, rejected confirmations or failed validation.
No completion event for a failed target. A successful open of an already open workspace
still counts as an open. No-op metadata edits produce no change event.

## Initial catalog

Names in the middle column are internal checkpoints for required hooks.
A dash means there is no such checkpoint. The right column contains facts for observers.

| Operation | Checkpoints in order | Completion |
| --- | --- | --- |
| Create, including imports using create | `workspace.create.record` | `workspace.created` |
| Open | `workspace.opening`, `workspace.open.record` | `workspace.opened` |
| Close | `workspace.closing`, `workspace.close.record` | `workspace.closed` |
| Reopen | `workspace.reopening`, `workspace.reopen.record` | `workspace.reopened` |
| Purge | `workspace.purging`, `workspace.purge.record` | `workspace.purged` |
| Attach / detach | `repository.attach.record` / `repository.detach.record` | `repository.attached` / `repository.detached` |
| Lock / unlock | `workspace.lock.record` / `workspace.unlock.record` | `workspace.locked` / `workspace.unlocked` |
| Append log | — | `log.appended` |
| Add approved insight | — | `insight.added` |
| Create / complete workspace task | — | `task.created` / `task.completed` |

Pre-snapshot checkpoints run after safety checks and before the first destructive change.
Record checkpoints run after the corresponding local mutation and before final success.
For reopen, capture the archived source before moving it. Batch open passes an ordered opening envelope per validated target to one provider
transaction. Pass only successful envelopes to the single metadata writer, without
command text or provider output. Preserve each target's operation ID across checkpoints,
the provider's grouped create request, and the completion event. Opening resolves the destination
before Core advances work state. Only successful file writes trigger log, insight or task
events. Task events describe local changes and do not request remote synchronization.

## Close example and recovery

1. Core validates risk and records restore metadata and the [journal](lifecycle-journal.md).
2. Dispatch `workspace.closing`. A failed snapshot leaves worktrees in place.
3. Core removes worktrees, updates metadata and moves the workspace to `archive/<id>/`.
4. Dispatch `workspace.close.record`. On failure retain the archive and journal, return
   an error and suppress `workspace.closed`. Never undo the rename implicitly.
5. Save required results, then publish `workspace.closed` for optional cleanup.
   Finish journal cleanup according to the recovery contract.

Preserve the journal's original commit decision and completed phases during repair.
Persist the operation ID for new journals. For legacy journals derive a stable recovery
identity from root, workspace and start time. Never blindly repeat an uncertain commit or
terminal command. Follow command-specific recovery checks or require manual repair.
A crash can lose or repeat a notification. Cleanup must tolerate an already absent target.
There is no durable queue, exactly-once guarantee or general replay. These notifications
do not replace existing lifecycle state updates or create a permanent activity log.

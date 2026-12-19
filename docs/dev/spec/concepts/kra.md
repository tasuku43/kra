---
title: "kra as a personal archive of work"
status: implemented
---

# kra as a personal archive of work

kra helps people do their work and keep evidence of what they accomplished.
A workspace is the unit of work. A ticket can identify it, a repository can support it,
and a terminal can display it. None of these is required to keep a useful record.

## What should survive a change of tools?

A person or agent reading a root months later should be able to answer:

- What problem was I trying to solve, when, and in which context?
- What did I contribute, what alternatives did I consider, and why did I choose this approach?
- What changed as a result, and which notes, artifacts, PRs or measurements support that claim?

For example, an agent preparing a performance review can select archived workspaces by date,
read the supporting material and cite workspace-relative files and source links for each claim.
A close date alone establishes neither impact nor individual ownership. Missing evidence
must remain distinguishable from recorded facts.

## Core responsibilities

- Keep [workspace identity and state](state-store.md) on the filesystem. Support work without
  repositories, including research and planning. Keep the repo pool, branches, worktree
  attachment, risk checks, removal and restoration in Core when repositories are present.
  Core uses Git infrastructure for these operations even with all event adapters disabled.
- Keep context in `workspace.md`, tasks, notes, artifacts, explicit logs and
  [approved insights](worklog-insight.md) with the workspace. Users can document outcomes
  and evidence in these files without adopting a new template or completing a mandatory form.
- Preserve records and relative links across close and reopen. Normal completion archives
  work. Explicit purge remains destructive under the [lifecycle rules](workspace-lifecycle.md).
- Make active and archived records readable without a running integration, Git history,
  a private database or an event replay. Indexes must be rebuildable from these records.

## Boundaries

[Lifecycle events](lifecycle-events.md) coordinate operations. They are transient.
Opening a terminal or completing a task does not automatically create an achievement,
capture a session transcript, or authorize publishing work to an external service.
[Adapters](adapters.md) may manage tool-specific projections and version history.
Their caches and the recovery journal are operational data.

This direction introduces no new outcome file, agent service, reporting command or
automatic assessment. The acceptance test is a root containing both a repository-backed
workspace and a notes-only workspace. With zero subscribers, close both, inspect their
evidence directly, then reopen them and verify records and applicable worktrees survive.

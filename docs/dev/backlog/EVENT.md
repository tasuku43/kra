---
title: "EVENT backlog"
status: planned
---

# Work archive, events and adapters

Keep completed [cmux work](INT-CMUX.md) as compatibility coverage. These tickets
move the integration boundary without replacing Git worktrees or changing the meaning
of existing records. Update the affected command specs before changing their behavior.
For shared specs, mark implemented sections with the first delivered slice and track
remaining ticket IDs in frontmatter `pending` until their tests pass. Keep new settings
internal until every affected path honors them.

- [x] EVENT-001: Application dispatch and registration
  - What: Implement typed per-target envelopes, required checkpoints, completion events
    and injected handlers. Enforce layering with guard tests.
  - Verify: zero subscribers, deterministic order, duplicate rejection, cancellation,
    required failure, observer isolation, payload privacy and mixed batch results.
  - Specs: [Events](../spec/concepts/lifecycle-events.md), [architecture](../spec/concepts/architecture.md)
  - Depends: none
  - Serial: yes

- [x] EVENT-002: Version-specific cmux adapters
  - What: Separate runtime selection and wire contracts from shared mapping policy.
    Port grouped and legacy open, Todo, Markdown, log and cleanup operations behind
    typed interfaces. Keep existing entrypoints working during extraction.
  - Verify: run release fixtures and shared contract tests, including missing versions,
    ambiguous ranges, v0.64.22 Todo discovery, mapping upgrades and uncertain writes.
  - Specs: [cmux adapters](../spec/concepts/cmux-adapters.md), [groups](../spec/concepts/cmux-workspace-groups.md),
    [Todo](../spec/concepts/cmux-todo-reconcile.md), [mapping](../spec/concepts/cmux-mapping.md)
  - Depends: EVENT-001
  - Serial: yes

- [ ] EVENT-003: Tool-independent open flow
  - What: Route workspace open through the opening checkpoint and completion event.
    Keep selection, shell fallback and work-state transitions in Core. Bridge the
    existing opener until EVENT-006. Use the same opener port for root open.
  - Verify: direct/selector/JSON parity, no opener, multi-target failure, reused target,
    startup command failure, no local command execution and per-target work state.
  - Specs: [Adapters](../spec/concepts/adapters.md), [events](../spec/concepts/lifecycle-events.md),
    [open](../spec/commands/ws/open.md), [root](../spec/commands/root.md)
  - Depends: EVENT-002
  - Serial: yes

- [ ] EVENT-004: Git auto-commit checkpoints and lifecycle recovery
  - What: Extract workspace snapshots into a required writer when enabled. Wire create,
    import via create, attach/detach, lock/unlock, close, reopen and purge checkpoints
    and completion events. Retain worktree orchestration in Core. Route close cleanup
    through one observer, including repair, without duplicating legacy calls.
  - Verify: every command with and without the writer, unrelated staged paths, ignored
    records, pre/post failures, saved commit decisions, old journals and safe retries.
  - Specs: [Adapters and allowlists](../spec/concepts/adapters.md), [events](../spec/concepts/lifecycle-events.md),
    [journal](../spec/concepts/lifecycle-journal.md), [create](../spec/commands/ws/create.md),
    [attach](../spec/commands/ws/add-repo.md), [detach](../spec/commands/ws/remove-repo.md),
    [lock](../spec/commands/ws/lock.md), [close](../spec/commands/ws/close.md),
    [reopen](../spec/commands/ws/reopen.md), [purge](../spec/commands/ws/purge.md)
  - Depends: EVENT-003
  - Serial: yes

- [ ] EVENT-005: Local record events
  - What: Emit log, approved insight and workspace task events after successful local
    changes. Move log mirroring behind an observer. Keep remote sync explicit.
  - Verify: denied insight, failed append and unchanged tasks emit nothing. Observer
    failures preserve local records. No automatic Todo writes or background capture.
  - Specs: [Events](../spec/concepts/lifecycle-events.md), [log](../spec/commands/ws/log.md),
    [insight](../spec/commands/ws/insight.md), [tasks](../spec/commands/ws/task.md)
  - Depends: EVENT-004
  - Serial: yes

- [ ] EVENT-006: Bind cmux once through the integration layer
  - What: Connect the version resolver to workspace and root open and explicit document
    and Todo ports. Provide close and log handlers for registration in EVENT-007.
    Remove tool-specific decisions from the migrated use cases.
  - Verify: one launch per target, command delivery, compensation, no focus regression,
    explicit sync conflicts and disabled-capability errors without runtime access.
  - Specs: [Adapters](../spec/concepts/adapters.md), [cmux versions](../spec/concepts/cmux-adapters.md),
    [open](../spec/commands/ws/open.md), [documents](../spec/commands/ws/doc/open.md),
    [workspace sync](../spec/commands/ws/task/sync.md), [root tasks](../spec/commands/task.md)
  - Depends: EVENT-005
  - Serial: yes

- [ ] EVENT-007: Expose adapter configuration and replace remaining bridges
  - What: Wire built-ins at composition time, remove temporary close/log bridges, expose
    global and root selection and update help, config scaffolds and JSON contracts.
  - Verify: missing config preserves defaults, explicit false overrides true, flags win,
    invalid settings fail before writes, all four enablement combinations work, and
    disabled cmux causes no probes, mapping mutations or duplicate registrations.
  - Specs: [Adapters](../spec/concepts/adapters.md), [config](../spec/concepts/config.md),
    [output](../spec/concepts/output-contract.md), [events](../spec/concepts/lifecycle-events.md)
  - Depends: EVENT-006
  - Serial: yes

- [ ] EVENT-008: Verify the work archive independently of adapters
  - What: Add end-to-end archive fixtures and update README, conceptual mapping and
    quickstart to lead with accumulated evidence and show optional tool integrations.
  - Verify: with zero subscribers, create notes-only and repo-backed workspaces,
    preserve evidence across close/reopen, read archived records without runtime state,
    restore worktrees and reject unsafe operations. Run the default-config regression
    suite and reconcile shared spec statuses and pending lists.
  - Specs: [Product concept](../spec/concepts/kra.md), [state](../spec/concepts/state-store.md),
    [insights](../spec/concepts/worklog-insight.md), [lifecycle](../spec/concepts/workspace-lifecycle.md)
  - Depends: EVENT-007
  - Serial: yes

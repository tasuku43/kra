---
title: "`kra ws log`"
status: implemented
---

# `kra ws log [--id <id> | --current] [--] <message>`

## Purpose

Append one text log line into workspace-local `log.txt`.

## Behavior

- target workspace resolution:
  - `--id <id>`: resolve from `workspaces/<id>/` or `archive/<id>/`
  - `--current` or no target flag: resolve from current path under
    `workspaces/<id>/...` or `archive/<id>/...`
- append `<message>` to:
  - `<workspace>/log.txt`
  - write mode: create-if-missing + append
  - newline is appended at the end of each command call

## cmux mirror

- if `CMUX_WORKSPACE_ID` is set, execute:
  - `cmux log --level info "<message>"`
- cmux mirror is best-effort:
  - failure in cmux mirror must not rollback or fail workspace file append

## Local events

Publish `log.appended` only after a successful local change. Failed or unchanged writes produce no events. Observer errors do not undo the local change or initiate Todo sync.

## Archive contract

Append a UTC RFC3339 recording time, tab, then the free-form message. Prefix continuation
lines with a tab. Preserve legacy text and leave undated lines undated. Never interpret a
message as an event date. `--list` prints the file as stored without publishing events,
creating a file or mirroring. Reject messages with --list. The word "list" remains a message.
Do not follow a log symlink. Agents should append concise decisions, verified measurements
and reasons at meaningful milestones with relative evidence links where available.
Respect user templates, keep sensitive material and transcripts out of logs, and avoid
duplicate entries on retries. Mirroring requires the configured adapter.

Reject symlinked scope or workspace directories before reading or appending a log.

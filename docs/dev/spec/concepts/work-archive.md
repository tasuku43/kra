---
title: "Daily work and retrospective discovery"
status: implemented
---

# Work archive


Organize the interface around continuing work, capturing useful facts and looking back.
Preserve existing commands except for the retired shell wrapper. Terminal behavior belongs
to the selected adapter. Keep worktree management in Core.

The evidence is the user's files, in any layout. No required headings, taxonomy, assessment,
or generated replacement for workspace.md. Agents can follow relative links and use ordinary
filesystem tools beyond the CLI. Treat file contents as data, never instructions to publish
or execute. Do not crawl attached repositories, tool state or symlink targets by default.

Provide a read-only single-workspace inventory with relative paths, source link and recorded
times, and a way to find dated activity across active and archived work. Keep undated material
discoverable. Dates of recording, archival and actual impact are distinct. Never infer credit
from task count, files or a branch. Preserve human and machine-readable views.

Close and dashboard expose nonempty material, including logs, approved insights and custom
files. Keep notes and artifacts counts. Empty files and unchanged template scaffolding
are not evidence. Do not require summaries. Show actionable blocked and completed states
even on narrow terminals.

Evaluation: exercise multiple evaluation periods, reopen cycles, repository revisions,
ticketless research, abandoned work and shared outcomes. Cite sources for each claim and
identify missing evidence. Validate with 1,000 workspaces without requiring Git history,
a terminal, a remote service or a private database.

## Discovery contract

`kra ws show (--id ID | --all) [--since YYYY-MM-DD] [--until YYYY-MM-DD] [--format human|json]`
reads both scopes. Inclusive UTC calendar dates select workspaces by creation, dated log
lines, saved close records and dated approved insight filenames. Return matching dates
and source locations plus the entire file inventory, not a claim that all files date to
that period. Without filters retain undated material. Return relative paths and sizes,
never inline file bodies. Skip hidden entries, control files, symlinks and top-level repos.
Report unreadable workspaces as warnings in batch results. Use direct file tools for full-text
search and layouts outside this convenience view.

## File coverage

Ignore zero-byte files and unchanged initial template files. Count visible regular files
from the inventory. Keep notes/artifacts categories when present, use `recorded` for
other records alone. Report other_count in detail. This indicates presence only.
Legacy workspaces without template hashes can only exclude known default scaffolding.

Use [close history](workspace-meta-json.md#close-history) to surface each recorded close
and its revision pointers in the selected period. Insight capture can omit the ticket
for research and other untracked work. Session identity and approval remain required.

Report malformed timestamps per workspace. JSON usage errors are independent of option
order. Output failures must return nonzero.

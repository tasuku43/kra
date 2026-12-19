# kra

**A personal archive of your work.**

Use `kra` to keep the context, decisions and results of each piece of work together.
Start with a question, a ticket or a project. Add Git worktrees when you need code.
When you finish, close the workspace to preserve your notes and artifacts in `archive/`.

Months later, you or an agent can trace a decision back to its evidence. For a performance
review or résumé, ask an agent to find examples in the archive, cite the relevant files
and distinguish your contribution from the team's results. No terminal session or
integration needs to be running to read the records.

> [!TIP]
> Looking for a more inventory-driven workspace tool?
> [gion](https://github.com/tasuku43/gion) may fit better if you often spin up review, issue, or reproduction environments across multiple repos and want to reconcile them safely with a declarative plan/apply flow.

## Filesystem Model (At a Glance)

`kra` is built around filesystem-based workspace management under `<KRA_ROOT>`.

### Conceptual mapping

```text
KRA_ROOT/
├── workspaces/
│   ├── research/                 # No repository required
│   │   ├── workspace.md
│   │   ├── notes/
│   │   └── artifacts/
│   └── PROJ-1234/
│       ├── workspace.md
│       ├── notes/
│       ├── artifacts/
│       └── repos/backend/        # Git worktree
└── archive/
    └── PROJ-1233/
        ├── workspace.md
        ├── notes/decision.md
        └── artifacts/result.txt
```

`<KRA_ROOT>` stores active/archived task workspaces and the root-local repo pool, while `$KRA_HOME`
(default: `~/.kra/`) stores global config and root context metadata.

- `kra ws create <ID>`: creates `<KRA_ROOT>/workspaces/<ID>/`
- `kra ws close --id <ID>`: archives to `<KRA_ROOT>/archive/<ID>/`
- `kra ws reopen --id <ID>`: moves `<ID>` from `archive/` back to `workspaces/`
- `kra ws purge --id <ID>`: permanently removes an archived workspace

## Quickstart

```sh
kra init
kra ws create TASK-1234
kra ws open --id TASK-1234
kra ws log --id TASK-1234 "Compared the two rollout options"
```

Record the choice and its rationale in `notes/`, put supporting evidence in `artifacts/`,
then run `kra ws close --id TASK-1234`. Use `kra ws reopen --id TASK-1234` to resume.
Closing preserves workspace files and removes attached worktrees after safety checks.
Keep source changes in the attached repositories.

## Optional integrations

Existing roots keep cmux discovery and automatic workspace commits by default.
Disable either independently in `<KRA_ROOT>/.kra/config.yaml` or `$KRA_HOME/config.yaml`.

```yaml
adapters:
  cmux:
    enabled: false
  git:
    auto_commit: false
```

With both disabled, single-target open uses the directory fallback and skips startup
commands. Git worktree operations and safety checks remain available. Workspace evidence
stays on disk. Arrange your own backups if you turn off snapshots.
See the [configuration guide](docs/user/guides/CONFIG.md) for precedence and scope.

When using `cmux`, `kra ws open` creates or reuses the corresponding `cmux` workspace and sends a cmux notification from that workspace. Use the notification action in cmux to jump to the workspace; `kra ws open` does not automatically steal focus. Pass `--command "<cmd>"` to send a startup command to the workspace terminal after it has opened in the workspace directory.
In single-target open, if `cmux` capabilities are unavailable, `kra` falls back to directory-open behavior; with shell integration, it can also sync parent shell `cwd`.
cmux Workspace Groups organize a KRA root and its workspaces, while `kra ws task sync` explicitly reconciles structured tasks with cmux native Todo. kra no longer creates or installs cmux Dock controls. Existing user-authored `.cmux/dock.json` files are preserved but unmanaged.
For an existing root and active workspaces, run `kra root migrate --apply` to migrate the legacy pool,
normalize existing worktree links for host/isolation use, and add missing workspace handoff files
without overwriting custom files.

For day-to-day operations (`repo add`, `ws add-repo`, `ws close`, `ws task`, `ws doc open`), see:

- `docs/user/guides/INSTALL.md`
- `docs/user/guides/COMMANDS.md`
- `docs/user/guides/CONFIG.md`
- `docs/user/guides/TASKS.md`
- `docs/user/guides/WORKSPACE_DOCS.md`

## Shell Integration (Recommended)

If you use `kra ws close` or the directory fallback path of `kra ws open`, enable shell integration to sync your parent shell `cwd`.

This prevents staying in a deleted directory after closing a workspace from inside that workspace path.

Setup and details:

- `docs/user/guides/SHELL_INTEGRATION.md`

## Core Features

### 1) Filesystem-based workspace lifecycle
Manage a task workspace through explicit state transitions (`create`, `close`, `reopen`, `purge`), while preserving task outputs in `archive/` on close.

Example:

```sh
kra ws close --id TASK-1234
```

Guide: `docs/user/guides/WORKSPACE_LIFECYCLE.md`

### 2) cmux integration
When using `cmux`, `kra ws open` creates or reuses the corresponding `cmux` workspace and sends a cmux notification from it. Follow the notification action to jump to the workspace. `kra ws close` closes mapped `cmux` workspace(s) on a best-effort basis after archive operations.
Conceptual mapping is shown in "Filesystem Model (At a Glance)".

Example:

```sh
kra ws open --id TASK-1234
```

Guide: `docs/user/guides/CMUX.md`

### 3) Per-task worktree attach/remove
Register repositories in the current root's repo pool, then attach and remove only the repositories needed per task as worktrees so each workspace keeps only the required repo context.

Example:

```sh
kra ws add-repo --id TASK-1234
```

Details:

- `docs/user/guides/REPO_WORKTREE.md`

### 4) Workspace-local task tracking
Keep structured tasks inside each workspace, update statuses with `kra ws task`, inspect them with `kra ws status`, and explicitly reconcile their state with cmux native Todo using `kra ws task sync`.

Example:

```sh
kra ws task add --current --title "Draft docs"
kra ws task status --current TASK-001 doing
```

Guide: `docs/user/guides/TASKS.md`

### 5) Markdown docs viewer for workspace notes
Open workspace-local Markdown in the `cmux` Markdown viewer and keep related documents collected into one docs pane slot per workspace.

Example:

```sh
kra ws doc open --current notes/
```

Guide: `docs/user/guides/WORKSPACE_DOCS.md`

## Installation

### Homebrew (stable releases)

```sh
brew tap tasuku43/tap
brew install kra
```

### mise

`mise` can install `kra` from GitHub Releases.

```sh
# pin a version
mise use -g github:tasuku43/kra@v0.1.0

# track latest
mise use -g github:tasuku43/kra@latest
```

Verify:

- `kra version` (or `kra --version`)

### GitHub Releases (manual)

1. Download the archive for your OS/arch from GitHub Releases.
2. Extract it and place `kra` on your `PATH`.
3. Verify with `kra version` (or `kra --version`).

### Build from source

Requirements:

- Go 1.24+
- Git

```sh
go build -o kra ./cmd/kra
./kra version
```

### Jira setup (optional)

Ticket providers are designed to be extensible; current documented support is Jira.

You can always create a workspace with a plain ID:

```sh
kra ws create TASK-1234
```

To create/import from Jira (`kra ws create --jira <ticket-url>`, `kra ws import jira`), configure:

- base URL:
  - `KRA_JIRA_BASE_URL`, or
  - `.kra/config.yaml` / `~/.kra/config.yaml` -> `integration.jira.base_url`
- credentials (env-only):
  - `KRA_JIRA_EMAIL`
  - `KRA_JIRA_API_TOKEN`

Then choose one of these entry points:

```sh
# Single issue -> one workspace
kra ws create --jira https://jira.example.com/browse/PROJ-123

# Config-first import (defaults in config.yaml -> flags can be omitted)
kra ws import jira

# Multiple issues -> plan/apply import
kra ws import jira --sprint --space PROJ
# or
kra ws import jira --jql "project = PROJ AND statusCategory != Done"
```

Details:

- `docs/user/guides/COMMANDS.md`
- `docs/user/guides/CONFIG.md`

## Documentation

- Install guide: `docs/user/guides/INSTALL.md`
- Command reference: `docs/user/guides/COMMANDS.md`
- Config guide: `docs/user/guides/CONFIG.md`
- Workspace lifecycle guide: `docs/user/guides/WORKSPACE_LIFECYCLE.md`
- cmux integration guide: `docs/user/guides/CMUX.md`
- Workspace task guide: `docs/user/guides/TASKS.md`
- Workspace docs viewer guide: `docs/user/guides/WORKSPACE_DOCS.md`
- Shell integration guide: `docs/user/guides/SHELL_INTEGRATION.md`
- Repo/worktree guide: `docs/user/guides/REPO_WORKTREE.md`
- Automation JSON guide: `docs/user/guides/AUTOMATION_JSON.md`
- Docs index: `docs/README.md`
- Developer specs (implementation contracts): `docs/dev/spec/README.md`

## Project Meta

- Contributing: `CONTRIBUTING.md`
- Support: `SUPPORT.md`
- Security: `SECURITY.md`
- Code of Conduct: `CODE_OF_CONDUCT.md`
- License: `LICENSE`
- Maintainer: `@tasuku43`

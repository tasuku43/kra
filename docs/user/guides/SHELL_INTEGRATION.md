---
title: "Shell completion and migration"
status: implemented
---

# Shell completion and migration

Remove any old `kra shell init` invocation from your shell startup file and restart
the shell. No action file is read or written. Only the terminal adapter opens workspaces.
Without one, use the returned directory path. Leave a workspace before closing it
or removing its worktree, since kra cannot move the calling shell.

For completion only, use the line for your shell.

```sh
source <(kra shell completion zsh)
source <(kra shell completion bash)
kra shell completion fish | source
```

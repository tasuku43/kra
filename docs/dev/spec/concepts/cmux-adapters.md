---
title: "Version-specific cmux adapters"
status: implemented
---

# Version-specific cmux adapters

Users select `cmux` once. The cmux integration selects the compatible implementation
for the running cmux version. A release that changes a request, response, retry guarantee
or side effect can ship a separate adapter without changing Core or its event contract.
Compatible patch releases may share an implementation.

```text
Core hook / explicit capability request
  -> cmux integration (one registration, shared mapping and policy)
     -> resolver (runtime version when available + advertised methods + safe probes)
        -> one compatible adapter per operation
           -> cmux CLI / socket
```

## Ownership

- The integration owns [mapping](cmux-mapping.md), title policy, target identity,
  locking, error translation and the decision to compensate. Version adapters implement
  typed operations, encode wire arguments, decode replies and expose supported guarantees.
  Keep raw payloads and release checks out of Core, CLI handlers and event schemas.
- Keep a registry of supported release ranges or exact versions, required methods,
  compatible operation families and contract fixtures. Add a version-specific entry
  when behavior diverges. Do not duplicate the entire workflow for a single changed call.
- The installed CLI version, connected runtime version, on-disk mapping schema and event
  schema are separate. Never infer runtime compatibility from the mapping version or
  assume the local CLI and remote runtime are identical.

## Resolution before side effects

1. Skip discovery entirely when disabled. Otherwise identify the target runtime and
   inspect its capabilities. Use a trustworthy runtime version when exposed. The current
   client reads a method list, so a version string cannot be a universal prerequisite.
2. For the requested operation prefer a compatible exact-version entry, then a matching
   release range, then a method-compatible baseline. Reject ambiguous entries of equal
   priority. Required methods must still be present or confirmed by a documented
   read-only probe. Never assume a higher version implies support.
3. For unknown versions use only operations with a verified compatible contract.
   If identical method names hide incompatible semantics and the version cannot be
   established, mark that capability unavailable. Apply the existing operation-specific
   fallback or error before writing. Do not trial a mutating call to detect a version.
4. Pin the selection for the operation, including retries and compensation. Never switch
   implementations after a failed or uncertain write. Preserve the original create
   operation ID on permitted retries. Re-resolve on a new invocation or different runtime.
   Debug output may include detected version, selected adapter and reason, never payloads.

## Initial compatibility cases

| Runtime evidence | Expected behavior |
| --- | --- |
| Base open methods and all [group methods](cmux-workspace-groups.md) | Group-aware adapter for root and workspace open, including direct cwd at creation |
| Base open methods, incomplete group support | Legacy ungrouped adapter with warning, preserving startup cwd and command order |
| Missing base open methods | Existing single-target directory fallback or multi-target error |
| cmux v0.64.22 with unadvertised Todo list | Preserve the [read-only list probe and pre-write checks](cmux-todo-reconcile.md). Never infer Todo support from groups |
| Missing Markdown capability | Fail explicit [document open](../commands/ws/doc/open.md) without disabling workspace open |

For grouped child creation and anchor repair, v0.64.22 supports one retry with the
same operation ID. Preserve the existing group contract for method-only capability
responses that omit runtime version. A reported but unrecognized release gets a
single attempt until its idempotency guarantee is verified. Notify the caller of
uncertain results with the operation ID. Never retry through the legacy adapter.

These cases describe compatibility evidence, not guessed release cutoffs. Require fixtures
for each declared release boundary, overlapping matches, unknown/missing versions,
partial capabilities and a lost create response. Run the same behavioral suite against
each compatible implementation. Verify exactly one launch, no duplicate command delivery,
mapping reuse across upgrades and no downgrade retry after a write.

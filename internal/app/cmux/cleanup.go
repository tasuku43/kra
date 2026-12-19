package cmux

import (
	"context"
	"strings"

	"github.com/tasuku43/kra/internal/cmuxmap"
)

type CloseClient interface {
	CloseWorkspace(context.Context, string) error
}

func CloseMapped(ctx context.Context, newClient func() CloseClient, root string, workspaceID string, debugf func(string, ...any)) {
	store := cmuxmap.NewStore(root)
	releaseLock, err := store.AcquireLock(ctx)
	if err != nil {
		if debugf != nil {
			debugf("ws close cmux mapping lock skipped workspace=%s err=%v", workspaceID, err)
		}
		return
	}
	defer releaseLock()
	mapping, err := store.Load()
	if err != nil {
		if debugf != nil {
			debugf("ws close cmux mapping load skipped workspace=%s err=%v", workspaceID, err)
		}
		return
	}
	ws, ok := mapping.Workspaces[workspaceID]
	if !ok || len(ws.Entries) == 0 {
		changed := false
		if ok {
			delete(mapping.Workspaces, workspaceID)
			changed = true
		}
		if _, hasTodoBase := mapping.Todos[workspaceID]; hasTodoBase {
			delete(mapping.Todos, workspaceID)
			changed = true
		}
		if changed {
			if err := store.Save(mapping); err != nil && debugf != nil {
				debugf("ws close stale cmux mapping cleanup skipped workspace=%s err=%v", workspaceID, err)
			}
		}
		return
	}
	client := newClient()
	if client == nil {
		if debugf != nil {
			debugf("ws close cmux close skipped workspace=%s err=nil client", workspaceID)
		}
		return
	}

	nonRecoverableErr := false
	for _, entry := range ws.Entries {
		cmuxWorkspaceID := strings.TrimSpace(entry.CMUXWorkspaceID)
		if cmuxWorkspaceID == "" {
			continue
		}
		if err := client.CloseWorkspace(ctx, cmuxWorkspaceID); err != nil {
			if isCMUXWorkspaceNotFoundError(err) {
				if debugf != nil {
					debugf("ws close cmux workspace already absent workspace=%s cmux=%s", workspaceID, cmuxWorkspaceID)
				}
				continue
			}
			nonRecoverableErr = true
			if debugf != nil {
				debugf("ws close cmux workspace close failed workspace=%s cmux=%s err=%v", workspaceID, cmuxWorkspaceID, err)
			}
			continue
		}
		if debugf != nil {
			debugf("ws close cmux workspace closed workspace=%s cmux=%s", workspaceID, cmuxWorkspaceID)
		}
	}
	if nonRecoverableErr {
		if debugf != nil {
			debugf("ws close cmux mapping kept due close errors workspace=%s", workspaceID)
		}
		return
	}

	delete(mapping.Workspaces, workspaceID)
	delete(mapping.Todos, workspaceID)
	if err := store.Save(mapping); err != nil && debugf != nil {
		debugf("ws close cmux mapping save skipped workspace=%s err=%v", workspaceID, err)
	}
}

func isCMUXWorkspaceNotFoundError(err error) bool {
	msg := strings.ToLower(strings.TrimSpace(err.Error()))
	if msg == "" {
		return false
	}
	return strings.Contains(msg, "not found") || strings.Contains(msg, "not_found") || strings.Contains(msg, "unknown workspace")
}

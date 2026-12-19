package cmux

import (
	"context"
	"fmt"
	"strings"

	"github.com/tasuku43/kra/internal/cmuxmap"
	"github.com/tasuku43/kra/internal/infra/cmuxctl"
)

type workspaceAdapter interface {
	create(context.Context, Client, OpenTarget, string, *cmuxmap.GroupMapping) (id, handle, code, message string)
}
type legacyAdapter struct{}
type groupedAdapter struct{}

func resolveWorkspaceAdapter(caps cmuxctl.Capabilities) (workspaceAdapter, error) {
	if !supportsWorkspaceGroups(caps) {
		return legacyAdapter{}, nil
	}
	// v0.64.22 and method-compatible runtimes share the atomic create contract.
	v := cmuxctl.Release{0, 64, 22}
	return cmuxctl.Resolve(caps,
		cmuxctl.Contract[workspaceAdapter]{Min: v, Max: v, Methods: requiredWorkspaceGroupMethods, Adapter: groupedAdapter{}},
		cmuxctl.Contract[workspaceAdapter]{Methods: requiredWorkspaceGroupMethods, Adapter: groupedAdapter{}})
}

func (groupedAdapter) create(ctx context.Context, client Client, target OpenTarget, cmuxTitle string, group *cmuxmap.GroupMapping) (cmuxWorkspaceID, createdWorkspaceID, code, msg string) {
	creator, ok := client.(workspaceOptionsClient)
	if !ok {
		return "", createdWorkspaceID, "cmux_create_failed", "atomic cmux workspace create is unavailable"
	}
	created, err := createWorkspaceWithIdempotencyRetry(ctx, creator, cmuxctl.WorkspaceCreateOptions{
		OperationID:    newOperationID(),
		Title:          cmuxTitle,
		CWD:            target.WorkspacePath,
		Focus:          false,
		WindowID:       group.CMUXWindowID,
		GroupID:        group.CMUXGroupID,
		GroupPlacement: "end",
	})
	if err != nil {
		return "", createdWorkspaceID, "cmux_create_failed", fmt.Sprintf("create grouped cmux workspace: %v", err)
	}
	createdWorkspaceID = chooseWorkspaceCreateHandle(created)
	cmuxWorkspaceID = strings.TrimSpace(created.WorkspaceID)
	if cmuxWorkspaceID == "" {
		return "", createdWorkspaceID, "cmux_create_failed", "create grouped cmux workspace: response omitted stable workspace id"
	}
	if !workspaceCreateResultMatchesGroup(created, group.CMUXGroupID) {
		returnedGroup := firstNonEmpty(created.GroupID, created.GroupRef, "<empty>")
		return "", createdWorkspaceID, "cmux_group_setup_failed", fmt.Sprintf("created cmux workspace joined unexpected group %s (wanted %s)", returnedGroup, group.CMUXGroupID)
	}
	if created.WindowID != "" && group.CMUXWindowID != "" && strings.TrimSpace(created.WindowID) != strings.TrimSpace(group.CMUXWindowID) {
		return "", createdWorkspaceID, "cmux_group_setup_failed", fmt.Sprintf("created cmux workspace joined unexpected window %s (wanted %s)", created.WindowID, group.CMUXWindowID)
	}
	return cmuxWorkspaceID, createdWorkspaceID, "", ""
}

func (legacyAdapter) create(ctx context.Context, client Client, target OpenTarget, cmuxTitle string, group *cmuxmap.GroupMapping) (cmuxWorkspaceID, createdWorkspaceID, code, msg string) {
	var err error

	cmuxWorkspaceID, err = client.CreateWorkspaceWithCommand(ctx, workspaceCDCommand(target.WorkspacePath))
	if err != nil {
		return "", createdWorkspaceID, "cmux_create_failed", fmt.Sprintf("create cmux workspace: %v", err)
	}
	createdWorkspaceID = cmuxWorkspaceID
	if err := client.RenameWorkspace(ctx, cmuxWorkspaceID, cmuxTitle); err != nil {
		return "", createdWorkspaceID, "cmux_rename_failed", fmt.Sprintf("rename cmux workspace: %v", err)
	}
	return cmuxWorkspaceID, createdWorkspaceID, "", ""
}

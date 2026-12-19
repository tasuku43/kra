package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	appcmux "github.com/tasuku43/kra/internal/app/cmux"
	"github.com/tasuku43/kra/internal/app/lifecycle"
	appopen "github.com/tasuku43/kra/internal/app/open"
	"github.com/tasuku43/kra/internal/cmuxmap"
	"github.com/tasuku43/kra/internal/infra/cmuxctl"
	"github.com/tasuku43/kra/internal/infra/paths"
)

type cmuxOpenClient interface {
	Capabilities(ctx context.Context) (cmuxctl.Capabilities, error)
	CreateWorkspaceWithCommand(ctx context.Context, command string) (string, error)
	CloseWorkspace(ctx context.Context, workspace string) error
	RenameWorkspace(ctx context.Context, workspace string, title string) error
	SelectWorkspace(ctx context.Context, workspace string) error
	Notify(ctx context.Context, opts cmuxctl.NotifyOptions) error
	SendText(ctx context.Context, workspace string, surface string, text string) error
	ListPanes(ctx context.Context, workspace string) ([]cmuxctl.Pane, error)
	ListWorkspaces(ctx context.Context) ([]cmuxctl.Workspace, error)
	Identify(ctx context.Context, workspace string, surface string) (map[string]any, error)
}

var newCMUXOpenClient = func() cmuxOpenClient { return cmuxctl.NewClient() }
var newCMUXMapStore = func(root string) appcmux.MappingStore { return cmuxmap.NewStore(root) }

func (c *CLI) runWSOpenRuntime(args []string) int {
	outputFormat := "human"
	multi := false
	all := false
	concurrency := 1
	concurrencyExplicit := false
	openCommand := ""
	targetIDs := make([]string, 0, 4)
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "-h", "--help", "help":
			c.printWSOpenUsage(c.Out)
			return exitOK
		case "--multi-select":
			multi = true
			args = args[1:]
		case "--all":
			all = true
			multi = true
			args = args[1:]
		case "--format":
			if len(args) < 2 {
				fmt.Fprintln(c.Err, "--format requires a value")
				c.printWSOpenUsage(c.Err)
				return exitUsage
			}
			outputFormat = strings.TrimSpace(args[1])
			args = args[2:]
		case "--concurrency":
			if len(args) < 2 {
				fmt.Fprintln(c.Err, "--concurrency requires a value")
				c.printWSOpenUsage(c.Err)
				return exitUsage
			}
			n, perr := parseIntArg(strings.TrimSpace(args[1]), "--concurrency")
			if perr != nil {
				fmt.Fprintln(c.Err, perr.Error())
				c.printWSOpenUsage(c.Err)
				return exitUsage
			}
			concurrency = n
			concurrencyExplicit = true
			args = args[2:]
		case "--command":
			if len(args) < 2 {
				fmt.Fprintln(c.Err, "--command requires a value")
				c.printWSOpenUsage(c.Err)
				return exitUsage
			}
			openCommand = strings.TrimSpace(args[1])
			args = args[2:]
		case "--workspace":
			if len(args) < 2 {
				fmt.Fprintln(c.Err, "--workspace requires a value")
				c.printWSOpenUsage(c.Err)
				return exitUsage
			}
			targetIDs = append(targetIDs, strings.TrimSpace(args[1]))
			args = args[2:]
		default:
			if strings.HasPrefix(args[0], "--format=") {
				outputFormat = strings.TrimSpace(strings.TrimPrefix(args[0], "--format="))
				args = args[1:]
				continue
			}
			if strings.HasPrefix(args[0], "--workspace=") {
				targetIDs = append(targetIDs, strings.TrimSpace(strings.TrimPrefix(args[0], "--workspace=")))
				args = args[1:]
				continue
			}
			if strings.HasPrefix(args[0], "--concurrency=") {
				n, perr := parseIntArg(strings.TrimSpace(strings.TrimPrefix(args[0], "--concurrency=")), "--concurrency")
				if perr != nil {
					fmt.Fprintln(c.Err, perr.Error())
					c.printWSOpenUsage(c.Err)
					return exitUsage
				}
				concurrency = n
				concurrencyExplicit = true
				args = args[1:]
				continue
			}
			if strings.HasPrefix(args[0], "--command=") {
				openCommand = strings.TrimSpace(strings.TrimPrefix(args[0], "--command="))
				args = args[1:]
				continue
			}
			fmt.Fprintf(c.Err, "unknown flag for ws open: %q\n", args[0])
			c.printWSOpenUsage(c.Err)
			return exitUsage
		}
	}
	switch outputFormat {
	case "human", "json":
	default:
		fmt.Fprintf(c.Err, "unsupported --format: %q (supported: human, json)\n", outputFormat)
		c.printWSOpenUsage(c.Err)
		return exitUsage
	}
	if len(args) > 1 {
		fmt.Fprintf(c.Err, "unexpected args for ws open: %q\n", strings.Join(args[1:], " "))
		c.printWSOpenUsage(c.Err)
		return exitUsage
	}
	if len(args) == 1 {
		targetIDs = append(targetIDs, strings.TrimSpace(args[0]))
	}
	targetIDs = dedupeNonEmpty(targetIDs)
	if concurrency < 1 {
		return c.writeWSOpenError(outputFormat, "invalid_argument", "", "--concurrency must be >= 1", exitUsage)
	}
	if concurrency > 1 && !multi {
		return c.writeWSOpenError(outputFormat, "invalid_argument", "", "--concurrency requires --multi-select", exitUsage)
	}
	if all && len(targetIDs) > 0 {
		return c.writeWSOpenError(outputFormat, "invalid_argument", "", "--all cannot be used with explicit targets", exitUsage)
	}
	if !multi && len(targetIDs) > 1 {
		return c.writeWSOpenError(outputFormat, "invalid_argument", "", "multiple targets require --multi-select", exitUsage)
	}
	if multi && !all && len(targetIDs) == 0 && outputFormat == "json" {
		return c.writeWSOpenError(outputFormat, "non_interactive_selection_required", "", "open --multi-select requires explicit targets in --format json mode", exitUsage)
	}
	for _, workspaceID := range targetIDs {
		if err := validateWorkspaceID(workspaceID); err != nil {
			return c.writeWSOpenError(outputFormat, "invalid_argument", workspaceID, fmt.Sprintf("invalid workspace id: %v", err), exitUsage)
		}
	}
	workspaceHint := ""
	if len(targetIDs) == 1 {
		workspaceHint = targetIDs[0]
	}

	wd, err := os.Getwd()
	if err != nil {
		return c.writeWSOpenError(outputFormat, "internal_error", workspaceHint, fmt.Sprintf("get working dir: %v", err), exitError)
	}
	root, err := paths.ResolveExistingRoot(wd)
	if err != nil {
		return c.writeWSOpenError(outputFormat, "internal_error", workspaceHint, fmt.Sprintf("resolve KRA_ROOT: %v", err), exitError)
	}
	if err := c.ensureDebugLog(root, "ws-open"); err != nil {
		return c.writeWSOpenError(outputFormat, "internal_error", workspaceHint, fmt.Sprintf("enable debug logging: %v", err), exitError)
	}
	c.debugf("run ws open targets=%v multi=%t all=%t concurrency=%d format=%s command_set=%t", targetIDs, multi, all, concurrency, outputFormat, openCommand != "")

	if len(targetIDs) == 0 {
		if outputFormat == "json" {
			if !all {
				return c.writeWSOpenError(outputFormat, "invalid_argument", "", "workspace id is required in --format json mode", exitUsage)
			}
		}
		if all {
			allIDs, listErr := listWorkspaceIDsByStatus(context.Background(), root, "active")
			if listErr != nil {
				return c.writeWSOpenError(outputFormat, "workspace_not_found", "", fmt.Sprintf("list workspaces: %v", listErr), exitError)
			}
			if len(allIDs) == 0 {
				return c.writeWSOpenError(outputFormat, "workspace_not_found", "", "no active workspaces available", exitError)
			}
			targetIDs = allIDs
		} else {
			selectedIDs, selErr := c.selectWorkspacesForWSOpen(root, multi)
			if selErr != nil {
				return c.writeWSOpenError(outputFormat, "workspace_not_found", "", selErr.Error(), exitError)
			}
			targetIDs = selectedIDs
		}
	}
	if all {
		concurrency = 1
	} else if multi && !concurrencyExplicit {
		concurrency = defaultWSOpenConcurrency(len(targetIDs))
	}

	targets := make([]appopen.Target, 0, len(targetIDs))
	preFailures := make([]wsOpenFailure, 0)
	for _, id := range targetIDs {
		target, code, msg := resolveWSOpenTarget(root, id)
		if code != "" {
			if multi && concurrency > 1 {
				preFailures = append(preFailures, wsOpenFailure{
					WorkspaceID: id,
					Code:        code,
					Message:     msg,
				})
				continue
			}
			return c.writeWSOpenError(outputFormat, code, id, msg, exitError)
		}
		targets = append(targets, target)
	}
	if len(targets) == 0 && len(preFailures) > 0 {
		return c.writeWSOpenResult(outputFormat, multi, nil, preFailures)
	}

	var scope []string
	// Any batch member may fail. Only a single target is guaranteed to be
	// in scope whenever a commit takes place. An empty allowlist requires a clean index.
	if len(targets) == 1 {
		scope = []string{filepath.Join("workspaces", targets[0].WorkspaceID, workspaceMetaFilename)}
	}
	if c.tools.open != nil {
		if err := c.preflightSnapshot(context.Background(), root, scope...); err != nil {
			if len(targets) > 1 {
				err = fmt.Errorf("opening multiple workspaces with auto-commit requires a clean Git index: %w", err)
			}
			return c.writeWSOpenError(outputFormat, "snapshot_preflight_failed", workspaceHint, err.Error(), exitError)
		}
	}
	out := c.openService().Run(context.Background(), appopen.Request{Root: root, Targets: targets, Concurrency: concurrency, Multi: multi, Command: openCommand})
	if out.Code != "" {
		return c.writeWSOpenError(outputFormat, out.Code, workspaceHint, out.Message, exitError)
	}
	if out.Fallback != "" {
		if len(preFailures) > 0 {
			failures := append(preFailures, wsOpenFailure{WorkspaceID: targets[0].WorkspaceID, Code: "opener_unavailable", Message: out.Fallback})
			return c.writeWSOpenResult(outputFormat, multi, nil, failures)
		}
		return c.writeWSOpenPathFallback(outputFormat, targets[0], out.Fallback)
	}
	return c.writeWSOpenResult(outputFormat, multi, out.Results, append(out.Failures, preFailures...))
}

func (c *CLI) writeWSOpenPathFallback(format string, target appopen.Target, trimmedReason string) int {
	if format == "json" {
		_ = writeCLIJSON(c.Out, cliJSONResponse{
			OK:          true,
			Action:      "ws.open",
			WorkspaceID: target.WorkspaceID,
			Result: map[string]any{
				"kra_workspace_id":   target.WorkspaceID,
				"kra_workspace_path": target.WorkspacePath,
				"mode":               "path-resolved",
				"cwd_synced":         false,
				"runtime_available":  false,
				"fallback_reason":    trimmedReason, "command_executed": false,
			},
		})
		return exitOK
	}

	useColor := writerSupportsColor(c.Out)
	body := []string{
		fmt.Sprintf("%s%s", uiIndent, styleSuccess("Path resolved (no terminal opened)", useColor)),
		fmt.Sprintf("%s%s %s: %s", uiIndent, styleMuted("•", useColor), styleMuted("mode", useColor), "path-resolved"),
		fmt.Sprintf("%s%s %s: %s", uiIndent, styleMuted("•", useColor), styleAccent("kra", useColor), target.WorkspaceID),
		fmt.Sprintf("%s%s %s: %s", uiIndent, styleMuted("•", useColor), styleMuted("path", useColor), target.WorkspacePath),
		fmt.Sprintf("%s%s %s: %s", uiIndent, styleMuted("•", useColor), styleMuted("note", useColor), trimmedReason),
	}
	printSection(c.Out, renderResultTitle(useColor), body, sectionRenderOptions{
		blankAfterHeading: false,
		trailingBlank:     true,
	})
	return exitOK
}

func commitWSOpenMetadata(ctx context.Context, events []lifecycle.Envelope) (string, error) {
	if len(events) == 0 {
		return "", nil
	}
	paths := make([]string, len(events))
	for i, e := range events {
		paths[i] = filepath.Join(e.After, workspaceMetaFilename)
	}
	message := "open: " + events[0].WorkspaceID
	if len(events) > 1 {
		message = fmt.Sprintf("open: %d workspaces", len(events))
	}
	return commitSnapshot(ctx, events[0].Root, message, paths, false, nil)
}

type wsOpenResult = appopen.Item
type wsOpenFailure = appopen.Failure

func resolveWSOpenTarget(root string, workspaceID string) (appopen.Target, string, string) {
	wsPath := filepath.Join(root, "workspaces", workspaceID)
	fi, err := os.Stat(wsPath)
	if err != nil || !fi.IsDir() {
		return appopen.Target{}, "workspace_not_found", fmt.Sprintf("workspace not found: %s", workspaceID)
	}
	title := ""
	if meta, err := loadWorkspaceMetaFile(wsPath); err == nil {
		title = strings.TrimSpace(meta.Workspace.Title)
	}
	return appopen.Target{
		WorkspaceID:   workspaceID,
		WorkspacePath: wsPath,
		Title:         title,
	}, "", ""
}

func (c *CLI) writeWSOpenResult(format string, multi bool, results []wsOpenResult, failures []wsOpenFailure) int {
	if format == "json" {
		if !multi && len(results) == 1 && len(failures) == 0 {
			result := results[0]
			_ = writeCLIJSON(c.Out, cliJSONResponse{
				OK:          true,
				Action:      "ws.open",
				WorkspaceID: result.WorkspaceID,
				Result: map[string]any{
					"kra_workspace_id":   result.WorkspaceID,
					"kra_workspace_path": result.WorkspacePath,
					"cmux_workspace_id":  result.RuntimeID,
					"ordinal":            result.Ordinal,
					"title":              result.Title,
					"cwd_synced":         false,
					"reused_existing":    result.ReusedExisting,
					"command":            result.Command,
					"command_executed":   result.CommandExecuted,
					"group_warning":      result.GroupWarning,
				},
			})
			return exitOK
		}
		successes := make([]map[string]any, 0, len(results))
		for _, result := range results {
			successes = append(successes, map[string]any{
				"kra_workspace_id":   result.WorkspaceID,
				"kra_workspace_path": result.WorkspacePath,
				"cmux_workspace_id":  result.RuntimeID,
				"ordinal":            result.Ordinal,
				"title":              result.Title,
				"cwd_synced":         false,
				"reused_existing":    result.ReusedExisting,
				"command":            result.Command,
				"command_executed":   result.CommandExecuted,
			})
		}
		failureItems := make([]map[string]any, 0, len(failures))
		for _, fail := range failures {
			failureItems = append(failureItems, map[string]any{
				"kra_workspace_id": fail.WorkspaceID,
				"code":             fail.Code,
				"message":          fail.Message,
			})
		}
		payload := cliJSONResponse{
			OK:     len(failures) == 0,
			Action: "ws.open",
			Result: map[string]any{
				"count":         len(successes) + len(failureItems),
				"succeeded":     len(successes),
				"failed":        len(failureItems),
				"items":         successes,
				"failures":      failureItems,
				"group_warning": firstWSOpenGroupWarning(results),
			},
		}
		if len(failures) > 0 {
			payload.Error = &cliJSONError{
				Code:    "partial_failure",
				Message: "some workspaces failed to open",
			}
			_ = writeCLIJSON(c.Out, payload)
			return exitError
		}
		_ = writeCLIJSON(c.Out, payload)
		return exitOK
	}

	if !multi && len(results) == 1 && len(failures) == 0 {
		result := results[0]
		useColor := writerSupportsColor(c.Out)
		body := []string{
			fmt.Sprintf("%s%s", uiIndent, styleSuccess("Opened 1 / 1", useColor)),
			fmt.Sprintf("%s%s %s: %s", uiIndent, styleMuted("•", useColor), styleMuted("mode", useColor), map[bool]string{true: "reused", false: "created"}[result.ReusedExisting]),
			fmt.Sprintf("%s%s %s: %s", uiIndent, styleMuted("•", useColor), styleAccent("kra", useColor), result.WorkspaceID),
			fmt.Sprintf("%s%s %s: %s", uiIndent, styleMuted("•", useColor), styleAccent("runtime", useColor), result.RuntimeID),
			fmt.Sprintf("%s%s %s: %s", uiIndent, styleMuted("•", useColor), styleMuted("title", useColor), result.Title),
			fmt.Sprintf("%s%s %s: %s", uiIndent, styleMuted("•", useColor), styleMuted("path", useColor), result.WorkspacePath),
		}
		if strings.TrimSpace(result.Command) != "" {
			body = append(body, fmt.Sprintf("%s%s %s: %t", uiIndent, styleMuted("•", useColor), styleMuted("command_executed", useColor), result.CommandExecuted))
		}
		if strings.TrimSpace(result.GroupWarning) != "" {
			body = append(body, fmt.Sprintf("%s%s %s", uiIndent, styleWarn("warning:", useColor), result.GroupWarning))
		}
		printSection(c.Out, renderResultTitle(useColor), body, sectionRenderOptions{
			blankAfterHeading: false,
			trailingBlank:     true,
		})
		return exitOK
	}
	useColor := writerSupportsColor(c.Out)
	body := []string{
		fmt.Sprintf("%s%s %d / %d", uiIndent, styleSuccess("Opened", useColor), len(results), len(results)+len(failures)),
	}
	sort.Slice(results, func(i, j int) bool { return results[i].WorkspaceID < results[j].WorkspaceID })
	for _, result := range results {
		body = append(body, fmt.Sprintf("%s%s %s => %s", uiIndent, styleSuccess("✔", useColor), result.WorkspaceID, result.RuntimeID))
		body = append(body, fmt.Sprintf("%s%s %s", uiIndent+uiIndent, styleMuted("mode:", useColor), map[bool]string{true: "reused", false: "created"}[result.ReusedExisting]))
		body = append(body, fmt.Sprintf("%s%s %s", uiIndent+uiIndent, styleMuted("title:", useColor), result.Title))
		body = append(body, fmt.Sprintf("%s%s %s", uiIndent+uiIndent, styleMuted("cwd:", useColor), result.WorkspacePath))
		if strings.TrimSpace(result.Command) != "" {
			body = append(body, fmt.Sprintf("%s%s %t", uiIndent+uiIndent, styleMuted("command_executed:", useColor), result.CommandExecuted))
		}
	}
	if warning := firstWSOpenGroupWarning(results); warning != "" {
		body = append(body, fmt.Sprintf("%s%s %s", uiIndent, styleWarn("warning:", useColor), warning))
	}
	if len(failures) > 0 {
		body = append(body, fmt.Sprintf("%s%s %d", uiIndent, styleWarn("failed:", useColor), len(failures)))
		for _, fail := range failures {
			body = append(body, fmt.Sprintf("%s%s %s (%s)", uiIndent, styleWarn("•", useColor), fail.WorkspaceID, fail.Code))
		}
	}
	printSection(c.Out, renderResultTitle(useColor), body, sectionRenderOptions{
		blankAfterHeading: false,
		trailingBlank:     true,
	})
	for _, fail := range failures {
		fmt.Fprintf(c.Err, "ws open (%s): %s\n", fail.WorkspaceID, fail.Message)
	}
	if len(failures) > 0 {
		return exitError
	}
	return exitOK
}

func firstWSOpenGroupWarning(results []wsOpenResult) string {
	for _, result := range results {
		if warning := strings.TrimSpace(result.GroupWarning); warning != "" {
			return warning
		}
	}
	return ""
}

func markWSOpenResultsInProgress(root string, results []wsOpenResult, now int64) error {
	for _, result := range results {
		if err := markWorkspaceInProgress(root, result.WorkspaceID, now); err != nil {
			return err
		}
	}
	return nil
}

func markWorkspaceInProgress(root string, workspaceID string, now int64) error {
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		return nil
	}
	wsPath := filepath.Join(root, "workspaces", workspaceID)
	if _, err := setWorkspaceMetaWorkState(wsPath, workspaceWorkStateInProgress, now); err != nil {
		if os.IsNotExist(err) || strings.Contains(err.Error(), workspaceMetaFilename) {
			return nil
		}
		return err
	}
	return nil
}

func parseIntArg(raw string, name string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, fmt.Errorf("%s requires a value", name)
	}
	n := 0
	for _, r := range raw {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("%s must be an integer", name)
		}
		n = n*10 + int(r-'0')
	}
	if n < 1 {
		return 0, fmt.Errorf("%s must be >= 1", name)
	}
	return n, nil
}

func defaultWSOpenConcurrency(targetCount int) int {
	if targetCount <= 1 {
		return 1
	}
	workerLimit := runtime.GOMAXPROCS(0)
	if workerLimit < 2 {
		workerLimit = 2
	}
	if targetCount < workerLimit {
		return targetCount
	}
	return workerLimit
}

func dedupeNonEmpty(ids []string) []string {
	out := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func (c *CLI) selectWorkspacesForWSOpen(root string, multi bool) ([]string, error) {
	candidates, err := listWorkspaceCandidatesByStatus(context.Background(), root, "active")
	if err != nil {
		return nil, fmt.Errorf("list workspaces: %w", err)
	}
	if len(candidates) == 0 {
		return nil, fmt.Errorf("no active workspaces available")
	}
	if multi {
		ids, err := c.promptWorkspaceSelector("active", "open", candidates)
		if err != nil {
			return nil, err
		}
		return dedupeNonEmpty(ids), nil
	}
	ids, err := c.promptWorkspaceSelectorSingle("active", "open", candidates)
	if err != nil {
		return nil, err
	}
	if len(ids) != 1 {
		return nil, fmt.Errorf("ws open requires exactly one workspace selected")
	}
	return []string{strings.TrimSpace(ids[0])}, nil
}

type wsOpenClientAdapter struct {
	inner cmuxOpenClient
}

func (a wsOpenClientAdapter) Capabilities(ctx context.Context) (cmuxctl.Capabilities, error) {
	return a.inner.Capabilities(ctx)
}

func (a wsOpenClientAdapter) CreateWorkspaceWithCommand(ctx context.Context, command string) (string, error) {
	return a.inner.CreateWorkspaceWithCommand(ctx, command)
}

func (a wsOpenClientAdapter) CloseWorkspace(ctx context.Context, workspace string) error {
	return a.inner.CloseWorkspace(ctx, workspace)
}

func (a wsOpenClientAdapter) RenameWorkspace(ctx context.Context, workspace string, title string) error {
	return a.inner.RenameWorkspace(ctx, workspace, title)
}

func (a wsOpenClientAdapter) SelectWorkspace(ctx context.Context, workspace string) error {
	return a.inner.SelectWorkspace(ctx, workspace)
}

func (a wsOpenClientAdapter) Notify(ctx context.Context, opts cmuxctl.NotifyOptions) error {
	return a.inner.Notify(ctx, opts)
}

func (a wsOpenClientAdapter) SendText(ctx context.Context, workspace string, surface string, text string) error {
	return a.inner.SendText(ctx, workspace, surface, text)
}

func (a wsOpenClientAdapter) ListPanes(ctx context.Context, workspace string) ([]cmuxctl.Pane, error) {
	return a.inner.ListPanes(ctx, workspace)
}

func (a wsOpenClientAdapter) ListWorkspaces(ctx context.Context) ([]cmuxctl.Workspace, error) {
	return a.inner.ListWorkspaces(ctx)
}

func (a wsOpenClientAdapter) Identify(ctx context.Context, workspace string, surface string) (map[string]any, error) {
	return a.inner.Identify(ctx, workspace, surface)
}

func (a wsOpenClientAdapter) CreateWorkspaceWithOptions(ctx context.Context, opts cmuxctl.WorkspaceCreateOptions) (cmuxctl.WorkspaceCreateResult, error) {
	client, ok := a.inner.(interface {
		CreateWorkspaceWithOptions(context.Context, cmuxctl.WorkspaceCreateOptions) (cmuxctl.WorkspaceCreateResult, error)
	})
	if !ok {
		return cmuxctl.WorkspaceCreateResult{}, fmt.Errorf("cmux atomic workspace create is unavailable")
	}
	return client.CreateWorkspaceWithOptions(ctx, opts)
}

func (a wsOpenClientAdapter) ListWindows(ctx context.Context) ([]cmuxctl.Window, error) {
	client, ok := a.inner.(interface {
		ListWindows(context.Context) ([]cmuxctl.Window, error)
	})
	if !ok {
		return nil, fmt.Errorf("cmux window enumeration API is unavailable")
	}
	return client.ListWindows(ctx)
}

func (a wsOpenClientAdapter) ListWorkspaceGroups(ctx context.Context, window string) (cmuxctl.WorkspaceGroupList, error) {
	client, ok := a.inner.(interface {
		ListWorkspaceGroups(context.Context, string) (cmuxctl.WorkspaceGroupList, error)
	})
	if !ok {
		return cmuxctl.WorkspaceGroupList{}, fmt.Errorf("cmux Workspace Group API is unavailable")
	}
	return client.ListWorkspaceGroups(ctx, window)
}

func (a wsOpenClientAdapter) CreateWorkspaceGroup(ctx context.Context, opts cmuxctl.WorkspaceGroupCreateOptions) (cmuxctl.WorkspaceGroup, error) {
	client, ok := a.inner.(interface {
		CreateWorkspaceGroup(context.Context, cmuxctl.WorkspaceGroupCreateOptions) (cmuxctl.WorkspaceGroup, error)
	})
	if !ok {
		return cmuxctl.WorkspaceGroup{}, fmt.Errorf("cmux Workspace Group API is unavailable")
	}
	return client.CreateWorkspaceGroup(ctx, opts)
}

func (a wsOpenClientAdapter) AddWorkspaceToGroup(ctx context.Context, group string, workspace string) error {
	client, ok := a.inner.(interface {
		AddWorkspaceToGroup(context.Context, string, string) error
	})
	if !ok {
		return fmt.Errorf("cmux Workspace Group API is unavailable")
	}
	return client.AddWorkspaceToGroup(ctx, group, workspace)
}

func (a wsOpenClientAdapter) RemoveWorkspaceFromGroup(ctx context.Context, group string, workspace string) error {
	client, ok := a.inner.(interface {
		RemoveWorkspaceFromGroup(context.Context, string, string) error
	})
	if !ok {
		return fmt.Errorf("cmux Workspace Group API is unavailable")
	}
	return client.RemoveWorkspaceFromGroup(ctx, group, workspace)
}

func (a wsOpenClientAdapter) SetWorkspaceGroupAnchor(ctx context.Context, group string, workspace string) error {
	client, ok := a.inner.(interface {
		SetWorkspaceGroupAnchor(context.Context, string, string) error
	})
	if !ok {
		return fmt.Errorf("cmux Workspace Group API is unavailable")
	}
	return client.SetWorkspaceGroupAnchor(ctx, group, workspace)
}

func (a wsOpenClientAdapter) UngroupWorkspaceGroup(ctx context.Context, group string) error {
	client, ok := a.inner.(interface {
		UngroupWorkspaceGroup(context.Context, string) error
	})
	if !ok {
		return fmt.Errorf("cmux Workspace Group API is unavailable")
	}
	return client.UngroupWorkspaceGroup(ctx, group)
}

func (a wsOpenClientAdapter) FocusWorkspaceGroup(ctx context.Context, group string) error {
	client, ok := a.inner.(interface {
		FocusWorkspaceGroup(context.Context, string) error
	})
	if !ok {
		return fmt.Errorf("cmux Workspace Group API is unavailable")
	}
	return client.FocusWorkspaceGroup(ctx, group)
}

func (c *CLI) writeWSOpenError(format string, code string, workspaceID string, message string, exitCode int) int {
	if format == "json" {
		_ = writeCLIJSON(c.Out, cliJSONResponse{
			OK:          false,
			Action:      "ws.open",
			WorkspaceID: workspaceID,
			Error: &cliJSONError{
				Code:    code,
				Message: message,
			},
		})
		return exitCode
	}
	if workspaceID != "" {
		fmt.Fprintf(c.Err, "ws open (%s): %s\n", workspaceID, message)
	} else {
		fmt.Fprintf(c.Err, "ws open: %s\n", message)
	}
	return exitCode
}

func (c *CLI) openService() appopen.Service {
	svc := appopen.Service{Provider: c.tools.open, Events: &c.events,
		Advance: func(root string, items []appopen.Item) error {
			return markWSOpenResultsInProgress(root, items, time.Now().Unix())
		},
		Record: commitWSOpenMetadata}
	if c.skipSnapshots {
		svc.Record = nil
	}
	return svc
}
func (c *CLI) openCMUX(ctx context.Context, events []lifecycle.Envelope, req appopen.Request) appopen.Result {
	svc := appcmux.NewService(func() appcmux.Client { return wsOpenClientAdapter{inner: newCMUXOpenClient()} }, newCMUXMapStore)
	svc.Debugf = c.debugf
	targets := make([]appcmux.OpenTarget, len(req.Targets))
	for i, t := range req.Targets {
		targets[i] = appcmux.OpenTarget{WorkspaceID: t.WorkspaceID, WorkspacePath: t.WorkspacePath, Title: t.Title, OperationID: events[i].OperationID}
	}
	res, code, msg := svc.Open(ctx, req.Root, targets, req.Concurrency, req.Multi, req.Command)
	if code == "cmux_capability_missing" {
		if len(targets) == 1 {
			return appopen.Result{Fallback: msg}
		}
		msg += "; directory fallback supports a single target only"
	}
	out := appopen.Result{Code: code, Message: msg}
	for _, r := range res.Results {
		out.Results = append(out.Results, appopen.Item{WorkspaceID: r.WorkspaceID, WorkspacePath: r.WorkspacePath, RuntimeID: r.CMUXWorkspaceID, Ordinal: r.Ordinal, Title: r.Title, ReusedExisting: r.ReusedExisting, Command: r.Command, CommandExecuted: r.CommandExecuted, GroupWarning: res.GroupWarning})
	}
	for _, f := range res.Failures {
		out.Failures = append(out.Failures, appopen.Failure(f))
	}
	return out
}

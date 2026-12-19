package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/mattn/go-isatty"
	"github.com/tasuku43/kra/internal/app/wsimport"
	"github.com/tasuku43/kra/internal/config"
	"github.com/tasuku43/kra/internal/infra/appports"
	"github.com/tasuku43/kra/internal/infra/paths"
)

const (
	wsImportJiraDefaultLimit = 30
	wsImportJiraMinLimit     = 1
	wsImportJiraMaxLimit     = 200
)

var newWSImportJiraPort = func(baseURL string) wsimport.JiraIssueListPort {
	return appports.NewWSImportJiraPortWithBaseURL(baseURL)
}

type wsImportJiraOpts struct {
	sprintValue  string
	sprintSet    bool
	jqlSet       bool
	jql          string
	board        string
	spaceKey     string
	sprintSelect string
	limit        int
	apply        bool
	withOpen     bool
	openCommand  string
	noPrompt     bool
	outputFormat string
}

type wsImportJiraPlan struct {
	Source  wsImportJiraSource  `json:"source"`
	Filters wsImportJiraFilters `json:"filters"`
	Summary wsImportJiraSummary `json:"summary"`
	Items   []wsImportJiraItem  `json:"items"`
}

type wsImportJiraSource struct {
	Type   string `json:"type"`
	Mode   string `json:"mode"`
	Board  string `json:"board,omitempty"`
	Sprint string `json:"sprint,omitempty"`
	JQL    string `json:"jql,omitempty"`
}

type wsImportJiraFilters struct {
	Assignee       string `json:"assignee"`
	StatusCategory string `json:"statusCategory"`
	Limit          int    `json:"limit"`
}

type wsImportJiraSummary struct {
	Candidates int `json:"candidates"`
	ToCreate   int `json:"to_create"`
	Skipped    int `json:"skipped"`
	Failed     int `json:"failed"`
}

type wsImportJiraItem struct {
	IssueKey    string `json:"issue_key,omitempty"`
	Title       string `json:"title,omitempty"`
	WorkspaceID string `json:"workspace_id,omitempty"`
	Action      string `json:"action"`
	Reason      string `json:"reason,omitempty"`
	Message     string `json:"message,omitempty"`
}

type wsImportJiraSprintCandidate struct {
	ID        int
	Name      string
	State     string
	BoardID   int
	BoardName string
}

func (c *CLI) runWSImportJira(args []string) int {
	if len(args) > 0 {
		switch args[0] {
		case "-h", "--help", "help":
			c.printWSImportJiraUsage(c.Out)
			return exitOK
		}
	}

	opts, err := c.parseWSImportJiraOpts(args)
	if err != nil {
		if wsImportJiraWantsJSON(args) {
			_ = writeCLIJSON(c.Out, cliJSONResponse{
				OK:     false,
				Action: "ws.import.jira",
				Error: &cliJSONError{
					Code:    "invalid_argument",
					Message: err.Error(),
				},
			})
			return exitUsage
		}
		fmt.Fprintln(c.Err, err.Error())
		c.printWSImportJiraUsage(c.Err)
		return exitUsage
	}
	outputJSON := opts.outputFormat == "json"
	writeUsageError := func(message string) int {
		if outputJSON {
			_ = writeCLIJSON(c.Out, cliJSONResponse{
				OK:     false,
				Action: "ws.import.jira",
				Error: &cliJSONError{
					Code:    "invalid_argument",
					Message: message,
				},
			})
			return exitUsage
		}
		fmt.Fprintln(c.Err, message)
		c.printWSImportJiraUsage(c.Err)
		return exitUsage
	}
	writeRuntimeError := func(code string, message string) int {
		if outputJSON {
			_ = writeCLIJSON(c.Out, cliJSONResponse{
				OK:     false,
				Action: "ws.import.jira",
				Error: &cliJSONError{
					Code:    code,
					Message: message,
				},
			})
			return exitError
		}
		fmt.Fprintln(c.Err, message)
		return exitError
	}
	writeJSONResult := func(ok bool, plan wsImportJiraPlan, applied bool, code string, message string) int {
		result := map[string]any{
			"source":  plan.Source,
			"filters": plan.Filters,
			"summary": plan.Summary,
			"items":   plan.Items,
			"applied": applied,
		}
		resp := cliJSONResponse{
			OK:     ok,
			Action: "ws.import.jira",
			Result: result,
		}
		if !ok {
			resp.Error = &cliJSONError{
				Code:    code,
				Message: message,
			}
		}
		_ = writeCLIJSON(c.Out, resp)
		if ok {
			return exitOK
		}
		return exitError
	}

	wd, err := os.Getwd()
	if err != nil {
		return writeRuntimeError("internal_error", fmt.Sprintf("get working dir: %v", err))
	}
	root, err := paths.ResolveExistingRoot(wd)
	if err != nil {
		return writeRuntimeError("not_found", fmt.Sprintf("resolve KRA_ROOT: %v", err))
	}
	if err := c.ensureDebugLog(root, "ws-import-jira"); err != nil {
		fmt.Fprintf(c.Err, "enable debug logging: %v\n", err)
	}
	c.debugf("run ws import jira args=%q", args)

	cfg, err := c.loadMergedConfig(root)
	if err != nil {
		return writeRuntimeError("internal_error", fmt.Sprintf("load config: %v", err))
	}
	opts, err = applyWSImportJiraConfigDefaults(opts, cfg)
	if err != nil {
		return writeUsageError(err.Error())
	}
	if opts.withOpen && outputJSON {
		return writeUsageError("--with-open is not supported with --format json")
	}

	plan, createInputs, err := c.prepareWSImportJiraPlan(context.Background(), root, cfg, opts)
	if err != nil {
		msg := err.Error()
		if strings.HasPrefix(msg, "usage: ") {
			return writeUsageError(strings.TrimPrefix(msg, "usage: "))
		}
		return writeRuntimeError("internal_error", msg)
	}

	shouldApply := false
	interactivePromptFlow := !opts.noPrompt && !opts.apply
	if opts.noPrompt {
		shouldApply = opts.apply
	} else if opts.apply {
		shouldApply = true
	} else {
		if outputJSON {
			confirm, err := c.promptLine(renderWSImportJiraApplyPrompt(writerSupportsColor(c.Err)))
			if err != nil {
				return writeRuntimeError("internal_error", fmt.Sprintf("read apply confirmation: %v", err))
			}
			confirm = strings.ToLower(strings.TrimSpace(confirm))
			shouldApply = confirm == "" || confirm == "y" || confirm == "yes"
		} else {
			c.printWSImportJiraPlanHuman(plan)
			confirm, err := c.promptWSImportJiraApplyOnOut()
			if err != nil {
				return writeRuntimeError("internal_error", fmt.Sprintf("read apply confirmation: %v", err))
			}
			confirm = strings.ToLower(strings.TrimSpace(confirm))
			shouldApply = confirm == "" || confirm == "y" || confirm == "yes"
		}
		if !shouldApply {
			if outputJSON {
				if plan.Summary.Failed > 0 {
					return writeJSONResult(false, plan, false, "conflict", "one or more import items failed in plan")
				}
				return writeJSONResult(true, plan, false, "", "")
			}
			if plan.Summary.Failed > 0 {
				return exitError
			}
			return exitOK
		}
	}
	if shouldApply {
		createdWorkspaceIDs := c.applyWSImportJiraPlan(root, &plan, createInputs)
		if !outputJSON {
			c.printWSImportJiraResultHuman(plan)
		}
		if plan.Summary.Failed > 0 {
			if outputJSON {
				return writeJSONResult(false, plan, shouldApply, "conflict", "import completed with failures")
			}
			return exitError
		}
		if opts.withOpen && len(createdWorkspaceIDs) > 0 {
			openArgs := []string{"--multi-select"}
			if opts.openCommand != "" {
				openArgs = append(openArgs, "--command", opts.openCommand)
			}
			for _, id := range createdWorkspaceIDs {
				openArgs = append(openArgs, "--workspace", id)
			}
			if code := c.runWSOpenRuntime(openArgs); code != exitOK {
				return code
			}
		}
		if outputJSON {
			return writeJSONResult(true, plan, shouldApply, "", "")
		}
		return exitOK
	}

	if outputJSON {
		if plan.Summary.Failed > 0 {
			return writeJSONResult(false, plan, shouldApply, "conflict", "import completed with failures")
		}
		return writeJSONResult(true, plan, shouldApply, "", "")
	}

	if !interactivePromptFlow {
		c.printWSImportJiraPlanHuman(plan)
	}

	if plan.Summary.Failed > 0 {
		return exitError
	}
	return exitOK
}

func (c *CLI) prepareWSImportJiraPlan(ctx context.Context, root string, cfg config.Config, opts wsImportJiraOpts) (wsImportJiraPlan, []wsimport.WorkspaceInput, error) {
	resolved, err := applyWSImportJiraConfigDefaults(opts, cfg)
	if err != nil {
		return wsImportJiraPlan{}, nil, fmt.Errorf("usage: %w", err)
	}
	svc := wsimport.NewService(newWSImportJiraPort(cfg.Integration.Jira.BaseURL), nil)
	jql := ""
	source := wsImportJiraSource{Type: "jira", Mode: "jql"}
	if resolved.sprintSet {
		sprintQueryValue := resolved.sprintValue
		sprintDisplayValue := resolved.sprintValue
		if strings.TrimSpace(sprintQueryValue) == "" {
			chosen, err := c.selectWSImportJiraSprintFromSpace(ctx, svc, resolved.spaceKey, resolved.sprintSelect)
			if err != nil {
				return wsImportJiraPlan{}, nil, fmt.Errorf("usage: resolve sprint: %w", err)
			}
			sprintQueryValue = strconv.Itoa(chosen.ID)
			sprintDisplayValue = chosen.Name
		}
		jql = buildWSImportJiraSprintJQL(resolved.spaceKey, sprintQueryValue)
		source.Mode = "sprint"
		source.Sprint = sprintDisplayValue
	} else {
		jql = strings.TrimSpace(resolved.jql)
		if jql == "" {
			prompted, promptErr := c.promptLine("jql: ")
			if promptErr != nil {
				return wsImportJiraPlan{}, nil, fmt.Errorf("read jql: %w", promptErr)
			}
			jql = strings.TrimSpace(prompted)
			if jql == "" {
				return wsImportJiraPlan{}, nil, fmt.Errorf("usage: jql is required")
			}
		}
		source.JQL = jql
	}
	c.debugf("ws import jira: resolved mode=%s jql=%q", source.Mode, jql)
	inputs, err := svc.ResolveWorkspaceInputsByJQL(ctx, jql, resolved.limit)
	if err != nil {
		return wsImportJiraPlan{}, nil, fmt.Errorf("resolve jira issues: %w", err)
	}
	plan, createInputs := buildWSImportJiraPlan(source, resolved.limit, root, inputs)
	return plan, createInputs, nil
}

func (c *CLI) applyWSImportJiraPlan(root string, plan *wsImportJiraPlan, createInputs []wsimport.WorkspaceInput) []string {
	createdCount := 0
	createdWorkspaceIDs := make([]string, 0, len(createInputs))
	for _, in := range createInputs {
		if _, err := c.createWorkspaceAtRoot(root, in.ID, in.Title, in.SourceURL, defaultWorkspaceTemplateName, c.snapshotImports); err != nil {
			markWSImportJiraCreateItemAsFailed(plan, in, classifyWSImportJiraCreateFailureReason(err), err.Error())
			plan.Summary.Failed++
			continue
		}
		if _, err := c.finishCreate(context.Background(), root, in.ID, c.snapshotImports); err != nil {
			markWSImportJiraCreateItemAsFailed(plan, in, "create_failed", err.Error())
			plan.Summary.Failed++
			continue
		}
		createdCount++
		createdWorkspaceIDs = append(createdWorkspaceIDs, in.ID)
	}
	plan.Summary.ToCreate = createdCount
	return createdWorkspaceIDs
}

func (c *CLI) parseWSImportJiraOpts(args []string) (wsImportJiraOpts, error) {
	opts := wsImportJiraOpts{limit: wsImportJiraDefaultLimit, outputFormat: "human"}
	rest := args

	for len(rest) > 0 && strings.HasPrefix(rest[0], "-") {
		switch rest[0] {
		case "--sprint":
			opts.sprintSet = true
			if len(rest) > 1 && !strings.HasPrefix(rest[1], "-") {
				opts.sprintValue = strings.TrimSpace(rest[1])
				rest = rest[2:]
				continue
			}
			rest = rest[1:]
		case "--jql":
			opts.jqlSet = true
			if len(rest) > 1 && !strings.HasPrefix(rest[1], "-") {
				opts.jql = strings.TrimSpace(rest[1])
				rest = rest[2:]
				continue
			}
			rest = rest[1:]
		case "--board":
			if len(rest) < 2 {
				return wsImportJiraOpts{}, fmt.Errorf("--board requires a value")
			}
			opts.board = strings.TrimSpace(rest[1])
			rest = rest[2:]
		case "--space":
			if len(rest) < 2 {
				return wsImportJiraOpts{}, fmt.Errorf("--space requires a value")
			}
			if strings.TrimSpace(opts.spaceKey) != "" {
				return wsImportJiraOpts{}, fmt.Errorf("--space and --project cannot be combined")
			}
			opts.spaceKey = strings.ToUpper(strings.TrimSpace(rest[1]))
			rest = rest[2:]
		case "--project":
			if len(rest) < 2 {
				return wsImportJiraOpts{}, fmt.Errorf("--project requires a value")
			}
			if strings.TrimSpace(opts.spaceKey) != "" {
				return wsImportJiraOpts{}, fmt.Errorf("--space and --project cannot be combined")
			}
			opts.spaceKey = strings.ToUpper(strings.TrimSpace(rest[1]))
			rest = rest[2:]
		case "--limit":
			if len(rest) < 2 {
				return wsImportJiraOpts{}, fmt.Errorf("--limit requires a value")
			}
			n, err := strconv.Atoi(strings.TrimSpace(rest[1]))
			if err != nil {
				return wsImportJiraOpts{}, fmt.Errorf("invalid --limit: %q", rest[1])
			}
			opts.limit = n
			rest = rest[2:]
		case "--apply":
			opts.apply = true
			rest = rest[1:]
		case "--with-open":
			opts.withOpen = true
			rest = rest[1:]
		case "--command":
			if len(rest) < 2 {
				return wsImportJiraOpts{}, fmt.Errorf("--command requires a value")
			}
			opts.openCommand = strings.TrimSpace(rest[1])
			rest = rest[2:]
		case "--no-prompt":
			opts.noPrompt = true
			rest = rest[1:]
		case "--json":
			opts.outputFormat = "json"
			rest = rest[1:]
		case "--format":
			if len(rest) < 2 {
				return wsImportJiraOpts{}, fmt.Errorf("--format requires a value")
			}
			opts.outputFormat = strings.TrimSpace(rest[1])
			rest = rest[2:]
		default:
			if strings.HasPrefix(rest[0], "--format=") {
				opts.outputFormat = strings.TrimSpace(strings.TrimPrefix(rest[0], "--format="))
				rest = rest[1:]
				continue
			}
			if strings.HasPrefix(rest[0], "--command=") {
				opts.openCommand = strings.TrimSpace(strings.TrimPrefix(rest[0], "--command="))
				rest = rest[1:]
				continue
			}
			return wsImportJiraOpts{}, fmt.Errorf("unknown flag for ws import jira: %q", rest[0])
		}
	}

	if len(rest) > 0 {
		return wsImportJiraOpts{}, fmt.Errorf("unexpected args for ws import jira: %q", strings.Join(rest, " "))
	}
	if opts.sprintSet && opts.jqlSet {
		return wsImportJiraOpts{}, fmt.Errorf("--sprint and --jql cannot be combined")
	}
	if opts.board != "" {
		return wsImportJiraOpts{}, fmt.Errorf("--board is not supported; use --space/--project with --sprint")
	}
	if !opts.sprintSet && opts.spaceKey != "" {
		return wsImportJiraOpts{}, fmt.Errorf("--space/--project is only valid with --sprint")
	}
	if opts.limit < wsImportJiraMinLimit || opts.limit > wsImportJiraMaxLimit {
		return wsImportJiraOpts{}, fmt.Errorf("--limit must be in range %d..%d", wsImportJiraMinLimit, wsImportJiraMaxLimit)
	}
	if opts.openCommand != "" && !opts.withOpen {
		return wsImportJiraOpts{}, fmt.Errorf("--command requires --with-open")
	}
	switch opts.outputFormat {
	case "human", "json":
	default:
		return wsImportJiraOpts{}, fmt.Errorf("unsupported --format: %q (supported: human, json)", opts.outputFormat)
	}

	return opts, nil
}

func wsImportJiraWantsJSON(args []string) bool {
	for i := 0; i < len(args); i++ {
		arg := strings.TrimSpace(args[i])
		switch {
		case arg == "--json":
			return true
		case strings.HasPrefix(arg, "--format="):
			return strings.TrimSpace(strings.TrimPrefix(arg, "--format=")) == "json"
		case arg == "--format" && i+1 < len(args):
			return strings.TrimSpace(args[i+1]) == "json"
		}
	}
	return false
}

func applyWSImportJiraConfigDefaults(opts wsImportJiraOpts, cfg config.Config) (wsImportJiraOpts, error) {
	resolved := opts
	if !resolved.sprintSet && !resolved.jqlSet {
		if strings.TrimSpace(resolved.spaceKey) != "" {
			resolved.sprintSet = true
		} else {
			mode := strings.ToLower(strings.TrimSpace(cfg.Integration.Jira.Defaults.Type))
			if mode == "" {
				mode = config.JiraTypeSprint
			}
			switch mode {
			case config.JiraTypeSprint:
				resolved.sprintSet = true
			case config.JiraTypeJQL:
				resolved.jqlSet = true
			default:
				return wsImportJiraOpts{}, fmt.Errorf("integration.jira.defaults.type must be one of: sprint, jql")
			}
		}
	}

	if resolved.sprintSet {
		if strings.TrimSpace(resolved.sprintSelect) == "" {
			resolved.sprintSelect = firstNonEmpty(cfg.Integration.Jira.Defaults.SprintSelection, config.JiraSprintSelectionPrompt)
		}
		if strings.TrimSpace(resolved.spaceKey) == "" {
			switch {
			case cfg.Integration.Jira.Defaults.Space != "" && cfg.Integration.Jira.Defaults.Project != "":
				return wsImportJiraOpts{}, fmt.Errorf("integration.jira.defaults.space and integration.jira.defaults.project cannot be combined")
			case cfg.Integration.Jira.Defaults.Space != "":
				resolved.spaceKey = cfg.Integration.Jira.Defaults.Space
			case cfg.Integration.Jira.Defaults.Project != "":
				resolved.spaceKey = cfg.Integration.Jira.Defaults.Project
			}
		}
		if strings.TrimSpace(resolved.spaceKey) == "" {
			return wsImportJiraOpts{}, fmt.Errorf("--sprint requires --space (or --project)")
		}
		if resolved.noPrompt &&
			strings.TrimSpace(resolved.sprintValue) == "" &&
			resolved.sprintSelect != config.JiraSprintSelectionCurrent {
			return wsImportJiraOpts{}, fmt.Errorf("--no-prompt requires --sprint <id|name> or --jql <expr>")
		}
		return resolved, nil
	}

	if resolved.noPrompt && strings.TrimSpace(resolved.jql) == "" {
		return wsImportJiraOpts{}, fmt.Errorf("--no-prompt requires --jql <expr> or --sprint <id|name>")
	}
	return resolved, nil
}

func buildWSImportJiraPlan(source wsImportJiraSource, limit int, root string, inputs []wsimport.WorkspaceInput) (wsImportJiraPlan, []wsimport.WorkspaceInput) {
	plan := wsImportJiraPlan{
		Source: source,
		Filters: wsImportJiraFilters{
			Assignee:       "currentUser()",
			StatusCategory: "not_done",
			Limit:          limit,
		},
		Summary: wsImportJiraSummary{
			Candidates: len(inputs),
			ToCreate:   0,
			Skipped:    0,
			Failed:     0,
		},
		Items: make([]wsImportJiraItem, 0, len(inputs)),
	}

	createInputs := make([]wsimport.WorkspaceInput, 0, len(inputs))
	for _, in := range inputs {
		if err := validateWorkspaceID(in.ID); err != nil {
			plan.Items = append(plan.Items, wsImportJiraItem{
				IssueKey:    in.ID,
				Title:       in.Title,
				WorkspaceID: in.ID,
				Action:      "fail",
				Reason:      "invalid_workspace_id",
				Message:     err.Error(),
			})
			plan.Summary.Failed++
			continue
		}
		activePath := filepath.Join(root, "workspaces", in.ID)
		if _, err := os.Stat(activePath); err == nil {
			plan.Items = append(plan.Items, wsImportJiraItem{
				IssueKey:    in.ID,
				Title:       in.Title,
				WorkspaceID: in.ID,
				Action:      "skip",
				Reason:      "already_active",
			})
			plan.Summary.Skipped++
			continue
		}
		archivedPath := filepath.Join(root, "archive", in.ID)
		if _, err := os.Stat(archivedPath); err == nil {
			plan.Items = append(plan.Items, wsImportJiraItem{
				IssueKey:    in.ID,
				Title:       in.Title,
				WorkspaceID: in.ID,
				Action:      "skip",
				Reason:      "archived_exists",
			})
			plan.Summary.Skipped++
			continue
		}
		plan.Items = append(plan.Items, wsImportJiraItem{
			IssueKey:    in.ID,
			Title:       in.Title,
			WorkspaceID: in.ID,
			Action:      "create",
		})
		createInputs = append(createInputs, in)
		plan.Summary.ToCreate++
	}
	return plan, createInputs
}

func buildWSImportJiraSprintJQL(spaceKey string, sprintValue string) string {
	key := strings.ToUpper(strings.TrimSpace(spaceKey))
	if isDigitsOnly(strings.TrimSpace(sprintValue)) {
		return fmt.Sprintf("project = %s AND sprint = %s AND assignee = currentUser() AND statusCategory != Done ORDER BY Rank ASC", key, strings.TrimSpace(sprintValue))
	}
	escaped := strings.ReplaceAll(strings.TrimSpace(sprintValue), `"`, `\"`)
	return fmt.Sprintf(`project = %s AND sprint = "%s" AND assignee = currentUser() AND statusCategory != Done ORDER BY Rank ASC`, key, escaped)
}

func isDigitsOnly(v string) bool {
	if strings.TrimSpace(v) == "" {
		return false
	}
	for _, ch := range v {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}

func (c *CLI) selectWSImportJiraSprintFromSpace(ctx context.Context, svc *wsimport.Service, spaceKey string, sprintSelect string) (wsImportJiraSprintCandidate, error) {
	sprints, err := svc.ListProjectOpenSprints(ctx, spaceKey, 200)
	if err != nil {
		return wsImportJiraSprintCandidate{}, err
	}
	c.debugf("ws import jira: space=%q sprint candidates by jql=%d", spaceKey, len(sprints))

	candidates := make([]wsImportJiraSprintCandidate, 0, len(sprints))
	seen := map[int]struct{}{}
	for _, s := range sprints {
		state := strings.ToLower(strings.TrimSpace(s.State))
		if state != "active" && state != "future" {
			continue
		}
		if _, ok := seen[s.ID]; ok {
			continue
		}
		seen[s.ID] = struct{}{}
		candidates = append(candidates, wsImportJiraSprintCandidate{
			ID:        s.ID,
			Name:      s.Name,
			State:     state,
			BoardID:   s.OriginBoardID,
			BoardName: "",
		})
	}
	if len(candidates) == 0 {
		return wsImportJiraSprintCandidate{}, fmt.Errorf("no active/future sprints found for --space %q", spaceKey)
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		priority := func(state string) int {
			switch strings.ToLower(strings.TrimSpace(state)) {
			case "active":
				return 0
			case "future":
				return 1
			default:
				return 9
			}
		}
		pi, pj := priority(candidates[i].State), priority(candidates[j].State)
		if pi != pj {
			return pi < pj
		}
		if candidates[i].ID != candidates[j].ID {
			return candidates[i].ID < candidates[j].ID
		}
		return candidates[i].Name < candidates[j].Name
	})

	if strings.TrimSpace(sprintSelect) == config.JiraSprintSelectionCurrent {
		return selectCurrentWSImportJiraSprintCandidate(candidates), nil
	}

	if selected, ok, err := c.trySelectWSImportJiraSprintWithSelector(candidates); err != nil {
		return wsImportJiraSprintCandidate{}, err
	} else if ok {
		return selected, nil
	}

	labels := make([]string, 0, len(candidates))
	for _, s := range candidates {
		boardLabel := strings.TrimSpace(s.BoardName)
		if boardLabel == "" && s.BoardID > 0 {
			boardLabel = strconv.Itoa(s.BoardID)
		}
		labels = append(labels, fmt.Sprintf("%d: %s (%s / board=%s)", s.ID, s.Name, strings.ToLower(strings.TrimSpace(s.State)), boardLabel))
	}
	idx, err := c.promptWSImportJiraChoice("Select sprint:", labels)
	if err != nil {
		return wsImportJiraSprintCandidate{}, err
	}
	return candidates[idx], nil
}

func selectCurrentWSImportJiraSprintCandidate(candidates []wsImportJiraSprintCandidate) wsImportJiraSprintCandidate {
	active := make([]wsImportJiraSprintCandidate, 0, len(candidates))
	future := make([]wsImportJiraSprintCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		switch strings.ToLower(strings.TrimSpace(candidate.State)) {
		case "active":
			active = append(active, candidate)
		case "future":
			future = append(future, candidate)
		}
	}
	switch {
	case len(active) > 0:
		return selectNewestWSImportJiraSprintCandidate(active)
	case len(future) > 0:
		return selectNewestWSImportJiraSprintCandidate(future)
	default:
		return selectNewestWSImportJiraSprintCandidate(candidates)
	}
}

func selectNewestWSImportJiraSprintCandidate(candidates []wsImportJiraSprintCandidate) wsImportJiraSprintCandidate {
	best := candidates[0]
	for _, candidate := range candidates[1:] {
		if candidate.ID > best.ID {
			best = candidate
			continue
		}
		if candidate.ID == best.ID && candidate.Name > best.Name {
			best = candidate
		}
	}
	return best
}

func (c *CLI) trySelectWSImportJiraSprintWithSelector(candidates []wsImportJiraSprintCandidate) (wsImportJiraSprintCandidate, bool, error) {
	selectorCandidates := make([]workspaceSelectorCandidate, 0, len(candidates))
	byID := make(map[string]wsImportJiraSprintCandidate, len(candidates))
	for _, s := range candidates {
		id := strconv.Itoa(s.ID)
		state := strings.ToLower(strings.TrimSpace(s.State))
		description := fmt.Sprintf("%s (%s)", s.Name, state)
		selectorCandidates = append(selectorCandidates, workspaceSelectorCandidate{
			ID:          id,
			Title:       s.Name,
			Description: description,
		})
		byID[id] = s
	}

	selectedIDs, err := c.promptWorkspaceSelectorWithOptionsAndMode(
		"active",
		"select",
		"Sprints(active/future):",
		"sprint",
		selectorCandidates,
		true,
	)
	if err != nil {
		// Keep non-interactive test/pipe behavior: fallback to numbered prompt.
		if strings.Contains(strings.ToLower(err.Error()), "requires a tty") {
			return wsImportJiraSprintCandidate{}, false, nil
		}
		if err == errSelectorCanceled {
			return wsImportJiraSprintCandidate{}, false, fmt.Errorf("sprint selection canceled")
		}
		return wsImportJiraSprintCandidate{}, false, err
	}
	if len(selectedIDs) == 0 {
		return wsImportJiraSprintCandidate{}, false, fmt.Errorf("sprint selection canceled")
	}
	selected, ok := byID[selectedIDs[0]]
	if !ok {
		return wsImportJiraSprintCandidate{}, false, fmt.Errorf("selected sprint not found: %s", selectedIDs[0])
	}
	return selected, true, nil
}

func (c *CLI) promptWSImportJiraChoice(title string, options []string) (int, error) {
	if len(options) == 0 {
		return 0, fmt.Errorf("no options")
	}
	useColor := writerSupportsColor(c.Out)
	body := make([]string, 0, len(options))
	for i, opt := range options {
		body = append(body, fmt.Sprintf("%s%d) %s", uiIndent, i+1, opt))
	}
	for _, line := range renderSectionAtoms(newSectionAtom(styleBold(title, useColor), body, sectionRenderOptions{
		blankAfterHeading: false,
		trailingBlank:     false,
	})) {
		fmt.Fprintln(c.Out, line)
	}
	for {
		in, err := c.promptLine("choice: ")
		if err != nil {
			return 0, err
		}
		n, err := strconv.Atoi(strings.TrimSpace(in))
		if err != nil || n < 1 || n > len(options) {
			fmt.Fprintln(c.Err, "invalid choice")
			continue
		}
		return n - 1, nil
	}
}

func (c *CLI) printWSImportJiraPlanHuman(plan wsImportJiraPlan) {
	useColor := writerSupportsColor(c.Out)
	bullet := styleMuted("•", useColor)
	connectorMuted := func(connector string) string {
		return styleMuted(connector, useColor)
	}
	styleLabel := func(label string) string {
		return styleAccent(label, useColor)
	}

	sourceLine := ""
	if plan.Source.Mode == "sprint" {
		if strings.TrimSpace(plan.Source.Board) != "" {
			sourceLine = fmt.Sprintf("%s jira mode=sprint sprint=%s board=%s", styleLabel("source:"), plan.Source.Sprint, plan.Source.Board)
		} else {
			sourceLine = fmt.Sprintf("%s jira mode=sprint sprint=%s", styleLabel("source:"), plan.Source.Sprint)
		}
	} else {
		sourceLine = fmt.Sprintf("%s jira mode=jql jql=%s", styleLabel("source:"), plan.Source.JQL)
	}
	filtersLabel := styleLabel("filters:")
	toCreateLabel := styleMuted("to create", useColor)
	if plan.Summary.ToCreate > 0 {
		toCreateLabel = styleInfo("to create", useColor)
	}
	skippedLabel := styleMuted("skipped", useColor)
	if plan.Summary.Skipped > 0 {
		skippedLabel = styleWarn("skipped", useColor)
	}
	failedLabel := styleMuted("failed", useColor)
	if plan.Summary.Failed > 0 {
		failedLabel = styleError("failed", useColor)
	}

	body := []string{
		fmt.Sprintf("%s%s %s", uiIndent, bullet, sourceLine),
		fmt.Sprintf("%s%s %s assignee=%s statusCategory!=Done limit=%d", uiIndent, bullet, filtersLabel, plan.Filters.Assignee, plan.Filters.Limit),
	}
	body = append(body, fmt.Sprintf("%s%s %s (%d)", uiIndent, bullet, toCreateLabel, plan.Summary.ToCreate))
	body = append(body, renderWSImportJiraPlanItems(plan.Items, "create", connectorMuted)...)
	if plan.Summary.Skipped > 0 {
		body = append(body, fmt.Sprintf("%s%s %s (%d)", uiIndent, bullet, skippedLabel, plan.Summary.Skipped))
	}
	if plan.Summary.Failed > 0 {
		body = append(body, fmt.Sprintf("%s%s %s (%d)", uiIndent, bullet, failedLabel, plan.Summary.Failed))
		body = append(body, renderWSImportJiraPlanItems(plan.Items, "fail", connectorMuted)...)
	}

	for _, line := range renderSectionAtoms(newSectionAtom(styleBold("Plan:", useColor), body, sectionRenderOptions{
		blankAfterHeading: false,
		trailingBlank:     true,
	})) {
		fmt.Fprintln(c.Out, line)
	}
}

func (c *CLI) printWSImportJiraResultHuman(plan wsImportJiraPlan) {
	useColor := writerSupportsColor(c.Out)
	bullet := styleMuted("•", useColor)

	createStat := styleMuted(fmt.Sprintf("create=%d", plan.Summary.ToCreate), useColor)
	if plan.Summary.ToCreate > 0 {
		createStat = styleInfo(fmt.Sprintf("create=%d", plan.Summary.ToCreate), useColor)
	}
	skippedStat := styleMuted(fmt.Sprintf("skipped=%d", plan.Summary.Skipped), useColor)
	if plan.Summary.Skipped > 0 {
		skippedStat = styleWarn(fmt.Sprintf("skipped=%d", plan.Summary.Skipped), useColor)
	}
	failedStat := styleMuted(fmt.Sprintf("failed=%d", plan.Summary.Failed), useColor)
	if plan.Summary.Failed > 0 {
		failedStat = styleError(fmt.Sprintf("failed=%d", plan.Summary.Failed), useColor)
	}

	resultLine := styleSuccess("import completed", useColor)
	if plan.Summary.Failed > 0 {
		resultLine = styleWarn("import completed with failures", useColor)
	}

	body := []string{
		fmt.Sprintf("%s%s %s %s %s", uiIndent, bullet, createStat, skippedStat, failedStat),
		fmt.Sprintf("%s%s %s", uiIndent, bullet, resultLine),
	}
	printSection(c.Out, renderResultTitle(useColor), body, sectionRenderOptions{
		blankAfterHeading: false,
		trailingBlank:     true,
	})
}

func (c *CLI) printWSImportJiraPlanJSON(plan wsImportJiraPlan) error {
	enc := json.NewEncoder(c.Out)
	enc.SetEscapeHTML(false)
	return enc.Encode(plan)
}

func classifyWSImportJiraCreateFailureReason(err error) string {
	msg := strings.ToLower(strings.TrimSpace(err.Error()))
	switch {
	case strings.Contains(msg, "permission denied"):
		return "permission_denied"
	case strings.Contains(msg, "not found"),
		strings.Contains(msg, "no such file or directory"):
		return "not_found"
	default:
		return "create_failed"
	}
}

func renderWSImportJiraPlanItems(items []wsImportJiraItem, action string, connectorMuted func(string) string) []string {
	group := make([]wsImportJiraItem, 0, len(items))
	for _, it := range items {
		if it.Action != action {
			continue
		}
		group = append(group, it)
	}
	if len(group) == 0 {
		return nil
	}
	lines := make([]string, 0, len(group))
	for i, it := range group {
		connector := "├─ "
		if i == len(group)-1 {
			connector = "└─ "
		}
		lines = append(lines, fmt.Sprintf("%s%s%s", uiIndent+uiIndent, connectorMuted(connector), renderWSImportJiraPlanItemLabel(it)))
	}
	return lines
}

func renderWSImportJiraPlanItemLabel(it wsImportJiraItem) string {
	base := fmt.Sprintf("%s: %s", strings.TrimSpace(it.IssueKey), formatWorkspaceTitle(it.Title))
	switch it.Action {
	case "skip":
		reason := strings.TrimSpace(it.Reason)
		if reason == "" || strings.EqualFold(reason, "already_active") {
			return base
		}
		return fmt.Sprintf("%s (%s)", base, reason)
	case "fail":
		msg := strings.TrimSpace(it.Message)
		if msg == "" {
			return fmt.Sprintf("%s (%s)", base, strings.TrimSpace(it.Reason))
		}
		return fmt.Sprintf("%s (%s: %s)", base, strings.TrimSpace(it.Reason), msg)
	default:
		return base
	}
}

func renderWSImportJiraApplyPrompt(useColor bool) string {
	bullet := styleMuted("•", useColor)
	guide := styleMuted("[Enter=yes / n=no]", useColor)
	return fmt.Sprintf("%s%s apply this plan? %s: ", uiIndent, bullet, guide)
}

func (c *CLI) promptWSImportJiraApplyOnOut() (string, error) {
	prompt := renderWSImportJiraApplyPrompt(writerSupportsColor(c.Out))

	inFile, inOK := c.In.(*os.File)
	outFile, outOK := c.Out.(*os.File)
	if inOK && outOK && isatty.IsTerminal(inFile.Fd()) && isatty.IsTerminal(outFile.Fd()) {
		return runInlineTextInput(inFile, c.Out, prompt)
	}

	if prompt != "" {
		fmt.Fprint(c.Out, prompt)
	}
	if c.inReader == nil {
		c.inReader = bufio.NewReader(c.In)
	}
	line, err := c.inReader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	fmt.Fprintln(c.Out)
	return strings.TrimSpace(line), nil
}

func markWSImportJiraCreateItemAsFailed(plan *wsImportJiraPlan, in wsimport.WorkspaceInput, reason string, message string) {
	for i := range plan.Items {
		if plan.Items[i].IssueKey != in.ID {
			continue
		}
		if plan.Items[i].Action != "create" {
			continue
		}
		plan.Items[i].Action = "fail"
		plan.Items[i].Reason = reason
		plan.Items[i].Message = message
		return
	}
	plan.Items = append(plan.Items, wsImportJiraItem{
		IssueKey:    in.ID,
		Title:       in.Title,
		WorkspaceID: in.ID,
		Action:      "fail",
		Reason:      reason,
		Message:     message,
	})
}

package wstask

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/tasuku43/kra/internal/app/lifecycle"
	"gopkg.in/yaml.v3"
)

type Status string

// Source types for DocumentSnapshot.
const (
	SourceMD   = "md"
	SourceYAML = "yaml"
)

const (
	StatusTodo    Status = "todo"
	StatusDoing   Status = "doing"
	StatusBlocked Status = "blocked"
	StatusDone    Status = "done"
)

type TaskState string

const (
	TaskStateEmpty   TaskState = "empty"
	TaskStateTodo    TaskState = "todo"
	TaskStateDoing   TaskState = "doing"
	TaskStateBlocked TaskState = "blocked"
	TaskStateDone    TaskState = "done"
)

type SummaryKind string

const (
	SummaryEmpty   SummaryKind = "empty"
	SummaryInvalid SummaryKind = "invalid"
	SummaryCounts  SummaryKind = "counts"
)

type Item struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Status      Status   `json:"status"`
	Description string   `json:"description"`
	DependsOn   []string `json:"depends_on"`
}

type Counts struct {
	Total   int `json:"total"`
	Doing   int `json:"doing"`
	Blocked int `json:"blocked"`
	Todo    int `json:"todo"`
	Done    int `json:"done"`
}

type Overview struct {
	Summary   SummaryKind `json:"summary"`
	TaskState TaskState   `json:"task_state,omitempty"`
	Counts    Counts      `json:"counts,omitempty"`
	Items     []Item      `json:"items,omitempty"`
	Warning   string      `json:"warning,omitempty"`
}

type OverviewResult struct {
	Path     string
	Overview Overview
}

type ListResult struct {
	Path     string
	Overview Overview
}

type ViewGroup struct {
	Status Status
	Title  string
	Items  []Item
}

type ViewModel struct {
	WorkspaceID  string
	Path         string
	CurrentState string
	Next         string
	Items        []Item
	Workspaces   []ViewWorkspace
	Groups       []ViewGroup
	Empty        bool
}

type ViewWorkspace struct {
	ID           string
	Title        string
	CurrentState string
	Next         string
	Items        []Item
}

type AddResult struct {
	Path string
	Task Item
}

type Change struct {
	ID             string `json:"id"`
	Title          string `json:"title"`
	PreviousStatus Status `json:"previous_status"`
	Status         Status `json:"status"`
	Changed        bool   `json:"changed"`
}

type TransitionResult struct {
	Path string
	Task Change
}

// TaskSnapshot is an immutable task-document view used by external
// reconciliation. Revision is an opaque compare-and-swap token derived from
// the exact document snapshot, including its path and source format.
type TaskSnapshot struct {
	Items    []Item
	Revision string
}

// BatchStatusChange describes one exact status replacement. From is checked
// before any write so a batch either applies completely or leaves the document
// untouched.
type BatchStatusChange struct {
	TaskID string
	From   Status
	To     Status
}

type DocumentSnapshot struct {
	Path    string
	Exists  bool
	Content string
	Source  string // "md" or "yaml", empty when missing
}

type Port interface {
	Load(root string, workspaceID string, scope string) (DocumentSnapshot, error)
	Save(snapshot DocumentSnapshot, content string) error
}

type Service struct {
	Events *lifecycle.Bus
	port   Port
}

var (
	ErrWorkspaceNotFound = errors.New("workspace not found")
	ErrWorkspaceArchived = errors.New("workspace is archived")
	ErrTaskNotFound      = errors.New("task not found")
	ErrConflict          = errors.New("workspace task conflict")
)

var (
	taskHeadingPattern   = regexp.MustCompile(`^### (TASK-\d+[A-Za-z0-9]*(?:-[A-Za-z0-9]+)*)\s+(.+?)\s*$`)
	taskStatusPattern    = regexp.MustCompile(`^status:\s*(todo|doing|blocked|done)\s*$`)
	numericTaskIDPattern = regexp.MustCompile(`^TASK-(\d+)$`)
)

func NewService(port Port) *Service {
	return &Service{port: port}
}

func (s *Service) loadItems(root, workspaceID, scope string) ([]Item, DocumentSnapshot, error) {
	snapshot, err := s.port.Load(root, workspaceID, scope)
	if err != nil {
		return nil, DocumentSnapshot{}, err
	}

	// Handle empty/missing document
	if !snapshot.Exists {
		return nil, snapshot, nil
	}

	switch snapshot.Source {
	case SourceYAML:
		items, diags := ParseYAMLContent([]byte(snapshot.Content))
		if diags.HasErrors() {
			return nil, snapshot, fmt.Errorf("parse workspace.yaml: %s", strings.Join(diags.Errors, "; "))
		}
		return items, snapshot, nil

	default: // SourceMD or empty (default to MD for backward compat)
		doc, err := parseDocument(snapshot)
		if err != nil {
			return nil, snapshot, err
		}
		return doc.items(), snapshot, nil
	}
}

func (s *Service) Overview(root string, workspaceID string, scope string) (OverviewResult, error) {
	snapshot, err := s.port.Load(root, workspaceID, scope)
	if err != nil {
		return OverviewResult{}, err
	}
	if !snapshot.Exists {
		return OverviewResult{
			Path:     snapshot.Path,
			Overview: buildOverview(nil, ""),
		}, nil
	}
	switch snapshot.Source {
	case SourceYAML:
		items, diags := ParseYAMLContent([]byte(snapshot.Content))
		if diags.HasErrors() {
			return OverviewResult{
				Path: snapshot.Path,
				Overview: Overview{
					Summary: SummaryInvalid,
					Warning: strings.Join(diags.Errors, "; "),
				},
			}, nil
		}
		return OverviewResult{
			Path:     snapshot.Path,
			Overview: buildOverview(items, strings.Join(diags.Warnings, "; ")),
		}, nil
	default:
		doc, err := parseDocument(snapshot)
		if err != nil {
			if errors.Is(err, ErrConflict) {
				return OverviewResult{
					Path: snapshot.Path,
					Overview: Overview{
						Summary: SummaryInvalid,
						Warning: err.Error(),
					},
				}, nil
			}
			return OverviewResult{}, err
		}
		return OverviewResult{
			Path:     snapshot.Path,
			Overview: buildOverview(doc.items(), ""),
		}, nil
	}
}

func (s *Service) List(root string, workspaceID string, scope string) (ListResult, error) {
	items, snapshot, err := s.loadItems(root, workspaceID, scope)
	if err != nil {
		return ListResult{}, err
	}
	return ListResult{
		Path:     snapshot.Path,
		Overview: buildOverview(items, ""),
	}, nil
}

// Snapshot returns the task list plus an opaque document revision for an
// external compare-and-swap workflow.
func (s *Service) Snapshot(root string, workspaceID string, scope string) (TaskSnapshot, error) {
	items, snapshot, err := s.loadItems(root, workspaceID, scope)
	if err != nil {
		return TaskSnapshot{}, err
	}
	return TaskSnapshot{Items: cloneItems(items), Revision: taskDocumentRevision(snapshot)}, nil
}

// ApplyStatuses applies an exact batch of status replacements without the
// interactive transition restrictions. This is intentionally reserved for
// three-way external reconciliation, where cmux may legitimately move a task
// back from done to doing. The document port still performs its own CAS at
// Save, closing the race between this revision check and persistence.
func (s *Service) ApplyStatuses(
	root string,
	workspaceID string,
	scope string,
	expectedRevision string,
	changes []BatchStatusChange,
) (TaskSnapshot, error) {
	snapshot, err := s.port.Load(root, workspaceID, scope)
	if err != nil {
		return TaskSnapshot{}, err
	}
	if got := taskDocumentRevision(snapshot); got != strings.TrimSpace(expectedRevision) {
		return TaskSnapshot{}, newConflict("task document changed during reconciliation")
	}

	items, err := itemsFromDocumentSnapshot(snapshot)
	if err != nil {
		return TaskSnapshot{}, err
	}
	indexes := make(map[string]int, len(items))
	for i := range items {
		indexes[items[i].ID] = i
	}
	seen := make(map[string]struct{}, len(changes))
	changed := false
	for _, change := range changes {
		id := strings.TrimSpace(change.TaskID)
		if id == "" {
			return TaskSnapshot{}, newConflict("status batch contains an empty task id")
		}
		if _, duplicate := seen[id]; duplicate {
			return TaskSnapshot{}, newConflict("status batch contains duplicate task id: %s", id)
		}
		seen[id] = struct{}{}
		if !isValidStatus(change.From) || !isValidStatus(change.To) {
			return TaskSnapshot{}, newConflict("status batch contains invalid status for %s", id)
		}
		index, ok := indexes[id]
		if !ok {
			return TaskSnapshot{}, fmt.Errorf("%w: %s", ErrTaskNotFound, id)
		}
		if items[index].Status != change.From {
			return TaskSnapshot{}, newConflict(
				"task %s status changed from expected %s to %s",
				id,
				change.From,
				items[index].Status,
			)
		}
		if change.From != change.To {
			items[index].Status = change.To
			changed = true
		}
	}
	if !changed {
		return TaskSnapshot{Items: cloneItems(items), Revision: taskDocumentRevision(snapshot)}, nil
	}

	var rendered string
	switch snapshot.Source {
	case SourceYAML:
		content, renderErr := RenderWorkspaceYAML(items)
		if renderErr != nil {
			return TaskSnapshot{}, fmt.Errorf("render workspace.yaml: %w", renderErr)
		}
		rendered = string(content)
	default:
		doc, parseErr := parseDocument(snapshot)
		if parseErr != nil {
			return TaskSnapshot{}, parseErr
		}
		for _, change := range changes {
			task, ok := doc.findTask(strings.TrimSpace(change.TaskID))
			if !ok {
				return TaskSnapshot{}, fmt.Errorf("%w: %s", ErrTaskNotFound, strings.TrimSpace(change.TaskID))
			}
			task.Status = change.To
		}
		rendered = doc.render()
	}
	if err := s.port.Save(snapshot, rendered); err != nil {
		return TaskSnapshot{}, err
	}
	next := snapshot
	next.Exists = true
	next.Content = rendered
	return TaskSnapshot{Items: cloneItems(items), Revision: taskDocumentRevision(next)}, nil
}

func itemsFromDocumentSnapshot(snapshot DocumentSnapshot) ([]Item, error) {
	if !snapshot.Exists {
		return nil, nil
	}
	if snapshot.Source == SourceYAML {
		items, diags := ParseYAMLContent([]byte(snapshot.Content))
		if diags.HasErrors() {
			return nil, fmt.Errorf("parse workspace.yaml: %s", strings.Join(diags.Errors, "; "))
		}
		return items, nil
	}
	doc, err := parseDocument(snapshot)
	if err != nil {
		return nil, err
	}
	return doc.items(), nil
}

func taskDocumentRevision(snapshot DocumentSnapshot) string {
	payload := strings.Join([]string{
		filepathCleanForRevision(snapshot.Path),
		strconv.FormatBool(snapshot.Exists),
		strings.TrimSpace(snapshot.Source),
		snapshot.Content,
	}, "\x00")
	digest := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(digest[:])
}

func filepathCleanForRevision(path string) string {
	// Avoid importing path/filepath into this application parser solely for an
	// opaque token: normalizing separators is unnecessary because the port
	// returns the same canonical path throughout a transaction.
	return strings.TrimSpace(path)
}

func (s *Service) View(root string, workspaceID string, scope string) (ViewModel, error) {
	items, snapshot, err := s.loadItems(root, workspaceID, scope)
	if err != nil {
		return ViewModel{}, err
	}
	overview := buildOverview(items, "")
	return ViewModel{
		WorkspaceID:  workspaceID,
		Path:         snapshot.Path,
		CurrentState: currentTaskText(overview.Items),
		Next:         nextTaskText(overview.Items),
		Items:        append([]Item{}, overview.Items...),
		Groups: []ViewGroup{
			{Status: StatusDoing, Title: "Doing", Items: overview.ItemsByStatus(StatusDoing)},
			{Status: StatusBlocked, Title: "Blocked", Items: overview.ItemsByStatus(StatusBlocked)},
			{Status: StatusTodo, Title: "Todo", Items: overview.ItemsByStatus(StatusTodo)},
			{Status: StatusDone, Title: "Done", Items: overview.ItemsByStatus(StatusDone)},
		},
		Empty: overview.Counts.Total == 0,
	}, nil
}

func (s *Service) Add(root string, workspaceID string, title string, description string) (AddResult, error) {
	snapshot, err := s.port.Load(root, workspaceID, "active")
	if err != nil {
		return AddResult{}, err
	}

	trimmedTitle := strings.TrimSpace(title)
	if trimmedTitle == "" {
		return AddResult{}, fmt.Errorf("title is required")
	}

	// Read existing items based on source
	var items []Item
	switch snapshot.Source {
	case SourceYAML:
		var diags Diagnostics
		items, diags = ParseYAMLContent([]byte(snapshot.Content))
		if diags.HasErrors() {
			return AddResult{}, fmt.Errorf("parse workspace.yaml: %s", strings.Join(diags.Errors, "; "))
		}
	default: // MD or empty
		if snapshot.Exists && snapshot.Content != "" {
			doc, err := parseDocument(snapshot)
			if err != nil {
				return AddResult{}, err
			}
			items = doc.items()
		}
	}

	newID := nextTaskID(items)
	item := Item{
		ID:          newID,
		Title:       trimmedTitle,
		Status:      StatusTodo,
		Description: normalizeDescription(description),
		DependsOn:   []string{},
	}

	switch snapshot.Source {
	case SourceYAML:
		items = append(items, item)
		rendered, err := RenderWorkspaceYAML(items)
		if err != nil {
			return AddResult{}, fmt.Errorf("render workspace.yaml: %w", err)
		}
		if err := s.saveSnapshot(snapshot, string(rendered)); err != nil {
			return AddResult{}, err
		}
		s.publish(root, workspaceID, item.ID, lifecycle.TaskCreated)
		return AddResult{Path: snapshot.Path, Task: item}, nil
	default: // MD or empty -> create workspace.md
		var doc *parsedDocument
		if snapshot.Exists && snapshot.Content != "" {
			doc, err = parseDocument(snapshot)
			if err != nil {
				return AddResult{}, err
			}
		} else {
			doc = new(parsedDocument)
		}
		doc.ensureTasksSection()
		doc.appendTask(item)
		if err := s.saveSnapshot(snapshot, doc.render()); err != nil {
			return AddResult{}, err
		}
		s.publish(root, workspaceID, item.ID, lifecycle.TaskCreated)
		return AddResult{Path: snapshot.Path, Task: item}, nil
	}
}

func (s *Service) saveSnapshot(snapshot DocumentSnapshot, content string) error {
	if err := s.port.Save(snapshot, content); err != nil {
		return err
	}
	return nil
}

func ParseStatus(raw string) (Status, error) {
	switch Status(strings.TrimSpace(raw)) {
	case StatusTodo:
		return StatusTodo, nil
	case StatusDoing:
		return StatusDoing, nil
	case StatusBlocked:
		return StatusBlocked, nil
	case StatusDone:
		return StatusDone, nil
	default:
		return "", fmt.Errorf("unsupported task status: %q", strings.TrimSpace(raw))
	}
}

func AllowedTransitions(current Status) []Status {
	switch current {
	case StatusTodo:
		return []Status{StatusDoing, StatusBlocked, StatusDone}
	case StatusDoing:
		return []Status{StatusTodo, StatusBlocked, StatusDone}
	case StatusBlocked:
		return []Status{StatusTodo, StatusDoing, StatusDone}
	case StatusDone:
		return []Status{StatusTodo}
	default:
		return nil
	}
}

func (s *Service) Status(root string, workspaceID string, taskID string, next Status) (TransitionResult, error) {
	result, err := s.transition(root, workspaceID, taskID, next)
	if err == nil && result.Task.Changed && result.Task.Status == StatusDone {
		s.publish(root, workspaceID, result.Task.ID, lifecycle.TaskCompleted)
	}
	return result, err
}

func (s *Service) publish(root, id, task string, fact lifecycle.Fact) {
	if s.Events == nil {
		return
	}
	path := "workspaces/" + id
	target := lifecycle.NewTarget(root, id, path, path)
	target.TaskID = task
	s.Events.Publish(context.Background(), fact, target)
}

func (s *Service) Start(root string, workspaceID string, taskID string) (TransitionResult, error) {
	return s.Status(root, workspaceID, taskID, StatusDoing)
}

func (s *Service) Block(root string, workspaceID string, taskID string) (TransitionResult, error) {
	return s.Status(root, workspaceID, taskID, StatusBlocked)
}

func (s *Service) Done(root string, workspaceID string, taskID string) (TransitionResult, error) {
	return s.Status(root, workspaceID, taskID, StatusDone)
}

func (s *Service) transition(root string, workspaceID string, taskID string, next Status) (TransitionResult, error) {
	snapshot, err := s.port.Load(root, workspaceID, "active")
	if err != nil {
		return TransitionResult{}, err
	}

	targetID := strings.TrimSpace(taskID)
	if targetID == "" {
		return TransitionResult{}, fmt.Errorf("%w: %s", ErrTaskNotFound, targetID)
	}

	switch snapshot.Source {
	case SourceYAML:
		return s.transitionYAML(snapshot, targetID, next)
	default: // MD or empty
		return s.transitionMD(snapshot, targetID, next)
	}
}

func (s *Service) transitionYAML(snapshot DocumentSnapshot, taskID string, next Status) (TransitionResult, error) {
	items, diags := ParseYAMLContent([]byte(snapshot.Content))
	if diags.HasErrors() {
		return TransitionResult{}, fmt.Errorf("parse workspace.yaml: %s", strings.Join(diags.Errors, "; "))
	}

	idx := -1
	for i, item := range items {
		if item.ID == taskID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return TransitionResult{}, fmt.Errorf("%w: %s", ErrTaskNotFound, taskID)
	}

	previous := items[idx].Status
	changed, err := applyTransition(&items[idx], next)
	if err != nil {
		return TransitionResult{}, err
	}

	if changed {
		rendered, err := RenderWorkspaceYAML(items)
		if err != nil {
			return TransitionResult{}, fmt.Errorf("render workspace.yaml: %w", err)
		}
		if err := s.port.Save(snapshot, string(rendered)); err != nil {
			return TransitionResult{}, err
		}
	}

	return TransitionResult{
		Path: snapshot.Path,
		Task: Change{
			ID:             items[idx].ID,
			Title:          items[idx].Title,
			PreviousStatus: previous,
			Status:         items[idx].Status,
			Changed:        changed,
		},
	}, nil
}

func (s *Service) transitionMD(snapshot DocumentSnapshot, taskID string, next Status) (TransitionResult, error) {
	doc, err := parseDocument(snapshot)
	if err != nil {
		return TransitionResult{}, err
	}

	targetID := strings.TrimSpace(taskID)
	task, ok := doc.findTask(targetID)
	if !ok {
		return TransitionResult{}, fmt.Errorf("%w: %s", ErrTaskNotFound, targetID)
	}

	previous := task.Status
	changed, err := applyTransition(task, next)
	if err != nil {
		return TransitionResult{}, err
	}
	if changed {
		if err := s.port.Save(snapshot, doc.render()); err != nil {
			return TransitionResult{}, err
		}
	}

	return TransitionResult{
		Path: snapshot.Path,
		Task: Change{
			ID:             task.ID,
			Title:          task.Title,
			PreviousStatus: previous,
			Status:         task.Status,
			Changed:        changed,
		},
	}, nil
}

func applyTransition(task *Item, next Status) (bool, error) {
	if task.Status == next {
		return false, nil
	}
	for _, allowed := range AllowedTransitions(task.Status) {
		if allowed == next {
			task.Status = next
			return true, nil
		}
	}
	return false, newConflict("cannot transition %s from %s to %s", task.ID, task.Status, next)
}

func (s *Service) loadDocument(root string, workspaceID string, scope string) (*parsedDocument, DocumentSnapshot, error) {
	snapshot, err := s.port.Load(root, workspaceID, scope)
	if err != nil {
		return nil, DocumentSnapshot{}, err
	}
	doc, err := parseDocument(snapshot)
	if err != nil {
		return nil, DocumentSnapshot{}, err
	}
	return doc, snapshot, nil
}

func (o Overview) SummaryText() string {
	switch o.Summary {
	case "", SummaryEmpty:
		return "tasks: empty"
	case SummaryInvalid:
		return "tasks: invalid"
	default:
		return fmt.Sprintf(
			"tasks: %d total (doing %d, blocked %d, todo %d, done %d)",
			o.Counts.Total,
			o.Counts.Doing,
			o.Counts.Blocked,
			o.Counts.Todo,
			o.Counts.Done,
		)
	}
}

func (o Overview) ItemsByStatus(status Status) []Item {
	out := make([]Item, 0, len(o.Items))
	for _, item := range o.Items {
		if item.Status == status {
			out = append(out, item)
		}
	}
	return out
}

func buildOverview(items []Item, warning string) Overview {
	if len(items) == 0 {
		return Overview{
			Summary:   SummaryEmpty,
			TaskState: TaskStateEmpty,
			Counts:    Counts{},
			Items:     nil,
			Warning:   warning,
		}
	}

	counts := Counts{Total: len(items)}
	hasDoing := false
	hasDone := false
	hasUnfinished := false
	allUnfinishedBlocked := true
	for _, item := range items {
		switch item.Status {
		case StatusDoing:
			counts.Doing++
			hasDoing = true
			hasUnfinished = true
			allUnfinishedBlocked = false
		case StatusBlocked:
			counts.Blocked++
			hasUnfinished = true
		case StatusDone:
			counts.Done++
			hasDone = true
		default:
			counts.Todo++
			hasUnfinished = true
			allUnfinishedBlocked = false
		}
	}

	taskState := TaskStateTodo
	switch {
	case counts.Total == 0:
		taskState = TaskStateEmpty
	case counts.Done == counts.Total:
		taskState = TaskStateDone
	case allUnfinishedBlocked:
		taskState = TaskStateBlocked
	case hasDoing || (hasDone && hasUnfinished):
		taskState = TaskStateDoing
	default:
		taskState = TaskStateTodo
	}

	return Overview{
		Summary:   SummaryCounts,
		TaskState: taskState,
		Counts:    counts,
		Items:     cloneItems(items),
		Warning:   warning,
	}
}

type parsedDocument struct {
	path              string
	exists            bool
	before            []string
	currentStateLines []string
	hasCurrentState   bool
	nextLines         []string
	hasNext           bool
	segments          []sectionSegment
	after             []string
	hasTasksSection   bool
}

type sectionSegment struct {
	isTask bool
	task   Item
	raw    []string
}

func parseDocument(snapshot DocumentSnapshot) (*parsedDocument, error) {
	lines := splitNormalizedLines(snapshot.Content)
	doc := &parsedDocument{
		path:   snapshot.Path,
		exists: snapshot.Exists,
	}
	currentStateStart := -1
	nextStart := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == "## Current State" {
			currentStateStart = i
		}
		if strings.TrimSpace(line) == "## Next" {
			nextStart = i
		}
	}
	sectionStart := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == "## Tasks" {
			sectionStart = i
			break
		}
	}
	if sectionStart < 0 {
		doc.before = cloneLines(lines)
		if currentStateStart >= 0 {
			currentStateEnd := len(lines)
			for i := currentStateStart + 1; i < len(lines); i++ {
				if isLevel2Heading(lines[i]) {
					currentStateEnd = i
					break
				}
			}
			doc.before = cloneLines(lines[:currentStateStart])
			doc.currentStateLines = trimBlankLines(lines[currentStateStart+1 : currentStateEnd])
			doc.after = cloneLines(lines[currentStateEnd:])
			doc.hasCurrentState = true
		}
		if nextStart >= 0 {
			doc.consumeNext(lines, nextStart, len(lines))
		}
		doc.before = cloneLines(lines)
		for _, r := range managedSectionRangesBeforeTasks(lines, len(lines), currentStateStart, nextStart) {
			doc.before = append(doc.before[:r.start], doc.before[r.end:]...)
		}
		doc.after = nil
		return doc, nil
	}
	doc.before = cloneLines(lines[:sectionStart])
	if currentStateStart >= 0 && currentStateStart < sectionStart {
		currentStateEnd := sectionEndInRange(lines, currentStateStart, sectionStart)
		doc.currentStateLines = trimBlankLines(lines[currentStateStart+1 : currentStateEnd])
		doc.hasCurrentState = true
	}
	if nextStart >= 0 && nextStart < sectionStart {
		doc.consumeNext(lines, nextStart, sectionStart)
	}
	for _, r := range managedSectionRangesBeforeTasks(lines, sectionStart, currentStateStart, nextStart) {
		doc.before = append(doc.before[:r.start], doc.before[r.end:]...)
	}
	sectionEnd := len(lines)
	for i := sectionStart + 1; i < len(lines); i++ {
		if isLevel2Heading(lines[i]) {
			sectionEnd = i
			break
		}
	}
	segments, err := parseSectionBody(lines[sectionStart+1 : sectionEnd])
	if err != nil {
		return nil, err
	}
	doc.segments = segments
	doc.after = cloneLines(lines[sectionEnd:])
	doc.hasTasksSection = true
	return doc, nil
}

func parseSectionBody(lines []string) ([]sectionSegment, error) {
	segments := make([]sectionSegment, 0, 8)
	seenIDs := map[string]struct{}{}
	freeformStart := 0
	i := 0

	flushFreeform := func(end int) {
		if end <= freeformStart {
			return
		}
		raw := cloneLines(lines[freeformStart:end])
		if len(raw) == 0 {
			return
		}
		segments = append(segments, sectionSegment{raw: raw})
	}

	for i < len(lines) {
		if !strings.HasPrefix(lines[i], "### TASK-") {
			i++
			continue
		}
		flushFreeform(i)

		next := i + 1
		for next < len(lines) && !strings.HasPrefix(lines[next], "### TASK-") {
			next++
		}
		end := next
		for end > i && strings.TrimSpace(lines[end-1]) == "" {
			end--
		}
		item, err := parseTaskBlock(lines[i:end])
		if err != nil {
			return nil, err
		}
		if _, ok := seenIDs[item.ID]; ok {
			return nil, newConflict("duplicate task id: %s", item.ID)
		}
		seenIDs[item.ID] = struct{}{}
		segments = append(segments, sectionSegment{isTask: true, task: item})
		freeformStart = end
		i = next
	}

	flushFreeform(len(lines))
	return segments, nil
}

type lineRange struct {
	start int
	end   int
}

func managedSectionRangesBeforeTasks(lines []string, limit int, starts ...int) []lineRange {
	ranges := make([]lineRange, 0, len(starts))
	for _, start := range starts {
		if start < 0 || start >= limit {
			continue
		}
		ranges = append(ranges, lineRange{start: start, end: sectionEndInRange(lines, start, limit)})
	}
	sort.Slice(ranges, func(i, j int) bool {
		return ranges[i].start > ranges[j].start
	})
	return ranges
}

func sectionEndInRange(lines []string, start int, limit int) int {
	end := limit
	for i := start + 1; i < limit; i++ {
		if isLevel2Heading(lines[i]) {
			end = i
			break
		}
	}
	return end
}

func parseTaskBlock(lines []string) (Item, error) {
	if len(lines) == 0 {
		return Item{}, newConflict("empty task block")
	}
	matches := taskHeadingPattern.FindStringSubmatch(strings.TrimSpace(lines[0]))
	if len(matches) != 3 {
		return Item{}, newConflict("invalid task heading: %s", strings.TrimSpace(lines[0]))
	}
	title := strings.TrimSpace(matches[2])
	if title == "" {
		return Item{}, newConflict("invalid task heading: %s", strings.TrimSpace(lines[0]))
	}
	if len(lines) < 2 {
		return Item{}, newConflict("missing status for %s", matches[1])
	}
	statusMatches := taskStatusPattern.FindStringSubmatch(strings.TrimSpace(lines[1]))
	if len(statusMatches) != 2 {
		return Item{}, newConflict("invalid status for %s", matches[1])
	}
	description := ""
	if len(lines) > 2 {
		description = normalizeDescription(strings.Join(lines[2:], "\n"))
	}
	return Item{
		ID:          matches[1],
		Title:       title,
		Status:      Status(statusMatches[1]),
		Description: description,
		DependsOn:   []string{},
	}, nil
}

func trimBlankLines(lines []string) []string {
	start := 0
	for start < len(lines) && strings.TrimSpace(lines[start]) == "" {
		start++
	}
	end := len(lines)
	for end > start && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	return cloneLines(lines[start:end])
}

func (d *parsedDocument) currentState() string {
	return strings.TrimSpace(strings.Join(d.currentStateLines, "\n"))
}

func (d *parsedDocument) next() string {
	return strings.TrimSpace(strings.Join(d.nextLines, "\n"))
}

func currentTaskText(items []Item) string {
	for _, item := range items {
		if item.Status == StatusDoing {
			return taskDisplayText(item)
		}
	}
	return ""
}

func nextTaskText(items []Item) string {
	start := 0
	for i, item := range items {
		if item.Status == StatusDoing {
			start = i + 1
		}
	}
	for i := start; i < len(items); i++ {
		if items[i].Status == StatusTodo {
			return taskDisplayText(items[i])
		}
	}
	for i := 0; i < start && i < len(items); i++ {
		if items[i].Status == StatusTodo {
			return taskDisplayText(items[i])
		}
	}
	return ""
}

func taskDisplayText(item Item) string {
	if description := normalizeDescription(item.Description); description != "" {
		return description
	}
	return strings.TrimSpace(item.Title)
}

func (d *parsedDocument) consumeNext(lines []string, nextStart int, limit int) {
	nextEnd := limit
	for i := nextStart + 1; i < limit; i++ {
		if isLevel2Heading(lines[i]) {
			nextEnd = i
			break
		}
	}
	d.nextLines = trimBlankLines(lines[nextStart+1 : nextEnd])
	d.hasNext = true
}

func (d *parsedDocument) ensureTasksSection() {
	if d.hasTasksSection {
		return
	}
	d.hasTasksSection = true
	d.segments = nil
	d.after = nil
	if len(d.before) == 0 {
		d.before = []string{"# Workspace"}
	}
	if len(d.before) > 0 && strings.TrimSpace(d.before[len(d.before)-1]) != "" {
		d.before = append(d.before, "")
	}
}

func (d *parsedDocument) appendTask(item Item) {
	if len(d.segments) > 0 {
		last := &d.segments[len(d.segments)-1]
		switch {
		case last.isTask:
			d.segments = append(d.segments, sectionSegment{raw: []string{""}})
		case len(last.raw) > 0 && strings.TrimSpace(last.raw[len(last.raw)-1]) != "":
			last.raw = append(last.raw, "")
		}
	}
	d.segments = append(d.segments, sectionSegment{isTask: true, task: item})
}

func (d *parsedDocument) findTask(taskID string) (*Item, bool) {
	for i := range d.segments {
		if !d.segments[i].isTask {
			continue
		}
		if d.segments[i].task.ID == taskID {
			return &d.segments[i].task, true
		}
	}
	return nil, false
}

func (d *parsedDocument) items() []Item {
	items := make([]Item, 0, len(d.segments))
	for _, segment := range d.segments {
		if segment.isTask {
			items = append(items, segment.task)
		}
	}
	return items
}

func (d *parsedDocument) render() string {
	lines := make([]string, 0, len(d.before)+len(d.after)+8)
	lines = append(lines, d.before...)
	if d.hasTasksSection {
		if len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) != "" {
			lines = append(lines, "")
		}
		lines = append(lines, "## Tasks")
		body := renderSectionSegments(d.segments)
		if len(body) > 0 && strings.TrimSpace(body[0]) != "" {
			lines = append(lines, "")
		}
		lines = append(lines, body...)
		lines = append(lines, d.after...)
	}
	out := strings.Join(lines, "\n")
	if strings.TrimSpace(out) == "" && !d.hasTasksSection {
		return ""
	}
	if !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return out
}

func renderSectionSegments(segments []sectionSegment) []string {
	lines := make([]string, 0, len(segments)*4)
	prevTask := false
	for _, segment := range segments {
		if segment.isTask {
			if prevTask && len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) != "" {
				lines = append(lines, "")
			}
			lines = append(lines, renderTaskLines(segment.task)...)
			prevTask = true
			continue
		}
		lines = append(lines, segment.raw...)
		prevTask = false
	}
	return lines
}

func renderTaskLines(item Item) []string {
	lines := []string{
		fmt.Sprintf("### %s %s", item.ID, item.Title),
		fmt.Sprintf("status: %s", item.Status),
	}
	if description := normalizeDescription(item.Description); description != "" {
		lines = append(lines, "")
		lines = append(lines, strings.Split(description, "\n")...)
	}
	return lines
}

func nextTaskID(items []Item) string {
	maxValue := 0
	width := 3
	for _, item := range items {
		matches := numericTaskIDPattern.FindStringSubmatch(item.ID)
		if len(matches) != 2 {
			continue
		}
		value, err := strconv.Atoi(matches[1])
		if err != nil {
			continue
		}
		if value > maxValue {
			maxValue = value
		}
		if len(matches[1]) > width {
			width = len(matches[1])
		}
	}
	next := maxValue + 1
	if digits := len(strconv.Itoa(next)); digits > width {
		width = digits
	}
	return fmt.Sprintf("TASK-%0*d", width, next)
}

func splitNormalizedLines(content string) []string {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	normalized = strings.TrimSuffix(normalized, "\n")
	if normalized == "" {
		return nil
	}
	return strings.Split(normalized, "\n")
}

func isLevel2Heading(line string) bool {
	return strings.HasPrefix(line, "## ") && !strings.HasPrefix(line, "###")
}

func normalizeDescription(description string) string {
	trimmed := strings.ReplaceAll(description, "\r\n", "\n")
	trimmed = strings.Trim(trimmed, "\n")
	if strings.TrimSpace(trimmed) == "" {
		return ""
	}
	return trimmed
}

func cloneItems(items []Item) []Item {
	if len(items) == 0 {
		return nil
	}
	out := make([]Item, len(items))
	for i := range items {
		out[i] = items[i]
		out[i].DependsOn = cloneStringSlice(items[i].DependsOn)
	}
	return out
}

func cloneStringSlice(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}
	out := make([]string, len(values))
	copy(out, values)
	return out
}

func cloneLines(lines []string) []string {
	if len(lines) == 0 {
		return nil
	}
	out := make([]string, len(lines))
	copy(out, lines)
	return out
}

func newConflict(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrConflict, fmt.Sprintf(format, args...))
}

// ParseYAMLContent parses workspace.yaml content and returns (items, diagnostics).
// If the YAML is invalid or fails schema validation, items will be nil and diagnostics
// will contain errors. Warnings are always preserved.
func ParseYAMLContent(content []byte) ([]Item, Diagnostics) {
	ws, err := ParseYAMLWorkspace(content)
	if err != nil {
		return nil, Diagnostics{Errors: []string{err.Error()}}
	}
	items, diags := Validate(ws)
	return items, diags
}

// RenderWorkspaceYAML renders an in-memory set of Items back to workspace.yaml format.
// It generates IDs if not provided and preserves task order.
func RenderWorkspaceYAML(items []Item) ([]byte, error) {
	ws := &YAMLWorkspace{
		SchemaVersion: 1,
		Tasks:         make([]YAMLTask, 0, len(items)),
	}
	for _, item := range items {
		t := YAMLTask{
			ID:          item.ID,
			Title:       item.Title,
			Status:      item.Status,
			Description: item.Description,
			DependsOn:   cloneStringSlice(item.DependsOn),
		}
		ws.Tasks = append(ws.Tasks, t)
	}
	return yaml.Marshal(ws)
}

// YAMLTaskList represents the list of items with YAML metadata for round-tripping.
type YAMLTaskList struct {
	SchemaVersion int        `yaml:"schema_version"`
	Tasks         []YAMLItem `yaml:"tasks"`
}

// YAMLItem is a single item in the YAML task list.
type YAMLItem struct {
	ID          string   `yaml:"id"`
	Title       string   `yaml:"title"`
	Status      Status   `yaml:"status"`
	Description string   `yaml:"description,omitempty"`
	DependsOn   []string `yaml:"depends_on"`
}

// ToYAMLTaskList converts Item slices to YAMLTaskList for round-tripping.
func ToYAMLTaskList(items []Item) *YAMLTaskList {
	if len(items) == 0 {
		return &YAMLTaskList{SchemaVersion: 1, Tasks: []YAMLItem{}}
	}
	tasks := make([]YAMLItem, len(items))
	for i, item := range items {
		tasks[i] = YAMLItem{
			ID:          item.ID,
			Title:       item.Title,
			Status:      item.Status,
			Description: item.Description,
			DependsOn:   cloneStringSlice(item.DependsOn),
		}
	}
	return &YAMLTaskList{SchemaVersion: 1, Tasks: tasks}
}

// FromItems converts YAMLItem slices back to Item slices.
func FromItems(yamlTasks []YAMLItem) []Item {
	items := make([]Item, len(yamlTasks))
	for i, t := range yamlTasks {
		items[i] = Item{
			ID:          t.ID,
			Title:       t.Title,
			Status:      t.Status,
			Description: t.Description,
			DependsOn:   cloneStringSlice(t.DependsOn),
		}
	}
	return items
}

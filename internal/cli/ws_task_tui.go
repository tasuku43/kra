package cli

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/mattn/go-isatty"
	"github.com/tasuku43/kra/internal/app/wstask"
)

type wsTaskTUIOptions struct {
	target      wsTaskTargetOptions
	todoOnly    bool
	includeDone bool
	noColor     bool
	refresh     time.Duration
}

type wsTaskTUIRow struct {
	WorkspaceID string
	TaskID      string
	Item        wstask.Item
	Y           int
}

type wsTaskTUISummary struct {
	Total   int
	Done    int
	Todo    int
	Doing   int
	Blocked int
}

type wsTaskTUITickMsg time.Time
type wsTaskTUIMode string

const (
	wsTaskTUIModeRead        wsTaskTUIMode = "read"
	wsTaskTUIModeWrite       wsTaskTUIMode = "write"
	wsTaskTUIBodyTopY                      = 2
	wsTaskTUIRootContentTopY               = 3
)

type wsTaskTUIModel struct {
	root    string
	target  wsTaskTarget
	opts    wsTaskTUIOptions
	service *wstask.Service

	model    wstask.ViewModel
	full     wstask.ViewModel
	rows     []wsTaskTUIRow
	cursor   int
	scroll   int
	width    int
	height   int
	message  string
	err      error
	quit     bool
	mode     wsTaskTUIMode
	showDone bool

	useColor bool
}

func (c *CLI) runWSTaskTUI(args []string) int {
	return c.runWSStatus(args)
}

func (c *CLI) runWSStatus(args []string) int {
	opts, err := parseWSTaskTUIOptions(args)
	if err != nil {
		if err == errHelpRequested {
			c.printWSStatusUsage(c.Out)
			return exitOK
		}
		fmt.Fprintf(c.Err, "%v\n", err)
		c.printWSStatusUsage(c.Err)
		return exitUsage
	}

	root := ""
	target := wsTaskTarget{}
	if opts.target.useAll {
		resolvedRoot, code := c.resolveRootForRootCommand("human", "ws.task.tui")
		if code != exitOK {
			return code
		}
		root = resolvedRoot
	} else {
		resolvedTarget, resolvedRoot, _, code := c.resolveWSTaskTarget(opts.target, "tui", "human", false, "active")
		if code != exitOK {
			return code
		}
		target = resolvedTarget
		root = resolvedRoot
	}

	inFile, ok := c.In.(*os.File)
	if !ok || !isatty.IsTerminal(inFile.Fd()) {
		fmt.Fprintln(c.Err, "interactive task TUI requires a TTY")
		return exitError
	}
	useColor := writerSupportsColor(c.Out) && !opts.noColor
	err = runWSTaskTUI(inFile, c.Out, root, target, opts, useColor, c.workspaceTasks())
	if err != nil {
		fmt.Fprintf(c.Err, "ws status: %v\n", err)
		return exitError
	}
	return exitOK
}

func runWSTaskTUI(in *os.File, out io.Writer, root string, target wsTaskTarget, opts wsTaskTUIOptions, useColor bool, svc *wstask.Service) error {
	model := newWSTaskTUIModelWithService(root, target, opts, svc, useColor)
	program := newWSTaskTUIProgram(in, out, model)
	_, err := program.Run()
	return err
}

func newWSTaskTUIProgram(in *os.File, out io.Writer, model wsTaskTUIModel) *tea.Program {
	return tea.NewProgram(
		model,
		tea.WithInput(in),
		tea.WithOutput(out),
		tea.WithoutSignalHandler(),
		tea.WithAltScreen(),
		tea.WithMouseCellMotion(),
	)
}

func newWSTaskTUIModel(root string, target wsTaskTarget, opts wsTaskTUIOptions, useColor bool) wsTaskTUIModel {
	return newWSTaskTUIModelWithService(root, target, opts, newWorkspaceTaskService(), useColor)
}

func newWSTaskTUIModelWithService(root string, target wsTaskTarget, opts wsTaskTUIOptions, service *wstask.Service, useColor bool) wsTaskTUIModel {
	if opts.refresh <= 0 {
		opts.refresh = 2 * time.Second
	}
	m := wsTaskTUIModel{
		root:     root,
		target:   target,
		opts:     opts,
		service:  service,
		width:    80,
		height:   24,
		mode:     wsTaskTUIModeRead,
		showDone: !opts.todoOnly || opts.includeDone,
		useColor: useColor,
	}
	m.reload("")
	return m
}

func (m wsTaskTUIModel) Init() tea.Cmd {
	return wsTaskTUITick(m.opts.refresh)
}

func wsTaskTUITick(refresh time.Duration) tea.Cmd {
	return tea.Tick(refresh, func(t time.Time) tea.Msg {
		return wsTaskTUITickMsg(t)
	})
}

func (m wsTaskTUIModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if msg.Width > 0 {
			m.width = msg.Width
		}
		if msg.Height > 0 {
			m.height = msg.Height
		}
		m.rows = buildWSTaskTUIRows(m.model, m.width)
		m.ensureCursorVisible()
		return m, nil
	case wsTaskTUITickMsg:
		before := renderWSTaskViewModelKey(m.model)
		m.reload(m.message)
		after := renderWSTaskViewModelKey(m.model)
		if before == after {
			return m, wsTaskTUITick(m.opts.refresh)
		}
		return m, wsTaskTUITick(m.opts.refresh)
	case tea.MouseMsg:
		switch msg.Type {
		case tea.MouseWheelUp:
			m.scrollBy(-3)
			return m, nil
		case tea.MouseWheelDown:
			m.scrollBy(3)
			return m, nil
		}
		if msg.Type == tea.MouseLeft || msg.Type == tea.MouseRelease {
			idx := m.rowIndexAtY(msg.Y)
			if idx < 0 {
				return m, nil
			}
			m.cursor = idx
			if m.mode == wsTaskTUIModeWrite && msg.Type == tea.MouseLeft {
				return m.toggleRow(idx)
			}
		}
		return m, nil
	case tea.KeyMsg:
		switch msg.Type {
		case tea.KeyCtrlC:
			m.quit = true
			return m, tea.Quit
		case tea.KeyEsc:
			if m.mode == wsTaskTUIModeWrite {
				m.mode = wsTaskTUIModeRead
				m.message = "read mode"
				return m, nil
			}
			return m, nil
		case tea.KeyUp:
			if m.cursor > 0 {
				m.cursor--
			}
			m.ensureCursorVisible()
			return m, nil
		case tea.KeyDown:
			if m.cursor < len(m.rows)-1 {
				m.cursor++
			}
			m.ensureCursorVisible()
			return m, nil
		case tea.KeyPgUp:
			m.scrollBy(-m.viewportHeight())
			return m, nil
		case tea.KeyPgDown:
			m.scrollBy(m.viewportHeight())
			return m, nil
		case tea.KeyHome:
			m.cursor = 0
			m.scroll = 0
			return m, nil
		case tea.KeyEnd:
			if len(m.rows) > 0 {
				m.cursor = len(m.rows) - 1
			}
			m.scroll = m.maxScroll()
			return m, nil
		case tea.KeyEnter, tea.KeySpace:
			if m.mode != wsTaskTUIModeWrite {
				m.message = "read mode: press i to edit"
				return m, nil
			}
			return m.toggleRow(m.cursor)
		}
		if msg.Type == tea.KeyRunes && len(msg.Runes) == 1 {
			switch msg.Runes[0] {
			case 'q':
				m.quit = true
				return m, tea.Quit
			case 'h':
				m.showDone = !m.showDone
				message := "done hidden"
				if m.showDone {
					message = "done shown"
				}
				m.reload(message)
				return m, nil
			case 'i':
				m.mode = wsTaskTUIModeWrite
				m.message = "write mode"
				return m, nil
			case 'd':
				if m.mode != wsTaskTUIModeWrite {
					m.message = "read mode: press i to edit"
					return m, nil
				}
				return m.setRowStatus(m.cursor, wstask.StatusDone)
			case 't':
				if m.mode != wsTaskTUIModeWrite {
					m.message = "read mode: press i to edit"
					return m, nil
				}
				return m.setRowStatus(m.cursor, wstask.StatusTodo)
			case 'g':
				if m.mode != wsTaskTUIModeWrite {
					m.message = "read mode: press i to edit"
					return m, nil
				}
				return m.setRowStatus(m.cursor, wstask.StatusDoing)
			case 'b':
				if m.mode != wsTaskTUIModeWrite {
					m.message = "read mode: press i to edit"
					return m, nil
				}
				return m.setRowStatus(m.cursor, wstask.StatusBlocked)
			}
		}
	}
	return m, nil
}

func (m wsTaskTUIModel) View() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s  %s  %s\n\n", styleBold("TASKS", m.useColor), styleAccent(m.model.WorkspaceID, m.useColor), styleMuted("mode: "+string(m.mode), m.useColor))
	if m.err != nil {
		fmt.Fprintf(&b, "%s\n\n", styleError(fmt.Sprintf("error: %v", m.err), m.useColor))
	} else if m.full.Empty {
		fmt.Fprintf(&b, "%s\n\n", styleMuted("No structured tasks.", m.useColor))
	} else if m.model.Empty {
		fmt.Fprintf(&b, "%s\n", m.renderSummary(summarizeWSTaskItems(m.full.Items)))
		m.writeScrollHint(&b)
		fmt.Fprintf(&b, "%s\n", styleMuted("No visible tasks. Press h to show done.", m.useColor))
	} else if len(m.model.Workspaces) > 0 {
		m.writeScrollHint(&b)
		fullY := wsTaskTUIRootContentTopY - 1
		for _, workspace := range m.model.Workspaces {
			fullY++
			line := m.renderWorkspaceHeading(workspace)
			m.writeVisibleLine(&b, fullY, line)
			for _, summaryLine := range strings.Split(m.renderSummary(m.workspaceSummary(workspace.ID, workspace.Items)), "\n") {
				fullY++
				m.writeVisibleLine(&b, fullY, summaryLine)
			}
			stateLines := workspaceStateDisplayLines(joinWorkspaceState(workspace.CurrentState, workspace.Next), m.width)
			if len(stateLines) > 0 {
				for _, stateLine := range stateLines {
					fullY++
					m.writeVisibleLine(&b, fullY, renderWorkspaceStateLine(stateLine, m.useColor))
				}
			} else {
				fullY++
				m.writeVisibleLine(&b, fullY, styleMuted(taskStateHint(workspace.Items, m.workspaceSummary(workspace.ID, workspace.Items), m.width), m.useColor))
			}
			fullY++
			m.writeVisibleLine(&b, fullY, "")
		}
	} else {
		fullY := wsTaskTUIBodyTopY - 1
		m.writeCurrentState(&b, &fullY)
		for _, summaryLine := range strings.Split(m.renderSummary(summarizeWSTaskItems(m.full.Items)), "\n") {
			fullY++
			m.writeVisibleLine(&b, fullY, summaryLine)
		}
		fullY++
		if m.maxScroll() == 0 {
			m.writeVisibleLine(&b, fullY, "")
		} else {
			m.writeVisibleLine(&b, fullY, styleMuted(fmt.Sprintf("scroll %d/%d", m.scroll, m.maxScroll()), m.useColor))
		}
		for _, row := range m.rows {
			m.writeVisibleLine(&b, row.Y, m.renderRow(row))
		}
	}
	b.WriteByte('\n')
	if strings.TrimSpace(m.message) != "" {
		fmt.Fprintf(&b, "%s\n", styleMuted(m.message, m.useColor))
	}
	fmt.Fprintf(&b, "%s\n", styleMuted(truncateDisplay("source: "+m.model.Path, m.width), m.useColor))
	if m.width > 0 && m.width < 100 {
		hint := "q quit  i write  h toggle done"
		if m.mode == wsTaskTUIModeWrite {
			hint = "q quit  esc read  space toggle  d/t/g/b status"
		}
		fmt.Fprintln(&b, styleMuted(truncateDisplay(hint, m.width), m.useColor))
	} else if m.mode == wsTaskTUIModeWrite {
		fmt.Fprintf(&b, "%s\n", styleMuted("write: wheel scroll  click/space toggles done  d/t/g/b set status  h show/hide done  esc read  q quit", m.useColor))
	} else {
		fmt.Fprintf(&b, "%s\n", styleMuted("read: wheel scroll  click selects  h show/hide done  i write  q quit", m.useColor))
	}
	return b.String()
}

func (m wsTaskTUIModel) writeCurrentState(b *strings.Builder, fullY *int) {
	state := strings.TrimSpace(m.model.CurrentState)
	next := strings.TrimSpace(m.model.Next)
	if state == "" && next == "" {
		return
	}
	if state != "" {
		(*fullY)++
		m.writeVisibleLine(b, *fullY, styleBold("Current Task", m.useColor))
		for _, line := range workspaceStateDisplayLines(state, m.width) {
			(*fullY)++
			m.writeVisibleLine(b, *fullY, renderWorkspaceStateLine(line, m.useColor))
		}
	}
	if next != "" {
		if state != "" {
			(*fullY)++
			m.writeVisibleLine(b, *fullY, "")
		}
		(*fullY)++
		m.writeVisibleLine(b, *fullY, styleBold("Next Task", m.useColor))
		for _, line := range workspaceStateDisplayLines(next, m.width) {
			(*fullY)++
			m.writeVisibleLine(b, *fullY, renderWorkspaceStateLine(line, m.useColor))
		}
	}
	(*fullY)++
	m.writeVisibleLine(b, *fullY, "")
}

func taskStateHint(items []wstask.Item, s wsTaskTUISummary, width int) string {
	for _, item := range items {
		if item.Status == wstask.StatusBlocked {
			return truncateDisplay("Blocked: "+item.Title, width)
		}
	}
	if s.Total > 0 && s.Done == s.Total {
		return "All tasks completed. Review records."
	}
	return "No current task recorded."
}

func workspaceStateDisplayLines(state string, width int) []string {
	lines := strings.Split(strings.TrimSpace(state), "\n")
	out := make([]string, 0, len(lines))
	limit := width
	if limit <= 0 {
		limit = 100
	}
	for _, line := range lines {
		trimmed := strings.TrimRight(line, " \t")
		if trimmed == "" {
			if len(out) == 0 || out[len(out)-1] == "" {
				continue
			}
			out = append(out, "")
			continue
		}
		out = append(out, wrapDisplayLine(trimmed, limit)...)
	}
	return out
}

func wrapDisplayLine(line string, maxCols int) []string {
	if maxCols <= 0 || displayWidth(line) <= maxCols {
		return []string{line}
	}
	var out []string
	var b strings.Builder
	width := 0
	for _, r := range line {
		rw := runeDisplayWidth(r)
		if width > 0 && width+rw > maxCols {
			out = append(out, b.String())
			b.Reset()
			width = 0
		}
		b.WriteRune(r)
		width += rw
	}
	if b.Len() > 0 {
		out = append(out, b.String())
	}
	if len(out) == 0 {
		return []string{line}
	}
	return out
}

func renderWorkspaceStateLine(line string, useColor bool) string {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return ""
	}
	leading := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
	body := strings.TrimLeft(line, " \t")
	if strings.HasPrefix(body, "- ") {
		return leading + styleMuted("•", useColor) + " " + renderInlineWorkspaceMarkdown(strings.TrimSpace(strings.TrimPrefix(body, "- ")), useColor)
	}
	return leading + renderInlineWorkspaceMarkdown(body, useColor)
}

func renderInlineWorkspaceMarkdown(text string, useColor bool) string {
	var b strings.Builder
	for i := 0; i < len(text); {
		switch {
		case strings.HasPrefix(text[i:], "**"):
			end := strings.Index(text[i+2:], "**")
			if end >= 0 {
				inner := text[i+2 : i+2+end]
				b.WriteString(styleWorkspaceBodyBold(inner, useColor))
				i += 2 + end + 2
				continue
			}
		case text[i] == '`':
			end := strings.IndexByte(text[i+1:], '`')
			if end >= 0 {
				inner := text[i+1 : i+1+end]
				b.WriteString(styleAccent(inner, useColor))
				i += 1 + end + 1
				continue
			}
		}
		next := nextWorkspaceMarkdownMarker(text[i:])
		if next == 0 {
			_, size := utf8.DecodeRuneInString(text[i:])
			next = size
		}
		b.WriteString(styleBody(text[i:i+next], useColor))
		i += next
	}
	return b.String()
}

func nextWorkspaceMarkdownMarker(text string) int {
	next := len(text)
	if idx := strings.Index(text, "**"); idx >= 0 && idx < next {
		next = idx
	}
	if idx := strings.IndexByte(text, '`'); idx >= 0 && idx < next {
		next = idx
	}
	if next == len(text) {
		return next
	}
	return next
}

func styleWorkspaceBodyBold(text string, useColor bool) string {
	if !useColor {
		return text
	}
	return ansiBold + ansiBody + text + ansiReset
}

func joinWorkspaceState(currentState string, next string) string {
	currentState = strings.TrimSpace(currentState)
	next = strings.TrimSpace(next)
	switch {
	case currentState == "":
		return next
	case next == "":
		return currentState
	default:
		return currentState + "\nNext Task: " + next
	}
}

func (m wsTaskTUIModel) writeScrollHint(b *strings.Builder) {
	if m.maxScroll() == 0 {
		b.WriteByte('\n')
		return
	}
	fmt.Fprintf(b, "%s\n", styleMuted(fmt.Sprintf("scroll %d/%d", m.scroll, m.maxScroll()), m.useColor))
}

func (m wsTaskTUIModel) renderWorkspaceHeading(workspace wstask.ViewWorkspace) string {
	title := strings.TrimSpace(workspace.Title)
	label := styleAccent(workspace.ID, m.useColor)
	if title != "" {
		label = fmt.Sprintf("%s  %s", label, title)
	}
	return label
}

func (m wsTaskTUIModel) workspaceSummary(workspaceID string, fallback []wstask.Item) wsTaskTUISummary {
	for _, workspace := range m.full.Workspaces {
		if workspace.ID == workspaceID {
			return summarizeWSTaskItems(workspace.Items)
		}
	}
	return summarizeWSTaskItems(fallback)
}

func (m wsTaskTUIModel) renderSummary(summary wsTaskTUISummary) string {
	bar := renderWSTaskProgressBar(summary, m.useColor)
	counts := fmt.Sprintf(
		"Todo %d   Doing %d   Blocked %d   Done %d",
		summary.Todo,
		summary.Doing,
		summary.Blocked,
		summary.Done,
	)
	if summary.Blocked > 0 {
		counts = fmt.Sprintf(
			"Todo %d   Doing %d   %s   Done %d",
			summary.Todo,
			summary.Doing,
			styleWarn(fmt.Sprintf("Blocked %d", summary.Blocked), m.useColor),
			summary.Done,
		)
	}
	return fmt.Sprintf(
		"%s  %s\n%s",
		styleBold("Progress", m.useColor),
		fmt.Sprintf("%d/%d  %s  %d%%", summary.Done, summary.Total, bar, summary.Percent()),
		styleMuted(counts, m.useColor),
	)
}

func summarizeWSTaskItems(items []wstask.Item) wsTaskTUISummary {
	summary := wsTaskTUISummary{Total: len(items)}
	for _, item := range items {
		switch item.Status {
		case wstask.StatusDone:
			summary.Done++
		case wstask.StatusTodo:
			summary.Todo++
		case wstask.StatusDoing:
			summary.Doing++
		case wstask.StatusBlocked:
			summary.Blocked++
		}
	}
	return summary
}

func (s wsTaskTUISummary) Percent() int {
	if s.Total == 0 {
		return 0
	}
	return int(math.Round(float64(s.Done) * 100 / float64(s.Total)))
}

func renderWSTaskProgressBar(summary wsTaskTUISummary, useColor bool) string {
	return renderWSTaskProgressBarWidth(summary, 16, useColor)
}

func renderWSTaskProgressBarWidth(summary wsTaskTUISummary, width int, useColor bool) string {
	if width < 1 {
		width = 1
	}
	if summary.Total == 0 {
		return styleMuted(strings.Repeat("░", width), useColor)
	}
	filled := int(math.Round(float64(summary.Done) * float64(width) / float64(summary.Total)))
	if filled < 0 {
		filled = 0
	}
	if filled > width {
		filled = width
	}
	done := strings.Repeat("█", filled)
	remaining := strings.Repeat("░", width-filled)
	return styleSuccess(done, useColor) + styleMuted(remaining, useColor)
}

func (m wsTaskTUIModel) writeVisibleLine(b *strings.Builder, fullY int, line string) {
	start := m.contentTopY() + m.scroll
	end := start + m.viewportHeight()
	if fullY < start || fullY >= end {
		return
	}
	b.WriteString(line)
	b.WriteByte('\n')
}

func (m wsTaskTUIModel) renderRow(row wsTaskTUIRow) string {
	marker := " "
	if m.mode == wsTaskTUIModeWrite && m.cursor >= 0 && m.cursor < len(m.rows) && m.rows[m.cursor].WorkspaceID == row.WorkspaceID && m.rows[m.cursor].TaskID == row.TaskID {
		marker = ">"
	}
	return fmt.Sprintf("%s%s %s %s  %s", uiIndent, styleAccent(marker, m.useColor), renderWSTaskStatusMarker(row.Item.Status, m.useColor), styleAccent(row.Item.ID, m.useColor), styleBody(row.Item.Title, m.useColor))
}

func (m *wsTaskTUIModel) reload(message string) {
	fullOpts := m.opts
	fullOpts.todoOnly = false
	fullOpts.includeDone = true
	fullModel, err := buildWSTaskTUIModel(m.root, m.target, fullOpts, m.service)
	if err != nil {
		m.err = err
		m.model = wstask.ViewModel{WorkspaceID: m.target.workspaceID, Path: m.root, Empty: true}
		m.full = m.model
		m.rows = nil
		m.message = message
		m.cursor = 0
		return
	}

	displayOpts := m.opts
	displayOpts.todoOnly = !m.showDone
	displayOpts.includeDone = m.showDone
	model, err := buildWSTaskTUIModel(m.root, m.target, displayOpts, m.service)
	if err != nil {
		m.err = err
		m.model = wstask.ViewModel{WorkspaceID: m.target.workspaceID, Path: m.root, Empty: true}
		m.full = fullModel
		m.rows = nil
		m.message = message
		m.cursor = 0
		return
	}
	m.err = nil
	m.model = model
	m.full = fullModel
	m.rows = buildWSTaskTUIRows(model, m.width)
	if m.cursor >= len(m.rows) {
		m.cursor = len(m.rows) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	if m.scroll > m.maxScroll() {
		m.scroll = m.maxScroll()
	}
	if m.scroll < 0 {
		m.scroll = 0
	}
	m.ensureCursorVisible()
	m.message = message
}

func buildWSTaskTUIModel(root string, target wsTaskTarget, opts wsTaskTUIOptions, service *wstask.Service) (wstask.ViewModel, error) {
	if opts.target.useAll || target.scope == wsTaskTargetScopeAll {
		rows, err := listRowsFromFilesystem(context.Background(), root, "active", false)
		if err != nil {
			return wstask.ViewModel{}, err
		}
		model := wstask.ViewModel{
			WorkspaceID: "KRA_ROOT",
			Path:        root,
		}
		for _, row := range rows {
			result, err := service.View(root, row.ID, "active")
			if err != nil {
				return wstask.ViewModel{}, fmt.Errorf("%s: %w", row.ID, err)
			}
			workspace := wstask.ViewWorkspace{ID: row.ID, Title: row.Title, CurrentState: result.CurrentState, Next: result.Next}
			for _, item := range result.Items {
				if shouldSkipWSTaskTUIItem(item, opts) {
					continue
				}
				workspace.Items = append(workspace.Items, item)
			}
			if len(workspace.Items) > 0 {
				model.Workspaces = append(model.Workspaces, workspace)
				model.Items = append(model.Items, workspace.Items...)
			}
		}
		model.Empty = len(model.Items) == 0
		return model, nil
	}
	result, err := service.View(root, target.workspaceID, target.scope)
	if err != nil {
		return wstask.ViewModel{}, err
	}
	result.Items = filterWSTaskTUIItems(result.Items, opts)
	result.Empty = len(result.Items) == 0
	return result, nil
}

func buildWSTaskTUIRows(model wstask.ViewModel, width int) []wsTaskTUIRow {
	rows := make([]wsTaskTUIRow, 0, len(model.Items))
	y := taskRowsTopYForWSTaskTUIModel(model, width)
	if len(model.Workspaces) > 0 {
		return rows
	}
	for _, item := range model.Items {
		rows = append(rows, wsTaskTUIRow{WorkspaceID: model.WorkspaceID, TaskID: item.ID, Item: item, Y: y})
		y++
	}
	return rows
}

func filterWSTaskTUIItems(items []wstask.Item, opts wsTaskTUIOptions) []wstask.Item {
	out := make([]wstask.Item, 0, len(items))
	for _, item := range items {
		if shouldSkipWSTaskTUIItem(item, opts) {
			continue
		}
		out = append(out, item)
	}
	return out
}

func shouldSkipWSTaskTUIItem(item wstask.Item, opts wsTaskTUIOptions) bool {
	return opts.todoOnly && !opts.includeDone && item.Status == wstask.StatusDone
}

func (m wsTaskTUIModel) rowIndexAtY(y int) int {
	fullY := y + m.scroll
	for i, row := range m.rows {
		if row.Y == fullY {
			return i
		}
	}
	return -1
}

func (m wsTaskTUIModel) contentTopY() int {
	return contentTopYForWSTaskTUIModel(m.model)
}

func contentTopYForWSTaskTUIModel(model wstask.ViewModel) int {
	if len(model.Workspaces) > 0 {
		return wsTaskTUIRootContentTopY
	}
	return wsTaskTUIBodyTopY
}

func taskRowsTopYForWSTaskTUIModel(model wstask.ViewModel, width int) int {
	return wsTaskTUIBodyTopY + currentStateRenderedLineCount(model, width) + 2 + 1
}

func currentStateRenderedLineCount(model wstask.ViewModel, width int) int {
	state := strings.TrimSpace(model.CurrentState)
	next := strings.TrimSpace(model.Next)
	if state == "" && next == "" {
		return 0
	}
	count := 0
	if state != "" {
		count++ // Current Task heading.
		count += len(workspaceStateDisplayLines(state, width))
	}
	if next != "" {
		if state != "" {
			count++ // Blank line between Current Task and Next Task.
		}
		count++ // Next Task heading.
		count += len(workspaceStateDisplayLines(next, width))
	}
	count++ // Blank line after the state block.
	return count
}

func (m wsTaskTUIModel) viewportHeight() int {
	if m.height <= 0 {
		return 18
	}
	height := m.height - 6
	if strings.TrimSpace(m.message) != "" {
		height--
	}
	if height < 1 {
		return 1
	}
	return height
}

func (m wsTaskTUIModel) contentBottomY() int {
	bottom := m.contentTopY()
	if len(m.model.Workspaces) > 0 {
		y := wsTaskTUIRootContentTopY - 1
		for _, workspace := range m.model.Workspaces {
			y += 4
			stateLines := workspaceStateDisplayLines(joinWorkspaceState(workspace.CurrentState, workspace.Next), m.width)
			if len(stateLines) == 0 {
				stateLines = []string{"No current task recorded."}
			}
			y += len(stateLines) + 1
		}
		if y > bottom {
			bottom = y
		}
		return bottom
	}
	taskRowsTop := taskRowsTopYForWSTaskTUIModel(m.model, m.width)
	if taskRowsTop > bottom {
		bottom = taskRowsTop
	}
	for _, row := range m.rows {
		if row.Y > bottom {
			bottom = row.Y
		}
	}
	return bottom
}

func (m wsTaskTUIModel) maxScroll() int {
	maxScroll := m.contentBottomY() - m.contentTopY() - m.viewportHeight() + 1
	if maxScroll < 0 {
		return 0
	}
	return maxScroll
}

func (m *wsTaskTUIModel) scrollBy(delta int) {
	m.scroll += delta
	if m.scroll < 0 {
		m.scroll = 0
	}
	if maxScroll := m.maxScroll(); m.scroll > maxScroll {
		m.scroll = maxScroll
	}
}

func (m *wsTaskTUIModel) ensureCursorVisible() {
	if len(m.rows) == 0 || m.cursor < 0 || m.cursor >= len(m.rows) {
		return
	}
	rowY := m.rows[m.cursor].Y
	top := m.contentTopY() + m.scroll
	bottom := top + m.viewportHeight() - 1
	if rowY < top {
		m.scroll = rowY - m.contentTopY()
	}
	if rowY > bottom {
		m.scroll = rowY - m.contentTopY() - m.viewportHeight() + 1
	}
	if m.scroll < 0 {
		m.scroll = 0
	}
	if maxScroll := m.maxScroll(); m.scroll > maxScroll {
		m.scroll = maxScroll
	}
}

func (m wsTaskTUIModel) toggleRow(idx int) (tea.Model, tea.Cmd) {
	if idx < 0 || idx >= len(m.rows) {
		return m, nil
	}
	next := wstask.StatusDone
	if m.rows[idx].Item.Status == wstask.StatusDone {
		next = wstask.StatusTodo
	}
	return m.setRowStatus(idx, next)
}

func (m wsTaskTUIModel) setRowStatus(idx int, next wstask.Status) (tea.Model, tea.Cmd) {
	if idx < 0 || idx >= len(m.rows) {
		return m, nil
	}
	row := m.rows[idx]
	result, err := m.service.Status(m.root, row.WorkspaceID, row.TaskID, next)
	if err != nil {
		m.message = fmt.Sprintf("error: %v", err)
		return m, nil
	}
	m.reload(fmt.Sprintf("%s -> %s", result.Task.ID, result.Task.Status))
	return m, nil
}

func parseWSTaskTUIOptions(args []string) (wsTaskTUIOptions, error) {
	opts := wsTaskTUIOptions{refresh: 2 * time.Second}
	rest := append([]string{}, args...)
	for len(rest) > 0 && strings.HasPrefix(rest[0], "-") {
		arg := strings.TrimSpace(rest[0])
		switch {
		case arg == "-h" || arg == "--help" || arg == "help":
			return wsTaskTUIOptions{}, errHelpRequested
		case arg == "--current":
			opts.target.useCurrent = true
			rest = rest[1:]
		case arg == "--cmux-current":
			opts.target.useCMUXCurrent = true
			rest = rest[1:]
		case arg == "--select":
			opts.target.useSelect = true
			rest = rest[1:]
		case arg == "--all":
			opts.target.useAll = true
			rest = rest[1:]
		case arg == "--todo-only":
			opts.todoOnly = true
			rest = rest[1:]
		case arg == "--include-done":
			opts.includeDone = true
			rest = rest[1:]
		case arg == "--no-color":
			opts.noColor = true
			rest = rest[1:]
		case arg == "--refresh":
			if len(rest) < 2 {
				return wsTaskTUIOptions{}, fmt.Errorf("--refresh requires a value")
			}
			rest = rest[2:]
		case arg == "--id":
			if len(rest) < 2 {
				return wsTaskTUIOptions{}, fmt.Errorf("--id requires a value")
			}
			opts.target.workspaceID = strings.TrimSpace(rest[1])
			rest = rest[2:]
		case strings.HasPrefix(arg, "--id="):
			opts.target.workspaceID = strings.TrimSpace(strings.TrimPrefix(arg, "--id="))
			rest = rest[1:]
		case strings.HasPrefix(arg, "--refresh="):
			rest = rest[1:]
		case strings.HasPrefix(arg, "--current="):
			if strings.TrimSpace(strings.TrimPrefix(arg, "--current=")) != "" {
				return wsTaskTUIOptions{}, fmt.Errorf("--current does not take a value")
			}
			opts.target.useCurrent = true
			rest = rest[1:]
		case strings.HasPrefix(arg, "--cmux-current="):
			if strings.TrimSpace(strings.TrimPrefix(arg, "--cmux-current=")) != "" {
				return wsTaskTUIOptions{}, fmt.Errorf("--cmux-current does not take a value")
			}
			opts.target.useCMUXCurrent = true
			rest = rest[1:]
		case strings.HasPrefix(arg, "--select="):
			if strings.TrimSpace(strings.TrimPrefix(arg, "--select=")) != "" {
				return wsTaskTUIOptions{}, fmt.Errorf("--select does not take a value")
			}
			opts.target.useSelect = true
			rest = rest[1:]
		case strings.HasPrefix(arg, "--all="):
			if strings.TrimSpace(strings.TrimPrefix(arg, "--all=")) != "" {
				return wsTaskTUIOptions{}, fmt.Errorf("--all does not take a value")
			}
			opts.target.useAll = true
			rest = rest[1:]
		case strings.HasPrefix(arg, "--todo-only="):
			if strings.TrimSpace(strings.TrimPrefix(arg, "--todo-only=")) != "" {
				return wsTaskTUIOptions{}, fmt.Errorf("--todo-only does not take a value")
			}
			opts.todoOnly = true
			rest = rest[1:]
		case strings.HasPrefix(arg, "--include-done="):
			if strings.TrimSpace(strings.TrimPrefix(arg, "--include-done=")) != "" {
				return wsTaskTUIOptions{}, fmt.Errorf("--include-done does not take a value")
			}
			opts.includeDone = true
			rest = rest[1:]
		case strings.HasPrefix(arg, "--no-color="):
			if strings.TrimSpace(strings.TrimPrefix(arg, "--no-color=")) != "" {
				return wsTaskTUIOptions{}, fmt.Errorf("--no-color does not take a value")
			}
			opts.noColor = true
			rest = rest[1:]
		default:
			return wsTaskTUIOptions{}, fmt.Errorf("unknown flag for ws task tui: %q", arg)
		}
	}
	if len(rest) > 0 {
		return wsTaskTUIOptions{}, fmt.Errorf("unexpected args for ws task tui: %q", strings.Join(rest, " "))
	}
	if opts.target.useAll {
		if opts.target.workspaceID != "" {
			return wsTaskTUIOptions{}, fmt.Errorf("--id and --all cannot be used together")
		}
		if opts.target.useCurrent {
			return wsTaskTUIOptions{}, fmt.Errorf("--current and --all cannot be used together")
		}
		if opts.target.useCMUXCurrent {
			return wsTaskTUIOptions{}, fmt.Errorf("--cmux-current and --all cannot be used together")
		}
		if opts.target.useSelect {
			return wsTaskTUIOptions{}, fmt.Errorf("--select and --all cannot be used together")
		}
		return opts, nil
	}
	if err := validateWSTaskTargetOptions(opts.target); err != nil {
		return wsTaskTUIOptions{}, err
	}
	return opts, nil
}

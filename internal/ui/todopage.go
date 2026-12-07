package ui

import (
	"fmt"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"orgmaid/internal/keys"
	"orgmaid/internal/store"
)

type todoEntry struct {
	date  string
	index int
	item  *store.Item
}

// resolve reads the entry's row back out of the journal. The cached item is only
// good until the day holding it is rebuilt by an insert or a delete; the log page
// edits another day's rows from the reminder block, so it goes to the journal.
func (e todoEntry) resolve(j *store.Journal) *store.Item {
	i := j.FindDay(e.date)
	if i < 0 || e.index < 0 || e.index >= len(j.Days[i].Items) {
		return nil
	}
	return &j.Days[i].Items[e.index]
}

type todoState struct {
	entries []todoEntry
	cursor  int
	offset  int
	// filter is the status the list is narrowed to, or "" for every status.
	filter string
}

// todoFilters are the states the f key walks: the whole list, then one status
// at a time.
var todoFilters = []string{"", "TODO", "ING", "DONE"}

// maxPlanRows bounds the log page's reminder block, so a journal full of undated
// to-dots cannot push the day's own rows off the screen.
const maxPlanRows = 6

func (a *App) collectTodos() []todoEntry {
	var entries []todoEntry
	j := a.journal()
	for _, day := range j.Days {
		for i := range day.Items {
			item := &day.Items[i]
			// A row only belongs on the list if it carries a status or a plan.
			if item.Todo == "" && item.Scheduled == nil && item.Deadline == nil {
				continue
			}
			if a.todos.filter != "" && item.Todo != a.todos.filter {
				continue
			}
			entries = append(entries, todoEntry{date: day.Date, index: i, item: item})
		}
	}
	sort.SliceStable(entries, func(i, j int) bool {
		left, right := entries[i], entries[j]
		if left.date != right.date {
			return left.date > right.date
		}
		if left.item.Start == nil {
			return false
		}
		if right.item.Start == nil {
			return true
		}
		return left.item.Start.Unix() > right.item.Start.Unix()
	})
	return entries
}

// openTodosOn is the to-do and in-progress work whose planning window covers
// date. The day being viewed owns its own rows, so its items are left out of the
// reminder rather than shown twice.
func (a *App) openTodosOn(date string) []todoEntry {
	var entries []todoEntry
	j := a.journal()
	for _, day := range j.Days {
		if day.Date == date {
			continue
		}
		for i := range day.Items {
			item := &day.Items[i]
			if item.Open() && item.ActiveOn(date) {
				entries = append(entries, todoEntry{date: day.Date, index: i, item: item})
			}
		}
	}
	sortTodos(entries)
	return entries
}

// sortTodos puts open work above finished work and the nearer deadline first:
// status, then deadline, then scheduled date, then the logged clock. Rows the
// plan leaves level keep the order the file holds them in.
func sortTodos(entries []todoEntry) {
	sort.SliceStable(entries, func(i, j int) bool {
		return store.ComparePlan(entries[i].item, entries[j].item) < 0
	})
}

func (a *App) openTodos() {
	a.todos.entries = a.collectTodos()
	a.todos.cursor = 0
	a.todos.offset = 0
	a.page = pageTodos
}

// refreshTodos rebuilds the list after a status change. The cursor keeps its
// place in the list even though the item it was on may have sorted elsewhere.
func (a *App) refreshTodos() {
	t := &a.todos
	t.entries = a.collectTodos()
	t.cursor = clamp(t.cursor, 0, max(0, len(t.entries)-1))
	t.scrollToCursor(a.listHeight())
}

func (t *todoState) scrollToCursor(height int) {
	t.offset = clamp(t.offset, 0, t.cursor)
	if t.cursor >= t.offset+height {
		t.offset = t.cursor - height + 1
	}
}

// cycleFilter walks the status filter, which is how the list narrows to one kind
// of work. F goes the other way so backing out costs no full lap.
func (a *App) cycleFilter(delta int) {
	i := 0
	for n, v := range todoFilters {
		if v == a.todos.filter {
			i = n
			break
		}
	}
	a.todos.filter = todoFilters[wrap(i+delta, len(todoFilters))]
	a.todos.entries = a.collectTodos()
	a.todos.cursor = 0
	a.todos.offset = 0
}

func (a *App) updateTodos(k tea.KeyMsg) tea.Cmd {
	a.status = ""
	t := &a.todos

	if r, ok := keys.SingleRune(k); ok {
		switch r {
		case 'j':
			a.moveTodo(1)
			return nil
		case 'k':
			a.moveTodo(-1)
			return nil
		case 't':
			if len(t.entries) > 0 && t.cursor < len(t.entries) {
				entry := t.entries[t.cursor]
				a.setTodo(entry.item, store.NextTodo(entry.item.Todo))
				a.refreshTodos()
			}
			return nil
		case 'f':
			a.cycleFilter(1)
			return nil
		case 'F':
			a.cycleFilter(-1)
			return nil
		case 'q', '?':
			a.page = pageLog
			return nil
		}
	}

	switch k.Type {
	case tea.KeyDown:
		a.moveTodo(1)
	case tea.KeyUp:
		a.moveTodo(-1)
	case tea.KeyEnter:
		if len(t.entries) > 0 && t.cursor < len(t.entries) {
			a.openTodoEntry(t.entries[t.cursor])
		}
	case tea.KeyEsc:
		a.page = pageLog
	case tea.KeyCtrlC:
		return tea.Quit
	}
	return nil
}

func (a *App) moveTodo(delta int) {
	t := &a.todos
	if len(t.entries) == 0 {
		return
	}
	t.cursor = clamp(t.cursor+delta, 0, len(t.entries)-1)
	t.scrollToCursor(a.listHeight())
}

// openTodoEntry leaves the to-do list for the day an entry was logged on, with the
// cursor on that row rather than back at the top of the day.
func (a *App) openTodoEntry(entry todoEntry) {
	a.enterDay(entry.date)
	a.log.cursor = entry.index
	a.scrollToCursor()
}

func (a *App) viewTodos() string {
	t := &a.todos
	height := a.listHeight()

	rows := make([]string, 0, height)
	if len(t.entries) == 0 {
		hint := dimStyle.Render(strings.Repeat(" ", rowMargin) + a.emptyTodoHint())
		rows = append(rows, lipgloss.NewStyle().Width(a.width).Render(fit(hint, a.width)))
	} else {
		for i := t.offset; i < len(t.entries) && len(rows) < height; i++ {
			rows = append(rows, a.renderTodoRow(i, t.entries[i]))
		}
	}
	for len(rows) < height {
		rows = append(rows, "")
	}

	return lipgloss.JoinVertical(lipgloss.Left,
		spread(a.width, titleStyle.Render("\uf0ae 待办事项"), dimStyle.Render(a.todoCount())),
		divider(a.width),
		lipgloss.JoinVertical(lipgloss.Left, rows...),
		divider(a.width),
		statusStyle.Width(a.width).Render(fit(
			"待办 | j/k 选择 | t 改状态 | f 筛选状态 | Enter 跳转 | Esc 返回", a.width)),
	)
}

// todoCount is the right end of the title: how many rows are listed, and what
// narrowed them down.
func (a *App) todoCount() string {
	count := fmt.Sprintf("%d 项", len(a.todos.entries))
	if a.todos.filter == "" {
		return count
	}
	return "筛选 " + store.TodoLabel(a.todos.filter) + " | " + count
}

// emptyTodoHint says why the list is bare, which differs between an empty
// journal and a filter nothing matches.
func (a *App) emptyTodoHint() string {
	if a.todos.filter != "" {
		return "没有" + store.TodoLabel(a.todos.filter) + "的事项，按 f 换个筛选"
	}
	return "没有待办事项"
}

func (a *App) renderTodoRow(i int, entry todoEntry) string {
	return a.todoRow(entry, i == a.todos.cursor)
}

// todoRow lays out one planned item: its status, the day it was logged on, the
// content and tags, then the planning dates. The log page's reminder block reads
// a row exactly as the to-do list does, minus the cursor.
func (a *App) todoRow(entry todoEntry, selected bool) string {
	ground := transparent
	if selected {
		ground = bg(pal.Row)
	}

	marker := "  "
	if selected {
		marker = "\uf0da "
	}

	dateFG := fg(pal.Dim)
	contentFG := fg(pal.Text)
	if selected {
		dateFG = fg(pal.Text)
		contentFG = fg(pal.Selected)
	}

	content := entry.item.Content
	if content == "" {
		content = "（无内容）"
	}
	content = run(content, contentFG, ground) + a.tagTrail(entry.item.Tags, contentFG, ground)

	// TODO status in first column (with spaces inside highlight + separator spaces outside)
	text, _, color := todoInk(entry.item.Todo)
	todoWidth := 0
	todoRendered := ""
	if text != "" {
		todoWidth = lipgloss.Width(text) + 2
		todoRendered = run(" ", fg(pal.Text), ground) +
			lipgloss.NewStyle().Foreground(fg(pal.Ink)).Background(color).Render(text) +
			run(" ", fg(pal.Text), ground)
	}

	// SCHEDULED/DEADLINE in last column (with spaces inside highlight + separator spaces outside)
	dateRendered, dateWidth := planStatus(entry.item, ground)

	contentWidth := a.width - rowMargin - 2 - todoWidth - 10 - 1 - dateWidth
	if contentWidth < 1 {
		contentWidth = 1
	}

	row := run(strings.Repeat(" ", rowMargin), fg(pal.Text), ground) +
		run(marker, fg(pal.Warn), ground) +
		todoRendered +
		lipgloss.JoinHorizontal(lipgloss.Top,
			cell(entry.date, 10, lipgloss.Left, dateFG, ground),
			run(" ", fg(pal.Text), ground),
			padTodoContent(content, contentWidth, contentFG, ground),
		) +
		dateRendered

	return cut(row, a.width)
}

// shortDate converts "2026-09-21" to "09-21"
func shortDate(date string) string {
	if len(date) >= 10 {
		return date[5:]
	}
	return date
}

// planStatus is the trailing planning-date stretch of a todo row: one highlighted
// chip per date, and how many cells the stretch takes up.
func planStatus(item *store.Item, ground lipgloss.TerminalColor) (rendered string, width int) {
	for _, chip := range []struct {
		label string
		ts    *store.Timestamp
		ink   lipgloss.TerminalColor
	}{
		{"S", item.Scheduled, bg(pal.Start)},
		{"D", item.Deadline, bg(pal.Crossed)},
	} {
		if chip.ts == nil {
			continue
		}
		text := fmt.Sprintf(" %s:%s ", chip.label, shortDate(chip.ts.DateString()))
		rendered += lipgloss.NewStyle().Foreground(fg(pal.Ink)).Background(chip.ink).Render(text)
	}
	if rendered == "" {
		return "", 0
	}
	return run(" ", fg(pal.Text), ground) + rendered + run(" ", fg(pal.Text), ground),
		lipgloss.Width(rendered) + 2
}

func padTodoContent(content string, width int, col, ground lipgloss.TerminalColor) string {
	content = fit(content, width)
	if gap := width - lipgloss.Width(content); gap > 0 {
		content += run(strings.Repeat(" ", gap), col, ground)
	}
	return content
}

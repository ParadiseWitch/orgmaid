package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"orgmaid/internal/store"
)

// searchHit is one row the query found, held by the day that owns it rather than
// by pointer: the day's slice is rebuilt when a row is inserted, so an index is
// the only thing that stays true.
type searchHit struct {
	date  string
	index int
}

// searchState is the search page: the query, the rows it finds, and where the
// cursor stands in them.
type searchState struct {
	field  textinput.Model
	hits   []searchHit
	cursor int
	offset int
}

func newSearchState() searchState {
	field := textinput.New()
	field.Prompt = " 搜索: "
	return searchState{field: field}
}

// openSearch opens the page with a clean query: a search page that remembers the
// last word is a page that starts half answered.
func (a *App) openSearch() tea.Cmd {
	s := &a.search
	s.field.SetValue("")
	s.cursor, s.offset = 0, 0
	s.hits = nil
	a.page = pageSearch
	return s.field.Focus()
}

// runSearch rebuilds the hits from the query. Rows are matched on their content
// and on their tags, and the newest day comes first: a search is usually a hunt
// for the last time something happened.
func (a *App) runSearch() {
	s := &a.search
	s.hits = s.hits[:0]
	s.cursor, s.offset = 0, 0

	query := strings.ToLower(strings.TrimSpace(s.field.Value()))
	if query == "" {
		return
	}

	days := a.journal().Days
	for d := len(days) - 1; d >= 0; d-- {
		items := days[d].Items
		for i := len(items) - 1; i >= 0; i-- {
			if itemMatches(&items[i], query) {
				s.hits = append(s.hits, searchHit{date: days[d].Date, index: i})
			}
		}
	}
}

// itemMatches reports whether the row answers the query: a tag or the content,
// ignoring case. Tags are matched by prefix so typing "wor" finds "#work".
func itemMatches(it *store.Item, query string) bool {
	if strings.Contains(strings.ToLower(it.Content), query) {
		return true
	}
	for _, tag := range it.Tags {
		lower := strings.ToLower(tag)
		if strings.Contains(lower, query) {
			return true
		}
	}
	return false
}

// searchListHeight is how many hits fit under the query line.
func (a *App) searchListHeight() int {
	if h := a.listHeight() - 2; h > 1 {
		return h
	}
	return 1
}

func (a *App) updateSearch(k tea.KeyMsg) tea.Cmd {
	s := &a.search
	a.status = ""

	switch k.Type {
	case tea.KeyCtrlC:
		return tea.Quit
	case tea.KeyEsc:
		a.page = pageLog
		return nil
	case tea.KeyUp:
		a.moveSearch(-1)
		return nil
	case tea.KeyDown:
		a.moveSearch(1)
		return nil
	case tea.KeyPgUp:
		a.moveSearch(-a.searchListHeight())
		return nil
	case tea.KeyPgDown:
		a.moveSearch(a.searchListHeight())
		return nil
	case tea.KeyHome:
		a.moveSearch(-len(s.hits))
		return nil
	case tea.KeyEnd:
		a.moveSearch(len(s.hits))
		return nil
	case tea.KeyEnter:
		a.openSearchHit()
		return nil
	}

	// Everything else is text: this page is a field first, and a list second.
	var cmd tea.Cmd
	s.field, cmd = s.field.Update(k)
	a.runSearch()
	return cmd
}

// moveSearch walks the hits and keeps the cursor in view.
func (a *App) moveSearch(delta int) {
	s := &a.search
	if len(s.hits) == 0 {
		return
	}
	s.cursor = clamp(s.cursor+delta, 0, len(s.hits)-1)

	height := a.searchListHeight()
	if s.cursor < s.offset {
		s.offset = s.cursor
	}
	if s.cursor >= s.offset+height {
		s.offset = s.cursor - height + 1
	}
	s.offset = clamp(s.offset, 0, max(0, len(s.hits)-height))
}

// openSearchHit leaves the list for the day the row was logged on, with the
// cursor on that row rather than at the top of the day.
func (a *App) openSearchHit() {
	s := &a.search
	if len(s.hits) == 0 || s.cursor >= len(s.hits) {
		return
	}
	hit := s.hits[s.cursor]
	a.enterDay(hit.date)
	a.log.cursor = hit.index
	a.scrollToCursor()
}

func (a *App) viewSearch() string {
	s := &a.search
	height := a.searchListHeight()

	rows := make([]string, 0, height)
	if len(s.hits) == 0 {
		rows = append(rows, lipgloss.NewStyle().Width(a.width).Render(fit(
			dimStyle.Render(strings.Repeat(" ", rowMargin)+a.emptySearchHint()), a.width)))
	}
	for i := s.offset; i < len(s.hits) && len(rows) < height; i++ {
		rows = append(rows, a.searchRow(s.hits[i], i == s.cursor))
	}
	for len(rows) < height {
		rows = append(rows, "")
	}

	return lipgloss.JoinVertical(lipgloss.Left,
		spread(a.width, titleStyle.Render("\uf002 搜索"), dimStyle.Render(a.searchCount())),
		divider(a.width),
		statusStyle.Width(a.width).Render(fit(s.field.View(), a.width)),
		divider(a.width),
		lipgloss.JoinVertical(lipgloss.Left, rows...),
		divider(a.width),
		statusStyle.Width(a.width).Render(fit(
			"搜索 | 输入即筛选 | ↑/↓ 选择 | Enter 跳转 | Esc 返回", a.width)),
	)
}

// searchCount is the right end of the title: what the query found.
func (a *App) searchCount() string {
	if strings.TrimSpace(a.search.field.Value()) == "" {
		return ""
	}
	return fmt.Sprintf("%d 条", len(a.search.hits))
}

// emptySearchHint says what to do with a page that has nothing on it yet.
func (a *App) emptySearchHint() string {
	if strings.TrimSpace(a.search.field.Value()) == "" {
		return "输入关键字，搜索所有日记的内容和标签"
	}
	return "没有匹配的记录"
}

// searchRow lays out one hit: the day it was logged on, its status, the content
// and the tags — the same pieces a day's own row carries, over a shorter day.
func (a *App) searchRow(hit searchHit, selected bool) string {
	item := a.searchItem(hit)
	if item == nil {
		return ""
	}

	ground := transparent
	dateFG := fg(pal.Dim)
	col := fg(pal.Text)
	if selected {
		ground = bg(pal.Row)
		dateFG = fg(pal.Text)
		col = fg(pal.Selected)
	}

	marker := "  "
	if selected {
		marker = "\uf0da "
	}

	text := item.Content
	if text == "" {
		text = "（无内容）"
	}

	line := run(strings.Repeat(" ", rowMargin), fg(pal.Text), ground) +
		run(marker, fg(pal.Warn), ground) +
		run(shortTodo(item.Todo), fg(pal.Warn), ground) +
		cell(shortDate(hit.date), 10, lipgloss.Left, dateFG, ground) +
		run(text, col, ground) +
		a.tagTrail(item.Tags, col, ground)
	if gap := a.width - lipgloss.Width(line); gap > 0 {
		line += run(strings.Repeat(" ", gap), col, ground)
	}
	return cut(line, a.width)
}

// shortTodo is the status as a search row draws it: one letter in a fixed
// column, so the content of every hit starts at the same place.
func shortTodo(todo string) string {
	switch todo {
	case "TODO":
		return " T "
	case "ING":
		return " I "
	case "DONE":
		return " D "
	}
	return "   "
}

// searchItem reads the row a hit names back out of the journal. It is nil only
// if the file changed under the list, which the next search would fix.
func (a *App) searchItem(hit searchHit) *store.Item {
	j := a.journal()
	d := j.FindDay(hit.date)
	if d < 0 || hit.index < 0 || hit.index >= len(j.Days[d].Items) {
		return nil
	}
	return &j.Days[d].Items[hit.index]
}

// clickSearch moves the cursor onto the row under the pointer; a second click on
// it opens the day, which is the list's Enter.
func (a *App) clickSearch(at spot, double bool) tea.Cmd {
	s := &a.search
	// The hits start under the title, its rule, the query line and its rule.
	i := at.y - 4
	if i < 0 || i >= a.searchListHeight() {
		return nil
	}
	index := s.offset + i
	if index >= len(s.hits) {
		return nil
	}

	s.cursor = index
	if double {
		a.openSearchHit()
	}
	return nil
}

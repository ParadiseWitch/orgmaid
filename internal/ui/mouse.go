package ui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// The mouse is a second hand on the same controls: the wheel walks the cursor the
// way j and k do, a click puts that cursor on the row and the column under the
// pointer, a second click on the text of the row already chosen opens the editor.
// Nothing here does something the keyboard cannot.

// clickWindow is how long after a press a second press on the same cell still
// counts as one double click. The terminal reports each press on its own, so the
// pair has to be timed here rather than handed to a button handler.
const clickWindow = 400 * time.Millisecond

// frameTop is the frame line a page's list starts on. Every page spends the same
// two lines above it: the title and the rule under it.
const frameTop = 2

// The cells a row's columns start on. They are the layout of rowLine read as
// boundaries: the marker and the number, the status, the two clocks and the span,
// then the content column that stretches, then the planning dates after it.
const (
	xTodo    = colMark + colIndex
	xStart   = xTodo + colTodo
	xEnd     = xStart + colTime
	xDur     = xEnd + colTime
	xContent = xDur + colDuration
)

// spot is a press in frame cells, kept to tell a double click from two clicks.
type spot struct{ x, y int }

// clickRow is the row one frame line shows, and how wide the stretching column
// was when that line was drawn — the columns right of content are placed by it.
type clickRow struct {
	plan     bool
	index    int
	contentW int
}

// on reports whether the cursor of a log page already holds this row.
func (r clickRow) on(l *logState) bool {
	if r.plan {
		return l.planCursor == r.index
	}
	return l.cursor == r.index
}

// updateMouse is the mouse layer's whole entry point.
func (a *App) updateMouse(m tea.MouseMsg) tea.Cmd {
	if m.Action != tea.MouseActionPress {
		return nil
	}

	switch m.Button {
	case tea.MouseButtonWheelUp:
		a.wheel(-1)
	case tea.MouseButtonWheelDown:
		a.wheel(1)
	case tea.MouseButtonLeft:
		return a.click(spot{x: m.X, y: m.Y})
	}
	return nil
}

// wheel is j and k under the pointer, one row at a time on whichever list the page
// shows. The editor, the tag field and the picker own the screen while they are
// open, so the wheel waits for one of them to close.
func (a *App) wheel(delta int) {
	switch a.page {
	case pageLog:
		if a.log.pickerOpen || a.log.editing || a.log.tagEditing || a.log.rename != nil {
			return
		}
		a.refreshPlan()
		a.moveItem(delta)
	case pageDates:
		d := &a.dates
		if d.searching {
			return
		}
		if d.calMode {
			// The calendar is a grid of days, so the wheel hands the notch to it as
			// the up and down keys it already takes.
			a.pressPicker(delta)
			return
		}
		a.moveDate(delta)
	case pageTodos:
		a.moveTodo(delta)
	case pageSearch:
		a.moveSearch(delta)
	default:
		a.helpOffset = clamp(a.helpOffset+delta, 0, a.maxHelpOffset())
	}
}

// pressPicker walks the date page's calendar with one wheel notch, which is the
// arrow key the grid would have been handed by hand.
func (a *App) pressPicker(delta int) {
	key := tea.KeyMsg{Type: tea.KeyUp}
	if delta > 0 {
		key = tea.KeyMsg{Type: tea.KeyDown}
	}
	if _, done := a.dates.picker.Update(key); done {
		a.enterDay(a.dates.picker.SelectedDate())
	}
}

func (a *App) click(at spot) tea.Cmd {
	double := at == a.lastSpot && time.Since(a.lastSpotAt) < clickWindow
	switch {
	case double:
		// A third press on the same cell starts a new pair rather than chaining.
		a.lastSpotAt = time.Time{}
	default:
		a.lastSpot, a.lastSpotAt = at, time.Now()
	}

	switch a.page {
	case pageLog:
		return a.clickLog(at, double)
	case pageDates:
		return a.clickDates(at, double)
	case pageTodos:
		return a.clickTodos(at, double)
	case pageSearch:
		return a.clickSearch(at, double)
	}
	return nil
}

func (a *App) clickLog(at spot, double bool) tea.Cmd {
	l := &a.log
	a.refreshPlan()

	if l.pickerOpen {
		return nil
	}
	if l.rename != nil {
		// Only the dropdown is clickable; the rest of the page belongs to the
		// prompt until it is answered or dropped.
		a.pickTagAt(at)
		return nil
	}
	if l.tagEditing {
		// A click on a suggestion takes it; anywhere else the field is saved.
		if a.pickTagAt(at) {
			return nil
		}
		a.commitTagEdit()
		return nil
	}

	row, ok := a.rowAt(at.y)

	// The column the pointer sits on only means something once a row has been hit,
	// so both readings are taken in that case alone.
	var (
		stop  int
		trail bool
	)
	if ok {
		stop, trail = rowStop(at.x, row)
	}

	if l.editing {
		// A click on the text being edited belongs to the editor: it leaves the line
		// open and aims the cursor at the cell it landed on, as far as a line the
		// field shows whole can be aimed. Anywhere else the line is submitted first,
		// and the click is read again as a fresh one.
		if ok && row.on(l) && stop == fContent {
			a.aimEditor(at.x - xContent)
			return nil
		}
		a.commitEdit()
	}
	if !ok {
		return nil
	}

	if row.plan {
		l.planCursor = row.index
		if trail {
			// The date a reminder row ends with names the day the item was logged.
			return a.openPlanDay()
		}
		return a.selectStop(stop)
	}

	a.gotoItem(row.index)
	if double && stop == fContent {
		return a.enterEdit(false)
	}
	return a.selectStop(stop)
}

// clickDates picks a day; the second click on it opens it, which is the list's
// Enter key. The calendar and the search field are left to the keyboard.
func (a *App) clickDates(at spot, double bool) tea.Cmd {
	d := &a.dates
	if d.searching || d.calMode {
		return nil
	}
	i := at.y - frameTop
	if i < 0 || i >= a.listHeight() || d.offset+i >= len(d.matches) {
		return nil
	}

	d.cursor = d.offset + i
	d.scrollSelectedIntoView(a.listHeight())
	if double {
		return a.openSelectedDate("")
	}
	return nil
}

// clickTodos picks an entry of the to-do list; the second click jumps to the day it
// was logged on, as Enter does.
func (a *App) clickTodos(at spot, double bool) tea.Cmd {
	t := &a.todos
	i := at.y - frameTop
	if i < 0 || i >= a.listHeight() || t.offset+i >= len(t.entries) {
		return nil
	}

	t.cursor = t.offset + i
	t.scrollToCursor(a.listHeight())
	if double && t.cursor < len(t.entries) {
		a.openTodoEntry(t.entries[t.cursor])
	}
	return nil
}

// rowAt maps a frame line onto the row drawn there. Lines showing the title, a
// rule, the status bar, the line that counts the reminder rows the cap hid, or the
// blank space under the list answer nothing.
func (a *App) rowAt(y int) (clickRow, bool) {
	top := frameTop
	if band := a.planLines(); band > 0 {
		if y < top+band {
			// The block's own title is its first line, so the rows start one below it.
			i := y - top - 1
			if i < 0 || i >= a.planVisible() {
				return clickRow{}, false
			}
			return clickRow{plan: true, index: i, contentW: a.contentWidth() - planDateTagWidth}, true
		}
		top += band + 1 // the block and the rule under it
	}

	i := y - top
	if i < 0 || i >= a.logListHeight() {
		return clickRow{}, false
	}
	item := a.log.offset + i
	if item >= len(a.items()) {
		return clickRow{}, false
	}
	return clickRow{index: item, contentW: a.contentWidth()}, true
}

// rowStop is the column under the pointer. The cells left of content are fixed,
// the planning dates hang off the end of the column that stretches, and a
// reminder row ends with the date its item was logged rather than a column.
func rowStop(x int, row clickRow) (stop int, trail bool) {
	sched := xContent + row.contentW
	switch {
	case x < xTodo:
		return fIndex, false
	case x < xStart:
		return fTodo, false
	case x < xEnd:
		return half(x-xStart, fStartHour, fStartMinute), false
	case x < xDur:
		return half(x-xEnd, fEndHour, fEndMinute), false
	case x < xContent:
		return half(x-xDur, fDurHour, fDurMinute), false
	case x < sched:
		return fContent, false
	case x < sched+colSched:
		return fScheduled, false
	case x < sched+colSched+colDead:
		return fDeadline, false
	}
	return fDeadline, row.plan
}

// half splits one time column in two. Its first cells belong to the hours, the
// rest to the minutes, so the padding at either end of the column counts as the
// half it touches.
func half(off, hour, minute int) int {
	if off < 4 {
		return hour
	}
	return minute
}

// aimEditor puts the editor's cursor on the clicked cell of its text. It only aims
// at a line that fits the field whole: a scrolled one keeps its own offset inside
// the text input, and a cursor landed on a guessed column is worse than one left
// where it was.
func (a *App) aimEditor(col int) {
	l := &a.log
	if col < 0 {
		return
	}
	value := l.editor.Value()
	if lipgloss.Width(value) > l.editor.Width {
		return
	}

	runes := []rune(value)
	pos, used := len(runes), 0
	for i, r := range runes {
		w := max(lipgloss.Width(string(r)), 1)
		if col < used+w {
			pos = i
			break
		}
		used += w
	}
	l.editor.SetCursor(pos)
}

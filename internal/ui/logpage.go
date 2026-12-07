package ui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/atotto/clipboard"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"orgmaid/internal/keys"
	"orgmaid/internal/store"
)

// A row's cursor sits on one of eleven stops. The visual order is:
// index, todo, start, end, duration, content, scheduled, deadline
const (
	fIndex = iota
	fTodo
	fStartHour
	fStartMinute
	fEndHour
	fEndMinute
	fDurHour
	fDurMinute
	fContent
	fScheduled
	fDeadline
	stopCount
)

// stopNames labels every stop for the key-hint bar.
var stopNames = [stopCount]string{
	"序号", "待办", "开始 小时", "开始 分钟", "结束 小时", "结束 分钟",
	"耗时 小时", "耗时 分钟", "内容", "计划", "截止",
}

// hourStop reports whether a stop is the hour half of its column. The stops come
// in hour/minute pairs, so this is the one thing state needs to know about which
// stop is active.
func hourStop(field int) bool {
	return field == fStartHour || field == fEndHour || field == fDurHour
}

// dateStop reports whether a stop takes date input (MMDD format).
func dateStop(field int) bool {
	return field == fScheduled || field == fDeadline
}

// timeStop reports whether a stop takes typed digits. The index, todo, date, and content
// leave digits to the jump machine instead.
func timeStop(field int) bool {
	return field >= fStartHour && field <= fDurMinute
}

type logState struct {
	field     int // stop the row cursor is on
	editing   bool
	cursor    int
	offset    int
	machine   keys.Machine
	editor    textinput.Model
	clipboard *store.Item

	// plan holds the reminder rows shown above the day's list, and planCursor is
	// the one the cursor holds, or -1 when it stands on the day's own rows. The
	// block is a second list rather than more rows of the day's, because its rows
	// belong to other days and only borrow this page's columns.
	plan       []todoEntry
	planCursor int

	// tensNext is whose turn the next typed digit is: the tens first, then the
	// ones, so two presses fill one reading.
	tensNext bool

	// digitCount tracks how many digits have been typed on a date stop (0-4 for MMDD).
	digitCount int

	// Tag editing state. tagComplete holds the candidates the existing tags
	// offer the tag under the cursor, refreshed on every keystroke.
	tagEditing  bool
	tagEditor   textinput.Model
	tagComplete tagComplete

	// rename is the journal-wide tag rename prompt, nil when it is closed.
	rename *tagRename

	// Picker popup for SCHEDULED/DEADLINE editing
	pickerOpen  bool
	picker      *Picker
	pickerField int // which stop opened the picker (fScheduled or fDeadline)
}

// newLogState starts on the first (index) stop, so horizontal navigation begins
// at the left edge, and outside the reminder block, which the cursor only enters
// by walking up from the day's first row.
func newLogState() logState {
	editor := textinput.New()
	editor.Prompt = ""
	tagEditor := textinput.New()
	tagEditor.Prompt = "标签: "
	return logState{field: fIndex, tensNext: true, editor: editor, tagEditor: tagEditor, planCursor: -1}
}

func (a *App) updateLog(k tea.KeyMsg) tea.Cmd {
	a.status = ""
	a.refreshPlan()

	switch {
	case a.log.pickerOpen:
		return a.updatePicker(k)
	case a.log.rename != nil:
		return a.updateTagRename(k)
	case a.log.tagEditing:
		return a.updateTagEdit(k)
	case a.log.editing:
		return a.updateLogEdit(k)
	case a.log.field != fContent:
		return a.updateLogStop(k)
	default:
		return a.updateLogContent(k)
	}
}

// updatePicker handles keys when the date/time picker popup is open.
func (a *App) updatePicker(k tea.KeyMsg) tea.Cmd {
	l := &a.log
	handled, done := l.picker.Update(k)

	if done {
		// User confirmed - write the selected time back
		item := a.focusItem()
		if item != nil {
			ts := l.picker.SelectedTime()
			if l.pickerField == fScheduled {
				item.Scheduled = &ts
			} else {
				item.Deadline = &ts
			}
			a.save()
		}
		l.pickerOpen = false
		return nil
	}

	if handled {
		return nil
	}

	// Keys the picker didn't handle
	switch k.Type {
	case tea.KeyEsc:
		l.pickerOpen = false
		return nil
	case tea.KeyCtrlC:
		return tea.Quit
	}
	return nil
}

// openPicker opens the date/time picker popup for editing SCHEDULED or DEADLINE.
func (a *App) openPicker(field int) tea.Cmd {
	l := &a.log
	item := a.focusItem()
	if item == nil {
		return nil
	}

	var ts *store.Timestamp
	if field == fScheduled {
		ts = item.Scheduled
	} else {
		ts = item.Deadline
	}

	date := a.date
	hour, minute := 0, 0
	if ts != nil {
		date = ts.DateString()
		hour = ts.Hour
		minute = ts.Minute
	}

	l.picker = NewPicker(date, PickDateTime, nil)
	l.picker.SetTime(hour, minute)
	l.picker.Init(a.width-4, a.height-4)
	l.pickerOpen = true
	l.pickerField = field
	return nil
}

func (a *App) updateLogContent(k tea.KeyMsg) tea.Cmd {
	l := &a.log

	switch ev := l.machine.Feed(k, time.Now()); ev.Kind {
	case keys.Nothing:
		return tick(ev.Wait)
	case keys.Jump:
		a.gotoItem(ev.Target - 1)
		return tick(ev.Wait)
	case keys.GoTop:
		a.gotoItem(0)
		return nil
	case keys.Delete:
		a.deleteItem()
		return nil
	case keys.Pass:
		return a.contentKey(ev.Key)
	}
	return nil
}

// contentKey handles a key on the content stop, where the list itself is moved
// about and every row-level command lives.
func (a *App) contentKey(k tea.KeyMsg) tea.Cmd {
	if r, ok := keys.SingleRune(k); ok {
		if a.rowKey(r) {
			return nil
		}
		if r == '0' {
			return a.selectStop(fIndex)
		}
		// h/l navigate between stops like shift+tab/tab
		if r == 'h' {
			return a.stepStop(-1)
		}
		if r == 'l' {
			return a.stepStop(1)
		}
		cmd, _ := a.rowCommand(r)
		return cmd
	}

	switch k.Type {
	case tea.KeyDown:
		a.moveItem(1)
	case tea.KeyUp:
		a.moveItem(-1)
	case tea.KeyRight:
		return a.openPlanDay()
	case tea.KeyPgDown:
		a.moveItem(a.logListHeight())
	case tea.KeyPgUp:
		a.moveItem(-a.logListHeight())
	case tea.KeyHome:
		a.gotoItem(0)
	case tea.KeyEnd:
		a.gotoItem(len(a.items()) - 1)
	case tea.KeyTab:
		return a.stepStop(1)
	case tea.KeyShiftTab:
		return a.stepStop(-1)
	case tea.KeyEnter:
		return a.enterEdit(false)
	}
	return nil
}

// rowKey handles the four keys that move the cursor or the row it stands on.
// They mean the same thing on every stop: j and k walk the cursor to the
// neighbouring item, which leaves the item itself where it was, while J and K
// carry the item the cursor is on up or down the list. Neither pair touches a
// reading, so no key here can change a clock.
func (a *App) rowKey(r rune) bool {
	switch r {
	case 'j':
		a.moveItem(1)
	case 'k':
		a.moveItem(-1)
	case 'J':
		a.reorderItem(1)
	case 'K':
		a.reorderItem(-1)
	default:
		return false
	}
	return true
}

// rowCommand handles the keys that act on the item under the cursor, wherever
// the cursor stands, and reports whether it took the key.
func (a *App) rowCommand(r rune) (tea.Cmd, bool) {
	switch r {
	case 'i':
		return a.enterEdit(true), true
	case 'a':
		return a.enterEdit(false), true
	case 'o':
		return a.insertBelow(), true
	case 'G':
		a.gotoItem(len(a.items()) - 1)
	case 'y':
		a.copyItem()
	case 'Y':
		a.copyDay()
	case 'p':
		a.pasteItem()
	case 'c':
		a.openDates()
	case 't':
		a.cycleTodo()
	case 'T':
		a.openTodos()
	case 'S':
		return a.setDateStop(fScheduled, a.date), true
	case 'D':
		return a.setDateStop(fDeadline, a.date), true
	case ',':
		return a.editTags(), true
	case 'R':
		return a.startTagRename(), true
	case '/':
		return a.openSearch(), true
	case 'q':
		return tea.Quit, true
	case '?':
		a.page = pageHelp
		a.helpFrom = helpFromLog
	default:
		return nil, false
	}
	return nil, true
}

// updateLogStop is a stop other than content: the cursor sits on one place in the
// row, so a digit goes into the reading under it rather than to the jump machine.
func (a *App) updateLogStop(k tea.KeyMsg) tea.Cmd {
	l := &a.log

	// A digit belongs to the reading being typed, so it never reaches the jump
	// machine here. That includes 0, which is a perfectly good hour and minute.
	if timeStop(l.field) {
		if r, ok := keys.SingleRune(k); ok && r >= '0' && r <= '9' {
			return a.typeDigit(int(r - '0'))
		}
	}

	// Date stops take MMDD input
	if dateStop(l.field) {
		if r, ok := keys.SingleRune(k); ok && r >= '0' && r <= '9' {
			return a.typeDateDigit(int(r - '0'))
		}
	}

	switch ev := l.machine.Feed(k, time.Now()); ev.Kind {
	case keys.Nothing:
		return tick(ev.Wait)
	case keys.Jump:
		a.gotoItem(ev.Target - 1)
		return tick(ev.Wait)
	case keys.GoTop:
		a.gotoItem(0)
		return nil
	case keys.Delete:
		a.deleteItem()
		return nil
	case keys.Pass:
		return a.stopKey(ev.Key)
	}
	return nil
}

// stopKey handles a key on a stop other than the content one. The row commands
// mean the same thing here as there; what is left is the stop's own business:
// the arrows move the number under the cursor on a measured stop, and s writes
// the current clock into one of the two it can be written into.
func (a *App) stopKey(k tea.KeyMsg) tea.Cmd {
	if r, ok := keys.SingleRune(k); ok {
		if a.rowKey(r) {
			return nil
		}
		if r == 's' {
			return a.setNow()
		}
		if r == 'x' {
			return a.clearTime()
		}
		// S sets SCHEDULED to today, D sets DEADLINE to today
		if r == 'S' {
			return a.setDateStop(fScheduled, a.date)
		}
		if r == 'D' {
			return a.setDateStop(fDeadline, a.date)
		}
		// h/l navigate between stops like shift+tab/tab
		if r == 'h' {
			return a.stepStop(-1)
		}
		if r == 'l' {
			return a.stepStop(1)
		}
		cmd, _ := a.rowCommand(r)
		return cmd
	}

	measured := timeStop(a.log.field)
	switch k.Type {
	case tea.KeyRight:
		return a.openPlanDay()
	case tea.KeyUp:
		if a.log.field == fTodo {
			a.cycleTodo()
			return nil
		}
		if dateStop(a.log.field) {
			// Open picker popup for date/time selection
			return a.openPicker(a.log.field)
		}
		if measured {
			return a.adjustStop(1)
		}
		a.moveItem(-1)
	case tea.KeyDown:
		if a.log.field == fTodo {
			a.cycleTodoReverse()
			return nil
		}
		if dateStop(a.log.field) {
			// Open picker popup for date/time selection
			return a.openPicker(a.log.field)
		}
		if measured {
			return a.adjustStop(-1)
		}
		a.moveItem(1)
	case tea.KeyTab:
		return a.stepStop(1)
	case tea.KeyShiftTab:
		return a.stepStop(-1)
	case tea.KeyEsc, tea.KeyEnter:
		return a.selectStop(fContent)
	}
	return nil
}

// stepStop walks along the row, wrapping at either end so the stops form a ring.
func (a *App) stepStop(delta int) tea.Cmd {
	return a.selectStop(wrap(a.log.field+delta, stopCount))
}

// selectStop parks on one stop, which restarts digit entry at the tens.
func (a *App) selectStop(field int) tea.Cmd {
	l := &a.log
	l.field = field
	l.machine.Reset()
	l.tensNext = true
	l.digitCount = 0
	return nil
}

// adjustStop is up and down on a measured stop: the number the cursor stands on
// moves. direction is +1 for the up key, which each stop reads as its own kind
// of increase. Numbers wrap at their own ceiling rather than sticking, so holding
// a key sweeps the whole range.
func (a *App) adjustStop(direction int) tea.Cmd {
	item := a.focusItem()
	if item == nil {
		return nil
	}

	value, limit, step := a.stopReading(item)
	if !a.putStop(item, wrap(value+direction*step, limit+1)) {
		a.status = "耗时由起止时间算出，先填开始时间"
		return nil
	}
	a.save()
	return nil
}

// stopReading is the number the cursor stands on: what it holds, the most it may
// hold, and how far one press of up or down moves it.
func (a *App) stopReading(item *store.Item) (value, limit, step int) {
	limit, step = 59, 5
	if hourStop(a.log.field) {
		limit, step = 23, 1
	}
	hour := hourStop(a.log.field)

	switch a.log.field {
	case fStartHour, fStartMinute, fEndHour, fEndMinute:
		slot := a.clockSlot(item)
		if hour {
			return slot.Hour, limit, step
		}
		return slot.Minute, limit, step
	case fDurHour, fDurMinute:
		hours, minutes := splitDuration(item)
		if hour {
			return hours, limit, step
		}
		return minutes, limit, step
	}
	return 0, limit, step
}

// putStop writes a number back where it came from, and reports whether there was
// anywhere to write it. A span has no number of its own, so its share of the
// reading lands on the end time — which needs a start time to measure from.
func (a *App) putStop(item *store.Item, value int) bool {
	hour := hourStop(a.log.field)

	switch a.log.field {
	case fStartHour, fStartMinute, fEndHour, fEndMinute:
		slot := a.clockSlot(item)
		if hour {
			slot.Hour = value
		} else {
			slot.Minute = value
		}
	case fDurHour, fDurMinute:
		hours, minutes := splitDuration(item)
		if hour {
			hours = value
		} else {
			minutes = value
		}
		return item.AddDuration(hours*60 + minutes)
	}
	return true
}

// clockSlot is the reading a start or end stop writes to. An empty one is
// created at 00:00 on the row's own date, which is what the cursor then steps
// away from.
func (a *App) clockSlot(item *store.Item) *store.Timestamp {
	date := a.rowDate()
	if a.log.field == fEndHour || a.log.field == fEndMinute {
		if item.End == nil {
			ts, _ := store.TimestampFromDateTime(date, 0, 0)
			item.End = &ts
		}
		return item.End
	}
	if item.Start == nil {
		ts, _ := store.TimestampFromDateTime(date, 0, 0)
		item.Start = &ts
	}
	return item.Start
}

// splitDuration is the item's span in whole hours and minutes, zero when it has
// no span yet — an unset duration is where editing starts.
func splitDuration(item *store.Item) (hours, minutes int) {
	dur, _ := item.Duration()
	total := int(dur / time.Minute)
	return total / 60, total % 60
}

// typeDigit writes one numeral into the reading under the cursor. The tens go
// first and then the ones, and an accepted press hands the turn to the other
// half: two presses fill one reading, a third starts the next. A press whose
// number would fall outside the clock — 25 时, 69 分 — is dropped whole, the turn
// included, so a refused digit cannot be waiting in the other half.
func (a *App) typeDigit(d int) tea.Cmd {
	l := &a.log
	item := a.focusItem()
	if item == nil {
		return nil
	}

	value, limit, _ := a.stopReading(item)
	next := value/10*10 + d
	if l.tensNext {
		next = d*10 + value%10
	}
	if next > limit {
		a.status = fmt.Sprintf("%s 最大 %d", stopNames[l.field], limit)
		return nil
	}
	if !a.putStop(item, next) {
		a.status = "耗时由起止时间算出，先填开始时间"
		return nil
	}

	l.tensNext = !l.tensNext
	a.save()
	return nil
}

// setNow is the s key: the clock reading written as it is, so logging a span
// that starts now costs one keystroke. The span stops have no reading of their
// own, so the key is inert there.
func (a *App) setNow() tea.Cmd {
	l := &a.log
	item := a.focusItem()
	if item == nil {
		return nil
	}

	now := store.NowTimestamp()
	// Use the row's own date, not the one being viewed: a reminder is another
	// day's record and its clock has to stay on that day.
	ts, _ := store.TimestampFromDateTime(a.rowDate(), now.Hour, now.Minute)

	switch l.field {
	case fStartHour, fStartMinute:
		item.Start = &ts
	case fEndHour, fEndMinute:
		item.End = &ts
	default:
		return nil
	}

	l.tensNext = true
	a.save()
	return nil
}

// clearTime is the x key: it removes the start or end time the cursor stands on.
// The duration stops have no time of their own, so the key is inert there.
func (a *App) clearTime() tea.Cmd {
	item := a.focusItem()
	if item == nil {
		return nil
	}

	switch a.log.field {
	case fStartHour, fStartMinute:
		item.Start = nil
	case fEndHour, fEndMinute:
		item.End = nil
	case fScheduled:
		item.Scheduled = nil
	case fDeadline:
		item.Deadline = nil
	default:
		return nil
	}

	a.log.tensNext = true
	a.save()
	return nil
}

// dateSlot returns the Timestamp pointer for a date stop, creating one if needed.
func (a *App) dateSlot(item *store.Item) **store.Timestamp {
	if a.log.field == fDeadline {
		return &item.Deadline
	}
	return &item.Scheduled
}

// setDateStop sets a date stop to the given date string.
func (a *App) setDateStop(field int, date string) tea.Cmd {
	l := &a.log
	item := a.focusItem()
	if item == nil {
		return nil
	}

	// Only work on date stops
	if field != fScheduled && field != fDeadline {
		return nil
	}

	ts, ok := store.TimestampFromDateOnly(date)
	if !ok {
		return nil
	}

	if field == fScheduled {
		item.Scheduled = &ts
	} else {
		item.Deadline = &ts
	}

	l.tensNext = true
	a.save()
	return nil
}

// typeDateDigit handles digit input on date stops (MMDD format).
func (a *App) typeDateDigit(d int) tea.Cmd {
	l := &a.log
	item := a.focusItem()
	if item == nil {
		return nil
	}

	slot := a.dateSlot(item)
	if *slot == nil {
		ts, _ := store.TimestampFromDateOnly(a.date)
		*slot = &ts
	}

	ts := *slot
	// MMDD input: first two digits are month, next two are day
	// We accumulate digits in tensNext order
	switch {
	case l.tensNext:
		// First digit of month (tens)
		if d > 1 {
			a.status = "月份十位最大为1"
			return nil
		}
		ts.Month = d*10 + ts.Month%10
	case l.digitCount == 1:
		// Second digit of month (ones)
		month := ts.Month/10*10 + d
		if month < 1 || month > 12 {
			a.status = "月份需在1-12之间"
			return nil
		}
		ts.Month = month
	case l.digitCount == 2:
		// First digit of day (tens)
		if d > 3 {
			a.status = "日期十位最大为3"
			return nil
		}
		ts.Day = d*10 + ts.Day%10
	case l.digitCount == 3:
		// Second digit of day (ones)
		day := ts.Day/10*10 + d
		if day < 1 || day > 31 {
			a.status = "日期需在1-31之间"
			return nil
		}
		ts.Day = day
		// Validate the full date
		testDate := fmt.Sprintf("%04d-%02d-%02d", ts.Year, ts.Month, day)
		if _, err := time.Parse(store.DateLayout, testDate); err != nil {
			a.status = "无效日期"
			return nil
		}
		l.digitCount = 0
		l.tensNext = true
		*slot = ts
		a.save()
		return nil
	}

	l.tensNext = false
	l.digitCount++
	*slot = ts
	return nil
}

// adjustDate moves the date on a date stop by delta days.
func (a *App) adjustDate(delta int) tea.Cmd {
	item := a.focusItem()
	if item == nil {
		return nil
	}

	slot := a.dateSlot(item)
	if *slot == nil {
		ts, _ := store.TimestampFromDateOnly(a.date)
		*slot = &ts
	}

	ts := *slot
	t := ts.ToTime().AddDate(0, 0, delta)
	newTs := store.Timestamp{
		Year:  t.Year(),
		Month: int(t.Month()),
		Day:   t.Day(),
	}
	*slot = &newTs
	a.save()
	return nil
}

func (a *App) updateLogEdit(k tea.KeyMsg) tea.Cmd {
	switch k.Type {
	case tea.KeyCtrlC:
		return tea.Quit
	case tea.KeyEsc, tea.KeyEnter:
		return a.commitEdit()
	}
	var cmd tea.Cmd
	a.log.editor, cmd = a.log.editor.Update(k)
	return cmd
}

// updateTagEdit handles a key in the tag field. The dropdown is the field's own
// typeahead: ↑ and ↓ walk its candidates, and Tab is the one key that takes the
// picked one onto the tag under the cursor, leaving the field open for the next
// tag. Enter never completes — it saves the field exactly as it stands, so the
// newline key cannot quietly rewrite a tag — and Esc saves too.
func (a *App) updateTagEdit(k tea.KeyMsg) tea.Cmd {
	switch k.Type {
	case tea.KeyCtrlC:
		return tea.Quit
	case tea.KeyEsc:
		a.commitTagEdit()
		return nil
	case tea.KeyEnter:
		a.commitTagEdit()
		return nil
	case tea.KeyTab:
		a.acceptTagComplete()
		return nil
	case tea.KeyUp:
		a.stepTagChoice(-1)
		return nil
	case tea.KeyDown:
		a.stepTagChoice(1)
		return nil
	}
	var cmd tea.Cmd
	a.log.tagEditor, cmd = a.log.tagEditor.Update(k)
	a.refreshTagComplete()
	return cmd
}

// onTick expires a half-typed gg or dd.
func (a *App) onTick(now time.Time) tea.Cmd {
	if a.page != pageLog || a.log.editing {
		return nil
	}
	return tick(a.log.machine.Pending(now))
}

func (a *App) enterEdit(atStart bool) tea.Cmd {
	item := a.focusItem()
	if item == nil {
		return nil
	}

	l := &a.log
	l.machine.Reset()
	l.tensNext = true
	l.editor.SetValue(item.Content)
	l.editor.Width = a.focusContentWidth()
	if atStart {
		l.editor.CursorStart()
	} else {
		l.editor.CursorEnd()
	}
	l.field = fContent
	l.editing = true
	return l.editor.Focus()
}

func (a *App) commitEdit() tea.Cmd {
	l := &a.log
	l.editor.Blur()

	if item := a.focusItem(); item != nil {
		item.Content = l.editor.Value()
		a.save()
	}

	l.editing = false
	return a.selectStop(fIndex)
}

func (a *App) insertBelow() tea.Cmd {
	if a.planRefuse("新建") {
		return nil
	}
	items := a.items()
	at := a.log.cursor + 1
	if len(items) == 0 {
		at = 0
	}
	if at > len(items) {
		at = len(items)
	}

	day := a.editableDay()
	now := store.NowTimestamp()
	ts, _ := store.TimestampFromDateTime(a.date, now.Hour, now.Minute)

	// The new item starts now, so the one above it — the task logged until this
	// moment — stops now too, if it never got an end of its own. It gets its own
	// copy of the reading: one *store.Timestamp shared by two items would let
	// editing either of them move the other.
	if at > 0 {
		if prev := &day.Items[at-1]; prev.Start != nil && prev.End == nil {
			stop := ts
			prev.End = &stop
		}
	}

	day.Items = append(day.Items, store.Item{})
	copy(day.Items[at+1:], day.Items[at:])
	day.Items[at] = store.Item{Start: &ts}
	a.save()

	a.log.cursor = at
	a.scrollToCursor()
	return a.enterEdit(false)
}

func (a *App) deleteItem() {
	if a.planRefuse("删除") {
		return
	}
	items := a.items()
	i := a.log.cursor
	if i < 0 || i >= len(items) {
		return
	}

	day := a.editableDay()
	day.Items = append(day.Items[:i], day.Items[i+1:]...)
	a.save()
	a.gotoItem(i)
}

// reorderItem swaps the selected item with its neighbour and follows it, so an
// item being moved stays under the cursor the whole way. delta counts toward the
// end of the list: +1 moves the item down the screen.
func (a *App) reorderItem(delta int) {
	if a.planRefuse("移动") {
		return
	}
	items := a.items()
	i := a.log.cursor
	j := i + delta
	if i < 0 || j < 0 || j >= len(items) {
		return
	}

	day := a.editableDay()
	day.Items[i], day.Items[j] = day.Items[j], day.Items[i]
	a.save()
	a.gotoItem(j)
}

func (a *App) copyItem() {
	item := a.focusItem()
	if item == nil {
		return
	}
	clone := item.Clone()
	a.log.clipboard = &clone

	// Format item as org-mode text
	text := formatItem(clone)

	where := "已复制第 " + strconv.Itoa(a.log.cursor+1) + " 项"
	if entry, ok := a.planEntry(); ok {
		where = "已复制 " + entry.date + " 的第 " + strconv.Itoa(entry.index+1) + " 项"
	}

	// Copy to system clipboard
	if err := clipboard.WriteAll(text); err != nil {
		a.status = where + "（剪贴板写入失败）"
	} else {
		a.status = where + "到剪贴板"
	}
}

// formatItem renders a single item in org-mode format.
func formatItem(it store.Item) string {
	var b strings.Builder
	b.WriteString("** ")
	if it.Todo != "" {
		b.WriteString(it.Todo)
		b.WriteByte(' ')
	}
	b.WriteString(it.Content)
	if len(it.Tags) > 0 {
		b.WriteString("  :")
		b.WriteString(strings.Join(it.Tags, ":"))
		b.WriteString(":")
	}
	b.WriteByte('\n')
	if it.Start != nil {
		fmt.Fprintf(&b, "   - START: %s\n", it.Start)
	}
	if it.End != nil {
		fmt.Fprintf(&b, "   - END: %s\n", it.End)
	}
	return b.String()
}

func (a *App) copyDay() {
	day := a.day()
	if day == nil || len(day.Items) == 0 {
		a.status = "当日无记录"
		return
	}

	var b strings.Builder
	fmt.Fprintf(&b, "* %s\n", day.Date)
	for _, it := range day.Items {
		b.WriteString(formatItem(it))
	}

	if err := clipboard.WriteAll(b.String()); err != nil {
		a.status = "已复制当日记录（剪贴板写入失败）"
	} else {
		a.status = "已复制当日 " + strconv.Itoa(len(day.Items)) + " 项记录到剪贴板"
	}
}

func (a *App) pasteItem() {
	if a.log.clipboard == nil {
		a.status = "剪贴板为空"
		return
	}
	day := a.editableDay()
	day.Items = append(day.Items, a.log.clipboard.Clone())
	a.save()
	a.gotoItem(len(day.Items) - 1)
	a.status = "已粘贴到第 " + strconv.Itoa(len(day.Items)) + " 项"
}

// cycleTodo walks the status of the current item: 无 → TODO → ING → DONE → 无.
func (a *App) cycleTodo() {
	if item := a.focusItem(); item != nil {
		a.setTodo(item, store.NextTodo(item.Todo))
	}
}

// cycleTodoReverse walks the same ladder backwards: 无 → DONE → ING → TODO → 无.
func (a *App) cycleTodoReverse() {
	if item := a.focusItem(); item != nil {
		a.setTodo(item, store.PrevTodo(item.Todo))
	}
}

// setTodo writes a status keyword and says what the row became.
func (a *App) setTodo(item *store.Item, todo string) {
	item.Todo = todo
	if todo == "" {
		a.status = "取消标记"
	} else {
		a.status = "标记为" + store.TodoLabel(todo)
	}
	a.save()
}

// editTags opens the tag editor for the current item. The cursor lands after a
// space, at the beginning of an empty tag, so the first character typed starts
// a new tag: sitting it on the end of an old one would silently extend that tag
// and leave the completion list with nothing to match.
func (a *App) editTags() tea.Cmd {
	item := a.focusItem()
	if item == nil {
		return nil
	}
	l := &a.log
	l.tagEditing = true
	l.tagComplete = tagComplete{}

	value := strings.Join(item.Tags, " ")
	if value != "" {
		value += " "
	}
	// The field takes what the label, the prompt and the key hint leave of the
	// bar — the prompt is drawn outside the field's own width — so the hint is
	// never pushed off the end of a long tag list.
	l.tagEditor.SetValue(value)
	l.tagEditor.Width = max(8, a.width-lipgloss.Width(tagEditLabel)-lipgloss.Width(tagEditHint)-
		lipgloss.Width(l.tagEditor.Prompt)-1)
	l.tagEditor.CursorEnd()
	a.refreshTagComplete()
	return l.tagEditor.Focus()
}

// commitTagEdit saves the tags from the editor.
func (a *App) commitTagEdit() {
	l := &a.log
	l.tagEditor.Blur()
	if item := a.focusItem(); item != nil {
		raw := strings.Fields(l.tagEditor.Value())
		seen := map[string]bool{}
		var tags []string
		for _, t := range raw {
			if !seen[t] {
				seen[t] = true
				tags = append(tags, t)
			}
		}
		item.Tags = tags
		a.save()
	}
	l.tagEditing = false
	l.tagComplete = tagComplete{}
}

// focusItem is the item the stops read and write. Inside the reminder block it
// is that row's item, which lives on the day it was logged; otherwise it is a
// row of the day being viewed. It is nil when the cursor stands on nothing.
func (a *App) focusItem() *store.Item {
	if it := a.planItem(); it != nil {
		return it
	}
	day := a.editableDay()
	i := a.log.cursor
	if i < 0 || i >= len(day.Items) {
		return nil
	}
	return &day.Items[i]
}

func (a *App) items() []store.Item {
	if day := a.day(); day != nil {
		return day.Items
	}
	return nil
}

// gotoItem moves the row cursor onto one of the day's own rows, which is also
// how the cursor leaves the reminder block. A fill cycle belongs to the reading
// it started on, so landing on another row starts the next digit at the tens
// again.
func (a *App) gotoItem(i int) {
	l := &a.log
	l.planCursor = -1
	if n := len(a.items()); n > 0 {
		l.cursor = clamp(i, 0, n-1)
	} else {
		l.cursor = 0
	}
	l.tensNext = true
	a.scrollToCursor()
}

// moveItem is j and k, and the arrows that stand in for them. The reminder block
// sits above the day's rows, so walking up off the first row steps into it and
// walking down off its last row steps back out onto the rows the reader was on.
func (a *App) moveItem(delta int) {
	l := &a.log

	if l.planCursor >= 0 {
		if next := l.planCursor + delta; next < a.planVisible() {
			l.planCursor = max(next, 0)
			return
		}
		a.gotoItem(max(l.offset, 0))
		return
	}

	if delta < 0 && l.cursor == 0 && a.planVisible() > 0 {
		l.planCursor = a.planVisible() - 1
		return
	}
	a.gotoItem(l.cursor + delta)
}

func (a *App) scrollToCursor() {
	height := a.logListHeight()
	l := &a.log
	l.offset = clamp(l.offset, 0, l.cursor)
	if l.cursor >= l.offset+height {
		l.offset = l.cursor - height + 1
	}
}

// enterDay points the log page at a date, resetting the cursor and where it
// stands on the row.
func (a *App) enterDay(date string) {
	a.date = date
	a.page = pageLog
	a.log.field = fIndex
	a.log.editing = false
	a.log.machine.Reset()
	a.log.tensNext = true
	a.log.editor.Blur()
	a.log.cursor = 0
	a.log.offset = 0
	a.log.plan = nil
	a.log.planCursor = -1
}

func (a *App) listHeight() int {
	if h := a.height - 4; h > 1 {
		return h
	}
	return 1
}

// logListHeight is how many of the day's own rows fit on screen. The reminder
// block spends rows of the same budget — its title, its rows, and the rule that
// closes it — which is why the two are not equal. Counting only planLines would
// leave the frame one line taller than the terminal, and every row one line off
// the cell the pointer and the popups aim at.
func (a *App) logListHeight() int {
	band := a.planLines()
	if band > 0 {
		band++ // the rule drawn under the block
	}
	if h := a.listHeight() - band; h > 1 {
		return h
	}
	return 1
}

// refreshPlan rebuilds the reminder rows the cursor can stand on. It runs before
// every key and before every frame, because an edit can move a row out of the
// block — marking it done takes it away — and a cursor left on a row that is no
// longer drawn would edit the neighbour it slid into.
func (a *App) refreshPlan() {
	l := &a.log
	l.plan = a.openTodosOn(a.date)
	if cursor := a.planVisible(); l.planCursor >= cursor {
		l.planCursor = cursor - 1
	}
}

// inBand reports whether the cursor holds a reminder row rather than one of the
// day's own.
func (a *App) inBand() bool { return a.log.planCursor >= 0 }

// planVisible is how many reminder rows the block shows. The cap keeps a journal
// full of undated to-dots from covering the day's own rows.
func (a *App) planVisible() int {
	return min(len(a.log.plan), maxPlanRows)
}

// planLines is the block's height: its title row, the rows it shows, and the
// line that counts whatever the cap hid.
func (a *App) planLines() int {
	visible := a.planVisible()
	if visible == 0 {
		return 0
	}
	lines := 1 + visible
	if len(a.log.plan) > visible {
		lines++
	}
	return lines
}

// planEntry is the reminder row under the cursor.
func (a *App) planEntry() (todoEntry, bool) {
	l := &a.log
	if l.planCursor < 0 || l.planCursor >= len(l.plan) {
		return todoEntry{}, false
	}
	return l.plan[l.planCursor], true
}

// planItem is the reminder row under the cursor, read back out of the journal.
// The cached pointer in the entry is not used: a row of another day goes stale
// the moment that day is rebuilt, and the edit would land nowhere.
func (a *App) planItem() *store.Item {
	entry, ok := a.planEntry()
	if !ok {
		return nil
	}
	return entry.resolve(a.journal())
}

// rowDate is the day the row under the cursor belongs to. A clock the stops have
// to invent lands on that day, so editing a reminder cannot move its time into
// the day being viewed. Planning dates are the exception: S, D and the picker all
// offer the day being viewed, which is the day the reader is planning for.
func (a *App) rowDate() string {
	if entry, ok := a.planEntry(); ok {
		return entry.date
	}
	return a.date
}

// focusContentWidth is the content column the editor is laid out in. A reminder
// row spends the end of it on the date the item was logged.
func (a *App) focusContentWidth() int {
	w := a.contentWidth()
	if a.inBand() {
		w -= planDateTagWidth
	}
	if w < 1 {
		return 1
	}
	return w
}

// planRefuse says the key writes a whole row, which only the day the row belongs
// to can be told to do, and reports that the cursor stands on a reminder.
func (a *App) planRefuse(verb string) bool {
	entry, ok := a.planEntry()
	if !ok {
		return false
	}
	a.status = "那是 " + entry.date + " 的记录，按 → 打开那天再" + verb
	return true
}

// openPlanDay takes the cursor out of the block and onto the row in the day it
// was logged, which is where the row-level commands all work.
func (a *App) openPlanDay() tea.Cmd {
	entry, ok := a.planEntry()
	if !ok {
		return nil
	}
	a.enterDay(entry.date)
	a.log.cursor = entry.index
	a.scrollToCursor()
	return nil
}

// contentWidth is the one column that stretches with the terminal. Its floor is
// a single cell so the row still lands exactly on the right edge: a row built
// wider than the terminal has to be cut, and a cut that lands in the middle of a
// wide glyph leaves a cell the canvas then fills with the program background.
func (a *App) contentWidth() int {
	if w := a.width - fixedWidth; w > 1 {
		return w
	}
	return 1
}

func (a *App) viewLog() string {
	a.refreshPlan()
	items := a.items()
	height := a.logListHeight()

	rows := make([]string, 0, height)
	if len(items) == 0 {
		rows = append(rows, a.emptyRow())
	}
	for i := a.log.offset; i < len(items) && len(rows) < height; i++ {
		rows = append(rows, a.renderRow(i, items[i]))
	}
	for len(rows) < height {
		rows = append(rows, "")
	}

	parts := []string{a.renderTitle(), divider(a.width)}
	if band := a.planBand(); len(band) > 0 {
		parts = append(parts, lipgloss.JoinVertical(lipgloss.Left, band...), divider(a.width))
	}
	parts = append(parts,
		lipgloss.JoinVertical(lipgloss.Left, rows...),
		divider(a.width),
		a.renderStatus())

	base := lipgloss.JoinVertical(lipgloss.Left, parts...)

	// The tag dropdown hangs above the status bar, where the field it belongs to
	// is drawn, so it never covers the row being tagged. Choosing *which* tag to
	// rename is a question about the whole file instead, so that one gets a popup
	// in the middle of the screen; the new name it then asks for is an ordinary
	// typeahead, drawn like the tag editor's.
	if a.log.rename != nil && a.log.rename.stage == 0 {
		base = a.overlayTagPicker(base)
	} else if a.log.tagEditing || a.log.rename != nil {
		base = a.overlayTagMenu(base)
	}

	// Overlay picker popup if open
	if a.log.pickerOpen && a.log.picker != nil {
		return a.overlayPicker(base)
	}

	return base
}

// planDateTagWidth is the cells a reminder row spends on the date its item was
// logged: a space and a canonical date.
const planDateTagWidth = 1 + len("2026-01-02")

// planBand is the block above the day's rows: the to-do and in-progress work
// planned on other days whose schedule covers this date. Its rows are drawn with
// the day's own columns, so the cursor means the same thing in either block.
func (a *App) planBand() []string {
	l := &a.log
	visible := a.planVisible()
	if visible == 0 {
		return nil
	}

	lines := []string{spread(a.width,
		titleStyle.Render("\uf0ae 今日待办"),
		dimStyle.Render(fmt.Sprintf("%d 项，来自其他日期的计划", len(l.plan))))}

	for i := 0; i < visible; i++ {
		lines = append(lines, a.renderPlanRow(i, l.plan[i]))
	}
	if hidden := len(l.plan) - visible; hidden > 0 {
		lines = append(lines, dimStyle.Render(strings.Repeat(" ", colMark)+
			fmt.Sprintf("另有 %d 项，按 T 查看全部", hidden)))
	}
	return lines
}

// overlayPicker draws the picker popup centered on the screen.
func (a *App) overlayPicker(base string) string {
	p := a.log.picker
	popupWidth := 32
	popupHeight := a.height - 4
	if popupHeight < 15 {
		popupHeight = 15
	}
	p.Init(popupWidth, popupHeight)

	popup := p.View()

	// Wrap popup in a border
	borderStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(fg(pal.Divider)).
		Padding(1, 2)

	popup = borderStyle.Render(popup)

	// Center the popup
	popupLines := strings.Split(popup, "\n")
	popupW := lipgloss.Width(popup)
	popupH := len(popupLines)

	leftPad := (a.width - popupW) / 2
	if leftPad < 0 {
		leftPad = 0
	}
	topPad := (a.height - popupH) / 2
	if topPad < 0 {
		topPad = 0
	}

	// Build the overlay
	baseLines := strings.Split(base, "\n")
	for len(baseLines) < a.height {
		baseLines = append(baseLines, "")
	}

	// Overlay the popup onto the base
	for i := 0; i < popupH && topPad+i < len(baseLines); i++ {
		line := popupLines[i]
		paddedLine := strings.Repeat(" ", leftPad) + line
		baseLines[topPad+i] = paddedLine
	}

	return strings.Join(baseLines, "\n")
}

func (a *App) emptyRow() string {
	hint := "\uf466 今日暂无记录，按 o 新建"
	lead := clamp(a.width-lipgloss.Width(hint), colMark, fixedWidth)
	return cell(strings.Repeat(" ", lead)+hint, a.width, lipgloss.Left, fg(pal.Dim), transparent)
}

// noDuration fills the duration column of an item that has no span yet. It is
// as wide as store.FormatDuration output, so the column keeps its shape.
const noDuration = "--h--m"

// renderRow draws one of the day's own rows.
func (a *App) renderRow(i int, it store.Item) string {
	l := &a.log
	selected := i == l.cursor
	return a.rowLine(i+1, it, selected, selected && l.editing, a.contentWidth(), "")
}

// renderPlanRow draws one reminder row. It takes the day's columns whole, so the
// stop the cursor stands on sits where the reader has learned to look, and adds
// the date the item was logged: the row is not this day's, and editing it changes
// the day it belongs to.
func (a *App) renderPlanRow(i int, entry todoEntry) string {
	it := entry.resolve(a.journal())
	if it == nil {
		return ""
	}
	l := &a.log
	selected := i == l.planCursor
	return a.rowLine(entry.index+1, *it, selected, selected && l.editing,
		a.contentWidth()-planDateTagWidth, entry.date)
}

// rowLine lays out a row of either block. trail is the date a reminder row hangs
// off the end, and contentWidth is what is left of the stretching column for it,
// so the two stay in step with the columns around them.
func (a *App) rowLine(n int, it store.Item, selected, editing bool, contentWidth int, trail string) string {
	l := &a.log

	// Only the selected row has a stop under the cursor, and the editor owns the
	// screen while it is open.
	focus := -1
	if selected && !editing {
		focus = l.field
	}

	// A row is a line of readings in their own accents rather than a stack of
	// bands, so the only ground it carries is the one the selected row sits on.
	ground := transparent
	if selected {
		ground = bg(pal.Row)
	}

	mark := " "
	if selected {
		mark = "\uf0da"
	}

	if contentWidth < 1 {
		contentWidth = 1
	}

	trailRun := ""
	if trail != "" {
		trailRun = run(" "+trail, fg(pal.Dim), ground)
	}

	row := cell(mark, colMark, lipgloss.Left, fg(pal.Warn), ground) +
		lipgloss.JoinHorizontal(lipgloss.Top,
			a.indexCell(n, ground, focus == fIndex),
			a.todoCell(it.Todo, ground, false),
			a.clockCell(it.Start, fg(pal.Start), ground, focus == fStartHour, focus == fStartMinute, " -")+
				a.clockCell(it.End, fg(pal.End), ground, focus == fEndHour, focus == fEndMinute, "  "),
			a.durationCell(it, ground, focus == fDurHour, focus == fDurMinute),
			a.contentCell(it, ground, selected, selected && editing, contentWidth),
			a.schedCell(it.Scheduled, ground, false),
			a.deadCell(it.Deadline, ground, false),
		) + trailRun

	// The columns are the ones rowAt and rowStop put a click on, so the overlay
	// that lifts one of them out of the row has to agree with them cell for cell.
	xSched := xContent + contentWidth
	xDead := xSched + colSched

	switch focus {
	case fTodo:
		// Only expand if TODO is not empty
		if it.Todo != "" {
			expanded := a.todoCell(it.Todo, ground, true)
			row = overlay(row, expanded, xTodo)
		}
	case fScheduled:
		expanded := a.schedCell(it.Scheduled, ground, true)
		// Expand backward if would exceed screen width
		x := xSched
		if xSched+expandedDate > a.width {
			x = xSched - (expandedDate - colSched)
			if x < 0 {
				x = 0
			}
		}
		row = overlay(row, expanded, x)
	case fDeadline:
		expanded := a.deadCell(it.Deadline, ground, true)
		// Expand backward if would exceed screen width
		x := xDead
		if xDead+expandedDate > a.width {
			x = xDead - (expandedDate - colDead)
			if x < 0 {
				x = 0
			}
		}
		row = overlay(row, expanded, x)
	case fContent:
		// Highlight content area with bold text
		highlighted := a.contentCellHighlighted(it, ground, selected, selected && editing, contentWidth)
		row = overlay(row, highlighted, xContent)
	}

	return cut(row, a.width)
}

// indexCell is the item number. It is the one stop that takes the cursor's block
// whole, having no hour and minute to split it between.
func (a *App) indexCell(n int, ground lipgloss.TerminalColor, active bool) string {
	return cell(strconv.Itoa(n)+".", colIndex, lipgloss.Right,
		choose(active, fg(pal.Ink), fg(pal.Index)),
		choose(active, bg(pal.Field), ground))
}

// todoInk is how a status keyword is painted: the words for the expanded and
// compact columns, and the ground they sit on. Every keyword is padded to the
// same width so the columns keep their shape as a row cycles through them.
func todoInk(todo string) (text, compact string, color lipgloss.TerminalColor) {
	switch todo {
	case "TODO":
		color = bg("#5b8abf")
	case "ING":
		color = bg("#c98a4b")
	case "DONE":
		color = bg("#6aaa7a")
	default:
		return "", "", transparent
	}
	return fmt.Sprintf(" %-4s ", todo), " " + todo[:1] + " ", color
}

// todoCell shows the status keyword in a compact column.
// Compact: " T ", " I " or " D ". Expanded (when focused): " TODO " and friends.
func (a *App) todoCell(todo string, ground lipgloss.TerminalColor, active bool) string {
	text, compact, color := todoInk(todo)
	if text == "" {
		if active {
			return todoExpandable.RenderEmptyExpanded()
		}
		return todoExpandable.RenderEmptyCompact(ground)
	}

	col := fg(pal.Ink)
	if active {
		// Expanded view - use the keyword's own color with space separators
		return todoExpandable.RenderExpanded(text, col, color)
	}

	// Compact view
	return todoExpandable.RenderCompact(compact, col, color, ground)
}

// schedCell shows SCHEDULED in a compact column.
// Compact: " S " if set, empty otherwise.
// Expanded (when focused): shows " S: 2026-09-21 09:30 " with space separators.
func (a *App) schedCell(ts *store.Timestamp, ground lipgloss.TerminalColor, active bool) string {
	if ts == nil {
		if active {
			styled := lipgloss.NewStyle().
				Foreground(fg(pal.Start)).
				Background(bg(pal.Start)).
				Bold(true).
				Render(" S: -- ")
			return schedExpandable.RenderExpanded(styled, fg(pal.Start), bg(pal.Start))
		}
		return schedExpandable.RenderEmptyCompact(ground)
	}

	if active {
		// Expanded view: " S: 2026-09-21 09:30 "
		text := fmt.Sprintf(" S: %s %02d:%02d ", ts.DateString(), ts.Hour, ts.Minute)
		return schedExpandable.RenderExpanded(text, fg(pal.Ink), bg(pal.Start))
	}

	// Compact view
	return schedExpandable.RenderCompact(" S ", fg(pal.Start), ground, ground)
}

// deadCell shows DEADLINE in a compact column.
// Compact: " D " if set, empty otherwise.
// Expanded (when focused): shows " D: 2026-09-21 09:30 " with space separators.
func (a *App) deadCell(ts *store.Timestamp, ground lipgloss.TerminalColor, active bool) string {
	if ts == nil {
		if active {
			styled := lipgloss.NewStyle().
				Foreground(fg(pal.Crossed)).
				Background(bg(pal.Crossed)).
				Bold(true).
				Render(" D: -- ")
			return deadExpandable.RenderExpanded(styled, fg(pal.Crossed), bg(pal.Crossed))
		}
		return deadExpandable.RenderEmptyCompact(ground)
	}

	if active {
		// Expanded view: " D: 2026-09-21 09:30 "
		text := fmt.Sprintf(" D: %s %02d:%02d ", ts.DateString(), ts.Hour, ts.Minute)
		return deadExpandable.RenderExpanded(text, fg(pal.Ink), bg(pal.Crossed))
	}

	// Compact view
	return deadExpandable.RenderCompact(" D ", fg(pal.Crossed), ground, ground)
}

// clockCell is one of the two time columns: the reading in its own accent with a
// cell of padding either side, and the half the cursor stands on lifted onto the
// block. An unset clock is a placeholder rather than a reading, so it takes the
// secondary colour; the block still lands on the half the cursor is on, because
// an empty clock is as fillable as a full one.
func (a *App) clockCell(t *store.Timestamp, accent, ground lipgloss.TerminalColor, hourActive, minuteActive bool, trail string) string {
	ink := accent
	if t == nil {
		ink = fg(pal.Dim)
	}

	hour, sep, minute := "--", ":", "--"
	if t != nil {
		hour = fmt.Sprintf("%02d", t.Hour)
		minute = fmt.Sprintf("%02d", t.Minute)
	}

	return run(" ", ink, ground) +
		run(hour, choose(hourActive, fg(pal.Ink), ink), choose(hourActive, bg(pal.Field), ground)) +
		run(sep, ink, ground) +
		run(minute, choose(minuteActive, fg(pal.Ink), ink), choose(minuteActive, bg(pal.Field), ground)) +
		run(trail, ink, ground)
}

// durationCell is the span column, editable through the end time standing behind
// it. The hour and the minute are separate stops, as in the clock columns, and a
// span that runs past midnight takes the accent that says so.
func (a *App) durationCell(it store.Item, ground lipgloss.TerminalColor, hourActive, minuteActive bool) string {
	ink, text := fg(pal.Duration), noDuration
	if it.Start != nil && it.End != nil {
		dur, crossed := it.Duration()
		text = store.FormatDuration(dur)
		if crossed {
			ink = fg(pal.Crossed)
		}
	} else {
		ink = fg(pal.Dim)
	}

	hour, unit, minute := text[0:2], text[2:3], text[3:5]

	return run(" ", ink, ground) +
		run(hour, choose(hourActive, fg(pal.Ink), ink), choose(hourActive, bg(pal.Field), ground)) +
		run(unit, ink, ground) +
		run(minute, choose(minuteActive, fg(pal.Ink), ink), choose(minuteActive, bg(pal.Field), ground)) +
		run(text[5:6], ink, ground) +
		run(" ", ink, ground)
}

// contentCell is the row's own text, and the reason the other columns keep their
// accents quiet: it is what the day is read for. A row the cursor is on lifts it
// to the brighter of the two text colours, the editor takes over while it is
// open, and a row with nothing logged says so in the secondary colour.
func (a *App) contentCell(it store.Item, ground lipgloss.TerminalColor, selected, editing bool, width int) string {
	return a.contentText(it, ground, selected, editing, width, false)
}

// contentCellHighlighted is the same cell with the content in bold, which is how
// the stop under the cursor picks the row out.
func (a *App) contentCellHighlighted(it store.Item, ground lipgloss.TerminalColor, selected, editing bool, width int) string {
	return a.contentText(it, ground, selected, editing, width, true)
}

// contentText lays the cell out run by run rather than as one styled string:
// a marker tag carries a colour of its own, and a colour applied over the whole
// cell would be cancelled by the reset inside it. The cell is padded to width by
// hand for the same reason, so the row keeps its columns.
func (a *App) contentText(it store.Item, ground lipgloss.TerminalColor, selected, editing bool, width int, bold bool) string {
	col := fg(pal.Text)
	switch {
	case editing:
		col = fg(pal.Editing)
	case it.Content == "":
		col = fg(pal.Dim)
	case selected:
		col = fg(pal.Selected)
	}

	if editing {
		style := lipgloss.NewStyle().
			Width(width).
			Foreground(col).
			Background(ground)
		if bold {
			style = style.Bold(true)
		}
		return style.Render(a.log.editor.View())
	}

	text := it.Content
	if text == "" {
		text = "（无内容）"
	}

	line := paint(text, col, ground, bold) + a.tagTrail(it.Tags, col, ground)
	if gap := width - lipgloss.Width(line); gap > 0 {
		line += paint(strings.Repeat(" ", gap), col, ground, bold)
	}
	return cut(line, width)
}

// paint writes a stretch of the row in one colour, bold when the stop under the
// cursor asks for it.
func paint(text string, col, ground lipgloss.TerminalColor, bold bool) string {
	style := lipgloss.NewStyle().Foreground(col).Background(ground)
	if bold {
		style = style.Bold(true)
	}
	return style.Render(text)
}

func (a *App) renderTitle() string {
	left := titleStyle.Render("\uf073 ") + titleStyle.Render(a.date+" "+store.Weekday(a.date))

	right := ""
	if day := a.day(); day != nil && len(day.Items) > 0 {
		right = dimStyle.Render(fmt.Sprintf("%d 项 | %s",
			len(day.Items), store.FormatDuration(day.TotalDuration())))
	}

	return spread(a.width, left, right)
}

// The tag bar is the field, a label, and the two keys that work the dropdown.
// The field is sized from these two runs, so the hint at the end is never the
// part a long tag list pays for.
const (
	tagEditLabel = "\uf02c 标签编辑 | "
	tagEditHint  = " | Tab 补全，Enter 保存"
)

func (a *App) renderStatus() string {
	text := a.stopHints()

	if r := a.log.rename; r != nil {
		tail := a.renameTail()
		if r.note != "" {
			tail = dimStyle.Render(" | ") + warnStyle.Render(r.note)
		}
		text = tagRenameLabel + r.field().View() + tail
	} else if a.log.tagEditing {
		text = tagEditLabel + a.log.tagEditor.View() + tagEditHint
	} else if pending := a.pendingText(); pending != "" {
		text = "[" + pending + "] " + text
	} else if a.status != "" {
		text = a.status + " | " + text
	}

	return statusStyle.Width(a.width).Render(fit(text, a.width))
}

// stopHints says what the keys do where the cursor currently stands, which is
// the one thing a row's eight stops disagree about. Each one has to fit an
// 80-column terminal: a hint cut at the edge loses the key the reader was
// reaching for, so the four row keys live on the two stops that have room for
// them and every bar ends with the way out.
func (a *App) stopHints() string {
	l := &a.log

	if l.editing {
		return "\uf044 编辑 | Enter 或 Esc 完成"
	}

	// Inside the reminder block the row-level commands that write a whole row do
	// not apply, so the index and content stops name the key that leaves it instead.
	if l.planCursor >= 0 && (l.field == fIndex || l.field == fContent) {
		return "\uf044 计划项 j/k 换项 i 编辑 t 待办 y 复制 → 打开原日志 Tab 换列 q 退出"
	}

	name := stopNames[l.field]
	switch l.field {
	case fContent:
		return "\uf044 内容 j/k 换项 J/K 挪 i 编辑 o 新建 t 待办 T 全局 , 标签 / 搜索 c 日期 q 退出"
	case fIndex:
		return "\uf0cb 序号 j/k 换项 J/K 挪本项 Tab 换列 ? 帮助 Esc 回内容"
	case fTodo:
		return "\uf0ae 待办 ↑/↓ 切换状态 Tab 换列 Esc 回内容"
	case fScheduled:
		return "\uf073 计划 ↑/↓ 打开日期选择器 s 今天 x 清空 Tab 换列 Esc 回内容"
	case fDeadline:
		return "\uf073 截止 ↑/↓ 打开日期选择器 s 今天 x 清空 Tab 换列 Esc 回内容"
	}

	// The clock stops take one half of a reading at a time and can be filled from
	// the clock; the span stops own no reading at all, so a digit there lands on
	// the end time and s has nothing to fill.
	step, digits := "每次 5", "s 现在"
	if hourStop(l.field) {
		step = "每次 1"
	}
	if l.field == fDurHour || l.field == fDurMinute {
		digits = "写回结束时间"
	} else {
		digits += " x 清空"
	}

	return name + " | ↑ 加 ↓ 减 " + step + " 循环 | 数字 " + digits +
		" | Tab 换列 Esc 回内容"
}

func (a *App) pendingText() string {
	l := &a.log
	if l.editing {
		return ""
	}
	now := time.Now()

	if prefix := l.machine.Prefix(now); prefix != "" {
		return prefix
	}
	return l.machine.Count(now)
}

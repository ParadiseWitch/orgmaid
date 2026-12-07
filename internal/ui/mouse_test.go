package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"orgmaid/internal/store"
)

// press is one mouse event in a test script. Only the press is ever reported to
// orgmaid by a wheel or a click, so that is what the tests send.
func press(b tea.MouseButton, x, y int) tea.MouseMsg {
	return tea.MouseMsg{Action: tea.MouseActionPress, Button: b, X: x, Y: y}
}

// tap presses the left button on one cell of the frame and returns the command it
// asked for — opening the editor focuses the text field, which is a command.
func tap(t *testing.T, a *App, x, y int) tea.Cmd {
	t.Helper()

	_, cmd := a.Update(press(tea.MouseButtonLeft, x, y))
	return cmd
}

// roll turns the wheel one notch: down for a positive delta, up for a negative one.
func roll(t *testing.T, a *App, delta int) {
	t.Helper()

	button := tea.MouseButtonWheelUp
	if delta > 0 {
		button = tea.MouseButtonWheelDown
	}
	if _, cmd := a.Update(press(button, xContent, frameTop)); cmd != nil {
		t.Fatalf("turning the wheel scheduled a command")
	}
}

// frameLineOf is the frame line a row is drawn on, found by the text it carries.
// Reading it back off the frame is what keeps the click map honest about the
// layout instead of agreeing with a second copy of the same arithmetic.
func frameLineOf(t *testing.T, a *App, content string) int {
	t.Helper()

	for i, line := range strings.Split(a.View(), "\n") {
		if strings.Contains(line, content) {
			return i
		}
	}
	t.Fatalf("the frame never draws %q", content)
	return 0
}

func TestClickLandsOnTheRowDrawnAtThatLine(t *testing.T) {
	a := startJournal(t, "2026-09-10", plannedDay()...)
	a.refreshPlan()
	if got := a.planVisible(); got != 1 {
		t.Fatalf("reminder block shows %d rows, want the one row planned for today", got)
	}

	// The block is drawn above the day's own rows, so its line is not the row's
	// index plus two and has to be read off the frame.
	line := frameLineOf(t, a, "拆解排序逻辑")
	tap(t, a, xContent, line)
	if !a.inBand() || a.log.planCursor != 0 {
		t.Errorf("clicking the reminder line %d left the cursor at plan=%d row=%d",
			line, a.log.planCursor, a.log.cursor)
	}
	if a.log.field != fContent {
		t.Errorf("clicking the text of a reminder row selected %s", stopNames[a.log.field])
	}

	line = frameLineOf(t, a, "今天的记录")
	tap(t, a, xContent, line)
	if a.inBand() || a.log.cursor != 0 {
		t.Errorf("clicking the day's own line %d left the cursor at plan=%d row=%d",
			line, a.log.planCursor, a.log.cursor)
	}
}

func TestClickPicksTheColumnUnderThePointer(t *testing.T) {
	a := startLog(t, rowOf("写字", "09:00", "10:30"))

	for _, c := range []struct {
		x    int
		want int
	}{
		{0, fIndex}, {4, fIndex},
		{5, fTodo}, {7, fTodo},
		{8, fStartHour}, {11, fStartHour},
		{12, fStartMinute}, {15, fStartMinute},
		{16, fEndHour}, {19, fEndHour},
		{20, fEndMinute}, {23, fEndMinute},
		{24, fDurHour}, {27, fDurHour},
		{28, fDurMinute}, {31, fDurMinute},
		{32, fContent}, {32 + a.contentWidth() - 1, fContent},
	} {
		tap(t, a, c.x, frameTop)
		if a.log.field != c.want {
			t.Errorf("x %d picked %s, want %s", c.x, stopNames[a.log.field], stopNames[c.want])
		}
	}

	// The planning dates hang off the end of the column that stretches, so they
	// move with the width of the terminal rather than sitting at a fixed cell.
	after := xContent + a.contentWidth()
	for _, c := range []struct {
		x    int
		want int
	}{
		{after, fScheduled},
		{after + colSched, fDeadline},
		{after + colSched + colDead, fDeadline},
	} {
		tap(t, a, c.x, frameTop)
		if a.log.field != c.want {
			t.Errorf("x %d picked %s, want %s", c.x, stopNames[a.log.field], stopNames[c.want])
		}
	}
}

// TestColumnBoundariesMatchTheDrawnRow checks the cells a click is read against
// the cells the frame actually painted, so the boundaries are not the layout
// arithmetic quoted back at itself.
func TestColumnBoundariesMatchTheDrawnRow(t *testing.T) {
	item := planRow("写字", "TODO", "2026-09-12", "")
	item.Start = tsAt("2026-09-10", 9, 0)
	item.End = tsAt("2026-09-10", 10, 30)
	a := startJournal(t, "2026-09-10", store.Day{Date: "2026-09-10", Items: []store.Item{item}})

	// The planning columns follow the one that stretches, so their cells move with
	// the width of the terminal.
	for _, width := range []int{60, 100} {
		a.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		line := ansi.Strip(strings.Split(a.View(), "\n")[frameLineOf(t, a, "写字")])
		sched := xContent + a.contentWidth()
		for _, c := range []struct {
			from, to int
			want     string
		}{
			{xTodo, xStart, " T "},
			{xStart, xEnd, "09:00"},
			{xEnd, xDur, "10:30"},
			{xDur, xContent, "01h30m"},
			{xContent, xContent + 4, "写字"},
			{sched, sched + colSched, " S "},
			{sched + colSched, sched + colSched + colDead, "   "},
		} {
			if got := cellRange(line, c.from, c.to); !strings.Contains(got, c.want) {
				t.Errorf("at %d columns, cells %d..%d read %q, want them to hold %q",
					width, c.from, c.to, got, c.want)
			}
		}
	}
}

// cellRange is the plain text of a drawn line between two cells.
func cellRange(line string, from, to int) string {
	return ansi.TruncateLeft(ansi.Truncate(line, to, ""), from, "")
}

func TestClickOnTheReminderDateOpensItsDay(t *testing.T) {
	a := startJournal(t, "2026-09-10", plannedDay()...)

	line := frameLineOf(t, a, "拆解排序逻辑")
	trail := xContent + a.contentWidth() - planDateTagWidth + colSched + colDead + 1
	tap(t, a, trail, line)

	if a.page != pageLog || a.date != "2026-09-08" {
		t.Fatalf("clicking the date at the end of a reminder row left page %d on %s", a.page, a.date)
	}
	if a.log.cursor != 1 {
		t.Errorf("opened the day with the cursor on row %d, want the reminder itself on 1", a.log.cursor)
	}
}

func TestDoubleClickOnContentEditsThatRow(t *testing.T) {
	a := startLog(t, rowOf("第一项", "", ""), rowOf("第二项", "", ""))

	tap(t, a, xContent+2, frameTop+1)
	if a.log.cursor != 1 || a.log.editing {
		t.Fatalf("first click left row %d editing=%v", a.log.cursor, a.log.editing)
	}

	tap(t, a, xContent+2, frameTop+1)
	if !a.log.editing {
		t.Fatal("a second click on the text of the chosen row did not open the editor")
	}
	if got := a.log.editor.Value(); got != "第二项" {
		t.Errorf("the editor holds %q, want the clicked row's text", got)
	}

	send(t, a, typed("补一句")...)
	if cmd := send(t, a, kt(tea.KeyEnter)); cmd != nil {
		t.Error("committing the edit scheduled a command")
	}
	wantRows(t, a, `"第一项" start=unset end=unset dur=--`, `"第二项补一句" start=unset end=unset dur=--`)
	wantFile(t, a)
}

func TestClickInsideTheEditorAimsTheCursor(t *testing.T) {
	a := startLog(t, rowOf("甲乙丙丁", "", ""))
	send(t, a, ch('i'))
	if !a.log.editing {
		t.Fatal("i did not open the editor")
	}

	// Two cells per ideograph, so the fifth cell of the text is between 乙 and 丙.
	tap(t, a, xContent+4, frameTop)
	if !a.log.editing {
		t.Fatal("aiming the cursor closed the editor")
	}
	if got := a.log.editor.Position(); got != 2 {
		t.Errorf("the cursor sits at %d, want 2 runes in", got)
	}

	// A click off the text submits the line rather than moving the cursor.
	tap(t, a, xContent+4, 0)
	if a.log.editing {
		t.Error("a click outside the list left the editor open")
	}
	if got := a.items()[0].Content; got != "甲乙丙丁" {
		t.Errorf("committing on that click wrote %q", got)
	}
	wantFile(t, a)
}

// A line too long for the field keeps its own scroll offset inside the text input,
// so a click on it neither aims the cursor nor throws the edit away.
func TestClickOnAScrolledEditorLineKeepsTheEdit(t *testing.T) {
	long := strings.Repeat("甲", 60)
	a := startLog(t, rowOf(long, "", ""))
	send(t, a, ch('a'))
	if !a.log.editing {
		t.Fatal("a did not open the editor")
	}

	tap(t, a, xContent+4, frameTop)
	if !a.log.editing {
		t.Error("a click on a line too long for the field closed the editor")
	}
	if got := a.items()[0].Content; got != long {
		t.Errorf("that click rewrote the row as %q", got)
	}
}

func TestWheelWalksIntoTheReminderBlock(t *testing.T) {
	a := startJournal(t, "2026-09-10", plannedDay()...)

	roll(t, a, -1)
	if !a.inBand() || a.log.planCursor != 0 {
		t.Errorf("one notch up left the cursor at plan=%d row=%d", a.log.planCursor, a.log.cursor)
	}
	roll(t, a, -1)
	if !a.inBand() || a.log.planCursor != 0 {
		t.Errorf("the wheel walked past the top of the block to plan=%d", a.log.planCursor)
	}
	roll(t, a, 1)
	if a.inBand() || a.log.cursor != 0 {
		t.Errorf("one notch back down left the cursor at plan=%d row=%d", a.log.planCursor, a.log.cursor)
	}
}

func TestWheelScrollsTheHelpPage(t *testing.T) {
	a := startLog(t, rowOf("写字", "", ""))
	send(t, a, ch('?'))
	if a.page != pageHelp {
		t.Fatalf("? opened page %d", a.page)
	}

	roll(t, a, 1)
	if a.helpOffset != 1 {
		t.Errorf("one notch down moved the page to %d, want 1", a.helpOffset)
	}
	roll(t, a, -1)
	if a.helpOffset != 0 {
		t.Errorf("one notch back left the page at %d, want 0", a.helpOffset)
	}

	// The help page lists nothing the cursor can hold, so a click leaves it alone.
	tap(t, a, 3, frameTop)
	if a.helpOffset != 0 {
		t.Errorf("a click moved the help page to %d", a.helpOffset)
	}
}

func TestClickAndWheelOnTheTodoPage(t *testing.T) {
	a := startJournal(t, "2026-09-10",
		store.Day{Date: "2026-09-10", Items: []store.Item{planRow("今天的待办", "TODO", "", "")}},
		store.Day{Date: "2026-09-08", Items: []store.Item{planRow("那天的待办", "ING", "2026-09-01", "")}},
		store.Day{Date: "2026-09-06", Items: []store.Item{planRow("更早的待办", "TODO", "", "")}},
	)
	send(t, a, ch('T'))
	if a.page != pageTodos {
		t.Fatalf("T opened page %d", a.page)
	}

	roll(t, a, 1)
	if a.todos.cursor != a.todos.offset+1 {
		t.Errorf("one notch down left the cursor on entry %d", a.todos.cursor)
	}

	// A click picks the entry drawn on its line.
	tap(t, a, 20, frameTop+2)
	if a.todos.cursor != a.todos.offset+2 {
		t.Errorf("a click picked entry %d, want the one drawn two lines down", a.todos.cursor)
	}

	// A second click on it jumps to the day the item was logged on, as Enter does.
	entry := a.todos.entries[a.todos.cursor]
	tap(t, a, 20, frameTop+2)
	if a.page != pageLog || a.date != entry.date {
		t.Fatalf("a double click left page %d on %s, want the log page on %s", a.page, a.date, entry.date)
	}
	if a.log.cursor != entry.index {
		t.Errorf("jumped to %s with the cursor on row %d, want %d", entry.date, a.log.cursor, entry.index)
	}
}

func TestWheelWalksTheCalendar(t *testing.T) {
	a := startJournal(t, "2026-09-10", store.Day{Date: "2026-09-10", Items: []store.Item{{Content: "今天的记录"}}})
	send(t, a, ch('c'))
	if !a.dates.calMode {
		t.Fatal("c does not open the date page in calendar mode")
	}

	before := a.dates.picker.SelectedDate()
	roll(t, a, 1)
	if got := a.dates.picker.SelectedDate(); got == before {
		t.Errorf("one notch down left the calendar on %s", got)
	}

	// A click has no cell to land on inside the grid, so the page stays put.
	tap(t, a, 20, frameTop+2)
	if a.page != pageDates {
		t.Errorf("a click over the calendar left the app on page %d", a.page)
	}
}

func TestDoubleClickOnADateOpensIt(t *testing.T) {
	a := startJournal(t, "2026-09-10",
		store.Day{Date: "2026-09-10", Items: []store.Item{{Content: "今天的记录"}}},
		store.Day{Date: "2026-09-08", Items: []store.Item{{Content: "那天的记录"}}},
		store.Day{Date: "2026-09-06", Items: []store.Item{{Content: "更早的记录"}}},
	)
	send(t, a, ch('c'), kt(tea.KeyTab))
	if a.dates.calMode {
		t.Fatal("Tab did not switch the date page to its list")
	}

	from := a.dates.cursor
	roll(t, a, 1)
	if a.dates.cursor != from+1 {
		t.Errorf("one notch down moved the cursor from %d to %d", from, a.dates.cursor)
	}

	tap(t, a, 20, frameTop)
	if a.dates.cursor != a.dates.offset {
		t.Errorf("a click picked date %d, want the one drawn on the top line", a.dates.cursor)
	}

	want := a.dates.dates[a.dates.matches[a.dates.offset+2]]
	tap(t, a, 20, frameTop+2)
	tap(t, a, 20, frameTop+2)
	if a.page != pageLog || a.date != want {
		t.Errorf("a double click left page %d on %s, want the log page on %s", a.page, a.date, want)
	}
}

func TestMouseReleasesAndDragsAreIgnored(t *testing.T) {
	a := startLog(t, rowOf("第一项", "", ""), rowOf("第二项", "", ""))

	a.Update(tea.MouseMsg{Action: tea.MouseActionRelease, X: xContent, Y: frameTop + 1})
	a.Update(tea.MouseMsg{Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft, X: xContent, Y: frameTop + 1})
	a.Update(press(tea.MouseButtonRight, xContent, frameTop+1))
	a.Update(press(tea.MouseButtonMiddle, xContent, frameTop+1))

	if a.log.cursor != 0 || a.log.field != fIndex || a.log.editing {
		t.Errorf("a release, a drag or another button moved the cursor: row=%d stop=%s editing=%v",
			a.log.cursor, stopNames[a.log.field], a.log.editing)
	}
}

package ui

import (
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"orgmaid/internal/config"
	"orgmaid/internal/store"
)

// startJournal builds a sized app over whole days, since the todo list and the
// log page's reminder block both read across the journal rather than one day.
func startJournal(t *testing.T, date string, days ...store.Day) *App {
	t.Helper()

	st := &store.Store{Path: filepath.Join(t.TempDir(), "orgmaid.org")}
	st.Journal = store.Journal{Days: days}

	a := New(st, date, config.Default(), "")
	if _, cmd := a.Update(tea.WindowSizeMsg{Width: 100, Height: 24}); cmd != nil {
		t.Fatal("resizing the terminal scheduled a command")
	}
	return a
}

// planRow makes a row that lives on a date: a status and a planning window.
func planRow(content, todo, from, to string) store.Item {
	item := store.Item{Content: content, Todo: todo}
	if from != "" {
		ts, _ := store.TimestampFromDateOnly(from)
		item.Scheduled = &ts
	}
	if to != "" {
		ts, _ := store.TimestampFromDateOnly(to)
		item.Deadline = &ts
	}
	return item
}

func planList(entries []todoEntry) string {
	parts := make([]string, len(entries))
	for i, e := range entries {
		parts[i] = e.item.Content
	}
	return strings.Join(parts, ",")
}

func TestTodoListKeepsFileOrderWhenTimesAreMissing(t *testing.T) {
	a := startJournal(t, "2026-09-09", store.Day{Date: "2026-09-09", Items: []store.Item{
		planRow("做完的", "DONE", "", "2026-09-01"),
		planRow("进行中", "ING", "", "2026-09-02"),
		planRow("晚截止的待办", "TODO", "", "2026-09-30"),
		planRow("没标状态只排了日期", "", "2026-09-10", ""),
		planRow("急待办", "TODO", "", "2026-09-10"),
	}})

	got := planList(a.collectTodos())
	want := "做完的,进行中,晚截止的待办,没标状态只排了日期,急待办"
	if got != want {
		t.Errorf("list order = %s, want %s", got, want)
	}
}

func TestTodoListSortsClocksNewestFirst(t *testing.T) {
	// Newer clocks lead; rows without clocks follow timed rows.
	a := startJournal(t, "2026-09-09", store.Day{Date: "2026-09-09", Items: []store.Item{
		planRow("下午的", "TODO", "2026-09-09", "2026-09-12"),
		planRow("上午的", "TODO", "2026-09-09", "2026-09-12"),
		planRow("没有时间的", "TODO", "2026-09-09", "2026-09-12"),
	}})
	day := a.store.Day("2026-09-09")
	day.Items[0].Start = tsAt("2026-09-09", 14, 0)
	day.Items[1].Start = tsAt("2026-09-09", 9, 0)

	got := planList(a.collectTodos())
	want := "下午的,上午的,没有时间的"
	if got != want {
		t.Errorf("list order = %s, want %s", got, want)
	}
}

func tsAt(date string, h, m int) *store.Timestamp {
	ts, _ := store.TimestampFromDateTime(date, h, m)
	return &ts
}

func TestTodoFilterCyclesByKeyboard(t *testing.T) {
	a := startJournal(t, "2026-09-09", store.Day{Date: "2026-09-09", Items: []store.Item{
		planRow("待办一件", "TODO", "", ""),
		planRow("进行一件", "ING", "", ""),
		planRow("做完一件", "DONE", "", ""),
	}})
	send(t, a, ch('T'))

	if got := len(a.todos.entries); got != 3 {
		t.Fatalf("unfiltered list holds %d rows, want 3", got)
	}

	// One lap of f visits every status and comes back to the whole list.
	for _, want := range []struct {
		filter, label, rows string
	}{
		{"TODO", "待办", "待办一件"},
		{"ING", "进行中", "进行一件"},
		{"DONE", "已完成", "做完一件"},
		{"", "", "待办一件,进行一件,做完一件"},
	} {
		send(t, a, ch('f'))
		if a.todos.filter != want.filter {
			t.Fatalf("f reached %q, want %q", a.todos.filter, want.filter)
		}
		if got := planList(a.todos.entries); got != want.rows {
			t.Errorf("filter %q lists %s, want %s", want.filter, got, want.rows)
		}
		if want.label != "" && !strings.Contains(a.todoCount(), want.label) {
			t.Errorf("title %q does not say the list is narrowed to %s", a.todoCount(), want.label)
		}
	}

	// F walks back out of the status the user overshot into.
	send(t, a, ch('f')) // TODO
	send(t, a, ch('f')) // ING
	send(t, a, ch('F'))
	if a.todos.filter != "TODO" {
		t.Errorf("F reached %q, want TODO", a.todos.filter)
	}
}

func TestTodoStatusKeyWalksThroughIng(t *testing.T) {
	// A planned row stays on the list all the way round the ladder.
	a := startJournal(t, "2026-09-09", store.Day{Date: "2026-09-09", Items: []store.Item{
		planRow("写周报", "TODO", "2026-09-09", ""),
	}})
	send(t, a, ch('T'))
	item := a.todos.entries[0].item

	for _, want := range []string{"ING", "DONE", "", "TODO"} {
		send(t, a, ch('t'))
		if item.Todo != want {
			t.Fatalf("t reached %q, want %q", item.Todo, want)
		}
		if len(a.todos.entries) != 1 {
			t.Fatalf("the planned row left the list at status %q", want)
		}
	}

	// An unplanned row has nothing left to list once the keyword is cleared.
	bare := startJournal(t, "2026-09-09", store.Day{Date: "2026-09-09", Items: []store.Item{
		planRow("只是今天的事", "TODO", "", ""),
	}})
	send(t, bare, ch('T'))
	send(t, bare, ch('t'), ch('t'), ch('t'))
	if got := planList(bare.todos.entries); got != "" {
		t.Errorf("cleared row still listed as %q, want it gone", got)
	}
	if !strings.Contains(bare.viewTodos(), "没有待办事项") {
		t.Errorf("empty filtered list does not explain itself:\n%s", bare.viewTodos())
	}
}

func TestLogPageShowsWorkPlannedForTheDay(t *testing.T) {
	a := startJournal(t, "2026-09-10",
		store.Day{Date: "2026-09-08", Items: []store.Item{
			planRow("窗口内的待办", "TODO", "2026-09-08", "2026-09-12"),
			planRow("窗口外的待办", "TODO", "2026-09-08", "2026-09-09"),
			planRow("只有开始日的待办", "ING", "2026-09-09", ""),
			planRow("只有截止日的待办", "TODO", "", "2026-09-10"),
			planRow("没有排期的待办", "TODO", "", ""),
			planRow("做完的不该提醒", "DONE", "2026-09-08", "2026-09-12"),
		}},
		store.Day{Date: "2026-09-10", Items: []store.Item{
			rowOf("今天的记录", "09:00", "10:00"),
			planRow("今天自己的行", "TODO", "2026-09-08", "2026-09-12"),
		}},
	)

	// Nearer deadline first, then the open-ended ones in status order; the day's
	// own rows are left to the list below the reminder block.
	got := planList(a.openTodosOn("2026-09-10"))
	want := "只有截止日的待办,窗口内的待办,没有排期的待办,只有开始日的待办"
	if got != want {
		t.Errorf("reminders = %s, want %s", got, want)
	}

	frame := a.viewLog()
	for _, line := range []string{"今日待办", "窗口内的待办", "今天的记录", "今天自己的行"} {
		if !strings.Contains(frame, line) {
			t.Errorf("log page frame is missing %q:\n%s", line, frame)
		}
	}
	for _, line := range []string{"窗口外的待办", "做完的不该提醒"} {
		if strings.Contains(frame, line) {
			t.Errorf("log page shows %q, which is not today's work", line)
		}
	}
}

// plannedDay is the two days a reminder edit needs: a TODO planned on an earlier
// date, which the viewed date shows above its own rows.
func plannedDay() []store.Day {
	planned := planRow("拆解排序逻辑", "TODO", "2026-09-08", "2026-09-12")
	planned.Start = tsAt("2026-09-08", 9, 0)
	planned.End = tsAt("2026-09-08", 10, 0)

	return []store.Day{
		{Date: "2026-09-08", Items: []store.Item{
			{Content: "那天的记录", Start: tsAt("2026-09-08", 9, 0), End: tsAt("2026-09-08", 10, 0)},
			planned,
		}},
		{Date: "2026-09-10", Items: []store.Item{
			{Content: "今天的记录", Start: tsAt("2026-09-10", 9, 0), End: tsAt("2026-09-10", 10, 0)},
		}},
	}
}

// planRowOn reads the reminder's own row back out of the earlier day.
func planRowOn(a *App) store.Item {
	return a.store.Day("2026-09-08").Items[1]
}

func TestReminderRowIsEditableLikeADayRow(t *testing.T) {
	a := startJournal(t, "2026-09-10", plannedDay()...)

	if a.inBand() {
		t.Fatal("the cursor starts inside the reminder block")
	}

	// Up from the day's first row steps into the block above it.
	send(t, a, kt(tea.KeyUp))
	if !a.inBand() {
		t.Fatalf("k from the first row did not reach the block:\n%s", a.viewLog())
	}

	// The status key writes the row where it was logged, not the day being viewed.
	send(t, a, ch('t'))
	if got := planRowOn(a).Todo; got != "ING" {
		t.Errorf("the reminder reads %q after t, want ING", got)
	}
	if got := a.store.Day("2026-09-10").Items[0].Todo; got != "" {
		t.Errorf("the viewed day's own row became %q, want it untouched", got)
	}

	// Down walks back out, onto the row the cursor came from.
	send(t, a, kt(tea.KeyDown))
	if a.inBand() {
		t.Error("j from the block stayed inside it")
	}
	if a.log.cursor != 0 {
		t.Errorf("j landed on row %d, want the day's first row", a.log.cursor)
	}

	wantFile(t, a)
}

func TestReminderRowEditsContentAndClockInItsOwnDay(t *testing.T) {
	a := startJournal(t, "2026-09-10", plannedDay()...)
	send(t, a, kt(tea.KeyUp))

	// Content: i inserts at the head of the row and Enter commits.
	send(t, a, ch('i'))
	if !a.log.editing {
		t.Fatal("i did not open the content editor on the reminder")
	}
	for _, r := range "已核对 " {
		send(t, a, ch(r))
	}
	send(t, a, kt(tea.KeyEnter))
	if got := planRowOn(a).Content; got != "已核对 拆解排序逻辑" {
		t.Errorf("content = %q, want the typed prefix in front of it", got)
	}

	// Clock: the start hour is retyped, and the reading keeps the day it belongs
	// to rather than the one being viewed.
	send(t, a, kt(tea.KeyUp))
	park(t, a, fStartHour)
	send(t, a, typed("14")...)
	it := planRowOn(a)
	if it.Start.Hour != 14 || it.Start.Minute != 0 {
		t.Errorf("start = %02d:%02d, want 14:00", it.Start.Hour, it.Start.Minute)
	}
	if got := it.Start.DateString(); got != "2026-09-08" {
		t.Errorf("start date = %s, want the reminder kept on its own day", got)
	}

	// Planning dates take the date being viewed: S and D mean "plan it for today".
	send(t, a, ch('D'))
	if got := planRowOn(a).Deadline.DateString(); got != "2026-09-10" {
		t.Errorf("deadline = %s after D, want the day being viewed", got)
	}

	wantFile(t, a)
}

func TestReminderRowRefusesTheCommandsThatNeedADayOfItsOwn(t *testing.T) {
	a := startJournal(t, "2026-09-10", plannedDay()...)

	// dd would delete another day's record while the reader is on today's.
	send(t, a, kt(tea.KeyUp))
	send(t, a, typed("dd")...)
	if n := len(a.store.Day("2026-09-08").Items); n != 2 {
		t.Errorf("dd left %d rows on the planned day, want both", n)
	}
	if !strings.Contains(a.status, "2026-09-08") {
		t.Errorf("status %q does not say which day the row belongs to", a.status)
	}

	// o and J/K write into the viewed day, so they are refused too rather than
	// silently landing somewhere else.
	send(t, a, ch('o'))
	if n := len(a.store.Day("2026-09-10").Items); n != 1 {
		t.Errorf("o put a row into the viewed day, which has no reminder of its own")
	}
	if !a.inBand() {
		t.Error("o moved the cursor out of the block")
	}
	send(t, a, ch('J'))
	if n := len(a.store.Day("2026-09-10").Items); n != 1 {
		t.Errorf("J changed the viewed day to %d rows, want 1", n)
	}

	// The way to edit the row in place is to open the day it was logged on.
	send(t, a, kt(tea.KeyRight))
	if a.date != "2026-09-08" {
		t.Errorf("right arrow shows %s, want the reminder's own day", a.date)
	}
	if a.inBand() || a.log.cursor != 1 {
		t.Errorf("right arrow left the cursor at row %d inside=%v, want row 1 of that day",
			a.log.cursor, a.inBand())
	}
}

func TestReminderCursorClampsWhenTheRowLeavesTheBlock(t *testing.T) {
	a := startJournal(t, "2026-09-10", plannedDay()...)
	send(t, a, kt(tea.KeyUp))

	// TODO → ING keeps the row open, so the cursor stays where it stands.
	send(t, a, ch('t'))
	if !a.inBand() || a.log.planCursor != 0 {
		t.Fatalf("an in-progress reminder left the block: inside=%v row=%d", a.inBand(), a.log.planCursor)
	}
	if got := planRowOn(a).Todo; got != "ING" {
		t.Fatalf("the reminder reads %q after t, want ING", got)
	}

	// ING → DONE takes the row out of the block. The cursor follows it out rather
	// than sitting on a row that is no longer drawn.
	send(t, a, ch('t'))
	_ = a.viewLog()
	if a.inBand() {
		t.Errorf("a finished reminder is still under the cursor at block row %d", a.log.planCursor)
	}
	if got := planRowOn(a).Todo; got != "DONE" {
		t.Errorf("the second t reached %q, want DONE", got)
	}

	// The next t belongs to the day's own row again, which is where the cursor is.
	send(t, a, ch('t'))
	if got := a.store.Day("2026-09-10").Items[0].Todo; got != "TODO" {
		t.Errorf("the viewed day's row reads %q, want the key to have marked it", got)
	}
	if got := planRowOn(a).Todo; got != "DONE" {
		t.Errorf("the finished reminder was marked %q from outside the block", got)
	}
}

func TestReminderRowsShareTheDayRowLayout(t *testing.T) {
	a := startJournal(t, "2026-09-10", plannedDay()...)

	frame := a.viewLog()
	if !strings.Contains(frame, "今日待办") {
		t.Fatalf("frame has no reminder block:\n%s", frame)
	}
	// A reminder row is drawn with the day's columns, so the stop the cursor
	// stands on lands where the reader expects, and carries its own date.
	if !strings.Contains(frame, "2026-09-08") {
		t.Errorf("the reminder does not say which day it came from:\n%s", frame)
	}

	// With the cursor on the block, the status line says so and names the key
	// that gets out of it.
	send(t, a, kt(tea.KeyUp))
	if !strings.Contains(a.renderStatus(), "计划") {
		t.Errorf("status line %q does not say the row is a reminder", a.renderStatus())
	}
}

func TestLogPageReminderBlockStopsShort(t *testing.T) {
	var items []store.Item
	for i := 0; i < maxPlanRows+2; i++ {
		items = append(items, planRow(string(rune('甲'+i))+"号待办", "TODO", "", ""))
	}
	a := startJournal(t, "2026-09-10", store.Day{Date: "2026-09-08", Items: items})

	frame := a.viewLog()
	if !strings.Contains(frame, "另有 2 项") {
		t.Errorf("frame does not count the hidden rows:\n%s", frame)
	}
	if strings.Contains(frame, "庚号待办") {
		t.Errorf("frame lists past the %d rows the block may take", maxPlanRows)
	}

	// The cursor only walks the rows the block shows, so it cannot be moved onto
	// a hidden one; stepping off the bottom returns to the day's own rows.
	send(t, a, kt(tea.KeyUp))
	if got := a.log.planCursor; got != maxPlanRows-1 {
		t.Errorf("k reached block row %d, want the last shown row %d", got, maxPlanRows-1)
	}
	send(t, a, kt(tea.KeyDown))
	if a.inBand() {
		t.Errorf("j from the last shown row stayed at block row %d", a.log.planCursor)
	}
}

func TestTodoListSortsDatesNewestFirstAcrossStatusesAndFilters(t *testing.T) {
	a := startJournal(t, "2026-09-10",
		store.Day{Date: "2026-09-08", Items: []store.Item{planRow("旧待办", "TODO", "", "2026-09-01")}},
		store.Day{Date: "2026-09-09", Items: []store.Item{planRow("新待办", "TODO", "", "2026-09-30")}},
		store.Day{Date: "2026-09-10", Items: []store.Item{planRow("最新已完成", "DONE", "", "")}},
	)
	if got := planList(a.collectTodos()); got != "最新已完成,新待办,旧待办" {
		t.Fatalf("order = %s", got)
	}
	a.todos.filter = "TODO"
	if got := planList(a.collectTodos()); got != "新待办,旧待办" {
		t.Fatalf("filtered order = %s", got)
	}
}

func TestTodoRowRendersMarkerChips(t *testing.T) {
	useTrueColor(t)
	a := startJournal(t, "2026-09-09", store.Day{Date: "2026-09-09", Items: []store.Item{
		{Content: "事项", Todo: "TODO", Tags: []string{"bug", "#项目X"}},
	}})
	row := a.todoRow(a.collectTodos()[0], true)
	if !strings.Contains(row, chipCapLeft) || !strings.Contains(chipAttrs(t, row, "#项目X"), bgSeq(t, a.markerInk("#项目X"))) {
		t.Fatalf("todo marker has no chip: %q", row)
	}
}

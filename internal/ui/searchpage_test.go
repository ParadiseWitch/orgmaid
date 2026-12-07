package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"orgmaid/internal/store"
)

// searchLog builds a journal three days deep, so a search has somewhere to look
// beyond the day on screen.
func searchLog(t *testing.T) *App {
	t.Helper()

	a := startLog(t, taggedRow("重构数据层", "dev"), taggedRow("写周报", "work"))

	older := a.store.Journal.EnsureDay("2026-09-01")
	a.store.Journal.Days[older].Items = []store.Item{
		{Content: "重构数据层第二版", Tags: []string{"dev"}, Todo: "TODO"},
		{Content: "买了咖啡", Tags: []string{"life"}},
	}
	middle := a.store.Journal.EnsureDay("2026-09-05")
	a.store.Journal.Days[middle].Items = []store.Item{
		{Content: "重构登录页", Todo: "DONE"},
	}
	return a
}

func searchHits(a *App) []string {
	out := make([]string, len(a.search.hits))
	for i, hit := range a.search.hits {
		out[i] = fmt.Sprintf("%s#%d", hit.date, hit.index)
	}
	return out
}

// typeSearch opens the page and types a query, the way a reader does.
func typeSearch(t *testing.T, a *App, query string) {
	t.Helper()
	send(t, a, ch('/'))
	if a.page != pageSearch {
		t.Fatalf("the search page did not open, page = %v", a.page)
	}
	if query != "" {
		send(t, a, typed(query)...)
	}
}

// TestSearchFindsContentAcrossEveryDay is the request: one query over the whole
// journal, not just the day on screen.
func TestSearchFindsContentAcrossEveryDay(t *testing.T) {
	a := searchLog(t)
	typeSearch(t, a, "重构")

	if got := searchHits(a); strings.Join(got, "|") != "2026-09-09#0|2026-09-05#0|2026-09-01#0" {
		t.Errorf("hits = %v, want every 重构 row, newest first", got)
	}
	if !strings.Contains(ansi.Strip(a.viewSearch()), "3 条") {
		t.Errorf("the title does not count the hits:\n%s", ansi.Strip(a.viewSearch()))
	}
}

// TestSearchMatchesTags: a tag is a thing people search by, not just the text.
func TestSearchMatchesTags(t *testing.T) {
	a := searchLog(t)
	typeSearch(t, a, "dev")

	if got := searchHits(a); strings.Join(got, "|") != "2026-09-09#0|2026-09-01#0" {
		t.Errorf("hits = %v, want the two rows tagged dev", got)
	}
}

// TestSearchIgnoresCase: the journal is prose, so case should not matter.
func TestSearchIgnoresCase(t *testing.T) {
	a := searchLog(t)
	day := a.store.Journal.EnsureDay("2026-09-03")
	a.store.Journal.Days[day].Items = []store.Item{{Content: "Fix Login Bug"}}

	typeSearch(t, a, "login")
	if len(a.search.hits) != 1 {
		t.Errorf("hits = %v, want the row written Login", searchHits(a))
	}
}

// TestEnterOpensTheDayTheHitWasLoggedOn: a hit is a door into the day, with the
// cursor on the row rather than at the top of that day.
func TestEnterOpensTheDayTheHitWasLoggedOn(t *testing.T) {
	a := searchLog(t)
	typeSearch(t, a, "咖啡")

	send(t, a, kt(tea.KeyEnter))

	if a.page != pageLog {
		t.Fatalf("page = %v, want the log page", a.page)
	}
	if a.date != "2026-09-01" {
		t.Errorf("date = %s, want the day the hit was logged on", a.date)
	}
	if got := a.items()[a.log.cursor].Content; got != "买了咖啡" {
		t.Errorf("cursor stands on %q, want the hit", got)
	}
}

// TestTheArrowKeysWalkTheHits: ↓ moves down, ↑ moves back, and the window follows
// when the list is longer than the screen.
func TestTheArrowKeysWalkTheHits(t *testing.T) {
	a := searchLog(t)
	// Enough rows to run past the window, so the list has to scroll.
	for i := 1; i <= 3*a.searchListHeight(); i++ {
		day := a.store.Journal.EnsureDay(fmt.Sprintf("2026-08-%02d", 1+i%27))
		a.store.Journal.Days[day].Items = append(a.store.Journal.Days[day].Items,
			store.Item{Content: "重构"})
	}
	typeSearch(t, a, "重构")

	send(t, a, kt(tea.KeyDown))
	if a.search.cursor != 1 {
		t.Fatalf("cursor = %d, want the second hit", a.search.cursor)
	}
	send(t, a, kt(tea.KeyUp))
	if a.search.cursor != 0 {
		t.Errorf("cursor = %d, want the first hit again", a.search.cursor)
	}

	// A hit off the bottom of the window scrolls the window after it.
	send(t, a, presses(tea.KeyDown, a.searchListHeight()+2)...)

	if a.search.offset == 0 {
		t.Error("the window did not follow the cursor past the bottom")
	}
	if a.search.cursor != a.search.offset+a.searchListHeight()-1 {
		t.Errorf("cursor %d is not the last visible row (offset %d)", a.search.cursor, a.search.offset)
	}
}

// TestEscLeavesTheSearch: the page is a detour, and Esc is the way back.
func TestEscLeavesTheSearch(t *testing.T) {
	a := searchLog(t)
	typeSearch(t, a, "重构")

	send(t, a, kt(tea.KeyEsc))
	if a.page != pageLog {
		t.Errorf("page = %v, want the log page", a.page)
	}
}

// TestAnEmptyQueryAsksForOne: the page opens on a hint rather than on every row
// in the file.
func TestAnEmptyQueryAsksForOne(t *testing.T) {
	a := searchLog(t)
	typeSearch(t, a, "")

	if len(a.search.hits) != 0 {
		t.Errorf("hits = %v, want none before a query", searchHits(a))
	}
	frame := ansi.Strip(a.viewSearch())
	if !strings.Contains(frame, "输入关键字") {
		t.Errorf("the empty page does not ask for a query:\n%s", frame)
	}
}

// TestAQueryThatFindsNothingSaysSo: the two empty states have to say different
// things, or a reader cannot tell a quiet journal from a typo.
func TestAQueryThatFindsNothingSaysSo(t *testing.T) {
	a := searchLog(t)
	typeSearch(t, a, "没有这个词")

	frame := ansi.Strip(a.viewSearch())
	if !strings.Contains(frame, "没有匹配的记录") {
		t.Errorf("the page does not say nothing matched:\n%s", frame)
	}
}

// TestTheSearchPageIsRoutedThroughTheApp: the page is drawn by View, not just by
// its own helper.
func TestTheSearchPageIsRoutedThroughTheApp(t *testing.T) {
	a := searchLog(t)
	typeSearch(t, a, "重构")

	frame := ansi.Strip(a.View())
	if !strings.Contains(frame, "搜索") || !strings.Contains(frame, "重构数据层") {
		t.Errorf("the app does not draw the search page:\n%s", frame)
	}
}

// TestClickingAHitMovesTheCursor: the pointer lands where it points, and a second
// click on the same row opens it.
func TestClickingAHitMovesTheCursor(t *testing.T) {
	a := searchLog(t)
	typeSearch(t, a, "重构")

	// The hits start under the title, its rule, the query and its rule.
	tap(t, a, xContent, 4+1)
	if a.search.cursor != 1 {
		t.Fatalf("cursor = %d, want the second hit", a.search.cursor)
	}

	tap(t, a, xContent, 4+1)
	if a.page != pageLog {
		t.Error("the second click did not open the day")
	}
}

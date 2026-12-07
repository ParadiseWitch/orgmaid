package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"orgmaid/internal/store"
)

// taggedRow builds one row carrying the given tags, so a test can start from a
// row that already says something.
func taggedRow(content string, tags ...string) store.Item {
	item := store.Item{Content: content, Tags: tags}
	item.Start = mustClock("09:00")
	item.End = mustClock("10:00")
	return item
}

// openRename presses R, which is where the prompt lives.
func openRename(t *testing.T, a *App) {
	t.Helper()
	send(t, a, ch('R'))
	if a.log.rename == nil {
		t.Fatal("the rename prompt did not open")
	}
}

// renameTo drives the prompt: the tag to change, then the name to give it.
func renameTo(t *testing.T, a *App, from, to string) {
	t.Helper()
	a.log.rename.from.SetValue(from)
	a.log.rename.from.CursorEnd()
	send(t, a, kt(tea.KeyEnter))
	if a.log.rename == nil {
		t.Fatalf("the prompt closed after %q: %s", from, a.status)
	}
	a.log.rename.to.SetValue(to)
	a.log.rename.to.CursorEnd()
	send(t, a, kt(tea.KeyEnter))
}

// TestRenameChangesTheTagEverywhere is the request: one tag, every day it
// appears on, one command.
func TestRenameChangesTheTagEverywhere(t *testing.T) {
	a := startLog(t, taggedRow("今天", "bug"))
	day := a.store.Journal.EnsureDay("2026-09-01")
	a.store.Journal.Days[day].Items = []store.Item{
		{Content: "旧一", Tags: []string{"bug", "work"}},
		{Content: "旧二", Tags: []string{"bug"}},
		{Content: "旧三", Tags: []string{"feat"}},
	}

	openRename(t, a)
	renameTo(t, a, "bug", "defect")

	if a.log.rename != nil {
		t.Fatal("the prompt is still open after the change")
	}
	if got := a.journal().Tags(); strings.Join(got, "|") != "defect|feat|work" {
		t.Errorf("tags in the file = %v, want defect, feat and work", got)
	}
	if got := a.items()[0].Tags; len(got) != 1 || got[0] != "defect" {
		t.Errorf("today's row = %v, want [defect]", got)
	}
	if !strings.Contains(a.status, "3 条") {
		t.Errorf("status = %q, want the count of changed items", a.status)
	}
	wantFile(t, a)
}

// TestRenameFindsTheTagWhateverCaseWasTyped: the prompt is typed by hand, so a
// tag written in another case still finds its rows, and the new name is what the
// file ends up holding.
func TestRenameFindsTheTagWhateverCaseWasTyped(t *testing.T) {
	a := startLog(t, taggedRow("今天", "APP以图搜图"))

	openRename(t, a)
	renameTo(t, a, "app以图搜图", "搜索")

	if got := a.items()[0].Tags; len(got) != 1 || got[0] != "搜索" {
		t.Errorf("tags = %v, want [搜索]", got)
	}
}

// TestRenameWithAnEmptyNameDeletesTheTag: the second question's blank answer is
// the way to take a tag off every row it sits on.
func TestRenameWithAnEmptyNameDeletesTheTag(t *testing.T) {
	a := startLog(t, taggedRow("今天", "bug", "work"))

	openRename(t, a)
	renameTo(t, a, "bug", "")

	if got := a.items()[0].Tags; len(got) != 1 || got[0] != "work" {
		t.Errorf("tags = %v, want [work] with bug removed", got)
	}
	if !strings.Contains(a.status, "已删除") {
		t.Errorf("status = %q, want a deletion", a.status)
	}
	wantFile(t, a)
}

// TestRenamingOntoATagTheRowAlreadyHasLeavesOneCopy: the second name can already
// be on the row, and the row must not end up carrying the same tag twice.
func TestRenamingOntoATagTheRowAlreadyHasLeavesOneCopy(t *testing.T) {
	a := startLog(t, taggedRow("今天", "bug", "work"))

	openRename(t, a)
	renameTo(t, a, "bug", "work")

	if got := a.items()[0].Tags; len(got) != 1 || got[0] != "work" {
		t.Errorf("tags = %v, want the two copies folded into [work]", got)
	}
}

// TestRenameRefusesATagTheFileDoesNotCarry: a typo must not look like a change
// that did nothing. The reason is drawn in the bar, because the prompt owns the
// status line while it is open.
func TestRenameRefusesATagTheFileDoesNotCarry(t *testing.T) {
	a := startLog(t, taggedRow("今天", "bug"))

	openRename(t, a)
	send(t, a, typed("buug")...)
	send(t, a, kt(tea.KeyEnter))

	if a.log.rename == nil || a.log.rename.stage != 0 {
		t.Fatal("the prompt moved on for a tag the file does not carry")
	}
	bar := ansi.Strip(a.renderStatus())
	if !strings.Contains(bar, "没有这个标签：buug") {
		t.Errorf("bar = %q, want the refusal on it", bar)
	}
	if got := a.items()[0].Tags; len(got) != 1 || got[0] != "bug" {
		t.Errorf("tags = %v, want them left alone", got)
	}

	// Typing again clears the note, so the keys come back.
	send(t, a, ch('x'))
	if strings.Contains(ansi.Strip(a.renderStatus()), "没有这个标签") {
		t.Error("the refusal is still in the bar after typing")
	}
}

// TestEnterOnAnUnchangedNameSaysSo: the second question opens with the old name
// in it, so a reader who presses Enter without typing must be told why nothing
// happened instead of staring at a prompt that looks dead.
func TestEnterOnAnUnchangedNameSaysSo(t *testing.T) {
	a := startLog(t, taggedRow("今天", "bug"))

	openRename(t, a)
	send(t, a, kt(tea.KeyEnter)) // stage 1, seeded "bug"
	send(t, a, kt(tea.KeyEnter)) // unchanged

	if a.log.rename == nil {
		t.Fatal("the prompt closed on an unchanged name")
	}
	bar := ansi.Strip(a.renderStatus())
	if !strings.Contains(bar, "标签没有变化") {
		t.Errorf("bar = %q, want it to explain the refusal", bar)
	}
	if got := a.items()[0].Tags; len(got) != 1 || got[0] != "bug" {
		t.Errorf("tags = %v, want them left alone", got)
	}
}

// TestEscDropsTheRename: nothing is written until the second Enter, and Esc at
// either question leaves the file as it was.
func TestEscDropsTheRename(t *testing.T) {
	a := startLog(t, taggedRow("今天", "bug"))
	before := fileText(t, a)

	openRename(t, a)
	send(t, a, kt(tea.KeyEsc))
	if a.log.rename != nil {
		t.Fatal("Esc left the prompt open")
	}

	openRename(t, a)
	a.log.rename.from.SetValue("bug")
	send(t, a, kt(tea.KeyEnter))
	if a.log.rename == nil || a.log.rename.stage != 1 {
		t.Fatal("the prompt did not reach the second question")
	}
	send(t, a, kt(tea.KeyEsc))
	if a.log.rename != nil {
		t.Fatal("Esc left the prompt open at the second question")
	}

	if got := fileText(t, a); got != before {
		t.Errorf("the file changed:\n%s", got)
	}
}

// TestTheRenamePromptCompletesTheTagToo: the first question is the same kind of
// word as a tag, so it gets the same dropdown.
func TestTheRenamePromptCompletesTheTagToo(t *testing.T) {
	a := startLog(t, taggedRow("今天", "work", "workshop"))
	openRename(t, a)

	send(t, a, typed("wor")...)
	wantCandidates(t, a, "work", "workshop")

	send(t, a, kt(tea.KeyTab))
	if got := a.log.rename.from.Value(); got != "work " {
		t.Errorf("field = %q, want the completed tag", got)
	}

	// The second question counts the rows carrying the tag before asking what to
	// call it.
	send(t, a, kt(tea.KeyEnter))
	if a.log.rename == nil || a.log.rename.stage != 1 {
		t.Fatalf("the prompt did not move to the new name: %s", a.status)
	}
	if a.log.rename.hits != 1 {
		t.Errorf("hits = %d, want the one row carrying work", a.log.rename.hits)
	}
	if !strings.Contains(a.renameTail(), "命中 1 条") {
		t.Errorf("tail = %q, want it to name the row count", a.renameTail())
	}
}

// TestTheRenameBarFitsTheTerminal: the prompt lives in the status bar, so its
// field is sized from the label and hint that share the line.
func TestTheRenameBarFitsTheTerminal(t *testing.T) {
	a := startLog(t, taggedRow("今天", "bug"))

	for _, width := range []int{60, 80, 100} {
		a.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		openRename(t, a)
		a.sizeRenameFields()

		bar := ansi.Strip(a.renderStatus())
		if got := lipgloss.Width(bar); got > width {
			t.Errorf("the rename bar is %d cells wide on a %d-column terminal", got, width)
		}
		if !strings.Contains(bar, "Esc 取消") {
			t.Errorf("the rename bar at %d columns lost its hint: %q", width, bar)
		}

		// Leave the prompt so the next size starts clean.
		send(t, a, kt(tea.KeyEsc))
	}
}

// TestRenameCanChangeOnlyTheCase: a tag's spelling matters, so "bug" to "Bug" is
// a rename like any other and must not be refused as "no change".
func TestRenameCanChangeOnlyTheCase(t *testing.T) {
	a := startLog(t, taggedRow("今天", "bug"))
	day := a.store.Journal.EnsureDay("2026-09-01")
	a.store.Journal.Days[day].Items = []store.Item{{Content: "旧", Tags: []string{"bug", "work"}}}

	openRename(t, a)
	renameTo(t, a, "bug", "Bug")

	if a.log.rename != nil {
		t.Fatalf("the prompt stayed open: %s", a.renameTail())
	}
	if got := a.items()[0].Tags; len(got) != 1 || got[0] != "Bug" {
		t.Errorf("today's row = %v, want [Bug]", got)
	}
	if got := a.store.Journal.Days[day].Items[0].Tags; len(got) != 2 || got[0] != "Bug" {
		t.Errorf("the other day's row = %v, want [Bug work]", got)
	}
	wantFile(t, a)
}

// TestRenameLowercasesJustAsWell: the other direction is a rename too.
func TestRenameLowercasesJustAsWell(t *testing.T) {
	a := startLog(t, taggedRow("今天", "APP"))

	openRename(t, a)
	renameTo(t, a, "APP", "app")

	if got := a.items()[0].Tags; len(got) != 1 || got[0] != "app" {
		t.Errorf("tags = %v, want [app]", got)
	}
}

// TestTheSecondQuestionKeepsTheCaseTyped: the old name is matched without regard
// to case, so a reader may well type the new spelling of the same tag at the
// first question. The second question must not put the file's spelling back and
// turn that answer into "no change".
func TestTheSecondQuestionKeepsTheCaseTyped(t *testing.T) {
	a := startLog(t, taggedRow("今天", "bug"))

	openRename(t, a)
	a.log.rename.from.SetValue("Bug") // 第一步就打了新的大小写
	send(t, a, kt(tea.KeyEnter))
	if a.log.rename == nil || a.log.rename.stage != 1 {
		t.Fatalf("the prompt did not move on: %s", a.renameTail())
	}
	if got := a.log.rename.to.Value(); got != "Bug" {
		t.Errorf("second question shows %q, want the typed Bug", got)
	}

	send(t, a, kt(tea.KeyEnter)) // 直接回车
	if a.log.rename != nil {
		t.Fatalf("the prompt stayed open: %s", a.renameTail())
	}
	if got := a.items()[0].Tags; len(got) != 1 || got[0] != "Bug" {
		t.Errorf("tags = %v, want [Bug]", got)
	}
	wantFile(t, a)
}

// TestTheRenamePromptOpensAsAList: the first question is answered from the tags
// of the row the cursor stands on, so the tag never has to be remembered — and
// typing the new name here is not what the question asks for.
func TestTheRenamePromptOpensAsAList(t *testing.T) {
	a := startLog(t, taggedRow("今天", "bug", "work"))
	day := a.store.Journal.EnsureDay("2026-09-01")
	a.store.Journal.Days[day].Items = []store.Item{
		{Content: "旧一", Tags: []string{"feat"}},
		{Content: "旧二", Tags: []string{"bug"}},
	}

	openRename(t, a)

	if got := a.log.rename.from.Value(); got != "" {
		t.Errorf("first question holds %q, want it empty and offering the list", got)
	}
	wantCandidates(t, a, "bug", "work")
	if got := a.log.tagComplete.matches[a.log.tagComplete.choice]; got != "bug" {
		t.Errorf("picked %q, want the row's first tag", got)
	}

	send(t, a, kt(tea.KeyEnter))
	if a.log.rename.stage != 1 {
		t.Fatalf("the prompt did not move on: %s", a.renameTail())
	}
	if a.log.rename.tag != "bug" || a.log.rename.hits != 2 {
		t.Errorf("tag=%q hits=%d, want bug on 2 rows", a.log.rename.tag, a.log.rename.hits)
	}
}

// TestTheRenameListIsTheRowsOwnTags: the list holds the row's tags and nothing
// else. A tag that lives on another row is renamed from that row.
func TestTheRenameListIsTheRowsOwnTags(t *testing.T) {
	a := startLog(t, taggedRow("今天", "bug", "work"))
	day := a.store.Journal.EnsureDay("2026-09-01")
	a.store.Journal.Days[day].Items = []store.Item{
		{Content: "旧一", Tags: []string{"feat"}},
	}

	openRename(t, a)
	wantCandidates(t, a, "bug", "work")

	// The prompt is modal, so the row behind it is covered; the list itself is
	// what must not carry the other row's tag.
	if strings.Contains(ansi.Strip(a.renderStatus()), "feat") {
		t.Error("a tag from another row is on the list")
	}
}

// TestTheRenameListNarrowsAsYouType: the row's tags are filtered by typing, and
// the arrows still walk whatever is left.
func TestTheRenameListNarrowsAsYouType(t *testing.T) {
	a := startLog(t, taggedRow("今天", "work", "workshop", "life"))
	openRename(t, a)
	wantCandidates(t, a, "work", "workshop", "life")

	send(t, a, typed("wor")...)
	wantCandidates(t, a, "work", "workshop")

	send(t, a, kt(tea.KeyDown), kt(tea.KeyEnter))
	if a.log.rename == nil || a.log.rename.stage != 1 {
		t.Fatalf("the prompt did not move on: %s", a.renameTail())
	}
	if a.log.rename.tag != "workshop" {
		t.Errorf("tag = %q, want the one the arrow picked", a.log.rename.tag)
	}
}

// TestTheSecondTagOfTheRowIsTheOneRenamed: walking the list one step picks the
// row's other tag, and only that tag changes.
func TestTheSecondTagOfTheRowIsTheOneRenamed(t *testing.T) {
	a := startLog(t, taggedRow("今天", "bug", "work"))
	day := a.store.Journal.EnsureDay("2026-09-01")
	a.store.Journal.Days[day].Items = []store.Item{
		{Content: "旧一", Tags: []string{"feat"}},
		{Content: "旧二", Tags: []string{"bug"}},
	}

	openRename(t, a)
	send(t, a, kt(tea.KeyDown), kt(tea.KeyEnter))
	if a.log.rename == nil || a.log.rename.stage != 1 {
		t.Fatalf("the prompt did not move on: %s", a.renameTail())
	}
	if a.log.rename.tag != "work" {
		t.Fatalf("tag = %q, want the second tag of the row", a.log.rename.tag)
	}

	send(t, a, typed("生活")...)
	send(t, a, kt(tea.KeyEnter))

	if got := a.items()[0].Tags; len(got) != 2 || got[0] != "bug" || got[1] != "生活" {
		t.Errorf("today's row = %v, want [bug 生活]", got)
	}
	if got := a.store.Journal.Days[day].Items[1].Tags; len(got) != 1 || got[0] != "bug" {
		t.Errorf("another day's row = %v, want it untouched", got)
	}
	wantFile(t, a)
}

// TestTheRenameRowWithoutTagsSaysSo: there is nothing to rename on a bare row,
// and pressing R there must not open a question with no answers.
func TestTheRenameRowWithoutTagsSaysSo(t *testing.T) {
	a := startLog(t, rowOf("甲", "09:00", "10:00"))

	send(t, a, ch('R'))

	if a.log.rename != nil {
		t.Fatal("the prompt opened on a row with no tags")
	}
	if !strings.Contains(a.status, "没有标签") {
		t.Errorf("status = %q, want it to say the row has none", a.status)
	}
}

// TestTheRenamePopupShowsTheRowsTagsAndTheirCounts: the popup lists the tags of
// the row under the cursor, and how many rows in the file carry each, so the
// blast radius of the rename is visible before it is made.
func TestTheRenamePopupShowsTheRowsTagsAndTheirCounts(t *testing.T) {
	a := startLog(t, taggedRow("今天", "bug", "work"))
	day := a.store.Journal.EnsureDay("2026-09-01")
	a.store.Journal.Days[day].Items = []store.Item{
		{Content: "旧一", Tags: []string{"bug"}},
		{Content: "旧二", Tags: []string{"feat"}},
	}

	openRename(t, a)
	frame := ansi.Strip(a.viewLog())

	if !strings.Contains(frame, "改名：本行的标签（2 个）") {
		t.Errorf("the popup has no heading:\n%s", frame)
	}
	if !strings.Contains(frame, "bug") || !strings.Contains(frame, "work") {
		t.Errorf("the popup does not list the row's tags:\n%s", frame)
	}
	if strings.Contains(frame, "feat") {
		t.Errorf("the popup lists a tag from another row:\n%s", frame)
	}
	// bug sits on two rows; the count is what makes that visible. The column is
	// as wide as the popup, so the number is read as the row's last field.
	var counted bool
	for _, line := range strings.Split(frame, "\n") {
		if !strings.Contains(line, "bug") || !strings.Contains(line, "│") {
			continue
		}
		if cells := strings.Fields(strings.Split(line, "│")[1]); len(cells) == 2 && cells[1] == "2" {
			counted = true
		}
	}
	if !counted {
		t.Errorf("the popup does not show bug's row count:\n%s", frame)
	}
}

// TestTheRenamePopupStandsInTheMiddle: a popup belongs over the page, not tucked
// under the status bar, and it must fit the frame it stands on.
func TestTheRenamePopupStandsInTheMiddle(t *testing.T) {
	a := startLog(t, taggedRow("今天", "bug"))
	for _, tag := range []string{"A", "B", "C"} {
		day := a.store.Journal.EnsureDay("2026-09-01")
		a.store.Journal.Days[day].Items = append(a.store.Journal.Days[day].Items,
			store.Item{Content: "旧", Tags: []string{tag}})
	}

	openRename(t, a)
	first, count, _, left, width := a.tagPickerBox()
	if first <= 2 {
		t.Errorf("the popup starts at row %d, want it down the page", first)
	}
	if left == 0 {
		t.Error("the popup is against the left edge")
	}
	if first+count > a.height {
		t.Errorf("the popup runs from %d for %d rows on a %d-row terminal", first, count, a.height)
	}
	if left+width > a.width {
		t.Errorf("the popup runs from %d for %d cells on a %d-column terminal", left, width, a.width)
	}
}

// TestClickingInTheRenamePopupPicksThatTag: the same geometry the popup is drawn
// with is the one the pointer is read against.
func TestClickingInTheRenamePopupPicksThatTag(t *testing.T) {
	a := startLog(t, taggedRow("今天", "bug", "work"))
	openRename(t, a)

	first, _, _, left, _ := a.tagPickerBox()
	// The second candidate sits under the top border, the title and its rule.
	tap(t, a, left+2, first+4)

	if got := a.log.rename.from.Value(); got != "work " {
		t.Errorf("field = %q, want the clicked tag", got)
	}
}

// TestTheNewNameIsCompletedToo: the second question is a tag name like any other,
// so it gets the same typeahead — which is how a tag is renamed onto one the file
// already carries.
func TestTheNewNameIsCompletedToo(t *testing.T) {
	a := startLog(t, taggedRow("今天", "bug"))
	day := a.store.Journal.EnsureDay("2026-09-01")
	a.store.Journal.Days[day].Items = []store.Item{
		{Content: "旧一", Tags: []string{"#项目X"}},
		{Content: "旧二", Tags: []string{"feat"}},
	}

	openRename(t, a)
	send(t, a, kt(tea.KeyEnter)) // take bug
	if a.log.rename.stage != 1 {
		t.Fatalf("the prompt did not reach the new name: %s", a.renameTail())
	}

	send(t, a, typed("#")...)
	wantCandidates(t, a, "#项目X")

	send(t, a, kt(tea.KeyTab))
	if got := a.log.rename.to.Value(); got != "#项目X " {
		t.Errorf("field = %q, want the completed marker", got)
	}

	send(t, a, kt(tea.KeyEnter))
	if got := a.items()[0].Tags; len(got) != 1 || got[0] != "#项目X" {
		t.Errorf("tags = %v, want the rename onto the marker", got)
	}
	wantFile(t, a)
}

// TestTheOldTagIsNeverOfferedAsItsOwnNewName: renaming a tag onto itself is not a
// rename, so the question does not suggest it.
func TestTheOldTagIsNeverOfferedAsItsOwnNewName(t *testing.T) {
	a := startLog(t, taggedRow("今天", "bug", "bugfix"))

	openRename(t, a)
	send(t, a, kt(tea.KeyEnter)) // take bug, the row's first tag

	// Typing the old name leaves only its longer cousin on the list.
	send(t, a, typed("bug")...)
	wantCandidates(t, a, "bugfix")
}

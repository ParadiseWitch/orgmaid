package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"orgmaid/internal/store"
)

// withTags builds an app whose journal carries the given tags on other days, so
// the dropdown is proved to read the whole file rather than the row under the
// cursor.
func withTags(t *testing.T, tags []string, items ...store.Item) *App {
	t.Helper()

	a := startLog(t, items...)
	day := a.store.Journal.EnsureDay("2026-09-01")
	a.store.Journal.Days[day].Items = nil
	for _, tag := range tags {
		a.store.Journal.Days[day].Items = append(a.store.Journal.Days[day].Items,
			store.Item{Content: "旧记录", Tags: []string{tag}})
	}
	return a
}

// openTagEditor presses "," on the content stop, which is where the key lives.
func openTagEditor(t *testing.T, a *App) {
	t.Helper()
	send(t, a, ch(','))
	if !a.log.tagEditing {
		t.Fatal("the tag editor did not open")
	}
}

// candidates is what the dropdown offers and which one the arrows stand on.
func candidates(a *App) (matches []string, choice int) {
	tc := a.log.tagComplete
	return append([]string{}, tc.matches...), tc.choice
}

func wantCandidates(t *testing.T, a *App, want ...string) {
	t.Helper()
	got, _ := candidates(a)
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("candidates = %v, want %v", got, want)
	}
}

// TestTypingATagOffersTheOnesTheFileAlreadyCarries is the request itself: the
// pool is every tag in the journal, not just this row's.
func TestTypingATagOffersTheOnesTheFileAlreadyCarries(t *testing.T) {
	a := withTags(t, []string{"work", "workshop", "life"}, rowOf("甲", "09:00", "10:00"))
	openTagEditor(t, a)

	send(t, a, typed("w")...)

	wantCandidates(t, a, "work", "workshop")
}

// TestTheBoxWaitsForAFirstCharacter: opening the field shows no candidate — the
// box is in the way of the row being tagged until the reader starts a tag.
func TestTheBoxWaitsForAFirstCharacter(t *testing.T) {
	a := withTags(t, []string{"work", "workshop", "life"}, rowOf("甲", "09:00", "10:00"))
	openTagEditor(t, a)

	wantCandidates(t, a)
	if got := len(strings.Split(a.viewLog(), "\n")); got != a.height {
		t.Errorf("frame is %d lines, want %d", got, a.height)
	}
	if strings.Contains(ansi.Strip(a.viewLog()), "workshop") {
		t.Error("a candidate is drawn before anything was typed")
	}

	send(t, a, typed("w")...)
	wantCandidates(t, a, "work", "workshop")
}

// TestTheTagTypedInFullIsStillACandidate: a tag the journal carries is offered
// even when the cursor has spelled it out, so typing "A" lists "A" as well as
// its longer cousins — and it leads them, being what was typed.
func TestTheTagTypedInFullIsStillACandidate(t *testing.T) {
	a := withTags(t, []string{"A", "APP以图搜图", "App以声搜声"}, rowOf("甲", "09:00", "10:00"))
	openTagEditor(t, a)

	send(t, a, typed("A")...)
	wantCandidates(t, a, "A", "APP以图搜图", "App以声搜声")

	// Enter saves, because the tag under the cursor is whole already.
	send(t, a, kt(tea.KeyEnter))
	if a.log.tagEditing {
		t.Fatal("Enter did not save")
	}
	if got := a.items()[0].Tags; len(got) != 1 || got[0] != "A" {
		t.Errorf("tags = %v, want [A]", got)
	}
}

// TestTabCompletesTheTagUnderTheCursor: Tab writes the whole candidate in and
// leaves a space after it, so the field is ready for the next tag.
func TestTabCompletesTheTagUnderTheCursor(t *testing.T) {
	a := withTags(t, []string{"work", "workshop"}, rowOf("甲", "09:00", "10:00"))
	openTagEditor(t, a)

	send(t, a, append(typed("wor"), kt(tea.KeyTab))...)

	if got := a.log.tagEditor.Value(); got != "work " {
		t.Errorf("field = %q, want the candidate and the space after it", got)
	}
	if got := a.log.tagEditor.Position(); got != 5 {
		t.Errorf("cursor = %d, want it past the space", got)
	}
	// The field now stands on a fresh, empty tag, so the box is closed again.
	wantCandidates(t, a)
	if !a.log.tagEditing {
		t.Error("Tab closed the editor, want it to stay open")
	}
}

// TestEnterSavesATagThatIsAlreadyWhole: with the tag spelled out in full, Enter
// saves and leaves the text alone, even when a longer cousin is on offer.
func TestEnterSavesATagThatIsAlreadyWhole(t *testing.T) {
	a := withTags(t, []string{"work", "workshop"}, rowOf("甲", "09:00", "10:00"))
	openTagEditor(t, a)

	send(t, a, typed("work")...)
	wantCandidates(t, a, "work", "workshop")

	send(t, a, kt(tea.KeyEnter))

	if a.log.tagEditing {
		t.Fatal("Enter did not save")
	}
	if got := a.items()[0].Tags; len(got) != 1 || got[0] != "work" {
		t.Errorf("tags = %v, want [work] left as typed", got)
	}
}

// TestEnterSavesWhatWasTypedAndNeverCompletes: Enter is the save key. A reader
// who types a prefix and presses Enter gets that prefix as the tag, even though
// the dropdown is offering a longer name — only Tab takes an offer.
func TestEnterSavesWhatWasTypedAndNeverCompletes(t *testing.T) {
	a := withTags(t, []string{"work"}, rowOf("甲", "09:00", "10:00"))
	openTagEditor(t, a)

	send(t, a, typed("wo")...)
	wantCandidates(t, a, "work")
	send(t, a, kt(tea.KeyEnter))

	if a.log.tagEditing {
		t.Fatal("Enter left the editor open")
	}
	if got := a.items()[0].Tags; len(got) != 1 || got[0] != "wo" {
		t.Errorf("tags = %v, want the prefix exactly as typed", got)
	}
}

// TestTheArrowsPickAmongTheCandidates: ↓ walks down, ↑ wraps back to the top.
func TestTheArrowsPickAmongTheCandidates(t *testing.T) {
	a := withTags(t, []string{"work", "workshop"}, rowOf("甲", "09:00", "10:00"))
	openTagEditor(t, a)
	send(t, a, typed("wor")...)

	// The journal reports tags alphabetically, so work heads the list.
	send(t, a, kt(tea.KeyDown))
	if _, choice := candidates(a); choice != 1 {
		t.Fatalf("choice = %d, want the second candidate", choice)
	}

	send(t, a, kt(tea.KeyTab))
	if got := a.log.tagEditor.Value(); got != "workshop " {
		t.Errorf("field = %q, want the candidate the arrow picked", got)
	}

	// ↑ from the top wraps onto the last candidate.
	a.log.tagEditor.SetValue("wor")
	a.log.tagEditor.CursorEnd()
	a.refreshTagComplete()
	send(t, a, kt(tea.KeyUp))
	if _, choice := candidates(a); choice != 1 {
		t.Errorf("choice = %d, want ↑ to wrap onto the last candidate", choice)
	}
}

// TestTheTagTheItemAlreadyCarriesIsNotOffered: completing it would only fold the
// two copies back into one.
func TestTheTagTheItemAlreadyCarriesIsNotOffered(t *testing.T) {
	item := store.Item{Content: "甲", Tags: []string{"work"}}
	item.Start = mustClock("09:00")
	item.End = mustClock("10:00")

	a := withTags(t, []string{"work"}, item)
	openTagEditor(t, a)

	send(t, a, typed("wor")...)
	wantCandidates(t, a)

	// Enter on the tag already there saves, so the row is never left half
	// written.
	send(t, a, kt(tea.KeyEnter))
	if a.log.tagEditing {
		t.Error("Enter did not save")
	}
}

// TestCompletingReplacesTheWholeTagAndKeepsTheRest: a candidate belongs to the
// tag under the cursor alone, and a cursor put down in the middle of a
// half-typed one still completes it.
func TestCompletingReplacesTheWholeTagAndKeepsTheRest(t *testing.T) {
	a := withTags(t, []string{"workshop"}, rowOf("甲", "09:00", "10:00"))
	openTagEditor(t, a)

	// Two tags already written, then a third begun as "workshoX" with the
	// cursor sitting before the trailing junk.
	a.log.tagEditor.SetValue("life work workshoX")
	a.log.tagEditor.SetCursor(len([]rune("life work worksho")))
	a.refreshTagComplete()
	wantCandidates(t, a, "workshop")

	send(t, a, kt(tea.KeyTab))

	if got := a.log.tagEditor.Value(); got != "life work workshop " {
		t.Errorf("field = %q, want the whole tag replaced and the neighbours kept", got)
	}
}

// TestTypingAfterAnOldTagStartsANewOne is the bug the dropdown was reported for:
// the editor opens with the cursor at the end of the last tag, so without a
// space there the first character typed would extend that tag, no candidate
// would match, and Enter would save the mangled name.
func TestTypingAfterAnOldTagStartsANewOne(t *testing.T) {
	item := store.Item{Content: "甲", Tags: []string{"bug", "A"}}
	item.Start = mustClock("09:00")
	item.End = mustClock("10:00")

	a := withTags(t, []string{"bug", "feat"}, item)
	openTagEditor(t, a)

	if got := a.log.tagEditor.Value(); got != "bug A " {
		t.Fatalf("field opened as %q, want the old tags and a blank for the next", got)
	}

	send(t, a, typed("fe")...)
	wantCandidates(t, a, "feat")

	send(t, a, kt(tea.KeyTab), kt(tea.KeyEnter))
	if got := a.items()[0].Tags; len(got) != 3 || got[2] != "feat" {
		t.Errorf("tags = %v, want the old ones and the completed feat", got)
	}
}

// TestAltTagsAreNotOfferedTwiceInTheSameField keeps a second copy of a tag from
// appearing when the field already spells it.
func TestATagAlreadyInTheFieldIsNotOfferedAgain(t *testing.T) {
	a := withTags(t, []string{"work"}, rowOf("甲", "09:00", "10:00"))
	openTagEditor(t, a)

	a.log.tagEditor.SetValue("work ")
	a.log.tagEditor.CursorEnd()
	a.refreshTagComplete()

	wantCandidates(t, a)
}

// TestEscSavesWhateverWasTyped: the dropdown must never trap a half-typed tag.
func TestEscSavesWhateverWasTyped(t *testing.T) {
	a := withTags(t, []string{"workshop"}, rowOf("甲", "09:00", "10:00"))
	openTagEditor(t, a)

	send(t, a, append(typed("newtag"), kt(tea.KeyEsc))...)

	if a.log.tagEditing {
		t.Fatal("Esc did not close the editor")
	}
	if got := a.items()[0].Tags; len(got) != 1 || got[0] != "newtag" {
		t.Errorf("tags = %v, want the typed tag kept as it was", got)
	}
}

// TestTheDropdownDrawsAboveTheStatusBar: the box hangs over the list, so the
// frame keeps its height and the status bar stays legible underneath.
func TestTheDropdownDrawsAboveTheStatusBar(t *testing.T) {
	a := withTags(t, []string{"work", "workshop"}, rowOf("甲", "09:00", "10:00"))
	openTagEditor(t, a)
	send(t, a, typed("wor")...)

	plain := ansi.Strip(a.viewLog())
	lines := strings.Split(plain, "\n")

	if len(lines) != a.height {
		t.Fatalf("frame is %d lines, want %d", len(lines), a.height)
	}
	if !strings.Contains(plain, "workshop") {
		t.Error("the dropdown is not drawn in the frame")
	}
	if !strings.Contains(lines[len(lines)-1], "标签编辑") {
		t.Errorf("the last line is not the tag bar: %q", lines[len(lines)-1])
	}
	if strings.Contains(lines[len(lines)-2], "workshop") {
		t.Error("the box covers the status bar or its rule")
	}
}

// TestTheDropdownWindowFollowsTheArrows guards the box against a journal
// carrying more tags than the terminal can show: the window scrolls with the
// arrows rather than running past the top of the frame.
func TestTheDropdownWindowFollowsTheArrows(t *testing.T) {
	// Names are zero-padded so the journal's alphabetical order is the order
	// the list is built in, and an index means the same thing to test and code.
	var tags []string
	for _, name := range []string{"01", "02", "03", "04", "05", "06", "07", "08", "09", "10"} {
		tags = append(tags, "tag-"+name)
	}

	a := withTags(t, tags, rowOf("甲", "09:00", "10:00"))
	openTagEditor(t, a)
	send(t, a, typed("tag")...)

	if n := len(a.log.tagComplete.matches); n != len(tags) {
		t.Fatalf("candidates = %d, want %d", n, len(tags))
	}

	send(t, a, presses(tea.KeyDown, tagMenuRows+1)...)

	tc := a.log.tagComplete
	if tc.choice != tagMenuRows+1 {
		t.Fatalf("choice = %d, want %d", tc.choice, tagMenuRows+1)
	}
	if tc.offset != tc.choice-tagMenuRows+1 {
		t.Errorf("offset = %d, want the window to follow the pick to %d",
			tc.offset, tc.choice-tagMenuRows+1)
	}

	plain := ansi.Strip(a.viewLog())
	if !strings.Contains(plain, tags[tagMenuRows+1]) {
		t.Error("the picked candidate is not drawn")
	}
	if strings.Contains(plain, tags[0]) {
		t.Error("the first candidate is still drawn after the window moved off it")
	}
}

// TestChineseTagsCompleteLikeAsciiOnes: the pool comes from the parser, and the
// parser reads a tag of any script, so a Chinese tag is offered by its prefix.
func TestChineseTagsCompleteLikeAsciiOnes(t *testing.T) {
	item := store.Item{Content: "甲", Tags: []string{"音效资源box四合一"}}
	item.Start = mustClock("09:00")
	item.End = mustClock("10:00")

	a := withTags(t, []string{"音效资源box四合一", "hothub"}, item)
	openTagEditor(t, a)

	// The row's own tag is not offered again, but the other one is.
	send(t, a, typed("h")...)
	wantCandidates(t, a, "hothub")

	a.log.tagEditor.SetValue("音")
	a.log.tagEditor.CursorEnd()
	a.refreshTagComplete()
	wantCandidates(t, a, "音效资源box四合一")

	send(t, a, kt(tea.KeyTab), kt(tea.KeyEnter))
	if got := a.items()[0].Tags; len(got) != 1 || got[0] != "音效资源box四合一" {
		t.Errorf("tags = %v, want the Chinese tag kept once", got)
	}
}

// TestClickingASuggestionTakesIt: the dropdown covers list rows, so a click on
// it must pick the candidate the pointer names instead of saving the field.
func TestClickingASuggestionTakesIt(t *testing.T) {
	a := withTags(t, []string{"work", "workshop"}, rowOf("甲", "09:00", "10:00"))
	openTagEditor(t, a)
	send(t, a, typed("wor")...)
	wantCandidates(t, a, "work", "workshop")

	first, count, _, left, _ := a.tagMenuBox()
	if count == 0 {
		t.Fatal("no dropdown drawn")
	}

	// The second row inside the box is the second candidate.
	tap(t, a, left+1, first+2)

	if got := a.log.tagEditor.Value(); got != "workshop " {
		t.Errorf("field = %q, want the clicked candidate", got)
	}
	if !a.log.tagEditing {
		t.Error("the click closed the editor, want it left open")
	}
}

// TestTabTakesTheArrowPickedCandidate: the arrows choose, Tab takes, and Enter
// afterwards saves what is in the field.
func TestTabTakesTheArrowPickedCandidate(t *testing.T) {
	a := withTags(t, []string{"work", "workshop"}, rowOf("甲", "09:00", "10:00"))
	openTagEditor(t, a)

	send(t, a, typed("wor")...)
	send(t, a, kt(tea.KeyDown), kt(tea.KeyTab))
	if got := a.log.tagEditor.Value(); got != "workshop " {
		t.Fatalf("field = %q, want the candidate the arrows picked", got)
	}

	send(t, a, kt(tea.KeyEnter))
	if got := a.items()[0].Tags; len(got) != 1 || got[0] != "workshop" {
		t.Errorf("tags = %v, want [workshop]", got)
	}
}

// TestTheFrameFitsTheTerminalWhenTheReminderBandShows: the band spends a row on
// its own rule, and forgetting it put the whole frame one line past the bottom
// of the screen — every overlay and every click shifted with it.
func TestTheFrameFitsTheTerminalWhenTheReminderBandShows(t *testing.T) {
	a := startLog(t, rowOf("甲", "09:00", "10:00"))

	other := store.Item{Content: "别的日子的事", Todo: "TODO"}
	other.Start = mustClock("09:00")
	day := a.store.Journal.EnsureDay("2026-08-01")
	a.store.Journal.Days[day].Items = []store.Item{other}
	a.refreshPlan()

	if a.planLines() == 0 {
		t.Fatal("the reminder band is not showing")
	}
	if got := len(strings.Split(a.viewLog(), "\n")); got != a.height {
		t.Errorf("frame is %d lines on a %d-line terminal", got, a.height)
	}
}

// TestTheDropdownSitsOnTheRuleAndGrowsUpwards: the box is anchored to the bottom
// of the list, so a short list of candidates leaves no gap under it.
func TestTheDropdownSitsOnTheRuleAndGrowsUpwards(t *testing.T) {
	a := withTags(t, []string{"work", "workshop"}, rowOf("甲", "09:00", "10:00"))
	openTagEditor(t, a)
	send(t, a, typed("w")...)

	first, count, _, _, _ := a.tagMenuBox()
	if count != 2+2 {
		t.Fatalf("box covers %d rows, want two candidates and their borders", count)
	}

	lines := strings.Split(ansi.Strip(a.viewLog()), "\n")
	if got := strings.TrimSpace(lines[first+count]); !strings.HasPrefix(got, "─") {
		t.Errorf("row under the box = %q, want the rule", got)
	}

	// Narrowing to one candidate shrinks the box from its top, keeping the foot
	// on the rule.
	send(t, a, typed("o")...)
	send(t, a, typed("r")...)
	narrowFirst, narrowCount, _, _, _ := a.tagMenuBox()
	if narrowCount != 2+2 {
		t.Errorf("box covers %d rows, want one candidate and its borders", narrowCount)
	}
	if narrowFirst+narrowCount != first+count {
		t.Errorf("box foot = %d, want it still on the rule at %d", narrowFirst+narrowCount, first+count)
	}
}

// TestTheDropdownFollowsTheTagBeingEdited: the box hangs under the tag the
// cursor stands in, not at the left edge of the screen.
func TestTheDropdownFollowsTheTagBeingEdited(t *testing.T) {
	a := withTags(t, []string{"bug", "work"}, rowOf("甲", "09:00", "10:00"))
	openTagEditor(t, a)

	// A cursor in the first tag: the box starts where the field's text starts.
	send(t, a, typed("bu")...)
	_, _, _, atStart, _ := a.tagMenuBox()
	if atStart == 0 {
		t.Fatal("the box is at the left edge of the screen")
	}

	// A cursor in the second tag: the box moves right past the first one.
	a.log.tagEditor.SetValue("bu work")
	a.log.tagEditor.SetCursor(4)
	a.refreshTagComplete()
	if _, _, _, left, _ := a.tagMenuBox(); left != atStart+3 {
		t.Errorf("box left = %d on the second tag, want %d", left, atStart+3)
	}
}

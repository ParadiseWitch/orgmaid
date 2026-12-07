package ui

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/lipgloss"
)

// tagField is the input the dropdown belongs to: the tags of the row being
// edited, or whichever question the rename prompt is on. All three hold a tag or
// a list of them, so they share the completion.
func (a *App) tagField() (*textinput.Model, bool) {
	l := &a.log
	if l.tagEditing {
		return &l.tagEditor, true
	}
	if l.rename != nil {
		return l.rename.field(), true
	}
	return nil, false
}

// tagFieldLabel is the run the status bar draws before the field, which is what
// the dropdown hangs under.
func (a *App) tagFieldLabel() string {
	if a.log.rename != nil {
		return tagRenameLabel
	}
	return tagEditLabel
}

// tagMenuRows is how many candidates the dropdown shows at once; the rest are
// scrolled to with ↑ and ↓, so a journal carrying many tags still fits the
// strip of screen above the status bar.
const tagMenuRows = 8

// tagMenuPad is the blank on the left of a candidate inside the box.
const tagMenuPad = 1

// tagComplete is the tag editor's dropdown: the tags the journal already
// carries that continue the tag being typed, which one the arrows picked, and
// the first candidate the window shows.
type tagComplete struct {
	matches []string
	choice  int
	offset  int
}

// tagSpan is the tag the cursor stands in, in rune offsets: start and end bound
// the whole tag and typing is what has been typed of it. Completion matches on
// typing and replaces the whole tag, so a cursor put down in the middle of a
// half-typed tag still offers candidates.
type tagSpan struct {
	runes  []rune
	start  int
	end    int
	typing string
}

// tagSpanAt locates the tag around pos. A cursor resting on a space, or past
// the last tag, stands in the empty tag that begins there.
func tagSpanAt(value string, pos int) tagSpan {
	runes := []rune(value)
	pos = clamp(pos, 0, len(runes))

	start := pos
	for start > 0 && !unicode.IsSpace(runes[start-1]) {
		start--
	}
	end := pos
	for end < len(runes) && !unicode.IsSpace(runes[end]) {
		end++
	}
	return tagSpan{
		runes:  runes,
		start:  start,
		end:    end,
		typing: string(runes[start:pos]),
	}
}

// others are the tags the field holds besides the one under the cursor: the
// ones completion must not offer again, because committing would only fold the
// two copies back into one.
func (s tagSpan) others() map[string]bool {
	used := make(map[string]bool)
	for i := 0; i < len(s.runes); {
		for i < len(s.runes) && unicode.IsSpace(s.runes[i]) {
			i++
		}
		j := i
		for j < len(s.runes) && !unicode.IsSpace(s.runes[j]) {
			j++
		}
		if j > i && (i != s.start || j != s.end) {
			used[strings.ToLower(string(s.runes[i:j]))] = true
		}
		i = j
	}
	return used
}

// refreshTagComplete rebuilds the dropdown from the tags the journal holds and
// the tag under the cursor. A keystroke that changes the text starts the list
// over, the way a typeahead does.
func (a *App) refreshTagComplete() {
	l := &a.log
	tc := &l.tagComplete
	*tc = tagComplete{}

	field, ok := a.tagField()
	if !ok {
		return
	}
	span := tagSpanAt(field.Value(), field.Position())
	typing := strings.ToLower(span.typing)

	// Only the tag editor has tags of its own to leave out; the rename prompt
	// asks about the file, so every tag is a candidate there.
	used := map[string]bool{}
	if l.tagEditing {
		used = span.others()
	}

	// The rename prompt's first question is a list to pick from, and that list is
	// the row the cursor stands on: renaming starts from a tag the reader can see.
	// Its second question — the new name — is a plain typeahead over the whole
	// vocabulary, so an existing tag can be picked to merge into. The tag editor
	// is the other way round: the box there would only be in the way of the row
	// being tagged, so it waits for the first character.
	listRow := l.rename != nil && l.rename.stage == 0
	if typing == "" && !listRow {
		return
	}
	// A word the field already holds elsewhere is a whole tag already, and
	// completing it would only fold the two copies into one.
	if typing != "" && used[typing] {
		return
	}

	pool := a.journal().Tags()
	if listRow {
		pool = a.rowTags()
	}
	// Renaming a tag onto itself is not a rename, so the one being replaced is
	// never offered as its own replacement.
	skip := ""
	if l.rename != nil && l.rename.stage == 1 {
		skip = strings.ToLower(l.rename.tag)
	}
	for _, tag := range pool {
		lower := strings.ToLower(tag)
		if lower == skip || used[lower] || !strings.HasPrefix(lower, typing) {
			continue
		}
		used[lower] = true
		tc.matches = append(tc.matches, tag)
	}

	// The spelling the cursor already holds leads the list: it is the tag the
	// reader was typing, so Tab and a click should land on it first.
	for i, tag := range tc.matches {
		if strings.EqualFold(tag, typing) && i > 0 {
			copy(tc.matches[1:i+1], tc.matches[:i])
			tc.matches[0] = tag
			break
		}
	}
}

// rowTags is the tags the row under the cursor carries, in the order it carries
// them. Nothing else belongs on the rename list: a rename starts from a tag the
// reader is looking at.
func (a *App) rowTags() []string {
	item := a.focusItem()
	if item == nil {
		return nil
	}
	return item.Tags
}

// scrollToChoice keeps the picked candidate inside the window.
func (tc *tagComplete) scrollToChoice() {
	if tc.choice < tc.offset {
		tc.offset = tc.choice
	}
	if tc.choice >= tc.offset+tagMenuRows {
		tc.offset = tc.choice - tagMenuRows + 1
	}
	tc.offset = clamp(tc.offset, 0, max(0, len(tc.matches)-tagMenuRows))
}

// stepTagChoice walks the picked candidate, wrapping at either end. It reports
// false when there was nothing to walk.
func (a *App) stepTagChoice(delta int) bool {
	tc := &a.log.tagComplete
	if len(tc.matches) == 0 {
		return false
	}
	tc.choice = wrap(tc.choice+delta, len(tc.matches))
	tc.scrollToChoice()
	return true
}

// tagPicked is the candidate Tab would take, with the tag it would replace.
func (a *App) tagPicked() (string, tagSpan, bool) {
	l := &a.log
	if len(l.tagComplete.matches) == 0 {
		return "", tagSpan{}, false
	}
	field, ok := a.tagField()
	if !ok {
		return "", tagSpan{}, false
	}
	span := tagSpanAt(field.Value(), field.Position())
	return l.tagComplete.matches[l.tagComplete.choice], span, true
}

// acceptTagComplete writes the picked candidate over the tag under the cursor,
// into whichever field the dropdown belongs to. The rest of that tag goes too: a
// candidate is a whole tag, not an addition to the half of one that was typed. A
// space follows when the tag ends the field, so the next character typed starts
// the next tag instead of extending this one.
func (a *App) acceptTagComplete() {
	match, span, ok := a.tagPicked()
	if !ok {
		return
	}

	out := append([]rune{}, span.runes[:span.start]...)
	out = append(out, []rune(match)...)
	cursor := span.start + len([]rune(match))
	if span.end == len(span.runes) {
		out = append(out, ' ')
		cursor++
	}
	out = append(out, span.runes[span.end:]...)

	field, ok := a.tagField()
	if !ok {
		return
	}
	field.SetValue(string(out))
	field.SetCursor(cursor)

	// Rebuilt under the new text: the tag now stands whole, so the box keeps only
	// any longer cousins for another Tab.
	a.refreshTagComplete()
}

// tagMenuBox is where the dropdown stands: first is the screen row its top
// border covers, count the rows it covers, offset the first candidate it shows,
// left the column its border starts at and width the cells it spans. count is
// zero when there is no box, so the drawing and the pointer read one geometry.
func (a *App) tagMenuBox() (first, count, offset, left, width int) {
	tc := &a.log.tagComplete
	if len(tc.matches) == 0 {
		return 0, 0, 0, 0, 0
	}

	// The rule above the status bar and the bar itself stay put, so the box sits
	// on that rule and grows upwards from it. A short terminal shrinks the window
	// rather than cutting the box's own border off.
	bottom := a.height - 3
	rows := min(tagMenuRows, bottom-2)
	if rows < 1 {
		return 0, 0, 0, 0, 0
	}
	offset = clamp(tc.offset, max(0, tc.choice-rows+1), max(0, len(tc.matches)-rows))
	shown := min(rows, len(tc.matches)-offset)

	// The box hangs under the tag being typed, so it follows the words in the
	// field instead of standing at the left edge of the screen.
	inner := 0
	for _, m := range tc.matches[offset : offset+shown] {
		inner = max(inner, lipgloss.Width(m))
	}
	inner = clamp(inner+2*tagMenuPad, 10, max(10, a.width-2))
	width = inner + 2

	field, _ := a.tagField()
	span := tagSpanAt(field.Value(), field.Position())
	left = lipgloss.Width(a.tagFieldLabel()) + lipgloss.Width(field.Prompt) +
		lipgloss.Width(string(span.runes[:span.start]))
	left = clamp(left, 0, max(0, a.width-width))

	count = shown + 2 // the two borders
	return bottom - count + 1, count, offset, left, width
}

// pickTagAt takes the candidate drawn under the pointer, which is what a click
// on the dropdown means. It reports false when the pointer is anywhere else, so
// the caller can fall back to saving the field.
func (a *App) pickTagAt(at spot) bool {
	// The first question of the rename prompt picks from a popup in the middle of
	// the screen; everything else picks from the strip over the status bar.
	box, head := a.tagMenuBox, 1
	if a.log.rename != nil && a.log.rename.stage == 0 {
		box, head = a.tagPickerBox, 3 // title, its rule, the top border
	}

	first, count, offset, left, width := box()
	if count == 0 || at.x < left || at.x >= left+width {
		return false
	}

	row := at.y - first - head
	if row < 0 || row > count-head-1 {
		return false
	}
	index := offset + row
	if index >= len(a.log.tagComplete.matches) {
		return false
	}

	a.log.tagComplete.choice = index
	a.acceptTagComplete()
	return true
}

// overlayTagMenu draws the candidates in a box under the tag being typed, on the
// rows just above the status bar. The box covers list rows rather than pushing
// them about, so the frame keeps its shape while the dropdown is open.
func (a *App) overlayTagMenu(base string) string {
	first, count, offset, left, width := a.tagMenuBox()
	if count == 0 {
		return base
	}

	matches := a.log.tagComplete.matches
	window := matches[offset:min(len(matches), offset+count-2)]
	inner := width - 2

	rules := lipgloss.NewStyle().Foreground(fg(pal.Divider))
	rows := []string{rules.Render("╭" + strings.Repeat("─", inner) + "╮")}
	for i, m := range window {
		// A marker keeps its colour here too, so the tag is the same thing in
		// the list as it is on the row.
		col, ground := fg(pal.Text), transparent
		if isMarker(m) {
			col = a.markerColor(m)
		}
		if offset+i == a.log.tagComplete.choice {
			// The picked candidate carries the cursor's own block, so the box
			// and the row stops read alike.
			col, ground = fg(pal.Ink), bg(pal.Field)
		}
		text := strings.Repeat(" ", tagMenuPad) + fit(m, inner-2*tagMenuPad)
		rows = append(rows, rules.Render("│")+
			cell(text, inner, lipgloss.Left, col, ground)+
			rules.Render("│"))
	}
	rows = append(rows, rules.Render("╰"+strings.Repeat("─", inner)+"╯"))

	lines := strings.Split(base, "\n")
	pad := strings.Repeat(" ", left)
	for i, row := range rows {
		at := first + i
		if at < 1 || at >= len(lines)-2 {
			continue
		}
		lines[at] = fill(pad+row, a.width)
	}
	return strings.Join(lines, "\n")
}

// fill lays a line out to the full width, so an overlay replaces the row under
// it whole instead of letting the row's own colours show through the box.
func fill(line string, width int) string {
	if gap := width - lipgloss.Width(line); gap > 0 {
		return line + strings.Repeat(" ", gap)
	}
	return cut(line, width)
}

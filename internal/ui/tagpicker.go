package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// tagPickerRows is how many tags the rename popup shows at once; the rest are
// scrolled to with ↑ and ↓.
const tagPickerRows = 10

// tagPickerCountWidth is the room kept for a tag's row count on the right.
const tagPickerCountWidth = 4

// tagPickerTitle is the popup's heading.
func (a *App) tagPickerTitle() string {
	return fmt.Sprintf(" 改名：本行的标签（%d 个）", len(a.log.tagComplete.matches))
}

// tagPickerBox is where the rename popup stands: a bordered list centred on the
// screen. first is the row its top border covers, count the rows it covers,
// offset the first candidate it shows, left the column it starts at and width the
// cells it spans.
func (a *App) tagPickerBox() (first, count, offset, left, width int) {
	tc := &a.log.tagComplete
	if a.log.rename == nil || a.log.rename.stage != 0 || len(tc.matches) == 0 {
		return 0, 0, 0, 0, 0
	}

	// The title, its rule, the candidates and two borders have to fit the frame.
	rows := min(tagPickerRows, len(tc.matches))
	if room := a.height - 4; rows > room {
		rows = room
	}
	if rows < 1 {
		return 0, 0, 0, 0, 0
	}

	offset = clamp(tc.choice-rows/2, 0, max(0, len(tc.matches)-rows))
	window := tc.matches[offset:min(len(tc.matches), offset+rows)]

	// The widest tag sets the box, with room for the count on its right.
	inner := lipgloss.Width(a.tagPickerTitle()) + 2
	for _, m := range window {
		inner = max(inner, lipgloss.Width(m)+tagPickerCountWidth+3)
	}
	inner = clamp(inner, 20, max(20, a.width-4))

	count = rows + 4 // the two borders, the title and its rule
	width = inner + 2
	left = max(0, (a.width-width)/2)
	first = max(1, (a.height-count)/2)
	return first, count, offset, left, width
}

// overlayTagPicker draws the rename popup: every tag the file carries, how many
// rows hold it, and the one the arrows stand on filled in. It replaces whole
// lines, because a popup stands over the page rather than beside it.
func (a *App) overlayTagPicker(base string) string {
	first, count, offset, left, width := a.tagPickerBox()
	if count == 0 {
		return base
	}

	inner := width - 2
	rules := lipgloss.NewStyle().Foreground(fg(pal.Divider))
	rows := []string{
		rules.Render("╭" + strings.Repeat("─", inner) + "╮"),
		rules.Render("│") + cell(a.tagPickerTitle(), inner, lipgloss.Left, fg(pal.Title), transparent) + rules.Render("│"),
		rules.Render("├" + strings.Repeat("─", inner) + "┤"),
	}

	counts := a.tagCounts()
	for at := offset; at < len(a.log.tagComplete.matches) && len(rows) < count-1; at++ {
		tag := a.log.tagComplete.matches[at]
		// A marker keeps its own colour in the list, so the same tag is
		// recognisable in the row and in the popup.
		col, ground := fg(pal.Text), transparent
		if isMarker(tag) {
			col = a.markerColor(tag)
		}
		if at == a.log.tagComplete.choice {
			col, ground = fg(pal.Ink), bg(pal.Field)
		}
		text := tagPickerLine(tag, counts[strings.ToLower(tag)], inner)
		rows = append(rows, rules.Render("│")+
			cell(text, inner, lipgloss.Left, col, ground)+
			rules.Render("│"))
	}
	rows = append(rows, rules.Render("╰"+strings.Repeat("─", inner)+"╯"))

	lines := strings.Split(base, "\n")
	pad := strings.Repeat(" ", left)
	for i, row := range rows {
		line := first + i
		if line < 1 || line >= len(lines)-1 {
			continue
		}
		lines[line] = fill(pad+row, a.width)
	}
	return strings.Join(lines, "\n")
}

// tagPickerLine lays one tag out inside the popup: the name on the left, the
// number of rows holding it on the right.
func tagPickerLine(tag string, count, inner int) string {
	tail := fmt.Sprintf("%*d", tagPickerCountWidth-1, count) + " "
	name := fit(tag, max(1, inner-2-lipgloss.Width(tail)))
	gap := max(1, inner-lipgloss.Width(name)-lipgloss.Width(tail))
	return " " + name + strings.Repeat(" ", gap) + tail
}

// tagCounts is how many rows carry each tag, by lower-cased name: the popup shows
// it so a rename can be judged before it is made.
func (a *App) tagCounts() map[string]int {
	out := make(map[string]int)
	for _, day := range a.journal().Days {
		for _, it := range day.Items {
			for _, tag := range it.Tags {
				out[strings.ToLower(tag)]++
			}
		}
	}
	return out
}

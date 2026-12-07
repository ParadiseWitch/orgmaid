package ui

import (
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"orgmaid/internal/store"
)

// chipAttrs is the escape that opens the stretch of a rendered line holding one
// tag. Reading it back is how a test says "this tag wears that colour, in bold"
// without rebuilding the style the renderer uses.
func chipAttrs(t *testing.T, rendered, tag string) string {
	t.Helper()

	i := strings.Index(rendered, tag)
	if i < 0 {
		t.Fatalf("%q is not in the line", tag)
	}
	start := strings.LastIndex(rendered[:i], "\x1b[")
	if start < 0 {
		return ""
	}
	return rendered[start:i]
}

// TestOnlyMarkerTagsWearTheChip: a tag that begins with # is drawn as a filled
// block in a colour of its own; a tag that does not is left in the plain
// ":a:b:" form the file writes, on the row's own ground.
func TestOnlyMarkerTagsWearTheChip(t *testing.T) {
	useTrueColor(t)

	a := startLog(t, taggedRow("今天的事", "bug", "#项目X"))
	rows := frameRows(t, a)
	row := rows[0]

	plain := ansi.Strip(row)
	if !strings.Contains(plain, ":bug:") {
		t.Errorf("row = %q, want the ordinary tag in its plain form", plain)
	}
	// The marker is a button: a rounded cap on each side, its name in bold
	// between them, on a colour of its own.
	if !strings.Contains(plain, chipCapLeft+" #项目X "+chipCapRight) {
		t.Errorf("row = %q, want the marker between its rounded caps", plain)
	}

	marker := markerInks()[markerIndex("#项目X")]
	attrs := chipAttrs(t, row, "#项目X")
	if !strings.Contains(attrs, bgSeq(t, marker)) {
		t.Errorf("the marker does not sit on its own colour %s: %q", marker, attrs)
	}
	if !strings.HasPrefix(attrs, "\x1b[1;") && !strings.Contains(attrs, ";1;") {
		t.Errorf("the marker is not bold, so it reads as plain text: %q", attrs)
	}
	// The caps carry the tag's colour as their foreground, over the row ground.
	capAttrs := chipAttrs(t, row, chipCapLeft)
	if !strings.Contains(capAttrs, fgSeq(t, marker)) {
		t.Errorf("the cap is not drawn in the tag's colour %s: %q", marker, capAttrs)
	}

	// The ordinary tag keeps the content colour and the row ground, with no chip
	// and no weight of its own.
	plainAttrs := chipAttrs(t, row, ":bug:")
	if !strings.Contains(plainAttrs, fgSeq(t, pal.Selected)) {
		t.Errorf("the ordinary tag lost the row's text colour: %q", plainAttrs)
	}
	if strings.Contains(plainAttrs, "\x1b[1;") {
		t.Errorf("the ordinary tag was drawn bold: %q", plainAttrs)
	}
}

// TestAMarkersColourFollowsItsName: the same tag keeps the same colour, and the
// palette really offers a spread rather than one colour under many names.
func TestAMarkersColourFollowsItsName(t *testing.T) {
	if first, second := markerIndex("#项目X"), markerIndex("#项目X"); first != second {
		t.Errorf("#项目X landed on %d then %d", first, second)
	}

	seen := map[int]bool{}
	for _, tag := range []string{"#a", "#b", "#c", "#d", "#e", "#f", "#g", "#h"} {
		seen[markerIndex(tag)] = true
	}
	if len(seen) < 3 {
		t.Errorf("eight markers took only %d colours", len(seen))
	}

	inks := markerInks()
	if len(inks) < 5 {
		t.Errorf("the palette offers %d marker colours, want a spread", len(inks))
	}
	for i, ink := range inks {
		for _, other := range inks[i+1:] {
			if ink == other {
				t.Errorf("colour %s appears twice in the marker palette", ink)
			}
		}
	}
}

// TestNeighbouringMarkersNeverShareAColour: two chips side by side in one colour
// read as a single word, so the second steps to the next accent.
func TestNeighbouringMarkersNeverShareAColour(t *testing.T) {
	// Find a pair the hash puts in the same slot.
	seen := map[int]string{}
	var pair []string
	for i := 0; i < 200 && pair == nil; i++ {
		tag := "#m" + strconv.Itoa(i)
		if prev, ok := seen[markerIndex(tag)]; ok {
			pair = []string{prev, tag}
			break
		}
		seen[markerIndex(tag)] = tag
	}
	if pair == nil {
		t.Skip("no pair shares a slot in this range")
	}

	useTrueColor(t)
	trail := tagTrail(pair, fg(pal.Text), transparent)

	inks := markerInks()
	at := markerIndex(pair[0])
	next := (at + 1) % len(inks)

	if got := chipAttrs(t, trail, pair[0]); !strings.Contains(got, bgSeq(t, inks[at])) {
		t.Errorf("the first chip is not painted %s: %q", inks[at], got)
	}
	if got := chipAttrs(t, trail, pair[1]); !strings.Contains(got, bgSeq(t, inks[next])) {
		t.Errorf("the second chip is not stepped to %s: %q", inks[next], got)
	}
}

// TestOrdinaryTagsAreNotTouchedWhenMarkersExist: the plain tags keep their form
// and their place, whether or not a marker sits beside them.
func TestOrdinaryTagsAreNotTouchedWhenMarkersExist(t *testing.T) {
	plain := ansi.Strip(tagTrail([]string{"bug", "work"}, fg(pal.Text), transparent))
	if plain != "  :bug:work:" {
		t.Errorf("trail = %q, want only the plain group", plain)
	}

	both := ansi.Strip(tagTrail([]string{"bug", "#项目X"}, fg(pal.Text), transparent))
	if !strings.HasPrefix(both, "  :bug: ") {
		t.Errorf("trail = %q, want the plain tag first", both)
	}
	if !strings.Contains(both, "#项目X") {
		t.Errorf("trail = %q, want the marker after it", both)
	}
}

// TestMarkerTagsSurviveTheFile: a marker is an ordinary org tag that happens to
// begin with #, so it is written and read back like the others.
func TestMarkerTagsSurviveTheFile(t *testing.T) {
	want := []string{"#项目X", "bug"}
	journal := store.Journal{Days: []store.Day{{
		Date:  "2026-09-09",
		Items: []store.Item{{Content: "今天", Tags: want}},
	}}}

	got := store.Parse(journal.Serialize())
	if len(got.Days) != 1 || len(got.Days[0].Items) != 1 {
		t.Fatalf("round trip lost the day: %+v", got)
	}
	if tags := got.Days[0].Items[0].Tags; strings.Join(tags, "|") != strings.Join(want, "|") {
		t.Errorf("tags = %v, want %v", tags, want)
	}
}

func TestJournalMarkersAvoidCollisionsAcrossRows(t *testing.T) {
	seen := map[int]string{}
	var pair []string
	for i := 0; pair == nil; i++ {
		tag := "#项目" + strconv.Itoa(i)
		if prev, ok := seen[markerIndex(tag)]; ok {
			pair = []string{prev, tag}
		}
		seen[markerIndex(tag)] = tag
	}
	useTrueColor(t)
	a := startLog(t, taggedRow("甲", pair[0]), taggedRow("乙", pair[1]))
	first := a.contentText(a.journal().Days[0].Items[0], transparent, false, false, 100, false)
	second := a.contentText(a.journal().Days[0].Items[1], transparent, false, false, 100, false)
	if chipAttrs(t, first, pair[0]) == chipAttrs(t, second, pair[1]) {
		t.Fatal("different markers on separate rows share a colour")
	}
}

func TestJournalMarkerColoursStayConsistentAndUseThePalette(t *testing.T) {
	items := make([]store.Item, len(markerInks())+2)
	for i := range items {
		items[i] = taggedRow("事项", "#项目"+strconv.Itoa(i))
	}
	a := startLog(t, items...)
	colours := map[string]bool{}
	for _, tag := range a.journal().Tags() {
		colours[a.markerInk(tag)] = true
	}
	if len(colours) != len(markerInks()) {
		t.Fatalf("used %d of %d colours", len(colours), len(markerInks()))
	}
	before := a.markerInk("#项目0")
	a.markerInk("#新增项目")
	if after := a.markerInk("#项目0"); before != after {
		t.Fatalf("existing colour changed from %s to %s", before, after)
	}
	b := startLog(t, items...)
	for _, tag := range b.journal().Tags() {
		if a.markerInk(tag) != b.markerInk(tag) {
			t.Fatalf("%s changed colour after restart", tag)
		}
	}
}

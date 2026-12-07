package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// tagMarker is the prefix that makes a tag a marker. Markers are drawn as chips
// in a colour of their own, so the things a day is filed under stand out from the
// plain tags written beside them.
const tagMarker = "#"

// markerInks are the accents a marker may wear. Each tag keeps the one it is
// given: a colour that changed from frame to frame would flicker, and one that
// changed from run to run would have to be learned again every morning. The list
// starts with the theme's accents, supplemented with distinct yellow, orange,
// teal and blue. Duplicate colours are folded so no slot is spent twice.
func markerInks() []string {
	all := []string{
		pal.Index, pal.Start, pal.End, pal.Duration, pal.Crossed,
		pal.Field, pal.Title, pal.Warn, pal.Editing, pal.Selected, pal.Dim,
		"#f9e2af", "#fab387", "#94e2d5", "#89b4fa",
	}
	seen := make(map[string]bool, len(all))
	inks := make([]string, 0, len(all))
	for _, ink := range all {
		if ink == "" || seen[ink] {
			continue
		}
		seen[ink] = true
		inks = append(inks, ink)
	}
	return inks
}

// markerIndex is where one marker sits in the palette: a hash of its name, so
// the same tag always lands on the same accent.
func markerIndex(tag string) int {
	var h uint32 = 2166136261 // FNV-1a, for a stable spread over the palette
	for _, r := range tag {
		h ^= uint32(r)
		h *= 16777619
	}
	return int(h % uint32(len(markerInks())))
}

// markerColor is the colour of one marker.
func markerColor(tag string) lipgloss.Color { return bg(markerInks()[markerIndex(tag)]) }

// isMarker reports whether a tag is drawn as a chip.
func isMarker(tag string) bool { return strings.HasPrefix(tag, tagMarker) }

// tagTrail is what follows the content: the ordinary tags in the plain ":a:b:"
// form the file itself writes, then every marker as a filled block. Ordinary
// tags are left exactly as they were, so an item with none looks as it always
// did.
//
// A marker is drawn in the file's own shape — ":name:" — but filled with its
// colour and set in bold, so it reads as a tag rather than as another stretch of
// text even where the terminal has few colours to give.
func tagTrail(tags []string, col, ground lipgloss.TerminalColor) string {
	return renderTagTrail(tags, col, ground, nil)
}

func renderTagTrail(tags []string, col, ground lipgloss.TerminalColor, inkFor func(string) string) string {
	var plain, chips []string
	for _, tag := range tags {
		if isMarker(tag) {
			chips = append(chips, tag)
			continue
		}
		plain = append(plain, tag)
	}

	var b strings.Builder
	if len(plain) > 0 {
		b.WriteString(run("  :"+strings.Join(plain, ":")+":", col, ground))
	}

	// Two markers side by side must not wear the same colour, or they read as
	// one; the second steps to the next accent when the hash lands on it.
	inks := markerInks()
	last := -1
	for _, tag := range chips {
		i := markerIndex(tag)
		if i == last {
			i = (i + 1) % len(inks)
		}
		last = i
		b.WriteString(run(" ", col, ground))
		ink := inks[i]
		if inkFor != nil {
			ink = inkFor(tag)
		}
		b.WriteString(markerChip(tag, ink, ground))
	}
	return b.String()
}

// The caps that round off a marker. They are the half-circles a nerd font draws
// for a powerline pill: the glyph fills the cell towards the middle, the ground
// shows through the rest, so the tag reads as a button rather than as text.
const (
	chipCapLeft  = "\ue0b6"
	chipCapRight = "\ue0b4"
)

// markerChip is one marker as it is drawn: a rounded button in the tag's own
// colour, its name in ink, bold.
func markerChip(tag, ink string, ground lipgloss.TerminalColor) string {
	caps := lipgloss.NewStyle().Foreground(bg(ink)).Background(ground)
	name := lipgloss.NewStyle().
		Foreground(fg(pal.Ink)).
		Background(bg(ink)).
		Bold(true)
	return caps.Render(chipCapLeft) + name.Render(" "+tag+" ") + caps.Render(chipCapRight)
}

// markerInk assigns the journal's sorted vocabulary first, so separate rows and
// every page agree. New tags keep existing assignments and take a least-used
// colour, preferring their hashed slot when several colours are available.
func (a *App) markerInk(tag string) string {
	if a.markerColors == nil {
		a.markerColors = make(map[string]string)
	}
	assign := func(name string) {
		if !isMarker(name) {
			return
		}
		if _, ok := a.markerColors[name]; ok {
			return
		}
		inks := markerInks()
		counts := make(map[string]int)
		for _, ink := range a.markerColors {
			counts[ink]++
		}
		start, best := markerIndex(name), markerIndex(name)
		for step := 1; step < len(inks); step++ {
			i := (start + step) % len(inks)
			if counts[inks[i]] < counts[inks[best]] {
				best = i
			}
		}
		a.markerColors[name] = inks[best]
	}
	if _, ok := a.markerColors[tag]; !ok {
		for _, name := range a.journal().Tags() {
			assign(name)
		}
		assign(tag)
	}
	return a.markerColors[tag]
}

func (a *App) markerColor(tag string) lipgloss.Color { return bg(a.markerInk(tag)) }

func (a *App) tagTrail(tags []string, col, ground lipgloss.TerminalColor) string {
	return renderTagTrail(tags, col, ground, a.markerInk)
}

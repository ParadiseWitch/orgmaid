package store

import (
	"reflect"
	"testing"
)

func TestTodoKeywordCycles(t *testing.T) {
	// A forward cycle walks the whole ladder and comes back round; the reverse
	// cycle retraces it, so neither key can strand a keyword outside the loop.
	forward := map[string]string{"": "TODO", "TODO": "ING", "ING": "DONE", "DONE": ""}
	for from, want := range forward {
		if got := NextTodo(from); got != want {
			t.Errorf("NextTodo(%q) = %q, want %q", from, got, want)
		}
	}
	for from, want := range forward {
		if got := PrevTodo(want); got != from {
			t.Errorf("PrevTodo(%q) = %q, want %q", want, got, from)
		}
	}
}

func TestParseRecognisesIngKeyword(t *testing.T) {
	input := `* 2026-08-01
** ING 重构数据层  :dev:
`

	got := Parse([]byte(input))
	want := Journal{Days: []Day{{
		Date:  "2026-08-01",
		Items: []Item{{Content: "重构数据层", Todo: "ING", Tags: []string{"dev"}}},
	}}}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("Parse mismatch\n got: %+v\nwant: %+v", got.Days[0].Items, want.Days[0].Items)
	}
	if string(want.Serialize()) != string(input) {
		t.Errorf("Serialize wrote %q, want %q", want.Serialize(), input)
	}
}

func TestActiveOnSpansThePlanningWindow(t *testing.T) {
	cases := []struct {
		name  string
		item  Item
		dates map[string]bool
	}{
		{
			name: "both bounds are inclusive",
			item: Item{Scheduled: tsPtr("2026-08-03", 0, 0), Deadline: tsPtr("2026-08-05", 0, 0)},
			dates: map[string]bool{
				"2026-08-02": false,
				"2026-08-03": true,
				"2026-08-04": true,
				"2026-08-05": true,
				"2026-08-06": false,
			},
		},
		{
			name: "a scheduled date alone runs forward for ever",
			item: Item{Scheduled: tsPtr("2026-08-03", 0, 0)},
			dates: map[string]bool{
				"2026-08-02": false,
				"2026-08-03": true,
				"2099-01-01": true,
			},
		},
		{
			name: "a deadline alone runs back for ever",
			item: Item{Deadline: tsPtr("2026-08-03", 0, 0)},
			dates: map[string]bool{
				"1999-01-01": true,
				"2026-08-03": true,
				"2026-08-04": false,
			},
		},
		{
			name: "neither date means always",
			item: Item{},
			dates: map[string]bool{
				"1999-01-01": true,
				"2026-08-03": true,
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for date, want := range c.dates {
				if got := c.item.ActiveOn(date); got != want {
					t.Errorf("ActiveOn(%q) = %v, want %v", date, got, want)
				}
			}
		})
	}
}

func TestComparePlanPutsOpenWorkFirst(t *testing.T) {
	a := &Item{Todo: "TODO", Deadline: tsPtr("2026-08-09", 0, 0)}
	b := &Item{Todo: "DONE", Deadline: tsPtr("2026-08-01", 0, 0)}
	if ComparePlan(a, b) >= 0 {
		t.Error("a finished item outranks an open one, want TODO before DONE")
	}

	// Within one status the nearer deadline wins, whatever the clock says.
	a = &Item{Todo: "TODO", Deadline: tsPtr("2026-08-02", 23, 0)}
	b = &Item{Todo: "TODO", Deadline: tsPtr("2026-08-03", 8, 0)}
	if ComparePlan(a, b) >= 0 {
		t.Error("the later deadline sorts first, want the nearer one")
	}

	// An item with no deadline is not urgent, so it falls behind one that has.
	a = &Item{Todo: "TODO"}
	b = &Item{Todo: "TODO", Deadline: tsPtr("2026-08-03", 0, 0)}
	if ComparePlan(a, b) <= 0 {
		t.Error("the undated item sorts first, want a missing deadline last")
	}

	// Statuses run TODO, ING, then the unmarked row, then the finished row.
	order := []Item{
		{Todo: "DONE"},
		{},
		{Todo: "ING"},
		{Todo: "TODO"},
	}
	for i := 0; i < len(order)-1; i++ {
		if ComparePlan(&order[i], &order[i+1]) <= 0 {
			t.Errorf("%q/%q sorts out of order, want TODO, ING, unmarked, DONE",
				order[i].Todo, order[i+1].Todo)
		}
	}

	// With the dates level, the logged start time breaks the tie.
	a = &Item{Todo: "TODO", Scheduled: tsPtr("2026-08-03", 0, 0), Start: tsPtr("2026-08-03", 9, 0)}
	b = &Item{Todo: "TODO", Scheduled: tsPtr("2026-08-03", 0, 0), Start: tsPtr("2026-08-03", 14, 0)}
	if ComparePlan(a, b) >= 0 {
		t.Error("the later start sorts first, want the earlier clock reading")
	}

	if ComparePlan(a, a) != 0 {
		t.Error("an item does not compare level with itself")
	}
}

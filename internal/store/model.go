package store

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// DateLayout is the canonical in-memory date form.
const DateLayout = "2006-01-02"

// HeaderDateLayout is the compact form used in markdown headers.
const HeaderDateLayout = "20060102"

// Time is a wall clock reading with no date attached.
type Time struct {
	Hour   int
	Minute int
}

func (t Time) String() string { return fmt.Sprintf("%02d:%02d", t.Hour, t.Minute) }

func (t Time) minutes() int { return t.Hour*60 + t.Minute }

// Valid reports whether t is a real clock reading.
func (t Time) Valid() bool {
	return t.Hour >= 0 && t.Hour <= 23 && t.Minute >= 0 && t.Minute <= 59
}

// ParseTime reads a HH:MM string.
func ParseTime(s string) (Time, bool) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return Time{}, false
	}
	return Time{Hour: t.Hour(), Minute: t.Minute()}, true
}

// NowTime is the current local clock reading, truncated to the minute.
func NowTime() Time {
	n := time.Now()
	return Time{Hour: n.Hour(), Minute: n.Minute()}
}

// Timestamp is a date and time, used for CLOCK entries.
type Timestamp struct {
	Year   int
	Month  int
	Day    int
	Hour   int
	Minute int
}

// String renders the timestamp in org-mode format: "2026-09-18 四 09:00".
func (ts Timestamp) String() string {
	t := time.Date(ts.Year, time.Month(ts.Month), ts.Day, ts.Hour, ts.Minute, 0, 0, time.Local)
	weekday := [...]string{"日", "一", "二", "三", "四", "五", "六"}
	return fmt.Sprintf("%04d-%02d-%02d %s %02d:%02d",
		ts.Year, ts.Month, ts.Day, weekday[t.Weekday()], ts.Hour, ts.Minute)
}

// ToTime converts to go time.Time.
func (ts Timestamp) ToTime() time.Time {
	return time.Date(ts.Year, time.Month(ts.Month), ts.Day, ts.Hour, ts.Minute, 0, 0, time.Local)
}

// Unix returns the unix timestamp in seconds.
func (ts Timestamp) Unix() int64 {
	return ts.ToTime().Unix()
}

// ParseTimestamp parses an org-mode timestamp string like "2026-09-18 四 09:00".
func ParseTimestamp(s string) (Timestamp, bool) {
	// Format: "2026-09-18 四 09:00" or "2026-09-18 Thu 09:00"
	if len(s) < 16 {
		return Timestamp{}, false
	}
	// Parse date part: "2026-09-18"
	datePart := s[0:10]
	parsed, err := time.Parse(DateLayout, datePart)
	if err != nil {
		return Timestamp{}, false
	}
	// Parse time part: last 5 chars "HH:MM"
	timePart := s[len(s)-5:]
	t, ok := ParseTime(timePart)
	if !ok {
		return Timestamp{}, false
	}
	return Timestamp{
		Year:   parsed.Year(),
		Month:  int(parsed.Month()),
		Day:    parsed.Day(),
		Hour:   t.Hour,
		Minute: t.Minute,
	}, true
}

// TimestampFromDate creates a Timestamp from a date string and Time.
func TimestampFromDate(date string, t Time) (Timestamp, bool) {
	parsed, err := time.Parse(DateLayout, date)
	if err != nil {
		return Timestamp{}, false
	}
	return Timestamp{
		Year:   parsed.Year(),
		Month:  int(parsed.Month()),
		Day:    parsed.Day(),
		Hour:   t.Hour,
		Minute: t.Minute,
	}, true
}

// NowTimestamp is the current local timestamp, truncated to the minute.
func NowTimestamp() Timestamp {
	n := time.Now()
	return Timestamp{
		Year:   n.Year(),
		Month:  int(n.Month()),
		Day:    n.Day(),
		Hour:   n.Hour(),
		Minute: n.Minute(),
	}
}

// TimestampFromDateTime creates a Timestamp for a specific date and time.
func TimestampFromDateTime(date string, hour, minute int) (Timestamp, bool) {
	parsed, err := time.Parse(DateLayout, date)
	if err != nil {
		return Timestamp{}, false
	}
	return Timestamp{
		Year:   parsed.Year(),
		Month:  int(parsed.Month()),
		Day:    parsed.Day(),
		Hour:   hour,
		Minute: minute,
	}, true
}

// TimestampFromDate creates a date-only Timestamp (hour/minute = 0).
func TimestampFromDateOnly(date string) (Timestamp, bool) {
	return TimestampFromDateTime(date, 0, 0)
}

// DateString renders just the date part: "2026-09-21".
func (ts Timestamp) DateString() string {
	return fmt.Sprintf("%04d-%02d-%02d", ts.Year, ts.Month, ts.Day)
}

// ShortDateString renders a compact date: "09-21".
func (ts Timestamp) ShortDateString() string {
	return fmt.Sprintf("%02d-%02d", ts.Month, ts.Day)
}

// Today is the current local date in canonical form.
func Today() string { return time.Now().Format(DateLayout) }

// NextTodo is the keyword a forward cycle lands on: TODO, ING, DONE, then off.
func NextTodo(todo string) string {
	switch todo {
	case "":
		return "TODO"
	case "TODO":
		return "ING"
	case "ING":
		return "DONE"
	}
	return ""
}

// PrevTodo is NextTodo run backwards: off, DONE, ING, then TODO.
func PrevTodo(todo string) string {
	switch todo {
	case "":
		return "DONE"
	case "DONE":
		return "ING"
	case "ING":
		return "TODO"
	}
	return ""
}

// todoRank orders statuses in the todo views: open work first, finished last.
// An item with no keyword but a planning date sits between the two.
func todoRank(todo string) int {
	switch todo {
	case "TODO":
		return 0
	case "ING":
		return 1
	case "":
		return 2
	}
	return 3
}

// Open reports whether the item is still on the to-do list.
func (it Item) Open() bool { return it.Todo == "TODO" || it.Todo == "ING" }

// TodoLabel is the status spoken back to the user.
func TodoLabel(todo string) string {
	switch todo {
	case "TODO":
		return "待办"
	case "ING":
		return "进行中"
	case "DONE":
		return "已完成"
	}
	return "无标记"
}

// ActiveOn reports whether date falls inside the item's planning window. A
// missing bound is unbounded on that side, so an item with neither SCHEDULED
// nor DEADLINE is always active. Dates compare as canonical YYYY-MM-DD text.
func (it Item) ActiveOn(date string) bool {
	if it.Scheduled != nil && date < it.Scheduled.DateString() {
		return false
	}
	if it.Deadline != nil && date > it.Deadline.DateString() {
		return false
	}
	return true
}

// noPlan sorts a missing reading after every real one.
const noPlan = "9999-12-31 24:00"

// planKey is a timestamp as the ordering sees it, or the sentinel when unset.
func planKey(ts *Timestamp) string {
	if ts == nil {
		return noPlan
	}
	return fmt.Sprintf("%s %02d:%02d", ts.DateString(), ts.Hour, ts.Minute)
}

// ComparePlan orders two items for the todo views: status first, then the
// deadline, the scheduled date, and the logged start time. Earlier wins, and a
// missing value falls behind every real one.
func ComparePlan(a, b *Item) int {
	if r := todoRank(a.Todo) - todoRank(b.Todo); r != 0 {
		return r
	}
	for _, pair := range [][2]*Timestamp{
		{a.Deadline, b.Deadline},
		{a.Scheduled, b.Scheduled},
		{a.Start, b.Start},
	} {
		if c := strings.Compare(planKey(pair[0]), planKey(pair[1])); c != 0 {
			return c
		}
	}
	return 0
}

// Item is one logged entry. Start and End are nil when unset.
// Scheduled and Deadline are org-mode planning dates.
// Todo holds the TODO keyword ("TODO", "ING", "DONE", or "" for none).
// Tags holds zero or more org-mode tags.
type Item struct {
	Content   string
	Scheduled *Timestamp // SCHEDULED date
	Deadline  *Timestamp // DEADLINE date
	Start     *Timestamp // CLOCK start
	End       *Timestamp // CLOCK end
	Todo      string
	Tags      []string
}

// Duration is the elapsed span of the item, and whether it crosses midnight.
// An End earlier than Start is read as spanning into the next day. It reports
// false when either bound is missing.
func (it Item) Duration() (time.Duration, bool) {
	if it.Start == nil || it.End == nil {
		return 0, false
	}
	start := it.Start.ToTime()
	end := it.End.ToTime()
	crossed := end.Before(start)
	if crossed {
		end = end.Add(24 * time.Hour)
	}
	return end.Sub(start), crossed
}

// AddDuration sets the item's end so it spans the given minutes from its start.
// The span wraps within a day, so a duration measured past midnight lands on
// the clock reading it would really show. It reports false when the item has no
// start time to measure from.
func (it *Item) AddDuration(minutes int) bool {
	if it.Start == nil {
		return false
	}
	if minutes < 0 {
		minutes = 0
	}
	end := it.Start.ToTime().Add(time.Duration(minutes) * time.Minute)
	it.End = &Timestamp{
		Year:   end.Year(),
		Month:  int(end.Month()),
		Day:    end.Day(),
		Hour:   end.Hour(),
		Minute: end.Minute(),
	}
	return true
}

// Clone is a deep copy: the time pointers are duplicated so editing one item
// cannot reach through into another. Tags slice is also copied.
func (it Item) Clone() Item {
	out := it
	if it.Scheduled != nil {
		scheduled := *it.Scheduled
		out.Scheduled = &scheduled
	}
	if it.Deadline != nil {
		deadline := *it.Deadline
		out.Deadline = &deadline
	}
	if it.Start != nil {
		start := *it.Start
		out.Start = &start
	}
	if it.End != nil {
		end := *it.End
		out.End = &end
	}
	if it.Tags != nil {
		out.Tags = make([]string, len(it.Tags))
		copy(out.Tags, it.Tags)
	}
	return out
}

// FormatDuration renders d as 01h10m.
func FormatDuration(d time.Duration) string {
	total := int(d / time.Minute)
	return fmt.Sprintf("%02dh%02dm", total/60, total%60)
}

// Day is every item logged under one date.
type Day struct {
	Date  string
	Items []Item
}

// TotalDuration sums the items that have both bounds set.
func (d Day) TotalDuration() time.Duration {
	var total time.Duration
	for _, it := range d.Items {
		if dur, _ := it.Duration(); dur > 0 {
			total += dur
		}
	}
	return total
}

// Journal is the whole file: days held in ascending date order.
type Journal struct {
	Days []Day
}

// insertPoint is the index at which date belongs, whether or not it is present.
func (j *Journal) insertPoint(date string) int {
	return sort.Search(len(j.Days), func(i int) bool { return j.Days[i].Date >= date })
}

// FindDay returns the index of date, or -1 when the journal has no such day.
func (j *Journal) FindDay(date string) int {
	i := j.insertPoint(date)
	if i < len(j.Days) && j.Days[i].Date == date {
		return i
	}
	return -1
}

// EnsureDay returns the index of date, creating an empty day when absent.
func (j *Journal) EnsureDay(date string) int {
	i := j.insertPoint(date)
	if i < len(j.Days) && j.Days[i].Date == date {
		return i
	}
	j.Days = append(j.Days, Day{})
	copy(j.Days[i+1:], j.Days[i:])
	j.Days[i] = Day{Date: date}
	return i
}

// Tags is every tag the journal carries, once each and in alphabetical order.
// It is the pool the tag editor completes from.
func (j *Journal) Tags() []string {
	seen := make(map[string]bool)
	var out []string
	for _, day := range j.Days {
		for _, it := range day.Items {
			for _, tag := range it.Tags {
				if tag == "" || seen[tag] {
					continue
				}
				seen[tag] = true
				out = append(out, tag)
			}
		}
	}
	sort.Strings(out)
	return out
}

// Weekday is the Chinese weekday name for a canonical date, or empty when the
// date does not parse.
func Weekday(date string) string {
	parsed, err := time.Parse(DateLayout, date)
	if err != nil {
		return ""
	}
	names := [...]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}
	return names[parsed.Weekday()]
}

// Weekday is the Chinese weekday name for the day's date.
func (d Day) Weekday() string { return Weekday(d.Date) }

// CompactDate is the date rendered for a markdown header.
func (d Day) CompactDate() string {
	parsed, err := time.Parse(DateLayout, d.Date)
	if err != nil {
		return d.Date
	}
	return parsed.Format(HeaderDateLayout)
}

// Package view builds the values templates render: relative and absolute
// times in the monitor's timezone and uptime cells.
package view

import (
	"time"

	"github.com/w4jnl/vink/internal/timefmt"
)

// Ago renders "3 min ago".
func Ago(t, now time.Time) string { return timefmt.Ago(t, now) }

// In renders "in 21 h" or "3 min late".
func In(t, now time.Time) string { return timefmt.In(t, now) }

// For renders "for 4 min".
func For(since, now time.Time) string { return timefmt.For(since, now) }

// Span renders a duration: "41 s", "3 min", "21 h", "2 d".
func Span(d time.Duration) string { return timefmt.Span(d) }

// Abs renders the absolute time in loc.
func Abs(t time.Time, loc *time.Location) string { return timefmt.Abs(t, loc) }

// Clock renders the time of day in loc.
func Clock(t time.Time, loc *time.Location) string { return timefmt.Clock(t, loc) }

// ClockOn is Clock for a list without day headings: "15:04:05" today,
// "Mon 15:04" in the six days before, "2 Jan" earlier or later.
func ClockOn(t, now time.Time, loc *time.Location) string {
	if loc == nil {
		loc = time.UTC
	}
	day, today := t.In(loc), now.In(loc)
	y, m, d := today.Date()
	midnight := time.Date(y, m, d, 0, 0, 0, 0, loc)
	switch {
	case day.Before(midnight.AddDate(0, 0, -6)) || !day.Before(midnight.AddDate(0, 0, 1)):
		return day.Format("2 Jan")
	case day.Before(midnight):
		return day.Format("Mon 15:04")
	}
	return day.Format("15:04:05")
}

// RunDuration renders a job duration.
func RunDuration(ms int64) string { return timefmt.RunDuration(ms) }

// DayLabel names the day of t for a list grouped by day in loc: the label
// is "Today", "Yesterday" or the weekday, the date reads "Mon 2 Jan", and
// the key is the ISO date that tells two groups apart.
func DayLabel(t, now time.Time, loc *time.Location) (label, date, key string) {
	day := t.In(loc)
	key = day.Format("2006-01-02")
	switch key {
	case now.In(loc).Format("2006-01-02"):
		label = "Today"
	case now.In(loc).AddDate(0, 0, -1).Format("2006-01-02"):
		label = "Yesterday"
	default:
		label = day.Format("Monday")
	}
	return label, day.Format("Mon 2 Jan"), key
}

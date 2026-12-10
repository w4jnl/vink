package view

import (
	"testing"
	"time"

	"github.com/w4jnl/vink/internal/domain"
)

func TestUpPercentWeighsTimeNotCells(t *testing.T) {
	now := time.Date(2026, 10, 3, 12, 0, 0, 0, time.UTC)
	created := now.Add(-48 * time.Hour)
	ev := func(at time.Time, from, to domain.State) *domain.Event {
		return &domain.Event{At: at, From: from, To: to}
	}
	// a monitor that was late for one minute in each of the last 24 hours:
	// every cell is amber, but it was up for 99.93% of the time
	var flaps []*domain.Event
	for h := 24; h >= 1; h-- {
		at := now.Add(-time.Duration(h) * time.Hour).Add(30 * time.Minute)
		flaps = append(flaps, ev(at, domain.StateUp, domain.StateLate), ev(at.Add(time.Minute), domain.StateLate, domain.StateUp))
	}
	cases := []struct {
		name    string
		created time.Time
		current domain.State
		events  []*domain.Event
		want    string
	}{
		{"always up", created, domain.StateUp, nil, "100%"},
		{"a minute late every hour", created, domain.StateUp, flaps, "98.33%"},
		{"down for six hours", created, domain.StateUp, []*domain.Event{ev(now.Add(-8*time.Hour), domain.StateUp, domain.StateDown), ev(now.Add(-2*time.Hour), domain.StateDown, domain.StateUp)}, "75.00%"},
		{"created an hour ago, half of it down", now.Add(-time.Hour), domain.StateDown, []*domain.Event{ev(now.Add(-30*time.Minute), domain.StateUp, domain.StateDown)}, "50.00%"},
		{"down for a second is not a hundred", created, domain.StateUp, []*domain.Event{ev(now.Add(-time.Hour), domain.StateUp, domain.StateDown), ev(now.Add(-time.Hour+time.Second), domain.StateDown, domain.StateUp)}, "99.99%"},
		{"new since creation", created, domain.StateNew, nil, "no data"},
		{"not yet created", now.Add(time.Hour), domain.StateNew, nil, "no data"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := UpPercent(now, c.created, c.current, c.events, 24*time.Hour)
			if got != c.want {
				t.Fatalf("UpPercent = %q, want %q", got, c.want)
			}
			if c.name == "a minute late every hour" {
				for i, cell := range HourBar(now, c.created, c.current, c.events).Cells {
					if cell != "late" {
						t.Fatalf("cell %d = %q, want late: the bar shows the worst state, the legend the time", i, cell)
					}
				}
			}
		})
	}
}

func TestBarTitlesSayWhenAndHowLong(t *testing.T) {
	now := time.Date(2026, 10, 3, 12, 0, 0, 0, time.UTC)
	created := now.Add(-72 * time.Hour)
	ev := func(at time.Time, from, to domain.State) *domain.Event {
		return &domain.Event{At: at, From: from, To: to}
	}
	events := []*domain.Event{
		ev(now.Add(-30*time.Hour), domain.StateUp, domain.StateDown),
		ev(now.Add(-28*time.Hour), domain.StateDown, domain.StateLate),
		ev(now.Add(-27*time.Hour), domain.StateLate, domain.StateUp),
		ev(now.Add(-time.Hour), domain.StateUp, domain.StateLate),
		ev(now.Add(-55*time.Minute), domain.StateLate, domain.StateUp),
	}
	days := DayBar(now, created, domain.StateUp, events)
	if len(days.Cells) != 90 || len(days.Titles) != 90 {
		t.Fatalf("day bar has %d cells and %d titles, want 90 of each", len(days.Cells), len(days.Titles))
	}
	hours := HourBar(now, created, domain.StateUp, events)
	cases := []struct {
		name       string
		cell, want string
		gotCell    string
		gotTitle   string
	}{
		{"before the monitor existed", "none", "3 days ago: no data", days.Cells[86], days.Titles[86]},
		{"a quiet day", "up", "2 days ago: up", days.Cells[87], days.Titles[87]},
		{"down, then late", "down", "yesterday: down 2 h, late 1 h", days.Cells[88], days.Titles[88]},
		{"five minutes late", "late", "today: late 5 min", days.Cells[89], days.Titles[89]},
		{"the last hour", "late", "last hour: late 5 min", hours.Cells[23], hours.Titles[23]},
		{"the hour before", "up", "1 h ago: up", hours.Cells[22], hours.Titles[22]},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.gotCell != c.cell || c.gotTitle != c.want {
				t.Fatalf("cell %q titled %q, want %q titled %q", c.gotCell, c.gotTitle, c.cell, c.want)
			}
		})
	}
}

func TestClockOnSaysTheDayWhenItIsNotToday(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		at   time.Time
		want string
	}{
		{now.Add(-time.Hour), "11:00:00"},
		{now.Add(-12*time.Hour - time.Second), "Tue 23:59"},
		{now.AddDate(0, 0, -6), "Thu 12:00"},
		{now.AddDate(0, 0, -7), "2 Dec"},
		{now.AddDate(0, 0, 1), "10 Dec"},
	} {
		if got := ClockOn(tc.at, now, time.UTC); got != tc.want {
			t.Errorf("ClockOn(%s) = %q, want %q", tc.at.Format(time.RFC3339), got, tc.want)
		}
	}
}

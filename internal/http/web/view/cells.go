package view

import (
	"strconv"
	"strings"
	"time"

	"github.com/w4jnl/vink/internal/domain"
)

// Bar is an uptime bar's cells, oldest first, and a hover line for each.
type Bar struct {
	Cells  []string // up, late, down or none
	Titles []string // "3 days ago: down 2 h"
}

// HourBar is the last day as 24 hourly cells, the worst state seen in
// each hour.
func HourBar(now, createdAt time.Time, current domain.State, events []*domain.Event) Bar {
	return bar(Buckets(now, createdAt, current, events, 24, time.Hour), time.Hour)
}

// DayBar is the last 90 days as daily cells, for a status page and the
// drawer.
func DayBar(now, createdAt time.Time, current domain.State, events []*domain.Event) Bar {
	return bar(Buckets(now, createdAt, current, events, 90, 24*time.Hour), 24*time.Hour)
}

func bar(buckets []Bucket, step time.Duration) Bar {
	b := Bar{Cells: make([]string, len(buckets)), Titles: make([]string, len(buckets))}
	for i, k := range buckets {
		b.Cells[i] = k.State
		b.Titles[i] = ago(len(buckets)-1-i, step) + ": " + k.Summary()
	}
	return b
}

// ago names the bucket that ended k steps before now, as the legend
// names the ends of the bar: "today", "yesterday", "5 days ago"; "last
// hour", "3 h ago".
func ago(k int, step time.Duration) string {
	if step < 24*time.Hour {
		if k == 0 {
			return "last hour"
		}
		return strconv.Itoa(k) + " h ago"
	}
	switch k {
	case 0:
		return "today"
	case 1:
		return "yesterday"
	}
	return strconv.Itoa(k) + " days ago"
}

// Bucket is one cell of an uptime bar: the worst state seen in it, and
// how long the monitor was late and down within it.
type Bucket struct {
	State      string // up, late, down, or none when the monitor did not exist or was paused or new
	Late, Down time.Duration
}

// Summary is what the bucket's hover line says after the time: "up",
// "no data", "down 2 h, late 5 min".
func (k Bucket) Summary() string {
	switch k.State {
	case "none":
		return "no data"
	case "up":
		return "up"
	}
	var parts []string
	if k.Down > 0 {
		parts = append(parts, "down "+Span(k.Down))
	}
	if k.Late > 0 {
		parts = append(parts, "late "+Span(k.Late))
	}
	if len(parts) == 0 {
		return k.State
	}
	return strings.Join(parts, ", ")
}

// UpPercent is the time-weighted share of the window the monitor spent
// up, as "99.71%"; "no data" before the monitor existed.
func UpPercent(now, createdAt time.Time, current domain.State, events []*domain.Event, window time.Duration) string {
	start := now.Add(-window)
	if createdAt.After(start) {
		start = createdAt
	}
	if !now.After(start) {
		return "no data"
	}
	state := current
	for _, e := range events {
		if !e.At.Before(start) {
			state = e.From
			break
		}
	}
	var up, known time.Duration
	cursor := start
	account := func(until time.Time) {
		if until.After(cursor) {
			d := until.Sub(cursor)
			if r := rank(state); r > 0 {
				known += d
				if r == 1 {
					up += d
				}
			}
			cursor = until
		}
	}
	for _, e := range events {
		if e.At.Before(start) {
			state = e.To
			continue
		}
		account(e.At)
		state = e.To
	}
	account(now)
	if known == 0 {
		return "no data"
	}
	pct := float64(up) * 100 / float64(known)
	if pct >= 100 {
		return "100%"
	}
	// a moment of downtime must not round up to a full hundred
	return strconv.FormatFloat(min(pct, 99.99), 'f', 2, 64) + "%"
}

// Buckets returns n buckets of step length, oldest first, ending at now.
func Buckets(now, createdAt time.Time, current domain.State, events []*domain.Event, n int, step time.Duration) []Bucket {
	start := now.Add(-time.Duration(n) * step)
	// state at the start of the window
	state := current
	for _, e := range events {
		if !e.At.Before(start) {
			state = e.From
			break
		}
	}
	out := make([]Bucket, n)
	ei := 0
	for i := range n {
		bucketStart := start.Add(time.Duration(i) * step)
		bucketEnd := bucketStart.Add(step)
		if !bucketEnd.After(createdAt) {
			out[i].State = "none"
			for ei < len(events) && events[ei].At.Before(bucketEnd) {
				state = events[ei].To
				ei++
			}
			continue
		}
		k := &out[i]
		worst := rank(state)
		cursor := bucketStart
		if createdAt.After(cursor) {
			cursor = createdAt
		}
		spend := func(until time.Time) {
			if !until.After(cursor) {
				return
			}
			switch state {
			case domain.StateLate:
				k.Late += until.Sub(cursor)
			case domain.StateDown:
				k.Down += until.Sub(cursor)
			}
			cursor = until
		}
		for ei < len(events) && events[ei].At.Before(bucketEnd) {
			if events[ei].At.Before(bucketStart) {
				ei++
				continue
			}
			spend(events[ei].At)
			state = events[ei].To
			if r := rank(state); r > worst {
				worst = r
			}
			ei++
		}
		spend(bucketEnd)
		k.State = word(worst)
	}
	return out
}

func rank(s domain.State) int {
	switch s {
	case domain.StateUp:
		return 1
	case domain.StateLate:
		return 2
	case domain.StateDown:
		return 3
	}
	return 0
}

func word(r int) string {
	switch r {
	case 1:
		return "up"
	case 2:
		return "late"
	case 3:
		return "down"
	}
	return "none"
}

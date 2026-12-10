package cli

import (
	"strings"

	"github.com/fatih/color"
)

// An uptime bar in a terminal follows the web UI's track: a thin line
// while up, a full block for a day with downtime, a half block for a
// late day, a dot where there is no data. Every state has its own shape,
// so the bar reads without colour.
var barGlyphs = map[string]string{"up": "━", "late": "▄", "down": "█", "none": "·"}

var barColors = map[string]*color.Color{
	"up":   color.RGB(0x4E, 0x8F, 0x62), // the calm green of the web track
	"late": stateColors["late"],
	"down": stateColors["down"],
	"none": stateColors["paused"],
}

var barRank = map[string]int{"none": 0, "up": 1, "late": 2, "down": 3}

// UptimeCells folds days, oldest first, into at most width cells of the
// same number of days each; the worst state in a cell wins. per is how
// many days a cell covers. The newest days always fill a whole cell, so
// a short first cell holds the oldest ones.
func UptimeCells(days []string, width int) (cells []string, per int) {
	if width < 1 {
		width = 1
	}
	per = (len(days) + width - 1) / width
	if per < 1 {
		per = 1
	}
	for end := len(days); end > 0; end -= per {
		start := end - per
		if start < 0 {
			start = 0
		}
		worst := "none"
		for _, d := range days[start:end] {
			if barRank[d] > barRank[worst] {
				worst = d
			}
		}
		cells = append(cells, worst)
	}
	for i, j := 0, len(cells)-1; i < j; i, j = i+1, j-1 {
		cells[i], cells[j] = cells[j], cells[i]
	}
	return cells, per
}

// UptimeBar draws cells as one line, coloured when enabled. Runs of one
// state share a colour sequence.
func (p *Printer) UptimeBar(cells []string) string {
	var b strings.Builder
	for i := 0; i < len(cells); {
		j := i
		for j < len(cells) && cells[j] == cells[i] {
			j++
		}
		g, ok := barGlyphs[cells[i]]
		if !ok {
			g = barGlyphs["none"]
		}
		run := strings.Repeat(g, j-i)
		if c, ok := barColors[cells[i]]; ok && p.Color {
			run = c.Sprint(run)
		}
		b.WriteString(run)
		i = j
	}
	return b.String()
}

// BarLegend names the bar's shapes.
func (p *Printer) BarLegend() string {
	parts := make([]string, 0, 4)
	for _, s := range []string{"up", "late", "down"} {
		parts = append(parts, p.UptimeBar([]string{s})+" "+s)
	}
	return strings.Join(append(parts, p.UptimeBar([]string{"none"})+" no data"), "  ")
}

// Pad fits s into width columns: cut with an ellipsis when longer,
// filled with spaces when shorter. It counts runes, so it is for plain
// text, before any colour.
func Pad(s string, width int) string {
	r := []rune(s)
	if len(r) > width {
		if width < 1 {
			return ""
		}
		return string(r[:width-1]) + "…"
	}
	return s + strings.Repeat(" ", width-len(r))
}

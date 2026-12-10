package cli

import (
	"bytes"
	"strings"
	"testing"
)

func days(n int, marks map[int]string) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = "up"
		if s, ok := marks[i]; ok {
			out[i] = s
		}
	}
	return out
}

func TestUptimeCellsFoldDaysAndKeepTheWorst(t *testing.T) {
	d := days(90, map[int]string{0: "none", 1: "none", 10: "late", 11: "down", 89: "down"})
	cells, per := UptimeCells(d, 120)
	if per != 1 || len(cells) != 90 || cells[11] != "down" || cells[10] != "late" {
		t.Fatalf("a wide terminal shows a day a cell: per=%d %v", per, cells)
	}
	cells, per = UptimeCells(d, 45)
	if per != 2 || len(cells) != 45 || cells[0] != "none" || cells[5] != "down" || cells[44] != "down" || cells[1] != "up" {
		t.Fatalf("two days a cell: per=%d %v", per, cells)
	}
	cells, per = UptimeCells(d, 40)
	if per != 3 || len(cells) != 30 || cells[29] != "down" || cells[3] != "down" {
		t.Fatalf("three days a cell: per=%d %v", per, cells)
	}
	// 7 days into 4 cells: the oldest day sits alone in the first cell
	cells, per = UptimeCells(days(7, map[int]string{0: "down"}), 4)
	if per != 2 || len(cells) != 4 || cells[0] != "down" || cells[1] != "up" {
		t.Fatalf("a short first cell: per=%d %v", per, cells)
	}
	if cells, _ := UptimeCells(nil, 10); len(cells) != 0 {
		t.Fatalf("no days: %v", cells)
	}
}

func TestUptimeBarHasAShapeForEveryState(t *testing.T) {
	p := &Printer{Out: &bytes.Buffer{}}
	if got := p.UptimeBar([]string{"none", "up", "up", "late", "down", "up"}); got != "·━━▄█━" {
		t.Fatalf("plain bar: %q", got)
	}
	if got := p.BarLegend(); got != "━ up  ▄ late  █ down  · no data" {
		t.Fatalf("legend: %q", got)
	}
	p.Color = true
	if got := p.UptimeBar([]string{"up", "up", "down"}); !strings.Contains(got, "━━") || !strings.Contains(got, "█") {
		t.Fatalf("coloured bar keeps its shapes: %q", got)
	}
}

func TestPad(t *testing.T) {
	for _, c := range []struct {
		in    string
		width int
		want  string
	}{{"api", 5, "api  "}, {"Certificate", 6, "Certi…"}, {"db-01", 5, "db-01"}, {"é", 2, "é "}} {
		if got := Pad(c.in, c.width); got != c.want {
			t.Errorf("Pad(%q, %d) = %q, want %q", c.in, c.width, got, c.want)
		}
	}
}
